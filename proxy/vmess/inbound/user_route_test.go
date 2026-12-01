package inbound

import "testing"

func TestUserRouteVMessGenerationPreservesRawAndRejectsBeforeLookup(t *testing.T) {
	v := newUserByEmail(&DefaultConfig{})
	raw := " Alice@landing;mode=us"
	u, exists, err := v.getOrGenerate(raw)
	if err != nil || exists || u.Email != raw {
		t.Fatalf("structured generation: %v %v %v", u, exists, err)
	}
	if again, exists, err := v.getOrGenerate(raw); err != nil || !exists || again != u {
		t.Fatal("existing structured identity changed")
	}
	if user, _, err := v.getOrGenerate(" Alice@landing;mode=US"); err == nil || user != nil || len(v.cache) != 1 {
		t.Fatal("noncanonical cache hit or mutation")
	}
	legacy, _, err := v.getOrGenerate("Bob@EXAMPLE.COM")
	if err != nil || legacy.Email != "bob@example.com" {
		t.Fatal("legacy generator changed")
	}
}
