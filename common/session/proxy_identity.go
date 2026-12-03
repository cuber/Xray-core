package session

import (
	"context"

	"github.com/xtls/xray-core/common/protocol/proxyidentity"
)

type (
	proxyIdentityKey     struct{}
	proxyIdentityRuleKey struct{}
)

func ProxyIdentityFromContext(ctx context.Context) *proxyidentity.Action {
	action, _ := ctx.Value(proxyIdentityKey{}).(*proxyidentity.Action)
	return action
}

func ContextWithProxyIdentity(ctx context.Context, action *proxyidentity.Action) context.Context {
	if action == nil && ProxyIdentityFromContext(ctx) == nil {
		return ctx
	}
	return context.WithValue(ctx, proxyIdentityKey{}, action)
}

func WithoutProxyIdentity(ctx context.Context) context.Context {
	ctx = ContextWithProxyIdentity(ctx, nil)
	if ProxyIdentityRuleTagFromContext(ctx) != "" {
		ctx = ContextWithProxyIdentityRuleTag(ctx, "")
	}
	return ctx
}

func ContextWithProxyIdentityRuleTag(ctx context.Context, tag string) context.Context {
	return context.WithValue(ctx, proxyIdentityRuleKey{}, tag)
}

func ProxyIdentityRuleTagFromContext(ctx context.Context) string {
	tag, _ := ctx.Value(proxyIdentityRuleKey{}).(string)
	return tag
}
