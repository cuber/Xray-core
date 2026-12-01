package inbound

import (
	"bytes"
	"context"
	"fmt"
	"io"
	stdnet "net"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/xtls/xray-core/app/dispatcher"
	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/log"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/features/outbound"
	"github.com/xtls/xray-core/features/policy"
	"github.com/xtls/xray-core/features/routing"
	"github.com/xtls/xray-core/proxy"
	"github.com/xtls/xray-core/transport"
	"github.com/xtls/xray-core/transport/internet/stat"
)

const userRouteQualifiedEmail = "Alice@example.test@landing-a;mode=us"

type userRouteQualificationLog struct {
	t     *testing.T
	level log.Severity
}

func (l userRouteQualificationLog) Handle(msg log.Message) { l.t.Log(msg.String()) }
func (l userRouteQualificationLog) Severity() log.Severity { return l.level }

func userRouteQualificationSyncLogs(t *testing.T) {
	t.Helper()
	level := log.GetSeverity()
	// The default async logger has channels created outside the synctest
	// bubble; starting its goroutine inside would prevent durable quiescence.
	log.RegisterHandler(userRouteQualificationLog{t: t, level: level})
	t.Cleanup(func() { log.ReplaceWithSeverityLogger(level) })
}

type userRouteQualificationProxy struct {
	proxy.UserManager
	get     func(context.Context, string) *protocol.MemoryUser
	process func(context.Context, net.Network, stat.Connection, routing.Dispatcher) error
	live    func() map[string]uint64
	closing func() map[string]uint64
}

func (*userRouteQualificationProxy) Network() []net.Network {
	return []net.Network{net.Network_TCP, net.Network_UNIX}
}

func (p *userRouteQualificationProxy) Process(ctx context.Context, network net.Network, conn stat.Connection, d routing.Dispatcher) error {
	return p.process(ctx, network, conn, d)
}

func (p *userRouteQualificationProxy) GetUser(ctx context.Context, email string) *protocol.MemoryUser {
	return p.get(ctx, email)
}

func (p *userRouteQualificationProxy) UserSessions() map[string]uint64 {
	if p.live != nil {
		return p.live()
	}
	return nil
}

func (*userRouteQualificationProxy) CloseUserSessions(func(string) bool) uint64 { return 0 }

func (*userRouteQualificationProxy) ClaimUserSessions(func(string) bool) []func() { return nil }

func (p *userRouteQualificationProxy) ClosingUserSessions() map[string]uint64 {
	if p.closing != nil {
		return p.closing()
	}
	return nil
}

func userRouteQualificationWorker(unix bool, p proxy.Inbound, d routing.Dispatcher) (*AlwaysOnInboundHandler, *streamOwnership, func(stat.Connection)) {
	epoch := new(session.LifecycleEpoch)
	w := &tcpWorker{ctx: context.Background(), address: net.LocalHostIP, proxy: p, dispatcher: d, ownership: streamOwnership{epoch: epoch}}
	selected, owner, callback := worker(w), &w.ownership, w.callback
	if unix {
		u := &dsWorker{ctx: context.Background(), address: net.DomainAddress("/synthetic-user-route.sock"), proxy: p, dispatcher: d, ownership: streamOwnership{epoch: epoch}}
		selected, owner, callback = u, &u.ownership, u.callback
	}
	h := &AlwaysOnInboundHandler{epoch: epoch, workers: []worker{selected}, proxy: p}
	return h, owner, callback
}

// Exercises the shared pre-bound User contract; concrete Hy2 transport types
// and their UDP/stream creation are qualified by the transport package.
type userRouteQualificationPrebound struct {
	stdnet.Conn
	before func()
	once   sync.Once
}

func (*userRouteQualificationPrebound) LocalAddr() net.Addr {
	return &net.TCPAddr{IP: net.LocalHostIP.IP(), Port: 1234}
}

func (*userRouteQualificationPrebound) RemoteAddr() net.Addr {
	return &net.TCPAddr{IP: net.LocalHostIP.IP(), Port: 5678}
}

func (c *userRouteQualificationPrebound) User() *protocol.MemoryUser {
	c.once.Do(func() {
		if c.before != nil {
			c.before()
		}
	})
	return &protocol.MemoryUser{Email: userRouteQualifiedEmail}
}

type userRouteQualificationBackend struct {
	outbound.Handler
	hits    atomic.Uint64
	bytes   atomic.Uint64
	entered chan struct{}
	release chan struct{}
}

func (*userRouteQualificationBackend) Tag() string { return "synthetic-backend" }

func (b *userRouteQualificationBackend) Dispatch(_ context.Context, link *transport.Link) {
	b.hits.Add(1)
	mb, err := link.Reader.ReadMultiBuffer()
	if err != nil {
		return
	}
	b.bytes.Add(uint64(mb.Len()))
	if err := link.Writer.WriteMultiBuffer(mb); err != nil {
		return
	}
	if b.entered != nil {
		close(b.entered)
		<-b.release
	}
}

