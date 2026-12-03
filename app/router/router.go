package router

import (
	"context"
	"maps"
	"sync"
	"sync/atomic"

	"google.golang.org/protobuf/proto"

	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/protocol/proxyidentity"
	"github.com/xtls/xray-core/common/protocol/userroute"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/dns"
	"github.com/xtls/xray-core/features/outbound"
	"github.com/xtls/xray-core/features/routing"
	routing_dns "github.com/xtls/xray-core/features/routing/dns"
)

// Router is an implementation of routing.Router.
type Router struct {
	domainStrategy Config_DomainStrategy
	rules          publishedRules
	script         *scriptEngine
	balancers      atomic.Pointer[map[string]*Balancer]
	dns            dns.Client

	ctx        context.Context
	ohm        outbound.Manager
	dispatcher routing.Dispatcher
	mu         sync.Mutex

	// spec017 L8: connections the loop guards stopped since start.
	fallbackChainGuard   atomic.Uint64
	loopbackReentryGuard atomic.Uint64
	// started is set by the start check (Core spec018 S3.1); routing changes run spec019 M6 after it.
	started atomic.Bool

	// Core spec027 TL-5: tlpMu serialises thresholdLeastPing computations; a trigger during one sets
	// tlpDirty. tlpGen numbers the passes. The subscriptions are taken once (tlpSubMu).
	tlpMu         sync.Mutex
	tlpDirty      atomic.Bool
	tlpGen        atomic.Uint64
	tlpStarted    atomic.Bool
	tlpSubMu      sync.Mutex
	tlpSubscribed bool
	tlpClosed     bool
	tlpCancels    []func()
}

// Route is an implementation of routing.Route.
type Route struct {
	routing.Context
	outboundGroupTags []string
	outboundTag       string
	ruleTag           string
	rule              *RoutingRule
	identityAction    *proxyidentity.Action
}

func cloneRoutingRule(rule *RoutingRule) *RoutingRule {
	if rule == nil {
		return nil
	}
	return proto.Clone(rule).(*RoutingRule)
}

// Init initializes the Router.
func (r *Router) Init(ctx context.Context, config *Config, d dns.Client, ohm outbound.Manager, dispatcher routing.Dispatcher) error {
	r.domainStrategy = config.DomainStrategy
	r.dns = d
	r.ctx = ctx
	r.ohm = ohm
	r.dispatcher = dispatcher

	if config.Script != "" {
		script, err := newScriptEngine(config.Script)
		if err != nil {
			return errors.New("failed to prepare routing script").Base(err)
		}
		r.script = script
	}

	r.rules.Store(new([]*Rule))
	r.balancers.Store(&map[string]*Balancer{})
	if err := r.ReloadRules(config, false); err != nil {
		return err
	}
	// Core spec018: the outbound manager asks this router about loops through loopbacks (S2).
	if guard, ok := ohm.(outbound.GraphGuard); ok {
		guard.SetLoopChecker(r)
	}
	return nil
}

// PickRoute implements routing.Router.
func (r *Router) PickRoute(ctx routing.Context) (routing.Route, error) {
	raw := ctx.GetUser()
	if userroute.IsStructured(raw) {
		return r.pickStructuredRoute(ctx, raw)
	}
	return r.pickRoute(ctx, &userEvaluation{raw: raw}, nil)
}

// Keep the bounded span array out of the legacy path's stack frame.
func (r *Router) pickStructuredRoute(ctx routing.Context, raw string) (routing.Route, error) {
	var view userroute.View
	if state := view.Parse(raw); state != userroute.Valid {
		return nil, errors.New("invalid routing user identity: ", state.Err()).Base(routing.ErrRouteDropped)
	}
	return r.pickRoute(ctx, &userEvaluation{raw: raw}, &view)
}

func (r *Router) pickRoute(ctx routing.Context, user *userEvaluation, view *userroute.View) (routing.Route, error) {
	if r.script != nil {
		return r.script.pickRoute(ctx)
	}
	rule, ctx, tag, err := r.selectRoute(ctx, user, view)
	if err != nil {
		return nil, err
	}
	return &Route{Context: ctx, outboundTag: tag, ruleTag: rule.RuleTag, rule: rule.Config, identityAction: rule.IdentityAction}, nil
}

