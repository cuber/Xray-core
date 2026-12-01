package inbound

import (
	"context"
	"fmt"
	stdnet "net"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/proxy"
	hy2account "github.com/xtls/xray-core/proxy/hysteria/account"
	"github.com/xtls/xray-core/proxy/vless"
)

type userRouteCostManager struct {
	proxy.Inbound
	proxy.UserManager
	lookup func(string) *protocol.MemoryUser
	calls  atomic.Uint64
}

func (m *userRouteCostManager) GetUser(_ context.Context, email string) *protocol.MemoryUser {
	m.calls.Add(1)
	return m.lookup(email)
}

type userRouteCostConn struct {
	stdnet.Conn
	prebound *protocol.MemoryUser
}

func (*userRouteCostConn) Close() error                 { return nil }
func (c *userRouteCostConn) User() *protocol.MemoryUser { return c.prebound }

func userRouteCostAccounts(t testing.TB, protocolName string, count int) (*userRouteCostManager, []*protocol.MemoryUser) {
	t.Helper()
	vlessUsers, hy2Users := new(vless.MemoryValidator), hy2account.NewValidator()
	m := &userRouteCostManager{}
	users := make([]*protocol.MemoryUser, count)
	for i := range users {
		email := fmt.Sprintf("user%03d@cost.invalid;mode=us", i)
		id := fmt.Sprintf("%08x-0000-4000-8000-%012x", i+1, i+1)
		var account protocol.Account
		var err error
		if protocolName == "vless" {
			account, err = (&vless.Account{Id: id, Encryption: "none"}).AsAccount()
		} else {
			account, err = (&hy2account.Account{Auth: id}).AsAccount()
		}
		if err != nil {
			t.Fatal(err)
		}
		users[i] = &protocol.MemoryUser{Email: email, Account: account}
		if protocolName == "vless" {
			err = vlessUsers.Add(users[i])
		} else {
			err = hy2Users.Add(users[i])
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if protocolName == "vless" {
		m.lookup = vlessUsers.GetByEmail
	} else {
		m.lookup = hy2Users.GetByEmail
	}
	return m, users
}

func userRouteCostEntry(owner *streamOwnership, user *protocol.MemoryUser, prebound bool) (context.Context, *acceptedConnection) {
	conn := &userRouteCostConn{}
	if prebound {
		conn.prebound = user
	}
	ctx, entry := owner.accept(context.Background(), conn)
	ctx = session.ContextWithInbound(ctx, &session.Inbound{
		Tag: "entry", User: user,
		DispatchLifecycle: entry, LifecycleEpoch: owner.epoch,
	})
	return ctx, entry
}

func TestUserRouteOwnershipLookupAndContentionMatrix(t *testing.T) {
	for _, protocolName := range []string{"vless", "hy2"} {
		for _, count := range []int{1, 20, 200} {
			t.Run(fmt.Sprintf("%s/accounts=%d", protocolName, count), func(t *testing.T) {
				m, users := userRouteCostAccounts(t, protocolName, count)
				w := &tcpWorker{ownership: streamOwnership{epoch: new(session.LifecycleEpoch)}}
				h := &AlwaysOnInboundHandler{proxy: m, workers: []worker{w}, epoch: w.ownership.epoch}
				pinned := make([]*acceptedConnection, count)
				for i, user := range users {
					ctx, entry := userRouteCostEntry(&w.ownership, user, protocolName == "hy2")
					pinned[i] = entry
					d := &boundDispatcher{entry: entry, manager: m, Dispatcher: new(fakeDispatcher)}
					for range 32 {
						if !entry.BeginDispatch() {
							t.Fatal("live child admission failed")
						}
						if _, err := d.Dispatch(ctx, net.TCPDestination(net.LocalHostIP, 443)); err != nil {
							t.Fatal(err)
						}
						entry.EndDispatch()
					}
				}
				if got := m.calls.Load(); got != uint64(count) {
					t.Fatalf("account lookups %d, want one per accepted object (%d), not one per child", got, count)
				}
				var wg sync.WaitGroup
				var bad atomic.Uint64
				var coherent atomic.Uint64
				wg.Add(5)
				for range 4 {
					go func() {
						defer wg.Done()
						for range 200 {
							r := h.ConnectionsWithClosing()
							if r.CloseStateAvailable {
								coherent.Add(1)
							}
							if r.CloseStateAvailable && r.Counts.TCP+r.Closing < uint64(count) {
								bad.Add(1)
							}
						}
					}()
				}
				go func() {
					defer wg.Done()
					for i := range 200 {
						_, entry := userRouteCostEntry(&w.ownership, users[i%count], true)
						if !entry.BeginDispatch() {
							bad.Add(1)
						}
						entry.EndDispatch()
						claimed := w.ownership.claim(func(email string) bool {
							return email == entry.user()
						})
						// Pinned objects are retained as closing obligations until the end.
						for _, item := range claimed {
							w.ownership.closedEntry(item)
						}
						w.ownership.retire(entry)
					}
				}()
				wg.Wait()
				stable := h.ConnectionsWithClosing()
				if !stable.CloseStateAvailable || stable.Counts.TCP+stable.Closing != uint64(count) ||
					len(stable.Users)+len(stable.ClosingUsers) != count {
					t.Fatalf("stable per-user obligations lost after contention: %+v", stable)
				}
				t.Logf("coherent reads under contention: %d/800; stable positive obligations: %d", coherent.Load(), stable.Counts.TCP+stable.Closing)
				// Claimed pinned objects remain visible until their cleanup finishes.
				if got := len(w.ownership.entries()); got != count {
					t.Fatalf("registry retained %d objects, want the %d pinned objects", got, count)
				}
				if bad.Load() != 0 {
					t.Fatalf("ownership reader/admission inconsistencies: %d", bad.Load())
				}
				for _, entry := range pinned {
					w.ownership.retire(entry)
				}
				w.ownership.running.Wait()
				if len(w.ownership.entries()) != 0 {
					t.Fatal("completed ownership registry retained history")
				}
			})
		}
	}
}

func TestUserRouteCachedChildNoAllocation(t *testing.T) {
	m, users := userRouteCostAccounts(t, "vless", 20)
	owner := &streamOwnership{epoch: new(session.LifecycleEpoch)}
	ctx, entry := userRouteCostEntry(owner, users[0], false)
	defer owner.retire(entry)
	d := &boundDispatcher{entry: entry, manager: m, Dispatcher: new(fakeDispatcher)}
	dest := net.TCPDestination(net.LocalHostIP, 443)
	if err := d.observe(ctx, dest); err != nil {
		t.Fatal(err)
	}
	allocs := testing.AllocsPerRun(1000, func() {
		if err := d.observe(ctx, dest); err != nil {
			panic(err)
		}
	})
	if allocs != 0 || m.calls.Load() != 1 {
		t.Fatalf("cached child allocated %v times or revalidated %d times", allocs, m.calls.Load())
	}
}

// Uses real protocol validators and ownership metadata, but no network or sleeps.
// "prebound" is the User() interface path, not a concrete QUIC stream benchmark.
func BenchmarkUserRouteOwnership(b *testing.B) {
	for _, protocolName := range []string{"vless", "hy2"} {
		for _, count := range []int{1, 20, 200} {
			for _, state := range []string{"lookup", "first-bind", "prebound", "cached-child"} {
				b.Run(fmt.Sprintf("%s/%d/%s", protocolName, count, state), func(b *testing.B) {
					m, users := userRouteCostAccounts(b, protocolName, count)
					owner := &streamOwnership{epoch: new(session.LifecycleEpoch)}
					ctx, entry := userRouteCostEntry(owner, users[count-1], state == "prebound")
					d := &boundDispatcher{entry: entry, manager: m, Dispatcher: new(fakeDispatcher)}
					dest := net.TCPDestination(net.LocalHostIP, 443)
					if state == "cached-child" {
						if err := d.observe(ctx, dest); err != nil {
							b.Fatal(err)
						}
					}
					b.ReportAllocs()
					for b.Loop() {
						if state == "lookup" {
							if m.lookup(users[count-1].Email) != users[count-1] {
								b.Fatal("missing real protocol account")
							}
							continue
						}
						if state != "cached-child" {
							d.validated.Store(false)
						}
						if state == "first-bind" {
							entry.email.Store(nil)
						}
						if err := d.observe(ctx, dest); err != nil {
							b.Fatal(err)
						}
						if !entry.BeginDispatch() {
							b.Fatal("child admission failed")
						}
						entry.EndDispatch()
					}
					owner.retire(entry)
				})
			}
		}
	}
}

// Measures ownership/report contention separately from protocol authentication.
func BenchmarkUserRouteOwnershipClosingContention(b *testing.B) {
	for _, count := range []int{1, 20, 200} {
		for _, closing := range []bool{false, true} {
			b.Run(fmt.Sprintf("accounts=%d/closing=%t", count, closing), func(b *testing.B) {
				m, users := userRouteCostAccounts(b, "vless", count)
				w := &tcpWorker{ownership: streamOwnership{epoch: new(session.LifecycleEpoch)}}
				h := &AlwaysOnInboundHandler{proxy: m, workers: []worker{w}, epoch: w.ownership.epoch}
				pinned := make([]*acceptedConnection, count)
				for i, user := range users {
					_, pinned[i] = userRouteCostEntry(&w.ownership, user, true)
					if !pinned[i].BeginDispatch() {
						b.Fatal("positive child admission failed")
					}
				}
				if closing {
					w.ownership.claim(func(string) bool { return true })
					// Callbacks and children deliberately remain pending throughout timing.
				}
				var operations, available atomic.Uint64
				temporary := &protocol.MemoryUser{Email: "churn@cost.invalid;mode=us"}
				b.ReportAllocs()
				b.ResetTimer()
				b.RunParallel(func(pb *testing.PB) {
					for pb.Next() {
						if operations.Add(1)%2 == 0 {
							r := h.ConnectionsWithClosing()
							if r.CloseStateAvailable {
								available.Add(1)
							}
						} else {
							_, entry := userRouteCostEntry(&w.ownership, temporary, true)
							w.ownership.claim(func(email string) bool { return email == temporary.Email })
							w.ownership.closedEntry(entry)
							w.ownership.retire(entry)
						}
					}
				})
				b.StopTimer()
				b.ReportMetric(float64(available.Load())/float64(max(1, operations.Load()/2)), "available/read")
				for _, entry := range pinned {
					entry.EndDispatch()
					w.ownership.closedEntry(entry)
					w.ownership.retire(entry)
				}
				w.ownership.running.Wait()
				if len(w.ownership.entries()) != 0 {
					b.Fatal("benchmark retained completed obligations")
				}
			})
		}
	}
}
