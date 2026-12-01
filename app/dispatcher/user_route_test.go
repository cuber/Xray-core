package dispatcher

import (
	"context"
	"errors"
	"testing"

	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/features/routing"
)

func TestUserRouteDefenseBeforeStatsAndDefaultRouter(t *testing.T) {
	// Nil managers would panic if either method reached Stats/link setup.
	d := new(DefaultDispatcher)
	ctx := session.ContextWithInbound(context.Background(), &session.Inbound{User: &protocol.MemoryUser{Email: "alice@a;"}})
	target := net.TCPDestination(net.DomainAddress("example.invalid"), 443)
	if link, err := d.Dispatch(ctx, target); link != nil || !errors.Is(err, routing.ErrRouteDropped) {
		t.Fatalf("dispatch %v %v", link, err)
	}
	if err := d.DispatchLink(ctx, target, nil); !errors.Is(err, routing.ErrRouteDropped) {
		t.Fatalf("DispatchLink %v", err)
	}
}
