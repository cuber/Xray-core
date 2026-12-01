package userroute

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"unsafe"
)

type vector struct {
	Raw        string `json:"raw"`
	Status     string `json:"status"`
	Expression string `json:"expression"`
	Match      bool   `json:"match"`
}

func vectors(t testing.TB) ([]vector, []string) {
	t.Helper()
	data, err := os.ReadFile("testdata/v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Version            int      `json:"version"`
		Identities         []vector `json:"identities"`
		InvalidExpressions []string `json:"invalid_expressions"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.Version != 1 {
		t.Fatal("unknown vector version")
	}
	return fixture.Identities, fixture.InvalidExpressions
}

func TestUserRouteGolden(t *testing.T) {
	cases, invalidExpressions := vectors(t)
	for i, tc := range cases {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			var view View
			if status := view.Parse(tc.Raw); status.String() != tc.Status {
				t.Fatalf("status %s, want %s", status, tc.Status)
			}
			if got := Validate(tc.Raw); (got == nil) != (tc.Status == "valid" || tc.Status == "plain") {
				t.Fatalf("validation %v", got)
			}
			group, err := ParseGroup(tc.Expression)
			if err != nil {
				t.Fatal(err)
			}
			if got := group.Match(&view); got != tc.Match {
				t.Fatalf("match %v, want %v", got, tc.Match)
			}
			if got := reference(tc.Raw, tc.Expression); got != tc.Match {
				t.Fatalf("reference %v, want %v", got, tc.Match)
			}
		})
	}
	for _, expr := range invalidExpressions {
		if _, err := ParseGroup(expr); err == nil {
			t.Fatalf("accepted %q", expr)
		}
	}
}

// The deliberately simple test oracle does not use span parsing or binary lookup.
func reference(raw, expression string) bool {
	at := strings.LastIndex(raw, "@")
	landing := ""
	facts := map[string]bool{}
	if at >= 0 {
		suffix := raw[at+1:]
		if strings.Contains(suffix, ";") {
			if len(suffix) > 512 {
				return false
			}
			parts := strings.Split(suffix, ";")
			landing = parts[0]
			validToken := func(s string, max int, dot bool) bool {
				if len(s) == 0 || len(s) > max {
					return false
				}
				for _, c := range []byte(s) {
					if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || dot && c == '.') {
						return false
					}
				}
				return true
			}
			if !validToken(landing, 255, true) || len(parts)-1 > 8 {
				return false
			}
			previous := ""
			for _, field := range parts[1:] {
				pair := strings.Split(field, "=")
				if len(pair) != 2 || !validToken(pair[0], 32, false) || pair[0] <= previous {
					return false
				}
				previous = pair[0]
				values := strings.Split(pair[1], ",")
				if len(values) > 16 || !slices.IsSorted(values) {
					return false
				}
				for i, value := range values {
					if !validToken(value, 64, true) || i > 0 && value == values[i-1] {
						return false
					}
					facts[pair[0]+"="+value] = true
				}
			}
		} else {
			landing = strings.ToLower(suffix)
		}
	}
	for _, atom := range strings.Split(expression, ";") {
		if value, ok := strings.CutPrefix(atom, "landing:"); ok {
			if value != landing {
				return false
			}
		} else if value, ok := strings.CutPrefix(atom, "attr:"); ok {
			if !facts[value] {
				return false
			}
		} else {
			return false
		}
	}
	return true
}

func TestUserRouteBoundsAndReuse(t *testing.T) {
	var view View
	maximum := "alice@" + strings.Repeat("l", 255) + ";a=" + strings.Repeat("x", 64) + ";b=" + strings.Repeat("x", 64) + ";c=" + strings.Repeat("x", 64) + ";d=" + strings.Repeat("x", 53)
	if got := view.Parse(maximum); got != Valid {
		t.Fatal(got)
	}
	if got := view.Parse(maximum + "x"); got != LimitExceeded {
		t.Fatal(got)
	}
	if view.FactCount() != 0 || view.Has("a", strings.Repeat("x", 64)) {
		t.Fatal("partial facts escaped")
	}
	values := "a,b,c,d,e,f,g,h,i,j,k,l,m,n,o,p"
	full := "alice@a"
	for _, key := range "abcdefgh" {
		full += ";" + string(key) + "=" + values
	}
	if got := view.Parse(full); got != Valid || view.FactCount() != MaxFacts {
		t.Fatalf("%s: %d facts", got, view.FactCount())
	}
	if !view.Has("h", "p") || view.Has("h", "q") || view.Has("0", "a") || view.Has("z", "a") {
		t.Fatal("binary lookup")
	}
	if got := view.Parse(full + ";i=a"); got != LimitExceeded {
		t.Fatal(got)
	}
	if got := view.Parse("alice@a;k=" + values + ",q"); got != LimitExceeded {
		t.Fatal(got)
	}
	if got := view.Parse("bob@Example.com"); got != Plain || view.FactCount() != 0 || view.Landing() != "example.com" {
		t.Fatal("legacy reuse")
	}
	longPrincipal := strings.Repeat("p", 70000)
	if got := view.Parse(longPrincipal + "@a;k=v"); got != Valid || view.Principal() != longPrincipal || !view.Has("k", "v") {
		t.Fatal("suffix-relative offsets")
	}
	if got := view.Parse("u@\u212a"); got != Plain || view.Landing() != "k" {
		t.Fatal("Unicode legacy lower")
	}
	if unsafe.Sizeof(view.facts) != 1024 {
		t.Fatalf("fact size %d", unsafe.Sizeof(view.facts))
	}
	for _, expr := range []string{strings.Repeat("x", MaxAlternativeBytes+1), "attr:a=a" + strings.Repeat(";attr:a=b", MaxAtoms)} {
		if _, err := ParseGroup(expr); err == nil {
			t.Fatal("unbounded expression")
		}
	}
}

func TestUserRouteNoAllocations(t *testing.T) {
	group, err := ParseGroup("landing:a;attr:bypass=google;attr:mode=us")
	if err != nil {
		t.Fatal(err)
	}
	var view View
	for _, raw := range []string{"Alice@a;bypass=finance,google;mode=us", "Alice@A;mode=us", "alice"} {
		if n := testing.AllocsPerRun(1000, func() { _ = Validate(raw); view.Parse(raw); group.Match(&view) }); n != 0 {
			t.Fatalf("%q: %v allocations", raw, n)
		}
	}
}

func FuzzUserRouteIdentity(f *testing.F) {
	cases, _ := vectors(f)
	for _, tc := range cases {
		f.Add(tc.Raw)
	}
	f.Add(strings.Repeat("p", 70000) + "@a;a=1;a-b=1;a0=1")
	f.Fuzz(func(t *testing.T, raw string) {
		var view View
		status := view.Parse(raw)
		if (status.Err() == nil) != (Validate(raw) == nil) {
			t.Fatal("validation disagreement")
		}
		for _, expression := range []string{"landing:a", "attr:a=1", "attr:mode=us", "attr:bypass=finance;attr:bypass=google"} {
			group, err := ParseGroup(expression)
			if err != nil {
				t.Fatal(err)
			}
			if group.Match(&view) != reference(raw, expression) {
				t.Fatalf("oracle disagrees: %q", expression)
			}
		}
	})
}

func FuzzUserRouteExpression(f *testing.F) {
	_, invalid := vectors(f)
	for _, expr := range append(invalid, "attr:a=1;attr:a-b=1;attr:a0=1", "landing:a;attr:bypass=google") {
		f.Add(expr)
	}
	f.Fuzz(func(t *testing.T, expression string) {
		group, err := ParseGroup(expression)
		if err != nil {
			return
		}
		var view View
		for _, raw := range []string{"alice@a;a=1;a-b=1;a0=1", "alice@a;bypass=google", "alice@A;mode=us", "alice"} {
			view.Parse(raw)
			if group.Match(&view) != reference(raw, expression) {
				t.Fatal("expression oracle disagrees")
			}
		}
	})
}
