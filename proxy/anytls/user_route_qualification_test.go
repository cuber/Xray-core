package anytls

import (
	"context"
	"crypto/sha256"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/features/policy"
)

type userRouteQualificationCloseGate struct {
	net.Conn
	entered, release chan struct{}
	enteredOnce      sync.Once
	released         sync.Once
	finished         atomic.Bool
}

func (c *userRouteQualificationCloseGate) Close() error {
	c.enteredOnce.Do(func() { close(c.entered) })
	<-c.release
	err := c.Conn.Close()
	c.finished.Store(true)
	return err
}

func (c *userRouteQualificationCloseGate) releaseClose() {
	c.released.Do(func() { close(c.release) })
}

// This is the real protocol admission/removal boundary, not a TLS listener or
// an inbound worker test. Process's private outer ownership is qualified by
// separate generic worker and native eventual-removal tests.
func TestUserRouteQualificationAnyTLSAutomaticRemoveProtocolBoundary(t *testing.T) {
	for _, childFirst := range []bool{false, true} {
		name := "callback-first"
		if childFirst {
			name = "child-first"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				const old = "Alice@example.test@landing-a;mode=us"
				const control = "Bob@example.test@landing-b;mode=us"
				s, err := newServer(&ServerConfig{Users: []*protocol.User{
					testUser(old, "synthetic-alice-password"), testUser(control, "synthetic-bob-password"),
				}}, policy.DefaultManager{})
				if err != nil {
					t.Fatal(err)
				}
				defer s.Close()
				server, peer := net.Pipe()
				defer peer.Close()
				gate := &userRouteQualificationCloseGate{Conn: server, entered: make(chan struct{}), release: make(chan struct{})}
				defer gate.releaseClose()
				childRelease, childDone := make(chan struct{}), make(chan struct{})
				var childReleased sync.Once
				releaseChild := func() { childReleased.Do(func() { close(childRelease) }) }
				defer releaseChild()
				register := func(conn net.Conn, password string) (context.Context, *connection) {
					t.Helper()
					ctx, cancel := context.WithCancel(context.Background())
					c := &connection{Conn: conn, ctx: ctx, cancel: cancel}
					ctx = context.WithValue(ctx, connectionKey{}, c)
					s.mu.Lock()
					s.connections[c] = struct{}{}
					s.mu.Unlock()
					hash := sha256.Sum256([]byte(password))
					if _, ok := s.authenticate(ctx, hash[:]); !ok || !s.openStream(ctx) {
						t.Fatal("positive protocol authentication/stream admission failed")
					}
					return ctx, c
				}
				ctx, active := register(gate, "synthetic-alice-password")
				bobServer, bobPeer := net.Pipe()
				defer bobPeer.Close()
				controlCtx, bystander := register(bobServer, "synthetic-bob-password")
				go func() { <-childRelease; s.closeStream(ctx); close(childDone) }()
				removed := make(chan error, 1)
				go func() { removed <- s.RemoveUser(context.Background(), old) }()
				<-gate.entered
				assertProtocolOwned := func(wantStreams int) {
					t.Helper()
					synctest.Wait()
					if !s.mu.TryLock() {
						t.Fatal("automatic close holds the AnyTLS user/connection registry lock")
					}
					_, activePresent := s.connections[active]
					_, bystanderPresent := s.connections[bystander]
					valid := activePresent && bystanderPresent && active.user != nil && active.user.revoked &&
						active.user.user.Email == old && active.streams == wantStreams && active.user.sessions == 1 &&
						bystander.user != nil && !bystander.user.revoked && bystander.user.user.Email == control &&
						bystander.streams == 1 && s.activeStreams == wantStreams+1
					s.mu.Unlock()
					if !valid || ctx.Err() == nil || controlCtx.Err() != nil {
						t.Fatal("blocked automatic removal lost exact protocol ownership or touched the other user")
					}
					if s.GetUser(context.Background(), old) != nil || s.openStream(ctx) {
						t.Fatal("revoked protocol identity admitted another stream")
					}
					if !s.openStream(controlCtx) {
						t.Fatal("blocked old close stopped unrelated protocol admission")
					}
					s.closeStream(controlCtx)
				}
				assertProtocolOwned(1)
				if gate.finished.Load() {
					t.Fatal("close callback finished before its gate was released")
				}
				if childFirst {
					releaseChild()
					<-childDone
					assertProtocolOwned(0)
					gate.releaseClose()
					if err := <-removed; err != nil {
						t.Fatal(err)
					}
				} else {
					gate.releaseClose()
					if err := <-removed; err != nil {
						t.Fatal(err)
					}
					assertProtocolOwned(1)
					releaseChild()
					<-childDone
				}
				assertProtocolOwned(0)
				if !gate.finished.Load() {
					t.Fatal("removal acknowledged before its close callback finished")
				}
				s.closeStream(controlCtx)
				// No Process goroutine was started: retire the fixture's manual
				// registrations explicitly, without claiming outer-worker C4 proof.
				s.mu.Lock()
				delete(s.connections, active)
				delete(s.connections, bystander)
				active.user.sessions--
				bystander.user.sessions--
				remaining := s.activeStreams
				s.mu.Unlock()
				if remaining != 0 {
					t.Fatal("completed protocol children leaked their stream accounting")
				}
				active.cancel()
				bystander.cancel()
				bobServer.Close()
			})
		})
	}
}
