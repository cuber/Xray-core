package inbound

import (
	"bytes"
	"context"
	"fmt"
	"io"
	stdnet "net"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xtls/xray-core/app/dispatcher"
	"github.com/xtls/xray-core/app/proxyman"
	_ "github.com/xtls/xray-core/app/proxyman/outbound"
	"github.com/xtls/xray-core/app/router"
	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/geodata"
	"github.com/xtls/xray-core/common/log"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/dns"
	"github.com/xtls/xray-core/features/outbound"
	"github.com/xtls/xray-core/features/routing"
	"github.com/xtls/xray-core/proxy"
	"github.com/xtls/xray-core/proxy/vless"
	vlessin "github.com/xtls/xray-core/proxy/vless/inbound"
	"github.com/xtls/xray-core/transport"
	"github.com/xtls/xray-core/transport/internet/stat"
)

// This file is independently copyable, unchanged, to control 0f58b539. It uses
// real Core/handler construction and the worker's callback-created dispatcher,
// not a literal binding wrapper or a zero-value ownership registry. Nothing is
// started or listened on. Process only supplies a workload, not protocol auth.
// Pair legacy_only/typed_unvisited/legacy_*/literal_* across both trees; typed_late
// and typed_dns require the feature and are candidate-only semantic workloads.
// The 5% CPU budget applies to legacy_only, typed_unvisited, legacy_late and
// legacy_dns, all with unstructured input. Attribute-bearing short-hit CPU is
// observational, not a 5% gate. Allocation pairs still require zero additions.
// The paired runner may assert the observed control/candidate setup difference
// with XRAY_BOUND_PAIRED_EXPECT_SETUP_LOOKUPS=0 / =1. This changes only assertions,
// never the measured request path. Without it, the result reports the observation.

type userRouteBoundPairedLog struct{}

func (userRouteBoundPairedLog) Handle(log.Message)     {}
func (userRouteBoundPairedLog) Severity() log.Severity { return log.Severity_Error }

type userRouteBoundPairedDNS struct {
	dns.Client
	calls uint64
}

func (d *userRouteBoundPairedDNS) LookupIP(string, dns.IPOption) ([]xnet.IP, uint32, error) {
	d.calls++
	return []xnet.IP{{198, 51, 100, 9}}, 120, nil
}

type userRouteBoundPairedBackend struct {
	tag           string
	hits          uint64
	read, written uint64
	err           error
}

func (h *userRouteBoundPairedBackend) Tag() string                        { return h.tag }
func (*userRouteBoundPairedBackend) Start() error                         { return nil }
func (*userRouteBoundPairedBackend) Close() error                         { return nil }
func (*userRouteBoundPairedBackend) SenderSettings() *serial.TypedMessage { return nil }
func (*userRouteBoundPairedBackend) ProxySettings() *serial.TypedMessage  { return nil }

func (h *userRouteBoundPairedBackend) Dispatch(_ context.Context, link *transport.Link) {
	h.hits++
	mb, err := link.Reader.ReadMultiBuffer()
	if err != nil {
		h.err = err
		buf.ReleaseMulti(mb)
		return
	}
	n := uint64(mb.Len())
	h.read += n
	if n != 4 {
		h.err = fmt.Errorf("backend read %d bytes, want 4", n)
		buf.ReleaseMulti(mb)
		return
	}
	var payload [4]byte
	if mb.Copy(payload[:]) != len(payload) || !bytes.Equal(payload[:], []byte("ping")) {
		h.err = fmt.Errorf("backend received a different payload")
		buf.ReleaseMulti(mb)
		return
	}
	if err := link.Writer.WriteMultiBuffer(mb); err != nil {
		h.err = err
		return
	}
	h.written += n
}

type userRouteBoundPairedCapture struct {
	ctx      context.Context
	dispatch routing.Dispatcher
	err      error
}

type userRouteBoundPairedInbound struct {
	proxy.Inbound
	proxy.UserManager
	user     *protocol.MemoryUser
	lookups  atomic.Uint64
	ready    chan userRouteBoundPairedCapture
	finish   chan struct{}
	release  sync.Once
	finished chan struct{}
}

func (p *userRouteBoundPairedInbound) GetUser(ctx context.Context, email string) *protocol.MemoryUser {
	p.lookups.Add(1)
	return p.UserManager.GetUser(ctx, email)
}

