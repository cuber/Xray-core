package dispatcher

import (
	"testing"

	"github.com/xtls/xray-core/app/router"
	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/features/routing"
)

type qualificationMetadataRoute struct {
	routing.Context
	tag, ruleTag       string
	out, rules, groups int
}

func (r *qualificationMetadataRoute) GetOutboundTag() string { r.out++; return r.tag }
func (r *qualificationMetadataRoute) GetRuleTag() string     { r.rules++; return r.ruleTag }
func (r *qualificationMetadataRoute) GetOutboundGroupTags() []string {
	r.groups++
	return []string{"unused-group"}
}

type qualificationLegacyPlugin struct {
	routing.Router
	result *qualificationMetadataRoute
	err    error
	calls  int
}

func (r *qualificationLegacyPlugin) PickRoute(ctx routing.Context) (routing.Route, error) {
	r.calls++
	r.result.Context = ctx
	return r.result, r.err
}

type qualificationPromotedOverride struct {
	*router.Router
	calls int
}

func (r *qualificationPromotedOverride) PickRoute(routing.Context) (routing.Route, error) {
	r.calls++
	return nil, common.ErrNoClue
}

type qualificationNoncomparablePicker struct {
	routing.Router
	marker     []byte
	full, fast *int
}

func (r qualificationNoncomparablePicker) PickRoute(ctx routing.Context) (routing.Route, error) {
	*r.full++
	return &qualificationMetadataRoute{Context: ctx, tag: "selected", ruleTag: "plugin"}, nil
}

func (r qualificationNoncomparablePicker) RouteTagOwner() routing.Router { return r }
func (r qualificationNoncomparablePicker) PickRouteTags(routing.Context) (string, string, error) {
	*r.fast++
	return "wrong-default", "wrong", nil
}

func TestUserRouteQualificationTagsLegacyPluginFallback(t *testing.T) {
	for _, tc := range []struct {
		name, tag, ruleTag string
		err                error
		selected, fallback int
		out, rules         int
	}{
		{name: "selected", tag: "selected", ruleTag: "plugin-rule", selected: 1, out: 1, rules: 1},
		{name: "unknown", tag: "unknown", out: 1},
		{name: "no-clue", err: common.ErrNoClue, fallback: 1},
		{name: "dropped", err: errors.New("fixture drop").Base(routing.ErrRouteDropped)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, ctx, manager, _ := qualificationPairedFixture(t, 1, "legacy_only")
			plugin := &qualificationLegacyPlugin{result: &qualificationMetadataRoute{tag: tc.tag, ruleTag: tc.ruleTag}, err: tc.err}
			if err := d.Init(&Config{}, manager, plugin, d.policy, d.stats); err != nil {
				t.Fatal(err)
			}
			if d.tagRouter != nil {
				t.Fatal("old plugin unexpectedly opted in to tag routing")
			}
			if err := qualificationDispatchPayload(d, ctx, net.TCPDestination(net.DomainAddress("plugin.example.test"), 443)); err != nil {
				t.Fatal(err)
			}
			if plugin.calls != 1 || manager.selected.hits != tc.selected || manager.fallback.hits != tc.fallback || plugin.result.out != tc.out || plugin.result.rules != tc.rules || plugin.result.groups != 0 {
				t.Fatalf("plugin metadata/default behavior changed: calls=%d selected=%+v fallback=%+v route=%+v", plugin.calls, manager.selected, manager.fallback, plugin.result)
			}
		})
	}
}

func TestUserRouteQualificationTagsPromotedOverrideFallback(t *testing.T) {
	d, ctx, manager, _ := qualificationPairedFixture(t, 1, "legacy_only")
	wrapped := &qualificationPromotedOverride{Router: d.router.(*router.Router)}
	if err := d.Init(&Config{}, manager, wrapped, d.policy, d.stats); err != nil {
		t.Fatal(err)
	}
	if d.tagRouter != nil {
		t.Fatal("promoted PickRouteTags bypasses wrapper's PickRoute override")
	}
	if err := qualificationDispatchPayload(d, ctx, net.TCPDestination(net.DomainAddress("wrapper.example.test"), 443)); err != nil {
		t.Fatal(err)
	}
	if wrapped.calls != 1 || manager.fallback.hits != 1 || manager.selected.hits != 0 {
		t.Fatalf("wrapper override skipped: calls=%d selected=%+v fallback=%+v", wrapped.calls, manager.selected, manager.fallback)
	}
}

func TestUserRouteQualificationTagsNoncomparableFallback(t *testing.T) {
	d, ctx, manager, _ := qualificationPairedFixture(t, 1, "legacy_only")
	full, fast := 0, 0
	plugin := qualificationNoncomparablePicker{marker: []byte{1}, full: &full, fast: &fast}
	if err := d.Init(&Config{}, manager, plugin, d.policy, d.stats); err != nil {
		t.Fatal(err)
	}
	if d.tagRouter != nil {
		t.Fatal("noncomparable optional picker must use legacy interface")
	}
	if err := qualificationDispatchPayload(d, ctx, net.TCPDestination(net.DomainAddress("value-router.example.test"), 443)); err != nil {
		t.Fatal(err)
	}
	if full != 1 || fast != 0 || manager.selected.hits != 1 {
		t.Fatalf("noncomparable fallback full=%d fast=%d selected=%d", full, fast, manager.selected.hits)
	}
}

func TestUserRouteQualificationTagsBuiltinAndForcedExit(t *testing.T) {
	d, ctx, manager, _ := qualificationPairedFixture(t, 1, "legacy_only")
	if d.tagRouter == nil {
		t.Fatal("real builtin router did not opt in")
	}
	ctx = session.SetForcedOutboundTagToContext(ctx, "selected")
	if err := qualificationDispatchPayload(d, ctx, net.TCPDestination(net.DomainAddress("forced.example.test"), 443)); err != nil {
		t.Fatal(err)
	}
	if manager.selected.hits != 1 || manager.fallback.hits != 0 {
		t.Fatal("forced exit behavior changed")
	}
}

func TestUserRouteQualificationTagsBuiltinMissingTargets(t *testing.T) {
	for _, tc := range []struct {
		name, expression, target, forced string
		selected, fallback               int
	}{
		{name: "unknown", expression: "domain:landing", target: "unknown"},
		{name: "no-clue", expression: "domain:absent", target: "selected", fallback: 1},
		{name: "forced-unknown", expression: "domain:landing", target: "selected", forced: "unknown"},
		{name: "forced-selected", expression: "domain:absent", target: "unknown", forced: "selected", selected: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, ctx, manager, _ := qualificationPairedFixture(t, 1, "legacy_only")
			builtin := d.router.(*router.Router)
			if err := builtin.ReloadRules(&router.Config{Rule: []*router.RoutingRule{{
				RuleTag: "fixture-rule", UserEmail: []string{tc.expression}, TargetTag: &router.RoutingRule_Tag{Tag: tc.target},
			}}}, false); err != nil {
				t.Fatal(err)
			}
			if d.tagRouter == nil {
				t.Fatal("test did not select the builtin fast path")
			}
			if tc.forced != "" {
				ctx = session.SetForcedOutboundTagToContext(ctx, tc.forced)
			}
			if err := qualificationDispatchPayload(d, ctx, net.TCPDestination(net.DomainAddress("target-behavior.example.test"), 443)); err != nil {
				t.Fatal(err)
			}
			if manager.selected.hits != tc.selected || manager.fallback.hits != tc.fallback {
				t.Fatalf("target/default behavior selected=%+v fallback=%+v", manager.selected, manager.fallback)
			}
		})
	}
}
