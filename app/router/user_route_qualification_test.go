package router

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/geodata"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/protocol/userroute"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/features/dns"
	"github.com/xtls/xray-core/features/routing"
	routing_dns "github.com/xtls/xray-core/features/routing/dns"
	routing_session "github.com/xtls/xray-core/features/routing/session"
)

type qualificationDNS struct {
	calls int
	ips   []xnet.IP
}

func (*qualificationDNS) Type() interface{} { return dns.ClientType() }
func (*qualificationDNS) Start() error      { return nil }
func (*qualificationDNS) Close() error      { return nil }
func (d *qualificationDNS) LookupIP(domain string, _ dns.IPOption) ([]xnet.IP, uint32, error) {
	d.calls++
	if domain != "dns.qualification.test" {
		return nil, 0, errors.New("unexpected qualification DNS name")
	}
	return d.ips, 60, nil
}

func qualificationContext(raw string) *routing_session.Context {
	return &routing_session.Context{
		Inbound:  &session.Inbound{Tag: "entry", User: &protocol.MemoryUser{Email: raw}},
		Outbound: &session.Outbound{Target: xnet.TCPDestination(xnet.DomainAddress("dns.qualification.test"), 443)},
	}
}

func qualificationRaw(principalBytes, facts int) string {
	var raw strings.Builder
	raw.WriteString(strings.Repeat("p", principalBytes))
	raw.WriteString("qualification@example.test@target")
	for key, left := 0, facts; left > 0; key++ {
		raw.WriteByte(';')
		raw.WriteByte(byte('a' + key))
		raw.WriteByte('=')
		n := min(left, userroute.MaxValuesPerKey)
		for value := range n {
			if value != 0 {
				raw.WriteByte(',')
			}
			fmt.Fprintf(&raw, "%02d", value)
		}
		left -= n
	}
	return raw.String()
}

// Counterfactual candidate: the same compiled production Conditions/Match/View
// code, with one defensive validation and independent per-matcher parsing.
// It preserves one rules snapshot and the real DNS retry, not a length proxy.
func qualificationIndependentRoute(r *Router, ctx routing.Context) (routing.Route, error) {
	if err := userroute.Validate(ctx.GetUser()); err != nil {
		return nil, err
	}
	rules := *r.rules.Load()
	if r.domainStrategy == Config_IpOnDemand && !ctx.GetSkipDNSResolve() {
		ctx = routing_dns.ContextWithDNSClient(ctx, r.dns)
	}
	for pass := 0; pass < 2; pass++ {
		hookUserRoutePass()
		for _, rule := range rules {
			hookUserRouteRule()
			if rule.Apply(ctx) {
				tag, err := r.pickTag(rule)
				if err != nil {
					return nil, err
				}
				return &Route{Context: ctx, outboundTag: tag, ruleTag: rule.RuleTag, rule: rule.Config}, nil
			}
		}
		if pass != 0 || r.domainStrategy != Config_IpIfNonMatch || ctx.GetTargetDomain() == "" || ctx.GetSkipDNSResolve() {
			break
		}
		ctx = routing_dns.ContextWithDNSClient(ctx, r.dns)
	}
	return nil, common.ErrNoClue
}

func qualificationIPRule() []*geodata.IPRule {
	return []*geodata.IPRule{{Value: &geodata.IPRule_Custom{Custom: &geodata.CIDRRule{Cidr: &geodata.CIDR{Ip: []byte{192, 0, 2, 0}, Prefix: 24}}}}}
}

// No sockets, real DNS, artificial waits or per-user rule generation are used.
func qualificationRouteFixture(tb testing.TB, count int, kind string) (*Router, *routing_session.Context, *qualificationDNS) {
	tb.Helper()
	structured := strings.HasPrefix(kind, "typed")
	withDNS := strings.Contains(kind, "dns")
	miss := strings.HasSuffix(kind, "miss")
	rules := make([]*RoutingRule, 0, count+1)
	if kind == "unused" {
		rules = append(rules, &RoutingRule{InboundTag: []string{"entry"}, TargetTag: &RoutingRule_Tag{Tag: "early"}})
	}
	for i := range count {
		user := fmt.Sprintf("domain:missing%04d", i)
		if structured || kind == "unused" {
			user = "landing:target;attr:a=zz"
		}
		if i == count-1 {
			user = "domain:target"
			if structured || kind == "unused" {
				user = "landing:target;attr:a=00"
			}
		}
		rule := &RoutingRule{RuleTag: fmt.Sprintf("rule-%04d", i), UserEmail: []string{user}, TargetTag: &RoutingRule_Tag{Tag: "late"}}
		if i == count-1 {
			if withDNS {
				rule.Ip = qualificationIPRule()
			}
			if miss {
				rule.Domain = []*geodata.DomainRule{{Value: &geodata.DomainRule_Custom{Custom: &geodata.Domain{Type: geodata.Domain_Full, Value: "unmatched.qualification.test"}}}}
			}
		}
		rules = append(rules, rule)
	}
	config := &Config{Rule: rules}
	if withDNS {
		config.DomainStrategy = Config_IpIfNonMatch
	}
	resolver := &qualificationDNS{ips: []xnet.IP{{192, 0, 2, 9}}}
	r := new(Router)
	if err := r.Init(context.Background(), config, resolver, nil, nil); err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { r.Close() })
	raw := "qualification@example.test@target"
	if structured {
		raw += ";a=00"
	}
	return r, qualificationContext(raw), resolver
}