func (p *userRouteBoundPairedInbound) Process(ctx context.Context, _ xnet.Network, _ stat.Connection, d routing.Dispatcher) error {
	defer close(p.finished)
	in := session.InboundFromContext(ctx)
	if in == nil {
		p.ready <- userRouteBoundPairedCapture{err: fmt.Errorf("worker did not provide inbound context")}
		return nil
	}
	in.User = p.user
	p.ready <- userRouteBoundPairedCapture{ctx: ctx, dispatch: d}
	select {
	case <-p.finish:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *userRouteBoundPairedInbound) releaseProcess() {
	p.release.Do(func() { close(p.finish) })
}

// Only supplies the callback's address/Close contract. Actual measured payload
// crosses transport.Link and the real synchronous Dispatcher/Router, not this conn.
type userRouteBoundPairedConn struct{}

func (*userRouteBoundPairedConn) Read([]byte) (int, error)  { return 0, io.EOF }
func (*userRouteBoundPairedConn) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
func (*userRouteBoundPairedConn) Close() error              { return nil }
func (*userRouteBoundPairedConn) LocalAddr() stdnet.Addr {
	return &stdnet.TCPAddr{IP: stdnet.IPv4(127, 0, 0, 1), Port: 443}
}

func (*userRouteBoundPairedConn) RemoteAddr() stdnet.Addr {
	return &stdnet.TCPAddr{IP: stdnet.IPv4(127, 0, 0, 1), Port: 12345}
}
func (*userRouteBoundPairedConn) SetDeadline(time.Time) error      { return nil }
func (*userRouteBoundPairedConn) SetReadDeadline(time.Time) error  { return nil }
func (*userRouteBoundPairedConn) SetWriteDeadline(time.Time) error { return nil }

type userRouteBoundPairedFixture struct {
	capture userRouteBoundPairedCapture
	proxy   *userRouteBoundPairedInbound
	chosen  *userRouteBoundPairedBackend
	wrong   *userRouteBoundPairedBackend
	dns     *userRouteBoundPairedDNS
	target  xnet.Destination
	payload []byte
	setup   uint64
	rules   int
	wantDNS uint64
}

func userRouteBoundPairedRules(count int, kind string) (*router.Config, string, uint64) {
	rule := func(user string) *router.RoutingRule {
		return &router.RoutingRule{UserEmail: []string{user}, TargetTag: &router.RoutingRule_Tag{Tag: "selected"}}
	}
	config := new(router.Config)
	identity := "Fixture@synthetic.example"
	var dnsPerRequest uint64
	switch kind {
	case "legacy_only":
		config.Rule = []*router.RoutingRule{rule("domain:synthetic.example")}
	case "typed_unvisited":
		config.Rule = []*router.RoutingRule{rule("domain:synthetic.example")}
		for i := range count {
			config.Rule = append(config.Rule, rule(fmt.Sprintf("landing:unused%03d.invalid;attr:mode=us", i)))
		}
	case "legacy_late", "legacy_dns", "literal_late", "typed_late", "literal_dns", "typed_dns":
		if kind != "legacy_late" && kind != "legacy_dns" {
			identity += ";mode=us"
		}
		typed := kind == "typed_late" || kind == "typed_dns"
		for i := 0; i < count-1; i++ {
			user := fmt.Sprintf("miss%03d@unused.invalid", i)
			if typed {
				user = fmt.Sprintf("landing:unused%03d.invalid;attr:mode=us", i)
			}
			config.Rule = append(config.Rule, rule(user))
		}
		last := rule(identity)
		if typed {
			last.UserEmail = []string{"landing:synthetic.example;attr:mode=us"}
		}
		if kind == "legacy_dns" || kind == "literal_dns" || kind == "typed_dns" {
			config.DomainStrategy = router.Config_IpIfNonMatch
			last.Ip = []*geodata.IPRule{{Value: &geodata.IPRule_Custom{Custom: &geodata.CIDRRule{
				Cidr: &geodata.CIDR{Ip: []byte{198, 51, 100, 9}, Prefix: 32},
			}}}}
			dnsPerRequest = 1
		}
		config.Rule = append(config.Rule, last)
	default:
		panic("unknown bound paired workload: " + kind)
	}
	return config, identity, dnsPerRequest
}

func newUserRouteBoundPairedFixture(tb testing.TB, count, accounts int, kind string) *userRouteBoundPairedFixture {
	tb.Helper()
	config, identity, wantDNS := userRouteBoundPairedRules(count, kind)
	instance, err := core.New(&core.Config{App: []*serial.TypedMessage{
		serial.ToTypedMessage(&proxyman.InboundConfig{}),
		serial.ToTypedMessage(&proxyman.OutboundConfig{}),
		serial.ToTypedMessage(&router.Config{}),
		serial.ToTypedMessage(&dispatcher.Config{}),
	}})
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() {
		if err := instance.Close(); err != nil {
			tb.Error(err)
		}
	})
	ctx := context.WithValue(context.Background(), core.XrayKey(1), instance)
	outputs := instance.GetFeature(outbound.ManagerType()).(outbound.Manager)
	d := instance.GetFeature(routing.DispatcherType()).(*dispatcher.DefaultDispatcher)
	r := instance.GetFeature(routing.RouterType()).(*router.Router)
	f := &userRouteBoundPairedFixture{
		chosen: &userRouteBoundPairedBackend{tag: "selected"},
		wrong:  &userRouteBoundPairedBackend{tag: "wrong-default"}, dns: new(userRouteBoundPairedDNS),
		target:  xnet.TCPDestination(xnet.DomainAddress("dispatch.synthetic.example"), 443),
		payload: []byte("ping"), rules: len(config.Rule), wantDNS: wantDNS,
	}
	// The first real outbound is deliberately wrong, so missing the route cannot pass.
	for _, backend := range []*userRouteBoundPairedBackend{f.wrong, f.chosen} {
		if err := outputs.AddHandler(ctx, backend); err != nil {
			tb.Fatal(err)
		}
	}
	// Rebind the initialized, unstarted Core's real Router to the bounded resolver.
	// No system DNS, dialing or asynchronous backend work enters the measured path.
	if err := r.Init(ctx, config, f.dns, outputs, d); err != nil {
		tb.Fatal(err)
	}
	users := make([]*protocol.User, accounts)
	for i := range users {
		email := fmt.Sprintf("peer%03d@synthetic.example", i)
		if i == 0 {
			email = identity
		}
		users[i] = &protocol.User{Email: email, Account: serial.ToTypedMessage(&vless.Account{
			Id: fmt.Sprintf("%08x-0000-4000-8000-%012x", i+1, i+1), Encryption: "none",
		})}
	}
	handler, err := NewAlwaysOnInboundHandler(ctx, "bound-paired", &proxyman.ReceiverConfig{
		Listen:   xnet.NewIPOrDomain(xnet.LocalHostIP),
		PortList: &xnet.PortList{Range: []*xnet.PortRange{{From: 443, To: 443}}},
	}, &vlessin.Config{Users: users, Decryption: "none"})
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() {
		if err := handler.Close(); err != nil {
			tb.Error(err)
		}
	})
	native, ok := handler.GetInbound().(*vlessin.Handler)
	if !ok || native.GetUsersCount(ctx) != int64(accounts) {
		tb.Fatalf("handler did not construct %d real VLESS accounts", accounts)
	}
	user := native.GetUser(ctx, identity)
	if user == nil || user.Email != identity {
		tb.Fatal("real VLESS validator did not retain the exact fixture identity")
	}
	f.proxy = &userRouteBoundPairedInbound{
		Inbound: native, UserManager: native, user: user,
		ready: make(chan userRouteBoundPairedCapture, 1), finish: make(chan struct{}), finished: make(chan struct{}),
	}
	tb.Cleanup(f.proxy.releaseProcess)
	if len(handler.workers) != 1 {
		tb.Fatalf("expected one constructor-created worker, got %d", len(handler.workers))
	}
	w, ok := handler.workers[0].(*tcpWorker)
	if !ok {
		tb.Fatalf("constructor created %T, want tcpWorker", handler.workers[0])
	}
	// Override only Process and count its real UserManager delegation. All ownership,
	// runtime dispatcher construction, mux wrapping and current lifecycle state stay native.
	w.proxy = f.proxy
	w.callback(&userRouteBoundPairedConn{})
	select {
	case f.capture = <-f.proxy.ready:
	case <-time.After(5 * time.Second):
		tb.Fatal("runtime worker did not enter persistent Process")
	}
	if f.capture.err != nil {
		tb.Fatal(f.capture.err)
	}
	if _, ok := f.capture.dispatch.(*boundDispatcher); !ok {
		tb.Fatalf("worker supplied %T instead of its binding dispatcher", f.capture.dispatch)
	}
	if err := f.dispatch(); err != nil {
		tb.Fatal(err)
	}
	f.requirePayload(tb, 1)
	f.setup = f.proxy.lookups.Load()
	if f.setup > 1 {
		tb.Fatalf("first dispatch did %d account checks, want control=0 or candidate=1", f.setup)
	}
	if expected := os.Getenv("XRAY_BOUND_PAIRED_EXPECT_SETUP_LOOKUPS"); expected != "" {
		if expected != "0" && expected != "1" {
			tb.Fatal("XRAY_BOUND_PAIRED_EXPECT_SETUP_LOOKUPS must be 0 or 1")
		}
		if fmt.Sprint(f.setup) != expected {
			tb.Fatalf("runtime setup lookups=%d, expected %s", f.setup, expected)
		}
	}
	f.chosen.hits, f.chosen.read, f.chosen.written, f.dns.calls = 0, 0, 0, 0
	return f
}

