package inbound

import (
	"bytes"
	"context"
	stdnet "net"
	"sync"
	"testing"
	"time"

	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/log"
	"github.com/xtls/xray-core/transport"
)

func TestUserRouteBoundCachedCancellation(t *testing.T) {
	log.RegisterHandler(userRouteBoundPairedLog{})
	f := newUserRouteBoundPairedFixture(t, 1, 20, "legacy_only")
	ctx, cancel := context.WithCancel(f.capture.ctx)
	cancel()
	link := &transport.Link{Reader: buf.NewReader(bytes.NewReader(f.payload)), Writer: buf.Discard}
	if err := f.capture.dispatch.DispatchLink(ctx, f.target, link); err == nil {
		t.Fatal("cached binding forwarded an already-canceled child")
	}
	if f.chosen.hits != 0 || f.wrong.hits != 0 {
		t.Fatal("canceled child reached a backend")
	}
	if err := f.dispatch(); err != nil {
		t.Fatal(err)
	}
	f.requirePayload(t, 1)
}

func TestUserRouteLiveChildDoesNotLockRegistry(t *testing.T) {
	owner := new(streamOwnership)
	server, client := stdnet.Pipe()
	defer client.Close()
	_, entry := owner.accept(context.Background(), server)
	owner.mu.Lock()
	done := make(chan bool, 1)
	go func() {
		ok := entry.BeginDispatch()
		if ok {
			entry.EndDispatch()
		}
		done <- ok
	}()
	select {
	case ok := <-done:
		owner.mu.Unlock()
		if !ok {
			t.Fatal("live connection rejected a child")
		}
	case <-time.After(time.Second):
		owner.mu.Unlock()
		<-done
		t.Fatal("live child waited for the control-plane registry lock")
	}
	owner.retire(entry)
}

func TestUserRouteAdmissionGateCannotReopen(t *testing.T) {
	for _, closeBy := range []string{"retire", "claim", "stop"} {
		t.Run(closeBy, func(t *testing.T) {
			owner := new(streamOwnership)
			server, client := stdnet.Pipe()
			defer client.Close()
			_, entry := owner.accept(context.Background(), server)
			entry.bind("alice@landing;mode=us")
			stale := entry.dispatchState.Load()
			if !entry.BeginDispatch() || !entry.BeginDispatch() {
				t.Fatal("initial child admission failed")
			}
			switch closeBy {
			case "retire":
				owner.retire(entry)
				// A naturally retired object with children remains claimable.
				if len(owner.claim(only(entry.user()))) != 1 {
					t.Fatal("natural retirement hid an outstanding obligation")
				}
			case "claim":
				if len(owner.claim(only(entry.user()))) != 1 {
					t.Fatal("claim missed the connection")
				}
				owner.retire(entry)
			case "stop":
				if err := owner.stop(); err != nil {
					t.Fatal(err)
				}
				owner.retire(entry)
			}
			owner.closedEntry(entry)
			if entry.BeginDispatch() || entry.dispatchState.CompareAndSwap(stale, stale+1) {
				t.Fatal("late admission reopened a closed gate")
			}
			entry.EndDispatch()
			if len(owner.entries()) != 1 {
				t.Fatal("first child hid the second child")
			}
			entry.EndDispatch()
			if len(owner.entries()) != 0 || entry.BeginDispatch() {
				t.Fatal("last child did not finish, or reused entry reopened")
			}
		})
	}
}

func TestUserRouteAdmissionConcurrentClose(t *testing.T) {
	for range 100 {
		owner := new(streamOwnership)
		server, client := stdnet.Pipe()
		_, entry := owner.accept(context.Background(), server)
		entry.bind("alice@landing;mode=us")
		start := make(chan struct{})
		var workers sync.WaitGroup
		for range 16 {
			workers.Go(func() {
				<-start
				for range 16 {
					if entry.BeginDispatch() {
						entry.EndDispatch()
					}
				}
			})
		}
		close(start)
		owner.claim(only(entry.user()))
		owner.retire(entry)
		owner.closedEntry(entry)
		workers.Wait()
		if len(owner.entries()) != 0 || entry.dispatchState.Load() != dispatchClosed || entry.BeginDispatch() {
			t.Fatal("concurrent completion leaked or reopened the connection")
		}
		client.Close()
	}
}