type userRouteQualificationOutbounds struct {
	outbound.Manager
	backend *userRouteQualificationBackend
}

func (m *userRouteQualificationOutbounds) GetDefaultHandler() outbound.Handler { return m.backend }

func userRouteQualificationDispatcher(t *testing.T, backend *userRouteQualificationBackend) routing.Dispatcher {
	t.Helper()
	d := new(dispatcher.DefaultDispatcher)
	if err := d.Init(&dispatcher.Config{}, &userRouteQualificationOutbounds{backend: backend}, nil, policy.DefaultManager{}, nil); err != nil {
		t.Fatal(err)
	}
	return d
}

type userRouteQualificationDispatchGate struct {
	routing.Dispatcher
	entered chan struct{}
	release chan struct{}
}

func (d *userRouteQualificationDispatchGate) Dispatch(ctx context.Context, dest net.Destination) (*transport.Link, error) {
	close(d.entered)
	<-d.release
	return d.Dispatcher.Dispatch(ctx, dest)
}

func (d *userRouteQualificationDispatchGate) DispatchLink(ctx context.Context, dest net.Destination, link *transport.Link) error {
	close(d.entered)
	<-d.release
	return d.Dispatcher.DispatchLink(ctx, dest, link)
}

func userRouteQualificationExchange(ctx context.Context, d routing.Dispatcher, network net.Network, linked bool) error {
	dest := net.Destination{Network: network, Address: net.DomainAddress("backend.example.test"), Port: 443}
	if linked {
		return d.DispatchLink(ctx, dest, &transport.Link{Reader: buf.NewReader(bytes.NewReader([]byte("ping"))), Writer: buf.Discard})
	}
	link, err := d.Dispatch(ctx, dest)
	if err != nil {
		return err
	}
	defer common.Interrupt(link.Reader)
	defer common.Close(link.Writer)
	b := buf.New()
	b.WriteString("ping")
	if err := link.Writer.WriteMultiBuffer(buf.MultiBuffer{b}); err != nil {
		return err
	}
	mb, err := link.Reader.ReadMultiBuffer()
	if err != nil {
		return err
	}
	defer buf.ReleaseMulti(mb)
	payload := make([]byte, mb.Len())
	mb.Copy(payload)
	if string(payload) != "ping" {
		return fmt.Errorf("backend payload = %q", payload)
	}
	return nil
}

func userRouteQualificationZero(t *testing.T, h *AlwaysOnInboundHandler) {
	t.Helper()
	r := h.ConnectionsWithClosing()
	if !r.CloseStateAvailable || r.Counts != (ConnectionCounts{}) || r.Closing != 0 || len(r.ClosingUsers) != 0 || len(r.Users) != 0 {
		t.Fatalf("not a qualified zero: %+v", r)
	}
}