func TestUserRouteQualificationWholeRouterAllocations(t *testing.T) {
	for _, count := range []int{1, 8, 64, 512} {
		allocs := make(map[string]float64)
		for _, kind := range []string{"legacy", "unused", "typed", "typed-miss", "legacy-dns", "typed-dns", "typed-dns-miss"} {
			r, ctx, resolver := qualificationRouteFixture(t, count, kind)
			var route routing.Route
			var err error
			allocs[kind] = testing.AllocsPerRun(100, func() { route, err = r.PickRoute(ctx) })
			if strings.HasSuffix(kind, "miss") {
				if !errors.Is(err, common.ErrNoClue) || route != nil {
					t.Fatalf("%s expected a complete miss: %v %v", kind, route, err)
				}
			} else if err != nil || route == nil {
				t.Fatalf("%s unexpectedly missed: %v", kind, err)
			}
			if strings.Contains(kind, "dns") && resolver.calls != 101 {
				t.Fatalf("%s did not execute real DNS second-pass calls: %d", kind, resolver.calls)
			}
		}
		if allocs["typed"] != allocs["legacy"] || allocs["unused"] != allocs["legacy"] || allocs["typed-dns"] != allocs["legacy-dns"] {
			t.Fatalf("structured decision added allocations at R=%d: %v", count, allocs)
		}
		t.Logf("R=%d whole-PickRoute allocations (not a frozen CPU comparison): %v", count, allocs)
	}
}

type qualificationSortedIndex struct {
	matcher *UserMatcher
	keys    []string
	buckets [][]userroute.Group
}

func qualificationSorted(m *UserMatcher) *qualificationSortedIndex {
	index := &qualificationSortedIndex{matcher: m}
	for key := range m.groups {
		index.keys = append(index.keys, key)
	}
	slices.Sort(index.keys)
	for _, key := range index.keys {
		index.buckets = append(index.buckets, m.groups[key])
	}
	return index
}

type qualificationIndexWork struct {
	lookups, comparisons, comparisonBytes, groups uint64
}

func qualificationComparisonBytes(a, b string) int {
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			return i + 1
		}
	}
	return min(len(a), len(b))
}

func (index *qualificationSortedIndex) match(raw string, view *userroute.View, work *qualificationIndexWork) bool {
	if _, ok := index.matcher.user[raw]; ok {
		return true
	}
	landing := view.Landing()
	if _, ok := index.matcher.emailDomain[landing]; ok {
		return true
	}
	for _, key := range [2]string{"", landing} {
		if work != nil {
			work.lookups++
		}
		lo, hi := 0, len(index.keys)
		for lo < hi {
			mid := lo + (hi-lo)/2
			if work != nil {
				work.comparisons++
				work.comparisonBytes += uint64(qualificationComparisonBytes(index.keys[mid], key))
			}
			switch n := strings.Compare(index.keys[mid], key); {
			case n < 0:
				lo = mid + 1
			case n > 0:
				hi = mid
			default:
				for _, group := range index.buckets[mid] {
					if work != nil {
						work.groups++
					}
					if group.Match(view) {
						return true
					}
				}
				lo = hi
			}
		}
	}
	for _, re := range index.matcher.pattern {
		if re.MatchString(raw) {
			return true
		}
	}
	return false
}

func qualificationIndexMatcher(tb testing.TB, count int, shared bool) *UserMatcher {
	tb.Helper()
	expressions := make([]string, count)
	for i := range expressions {
		landing := fmt.Sprintf("l%03d", i)
		if shared {
			landing = "target"
		}
		expressions[i] = fmt.Sprintf("landing:%s;attr:mode=v%03d", landing, i)
	}
	m, err := CompileUserMatcher(expressions)
	if err != nil {
		tb.Fatal(err)
	}
	return m
}

