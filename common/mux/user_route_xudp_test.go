package mux

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/features/routing"
	"github.com/xtls/xray-core/transport"
	"github.com/xtls/xray-core/transport/pipe"
)

type userRouteXUDPDispatcher struct {
	xudpStateDispatcher
	entered, release chan struct{}
	writes           atomic.Int32
}

type userRouteSlowXUDPWriter struct {
	entered, release chan struct{}
	once             sync.Once
}

func (w *userRouteSlowXUDPWriter) WriteMultiBuffer(mb buf.MultiBuffer) error {
	buf.ReleaseMulti(mb)
	return nil
}

func (w *userRouteSlowXUDPWriter) Close() error {
	w.once.Do(func() { close(w.entered) })
	<-w.release
	return nil
}

func TestUserRouteXUDPSlowCloseKeepsObligationWithoutHoldingLock(t *testing.T) {
	epoch := new(session.LifecycleEpoch)
	id := [8]byte{9, 2, 8, 3}
	input, _ := pipe.New(pipe.WithoutSizeLimit())
	writer := &userRouteSlowXUDPWriter{entered: make(chan struct{}), release: make(chan struct{})}
	x := &XUDP{GlobalID: id, user: "old@landing;mode=us", epoch: epoch, Status: Expiring, Mux: &Session{input: input, output: writer}}
	XUDPManager.Lock()
	XUDPManager.Map[id] = x
	XUDPManager.Unlock()
	closers := ClaimXUDPUsers(epoch, func(string) bool { return true })
	done := make(chan struct{})
	go func() { closers[0](); close(done) }()
	<-writer.entered
	read := make(chan map[string]uint64, 1)
	go func() { read <- XUDPClosingUsers(epoch) }()
	select {
	case users := <-read:
		if users[x.user] != 1 {
			t.Fatal("slow close hidden")
		}
	case <-time.After(time.Second):
		t.Fatal("network close held the global XUDP lock")
	}
	x.Interrupt() // An overlapping cleanup must not erase the first closer's obligation.
	if XUDPClosingUsers(epoch)[x.user] != 1 {
		t.Fatal("duplicate close falsely completed obligation")
	}
	close(writer.release)
	<-done
	if len(XUDPClosingUsers(epoch)) != 0 {
		t.Fatal("finished XUDP retained history")
	}
}

func TestUserRouteXUDPActiveAndDetachedClose(t *testing.T) {
	for _, detach := range []bool{false, true} {
		epoch := new(session.LifecycleEpoch)
		input, output := pipe.New(pipe.WithoutSizeLimit())
		end := &xudpEndWriter{done: make(chan struct{})}
		w := &ServerWorker{dispatcher: &xudpStateDispatcher{link: &transport.Link{Reader: input, Writer: buf.Discard}}, link: &transport.Link{Writer: end}, sessionManager: NewSessionManager()}
		id := [8]byte{9, 2, 8, 4}
		if detach {
			id[7] = 1
		}
		ctx := session.ContextWithInbound(context.Background(), &session.Inbound{Tag: "in", User: &protocol.MemoryUser{Email: "old@landing;mode=us"}, LifecycleEpoch: epoch})
		reader := &buf.BufferedReader{Reader: buf.NewReader(bytes.NewReader([]byte{0, 1, 7}))}
		if err := w.handleXUDP(ctx, &FrameMetadata{GlobalID: id, SessionID: 1, Target: net.UDPDestination(net.LocalHostIP, 123)}, reader); err != nil {
			t.Fatal(err)
		}
		if detach {
			w.sessionManager.Close()
			select {
			case <-end.done:
			case <-time.After(time.Second):
				t.Fatal("detachment stuck")
			}
		}
		closers := ClaimXUDPUsers(epoch, func(string) bool { return true })
		if len(closers) != 1 {
			t.Fatal("retained entry missing")
		}
		closers[0]()
		deadline := time.Now().Add(time.Second)
		for {
			XUDPManager.Lock()
			gone := XUDPManager.Map[id] == nil
			XUDPManager.Unlock()
			if gone {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("XUDP work did not join")
			}
			time.Sleep(time.Millisecond)
		}
		output.Close()
		w.sessionManager.Close()
	}
}

