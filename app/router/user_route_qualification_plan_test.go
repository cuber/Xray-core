package router

import (
	"context"
	"errors"
	"reflect"
	"testing"

	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol/userroute"
	"github.com/xtls/xray-core/features/dns"
	"github.com/xtls/xray-core/features/routing"
	routing_dns "github.com/xtls/xray-core/features/routing/dns"
)

type qualificationPlanTrace struct {
	tb      testing.TB
	want    routing.Context
	calls   *[]string
	name    string
	matched bool
}

func (c *qualificationPlanTrace) Apply(ctx routing.Context) bool {
	if ctx != c.want {
		c.tb.Fatal("evaluation plan wrapped/replaced the original concrete context")
	}
	*c.calls = append(*c.calls, c.name)
	return c.matched
}

func qualificationApplyPlan(plan *userRulePlan, condition Condition, ctx routing.Context, user *userEvaluation, view *userroute.View) bool {
	if plan == nil {
		return condition.Apply(ctx)
	}
	if plan.exact != nil {
		_, found := plan.exact[user.raw]
		return user.raw != "" && found
	}
	if plan.single != nil {
		if view == nil {
			return plan.single.applyLegacy(user)
		}
		return plan.single.err == nil && plan.single.applyView(user.raw, view)
	}
	if view == nil {
		return plan.applyLegacy(ctx, user)
	}
	return plan.applyView(ctx, user.raw, view)
}

func TestUserRouteQualificationFlatPlanOrderAndConcreteContext(t *testing.T) {
	for _, resolved := range []bool{false, true} {
		for _, stop := range []string{"", "before", "middle", "after", "user-one", "user-two"} {
			raw := "qualification@example.test@target;flag=yes;mode=us"
			if stop == "user-one" {
				raw = "qualification@example.test@target;flag=yes;mode=hk"
			}
			if stop == "user-two" {
				raw = "qualification@example.test@target;mode=us"
			}
			var ctx routing.Context = qualificationContext(raw)
			if resolved {
				ctx = routing_dns.ContextWithDNSClient(ctx, &qualificationDNS{})
			}
			var calls []string
			trace := func(name string) Condition {
				return &qualificationPlanTrace{tb: t, want: ctx, calls: &calls, name: name, matched: stop != name}
			}
			condition := NewConditionChan().Add(trace("before")).Add(NewUserMatcher([]string{"attr:mode=us"})).Add(
				NewConditionChan().Add(trace("middle")).Add(NewUserMatcher([]string{"attr:flag=yes"})).Add(trace("after")),
			)
			plan := compileUserRulePlan(condition)
			if plan == nil || len(plan.steps) != 5 {
				t.Fatal("nested AND was not flattened at compilation")
			}
			var view userroute.View
			if view.Parse(raw) != userroute.Valid {
				t.Fatal("invalid test identity")
			}
			matched := qualificationApplyPlan(plan, condition, ctx, &userEvaluation{raw: raw}, &view)
			want := []string{"before", "middle", "after"}
			switch stop {
			case "before", "user-one":
				want = want[:1]
			case "middle", "user-two":
				want = want[:2]
			}
			if matched != (stop == "") || !reflect.DeepEqual(calls, want) {
				t.Fatalf("stop=%s resolved=%v matched=%v calls=%v want=%v", stop, resolved, matched, calls, want)
			}
		}
	}
}

