package inbound

import (
	"context"
	"fmt"
	stdnet "net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/proxy"
	"github.com/xtls/xray-core/transport/internet"
)

// The control-plane close blocks, but a concurrent natural retirement can
// finish its own idempotent Close. The shared blockingClose supplies the gate.
type userRouteQualificationSlowConn struct {
	*blockingClose
	calls atomic.Uint32
}

func (c *userRouteQualificationSlowConn) Close() error {
	if c.calls.Add(1) == 1 {
		return c.blockingClose.Close()
	}
	return c.Conn.Close()
}

type userRouteQualificationQuic struct {
	done    atomic.Bool
	release chan struct{}
}

func (*userRouteQualificationQuic) QuicStats() internet.QuicConnStats {
	return internet.QuicConnStats{}
}

func (c *userRouteQualificationQuic) Done() bool { return c.done.Load() }

func (*userRouteQualificationQuic) RemoteAddr() net.Addr {
	return &net.UDPAddr{IP: net.LocalHostIP.IP(), Port: 443}
}

func (c *userRouteQualificationQuic) CloseByControl(string) error {
	<-c.release
	c.done.Store(true)
	return nil
}

func TestUserRouteQualificationSnapshotCrossRegistryClaim(t *testing.T) {
	for _, unix := range []bool{false, true} {
		for _, lateBinding := range []bool{false, true} {
			t.Run(fmt.Sprintf("unix=%t/late-binding=%t", unix, lateBinding), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					p := new(userRouteQualificationProxy)
					h, owner, _ := userRouteQualificationWorker(unix, p, nil)
					server, peer := stdnet.Pipe()
					defer peer.Close()
					release := make(chan struct{})
					var releaseOnce sync.Once
					defer releaseOnce.Do(func() { close(release) })
					conn := &userRouteQualificationSlowConn{blockingClose: &blockingClose{Conn: server, release: release}}
					_, entry := owner.accept(context.Background(), conn)
					if !lateBinding {
						entry.bind(userRouteQualifiedEmail)
					}
					quic := &userRouteQualificationQuic{release: release}
					qs := &internet.QuicStatsSet{LifecycleEpoch: h.epoch}
					h.stream = &internet.MemoryStreamConfig{QuicStats: qs}
					qs.Add(quic)
					quicUser := userRouteQualifiedEmail
					if lateBinding {
						quicUser = "Bob@example.test@landing-b;mode=us"
					}
					qs.SetUser(quic, quicUser)
					reads := 0
					claim := func() map[string]uint64 {
						reads++
						if reads == 1 {
							if lateBinding {
								entry.bind(userRouteQualifiedEmail)
							}
							closed, pending := h.CloseConnections(only(userRouteQualifiedEmail), time.Millisecond)
							wantQuic := uint64(1)
							if lateBinding {
								wantQuic = 0
							}
							if closed.TCP != 1 || closed.Hy2Connections != wantQuic || pending != 1+wantQuic {
								t.Errorf("interleaved claim=%+v pending=%d", closed, pending)
							}
							owner.retire(entry)
							if !lateBinding {
								qs.Remove(quic)
							}
						}
						return nil
					}
					if lateBinding {
						// The first read has no Alice live row and has already read the
						// stream closing set. Publishing/claiming here would be a false
						// per-user zero without the cross-registry epoch retry.
						p.closing = claim
					} else {
						// Both live registries have been copied before the close claim.
						p.live = claim
					}
					r := h.ConnectionsWithClosing()
					want := uint64(2)
					if lateBinding {
						want = 1
					}
					if reads != 2 || !r.CloseStateAvailable || r.Users[strings.ToLower(userRouteQualifiedEmail)] != nil || r.ClosingUsers[userRouteQualifiedEmail] != want || r.Closing != want || r.Unbound != 0 {
						t.Fatalf("mixed/false-zero snapshot after %d reads: %+v", reads, r)
					}
					if lateBinding && (r.Users[strings.ToLower(quicUser)] == nil || r.Counts.Hy2Connections != 1) {
						t.Fatal("unrelated QUIC registry was lost during retry")
					}
					releaseOnce.Do(func() { close(release) })
					synctest.Wait()
					qs.Remove(quic)
					userRouteQualificationZero(t, h)
				})
			})
		}
	}
}

func TestUserRouteQualificationSnapshotRetryExhaustion(t *testing.T) {
	for _, unix := range []bool{false, true} {
		t.Run(fmt.Sprintf("unix=%t", unix), func(t *testing.T) {
			p := new(userRouteQualificationProxy)
			h, _, _ := userRouteQualificationWorker(unix, p, nil)
			reads, mutate := 0, true
			p.live = func() map[string]uint64 {
				reads++
				if mutate {
					h.epoch.BeginMutation()
					h.epoch.EndMutation()
				}
				return nil
			}
			r := h.ConnectionsWithClosing()
			if reads != 5 || r.CloseStateAvailable || r.ClosingUsers != nil {
				t.Fatalf("four incoherent attempts became healthy zero: reads=%d report=%+v", reads, r)
			}
			mutate = false
			userRouteQualificationZero(t, h)
			if reads != 6 {
				t.Fatalf("stable read did not recover after exhaustion: %d", reads)
			}
			reads = 0
			h.epoch.BeginMutation()
			r = h.ConnectionsWithClosing()
			h.epoch.EndMutation()
			if reads != 1 || r.CloseStateAvailable {
				t.Fatalf("active writer became healthy zero: reads=%d report=%+v", reads, r)
			}
			userRouteQualificationZero(t, h)
		})
	}
}