// PickRouteTags is an optional Dispatcher fast path, not an extension of the
// stable routing.Router/Context contracts. Both public entry points defend input.
func (r *Router) PickRouteTags(ctx routing.Context) (string, string, error) {
	raw := ctx.GetUser()
	if userroute.IsStructured(raw) {
		return r.pickStructuredRouteTags(ctx, raw)
	}
	return r.pickRouteTags(ctx, &userEvaluation{raw: raw}, nil)
}

// RouteTagOwner prevents a wrapper's promoted methods from bypassing its own
// PickRoute override. Dispatcher checks identity once at initialization.
func (r *Router) RouteTagOwner() routing.Router { return r }

func (r *Router) pickStructuredRouteTags(ctx routing.Context, raw string) (string, string, error) {
	var view userroute.View
	if state := view.Parse(raw); state != userroute.Valid {
		return "", "", errors.New("invalid routing user identity: ", state.Err()).Base(routing.ErrRouteDropped)
	}
	return r.pickRouteTags(ctx, &userEvaluation{raw: raw}, &view)
}

func (r *Router) pickRouteTags(ctx routing.Context, user *userEvaluation, view *userroute.View) (string, string, error) {
	if r.script != nil {
		route, err := r.script.pickRoute(ctx)
		if err != nil {
			return "", "", err
		}
		return route.GetOutboundTag(), route.GetRuleTag(), nil
	}
	rule, _, tag, err := r.selectRoute(ctx, user, view)
	if err != nil {
		return "", "", err
	}
	return tag, rule.RuleTag, nil
}

func (r *Router) selectRoute(ctx routing.Context, user *userEvaluation, view *userroute.View) (*Rule, routing.Context, string, error) {
	originalCtx := ctx
	rule, ctx, err := r.pickRouteWithUser(ctx, user, view)
	if err != nil {
		return nil, ctx, "", err
	}
	tag, err := r.pickTag(rule)
	if err != nil {
		return nil, ctx, "", err
	}
	if rule.Webhook != nil {
		rule.Webhook.Fire(originalCtx, tag)
	}
	return rule, ctx, tag, nil
}

// AddRule implements routing.Router.
func (r *Router) AddRule(config *serial.TypedMessage, shouldAppend bool) error {
	inst, err := config.GetInstance()
	if err != nil {
		return err
	}
	if c, ok := inst.(*Config); ok {
		return r.ReloadRules(c, shouldAppend)
	}
	return errors.New("AddRule: config type error")
}

func (r *Router) ReloadRules(config *Config, shouldAppend bool) error {
	return r.reloadRules(config, shouldAppend, NewWebhookNotifier)
}

