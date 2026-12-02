package observatory

import (
	"net/url"
	"strings"
	"testing"
)

func TestDisplayProbeURL(t *testing.T) {
	for _, raw := range []string{
		"https://user:credential@example.invalid/check?token=credential#credential",
		"https://example.invalid/check?unknown=credential&%74oken=credential&token=credential",
		"https://example.invalid/check?bad=%zz&token=credential",
		"https://example.invalid/%zz?token=credential",
	} {
		if got := DisplayProbeURL(raw); strings.Contains(got, "credential") || strings.Contains(got, "user:") {
			t.Fatalf("unsafe display URL: %q", got)
		}
	}
	if got := DisplayProbeURL("https://example.invalid/check?ob=exit-a&status_only=1"); !strings.Contains(got, "ob=exit-a") || !strings.Contains(got, "status_only=1") {
		t.Fatalf("safe policy arguments lost: %s", got)
	}
}

func TestDisplayProbeURLPolicy(t *testing.T) {
	for _, tc := range []struct{ name, raw, want string }{
		{"empty", "", ""},
		{"host-path", "https://example.invalid/a%2Fb", "https://example.invalid/a%2Fb"},
		{"credentials", "https://user:credential@example.invalid/check#credential", "https://example.invalid/check"},
		{"opaque", "https:credential", "[unavailable]"},
		{"relative", "/credential", "[unavailable]"},
		{"scheme", "file://example.invalid/credential", "[unavailable]"},
		{"invalid-path", "https://example.invalid/%zz", "[unavailable]"},
		{"control-raw", "https://example.invalid/\ncredential", "[unavailable]"},
		{"control-path", "https://example.invalid/%0acredential", "[unavailable]"},
		{"invalid-query", "https://example.invalid/?ob=exit&token=%zz", "https://example.invalid/?redacted=1"},
		{"semicolon", "https://example.invalid/?token=credential;other=value", "https://example.invalid/?redacted=1"},
		{"control-key", "https://example.invalid/?%0a=credential", "https://example.invalid/?redacted=1"},
		{"unknown", "https://example.invalid/?token=credential&signature=credential", "https://example.invalid/?signature=%5Bredacted%5D&token=%5Bredacted%5D"},
		{"encoded", "https://example.invalid/?%74oken=credential&%6fb=exit-a", "https://example.invalid/?ob=exit-a&token=%5Bredacted%5D"},
		{"duplicates", "https://example.invalid/?ob=exit-a&%6fb=credential", "https://example.invalid/?ob=%5Bredacted%5D"},
		{"unknown-duplicates", "https://example.invalid/?token=credential&token=credential", "https://example.invalid/?token=%5Bredacted%5D"},
		{"case-sensitive", "https://example.invalid/?OB=credential", "https://example.invalid/?OB=%5Bredacted%5D"},
		{"unsafe-label", "https://example.invalid/?ob=https%3A%2F%2Fcredential", "https://example.invalid/?ob=%5Bredacted%5D"},
		{"unsafe-boolean", "https://example.invalid/?status_only=credential", "https://example.invalid/?status_only=%5Bredacted%5D"},
		{"control-value", "https://example.invalid/?ob=exit%0acredential", "https://example.invalid/?ob=%5Bredacted%5D"},
		{"safe-policy", "https://example.invalid/?ob=exit-A_1.2&passthrough=true&status_only=1&keepalive=0&di=false", "https://example.invalid/?di=false&keepalive=0&ob=exit-A_1.2&passthrough=true&status_only=1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := DisplayProbeURL(tc.raw); got != tc.want {
				t.Fatalf("display = %q, want %q", got, tc.want)
			}
		})
	}
}

func FuzzDisplayProbeURL(f *testing.F) {
	for _, value := range []string{"credential", "\ncredential", "%zz", "a&ob=exit", "#credential", "user:pass@host"} {
		f.Add(value)
	}
	f.Fuzz(func(t *testing.T, secret string) {
		raw := "https://example.invalid/check?token=" + url.QueryEscape(secret) + "#" + url.QueryEscape(secret)
		if got := DisplayProbeURL(raw); got != "https://example.invalid/check?token=%5Bredacted%5D" {
			t.Fatalf("unexpected display: %q", got)
		}
	})
}
