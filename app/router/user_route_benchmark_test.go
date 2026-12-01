package router

import (
	"context"
	"fmt"
	"testing"

	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	routing_session "github.com/xtls/xray-core/features/routing/session"
)

// This fixture also compiles unchanged against the frozen pre-feature tree.
func BenchmarkUserRouteRouter(b *testing.B) {
	for _, size := range []int{1, 8, 64, 512} {
		for _, kind := range []string{"legacy", "unused", "typed"} {
			b.Run(fmt.Sprintf("%s/%d", kind, size), func(b *testing.B) {
				rules := make([]*RoutingRule, 0, size+1)
				if kind == "unused" {
					rules = append(rules, &RoutingRule{InboundTag: []string{"entry"}, TargetTag: &RoutingRule_Tag{Tag: "out"}})
				}
				for i := 0; i < size; i++ {
					user := fmt.Sprintf("domain:landing%d", i)
					if kind != "legacy" {
						user = fmt.Sprintf("landing:landing%d;attr:mode=us", i)
					}
					rules = append(rules, &RoutingRule{UserEmail: []string{user}, TargetTag: &RoutingRule_Tag{Tag: "out"}})
				}
				r := new(Router)
				if err := r.Init(context.Background(), &Config{Rule: rules}, nil, nil, nil); err != nil {
					b.Fatal(err)
				}
				b.Cleanup(func() { r.Close() })
				raw := fmt.Sprintf("Alice@landing%d", size-1)
				if kind == "typed" {
					raw += ";mode=us"
				}
				ctx := &routing_session.Context{Inbound: &session.Inbound{Tag: "entry", User: &protocol.MemoryUser{Email: raw}}}
				b.ReportAllocs()
				for b.Loop() {
					if _, err := r.PickRoute(ctx); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
