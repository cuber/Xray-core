package router

import (
	"context"
	"fmt"
	"testing"

	"github.com/xtls/xray-core/common/geodata"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/features/dns"
	routing_session "github.com/xtls/xray-core/features/routing/session"
)

// This whole file is deliberately independent of feature-private helpers and
// compiles unchanged on the frozen pre-feature tree for paired P08 samples.
type qualificationFrozenDNS struct {
	ips []xnet.IP
}

func (*qualificationFrozenDNS) Type() interface{} { return dns.ClientType() }
func (*qualificationFrozenDNS) Start() error      { return nil }
func (*qualificationFrozenDNS) Close() error      { return nil }
func (d *qualificationFrozenDNS) LookupIP(string, dns.IPOption) ([]xnet.IP, uint32, error) {
	return d.ips, 60, nil
}

func BenchmarkUserRouteQualificationFrozenRouter(b *testing.B) {
	for _, count := range []int{1, 8, 64, 512} {
		for _, kind := range []string{"legacy-late", "unused-early", "legacy-dns-second"} {
			b.Run(fmt.Sprintf("%s/R=%d", kind, count), func(b *testing.B) {
				rules := make([]*RoutingRule, 0, count+1)
				if kind == "unused-early" {
					rules = append(rules, &RoutingRule{InboundTag: []string{"entry"}, TargetTag: &RoutingRule_Tag{Tag: "out"}})
				}
				for i := range count {
					user := fmt.Sprintf("domain:l%03d", i)
					if kind == "unused-early" {
						user = fmt.Sprintf("landing:l%03d;attr:mode=us", i)
					}
					rule := &RoutingRule{UserEmail: []string{user}, TargetTag: &RoutingRule_Tag{Tag: "out"}}
					if kind == "legacy-dns-second" && i == count-1 {
						rule.Ip = []*geodata.IPRule{{Value: &geodata.IPRule_Custom{Custom: &geodata.CIDRRule{Cidr: &geodata.CIDR{Ip: []byte{192, 0, 2, 0}, Prefix: 24}}}}}
					}
					rules = append(rules, rule)
				}
				config := &Config{Rule: rules}
				if kind == "legacy-dns-second" {
					config.DomainStrategy = Config_IpIfNonMatch
				}
				r := new(Router)
				if err := r.Init(context.Background(), config, &qualificationFrozenDNS{ips: []xnet.IP{{192, 0, 2, 9}}}, nil, nil); err != nil {
					b.Fatal(err)
				}
				b.Cleanup(func() { r.Close() })
				ctx := &routing_session.Context{
					Inbound:  &session.Inbound{Tag: "entry", User: &protocol.MemoryUser{Email: fmt.Sprintf("qualification@example.test@l%03d", count-1)}},
					Outbound: &session.Outbound{Target: xnet.TCPDestination(xnet.DomainAddress("dns.qualification.test"), 443)},
				}
				b.ReportAllocs()
				for b.Loop() {
					if route, err := r.PickRoute(ctx); err != nil || route.GetOutboundTag() != "out" {
						b.Fatalf("whole-router fixture missed: %v", err)
					}
				}
			})
		}
	}
}
