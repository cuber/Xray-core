package userroute

import (
	"math/bits"
	"strings"
	"testing"
)

func TestUserRouteMembershipComparisonBound(t *testing.T) {
	for _, facts := range []int{0, 1, 8, 32, 128} {
		raw := "Alice@a"
		remaining := facts
		for key := byte('a'); remaining > 0; key++ {
			count := min(remaining, 16)
			raw += ";" + string(key) + "="
			for value := 0; value < count; value++ {
				if value > 0 {
					raw += ","
				}
				raw += string(byte('a' + value))
			}
			remaining -= count
		}
		var view View
		if state := view.Parse(raw); state != Plain && state != Valid {
			t.Fatal(state)
		}
		for _, predicates := range []int{1, 8, 64, 512, 2048} {
			comparisons := 0
			for range predicates {
				found, count := view.find("z", "z")
				if found {
					t.Fatal("negative lookup matched")
				}
				comparisons += count
			}
			if comparisons > predicates*bits.Len(uint(facts)) {
				t.Fatalf("A=%d F=%d comparisons=%d", predicates, facts, comparisons)
			}
		}
	}
}

func BenchmarkUserRouteLeaf(b *testing.B) {
	for _, raw := range []string{"Alice@a;bypass=finance,google;mode=us", "Alice@a;mode=US", "Alice@a;" + strings.Repeat("k", 513)} {
		b.Run(raw[:min(20, len(raw))], func(b *testing.B) {
			var view View
			b.ReportAllocs()
			for b.Loop() {
				view.Parse(raw)
				view.Has("mode", "us")
			}
		})
	}
}
