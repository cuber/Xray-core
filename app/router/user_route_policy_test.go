package router

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/golang/mock/gomock"
	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/geodata"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/features/dns"
	routing_session "github.com/xtls/xray-core/features/routing/session"
	"github.com/xtls/xray-core/testing/mocks"
)

func userRoutePolicyRule(tag string, users []string, domains ...string) *RoutingRule {
	rule := &RoutingRule{RuleTag: tag, TargetTag: &RoutingRule_Tag{Tag: tag}, UserEmail: users, InboundTag: []string{"entry"}}
	for _, domain := range domains {
		rule.Domain = append(rule.Domain, &geodata.DomainRule{Value: &geodata.DomainRule_Custom{Custom: &geodata.Domain{Type: geodata.Domain_Full, Value: domain}}})
	}
	return rule
}

func userRoutePolicyContext(user, inbound, domain string, network xnet.Network, port xnet.Port, skip bool) *routing_session.Context {
	return &routing_session.Context{
		Inbound: &session.Inbound{Tag: inbound, User: &protocol.MemoryUser{Email: user}},
		Outbound: &session.Outbound{Target: xnet.Destination{
			Address: xnet.DomainAddress(domain), Port: port, Network: network,
		}},
		Content: &session.Content{SkipDNSResolve: skip},
	}
}

