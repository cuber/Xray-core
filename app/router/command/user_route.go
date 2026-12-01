package command

import (
	"context"
	"unicode"

	routerConfig "github.com/xtls/xray-core/app/router"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/protocol/userroute"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type userMatcherProvider interface {
	UserMatchers() routerConfig.UserMatcherState
}

func (s *routingServer) GetUserMatcherInfo(context.Context, *GetUserMatcherInfoRequest) (*GetUserMatcherInfoResponse, error) {
	p, ok := s.router.(userMatcherProvider)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "user matcher observation unavailable")
	}
	state := p.UserMatchers()
	return &GetUserMatcherInfoResponse{
		GrammarVersion: 1, StrictAdmission: true, TypedAndOr: true, LegacyDomainAlias: true,
		Limits: &UserMatcherLimits{SuffixBytes: userroute.MaxSuffixBytes, LandingBytes: userroute.MaxLandingBytes, Keys: userroute.MaxKeys, ValuesPerKey: userroute.MaxValuesPerKey, KeyBytes: userroute.MaxKeyBytes, ValueBytes: userroute.MaxValueBytes, AlternativeBytes: userroute.MaxAlternativeBytes, AtomsPerAlternative: userroute.MaxAtoms, TypedAlternativesPerRule: userroute.MaxAlternatives},
		// Revocation remains unavailable until every lifecycle qualification passes.
		RevocationVersion: 0, InstanceId: s.instanceID, RulesGeneration: state.Generation,
		StructuredRules: state.StructuredRules, Alternatives: state.Alternatives, Atoms: state.Atoms,
		IdentityLowerProfile: "go-strings-tolower/" + unicode.Version, RouteEngine: state.Engine,
	}, nil
}

func listUserMatcherRules(state routerConfig.UserMatcherState, instance string) *ListRuleResponse {
	response := &ListRuleResponse{RulesGeneration: state.Generation, InstanceId: instance}
	for _, rule := range state.Rules {
		item := &ListRuleItem{Tag: rule.Tag, RuleTag: rule.RuleTag, Rule: rule.Rule, UserMatcher: &CompiledUserMatcher{GrammarVersion: 1}}
		for _, group := range rule.Groups {
			compiled := &UserMatcherGroup{Landing: group.Landing}
			for _, atom := range group.Attributes {
				if len(compiled.Required) == 0 || compiled.Required[len(compiled.Required)-1].Key != atom.Key {
					compiled.Required = append(compiled.Required, &protocol.UserRouteAttribute{Key: atom.Key})
				}
				attr := compiled.Required[len(compiled.Required)-1]
				attr.Values = append(attr.Values, atom.Value)
			}
			item.UserMatcher.Groups = append(item.UserMatcher.Groups, compiled)
		}
		response.Rules = append(response.Rules, item)
	}
	return response
}
