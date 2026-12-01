package anytls

import (
	"testing"

	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/features/policy"
)

func TestUserRouteAnyTLSConversionError(t *testing.T) {
	if server, err := newServer(&ServerConfig{Users: []*protocol.User{testUser("Alice@landing;mode=US", "test-password")}}, policy.DefaultManager{}); err == nil || server != nil {
		t.Fatal("conversion error ignored")
	}
}