func (f *userRouteBoundPairedFixture) dispatch() error {
	link := &transport.Link{Reader: buf.NewReader(bytes.NewReader(f.payload)), Writer: buf.Discard}
	return f.capture.dispatch.DispatchLink(f.capture.ctx, f.target, link)
}

func (f *userRouteBoundPairedFixture) requirePayload(tb testing.TB, count uint64) {
	tb.Helper()
	select {
	case <-f.proxy.finished:
		tb.Fatal("persistent worker Process retired during the measured workload")
	default:
	}
	if err := f.capture.ctx.Err(); err != nil {
		tb.Fatalf("captured worker context was canceled: %v", err)
	}
	if f.chosen.hits != count || f.chosen.read != 4*count || f.chosen.written != 4*count || f.chosen.err != nil || f.wrong.hits != 0 {
		tb.Fatalf("wrong bound route/payload: selected=%+v default=%+v requests=%d", f.chosen, f.wrong, count)
	}
	if f.dns.calls != f.wantDNS*count {
		tb.Fatalf("bound DNS calls=%d, want %d", f.dns.calls, f.wantDNS*count)
	}
}

// The semantic check also compiles/runs unchanged on the frozen control. It
// intentionally does not ask an old Router to interpret typed matching clauses.
func TestUserRouteBoundPairedFixture(t *testing.T) {
	log.RegisterHandler(userRouteBoundPairedLog{})
	for _, kind := range []string{"legacy_only", "typed_unvisited", "legacy_late", "legacy_dns", "literal_late", "literal_dns"} {
		for _, rules := range []int{1, 8, 64, 512} {
			t.Run(fmt.Sprintf("%s/R=%d", kind, rules), func(t *testing.T) {
				f := newUserRouteBoundPairedFixture(t, rules, 20, kind)
				for range 4 {
					if err := f.dispatch(); err != nil {
						t.Fatal(err)
					}
				}
				f.requirePayload(t, 4)
				if got := f.proxy.lookups.Load(); got != f.setup {
					t.Fatalf("cached route repeated account checks: setup=%d total=%d", f.setup, got)
				}
			})
		}
	}
}