func TestUserRouteQualificationPublicationAndChildAdmission(t *testing.T) {
	userRouteQualificationSyncLogs(t)
	for _, unix := range []bool{false, true} {
		for _, prebound := range []bool{false, true} {
			for _, udp := range []bool{false, true} {
				if udp && !prebound {
					continue
				}
				for _, linked := range []bool{false, true} {
					for _, phase := range []string{"before-publication", "during-revalidation", "before-child"} {
						name := fmt.Sprintf("unix=%t/prebound=%t/udp=%t/link=%t/%s", unix, prebound, udp, linked, phase)
						t.Run(name, func(t *testing.T) {
							synctest.Test(t, func(t *testing.T) {
								entered, release := make(chan struct{}), make(chan struct{})
								var releaseOnce sync.Once
								defer releaseOnce.Do(func() { close(release) })
								barrier := func() { close(entered); <-release }
								user := &protocol.MemoryUser{Email: userRouteQualifiedEmail}
								var admitted atomic.Pointer[protocol.MemoryUser]
								admitted.Store(user)
								backend := new(userRouteQualificationBackend)
								underlying := userRouteQualificationDispatcher(t, backend)
								if phase == "before-child" {
									underlying = &userRouteQualificationDispatchGate{Dispatcher: underlying, entered: entered, release: release}
								}
								p := &userRouteQualificationProxy{get: func(_ context.Context, email string) *protocol.MemoryUser {
									if email != user.Email {
										t.Errorf("revalidation identity = %q", email)
									}
									current := admitted.Load()
									if phase == "during-revalidation" {
										barrier()
									}
									return current
								}}
								done := make(chan error, 1)
								p.process = func(ctx context.Context, network net.Network, _ stat.Connection, d routing.Dispatcher) error {
									if phase == "before-publication" && !prebound {
										barrier()
									}
									if (network == net.Network_UNIX) != unix {
										t.Errorf("worker network = %s", network)
									}
									in := session.InboundFromContext(ctx)
									in.User = &protocol.MemoryUser{Email: user.Email}
									if in.DispatchLifecycle == nil || in.LifecycleEpoch == nil {
										t.Error("worker omitted lifecycle ownership")
									}
									targetNetwork := net.Network_TCP
									if udp {
										targetNetwork = net.Network_UDP
									}
									err := userRouteQualificationExchange(ctx, d, targetNetwork, linked)
									done <- err
									return err
								}
								h, owner, callback := userRouteQualificationWorker(unix, p, underlying)
								server, peer := stdnet.Pipe()
								defer peer.Close()
								var conn stat.Connection = nonComparableConnection{Conn: server}
								if prebound {
									c := &userRouteQualificationPrebound{Conn: server}
									if phase == "before-publication" {
										c.before = barrier
									}
									conn = c
								}
								go callback(conn)
								<-entered
								if phase != "before-publication" {
									r := h.ConnectionsWithClosing()
									if !r.CloseStateAvailable || r.Users["alice@example.test@landing-a;mode=us"] == nil {
										t.Fatalf("binding not published before revalidation: %+v", r)
									}
								}
								admitted.Store(nil)
								closed, pending := h.CloseConnections(only(user.Email), time.Second)
								want := uint64(1)
								if phase == "before-publication" {
									want = 0
								}
								if closed.TCP != want || pending != 0 {
									t.Fatalf("close = %+v pending=%d, want %d", closed, pending, want)
								}
								if want != 0 {
									r := h.ConnectionsWithClosing()
									if !r.CloseStateAvailable || r.ClosingUsers[user.Email] != 1 {
										t.Fatalf("blocked validation/child disappeared: %+v", r)
									}
								}
								releaseOnce.Do(func() { close(release) })
								if err := <-done; err == nil {
									t.Fatal("revoked entry entered child dispatch")
								}
								synctest.Wait()
								if backend.hits.Load() != 0 || backend.bytes.Load() != 0 || len(owner.entries()) != 0 {
									t.Fatal("revoked entry forwarded payload or leaked ownership")
								}
								userRouteQualificationZero(t, h)
								if _, err := peer.Write([]byte("late")); err == nil {
									t.Fatal("old accepted socket forwarded after qualified zero")
								}
							})
						})
					}
				}
			}
		}
	}
}

func TestUserRouteQualificationActiveChildMustJoin(t *testing.T) {
	userRouteQualificationSyncLogs(t)
	for _, unix := range []bool{false, true} {
		for _, prebound := range []bool{false, true} {
			t.Run(fmt.Sprintf("unix=%t/prebound=%t", unix, prebound), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					backend := &userRouteQualificationBackend{entered: make(chan struct{}), release: make(chan struct{})}
					var release sync.Once
					defer release.Do(func() { close(backend.release) })
					user := &protocol.MemoryUser{Email: userRouteQualifiedEmail}
					p := &userRouteQualificationProxy{get: func(context.Context, string) *protocol.MemoryUser { return user }}
					done := make(chan error, 1)
					var captured context.Context
					var bound routing.Dispatcher
					p.process = func(ctx context.Context, _ net.Network, _ stat.Connection, d routing.Dispatcher) error {
						session.InboundFromContext(ctx).User = user
						captured, bound = ctx, d
						err := userRouteQualificationExchange(ctx, d, net.Network_TCP, false)
						done <- err
						return err
					}
					h, owner, callback := userRouteQualificationWorker(unix, p, userRouteQualificationDispatcher(t, backend))
					server, peer := stdnet.Pipe()
					defer peer.Close()
					var conn stat.Connection = nonComparableConnection{Conn: server}
					if prebound {
						conn = &userRouteQualificationPrebound{Conn: server}
					}
					callback(conn)
					<-backend.entered
					if err := <-done; err != nil {
						t.Fatal(err)
					}
					synctest.Wait()
					entries := owner.entries()
					if len(entries) != 1 {
						t.Fatal("Process retirement discarded its active child")
					}
					closed, pending := h.CloseConnections(only(user.Email), time.Second)
					if closed.TCP != 1 || pending != 0 {
						t.Fatalf("close=%+v pending=%d", closed, pending)
					}
					r := h.ConnectionsWithClosing()
					if !r.CloseStateAvailable || r.ClosingUsers[user.Email] != 1 || r.Counts.TCP != 0 {
						t.Fatalf("callback completion hid backend child: %+v", r)
					}
					if userRouteQualificationExchange(captured, bound, net.Network_TCP, true) == nil {
						t.Fatal("claimed entry admitted another child")
					}
					release.Do(func() { close(backend.release) })
					synctest.Wait()
					userRouteQualificationZero(t, h)
					if userRouteQualificationExchange(captured, bound, net.Network_TCP, false) == nil || backend.hits.Load() != 1 || backend.bytes.Load() != 4 {
						t.Fatal("old child forwarded after confirmation or backend oracle was bypassed")
					}
					if _, err := peer.Write([]byte("late")); err != io.ErrClosedPipe {
						t.Fatalf("old socket after confirmation: %v", err)
					}
				})
			})
		}
	}
}