func (d *userRouteXUDPDispatcher) Dispatch(context.Context, net.Destination) (*transport.Link, error) {
	close(d.entered)
	<-d.release
	input, _ := pipe.New(pipe.WithoutSizeLimit())
	return &transport.Link{Reader: input, Writer: d}, nil
}

func (d *userRouteXUDPDispatcher) WriteMultiBuffer(mb buf.MultiBuffer) error {
	buf.ReleaseMulti(mb)
	d.writes.Add(1)
	return nil
}

func TestUserRouteXUDPClaimInitializing(t *testing.T) {
	epoch := new(session.LifecycleEpoch)
	ctx := session.ContextWithInbound(context.Background(), &session.Inbound{Tag: "in", User: &protocol.MemoryUser{Email: "Alice@landing;mode=us"}, LifecycleEpoch: epoch})
	d := &userRouteXUDPDispatcher{entered: make(chan struct{}), release: make(chan struct{})}
	w := &ServerWorker{dispatcher: d, sessionManager: NewSessionManager()}
	meta := &FrameMetadata{GlobalID: [8]byte{9, 2, 8, 1}, SessionID: 1, Target: net.UDPDestination(net.LocalHostIP, 123)}
	read := func() *buf.BufferedReader {
		return &buf.BufferedReader{Reader: buf.NewReader(bytes.NewReader([]byte{0, 1, 7}))}
	}
	done := make(chan error, 1)
	go func() { done <- w.handleXUDP(ctx, meta, read()) }()
	<-d.entered
	closers := ClaimXUDPUsers(epoch, func(user string) bool { return user == "Alice@landing;mode=us" })
	if len(closers) != 1 {
		t.Fatalf("initializing placeholder not claimed: %d", len(closers))
	}
	closers[0]()
	if count := XUDPClosingUsers(epoch)["Alice@landing;mode=us"]; count != 1 {
		t.Fatalf("initializer disappeared: %d", count)
	}
	if len(ClaimXUDPUsers(epoch, func(string) bool { return true })) != 0 {
		t.Fatal("overlapping claim counted twice")
	}
	close(d.release)
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("late initializer: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("initializer stuck")
	}
	if d.writes.Load() != 0 || len(XUDPClosingUsers(epoch)) != 0 {
		t.Fatal("late link forwarded or obligation leaked")
	}
}

func TestUserRouteXUDPCrossOwnerConflict(t *testing.T) {
	epoch := new(session.LifecycleEpoch)
	id := [8]byte{9, 2, 8, 2}
	x := &XUDP{GlobalID: id, user: "alice@landing;mode=us", ownerKey: "alice@landing;mode=us", inbound: "one", epoch: epoch, Status: Expiring}
	XUDPManager.Lock()
	XUDPManager.Map[id] = x
	XUDPManager.Unlock()
	t.Cleanup(func() { XUDPManager.Lock(); delete(XUDPManager.Map, id); XUDPManager.Unlock() })
	w := &ServerWorker{}
	for _, inbound := range []*session.Inbound{
		{Tag: "one", User: &protocol.MemoryUser{Email: "bob@landing;mode=us"}, LifecycleEpoch: epoch},
		{Tag: "two", User: &protocol.MemoryUser{Email: x.user}, LifecycleEpoch: epoch},
		{Tag: "one", User: &protocol.MemoryUser{Email: x.user}, LifecycleEpoch: new(session.LifecycleEpoch)},
	} {
		reader := &buf.BufferedReader{Reader: buf.NewReader(bytes.NewReader([]byte{0, 1, 7}))}
		err := w.handleXUDP(session.ContextWithInbound(context.Background(), inbound), &FrameMetadata{GlobalID: id, Target: net.UDPDestination(net.LocalHostIP, 123)}, reader)
		if !errors.Is(err, routing.ErrRouteDropped) {
			t.Fatalf("owner conflict admitted: %v", err)
		}
	}
	XUDPManager.Lock()
	preserved := XUDPManager.Map[id] == x && !x.closing
	XUDPManager.Unlock()
	if !preserved {
		t.Fatal("foreign owner evicted")
	}
}
