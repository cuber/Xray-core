package outbound

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/transport/internet/stat"
)

type canceledDialer struct {
	started chan struct{}
	calls   atomic.Int32
}

func (d *canceledDialer) Dial(ctx context.Context, _ net.Destination) (stat.Connection, error) {
	if d.calls.Add(1) == 1 {
		close(d.started)
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func (*canceledDialer) DestIpAddress() net.IP                                 { return nil }
func (*canceledDialer) SetOutboundGateway(context.Context, *session.Outbound) {}

func TestCanceledDialDoesNotDelayRequestRetirement(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ctx = session.ContextWithOutbounds(ctx, []*session.Outbound{{
			Target: net.TCPDestination(net.DomainAddress("example.test"), 443),
		}})
		handler := &Handler{server: protocol.NewServerSpec(net.TCPDestination(net.LocalHostIP, 443), nil)}
		dialer := &canceledDialer{started: make(chan struct{})}
		finished := make(chan error, 1)
		go func() { finished <- handler.Process(ctx, nil, dialer) }()
		<-dialer.started
		started := time.Now()
		cancel()
		if err := <-finished; err == nil {
			t.Fatal("canceled dial succeeded")
		}
		if elapsed := time.Since(started); elapsed != 0 {
			t.Fatalf("canceled request kept retrying for %v", elapsed)
		}
		if got := dialer.calls.Load(); got != 1 {
			t.Fatalf("dialed %d times after request cancellation; want one in-flight attempt", got)
		}
	})
}