func (r *Router) reloadRules(config *Config, shouldAppend bool, newWebhook func(*WebhookConfig) (*WebhookNotifier, error)) error {
	defer r.lockGraph()()
	r.mu.Lock()
	defer r.mu.Unlock()

	oldRules := *r.rules.Load()
	oldBalancers := *r.balancers.Load()

	var newRules []*Rule
	var createdRules []*Rule
	published := false
	defer func() {
		if !published {
			closeWebhooks(createdRules)
		}
	}()
	newBalancers := make(map[string]*Balancer)
	existTags := make(map[string]bool, len(oldRules)+len(config.Rule))
	if shouldAppend {
		newRules = append(newRules, oldRules...)
		maps.Copy(newBalancers, oldBalancers)
		for _, rule := range oldRules {
			existTags[rule.RuleTag] = true
		}
	}

	for _, rule := range config.BalancingRule {
		if _, found := newBalancers[rule.Tag]; found {
			return errors.New("duplicate balancer tag")
		}
		balancer, err := rule.Build(r.ohm, r.dispatcher)
		if err != nil {
			return err
		}
		newBalancers[rule.Tag] = balancer
	}

	for _, rule := range config.Rule {
		// Own both matcher inputs and metadata independently of the caller.
		rule = cloneRoutingRule(rule)
		if r.script != nil && rule.ProxyProtocol != nil {
			return errors.New("proxy identity requires field routing, not a routing script")
		}
		cond, err := rule.BuildCondition()
		if err != nil {
			return err
		}
		identity, err := compileProxyIdentity(rule)
		if err != nil {
			return err
		}
		rr := &Rule{
			Condition:      cond,
			userPlan:       compileUserRulePlan(cond),
			Tag:            rule.GetTag(),
			RuleTag:        rule.GetRuleTag(),
			Config:         rule,
			IdentityAction: identity,
		}
		if rr.RuleTag != "" && existTags[rr.RuleTag] {
			return errors.New("duplicate ruleTag ", rr.RuleTag)
		}
		existTags[rr.RuleTag] = true
		if wh := rule.GetWebhook(); wh != nil {
			notifier, err := newWebhook(wh)
			if err != nil {
				return err
			}
			rr.Webhook = notifier
		}
		createdRules = append(createdRules, rr)
		if btag := rule.GetBalancingTag(); len(btag) > 0 {
			brule, found := newBalancers[btag]
			if !found {
				return errors.New("balancer ", btag, " not found")
			}
			rr.Balancer = brule
		}
		newRules = append(newRules, rr)
	}

	// spec017 L2, L5, Core spec019 M7: the only check point of the balancer graph, on the map about to be published
	// (in append mode the old balancers with the new).
	if err := checkBalancerGraph(newBalancers); err != nil {
		return err
	}
	// Core spec018 S3.2: nor a loop through a loopback, against the current handlers.
	if err := r.guardRouting(newRules, newBalancers, nil); err != nil {
		return err
	}

	// Register feature dependencies only after every rule has validated.
	for _, rule := range config.BalancingRule {
		newBalancers[rule.Tag].InjectContext(r.ctx)
	}
	for _, balancer := range newBalancers {
		balancer.peers.Store(&newBalancers)
	}
	// Core spec027 TL-5: a map with thresholdLeastPing balancers is published with its first pass.
	r.publishThreshold(newBalancers, func() {
		r.balancers.Store(&newBalancers)
		r.rules.Store(&newRules)
	})
	published = true
	if !shouldAppend {
		closeWebhooks(oldRules)
	}
	return nil
}

// RemoveRule implements routing.Router.
func (r *Router) RemoveRule(tag string) error {
	if tag == "" {
		return errors.New("empty tag name!")
	}

	defer r.lockGraph()()
	r.mu.Lock()
	defer r.mu.Unlock()

	oldRules := *r.rules.Load()
	newRules := make([]*Rule, 0, len(oldRules))
	var removed []*Rule
	for _, rule := range oldRules {
		if rule.RuleTag != tag {
			newRules = append(newRules, rule)
		} else {
			removed = append(removed, rule)
		}
	}
	// Core spec018 S3.2: a removed rule may have ended a walk to a loopback.
	if err := r.guardRouting(newRules, *r.balancers.Load(), nil); err != nil {
		return err
	}
	r.rules.Store(&newRules)
	closeWebhooks(removed)
	return nil
}

// ListRule implements routing.Router
func (r *Router) ListRule() []routing.Route {
	rules := *r.rules.Load()
	ruleList := make([]routing.Route, 0, len(rules))
	for _, rule := range rules {
		ruleList = append(ruleList, &Route{
			outboundTag:    rule.Tag,
			ruleTag:        rule.RuleTag,
			rule:           rule.Config,
			identityAction: rule.IdentityAction,
		})
	}
	return ruleList
}

func (r *Router) pickRouteInternal(ctx routing.Context) (*Rule, routing.Context, error) {
	return r.pickRouteWithUser(ctx, &userEvaluation{raw: ctx.GetUser()}, nil)
}

