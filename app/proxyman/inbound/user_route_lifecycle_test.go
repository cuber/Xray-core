package inbound

import (
	"context"
	stdnet "net"
	"testing"
	"testing/synctest"
	"time"

	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/proxy"
)

type userRouteAdmissionManager struct {
	proxy.UserManager
	get func() *protocol.MemoryUser
}

func (m *userRouteAdmissionManager) GetUser(context.Context, string) *protocol.MemoryUser {
	return m.get()
}

func TestUserRoutePublicationAfterRemovalCannotDispatch(t *testing.T) {
	{
		server, client := stdnet.Pipe()
		owner := new(streamOwnership)
		ctx, entry := owner.accept(context.Background(), server)
		ctx = session.ContextWithInbound(ctx, &session.Inbound{User: &protocol.MemoryUser{Email: "old@landing;mode=us"}, DispatchLifecycle: entry})
		// Removal and a snapshot happen before this authenticated stream binds.
		if got := owner.claim(only("old@landing;mode=us")); len(got) != 0 {
			t.Fatal("unbound entry selected")
		}
		underlying := new(fakeDispatcher)
		d := &boundDispatcher{Dispatcher: underlying, entry: entry, manager: &userRouteAdmissionManager{get: func() *protocol.MemoryUser { return nil }}}
		dest := net.TCPDestination(net.LocalHostIP, 80)
		if _, err := d.Dispatch(ctx, dest); err == nil || underlying.dispatched.Load() != 0 {
			t.Fatal("removed identity forwarded after late publication")
		}
		owner.retire(entry)
		client.Close()
	}
}

func TestUserRouteClaimDuringRevalidation(t *testing.T) {
	server, client := stdnet.Pipe()
	defer client.Close()
	owner := new(streamOwnership)
	ctx, entry := owner.accept(context.Background(), server)
	user := &protocol.MemoryUser{Email: "old@landing;mode=us"}
	ctx = session.ContextWithInbound(ctx, &session.Inbound{User: user, DispatchLifecycle: entry})
	entered, release := make(chan struct{}), make(chan struct{})
	underlying := new(fakeDispatcher)
	d := &boundDispatcher{Dispatcher: underlying, entry: entry, manager: &userRouteAdmissionManager{get: func() *protocol.MemoryUser { close(entered); <-release; return user }}}
	done := make(chan error, 1)
	go func() { _, err := d.Dispatch(ctx, net.TCPDestination(net.LocalHostIP, 80)); done <- err }()
	<-entered
	if len(owner.claim(only(user.Email))) != 1 {
		t.Fatal("published binding missed by close")
	}
	close(release)
	if err := <-done; err == nil || underlying.dispatched.Load() != 0 {
		t.Fatal("claimed identity entered child work")
	}
	owner.closedEntry(entry)
	owner.retire(entry)
}

func TestUserRouteClosingWaitsForChildrenAndCallback(t *testing.T) {
	for _, retireFirst := range []bool{false, true} {
		t.Run(map[bool]string{false: "callback-first", true: "retire-first"}[retireFirst], func(t *testing.T) {
			epoch := new(session.LifecycleEpoch)
			owner := &streamOwnership{epoch: epoch}
			server, client := stdnet.Pipe()
			defer client.Close()
			_, entry := owner.accept(context.Background(), server)
			entry.bind("Alice@landing;mode=us")
			if !entry.BeginDispatch() {
				t.Fatal("child admission")
			}
			claimed := owner.claim(only(entry.user()))
			if len(claimed) != 1 || entry.BeginDispatch() {
				t.Fatal("claim failed to fence child admission")
			}
			if retireFirst {
				owner.retire(entry)
			} else {
				owner.closedEntry(entry)
			}
			if len(owner.entries()) != 1 {
				t.Fatal("first completion hid obligation")
			}
			entry.EndDispatch()
			if len(owner.entries()) != 1 {
				t.Fatal("child exit hid unfinished callback or object")
			}
			if retireFirst {
				owner.closedEntry(entry)
			} else {
				owner.retire(entry)
			}
			if len(owner.entries()) != 0 {
				t.Fatal("completed obligation leaked")
			}
		})
	}
}

func TestUserRouteClosingRemainsVisibleAcrossRepeatedClose(t *testing.T) {
	synctest.Test(t, testUserRouteClosingRemainsVisibleAcrossRepeatedClose)
}

func testUserRouteClosingRemainsVisibleAcrossRepeatedClose(t *testing.T) {
	epoch := new(session.LifecycleEpoch)
	w := &tcpWorker{ownership: streamOwnership{epoch: epoch}}
	h := &AlwaysOnInboundHandler{workers: []worker{w}, epoch: epoch}
	server, client := stdnet.Pipe()
	defer client.Close()
	conn := &blockingClose{Conn: server, release: make(chan struct{})}
	_, entry := w.ownership.accept(context.Background(), conn)
	entry.bind("Alice@landing;mode=us")
	closed, pending := h.CloseConnections(only(entry.user()), time.Millisecond)
	if closed.TCP != 1 || pending != 1 {
		t.Fatalf("first close %+v pending %d", closed, pending)
	}
	// Retire without closing the test connection a second time; its first Close is blocked.
	epoch.BeginMutation()
	w.ownership.mu.Lock()
	entry.retiring, entry.retired = true, true
	w.ownership.finishLocked(entry)
	w.ownership.mu.Unlock()
	epoch.EndMutation()
	if again, pending := h.CloseConnections(only(entry.user()), time.Millisecond); again.TCP != 0 || pending != 0 {
		t.Fatal("repeated close counted callback twice")
	}
	r := h.ConnectionsWithClosing()
	if r.ClosingUsers[entry.user()] != 1 {
		t.Fatalf("repeated close falsely implied completion: %+v", r.ClosingUsers)
	}
	close(conn.release)
	synctest.Wait()
	if len(w.ownership.entries()) != 0 {
		t.Fatal("callback obligation leaked")
	}
}