func TestUserRouteQualificationClaimFencesUncancelledChild(t *testing.T) {
	userRouteQualificationSyncLogs(t)
	for _, unix := range []bool{false, true} {
		t.Run(fmt.Sprintf("unix=%t", unix), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				backend := new(userRouteQualificationBackend)
				gate := &userRouteQualificationDispatchGate{Dispatcher: userRouteQualificationDispatcher(t, backend), entered: make(chan struct{}), release: make(chan struct{})}
				var released sync.Once
				defer released.Do(func() { close(gate.release) })
				p := &userRouteQualificationProxy{get: func(context.Context, string) *protocol.MemoryUser {
					return &protocol.MemoryUser{Email: userRouteQualifiedEmail}
				}}
				started, done := make(chan context.Context, 1), make(chan error, 1)
				p.process = func(ctx context.Context, _ net.Network, _ stat.Connection, d routing.Dispatcher) error {
					session.InboundFromContext(ctx).User = &protocol.MemoryUser{Email: userRouteQualifiedEmail}
					started <- ctx
					err := userRouteQualificationExchange(ctx, d, net.Network_TCP, true)
					done <- err
					return err
				}
				h, owner, callback := userRouteQualificationWorker(unix, p, gate)
				server, peer := stdnet.Pipe()
				defer peer.Close()
				callback(&userRouteQualificationPrebound{Conn: server})
				ctx := <-started
				<-gate.entered
				claimed := owner.claim(only(userRouteQualifiedEmail))
				if len(claimed) != 1 || ctx.Err() != nil {
					t.Fatal("test must isolate the claim fence before context cancellation")
				}
				released.Do(func() { close(gate.release) })
				if err := <-done; err == nil || backend.hits.Load() != 0 {
					t.Fatal("claimed, uncancelled entry admitted a new Dispatcher child")
				}
				synctest.Wait()
				if r := h.ConnectionsWithClosing(); !r.CloseStateAvailable || r.ClosingUsers[userRouteQualifiedEmail] != 1 {
					t.Fatalf("retirement hid the unfinished close callback: %+v", r)
				}
				owner.closedEntry(claimed[0])
				userRouteQualificationZero(t, h)
			})
		})
	}
}

func TestUserRouteQualificationPreboundExactRevalidation(t *testing.T) {
	userRouteQualificationSyncLogs(t)
	for _, unix := range []bool{false, true} {
		for _, current := range []string{userRouteQualifiedEmail, "Alice@example.test@landing-a;mode=hk", "alice@example.test@landing-a;mode=us"} {
			t.Run(fmt.Sprintf("unix=%t/current=%s", unix, current), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					backend := new(userRouteQualificationBackend)
					var owner *streamOwnership
					p := &userRouteQualificationProxy{get: func(_ context.Context, email string) *protocol.MemoryUser {
						entries := owner.entries()
						if email != userRouteQualifiedEmail || len(entries) != 1 || entries[0].user() != userRouteQualifiedEmail {
							t.Error("exact pre-bound identity was not published before validation")
						}
						// A fresh allocation models a VR account copy, not pointer equality.
						return &protocol.MemoryUser{Email: current}
					}}
					done := make(chan error, 1)
					p.process = func(ctx context.Context, _ net.Network, _ stat.Connection, d routing.Dispatcher) error {
						session.InboundFromContext(ctx).User = &protocol.MemoryUser{Email: userRouteQualifiedEmail}
						err := userRouteQualificationExchange(ctx, d, net.Network_TCP, false)
						done <- err
						return err
					}
					h, registry, callback := userRouteQualificationWorker(unix, p, userRouteQualificationDispatcher(t, backend))
					owner = registry
					server, peer := stdnet.Pipe()
					defer peer.Close()
					callback(&userRouteQualificationPrebound{Conn: server})
					err := <-done
					if current == userRouteQualifiedEmail {
						if err != nil || backend.hits.Load() != 1 || backend.bytes.Load() != 4 {
							t.Fatalf("byte-identical account copy rejected: %v", err)
						}
					} else if err == nil || backend.hits.Load() != 0 || backend.bytes.Load() != 0 {
						t.Fatal("replacement or principal case-fold passed exact revalidation")
					}
					synctest.Wait()
					userRouteQualificationZero(t, h)
				})
			})
		}
	}
}
