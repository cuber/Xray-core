package router

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/protocol/proxyidentity"
	"github.com/xtls/xray-core/features/outbound"
	"github.com/xtls/xray-core/features/routing"
)

type Rule struct {
	Tag            string
	RuleTag        string
	Balancer       *Balancer
	Condition      Condition
	Webhook        *WebhookNotifier
	Config         *RoutingRule
	userPlan       *userRulePlan
	IdentityAction *proxyidentity.Action
}

// GetTag is the rule's tag, or its balancer's pick at that balancer's level only. Routing resolves a
// balancer's whole fallback chain instead (spec017, Router.pickTag).
func (r *Rule) GetTag() (string, error) {
	if r.Balancer != nil {
		return r.Balancer.PickOutbound()
	}
	return r.Tag, nil
}

// Apply checks rule matching of current routing context.
func (r *Rule) Apply(ctx routing.Context) bool {
	return r.Condition.Apply(ctx)
}

func (rr *RoutingRule) BuildCondition() (Condition, error) {
	conds := NewConditionChan()

	if len(rr.LocalOs) > 0 {
		conds.Add(NewLocalOSMatcher(rr.LocalOs))
	}

	if len(rr.InboundTag) > 0 {
		conds.Add(NewInboundTagMatcher(rr.InboundTag))
	}

	if len(rr.Networks) > 0 {
		conds.Add(NewNetworkMatcher(rr.Networks))
	}

	if len(rr.Protocol) > 0 {
		conds.Add(NewProtocolMatcher(rr.Protocol))
	}

	if rr.PortList != nil {
		conds.Add(NewPortMatcher(rr.PortList, MatcherAsType_Target))
	}

	if rr.SourcePortList != nil {
		conds.Add(NewPortMatcher(rr.SourcePortList, MatcherAsType_Source))
	}

	if rr.LocalPortList != nil {
		conds.Add(NewPortMatcher(rr.LocalPortList, MatcherAsType_Local))
	}

	if rr.VlessRouteList != nil {
		conds.Add(NewPortMatcher(rr.VlessRouteList, MatcherAsType_VlessRoute))
	}

	if len(rr.UserEmail) > 0 {
		matcher, err := CompileUserMatcher(rr.UserEmail)
		if err != nil {
			return nil, errors.New("invalid user matcher in rule ", rr.RuleTag).Base(err)
		}
		conds.Add(matcher)
	}

	if len(rr.Attributes) > 0 {
		configuredKeys := make(map[string]*regexp.Regexp)
		for key, value := range rr.Attributes {
			configuredKeys[strings.ToLower(key)] = regexp.MustCompile(value)
		}
		conds.Add(&AttributeMatcher{configuredKeys})
	}

	if len(rr.Ip) > 0 {
		cond, err := NewIPMatcher(rr.Ip, MatcherAsType_Target)
		if err != nil {
			return nil, err
		}
		conds.Add(cond)
	}

	if len(rr.SourceIp) > 0 {
		cond, err := NewIPMatcher(rr.SourceIp, MatcherAsType_Source)
		if err != nil {
			return nil, err
		}
		conds.Add(cond)
	}

	if len(rr.LocalIp) > 0 {
		cond, err := NewIPMatcher(rr.LocalIp, MatcherAsType_Local)
		if err != nil {
			return nil, err
		}
		conds.Add(cond)
		errors.LogWarning(context.Background(), "Due to some limitations, in UDP connections, localIP is always equal to listen interface IP, so \"localIP\" rule condition does not work properly on UDP inbound connections that listen on all interfaces")
	}

	if len(rr.Domain) > 0 {
		cond, err := NewDomainMatcher(rr.Domain)
		if err != nil {
			return nil, err
		}
		conds.Add(cond)
	}

	if len(rr.Process) > 0 {
		conds.Add(NewProcessNameMatcher(rr.Process))
	}

	if conds.Len() == 0 {
		return nil, errors.New("this rule has no effective fields")
	}

	return conds, nil
}

// Build builds the balancing rule
func (br *BalancingRule) Build(ohm outbound.Manager, dispatcher routing.Dispatcher) (*Balancer, error) {
	b, err := br.build(ohm, dispatcher)
	if err != nil {
		return nil, err
	}
	b.members = slices.Clone(br.Balancers) // Core spec019 M1
	return b, nil
}

func (br *BalancingRule) build(ohm outbound.Manager, dispatcher routing.Dispatcher) (*Balancer, error) {
	switch strings.ToLower(br.Strategy) {
	case "leastping":
		return &Balancer{
			tag:         br.Tag,
			selectors:   br.OutboundSelector,
			strategy:    &LeastPingStrategy{},
			fallbackTag: br.FallbackTag,
			ohm:         ohm,
		}, nil
	case "roundrobin":
		return &Balancer{
			tag:         br.Tag,
			selectors:   br.OutboundSelector,
			strategy:    &RoundRobinStrategy{FallbackTag: br.FallbackTag},
			fallbackTag: br.FallbackTag,
			ohm:         ohm,
		}, nil
	case "leastload":
		i, err := br.StrategySettings.GetInstance()
		if err != nil {
			return nil, err
		}
		s, ok := i.(*StrategyLeastLoadConfig)
		if !ok {
			return nil, errors.New("not a StrategyLeastLoadConfig")
		}
		leastLoadStrategy := NewLeastLoadStrategy(s)
		return &Balancer{
			tag:         br.Tag,
			selectors:   br.OutboundSelector,
			ohm:         ohm,
			fallbackTag: br.FallbackTag,
			strategy:    leastLoadStrategy,
		}, nil
	case "weightedleastping":
		i, err := br.StrategySettings.GetInstance()
		if err != nil {
			return nil, err
		}
		s, ok := i.(*StrategyWeightedLeastPingConfig)
		if !ok {
			return nil, errors.New("not a StrategyWeightedLeastPingConfig")
		}
		strategy := NewWeightedLeastPingStrategy(s)
		strategy.FallbackTag = br.FallbackTag // spec016
		return &Balancer{
			tag:         br.Tag,
			selectors:   br.OutboundSelector,
			ohm:         ohm,
			fallbackTag: br.FallbackTag,
			strategy:    strategy,
		}, nil
	case "thresholdleastping": // Core spec027 TL-1
		if br.GetStrategySettings() == nil {
			return nil, errors.New("balancer ", br.Tag, ": thresholdLeastPing needs settings with maxRTT")
		}
		i, err := br.StrategySettings.GetInstance()
		if err != nil {
			return nil, errors.New("balancer ", br.Tag, ": thresholdLeastPing needs settings with maxRTT").Base(err)
		}
		s, ok := i.(*StrategyThresholdLeastPingConfig)
		if !ok {
			return nil, errors.New("balancer ", br.Tag, ": not a StrategyThresholdLeastPingConfig")
		}
		policy, err := newThresholdPolicy(s)
		if err != nil {
			return nil, errors.New("balancer ", br.Tag).Base(err)
		}
		return &Balancer{
			tag:         br.Tag,
			selectors:   br.OutboundSelector,
			ohm:         ohm,
			fallbackTag: br.FallbackTag,
			strategy:    &ThresholdLeastPingStrategy{policy: policy},
		}, nil
	case "random":
		fallthrough
	case "":
		return &Balancer{
			tag:         br.Tag,
			selectors:   br.OutboundSelector,
			ohm:         ohm,
			fallbackTag: br.FallbackTag,
			strategy:    &RandomStrategy{FallbackTag: br.FallbackTag},
		}, nil
	default:
		return nil, errors.New("unrecognized balancer type")
	}
}
