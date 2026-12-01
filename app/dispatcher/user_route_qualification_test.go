package dispatcher

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xtls/xray-core/app/router"
	corestats "github.com/xtls/xray-core/app/stats"
	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/log"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/features/policy"
	"github.com/xtls/xray-core/features/routing"
	"github.com/xtls/xray-core/transport"
)

type qualificationHeaderContext struct {
	routing.Context
	reads *int
}

func (c *qualificationHeaderContext) GetAttributes() map[string]string {
	*c.reads++
	return c.Context.GetAttributes()
}

type qualificationCountRouter struct {
	routing.Router
	picks, headers int
}

func (r *qualificationCountRouter) PickRoute(ctx routing.Context) (routing.Route, error) {
	r.picks++
	return r.Router.PickRoute(&qualificationHeaderContext{Context: ctx, reads: &r.headers})
}

type qualificationStatsPolicy struct{ policy.Manager }

func (qualificationStatsPolicy) ForLevel(uint32) policy.Session {
	return policy.Session{Stats: policy.Stats{UserUplink: true, UserDownlink: true}}
}

func qualificationDispatchContext(raw string, attributes map[string]string) context.Context {
	ctx := session.ContextWithInbound(context.Background(), &session.Inbound{
		Tag: "qualification-entry", User: &protocol.MemoryUser{Email: raw},
	})
	ctx = session.ContextWithOutbounds(ctx, []*session.Outbound{{}})
	return session.ContextWithContent(ctx, &session.Content{Attributes: attributes})
}

func qualificationDispatchPayload(d *DefaultDispatcher, ctx context.Context, target xnet.Destination) error {
	return d.DispatchLink(ctx, target, &transport.Link{
		Reader: buf.NewReader(bytes.NewReader([]byte("ping"))), Writer: buf.Discard,
	})
}

