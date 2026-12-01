package inbound

import (
	"testing"

	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/proxy"
)

// Older structural providers may still report live sessions, but no closing
// getter or synchronous claim contract means they cannot prove C4 zero.
type legacySessionReporter struct {
	proxy.Inbound
	proxy.UserManager
}

func (*legacySessionReporter) UserSessions() map[string]uint64 {
	return map[string]uint64{"alice@example.test": 1}
}

func (*legacySessionReporter) CloseUserSessions(func(string) bool) uint64 { return 0 }

type legacyClosingReporter struct{ *legacySessionReporter }

func (*legacyClosingReporter) ClosingUserSessions() map[string]uint64 { return nil }

type claimOnlySessionReporter struct{ *legacySessionReporter }

func (*claimOnlySessionReporter) ClaimUserSessions(func(string) bool) []func() { return nil }

func TestRawUDPClosingRequiresClaimAndObservation(t *testing.T) {
	for name, p := range map[string]proxy.Inbound{
		"legacy":          new(legacySessionReporter),
		"missing-claim":   &legacyClosingReporter{new(legacySessionReporter)},
		"missing-closing": &claimOnlySessionReporter{new(legacySessionReporter)},
	} {
		t.Run(name, func(t *testing.T) {
			h := &AlwaysOnInboundHandler{proxy: p, epoch: new(session.LifecycleEpoch), workers: []worker{new(udpWorker)}}
			r := h.ConnectionsWithClosing()
			if r.CloseStateAvailable {
				t.Fatal("incomplete provider falsely advertised coherent closing support")
			}
			if r.Counts.UDPSessions != 1 || r.Users["alice@example.test"] == nil || r.Users["alice@example.test"].UDPSessions != 1 {
				t.Fatal("adding claim capability lost legacy live-session reporting")
			}
		})
	}
}
