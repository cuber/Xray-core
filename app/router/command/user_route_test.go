package command

import (
	"context"
	"testing"

	"github.com/xtls/xray-core/app/router"
	"github.com/xtls/xray-core/common/serial"
	"google.golang.org/protobuf/proto"
)

func TestUserRouteCompiledGenerationOverGRPC(t *testing.T) {
	rule := &router.RoutingRule{RuleTag: "typed", TargetTag: &router.RoutingRule_Tag{Tag: "out"}, UserEmail: []string{"landing:home;attr:mode=us", "attr:bypass=google;attr:mode=us"}}
	client, _ := contractRPCClient(t, []*router.RoutingRule{rule})
	ctx := context.Background()
	info, err := client.GetUserMatcherInfo(ctx, &GetUserMatcherInfoRequest{})
	if err != nil || info.GrammarVersion != 1 || info.RevocationVersion != 1 || !info.StrictAdmission || !info.TypedAndOr || info.StructuredRules != 1 || info.Alternatives != 2 || info.Atoms != 4 || info.RouteEngine != "builtin" || info.Limits.SuffixBytes != 512 {
		t.Fatalf("capability: %v %v", info, err)
	}
	before, err := client.ListRule(ctx, &ListRuleRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if before.RulesGeneration != info.RulesGeneration || len(before.Rules[0].GetUserMatcher().GetGroups()) != 2 || !proto.Equal(before.Rules[0].Rule, rule) {
		t.Fatalf("compiled/raw generation: %v", before)
	}
	bad := proto.Clone(rule).(*router.RoutingRule)
	bad.UserEmail = []string{"attr:mode=US"}
	if _, err := client.AddRule(ctx, &AddRuleRequest{Config: serial.ToTypedMessage(&router.Config{Rule: []*router.RoutingRule{bad}})}); err == nil {
		t.Fatal("invalid replacement admitted")
	}
	after, err := client.ListRule(ctx, &ListRuleRequest{})
	if err != nil || !proto.Equal(before, after) {
		t.Fatalf("failed replacement changed publication: %v %v", after, err)
	}
	if _, err := client.RemoveRule(ctx, &RemoveRuleRequest{RuleTag: "typed"}); err != nil {
		t.Fatal(err)
	}
	empty, err := client.GetUserMatcherInfo(ctx, &GetUserMatcherInfoRequest{})
	if err != nil || empty.RulesGeneration <= info.RulesGeneration || empty.StructuredRules != 0 || empty.GrammarVersion != 1 {
		t.Fatalf("empty generation: %v %v", empty, err)
	}
}
