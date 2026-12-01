package dispatcher

import (
	"bytes"
	"testing"

	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/log"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/features/routing"
	"github.com/xtls/xray-core/transport"
)

type qualificationCPURouter struct{ routing.Router }

type qualificationCPURoute struct{ routing.Context }

func (*qualificationCPURoute) GetOutboundTag() string         { return "selected" }
func (*qualificationCPURoute) GetOutboundGroupTags() []string { return nil }
func (*qualificationCPURoute) GetRuleTag() string             { return "" }

func (*qualificationCPURouter) PickRoute(ctx routing.Context) (routing.Route, error) {
	return &qualificationCPURoute{Context: ctx}, nil
}

// Diagnostic only: the same fixed, valid plain identity and real four-byte
// backend run with a fixed router or the normal router. Neither variant replaces
// the paired whole-path eligibility workload or its defensive-identity tests.
func BenchmarkUserRouteQualificationCPUComponents(b *testing.B) {
	log.RegisterHandler(qualificationPairedLog{})
	for _, mode := range []string{"router", "fixed-router"} {
		b.Run(mode, func(b *testing.B) {
			d, ctx, manager, _ := qualificationPairedFixture(b, 1, "legacy_only")
			if mode == "fixed-router" {
				if err := d.Init(&Config{}, manager, new(qualificationCPURouter), d.policy, d.stats); err != nil {
					b.Fatal(err)
				}
			}
			destination := net.TCPDestination(net.DomainAddress("cpu.example.test"), 443)
			payload := []byte("ping")
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				link := &transport.Link{Reader: buf.NewReader(bytes.NewReader(payload)), Writer: buf.Discard}
				if err := d.DispatchLink(ctx, destination, link); err != nil {
					b.Fatal(err)
				}
			}
			b.StopTimer()
			if manager.selected.hits != b.N || manager.selected.bytes != 4*b.N || manager.selected.err != nil || manager.fallback.hits != 0 {
				b.Fatalf("component diagnostic bypassed payload/handler: selected=%+v default=%+v", manager.selected, manager.fallback)
			}
		})
	}
}
