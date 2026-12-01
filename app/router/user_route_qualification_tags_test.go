package router

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/xtls/xray-core/common"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/features/routing"
)

func TestUserRouteQualificationTagsMatchesFullRoute(t *testing.T) {
	for _, count := range []int{1, 8, 512} {
		for _, kind := range []string{"legacy", "unused", "typed", "typed-miss", "legacy-dns", "typed-dns", "typed-dns-miss"} {
			t.Run(fmt.Sprintf("%s/R=%d", kind, count), func(t *testing.T) {
				r, ctx, resolver := qualificationRouteFixture(t, count, kind)
				full, fullErr := r.PickRoute(ctx)
				firstDNS := resolver.calls
				tag, ruleTag, tagErr := r.PickRouteTags(ctx)
				if (fullErr == nil) != (tagErr == nil) || errors.Is(fullErr, common.ErrNoClue) != errors.Is(tagErr, common.ErrNoClue) {
					t.Fatalf("error mismatch: full=%v tags=%v", fullErr, tagErr)
				}
				if fullErr == nil && (tag != full.GetOutboundTag() || ruleTag != full.GetRuleTag()) {
					t.Fatalf("metadata mismatch: full=%s/%s tags=%s/%s", full.GetOutboundTag(), full.GetRuleTag(), tag, ruleTag)
				}
				if resolver.calls != 2*firstDNS {
					t.Fatalf("DNS count changed: full=%d tags=%d", firstDNS, resolver.calls-firstDNS)
				}
			})
		}
	}
}

func TestUserRouteQualificationTagsKeepsScriptAndDefense(t *testing.T) {
	for _, withScript := range []bool{false, true} {
		config := &Config{Rule: []*RoutingRule{{RuleTag: "selected-rule", InboundTag: []string{"entry"}, TargetTag: &RoutingRule_Tag{Tag: "selected"}}}}
		if withScript {
			config.Script = writeRouteScript(t, `function HandleRoute(ctx) return "selected", "selected-rule" end`)
		}
		r := new(Router)
		if err := r.Init(context.Background(), config, nil, nil, nil); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { r.Close() })
		if withScript {
			if _, _, err := r.PickRouteTags(qualificationContext("user@example.test@target")); !errors.Is(err, routing.ErrRouteDropped) {
				t.Fatalf("unstarted script escaped: %v", err)
			}
		}
		if err := r.Start(); err != nil {
			t.Fatal(err)
		}
		for _, raw := range []string{"user@example.test@target", "user@example.test@target;mode=us", "user@example.test@target;"} {
			ctx := qualificationContext(raw)
			full, fullErr := r.PickRoute(ctx)
			tag, ruleTag, tagErr := r.PickRouteTags(ctx)
			if errors.Is(fullErr, routing.ErrRouteDropped) != errors.Is(tagErr, routing.ErrRouteDropped) || (fullErr == nil) != (tagErr == nil) {
				t.Fatalf("script=%v raw=%q full=%v tags=%v", withScript, raw, fullErr, tagErr)
			}
			if fullErr == nil && (tag != full.GetOutboundTag() || ruleTag != full.GetRuleTag()) {
				t.Fatalf("script metadata mismatch: %s/%s vs %s/%s", tag, ruleTag, full.GetOutboundTag(), full.GetRuleTag())
			}
		}
	}
}

func TestUserRouteQualificationTagsWebhookExactlyOnce(t *testing.T) {
	var posts atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		defer req.Body.Close()
		var body event
		if req.Method != http.MethodPost || json.NewDecoder(req.Body).Decode(&body) != nil || body.Email == nil || *body.Email != "user@example.test@target;mode=us" || body.OutboundTag == nil || *body.OutboundTag != "selected" {
			t.Error("webhook lost request identity or selected metadata")
		}
		posts.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	r := new(Router)
	config := &Config{Rule: []*RoutingRule{{
		RuleTag: "selected-rule", UserEmail: []string{"landing:target;attr:mode=us"},
		TargetTag: &RoutingRule_Tag{Tag: "selected"}, Webhook: &WebhookConfig{Url: server.URL},
	}}}
	if err := r.Init(context.Background(), config, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	ctx := qualificationContext("user@example.test@target;mode=us")
	if _, err := r.PickRoute(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.PickRouteTags(ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if posts.Load() != 2 {
		t.Fatalf("two decisions must emit two webhooks, got %d", posts.Load())
	}
}

func TestUserRouteQualificationTagsKeepsDNSSnapshot(t *testing.T) {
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
	var publishErr error
	resolver.publish = func() { publishErr = r.ReloadRules(config("new"), false) }
	ctx := qualificationContext("user@example.test@target;a=00")
	tag, ruleTag, err := r.PickRouteTags(ctx)
	if err != nil || publishErr != nil || tag != "old" || ruleTag != "old" {
		t.Fatalf("mixed DNS publication: %s/%s err=%v publish=%v", tag, ruleTag, err, publishErr)
	}
	tag, ruleTag, err = r.PickRouteTags(ctx)
	if err != nil || tag != "new" || ruleTag != "new" {
		t.Fatalf("next request missed publication: %s/%s %v", tag, ruleTag, err)
	}
}
