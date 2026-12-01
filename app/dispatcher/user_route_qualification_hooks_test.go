//go:build xray_testhooks

package dispatcher

import (
	"fmt"
	"testing"

	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol/userroute"
)

func TestUserRouteQualificationDispatcherParseWork(t *testing.T) {
	for _, count := range []int{1, 8, 64, 512} {
		for _, kind := range []string{"legacy_only", "typed_unvisited", "literal_late", "typed_late", "literal_dns", "typed_dns"} {
			t.Run(fmt.Sprintf("%s/R=%d", kind, count), func(t *testing.T) {
				d, ctx, m, resolver := qualificationPairedFixture(t, count, kind)
				userroute.ResetTestWork()
				for range 16 {
					if err := qualificationDispatchPayload(d, ctx, xnet.TCPDestination(xnet.DomainAddress("dispatch.fixture.test"), 443)); err != nil {
						t.Fatal(err)
					}
				}
				work := userroute.ReadTestWork()
				wantParses := uint64(16)
				if kind == "legacy_only" || kind == "typed_unvisited" {
					wantParses = 0
				}
				wantDNS := 0
				if kind == "literal_dns" || kind == "typed_dns" {
					wantDNS = 16
				}
				if work.Parses != wantParses || work.ViewScans != wantParses || work.ValidationScans != wantParses || resolver.calls != wantDNS || m.selected.hits != 16 || m.fallback.hits != 0 {
					t.Fatalf("admission/router reparse or skipped payload: work=%+v DNS=%d/%d selected=%d default=%d", work, resolver.calls, wantDNS, m.selected.hits, m.fallback.hits)
				}
				t.Logf("R=%d kind=%s whole Dispatcher: recognition=%d parse=%d admissionScans=%d viewScans=%d logicalSearchBytes=%d DNS=%d; counters excluded from performance binaries", count, kind, work.Recognitions, work.Parses, work.ValidationScans, work.ViewScans, work.SearchBytes, resolver.calls)
			})
		}
	}
}