func TestUserRoutePolicyIndependentTruthTable(t *testing.T) {
	google := userRoutePolicyRule("bypass-google", []string{"landing:a;attr:bypass=google;attr:mode=us"}, "google.route.test", "overlap.route.test")
	google.Networks = []xnet.Network{xnet.Network_TCP}
	google.PortList = &xnet.PortList{Range: []*xnet.PortRange{{From: 443, To: 443}}}
	finance := userRoutePolicyRule("finance", []string{"landing:a;attr:mode=us", "landing:b;attr:bypass=finance;attr:mode=hk"}, "finance.route.test", "overlap.route.test")
	r := new(Router)
	if err := r.Init(context.Background(), &Config{Rule: []*RoutingRule{
		google, finance,
		userRoutePolicyRule("us", []string{"landing:a;attr:mode=us"}),
		userRoutePolicyRule("auto", []string{"landing:a"}),
		{RuleTag: "miss", TargetTag: &RoutingRule_Tag{Tag: "miss"}, Networks: []xnet.Network{xnet.Network_TCP, xnet.Network_UDP}},
	}}, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	cases := 0
	for _, landing := range []string{"a", "b", "unmatched"} {
		for _, mode := range []string{"", "hk", "us", "unknown"} {
			for _, bypass := range []string{"", "finance", "google", "finance,google"} {
				identity := "Principal@" + landing
				if bypass != "" {
					identity += ";bypass=" + bypass
				}
				if mode != "" {
					identity += ";mode=" + mode
				}
				for _, domain := range []string{"google.route.test", "finance.route.test", "overlap.route.test", "a", ""} {
					for _, inbound := range []string{"entry", "other"} {
						for _, network := range []xnet.Network{xnet.Network_TCP, xnet.Network_UDP} {
							for _, port := range []xnet.Port{443, 8443} {
								// This reference uses the independently generated facts, not
								// a parser, compiled group or production matcher.
								want := "miss"
								if inbound == "entry" {
									googleDomain := domain == "google.route.test" || domain == "overlap.route.test"
									financeDomain := domain == "finance.route.test" || domain == "overlap.route.test"
									hasGoogle := bypass == "google" || bypass == "finance,google"
									hasFinance := bypass == "finance" || bypass == "finance,google"
									switch {
									case landing == "a" && mode == "us" && hasGoogle && googleDomain && network == xnet.Network_TCP && port == 443:
										want = "bypass-google"
									case financeDomain && (landing == "a" && mode == "us" || landing == "b" && mode == "hk" && hasFinance):
										want = "finance"
									case landing == "a" && mode == "us":
										want = "us"
									case landing == "a":
										want = "auto"
									}
								}
								ctx := userRoutePolicyContext(identity, inbound, domain, network, port, false)
								if domain == "" {
									ctx.Outbound.Target.Address = xnet.ParseAddress("192.0.2.9")
								}
								route, err := r.PickRoute(ctx)
								if err != nil || route.GetOutboundTag() != want || route.GetRuleTag() != want {
									t.Fatalf("%s %s %s %s:%d: %v %v, want %s", identity, inbound, network, domain, port, route, err, want)
								}
								cases++
							}
						}
					}
				}
			}
		}
	}
	if cases != 1920 {
		t.Fatalf("incomplete truth table: %d", cases)
	}
	t.Logf("%d independently expected route decisions", cases)
}

func TestUserRouteDNSPolicyAndRetry(t *testing.T) {
	for _, strategy := range []Config_DomainStrategy{Config_AsIs, Config_IpOnDemand, Config_IpIfNonMatch} {
		for _, skip := range []bool{false, true} {
			for _, fallback := range []bool{false, true} {
				for _, identity := range []string{"Alice@a;mode=us", "Alice@a;mode=hk"} {
					t.Run(fmt.Sprintf("%s/skip=%v/fallback=%v/%s", strategy, skip, fallback, identity), func(t *testing.T) {
						ctl := gomock.NewController(t)
						resolver := mocks.NewDNSClient(ctl)
						wantDNS := 0
						if strings.HasSuffix(identity, "mode=us") && !skip && (strategy == Config_IpOnDemand || strategy == Config_IpIfNonMatch && !fallback) {
							wantDNS = 1
							resolver.EXPECT().LookupIP("dns.route.test", dns.IPOption{IPv4Enable: true, IPv6Enable: true}).Return([]xnet.IP{{192, 0, 2, 9}}, uint32(60), nil).Times(1)
						}
						ip := userRoutePolicyRule("ip", []string{"landing:a;attr:mode=us"})
						ip.Ip = []*geodata.IPRule{{Value: &geodata.IPRule_Custom{Custom: &geodata.CIDRRule{Cidr: &geodata.CIDR{Ip: []byte{192, 0, 2, 0}, Prefix: 24}}}}}
						rules := []*RoutingRule{ip}
						if fallback {
							rules = append(rules, userRoutePolicyRule("fallback", []string{"landing:a"}))
						}
						r := new(Router)
						if err := r.Init(context.Background(), &Config{DomainStrategy: strategy, Rule: rules}, resolver, nil, nil); err != nil {
							t.Fatal(err)
						}
						defer r.Close()
						route, err := r.PickRoute(userRoutePolicyContext(identity, "entry", "dns.route.test", xnet.Network_TCP, 443, skip))
						switch {
						case wantDNS == 1:
							if err != nil || route.GetOutboundTag() != "ip" {
								t.Fatalf("DNS route: %v %v", route, err)
							}
						case fallback:
							if err != nil || route.GetOutboundTag() != "fallback" {
								t.Fatalf("fallback route: %v %v", route, err)
							}
						default:
							if !errors.Is(err, common.ErrNoClue) {
								t.Fatalf("unexpected resolution or route: %v %v", route, err)
							}
						}
					})
				}
			}
		}
	}
}

func TestUserRouteConcurrentTypedReload(t *testing.T) {
	r := new(Router)
	rules := func(generation string) *Config {
		return &Config{Rule: []*RoutingRule{
			userRoutePolicyRule(generation+"-us", []string{"landing:a;attr:mode=us"}),
			userRoutePolicyRule(generation+"-hk", []string{"landing:a;attr:mode=hk"}),
		}}
	}
	if err := r.Init(context.Background(), rules("a"), nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	start := make(chan struct{})
	var workers sync.WaitGroup
	for worker := range 4 {
		workers.Go(func() {
			<-start
			for i := range 500 {
				mode := []string{"us", "hk"}[(worker+i)%2]
				route, err := r.PickRoute(userRoutePolicyContext("Alice@a;mode="+mode, "entry", "data.test", xnet.Network_TCP, 443, false))
				if err != nil || route.GetOutboundTag() != "a-"+mode && route.GetOutboundTag() != "b-"+mode || route.GetOutboundTag() != route.GetRuleTag() {
					t.Errorf("mixed user/generation decision: %v %v", route, err)
					return
				}
				state := r.UserMatchers()
				if len(state.Rules) != 2 || state.StructuredRules != 2 || state.Atoms != 4 || state.Rules[0].Rule.UserEmail[0] != "landing:a;attr:mode=us" || state.Rules[1].Rule.UserEmail[0] != "landing:a;attr:mode=hk" || state.Rules[0].Tag[:1] != state.Rules[1].Tag[:1] {
					t.Errorf("partial compiled publication: %+v", state)
					return
				}
			}
		})
	}
	close(start)
	for i := range 100 {
		if err := r.ReloadRules(rules([]string{"a", "b"}[i%2]), false); err != nil {
			t.Fatal(err)
		}
		before := r.UserMatchers().Generation
		bad := rules("invalid")
		bad.Rule[0].UserEmail[0] = "landing:a;attr:mode=US"
		if err := r.ReloadRules(bad, false); err == nil || r.UserMatchers().Generation != before {
			t.Fatal("rejected replacement changed publication")
		}
	}
	workers.Wait()
}
