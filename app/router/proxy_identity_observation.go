package router

import (
	"sort"

	"github.com/xtls/xray-core/common/protocol/proxyidentity"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/routing"
)

var _ routing.ProxyIdentityObserver = (*Router)(nil)

func (r *Router) ProxyIdentityInfo() (routing.ProxyIdentityObservation, bool) {
	var state routing.ProxyIdentityObservation
	if r.ctx == nil {
		return state, false
	}
	instance := core.FromContext(r.ctx)
	rules := r.rules.Load()
	if instance == nil || instance.ControlInstanceID() == "" || rules == nil {
		return state, false
	}
	state.InstanceID = instance.ControlInstanceID()
	state.ProxyProtocolVersion = 2
	state.IdentityVersion = proxyidentity.Version
	state.Algorithm = "AES-256-GCM"
	state.Scope = "tcp-local-unix"
	for _, rule := range *rules {
		if rule.IdentityAction == nil {
			continue
		}
		state.RuleTags = append(state.RuleTags, rule.RuleTag)
		emitted, rejected := rule.IdentityAction.Stats()
		state.Emitted += emitted
		state.Rejected += rejected
		state.Encryptions += rule.IdentityAction.Encryptions()
	}
	sort.Strings(state.RuleTags)
	return state, true
}