type userRouteQualificationOpaqueWorker struct{ worker }

type userRouteQualificationManagerOnly struct {
	proxy.Inbound
	proxy.UserManager
}

func TestUserRouteQualificationUnsupportedIsNotHealthyZero(t *testing.T) {
	for _, name := range []string{"no-manager", "no-workers", "unknown-worker", "mixed-workers", "untracked-udp", "no-epoch"} {
		t.Run(name, func(t *testing.T) {
			p := new(userRouteQualificationProxy)
			h, _, _ := userRouteQualificationWorker(false, p, nil)
			switch name {
			case "no-manager":
				h.proxy = new(userProxy)
			case "no-workers":
				h.workers = nil
			case "unknown-worker":
				h.workers = []worker{userRouteQualificationOpaqueWorker{}}
			case "mixed-workers":
				h.workers = append(h.workers, userRouteQualificationOpaqueWorker{})
			case "untracked-udp":
				h.proxy = new(userRouteQualificationManagerOnly)
				h.workers = []worker{new(udpWorker)}
			case "no-epoch":
				h.epoch = nil
			}
			r := h.ConnectionsWithClosing()
			if r.Counts != (ConnectionCounts{}) || len(r.Users) != 0 || r.CloseStateAvailable {
				t.Fatalf("unsupported handler advertised an effective zero: %+v", r)
			}
		})
	}
	for _, unix := range []bool{false, true} {
		h, _, _ := userRouteQualificationWorker(unix, new(userRouteQualificationProxy), nil)
		userRouteQualificationZero(t, h)
	}
	h, _, _ := userRouteQualificationWorker(false, new(userRouteQualificationProxy), nil)
	h.workers = []worker{new(udpWorker)}
	userRouteQualificationZero(t, h)
}

func TestUserRouteQualificationIndependentBlockedClosers(t *testing.T) {
	for _, unix := range []bool{false, true} {
		for _, aliceFirst := range []bool{false, true} {
			t.Run(fmt.Sprintf("unix=%t/alice-first=%t", unix, aliceFirst), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					h, owner, _ := userRouteQualificationWorker(unix, new(userRouteQualificationProxy), nil)
					users := []string{userRouteQualifiedEmail, "Bob@example.test@landing-b;mode=us"}
					releases := []chan struct{}{make(chan struct{}), make(chan struct{})}
					var released [2]sync.Once
					defer func() {
						for i := range releases {
							released[i].Do(func() { close(releases[i]) })
						}
					}()
					var entries []*acceptedConnection
					for i, email := range users {
						server, peer := stdnet.Pipe()
						defer peer.Close()
						conn := &userRouteQualificationSlowConn{blockingClose: &blockingClose{Conn: server, release: releases[i]}}
						_, entry := owner.accept(context.Background(), conn)
						entry.bind(email)
						entries = append(entries, entry)
					}
					closed, pending := h.CloseConnections(only(users...), time.Millisecond)
					if closed.TCP != 2 || pending != 2 {
						t.Fatalf("first close=%+v pending=%d", closed, pending)
					}
					for _, entry := range entries {
						owner.retire(entry)
					}
					for _, email := range users {
						again, pending := h.CloseConnections(only(email), time.Millisecond)
						if again != (ConnectionCounts{}) || pending != 0 {
							t.Fatal("repeated close counted a callback twice")
						}
					}
					r := h.ConnectionsWithClosing()
					if !r.CloseStateAvailable || r.Counts.TCP != 0 || len(r.Users) != 0 || r.ClosingUsers[users[0]] != 1 || r.ClosingUsers[users[1]] != 1 {
						t.Fatalf("natural retirement erased blocked callbacks: %+v", r)
					}
					first := 1
					if aliceFirst {
						first = 0
					}
					released[first].Do(func() { close(releases[first]) })
					synctest.Wait()
					r = h.ConnectionsWithClosing()
					if !r.CloseStateAvailable || r.ClosingUsers[users[first]] != 0 || r.ClosingUsers[users[1-first]] != 1 || len(owner.entries()) != 1 {
						t.Fatalf("one user's release changed another user's obligation: %+v", r)
					}
					if again, pending := h.CloseConnections(only(users[1-first]), time.Millisecond); again != (ConnectionCounts{}) || pending != 0 || h.ConnectionsWithClosing().ClosingUsers[users[1-first]] != 1 {
						t.Fatal("zero pending falsely confirmed the still-blocked user")
					}
					released[1-first].Do(func() { close(releases[1-first]) })
					synctest.Wait()
					userRouteQualificationZero(t, h)
					if len(owner.entries()) != 0 {
						t.Fatal("completed closers left an ownership history")
					}
				})
			})
		}
	}
}
