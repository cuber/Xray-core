package dispatcher

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/xtls/xray-core/app/router"
	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/protocol/proxyidentity"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/features/outbound"
	"github.com/xtls/xray-core/features/policy"
	"github.com/xtls/xray-core/features/routing"
	"github.com/xtls/xray-core/transport"
)

type identityDispatchHandler struct {
	qualificationPairedHandler
	action  *proxyidentity.Action
	ruleTag string
	reject  bool
}

func (h *identityDispatchHandler) ValidateProxyIdentityTarget() error {
	if h.reject {
		return errors.New("fixture unsupported target")
	}
	return nil
}

func (h *identityDispatchHandler) Dispatch(ctx context.Context, link *transport.Link) {
	h.action = session.ProxyIdentityFromContext(ctx)
	h.ruleTag = session.ProxyIdentityRuleTagFromContext(ctx)
	h.qualificationPairedHandler.Dispatch(ctx, link)
}

type identityDispatchManager struct {
	outbound.Manager
	target *identityDispatchHandler
}

func (m *identityDispatchManager) GetHandler(tag string) outbound.Handler {
	if tag == m.target.tag {
		return m.target
	}
	return nil
}

func (m *identityDispatchManager) GetDefaultHandler() outbound.Handler { return m.target }

type identityCountingRouter struct {
	*router.Router
	calls int
}

func (r *identityCountingRouter) RouteDecisionOwner() routing.Router { return r }
func (r *identityCountingRouter) PickRouteDecision(ctx routing.Context) (routing.Decision, error) {
	r.calls++
	return r.Router.PickRouteDecision(ctx)
}

func TestProxyIdentityDispatchSinglePickAndScope(t *testing.T) {
	r := new(router.Router)
	if err := r.Init(context.Background(), &router.Config{Rule: []*router.RoutingRule{
		{
			RuleTag: "identity", InboundTag: []string{"marked"}, Networks: []net.Network{net.Network_TCP}, TargetTag: &router.RoutingRule_Tag{Tag: "selected"},
			ProxyProtocol: &router.RouteProxyProtocol{Version: 2, Identity: &router.RouteProxyIdentity{Key: make([]byte, 32)}},
		},
		{RuleTag: "plain", Networks: []net.Network{net.Network_TCP}, TargetTag: &router.RoutingRule_Tag{Tag: "selected"}},
	}}, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	counting := &identityCountingRouter{Router: r}
	handler := &identityDispatchHandler{qualificationPairedHandler: qualificationPairedHandler{tag: "selected"}}
	manager := &identityDispatchManager{target: handler}
	d := new(DefaultDispatcher)
	if err := d.Init(&Config{}, manager, counting, policy.DefaultManager{}, nil); err != nil {
		t.Fatal(err)
	}
	stale, err := proxyidentity.NewAction(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, inbound string
		forced        bool
		wantIdentity  bool
	}{
		{"marked", "marked", false, true},
		{"plain", "plain", false, false},
		{"forced", "marked", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := session.ContextWithInbound(context.Background(), &session.Inbound{Tag: tc.inbound, User: &protocol.MemoryUser{Email: "alice@example.net"}})
			ctx = session.ContextWithProxyIdentity(ctx, stale)
			ctx = session.ContextWithProxyIdentityRuleTag(ctx, "stale")
			if tc.forced {
				ctx = session.SetForcedOutboundTagToContext(ctx, "selected")
			}
			before := counting.calls
			link := &transport.Link{Reader: buf.NewReader(bytes.NewReader([]byte("ping"))), Writer: buf.Discard}
			if err := d.DispatchLink(ctx, net.TCPDestination(net.DomainAddress("diagnostics.example.net"), 443), link); err != nil {
				t.Fatal(err)
			}
			wantPicks := 1
			if tc.forced {
				wantPicks = 0
			}
			if counting.calls-before != wantPicks || (handler.action != nil) != tc.wantIdentity {
				t.Fatal("wrong pick count or inherited identity action")
			}
			if tc.wantIdentity && (handler.action == stale || handler.ruleTag != "identity") {
				t.Fatal("stale action or rule tag retained")
			}
			if !tc.wantIdentity && handler.ruleTag != "" {
				t.Fatal("ordinary dispatch retained identity rule metadata")
			}
		})
	}
	handler.reject = true
	before := handler.hits
	ctx := session.ContextWithInbound(context.Background(), &session.Inbound{Tag: "marked"})
	link := &transport.Link{Reader: buf.NewReader(bytes.NewReader([]byte("ping"))), Writer: buf.Discard}
	if err := d.DispatchLink(ctx, net.TCPDestination(net.DomainAddress("diagnostics.example.net"), 443), link); err != nil {
		t.Fatal(err)
	}
	if handler.hits != before {
		t.Fatal("incompatible replacement received identity bytes")
	}
}