func TestUserRouteQualificationFlatPlanLegacyAndLiteral(t *testing.T) {
	for _, raw := range []string{"", "qualification@example.test@target", "qualification@example.test@target;mode=us"} {
		for _, expression := range []string{"domain:target", "landing:target", "qualification@example.test@target;mode=us", "regexp:^qualification@"} {
			condition := NewConditionChan().Add(NewUserMatcher([]string{expression}))
			plan := compileUserRulePlan(condition)
			ctx := qualificationContext(raw)
			var view userroute.View
			var parsed *userroute.View
			if view.Parse(raw) == userroute.Valid {
				parsed = &view
			}
			if qualificationApplyPlan(plan, condition, ctx, &userEvaluation{raw: raw}, parsed) != condition.Apply(ctx) {
				t.Fatalf("plan changed standalone truth for raw=%q expression=%q", raw, expression)
			}
		}
	}
	ctx := qualificationContext("qualification@example.test@target")
	var calls []string
	condition := NewConditionChan().Add(&qualificationPlanTrace{tb: t, want: ctx, calls: &calls, name: "ordinary", matched: true})
	if plan := compileUserRulePlan(condition); plan != nil {
		t.Fatal("non-user condition acquired a prepared runtime evaluator")
	}
	for _, matcher := range []*UserMatcher{NewUserMatcher(nil), {}, NewUserMatcher([]string{"attr:mode=US"})} {
		condition := NewConditionChan().Add(matcher)
		plan := compileUserRulePlan(condition)
		if qualificationApplyPlan(plan, condition, ctx, &userEvaluation{raw: ctx.GetUser()}, nil) {
			t.Fatal("empty or invalid matcher turned into an unconditional plan")
		}
	}
}

type qualificationPlanReloadDNS struct {
	qualificationDNS
	publish func()
}

func (d *qualificationPlanReloadDNS) LookupIP(domain string, option dns.IPOption) ([]xnet.IP, uint32, error) {
	if d.publish != nil {
		publish := d.publish
		d.publish = nil
		publish()
	}
	return d.qualificationDNS.LookupIP(domain, option)
}

func TestUserRouteQualificationFlatPlanPublishedGeneration(t *testing.T) {
	config := func(tag string) *Config {
		return &Config{DomainStrategy: Config_IpIfNonMatch, Rule: []*RoutingRule{{
			RuleTag: tag, UserEmail: []string{"landing:target;attr:a=00"}, Ip: qualificationIPRule(), TargetTag: &RoutingRule_Tag{Tag: tag},
		}}}
	}
	resolver := &qualificationPlanReloadDNS{qualificationDNS: qualificationDNS{ips: []xnet.IP{{192, 0, 2, 9}}}}
	r := new(Router)
	if err := r.Init(context.Background(), config("old"), resolver, nil, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	old := r.rules.Load()
	if (*old)[0].userPlan == nil {
		t.Fatal("published Rule has no compiled private user plan")
	}
	var publishErr error
	resolver.publish = func() { publishErr = r.ReloadRules(config("new"), false) }
	ctx := qualificationContext("qualification@example.test@target;a=00")
	first, err := r.PickRoute(ctx)
	if err != nil || publishErr != nil || first.GetOutboundTag() != "old" || first.GetRuleTag() != "old" {
		t.Fatalf("DNS retry mixed rule/plan generations: route=%v err=%v publish=%v", first, err, publishErr)
	}
	current := r.rules.Load()
	if current == old || (*current)[0].userPlan == nil || (*current)[0].userPlan == (*old)[0].userPlan {
		t.Fatal("reload did not publish a fresh whole Rule/plan")
	}
	bad := config("bad")
	bad.Rule[0].UserEmail = []string{"attr:a=UPPER"}
	if err := r.ReloadRules(bad, false); err == nil || r.rules.Load() != current {
		t.Fatal("invalid rule changed the published Rule/plan generation")
	}
	second, err := r.PickRoute(ctx)
	if err != nil || second.GetOutboundTag() != "new" || second.GetRuleTag() != "new" {
		t.Fatalf("new generation was not effective on the next decision: %v %v", second, err)
	}
}

func TestUserRouteQualificationFlatPlanKeepsOuterDefense(t *testing.T) {
	r := new(Router)
	invalid := "qualification@example.test@target;"
	if err := r.Init(context.Background(), &Config{Rule: []*RoutingRule{{UserEmail: []string{invalid}, TargetTag: &RoutingRule_Tag{Tag: "escape"}}}}, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	if (*r.rules.Load())[0].userPlan == nil || (*r.rules.Load())[0].userPlan.exact == nil {
		t.Fatal("test did not select the pure-literal fast path")
	}
	if _, err := r.PickRoute(qualificationContext(invalid)); !errors.Is(err, routing.ErrRouteDropped) {
		t.Fatal("literal fast path bypassed invalid-identity defense")
	}
}