func TestUserRouteQualificationLandingIndexOracle(t *testing.T) {
	for _, count := range []int{1, 2, 8, 32, 64, 128} {
		for _, shared := range []bool{false, true} {
			m := qualificationIndexMatcher(t, count, shared)
			index := qualificationSorted(m)
			for _, target := range []int{0, count - 1, count} {
				for _, present := range []bool{false, true} {
					landing := fmt.Sprintf("l%03d", target)
					if shared {
						landing = "target"
					}
					value := fmt.Sprintf("v%03d", target)
					if !present {
						value = "missing"
					}
					raw := "qualification@example.test@" + landing + ";mode=" + value
					var view userroute.View
					if view.Parse(raw) != userroute.Valid {
						t.Fatal("invalid canonical test fixture")
					}
					// Expected truth uses fixture coordinates, never the parser/matcher.
					want := target < count && present
					var work qualificationIndexWork
					if m.applyView(raw, &view) != want || index.match(raw, &view, &work) != want {
						t.Fatalf("map/sorted oracle mismatch G=%d shared=%v target=%d present=%v", count, shared, target, present)
					}
					if !shared && work.groups > 1 || shared && work.groups > uint64(count) {
						t.Fatalf("unrelated sorted bucket visited: %+v", work)
					}
				}
			}
		}
	}
}

func TestUserRouteQualificationIndexAllocationsAndLegacyMap(t *testing.T) {
	for _, count := range []int{1, 8, 64, 128} {
		m := qualificationIndexMatcher(t, count, false)
		index := qualificationSorted(m)
		raw := fmt.Sprintf("qualification@example.test@l%03d;mode=missing", count-1)
		var view userroute.View
		view.Parse(raw)
		if mapAllocs := testing.AllocsPerRun(100, func() { m.applyView(raw, &view) }); mapAllocs != 0 {
			t.Fatalf("map allocations=%g", mapAllocs)
		}
		if sortedAllocs := testing.AllocsPerRun(100, func() { index.match(raw, &view, nil) }); sortedAllocs != 0 {
			t.Fatalf("sorted allocations=%g", sortedAllocs)
		}
	}
	m, err := CompileUserMatcher([]string{"domain:TARGET", "landing:other;attr:a=00", "literal@example.test", "regexp:^qualification;opaque$"})
	if err != nil {
		t.Fatal(err)
	}
	index := qualificationSorted(m)
	for _, raw := range []string{"qualification@example.test@TARGET", "qualification@example.test@target;a=00", "literal@example.test", "qualification;opaque"} {
		var view userroute.View
		view.Parse(raw)
		if !m.Apply(qualificationContext(raw)) || !index.match(raw, &view, nil) {
			t.Fatalf("legacy map/exact/regex compatibility changed: %q", raw)
		}
	}
	if len(m.emailDomain) != 1 {
		t.Fatal("new index rewrote the legacy domain map")
	}
	if _, ok := m.emailDomain["target"]; !ok {
		t.Fatal("legacy map lost case-folded key")
	}
}

func TestUserRouteQualificationIdentityRetention(t *testing.T) {
	r, ctx, _ := qualificationRouteFixture(t, 1, "typed")
	temporary := &Config{Rule: []*RoutingRule{{RuleTag: "temporary", UserEmail: []string{"attr:a=zz"}, TargetTag: &RoutingRule_Tag{Tag: "temporary"}}}}
	publish := func() {
		t.Helper()
		if err := r.AddRule(serial.ToTypedMessage(temporary), true); err != nil {
			t.Fatal(err)
		}
		if err := r.RemoveRule("temporary"); err != nil {
			t.Fatal(err)
		}
	}
	for range 10 {
		publish()
	}
	beforeState := r.UserMatchers()
	runtime.GC()
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	padding := strings.Repeat("p", 1024)
	for i := range 100000 {
		ctx.Inbound.User.Email = fmt.Sprintf("qualification-%06d-%s@example.test@target;a=00", i, padding)
		if route, err := r.PickRoute(ctx); err != nil || route.GetOutboundTag() != "late" {
			t.Fatalf("identity %d failed: %v", i, err)
		}
		if i%1000 == 0 {
			publish()
		}
	}
	ctx.Inbound.User.Email = ""
	afterState := r.UserMatchers()
	if afterState.Generation != beforeState.Generation+200 || afterState.StructuredRules != 1 || afterState.Alternatives != 1 || afterState.Atoms != 2 || len(afterState.Rules) != 1 {
		t.Fatalf("publication footprint grew with user history: %+v", afterState)
	}
	matcher := (*r.rules.Load())[0].Condition.(*ConditionChan)
	for _, c := range *matcher {
		if m, ok := c.(*UserMatcher); ok && (len(m.groups) != 1 || len(m.user) != 0 || len(m.emailDomain) != 0 || len(m.pattern) != 0) {
			t.Fatal("published matcher contains historical identity state")
		}
	}
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(r)
	runtime.KeepAlive(ctx)
	// 100000 retained 1KiB principals would exceed 100MiB. Allow bounded
	// runtime/protobuf cache noise, not a per-history retention trend.
	delta := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	if delta > 8<<20 {
		t.Fatalf("100000 unique identities retained %d additional heap bytes", delta)
	}
	t.Logf("uniqueIdentities=100000 successfulHotPublications=200 liveTypedRules=1 retainedHeapDelta=%d liveHeapObjectsDelta=%d", delta, int64(after.HeapObjects)-int64(before.HeapObjects))
}