// Hot loop: callback-created boundDispatcher -> normal mux -> DefaultDispatcher
// -> real Router -> synchronous four-byte backend. One captured context/dispatcher
// stays live, without per-operation channels, sockets, sleeps or goroutine starts.
// Setup/authentication/first binding are outside timing and reported separately;
// this is the cached-child whole-path budget, not first-connection throughput.
func BenchmarkUserRouteBoundPaired(b *testing.B) {
	log.RegisterHandler(userRouteBoundPairedLog{})
	for _, kind := range []string{"legacy_only", "typed_unvisited", "legacy_late", "legacy_dns", "literal_late", "typed_late", "literal_dns", "typed_dns"} {
		for _, rules := range []int{1, 8, 64, 512} {
			for _, accounts := range []int{1, 20, 200} {
				b.Run(fmt.Sprintf("%s/R=%d/accounts=%d", kind, rules, accounts), func(b *testing.B) {
					f := newUserRouteBoundPairedFixture(b, rules, accounts, kind)
					b.ReportAllocs()
					b.ResetTimer()
					for b.Loop() {
						if err := f.dispatch(); err != nil {
							b.Fatal(err)
						}
					}
					b.StopTimer()
					f.requirePayload(b, uint64(b.N))
					if got := f.proxy.lookups.Load(); got != f.setup {
						b.Fatalf("cached-child account checks grew: setup=%d total=%d", f.setup, got)
					}
					b.ReportMetric(float64(f.setup), "barrier-lookups/setup")
					b.ReportMetric(0, "barrier-lookups/op")
					b.ReportMetric(float64(f.dns.calls)/float64(b.N), "dns/op")
					// R matches the existing paired fixture's workload dimension:
					// legacy=one rule; unvisited=early rule plus R typed rules.
					b.ReportMetric(float64(f.rules), "configured-rules")
				})
			}
		}
	}
}