func (r *Router) pickRouteWithUser(ctx routing.Context, user *userEvaluation, view *userroute.View) (*Rule, routing.Context, error) {
	// SkipDNSResolve is set from DNS module.
	// the DOH remote server maybe a domain name,
	// this prevents cycle resolving dead loop
	skipDNSResolve := ctx.GetSkipDNSResolve()

	if r.domainStrategy == Config_IpOnDemand && !skipDNSResolve {
		ctx = routing_dns.ContextWithDNSClient(ctx, r.dns)
	}

	rules := *r.rules.Load()

	if rule := matchUserRules(rules, ctx, user, view); rule != nil {
		return rule, ctx, nil
	}

	if r.domainStrategy != Config_IpIfNonMatch || len(ctx.GetTargetDomain()) == 0 || skipDNSResolve {
		return nil, ctx, common.ErrNoClue
	}

	ctx = routing_dns.ContextWithDNSClient(ctx, r.dns)

	// Try applying rules again if we have IPs.
	if rule := matchUserRules(rules, ctx, user, view); rule != nil {
		return rule, ctx, nil
	}

	return nil, ctx, common.ErrNoClue
}

func matchUserRules(rules []*Rule, ctx routing.Context, user *userEvaluation, view *userroute.View) *Rule {
	if view != nil {
		return matchStructuredUserRules(rules, ctx, user.raw, view)
	}
	hookUserRoutePass()
	for _, rule := range rules {
		hookUserRouteRule()
		plan := rule.userPlan
		if plan == nil {
			if rule.Condition.Apply(ctx) {
				return rule
			}
		} else if plan.exact != nil {
			if _, found := plan.exact[user.raw]; found && user.raw != "" {
				return rule
			}
		} else if plan.single != nil {
			if plan.single.applyLegacy(user) {
				return rule
			}
		} else if plan.applyLegacy(ctx, user) {
			return rule
		}
	}
	return nil
}

func matchStructuredUserRules(rules []*Rule, ctx routing.Context, user string, view *userroute.View) *Rule {
	hookUserRoutePass()
	for _, rule := range rules {
		hookUserRouteRule()
		plan := rule.userPlan
		if plan == nil {
			if rule.Condition.Apply(ctx) {
				return rule
			}
		} else if plan.exact != nil {
			if _, found := plan.exact[user]; found && user != "" {
				return rule
			}
		} else if plan.single != nil {
			if plan.single.err == nil && plan.single.applyView(user, view) {
				return rule
			}
		} else if plan.applyView(ctx, user, view) {
			return rule
		}
	}
	return nil
}

// Start implements common.Runnable.
func (r *Router) Start() error {
	if r.script != nil {
		if err := r.script.start(r); err != nil {
			return errors.New("failed to initialize routing script").Base(err)
		}
	}
	r.startThreshold() // Core spec027 TL-5
	return nil
}

// closeWebhooks closes all webhook notifiers in the given rule set.
func closeWebhooks(rules []*Rule) {
	for _, rule := range rules {
		if rule.Webhook != nil {
			rule.Webhook.Close()
		}
	}
}

// Close implements common.Closable.
func (r *Router) Close() error {
	r.closeThreshold() // Core spec027 TL-5: no callback after Close
	if r.script != nil {
		r.script.close()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	closeWebhooks(*r.rules.Load())
	return nil
}

// Type implements common.HasType.
func (*Router) Type() interface{} {
	return routing.RouterType()
}

// GetOutboundGroupTags implements routing.Route.
func (r *Route) GetOutboundGroupTags() []string {
	return r.outboundGroupTags
}

// GetOutboundTag implements routing.Route.
func (r *Route) GetOutboundTag() string {
	return r.outboundTag
}

func (r *Route) GetRuleTag() string {
	return r.ruleTag
}

// GetRule returns an independent copy of the configured rule.
func (r *Route) GetRule() *RoutingRule {
	return cloneRoutingRule(r.rule)
}

func init() {
	common.Must(common.RegisterConfig((*Config)(nil), func(ctx context.Context, config interface{}) (interface{}, error) {
		r := new(Router)
		if err := core.RequireFeatures(ctx, func(d dns.Client, ohm outbound.Manager, dispatcher routing.Dispatcher) error {
			return r.Init(ctx, config.(*Config), d, ohm, dispatcher)
		}); err != nil {
			return nil, err
		}
		return r, nil
	}))
}
