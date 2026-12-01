package router

import (
	"github.com/xtls/xray-core/common/protocol/userroute"
	"github.com/xtls/xray-core/features/routing"
)

// A plan belongs to one immutable compiled Rule, never to a request or user.
// Condition remains unchanged for standalone Apply and runtime rule metadata.
type userRulePlan struct {
	exact  map[string]struct{}
	single *UserMatcher
	steps  []userRuleStep
}

type userRuleStep struct {
	condition Condition
	user      *UserMatcher
}

func compileUserRulePlan(condition Condition) *userRulePlan {
	var steps []userRuleStep
	users := 0
	var flatten func(Condition)
	flatten = func(condition Condition) {
		switch c := condition.(type) {
		case *ConditionChan:
			for _, child := range *c {
				flatten(child)
			}
		case *UserMatcher:
			users++
			steps = append(steps, userRuleStep{user: c})
		default:
			steps = append(steps, userRuleStep{condition: condition})
		}
	}
	flatten(condition)
	if users == 0 {
		return nil
	}
	if len(steps) == 1 {
		matcher := steps[0].user
		if matcher.err == nil && len(matcher.user) != 0 && len(matcher.emailDomain) == 0 && len(matcher.groups) == 0 && len(matcher.pattern) == 0 {
			return &userRulePlan{exact: matcher.user}
		}
		return &userRulePlan{single: matcher}
	}
	return &userRulePlan{steps: steps}
}

func (p *userRulePlan) applyLegacy(ctx routing.Context, user *userEvaluation) bool {
	for _, step := range p.steps {
		if step.user != nil {
			if !step.user.applyLegacy(user) {
				return false
			}
		} else if !step.condition.Apply(ctx) {
			return false
		}
	}
	return true
}

func (p *userRulePlan) applyView(ctx routing.Context, user string, view *userroute.View) bool {
	for _, step := range p.steps {
		if step.user != nil {
			if step.user.err != nil || !step.user.applyView(user, view) {
				return false
			}
		} else if !step.condition.Apply(ctx) {
			return false
		}
	}
	return true
}
