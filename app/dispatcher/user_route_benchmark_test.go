package dispatcher

import (
	"bytes"
	"context"
	"fmt"
	"testing"

	"github.com/xtls/xray-core/app/router"
	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/log"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/features/outbound"
	"github.com/xtls/xray-core/features/policy"
	"github.com/xtls/xray-core/transport"
)

type userRouteBenchLog struct{}

func (userRouteBenchLog) Handle(log.Message)     {}
func (userRouteBenchLog) Severity() log.Severity { return log.Severity_Error }

type userRouteBenchHandler struct {
	outbound.Handler
	bytes uint64
}

func (*userRouteBenchHandler) Tag() string { return "out" }
func (h *userRouteBenchHandler) Dispatch(_ context.Context, link *transport.Link) {
	mb, err := link.Reader.ReadMultiBuffer()
	if err != nil {
		panic(err)
	}
	h.bytes += uint64(mb.Len())
	if err := link.Writer.WriteMultiBuffer(mb); err != nil {
		panic(err)
	}
}

type userRouteBenchManager struct {
	outbound.Manager
	handler *userRouteBenchHandler
}

func (m *userRouteBenchManager) GetHandler(string) outbound.Handler  { return m.handler }
func (m *userRouteBenchManager) GetDefaultHandler() outbound.Handler { return m.handler }

// No sockets or sleeps: measures Router + synchronous Dispatcher with a real
// four-byte buf read/write and the normal context/policy/link wrapping.
// It compiles unchanged on the pre-feature control tree.
func BenchmarkUserRouteDispatcher(b *testing.B) {
	log.RegisterHandler(userRouteBenchLog{})
	for _, unused := range []bool{false, true} {
		b.Run(fmt.Sprint(unused), func(b *testing.B) {
			rules := []*router.RoutingRule{{UserEmail: []string{"domain:landing"}, TargetTag: &router.RoutingRule_Tag{Tag: "out"}}}
			if unused {
				rules = append(rules, &router.RoutingRule{UserEmail: []string{"landing:unused;attr:mode=us"}, TargetTag: &router.RoutingRule_Tag{Tag: "out"}})
			}
			r := new(router.Router)
			if err := r.Init(context.Background(), &router.Config{Rule: rules}, nil, nil, nil); err != nil {
				b.Fatal(err)
			}
			defer r.Close()
			h := new(userRouteBenchHandler)
			d := new(DefaultDispatcher)
			d.Init(&Config{}, &userRouteBenchManager{handler: h}, r, policy.DefaultManager{}, nil)
			ctx := session.ContextWithInbound(context.Background(), &session.Inbound{User: &protocol.MemoryUser{Email: "Alice@landing"}})
			ctx = session.ContextWithOutbounds(ctx, []*session.Outbound{{}})
			ctx = session.ContextWithContent(ctx, &session.Content{})
			dest := net.TCPDestination(net.DomainAddress("target.test"), 443)
			payload := []byte("ping")
			b.ReportAllocs()
			for b.Loop() {
				link := &transport.Link{Reader: buf.NewReader(bytes.NewReader(payload)), Writer: buf.Discard}
				if err := d.DispatchLink(ctx, dest, link); err != nil {
					b.Fatal(err)
				}
			}
			if h.bytes != uint64(b.N)*uint64(len(payload)) {
				b.Fatal("dispatcher bypassed backend payload")
			}
		})
	}
}
