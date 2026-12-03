package command

import (
	"context"

	"github.com/xtls/xray-core/common/protocol/proxyidentity"
	"github.com/xtls/xray-core/features/routing"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (s *routingServer) GetProxyIdentityInfo(context.Context, *GetProxyIdentityInfoRequest) (*GetProxyIdentityInfoResponse, error) {
	observer, ok := s.router.(routing.ProxyIdentityObserver)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "proxy identity observation unavailable")
	}
	state, available := observer.ProxyIdentityInfo()
	if !available {
		return nil, status.Error(codes.Unimplemented, "proxy identity observation unavailable")
	}
	return &GetProxyIdentityInfoResponse{
		InstanceId: state.InstanceID, ProxyProtocolVersion: state.ProxyProtocolVersion,
		IdentityVersion: state.IdentityVersion, Algorithm: state.Algorithm, Scope: state.Scope,
		RuleTags: append([]string(nil), state.RuleTags...), Emitted: state.Emitted,
		Rejected: state.Rejected, Encryptions: state.Encryptions,
	}, nil
}

type proxyIdentityActionRoute interface {
	GetProxyIdentityAction() *proxyidentity.Action
}

func selectedProxyIdentity(route routing.Route) *ProxyIdentityAction {
	if selected, ok := route.(proxyIdentityActionRoute); ok && selected.GetProxyIdentityAction() != nil {
		return &ProxyIdentityAction{ProxyProtocolVersion: 2, IdentityVersion: proxyidentity.Version, Enabled: true}
	}
	// Preserve the safe projection when routing events are already serialized.
	if selected, ok := route.(interface{ GetProxyIdentity() *ProxyIdentityAction }); ok {
		if action := selected.GetProxyIdentity(); action.GetEnabled() {
			return &ProxyIdentityAction{ProxyProtocolVersion: action.ProxyProtocolVersion, IdentityVersion: action.IdentityVersion, Enabled: true}
		}
	}
	return nil
}

type simulatedRoute struct{ routing.Route }

func (simulatedRoute) GetSimulated() bool { return true }

func (r simulatedRoute) GetProxyIdentityAction() *proxyidentity.Action {
	if selected, ok := r.Route.(proxyIdentityActionRoute); ok {
		return selected.GetProxyIdentityAction()
	}
	return nil
}

func (r simulatedRoute) GetProxyIdentity() *ProxyIdentityAction {
	return selectedProxyIdentity(r.Route)
}
