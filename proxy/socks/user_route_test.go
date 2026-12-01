package socks

import (
	"context"
	"testing"
)

func TestUserRouteSocksAdmission(t *testing.T) {
	if server, err := NewServer(context.Background(), &ServerConfig{Accounts: map[string]string{"Alice@landing;mode=US": "test"}}); err == nil || server != nil {
		t.Fatal("invalid account admitted")
	}
}