func qualificationRawStats(t *testing.T) *corestats.Manager {
	t.Helper()
	s, err := corestats.NewManager(context.Background(), &corestats.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func qualificationCounter(s *corestats.Manager, raw, direction string) int64 {
	c := s.GetCounter("user>>>" + raw + ">>>traffic>>>" + direction)
	if c == nil {
		return 0
	}
	return c.Value()
}

// The counting context is deliberately not a native process-routing oracle.
// It counts real AttributeMatcher accesses; the webhook is a real joined HTTP
// POST, and Dispatcher/Router selection and raw Stats are the production paths.
func TestUserRouteQualificationDispatcherHeaderWebhookCounts(t *testing.T) {
	for _, dnsSecondPass := range []bool{false, true} {
		for _, tc := range []struct {
			name, raw, header string
			selected, invalid bool
		}{
			{"selected", "Qualification@landing;mode=us", "allow", true, false},
			{"user-miss", "Qualification@landing;mode=hk", "allow", false, false},
			{"header-miss", "Qualification@landing;mode=us", "deny", false, false},
			{"invalid", "Qualification@landing;", "allow", false, true},
		} {
			t.Run(fmt.Sprintf("dns=%v/%s", dnsSecondPass, tc.name), func(t *testing.T) {
				var posts atomic.Int64
				events := make(chan map[string]any, 4)
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
					defer req.Body.Close()
					var event map[string]any
					if req.Method != http.MethodPost || req.Header.Get("X-Qualification") != "fixture" || json.NewDecoder(req.Body).Decode(&event) != nil {
						t.Error("unexpected webhook method, header or body")
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					posts.Add(1)
					select {
					case events <- event:
					default:
						t.Error("unexpected excess webhook requests")
					}
					w.WriteHeader(http.StatusNoContent)
				}))
				defer server.Close()
				rule := &router.RoutingRule{
					RuleTag: "qualified-header", UserEmail: []string{"landing:landing;attr:mode=us"},
					Attributes: map[string]string{"x-qualification": "^allow$"},
					TargetTag:  &router.RoutingRule_Tag{Tag: "selected"},
					Webhook:    &router.WebhookConfig{Url: server.URL, Headers: map[string]string{"X-Qualification": "fixture"}},
				}
				config := &router.Config{Rule: []*router.RoutingRule{rule}}
				if dnsSecondPass {
					config.DomainStrategy = router.Config_IpIfNonMatch
					rule.Ip = qualificationPairedIP()
				}
				resolver := new(qualificationPairedDNS)
				r := new(router.Router)
				if err := r.Init(context.Background(), config, resolver, nil, nil); err != nil {
					t.Fatal(err)
				}
				var once sync.Once
				join := func() { once.Do(func() { r.Close() }) }
				t.Cleanup(join)
				counted := &qualificationCountRouter{Router: r}
				m := &qualificationPairedManager{selected: qualificationPairedHandler{tag: "selected"}, fallback: qualificationPairedHandler{tag: "wrong-default"}}
				s := qualificationRawStats(t)
				d := &DefaultDispatcher{ohm: m, router: counted, policy: qualificationStatsPolicy{}, stats: s}
				ctx := qualificationDispatchContext(tc.raw, map[string]string{"X-Qualification": tc.header})
				err := qualificationDispatchPayload(d, ctx, xnet.TCPDestination(xnet.DomainAddress("dispatch.fixture.test"), 443))
				join() // joins every Fire goroutine; do not sleep and guess an exact count.
				if tc.invalid != errors.Is(err, routing.ErrRouteDropped) {
					t.Fatalf("dispatch error=%v invalid=%v", err, tc.invalid)
				}
				wantPicks, wantHeaders, wantDNS, wantSelected, wantDefault := 1, 0, 0, 0, 0
				if tc.invalid {
					wantPicks = 0
				} else if tc.selected {
					wantSelected, wantHeaders = 1, 1
					if dnsSecondPass {
						wantHeaders, wantDNS = 2, 1
					}
				} else {
					wantDefault = 1
					if tc.name == "header-miss" {
						wantHeaders = 1
						if dnsSecondPass {
							wantHeaders = 2
						}
					}
				}
				if counted.picks != wantPicks || counted.headers != wantHeaders || resolver.calls != wantDNS || m.selected.hits != wantSelected || m.fallback.hits != wantDefault || posts.Load() != int64(wantSelected) {
					t.Fatalf("counts picks=%d/%d header=%d/%d dns=%d/%d selected=%d/%d default=%d/%d webhook=%d/%d", counted.picks, wantPicks, counted.headers, wantHeaders, resolver.calls, wantDNS, m.selected.hits, wantSelected, m.fallback.hits, wantDefault, posts.Load(), wantSelected)
				}
				if tc.selected {
					ev := <-events
					if ev["email"] != tc.raw || ev["outboundTag"] != "selected" || ev["destination"] != "dispatch.fixture.test:443" || ev["inboundTag"] != "qualification-entry" {
						t.Fatalf("webhook lost original identity/destination: %v", ev)
					}
				}
				wantBytes := int64(4 * (wantSelected + wantDefault))
				for _, direction := range []string{"uplink", "downlink"} {
					if got := qualificationCounter(s, tc.raw, direction); got != wantBytes {
						t.Fatalf("raw %s=%d want=%d", direction, got, wantBytes)
					}
				}
			})
		}
	}
}

