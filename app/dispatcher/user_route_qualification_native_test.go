package dispatcher_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xtls/xray-core/app/observatory/burst"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/routing"
	"github.com/xtls/xray-core/features/stats"
	_ "github.com/xtls/xray-core/main/distro/all"
	proxyclient "golang.org/x/net/proxy"
)

const (
	qualificationNativeLegacy = "Qualification@landing"
	qualificationNativeUS     = "Qualification@landing;mode=us"
	qualificationNativeHK     = "Qualification@landing;mode=hk"
)

type qualificationNativeBackend struct {
	address string
	hits    atomic.Int64
}

func qualificationNativeListen(t *testing.T, marker string) *qualificationNativeBackend {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	backend := &qualificationNativeBackend{address: listener.Addr().String()}
	done := make(chan struct{})
	var workers sync.WaitGroup
	go func() {
		defer close(done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			workers.Add(1)
			go func() {
				defer workers.Done()
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(3 * time.Second))
				payload := make([]byte, 4)
				if _, err := io.ReadFull(conn, payload); err != nil {
					return
				}
				if string(payload) != "ping" {
					t.Errorf("unexpected native payload %q", payload)
					return
				}
				backend.hits.Add(1)
				if _, err := conn.Write([]byte(marker)); err != nil {
					t.Errorf("write native marker: %v", err)
				}
			}()
		}
	}()
	t.Cleanup(func() {
		listener.Close()
		<-done // no new worker can be added once Accept has stopped.
		workers.Wait()
	})
	return backend
}

func qualificationNativePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return port
}

func qualificationNativeConfig(port int, us, hk, forced, probeURL string, members, cycle bool) map[string]any {
	rule := func(inbound, user, tag string) map[string]any {
		return map[string]any{"type": "field", "inboundTag": []string{inbound}, "user": []string{user}, "outboundTag": tag}
	}
	entry := rule("qualification-entry", "landing:landing;attr:mode=us", "unused")
	delete(entry, "outboundTag")
	entry["balancerTag"] = "outer"
	legacy := rule("qualification-entry", qualificationNativeLegacy, "unused")
	delete(legacy, "outboundTag")
	legacy["balancerTag"] = "outer"
	hop := rule("qualification-hop", "landing:landing;attr:mode=us", "us")
	if cycle {
		delete(hop, "outboundTag")
		hop["balancerTag"] = "outer"
	}
	outer := map[string]any{"tag": "outer", "selector": []string{"no-such-outbound"}, "strategy": map[string]any{"type": "roundRobin"}, "fallbackTag": "inner"}
	if members {
		outer["selector"] = []string{}
		outer["balancers"] = []string{"inner"}
		outer["fallbackTag"] = "block"
	}
	freedom := func(tag, target string) map[string]any {
		settings := map[string]any{}
		if target != "" {
			settings["redirect"] = target
		}
		return map[string]any{"tag": tag, "protocol": "freedom", "settings": settings}
	}
	return map[string]any{
		"log":    map[string]any{"loglevel": "none"},
		"stats":  map[string]any{},
		"policy": map[string]any{"levels": map[string]any{"0": map[string]any{"statsUserUplink": true, "statsUserDownlink": true}}},
		"inbounds": []any{map[string]any{
			"tag": "qualification-entry", "listen": "127.0.0.1", "port": port, "protocol": "socks",
			"settings": map[string]any{"auth": "password", "accounts": []any{
				map[string]any{"user": qualificationNativeLegacy, "pass": "synthetic-fixture"},
				map[string]any{"user": qualificationNativeUS, "pass": "synthetic-fixture"},
				map[string]any{"user": qualificationNativeHK, "pass": "synthetic-fixture"},
			}},
		}},
		"outbounds": []any{
			map[string]any{"tag": "block", "protocol": "blackhole"},
			freedom("us", us), freedom("hk", hk), freedom("forced", forced), freedom("probe-native", ""),
			map[string]any{"tag": "lo", "protocol": "loopback", "settings": map[string]any{"inboundTag": "qualification-hop"}},
		},
		// Member balancers require their candidates to be observed. This real
		// classic observer traverses lo -> hop -> direct to a loopback HTTP204;
		// no fake observation, external URL or timer-based "wait for ready".
		"observatory": map[string]any{"subjectSelector": []string{"lo"}, "probeURL": probeURL, "probeInterval": "1h"},
		"routing": map[string]any{
			"domainStrategy": "AsIs",
			"rules": []any{
				entry, legacy, rule("qualification-entry", "landing:landing;attr:mode=hk", "hk"),
				hop, rule("qualification-hop", qualificationNativeLegacy, "us"),
				map[string]any{"type": "field", "inboundTag": []string{"qualification-hop"}, "outboundTag": "probe-native"},
				map[string]any{"type": "field", "network": "tcp,udp", "outboundTag": "block"},
			},
			"balancers": []any{outer, map[string]any{
				"tag": "inner", "selector": []string{"lo"}, "strategy": map[string]any{"type": "roundRobin"}, "fallbackTag": "block",
			}},
		},
	}
}

