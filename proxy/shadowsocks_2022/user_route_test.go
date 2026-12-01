package shadowsocks_2022

import (
	"context"
	"testing"
)

func TestUserRouteSS2DirectConstructors(t *testing.T) {
	if server, err := NewServer(context.Background(), &ServerConfig{Email: "Alice@landing;mode=US"}); err == nil || server != nil {
		t.Fatal("invalid single-user identity admitted")
	}
	if server, err := NewRelayServer(context.Background(), &RelayServerConfig{Destinations: []*RelayDestination{{Email: "Alice@landing;mode=US"}}}); err == nil || server != nil {
		t.Fatal("invalid relay identity admitted")
	}
}
