package observatory

import (
	"net/url"
	"strings"
	"unicode"
)

// DisplayProbeURL never changes the observer's destination. Only known policy
// arguments may be displayed; unknown query values may contain credentials.
func DisplayProbeURL(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Opaque != "" || (u.Scheme != "http" && u.Scheme != "https") || strings.ContainsFunc(u.Path, unicode.IsControl) {
		return "[unavailable]"
	}
	u.User, u.Fragment, u.RawFragment = nil, "", ""
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		u.RawQuery = "redacted=1"
		return u.String()
	}
	for key := range query {
		if strings.ContainsFunc(key, unicode.IsControl) {
			u.RawQuery = "redacted=1"
			return u.String()
		}
		if values := query[key]; len(values) != 1 || !displaySafeProbeArgument(key, values[0]) {
			query.Set(key, "[redacted]")
		}
	}
	u.RawQuery = query.Encode()
	return u.String()
}

func displaySafeProbeArgument(key, value string) bool {
	switch key {
	case "ob":
		// An observation label, not an arbitrary nested URL or credential.
		return value != "" && !strings.ContainsFunc(value, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-", r))
		})
	case "passthrough", "status_only", "keepalive", "di":
		return value == "0" || value == "1" || value == "true" || value == "false"
	default:
		return false
	}
}
