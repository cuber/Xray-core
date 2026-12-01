package router

import (
	"slices"
	"strings"
	"sync/atomic"

	"github.com/xtls/xray-core/common/protocol/userroute"
)

// publishedRules preserves the existing hot-path load shape while publishing
// rule bytes and compiled observation metadata in one immutable generation.
type publishedRules struct {
	state atomic.Pointer[rulePublication]
}

type rulePublication struct {
	rules                           *[]*Rule
	generation                      uint64
	typedRules, alternatives, atoms uint32
	groups                          [][]userroute.Group
}

func (p *publishedRules) Load() *[]*Rule {
	if state := p.state.Load(); state != nil {
		return state.rules
	}
	return nil
}

func (p *publishedRules) Store(rules *[]*Rule) {
	state := &rulePublication{rules: rules, generation: 1, groups: make([][]userroute.Group, len(*rules))}
	if old := p.state.Load(); old != nil {
		state.generation = old.generation + 1
	}
	for i, rule := range *rules {
		groups := conditionUserGroups(rule.Condition)
		state.groups[i] = groups
		if len(groups) != 0 {
			state.typedRules++
		}
		state.alternatives += uint32(len(groups))
		for _, group := range groups {
			state.atoms += uint32(len(group.Attributes))
			if group.Landing != "" {
				state.atoms++
			}
		}
	}
	p.state.Store(state)
}

func conditionUserGroups(condition Condition) []userroute.Group {
	switch c := condition.(type) {
	case *UserMatcher:
		var groups []userroute.Group
		for _, bucket := range c.groups {
			groups = append(groups, bucket...)
		}
		slices.SortFunc(groups, func(a, b userroute.Group) int {
			if n := strings.Compare(a.Landing, b.Landing); n != 0 {
				return n
			}
			for i := 0; i < min(len(a.Attributes), len(b.Attributes)); i++ {
				if n := strings.Compare(a.Attributes[i].Key, b.Attributes[i].Key); n != 0 {
					return n
				}
				if n := strings.Compare(a.Attributes[i].Value, b.Attributes[i].Value); n != 0 {
					return n
				}
			}
			return len(a.Attributes) - len(b.Attributes)
		})
		return groups
	case *ConditionChan:
		for _, child := range *c {
			if groups := conditionUserGroups(child); groups != nil {
				return groups
			}
		}
	}
	return nil
}

type UserMatcherRule struct {
	Tag, RuleTag string
	Rule         *RoutingRule
	Groups       []userroute.Group
}

type UserMatcherState struct {
	Generation                           uint64
	StructuredRules, Alternatives, Atoms uint32
	Engine                               string
	Rules                                []UserMatcherRule
}

// UserMatchers is read-only, copied from one loaded rule publication.
func (r *Router) UserMatchers() UserMatcherState {
	result := UserMatcherState{Engine: "builtin"}
	if r.script != nil {
		result.Engine = "script"
	}
	state := r.rules.state.Load()
	if state == nil {
		return result
	}
	result.Generation, result.StructuredRules, result.Alternatives, result.Atoms = state.generation, state.typedRules, state.alternatives, state.atoms
	for i, rule := range *state.rules {
		item := UserMatcherRule{Tag: rule.Tag, RuleTag: rule.RuleTag, Rule: cloneRoutingRule(rule.Config)}
		for _, group := range state.groups[i] {
			item.Groups = append(item.Groups, userroute.Group{Landing: group.Landing, Attributes: slices.Clone(group.Attributes)})
		}
		result.Rules = append(result.Rules, item)
	}
	return result
}