func qualificationNativeStart(t *testing.T, config map[string]any) (*core.Instance, error) {
	t.Helper()
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := core.LoadConfig("json", strings.NewReader(string(raw)))
	if err != nil {
		return nil, err
	}
	instance, err := core.New(parsed)
	if err != nil {
		return nil, err
	}
	// Unlike StartInstance, retain the partially started instance for cleanup
	// when a startup loop check deliberately rejects this configuration.
	t.Cleanup(func() { instance.Close() })
	if err := instance.Start(); err != nil {
		return nil, err
	}
	return instance, nil
}

func qualificationNativeExchange(conn net.Conn) (string, error) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := conn.Write([]byte("ping")); err != nil {
		return "", err
	}
	marker := make([]byte, 4)
	_, err := io.ReadFull(conn, marker)
	return string(marker), err
}

func qualificationNativeContext(instance *core.Instance, raw string) context.Context {
	// core.XrayKey is explicitly exported for internal tests; no linkname or
	// production context/dispatcher hook is replaced here.
	ctx := context.WithValue(context.Background(), core.XrayKey(1), instance)
	ctx = session.ContextWithInbound(ctx, &session.Inbound{Tag: "qualification-entry", User: &protocol.MemoryUser{Email: raw}})
	return session.ContextWithContent(ctx, &session.Content{})
}

