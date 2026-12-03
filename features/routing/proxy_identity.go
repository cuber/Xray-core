package routing

import "github.com/xtls/xray-core/common/protocol/proxyidentity"

// Decision is an optional value-returning router result; stable interfaces stay unchanged.
type Decision struct {
	OutboundTag string
	RuleTag     string
	Identity    *proxyidentity.Action
}
