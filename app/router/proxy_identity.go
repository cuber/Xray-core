package router

import (
	"unicode/utf8"

	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol/proxyidentity"
	"github.com/xtls/xray-core/common/protocol/userroute"
	"github.com/xtls/xray-core/features/outbound"
	"github.com/xtls/xray-core/features/routing"
)

func compileProxyIdentity(rule *RoutingRule) (*proxyidentity.Action, error) {
	policy := rule.ProxyProtocol
	if policy == nil {
		return nil, nil
	}
	if rule.RuleTag == "" || len(rule.RuleTag) > proxyidentity.MaxTagSize || !utf8.ValidString(rule.RuleTag) ||
		rule.GetTag() == "" || rule.GetBalancingTag() != "" ||
		len(rule.Networks) != 1 || rule.Networks[0] != net.Network_TCP ||
		policy.Version != 2 || policy.Identity == nil ||
		len(policy.ProtoReflect().GetUnknown()) != 0 || len(policy.Identity.ProtoReflect().GetUnknown()) != 0 {
		return nil, errors.New("proxy identity requires a named TCP-only outbound rule and version 2")
	}
	action, err := proxyidentity.NewAction(policy.Identity.Key)
	clear(policy.Identity.Key)
	policy.Identity.Key = nil
	return action, err
}

func checkProxyIdentityTargets(rules []*Rule, handlers []outbound.Handler) error {
	var targets map[string]outbound.Handler
	for _, rule := range rules {
		if rule.IdentityAction == nil {
			continue
		}
		if targets == nil {
			targets = make(map[string]outbound.Handler, len(handlers))
			for _, handler := range handlers {
				targets[handler.Tag()] = handler
			}
		}
		validator, ok := targets[rule.Tag].(interface{ ValidateProxyIdentityTarget() error })
		if !ok || validator.ValidateProxyIdentityTarget() != nil {
			return errors.New("proxy identity requires an unchained local Unix Freedom target")
		}
	}
	return nil
}

func (r *Router) PickRouteDecision(ctx routing.Context) (routing.Decision, error) {
	raw := ctx.GetUser()
	if userroute.IsStructured(raw) {
		return r.pickStructuredDecision(ctx, raw)
	}
	return r.pickDecision(ctx, &userEvaluation{raw: raw}, nil)
}

func (r *Router) RouteDecisionOwner() routing.Router { return r }

func (r *Router) pickStructuredDecision(ctx routing.Context, raw string) (routing.Decision, error) {
	var view userroute.View
	if state := view.Parse(raw); state != userroute.Valid {
		return routing.Decision{}, errors.New("invalid routing user identity").Base(routing.ErrRouteDropped)
	}
	return r.pickDecision(ctx, &userEvaluation{raw: raw}, &view)
}

func (r *Router) pickDecision(ctx routing.Context, user *userEvaluation, view *userroute.View) (routing.Decision, error) {
	if r.script != nil {
		route, err := r.script.pickRoute(ctx)
		if err != nil {
			return routing.Decision{}, err
		}
		return routing.Decision{OutboundTag: route.GetOutboundTag(), RuleTag: route.GetRuleTag()}, nil
	}
	rule, _, tag, err := r.selectRoute(ctx, user, view)
	if err != nil {
		return routing.Decision{}, err
	}
	return routing.Decision{OutboundTag: tag, RuleTag: rule.RuleTag, Identity: rule.IdentityAction}, nil
}

func (r *Route) GetProxyIdentityAction() *proxyidentity.Action { return r.identityAction }
