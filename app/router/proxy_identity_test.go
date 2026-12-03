package router

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/features/outbound"
	routing_session "github.com/xtls/xray-core/features/routing/session"
	"google.golang.org/protobuf/proto"
)

func identityRule() *RoutingRule {
	return &RoutingRule{
		RuleTag: "identity", InboundTag: []string{"marked"}, Networks: []net.Network{net.Network_TCP},
		TargetTag:     &RoutingRule_Tag{Tag: "local"},
		ProxyProtocol: &RouteProxyProtocol{Version: 2, Identity: &RouteProxyIdentity{Key: bytes.Repeat([]byte{35}, 32)}},
	}
}

func TestProxyIdentityDecisionAndRedaction(t *testing.T) {
	input := identityRule()
	r := new(Router)
	if err := r.Init(context.Background(), &Config{Rule: []*RoutingRule{input, {
		RuleTag: "plain", Networks: []net.Network{net.Network_TCP}, TargetTag: &RoutingRule_Tag{Tag: "local"},
	}}}, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	for _, tag := range []string{"marked", "plain"} {
		ctx := &routing_session.Context{Inbound: &session.Inbound{Tag: tag}, Outbound: &session.Outbound{Target: net.TCPDestination(net.DomainAddress("diagnostics.example.net"), 443)}}
		decision, err := r.PickRouteDecision(ctx)
		if err != nil || (decision.Identity != nil) != (tag == "marked") || decision.OutboundTag != "local" {
			t.Fatalf("wrong decision for %s: %+v %v", tag, decision, err)
		}
		legacy, err := r.PickRoute(ctx)
		if err != nil || legacy.GetRuleTag() != decision.RuleTag || legacy.(*Route).GetProxyIdentityAction() != decision.Identity {
			t.Fatalf("slow/fast action mismatch: %v", err)
		}
	}
	for _, listed := range r.ListRule() {
		config := listed.(*Route).GetRule()
		if len(config.GetProxyProtocol().GetIdentity().GetKey()) != 0 {
			t.Fatal("inspection exposed private key")
		}
	}
	if len(input.ProxyProtocol.Identity.Key) != 32 {
		t.Fatal("compilation mutated caller-owned config")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 100 {
				ctx := &routing_session.Context{Inbound: &session.Inbound{Tag: "marked"}, Outbound: &session.Outbound{Target: net.TCPDestination(net.DomainAddress("diagnostics.example.net"), 80)}}
				decision, err := r.PickRouteDecision(ctx)
				if err != nil || decision.Identity == nil {
					t.Error("concurrent marked action lost")
				}
				if got := r.ListRule()[0].(*Route).GetRule().GetProxyProtocol().GetIdentity().GetKey(); len(got) != 0 {
					t.Error("concurrent inspection exposed key")
				}
			}
		})
	}
	wg.Wait()
}

func TestProxyIdentityInvalidReloadPreservesRules(t *testing.T) {
	r := new(Router)
	if err := r.Init(context.Background(), &Config{Rule: []*RoutingRule{identityRule()}}, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	before := r.rules.Load()
	for _, mutate := range []func(*RoutingRule){
		func(rule *RoutingRule) { rule.Networks = nil },
		func(rule *RoutingRule) { rule.RuleTag = "" },
		func(rule *RoutingRule) { rule.RuleTag = strings.Repeat("r", 256) },
		func(rule *RoutingRule) { rule.ProxyProtocol.Version = 1 },
		func(rule *RoutingRule) { rule.ProxyProtocol.Identity = nil },
		func(rule *RoutingRule) { rule.ProxyProtocol.Identity.Key = []byte("short") },
		func(rule *RoutingRule) { rule.TargetTag = &RoutingRule_BalancingTag{BalancingTag: "b"} },
	} {
		bad := proto.Clone(identityRule()).(*RoutingRule)
		mutate(bad)
		if err := r.ReloadRules(&Config{Rule: []*RoutingRule{bad}}, false); err == nil {
			t.Fatal("invalid identity action published")
		}
		if r.rules.Load() != before {
			t.Fatal("failed reload replaced published rules")
		}
	}
	if err := r.CheckLoopbackLoops(nil, nil); err == nil {
		t.Fatal("missing actual target passed startup validation")
	}
}

type identityTarget struct{ outbound.Handler }

func (*identityTarget) Tag() string                        { return "local" }
func (*identityTarget) ValidateProxyIdentityTarget() error { return nil }

func TestProxyIdentityTargetValidation(t *testing.T) {
	rules := []*Rule{{Tag: "local", IdentityAction: nil}}
	if err := checkProxyIdentityTargets(rules, nil); err != nil {
		t.Fatal("plain rules acquired identity validation")
	}
	action, err := compileProxyIdentity(identityRule())
	if err != nil {
		t.Fatal(err)
	}
	rules[0].IdentityAction = action
	if err := checkProxyIdentityTargets(rules, []outbound.Handler{&identityTarget{}}); err != nil {
		t.Fatal(err)
	}
}
