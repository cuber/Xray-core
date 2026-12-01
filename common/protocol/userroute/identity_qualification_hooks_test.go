//go:build xray_testhooks

package userroute

import (
	"fmt"
	"math/bits"
	"strings"
	"testing"
)

func TestUserRouteQualificationSearchRanges(t *testing.T) {
	for _, raw := range []string{
		"qualification@example.test@target;mode=us",
		"qualification;opaque@example.test@target;mode=us",
		"qualification;opaque@example.test@target",
		"qualification;without-final-delimiter",
		"qualification@example.test",
	} {
		ResetTestWork()
		structured := IsStructured(raw)
		work := ReadTestWork()
		semi, at := strings.IndexByte(raw, ';'), strings.LastIndexByte(raw, '@')
		wantSemi := len(raw)
		if semi >= 0 {
			wantSemi = semi + 1
		}
		if work.Recognitions != 1 || work.Search[searchRecognitionSemi] != (TestSearchWork{1, uint64(wantSemi)}) {
			t.Fatalf("actual recognition search=%+v", work)
		}
		if semi < 0 {
			if work.SearchCalls != 1 || structured {
				t.Fatal("recognition searched past the decisive missing semicolon")
			}
			continue
		}
		wantAt := len(raw)
		if at >= 0 {
			wantAt = len(raw) - at
		}
		if work.Search[searchRecognitionAt] != (TestSearchWork{1, uint64(wantAt)}) {
			t.Fatalf("reverse logical range=%+v", work)
		}
		if at >= 0 && semi < at {
			i := strings.IndexByte(raw[at+1:], ';')
			n := len(raw) - at - 1
			if i >= 0 {
				n = i + 1
			}
			if work.Search[searchRecognitionSuffix] != (TestSearchWork{1, uint64(n)}) {
				t.Fatalf("suffix logical range=%+v", work)
			}
		}
	}
}

func TestUserRouteQualificationCanonicalWork(t *testing.T) {
	for _, facts := range []int{0, 1, 8, 32, 128} {
		t.Run(fmt.Sprint(facts), func(t *testing.T) {
			raw := qualificationIdentity(strings.Repeat("p", 8192)+"@example.test", facts)
			var view View
			ResetTestWork()
			state := view.Parse(raw)
			work := ReadTestWork()
			if work.Parses != 1 || work.Recognitions != 1 || view.FactCount() != facts {
				t.Fatalf("parse count/facts: %+v", work)
			}
			if facts == 0 {
				if state != Plain || work.ViewScans != 0 || work.TokenBytes != 0 {
					t.Fatalf("legacy path scanned strict tokens: %+v", work)
				}
				return
			}
			keys := (facts + MaxValuesPerKey - 1) / MaxValuesPerKey
			if state != Valid || work.ViewScans != 1 || work.ValidationScans != 0 || work.FactWrites != uint64(facts) ||
				work.TokenBytes != uint64(len("target")+keys+2*facts) || work.KeyOrders != uint64(keys-1) || work.ValueOrders != uint64(facts-keys) {
				t.Fatalf("actual token/order work F=%d: %+v", facts, work)
			}
			if work.OrderBytes > 2*work.TokenBytes || work.SearchBytes > 4*uint64(len(raw)) {
				t.Fatalf("linear scan/order bound exceeded: %+v", work)
			}
			for i := 1; i < view.FactCount(); i++ {
				pk, pv := view.Fact(i - 1)
				k, v := view.Fact(i)
				if pk > k || pk == k && pv >= v {
					t.Fatal("written spans are not canonical without sorting/union")
				}
			}
			t.Logf("F=%d recognition=%d parse=%d searchCalls=%d logicalSearchBytes=%d tokenBytes=%d keyOrders=%d valueOrders=%d orderBytes=%d", facts, work.Recognitions, work.Parses, work.SearchCalls, work.SearchBytes, work.TokenBytes, work.KeyOrders, work.ValueOrders, work.OrderBytes)
		})
	}
}

func TestUserRouteQualificationInvalidWork(t *testing.T) {
	inputs := qualificationInputs()
	for _, tc := range []struct {
		suffix string
		want   Status
	}{
		{"target;a-b=1;a0=1;a=1", Noncanonical},
		{"target;a=1;a=2", Noncanonical},
		{"target;b=1;a=1", Noncanonical},
		{"target;a=1;", InvalidSyntax},
	} {
		inputs = append(inputs, struct {
			name, raw string
			want      Status
		}{tc.suffix, strings.Repeat("p", 65536) + "@" + tc.suffix, tc.want})
	}
	for _, tc := range inputs {
		if tc.want == Valid {
			continue
		}
		var view View
		ResetTestWork()
		state := view.Parse(tc.raw)
		work := ReadTestWork()
		if state != tc.want || view.FactCount() != 0 || work.ViewScans != 1 || work.Parses != 1 {
			t.Fatalf("invalid admitted or rescanned %q: %s %+v", tc.name, state, work)
		}
		if work.SearchBytes+work.TokenBytes+work.OrderBytes > 8*uint64(len(tc.raw)) || work.FactWrites > MaxFacts || work.Memberships != 0 {
			t.Fatalf("invalid bounded-work violation %q: %+v", tc.name, work)
		}
		t.Logf("%s state=%s measured=%+v", tc.name, state, work)
	}
}

func TestUserRouteQualificationBareTokenOrderingWork(t *testing.T) {
	for _, raw := range []string{
		"qualification@example.test@target;a=1;a-b=1;a0=1",
		"qualification@example.test@target;" + strings.Repeat("a", 31) + "-=" + strings.Repeat("a", 63) + "0," + strings.Repeat("a", 63) + "1;" + strings.Repeat("a", 31) + "0=" + strings.Repeat("a", 63) + "0," + strings.Repeat("a", 63) + "1",
	} {
		var view View
		ResetTestWork()
		if view.Parse(raw) != Valid {
			t.Fatal("canonical bare-token fixture rejected")
		}
		work := ReadTestWork()
		if work.KeyOrders+work.ValueOrders != uint64(view.FactCount()-1) || work.OrderBytes > 2*work.TokenBytes {
			t.Fatalf("ordering rescanned tokens per fact: %+v", work)
		}
		t.Logf("canonical common-prefix ordering: %+v", work)
	}
}

func TestUserRouteQualificationMembershipWork(t *testing.T) {
	for _, facts := range []int{0, 1, 8, 32, 128} {
		var view View
		view.Parse(qualificationIdentity("qualification@example.test", facts))
		for _, atoms := range []int{1, 8, 64, 512, 2048} {
			ResetTestWork()
			for range atoms {
				if view.Has("z", "zz") {
					t.Fatal("missing tuple matched")
				}
			}
			w := ReadTestWork()
			if w.Memberships != uint64(atoms) || w.TupleComparisons > uint64(atoms*bits.Len(uint(facts))) || w.TokenBytes != 0 || w.ViewScans != 0 || w.KeyOrders != 0 || w.ValueOrders != 0 {
				t.Fatalf("membership reparsed or exceeded logarithmic tuple bound F=%d A=%d: %+v", facts, atoms, w)
			}
		}
	}
}
