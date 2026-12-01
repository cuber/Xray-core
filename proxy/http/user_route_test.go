package http

import (
	"context"
	"testing"
)

func TestUserRouteHTTPAdmission(t *testing.T) {
	if server, err := NewServer(context.Background(), &ServerConfig{Accounts: map[string]string{"Alice@landing;mode=US": "test"}}); err == nil || server != nil {
		t.Fatal("invalid account admitted")
	}
}
