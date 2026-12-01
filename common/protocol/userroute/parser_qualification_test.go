package userroute

import (
	"fmt"
	"go/ast"
	"go/parser"
	gotoken "go/token"
	"strings"
	"testing"
	"unsafe"
)

func qualificationIdentity(principal string, facts int) string {
	var raw strings.Builder
	raw.WriteString(principal)
	raw.WriteString("@target")
	for key, left := 0, facts; left > 0; key++ {
		raw.WriteByte(';')
		raw.WriteByte(byte('a' + key))
		raw.WriteByte('=')
		n := min(left, MaxValuesPerKey)
		for value := range n {
			if value != 0 {
				raw.WriteByte(',')
			}
			fmt.Fprintf(&raw, "%02d", value)
		}
		left -= n
	}
	return raw.String()
}

func qualificationLimitIdentity() string {
	raw := qualificationIdentity("qualification@example.test", MaxFacts)
	start := strings.LastIndexByte(raw, '@') + 1
	return raw[:start] + strings.Repeat("a", MaxSuffixBytes-(len(raw)-start-len("target"))) + raw[start+len("target"):]
}

func qualificationInputs() []struct {
	name, raw string
	want      Status
} {
	valid := qualificationLimitIdentity()
	start := strings.LastIndexByte(valid, '@') + 1
	return []struct {
		name, raw string
		want      Status
	}{
		{"valid-limit", valid, Valid},
		{"invalid-first", valid[:start] + "!" + valid[start+1:], InvalidSyntax},
		{"uppercase-middle", strings.Replace(valid, ";d=", ";D=", 1), Noncanonical},
		{"invalid-last", valid[:len(valid)-1] + "!", InvalidSyntax},
		{"descending-values", strings.Replace(valid, "00,01", "01,00", 1), Noncanonical},
		{"duplicate-values", strings.Replace(valid, "00,01", "00,00", 1), Noncanonical},
		{"limit-plus-one", valid + "x", LimitExceeded},
	}
}

func TestUserRouteQualificationNearLimitAllocations(t *testing.T) {
	if MaxFacts != MaxKeys*MaxValuesPerKey || unsafe.Sizeof([MaxFacts]factSpan{}) != 1024 {
		t.Fatal("span capacity/layout differs from the checked V1 bound")
	}
	valid := qualificationLimitIdentity()
	start := strings.LastIndexByte(valid, '@') + 1
	if len(valid)-start != MaxSuffixBytes {
		t.Fatal("fixture does not exercise the suffix limit")
	}
	group := Group{Landing: valid[start : strings.IndexByte(valid[start:], ';')+start], Attributes: []Atom{{"h", "15"}}}
	for _, tc := range qualificationInputs() {
		t.Run(tc.name, func(t *testing.T) {
			var view View
			if got := view.Parse(tc.raw); got != tc.want {
				t.Fatalf("status=%s want=%s", got, tc.want)
			}
			if got := group.Match(&view); got != (tc.want == Valid) {
				t.Fatalf("invalid input rescued by group: %v", got)
			}
			if n := testing.AllocsPerRun(1000, func() {
				_ = Validate(tc.raw)
				view.Parse(tc.raw)
				group.Match(&view)
			}); n != 0 {
				t.Fatalf("low-level validation/parse/match allocations=%g", n)
			}
			if tc.want != Valid && view.FactCount() != 0 {
				t.Fatal("invalid input exposed partial facts")
			}
		})
	}
}

func TestUserRouteQualificationLegacyLeavesSpansUntouched(t *testing.T) {
	var view View
	if view.Parse(qualificationLimitIdentity()) != Valid || view.FactCount() != MaxFacts {
		t.Fatal("maximum-capacity fixture did not populate every span")
	}
	want := view.facts
	for _, raw := range []string{"", "qualification", "qualification;opaque@example.test", strings.Repeat("p", 65536) + "@EXAMPLE.TEST"} {
		if state := view.Parse(raw); state != Plain || view.facts != want || view.FactCount() != 0 {
			t.Fatal("legacy parse rewrote/cleared spans or adopted strict grammar")
		}
	}
}

func TestUserRouteQualificationNoRuntimeSortOrDefaultHookState(t *testing.T) {
	for _, name := range []string{"identity.go", "group.go", "search.go", "testhooks.go"} {
		file, err := parser.ParseFile(gotoken.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, imported := range file.Imports {
			if imported.Path.Value == `"sort"` || imported.Path.Value == `"slices"` {
				t.Fatalf("runtime identity code acquired sorting dependency: %s", name)
			}
		}
		if name != "testhooks.go" {
			continue
		}
		for _, declaration := range file.Decls {
			switch declaration := declaration.(type) {
			case *ast.FuncDecl:
				if declaration.Body == nil || len(declaration.Body.List) != 0 {
					t.Fatal("default hook is not an empty inlinable function")
				}
			case *ast.GenDecl:
				if declaration.Tok != gotoken.CONST {
					t.Fatal("default hooks acquired runtime storage/imports")
				}
			}
		}
	}
}

var qualificationDiagnostic error

func BenchmarkUserRouteQualificationLeaf(b *testing.B) {
	if testHooksEnabled {
		b.Skip("counting hooks are excluded from CPU/allocation qualification")
	}
	for _, tc := range qualificationInputs() {
		b.Run(tc.name, func(b *testing.B) {
			var view View
			group := Group{Attributes: []Atom{{"h", "15"}}}
			b.ReportAllocs()
			for b.Loop() {
				view.Parse(tc.raw)
				group.Match(&view)
			}
		})
	}
}

func BenchmarkUserRouteQualificationDiagnostics(b *testing.B) {
	if testHooksEnabled {
		b.Skip("counting hooks are excluded from CPU/allocation qualification")
	}
	raw := qualificationLimitIdentity() + "x"
	b.Run("sentinel", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			qualificationDiagnostic = Validate(raw)
		}
	})
	b.Run("formatted-api-error", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			qualificationDiagnostic = fmt.Errorf("invalid qualification identity: %w", Validate(raw))
		}
	})
}