func TestUserRouteQualificationDispatcherScriptInvocation(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		forced    bool
		invalid   bool
	}{
		{"typed", "Qualification@landing;mode=us", false, false},
		{"legacy", "Qualification@landing", false, false},
		{"forced", "Qualification@landing;mode=us", true, false},
		{"invalid", "Qualification@landing;", false, true},
		{"invalid-forced", "Qualification@landing;", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "qualification.lua")
			script := `local dns = require("xray.dns")
function HandleRoute(ctx, inbound, sourcePort, targetPort, localPort, domain, network, protocol, user)
    assert(user == "Qualification@landing;mode=us" or user == "Qualification@landing")
    assert(domain == "dispatch.fixture.test")
    local ips, ttl, err = dns.Query("script-invocation.fixture.test", true, false, false)
    assert(not err and ttl == 120 and ips ~= nil)
    return "selected", "script-counted"
end`
			if err := os.WriteFile(path, []byte(script), 0o600); err != nil {
				t.Fatal(err)
			}
			resolver := new(qualificationPairedDNS)
			r := new(router.Router)
			if err := r.Init(context.Background(), &router.Config{Script: path, DomainStrategy: router.Config_IpOnDemand}, resolver, nil, nil); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { r.Close() })
			if err := r.Start(); err != nil {
				t.Fatal(err)
			}
			counted := &qualificationCountRouter{Router: r}
			m := &qualificationPairedManager{selected: qualificationPairedHandler{tag: "selected"}, fallback: qualificationPairedHandler{tag: "wrong-default"}}
			d := &DefaultDispatcher{ohm: m, router: counted, policy: policy.DefaultManager{}}
			ctx := qualificationDispatchContext(tc.raw, nil)
			if tc.forced {
				ctx = session.SetForcedOutboundTagToContext(ctx, "selected")
			}
			err := qualificationDispatchPayload(d, ctx, xnet.TCPDestination(xnet.DomainAddress("dispatch.fixture.test"), 443))
			if tc.invalid != errors.Is(err, routing.ErrRouteDropped) {
				t.Fatalf("dispatch error=%v invalid=%v", err, tc.invalid)
			}
			wantCalls, wantHits := 1, 1
			if tc.forced || tc.invalid {
				wantCalls = 0
			}
			if tc.invalid {
				wantHits = 0
			}
			if counted.picks != wantCalls || resolver.calls != wantCalls || counted.headers != 0 || m.selected.hits != wantHits || m.fallback.hits != 0 || m.selected.err != nil {
				t.Fatalf("script calls=%d explicit dns calls=%d header reads=%d selected=%d default=%d error=%v", counted.picks, resolver.calls, counted.headers, m.selected.hits, m.fallback.hits, m.selected.err)
			}
		})
	}
}

// Real OS process ownership, not a replaceable process finder. The source tuple
// belongs to a held loopback socket; the Dispatcher link is an in-memory fixture.
func TestUserRouteQualificationDispatcherProcessOriginalResolved(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("native current-process oracle qualified only on Darwin/Linux")
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if tcp, ok := listener.(*net.TCPListener); ok {
		tcp.SetDeadline(time.Now().Add(3 * time.Second))
	}
	conn, err := net.DialTimeout("tcp4", listener.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	accepted, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer accepted.Close()
	source, target := conn.LocalAddr().(*net.TCPAddr), conn.RemoteAddr().(*net.TCPAddr)
	pid, name, path, err := xnet.FindProcess("tcp", source.IP.String(), uint16(source.Port), target.IP.String(), uint16(target.Port))
	if err != nil || pid != os.Getpid() || name == "" || path == "" {
		t.Fatalf("native ownership positive control pid=%d name=%q path=%q err=%v", pid, name, path, err)
	}
	for _, tags := range []bool{false, true} {
		for _, original := range []bool{true, false} {
			for _, skipDNS := range []bool{false, true} {
				t.Run(fmt.Sprintf("tags=%v/original=%v/skip=%v", tags, original, skipDNS), func(t *testing.T) {
					resolver := new(qualificationPairedDNS)
					// The fallback GetTargetIPs lookup is deliberately a different
					// documentation IP; it must never run on the original-IP path.
					r := new(router.Router)
					config := &router.Config{DomainStrategy: router.Config_IpOnDemand, Rule: []*router.RoutingRule{{
						UserEmail: []string{"landing:landing;attr:mode=us"}, Process: []string{path},
						TargetTag: &router.RoutingRule_Tag{Tag: "selected"},
					}}}
					if err := r.Init(context.Background(), config, resolver, nil, nil); err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() { r.Close() })
					m := &qualificationPairedManager{selected: qualificationPairedHandler{tag: "selected"}, fallback: qualificationPairedHandler{tag: "wrong-default"}}
					d := &DefaultDispatcher{ohm: m, router: r, policy: policy.DefaultManager{}}
					if tags {
						if err := d.Init(&Config{}, m, r, policy.DefaultManager{}, nil); err != nil || d.tagRouter == nil {
							t.Fatalf("builtin tag path unavailable: %v", err)
						}
					}
					ctx := qualificationDispatchContext("Qualification@landing;mode=us", nil)
					session.InboundFromContext(ctx).Source = xnet.TCPDestination(xnet.IPAddress(source.IP), xnet.Port(source.Port))
					session.ContentFromContext(ctx).SkipDNSResolve = skipDNS
					destination := xnet.TCPDestination(xnet.DomainAddress("dispatch.fixture.test"), xnet.Port(target.Port))
					if original {
						destination.Address = xnet.IPAddress(target.IP)
						// Same metadata shape as sniff routeOnly: target remains an
						// original IP while routing also has a domain. No sniffer claim.
						session.OutboundsFromContext(ctx)[0].RouteTarget = xnet.TCPDestination(xnet.DomainAddress("dispatch.fixture.test"), xnet.Port(target.Port))
					}
					if err := qualificationDispatchPayload(d, ctx, destination); err != nil {
						t.Fatal(err)
					}
					wantDNS := 0
					if !original && !skipDNS {
						wantDNS = 1
					}
					if m.selected.hits != 1 || m.selected.bytes != 4 || m.fallback.hits != 0 || resolver.calls != wantDNS {
						t.Fatalf("process route selected=%d default=%d dns=%d/%d", m.selected.hits, m.fallback.hits, resolver.calls, wantDNS)
					}
					if ob := session.OutboundsFromContext(ctx)[0]; ob.Target != destination || ob.OriginalTarget != destination {
						t.Fatalf("routing resolution rewrote target: %+v", ob)
					}
				})
			}
		}
	}
}

