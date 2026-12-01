package protocol_test

import (
	"testing"

	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/proxy/vmess"
)

func TestUserRouteAdmissionAndDescription(t *testing.T) {
	account := serial.ToTypedMessage(&vmess.Account{Id: "11111111-2222-4333-8444-555555555555"})
	for _, raw := range []string{"", "admin", "Bob@Example.com", "Alice@landing;bypass=finance,google;mode=us"} {
		u, err := (&protocol.User{Email: raw, Account: account}).ToMemoryUser()
		if err != nil || u.Email != raw {
			t.Fatalf("valid bytes changed: %q %v", raw, err)
		}
	}
	for _, raw := range []string{"Alice@landing;", "Alice@landing;mode=US", "Alice@landing;mode=us;bypass=google"} {
		if _, err := (&protocol.User{Email: raw}).ToMemoryUser(); err == nil {
			t.Fatal("invalid identity admitted before account conversion")
		}
		if parsed := protocol.DescribeUserRoute(raw); parsed.Status == protocol.UserRouteIdentityStatus_VALID || parsed.Principal != "" || parsed.Landing != "" || len(parsed.Attributes) != 0 {
			t.Fatalf("partial invalid data leaked: %v", parsed)
		}
	}
	if parsed := protocol.DescribeUserRoute("Bob@Example.com"); parsed.Status != protocol.UserRouteIdentityStatus_PLAIN || parsed.Principal != "" || parsed.Landing != "" {
		t.Fatalf("legacy facts invented: %v", parsed)
	}
}