func TestUserRouteQualificationNativeNestedLoopbackForcedObservation(t *testing.T) {
	for _, members := range []bool{false, true} {
		t.Run(fmt.Sprintf("members=%v", members), func(t *testing.T) {
			observer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			}))
			t.Cleanup(observer.Close)
			us := qualificationNativeListen(t, "US!!")
			hk := qualificationNativeListen(t, "HK!!")
			forced := qualificationNativeListen(t, "OB!!")
			port := qualificationNativePort(t)
			instance, err := qualificationNativeStart(t, qualificationNativeConfig(port, us.address, hk.address, forced.address, observer.URL+"/generate_204", members, false))
			if err != nil {
				t.Fatal(err)
			}
			target := xnet.TCPDestination(xnet.LocalHostIP, 12345) // only redirects are reachable.
			statsManager := instance.GetFeature(stats.ManagerType()).(stats.Manager)
			counter := func(raw, direction string) int64 {
				c := statsManager.GetCounter("user>>>" + raw + ">>>traffic>>>" + direction)
				if c == nil {
					return 0
				}
				return c.Value()
			}
			for _, tc := range []struct{ raw, marker string }{{qualificationNativeLegacy, "US!!"}, {qualificationNativeUS, "US!!"}, {qualificationNativeHK, "HK!!"}} {
				dialer, err := proxyclient.SOCKS5("tcp", net.JoinHostPort("127.0.0.1", fmt.Sprint(port)), &proxyclient.Auth{User: tc.raw, Password: "synthetic-fixture"}, &net.Dialer{Timeout: time.Second})
				if err != nil {
					t.Fatal(err)
				}
				conn, err := dialer.Dial("tcp", "127.0.0.1:12345")
				if err != nil {
					t.Fatal(err)
				}
				if got, err := qualificationNativeExchange(conn); err != nil || got != tc.marker {
					t.Fatalf("native credential %q got=%q want=%q err=%v", tc.raw, got, tc.marker, err)
				}
			}
			if us.hits.Load() != 2 || hk.hits.Load() != 1 || forced.hits.Load() != 0 {
				t.Fatal("native request reached an extra/wrong backend")
			}
			for _, direction := range []string{"uplink", "downlink"} {
				legacy, typed := counter(qualificationNativeLegacy, direction), counter(qualificationNativeUS, direction)
				// Both traverse exactly the same existing loopback wrappers.
				// This is an exact parity oracle, not a promise that legacy
				// loopback accounting counts the underlying wire only once.
				if legacy == 0 || typed != legacy {
					t.Fatalf("additional typed accounting wrapper %s: legacy=%d typed=%d", direction, legacy, typed)
				}
			}
			for _, tc := range []struct{ tag, marker string }{{"forced", "OB!!"}, {"lo", "US!!"}} {
				ctx := session.SetForcedOutboundTagToContext(qualificationNativeContext(instance, qualificationNativeUS), tc.tag)
				conn, err := core.Dial(ctx, instance, target)
				if err != nil {
					t.Fatal(err)
				}
				if got, err := qualificationNativeExchange(conn); err != nil || got != tc.marker {
					t.Fatalf("forced %s got=%q want=%q err=%v", tc.tag, got, tc.marker, err)
				}
			}
			if us.hits.Load() != 3 || hk.hits.Load() != 1 || forced.hits.Load() != 1 {
				t.Fatal("forced outbound leaked into subsequent loopback decision")
			}
			guard := instance.GetFeature(routing.RouterType()).(routing.LoopGuard)
			if chain, loops := guard.LoopGuards(); chain != 0 || loops != 0 {
				t.Fatalf("legal typed graph incremented loop guards: %d/%d", chain, loops)
			}
			ctx := session.SetForcedOutboundTagToContext(qualificationNativeContext(instance, qualificationNativeUS), "lo")
			ctx = session.ContextWithLoopbacks(ctx, []string{"lo"})
			conn, err := core.Dial(ctx, instance, target)
			if err == nil {
				if _, err = qualificationNativeExchange(conn); err == nil {
					t.Fatal("already-visited loopback forwarded payload")
				}
			}
			if _, loops := guard.LoopGuards(); loops != 1 || us.hits.Load() != 3 {
				t.Fatalf("reentry not rejected/counted exactly once: loops=%d backend=%d", loops, us.hits.Load())
			}
			ctx = session.SetForcedOutboundTagToContext(qualificationNativeContext(instance, "Qualification@landing;"), "forced")
			if conn, err = core.Dial(ctx, instance, target); conn != nil || !errors.Is(err, routing.ErrRouteDropped) || forced.hits.Load() != 1 {
				t.Fatalf("invalid typed identity escaped forced path: conn=%v err=%v", conn, err)
			}

			var probes atomic.Int64
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Method != http.MethodHead || req.URL.Path != "/generate_204" {
					t.Error("unexpected native observation request")
				}
				probes.Add(1)
				w.WriteHeader(http.StatusNoContent)
			}))
			defer server.Close()
			for _, raw := range []string{qualificationNativeUS, "Qualification@landing;"} {
				probeCtx, cancel := context.WithTimeout(qualificationNativeContext(instance, raw), 3*time.Second)
				hp := burst.NewHealthPing(probeCtx, instance.GetFeature(routing.DispatcherType()).(routing.Dispatcher), &burst.HealthPingConfig{
					Destination: server.URL + "/generate_204", Timeout: int64(time.Second), SamplingCount: 1, Interval: int64(time.Hour),
				})
				err := hp.Check([]string{"probe-native"})
				cancel()
				if err != nil || hp.Results["probe-native"] == nil {
					t.Fatalf("native HealthPing did not record a sample: %v", err)
				}
				got := hp.Results["probe-native"].Get()
				wantAlive := raw == qualificationNativeUS
				if got.Alive != wantAlive || got.All != 1 || got.Fail != boolQualificationInt(!wantAlive) || probes.Load() != 1 {
					t.Fatalf("forced observation raw=%q stats=%+v HTTP requests=%d", raw, got, probes.Load())
				}
			}
			if us.hits.Load() != 3 || hk.hits.Load() != 1 || forced.hits.Load() != 1 {
				t.Fatal("observation used business routing instead of its forced outbound")
			}
		})
	}
}

func boolQualificationInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func TestUserRouteQualificationNativeTypedStaticLoopRefused(t *testing.T) {
	for _, members := range []bool{false, true} {
		t.Run(fmt.Sprint(members), func(t *testing.T) {
			instance, err := qualificationNativeStart(t, qualificationNativeConfig(qualificationNativePort(t), "127.0.0.1:1", "127.0.0.1:1", "127.0.0.1:1", "http://127.0.0.1:1/never-used", members, true))
			if instance != nil || err == nil || !strings.Contains(err.Error(), "loopback loop") {
				t.Fatalf("typed nested loop not refused at startup: instance=%v err=%v", instance, err)
			}
		})
	}
}