func TestUserRouteQualificationDispatcherAllocationPairs(t *testing.T) {
	// AllocsPerRun observes process-wide allocations, including asynchronous logs.
	log.RegisterHandler(qualificationPairedLog{})
	for _, count := range []int{1, 8, 64, 512} {
		allocations := make(map[string]float64)
		for _, kind := range []string{"legacy_only", "typed_unvisited", "legacy_late", "legacy_dns", "literal_late", "typed_late", "literal_dns", "typed_dns"} {
			d, ctx, m, resolver := qualificationPairedFixture(t, count, kind)
			if strings.HasPrefix(kind, "legacy_") && strings.Contains(session.InboundFromContext(ctx).User.Email, ";") {
				t.Fatalf("%s must exercise an attribute-free legacy identity", kind)
			}
			var dispatchErr error
			allocations[kind] = testing.AllocsPerRun(64, func() {
				dispatchErr = qualificationDispatchPayload(d, ctx, xnet.TCPDestination(xnet.DomainAddress("dispatch.fixture.test"), 443))
			})
			wantDNS := 0
			if kind == "legacy_dns" || kind == "literal_dns" || kind == "typed_dns" {
				wantDNS = 65 // AllocsPerRun has one warm-up invocation.
			}
			if dispatchErr != nil || m.selected.hits != 65 || m.selected.bytes != 260 || m.fallback.hits != 0 || resolver.calls != wantDNS {
				t.Fatalf("%s R=%d bypassed whole-path oracle: selected=%+v default=%+v DNS=%d/%d err=%v", kind, count, m.selected, m.fallback, resolver.calls, wantDNS, dispatchErr)
			}
		}
		if allocations["typed_unvisited"] != allocations["legacy_only"] {
			t.Fatalf("configured-but-unvisited typed rule adds allocations R=%d: %v", count, allocations)
		}
		if allocations["legacy_late"] != allocations["legacy_only"] || allocations["literal_late"] != allocations["legacy_late"] || allocations["typed_late"] != allocations["legacy_late"] {
			t.Fatalf("late-hit path adds allocations R=%d: %v", count, allocations)
		}
		if allocations["literal_dns"] != allocations["legacy_dns"] || allocations["typed_dns"] != allocations["legacy_dns"] {
			t.Fatalf("feature DNS-second-pass path adds allocations over legacy DNS R=%d: %v", count, allocations)
		}
		t.Logf("R=%d current-tree whole Dispatcher allocs/op=%v; frozen B/op and CPU pairing are separate", count, allocations)
	}
}