func BenchmarkUserRouteQualificationRouter(b *testing.B) {
	if userRouteHooksEnabled {
		b.Skip("CPU/escape qualification uses the standard build, not counting hooks")
	}
	for _, count := range []int{1, 8, 64, 512} {
		for _, kind := range []string{"legacy", "unused", "typed", "typed-miss", "legacy-dns", "typed-dns", "typed-dns-miss"} {
			b.Run(fmt.Sprintf("%s/R=%d", kind, count), func(b *testing.B) {
				r, ctx, _ := qualificationRouteFixture(b, count, kind)
				miss := strings.HasSuffix(kind, "miss")
				b.ReportAllocs()
				for b.Loop() {
					route, err := r.PickRoute(ctx)
					if miss {
						if !errors.Is(err, common.ErrNoClue) {
							b.Fatal(err)
						}
					} else if err != nil || route == nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func BenchmarkUserRouteQualificationLandingIndex(b *testing.B) {
	if userRouteHooksEnabled {
		b.Skip("counting hooks are excluded from CPU/alloc index comparisons")
	}
	for _, count := range []int{1, 2, 8, 32, 64, 128} {
		for _, shared := range []bool{false, true} {
			m := qualificationIndexMatcher(b, count, shared)
			index := qualificationSorted(m)
			landing := fmt.Sprintf("l%03d", count-1)
			if shared {
				landing = "target"
			}
			for _, hit := range []bool{false, true} {
				value := "missing"
				if hit {
					value = fmt.Sprintf("v%03d", count-1)
				}
				raw := "qualification@example.test@" + landing + ";mode=" + value
				var view userroute.View
				view.Parse(raw)
				for _, sorted := range []bool{false, true} {
					b.Run(fmt.Sprintf("G=%d/shared=%v/hit=%v/sorted=%v", count, shared, hit, sorted), func(b *testing.B) {
						b.ReportAllocs()
						for b.Loop() {
							var got bool
							if sorted {
								got = index.match(raw, &view, nil)
							} else {
								got = m.applyView(raw, &view)
							}
							if got != hit {
								b.Fatal("index result differs from independent fixture expectation")
							}
						}
					})
				}
			}
		}
	}
}

func BenchmarkUserRouteQualificationParsingReuse(b *testing.B) {
	if userRouteHooksEnabled {
		b.Skip("counting hooks are excluded from CPU/allocation comparisons")
	}
	for _, principalBytes := range []int{0, 4096} {
		for _, facts := range []int{1, 128} {
			for _, count := range []int{1, 64, 512} {
				for _, kind := range []string{"typed", "typed-dns"} {
					r, ctx, _ := qualificationRouteFixture(b, count, kind)
					ctx.Inbound.User.Email = qualificationRaw(principalBytes, facts)
					for _, independent := range []bool{false, true} {
						b.Run(fmt.Sprintf("Kpadding=%d/F=%d/R=%d/%s/independent=%v", principalBytes, facts, count, kind, independent), func(b *testing.B) {
							b.ReportAllocs()
							for b.Loop() {
								var route routing.Route
								var err error
								if independent {
									route, err = qualificationIndependentRoute(r, ctx)
								} else {
									route, err = r.PickRoute(ctx)
								}
								if err != nil || route.GetOutboundTag() != "late" {
									b.Fatalf("candidate changed semantics: %v", err)
								}
							}
						})
					}
				}
			}
		}
	}
}

func BenchmarkUserRouteQualificationRouterInvalidDiagnostic(b *testing.B) {
	if userRouteHooksEnabled {
		b.Skip("counting hooks are excluded from allocation/CPU diagnostics")
	}
	r, ctx, _ := qualificationRouteFixture(b, 1, "typed")
	raw := qualificationRaw(4096, userroute.MaxFacts)
	start := strings.LastIndexByte(raw, '@') + 1
	ctx.Inbound.User.Email = raw[:start] + strings.Repeat("a", 112) + raw[start+len("target"):len(raw)-1] + "!"
	var view userroute.View
	if view.Parse(ctx.GetUser()) != userroute.InvalidSyntax {
		b.Fatal("near-limit diagnostic fixture was not invalid syntax")
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := r.PickRoute(ctx); !errors.Is(err, routing.ErrRouteDropped) {
			b.Fatal("invalid input bypassed the formatted Router rejection")
		}
	}
}
