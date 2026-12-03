package session

import (
	"context"
	"testing"

	"github.com/xtls/xray-core/common/protocol/proxyidentity"
)

func TestProxyIdentityActionScope(t *testing.T) {
	base := context.Background()
	if allocations := testing.AllocsPerRun(100, func() { WithoutProxyIdentity(base) }); allocations != 0 {
		t.Fatalf("ordinary scope allocated: %v", allocations)
	}
	action, err := proxyidentity.NewAction(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	marked := ContextWithProxyIdentity(base, action)
	marked = ContextWithProxyIdentityRuleTag(marked, "identity-rule")
	if ProxyIdentityFromContext(marked) != action || ProxyIdentityFromContext(base) != nil {
		t.Fatal("context action leaked")
	}
	if ProxyIdentityFromContext(WithoutProxyIdentity(marked)) != nil ||
		ProxyIdentityFromContext(SubContextFromMuxInbound(marked)) != nil {
		t.Fatal("action survived internal or Mux child scope reset")
	}
	if ProxyIdentityFromContext(marked) != action {
		t.Fatal("clearing child mutated parent")
	}
	if ProxyIdentityRuleTagFromContext(WithoutProxyIdentity(marked)) != "" ||
		ProxyIdentityRuleTagFromContext(marked) != "identity-rule" {
		t.Fatal("rule metadata leaked or mutated parent scope")
	}
}
