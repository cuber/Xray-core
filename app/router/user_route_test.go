package router

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/features/routing"
	routing_session "github.com/xtls/xray-core/features/routing/session"
)

func TestUserRouteMatcher(t *testing.T) {
	for _, tc := range []struct {
		rules    []string
		identity string
		want     bool
	}{
		{[]string{"landing:a;attr:bypass=google;attr:mode=us"}, "Alice@a;bypass=finance,google;mode=us", true},
		{[]string{"landing:a;attr:bypass=google;attr:mode=us"}, "Alice@b;bypass=google;mode=us", false},
		{[]string{"landing:a;attr:bypass=google;attr:mode=us"}, "Alice@a;bypass=google", false},
		{[]string{"landing:b", "attr:mode=us"}, "Alice@a;mode=us", true},
		{[]string{"attr:bypass=finance;attr:bypass=google"}, "Alice@a;bypass=google", false},
		{[]string{"landing:k"}, "Alice@\u212a", true},
		{[]string{"domain:a"}, "Alice@a;mode=us", true},
		{[]string{"landing:a"}, "Alice@A", true},
		{[]string{"regexp:.*", "Alice@a;"}, "Alice@a;", false},
		{[]string{"regexp:.*"}, "Alice@A;mode=us", false},
		{[]string{"Alice;literal"}, "Alice;literal", true},
		{[]string{"regexp:;"}, "Alice;literal", true},
		{[]string{"attr:mode=us"}, "Alice@a;other=known", false},
	} {
		t.Run(fmt.Sprint(tc.rules, tc.identity), func(t *testing.T) {
			m, err := CompileUserMatcher(tc.rules)
			if err != nil {
				t.Fatal(err)
			}
			if got := m.Apply(contractUserContext{user: tc.identity}); got != tc.want {
				t.Fatalf("match %v, want %v", got, tc.want)
			}
		})
	}
}

func TestUserRouteInvalidCompileAndAtomicReload(t *testing.T) {
	for _, expression := range []string{"landing:", "attr:mode=US", "landing:a;domain:a", "attr:mode=us;"} {
		rule := &RoutingRule{RuleTag: "invalid", UserEmail: []string{expression}}
		if _, err := rule.BuildCondition(); err == nil {
			t.Fatalf("compiled %q", expression)
		}
	}
	inputs := make([]string, 129)
	for i := range inputs {
		inputs[i] = "landing:a"
	}
	if _, err := CompileUserMatcher(inputs); err == nil {
		t.Fatal("dedup bypassed raw group limit")
	}
	r := new(Router)
	old := reloadTestRule("old")
	if err := r.Init(context.Background(), &Config{Rule: []*RoutingRule{old}}, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	before := r.rules.Load()
	bad := reloadTestRule("bad")
	bad.UserEmail = []string{"landing:a;attr:mode=US"}
	if err := r.ReloadRules(&Config{Rule: []*RoutingRule{bad}}, false); err == nil {
		t.Fatal("invalid reload succeeded")
	}
	if r.rules.Load() != before {
		t.Fatal("invalid reload published rules")
	}
}

func TestUserRouteRouterDefenseBeforeAnyRuleOrScript(t *testing.T) {
	for _, script := range []string{"", `return function(ctx) return "escape" end`} {
		if script != "" {
			script = writeRouteScript(t, `function HandleRoute(ctx) return "escape" end`)
		}
		r := new(Router)
		if err := r.Init(context.Background(), &Config{Script: script, Rule: []*RoutingRule{reloadTestRule("escape")}}, nil, nil, nil); err != nil {
			t.Fatal(err)
		}
		ctx := &routing_session.Context{Inbound: &session.Inbound{Tag: "entry", User: &protocol.MemoryUser{Email: "Alice@a;"}}}
		if _, err := r.PickRoute(ctx); !errors.Is(err, routing.ErrRouteDropped) {
			t.Fatalf("invalid identity escaped: %v", err)
		}
		fallback, loopback := r.LoopGuards()
		if fallback != 0 || loopback != 0 {
			t.Fatal("identity error polluted loop counters")
		}
		r.Close()
	}
}

func BenchmarkUserRouteMatcher(b *testing.B) {
	for _, count := range []int{1, 8, 64, 128} {
		b.Run(fmt.Sprintf("clauses=%d", count), func(b *testing.B) {
			users := make([]string, count)
			for i := range users {
				users[i] = fmt.Sprintf("landing:a%d;attr:mode=us", i)
			}
			m, err := CompileUserMatcher(users)
			if err != nil {
				b.Fatal(err)
			}
			var ctx routing.Context = &contractUserContext{user: fmt.Sprintf("alice@a%d;mode=us", count-1)}
			b.ReportAllocs()
			for b.Loop() {
				if !m.Apply(ctx) {
					b.Fatal("miss")
				}
			}
		})
	}
}

func BenchmarkUserRouteLegacyMatcher(b *testing.B) {
	for _, raw := range []string{"Alice@a", "Alice@A", strings.Repeat("p", 1024) + "@a"} {
		b.Run(fmt.Sprint(len(raw)), func(b *testing.B) {
			m := NewUserMatcher([]string{"domain:a"})
			var ctx routing.Context = &contractUserContext{user: raw}
			b.ReportAllocs()
			for b.Loop() {
				if !m.Apply(ctx) {
					b.Fatal("miss")
				}
			}
		})
	}
}
