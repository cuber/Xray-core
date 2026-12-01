package dispatcher

import (
	"bytes"
	"context"
	"fmt"
	"testing"

	"github.com/xtls/xray-core/app/router"
	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/geodata"
	"github.com/xtls/xray-core/common/log"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/features/dns"
	"github.com/xtls/xray-core/features/outbound"
	"github.com/xtls/xray-core/features/policy"
	"github.com/xtls/xray-core/transport"
)

// This whole file is independently copyable to pre-feature control 0f58b539.
// Run legacy_*, typed_unvisited and literal_* there. Only legacy_* and
// typed_unvisited carry the legacy 5% CPU budget; literal_* contain attributes
// and are feature-cost controls. typed_* matching is a candidate workload, not
// a claim that an old Core understands typed predicates.
type qualificationPairedDNS struct {
	dns.Client
	calls int
}

func (d *qualificationPairedDNS) LookupIP(string, dns.IPOption) ([]xnet.IP, uint32, error) {
	d.calls++
	return []xnet.IP{{198, 51, 100, 9}}, 120, nil
}

type qualificationPairedLog struct{}

func (qualificationPairedLog) Handle(log.Message)     {}
func (qualificationPairedLog) Severity() log.Severity { return log.Severity_Error }

type qualificationPairedHandler struct {
	outbound.Handler
	tag   string
	hits  int
	bytes int
	err   error
}

func (h *qualificationPairedHandler) Tag() string { return h.tag }
func (h *qualificationPairedHandler) Dispatch(_ context.Context, link *transport.Link) {
	h.hits++
	mb, err := link.Reader.ReadMultiBuffer()
	if err != nil {
		h.err = err
		buf.ReleaseMulti(mb)
		return
	}
	h.bytes += int(mb.Len())
	h.err = link.Writer.WriteMultiBuffer(mb)
}

type qualificationPairedManager struct {
	outbound.Manager
	selected qualificationPairedHandler
	fallback qualificationPairedHandler
}

func (m *qualificationPairedManager) GetHandler(tag string) outbound.Handler {
	if tag == m.selected.tag {
		return &m.selected
	}
	return nil
}

func (m *qualificationPairedManager) GetDefaultHandler() outbound.Handler { return &m.fallback }

func qualificationPairedIP() []*geodata.IPRule {
	return []*geodata.IPRule{{Value: &geodata.IPRule_Custom{Custom: &geodata.CIDRRule{
		Cidr: &geodata.CIDR{Ip: []byte{198, 51, 100, 9}, Prefix: 32},
	}}}}
}

func qualificationPairedFixture(tb testing.TB, count int, kind string) (*DefaultDispatcher, context.Context, *qualificationPairedManager, *qualificationPairedDNS) {
	tb.Helper()
	rule := func(user string) *router.RoutingRule {
		return &router.RoutingRule{UserEmail: []string{user}, TargetTag: &router.RoutingRule_Tag{Tag: "selected"}}
	}
	identity := "Qualification@landing"
	config := &router.Config{}
	switch kind {
	case "legacy_only":
		config.Rule = []*router.RoutingRule{rule("domain:landing")}
	case "typed_unvisited":
		config.Rule = []*router.RoutingRule{rule("domain:landing")}
		for i := range count {
			config.Rule = append(config.Rule, rule(fmt.Sprintf("landing:unused%03d;attr:mode=us", i)))
		}
	case "legacy_late", "legacy_dns":
		for i := 0; i < count-1; i++ {
			config.Rule = append(config.Rule, rule(fmt.Sprintf("miss%03d@unused", i)))
		}
		last := rule(identity)
		if kind == "legacy_dns" {
			config.DomainStrategy = router.Config_IpIfNonMatch
			last.Ip = qualificationPairedIP()
		}
		config.Rule = append(config.Rule, last)
	case "literal_late", "literal_dns", "typed_late", "typed_dns":
		identity = "Qualification@landing;mode=us"
		typed := kind == "typed_late" || kind == "typed_dns"
		for i := 0; i < count-1; i++ {
			user := fmt.Sprintf("miss%03d@unused", i)
			if typed {
				user = fmt.Sprintf("landing:unused%03d;attr:mode=us", i)
			}
			config.Rule = append(config.Rule, rule(user))
		}
		last := rule(identity)
		if typed {
			last.UserEmail = []string{"landing:landing;attr:mode=us"}
		}
		if kind == "literal_dns" || kind == "typed_dns" {
			config.DomainStrategy = router.Config_IpIfNonMatch
			last.Ip = qualificationPairedIP()
		}
		config.Rule = append(config.Rule, last)
	default:
		tb.Fatalf("unknown fixture %s", kind)
	}
	resolver := new(qualificationPairedDNS)
	r := new(router.Router)
	if err := r.Init(context.Background(), config, resolver, nil, nil); err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { r.Close() })
	m := &qualificationPairedManager{
		selected: qualificationPairedHandler{tag: "selected"},
		fallback: qualificationPairedHandler{tag: "wrong-default"},
	}
	d := new(DefaultDispatcher)
	if err := d.Init(&Config{}, m, r, policy.DefaultManager{}, nil); err != nil {
		tb.Fatal(err)
	}
	ctx := session.ContextWithInbound(context.Background(), &session.Inbound{Tag: "entry", User: &protocol.MemoryUser{Email: identity}})
	ctx = session.ContextWithOutbounds(ctx, []*session.Outbound{{}})
	ctx = session.ContextWithContent(ctx, &session.Content{})
	return d, ctx, m, resolver
}

// A real synchronous Dispatcher -> Router -> handler -> buf read/write. Only
// transport/DNS are bounded fixtures: no protocol authentication, socket or RTT.
func BenchmarkUserRouteQualificationDispatcher(b *testing.B) {
	log.RegisterHandler(qualificationPairedLog{})
	for _, kind := range []string{"legacy_only", "typed_unvisited", "legacy_late", "legacy_dns", "literal_late", "typed_late", "literal_dns", "typed_dns"} {
		for _, rules := range []int{1, 8, 64, 512} {
			b.Run(fmt.Sprintf("%s/R=%d", kind, rules), func(b *testing.B) {
				d, ctx, m, resolver := qualificationPairedFixture(b, rules, kind)
				target := xnet.TCPDestination(xnet.DomainAddress("dispatch.fixture.test"), 443)
				payload := []byte("ping")
				b.ReportAllocs()
				b.ResetTimer()
				for b.Loop() {
					link := &transport.Link{Reader: buf.NewReader(bytes.NewReader(payload)), Writer: buf.Discard}
					if err := d.DispatchLink(ctx, target, link); err != nil {
						b.Fatal(err)
					}
				}
				b.StopTimer()
				if m.selected.hits != b.N || m.selected.bytes != 4*b.N || m.selected.err != nil || m.fallback.hits != 0 {
					b.Fatalf("wrong path/payload: selected=%+v default=%+v N=%d", m.selected, m.fallback, b.N)
				}
				wantDNS := 0
				if kind == "legacy_dns" || kind == "literal_dns" || kind == "typed_dns" {
					wantDNS = b.N
				}
				if resolver.calls != wantDNS {
					b.Fatalf("DNS calls=%d want=%d", resolver.calls, wantDNS)
				}
				b.ReportMetric(float64(resolver.calls)/float64(b.N), "dns/op")
			})
		}
	}
}
