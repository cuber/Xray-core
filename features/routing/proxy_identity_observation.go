package routing

// ProxyIdentityObservation is a secret-free snapshot of the current compiled
// rules. Counters belong to their loaded actions, not retired rules or prior
// process instances; they are not a complete shared-key lifetime ledger.
type ProxyIdentityObservation struct {
	InstanceID           string
	ProxyProtocolVersion uint32
	IdentityVersion      uint32
	Algorithm            string
	Scope                string
	RuleTags             []string
	Emitted              uint64
	Rejected             uint64
	Encryptions          uint64
}

// ProxyIdentityObserver is optional; unsupported routers and routers without an
// accepting Core instance return unavailable rather than inferred capability.
type ProxyIdentityObserver interface {
	ProxyIdentityInfo() (ProxyIdentityObservation, bool)
}
