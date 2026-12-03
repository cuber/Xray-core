package dispatcher_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol/proxyidentity"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/inbound"
	"github.com/xtls/xray-core/features/routing"
	"github.com/xtls/xray-core/features/stats"
)

func proxyIdentityNativeLifecyclePayload(label string) []byte {
	payload := make([]byte, proxyIdentityNativeSize)
	for i := range payload {
		payload[i] = byte(i)
	}
	copy(payload, label+"\x00")
	return payload
}

func proxyIdentityNativeLifecycleExchange(conn net.Conn, payload []byte) error {
	if _, err := io.Copy(conn, bytes.NewReader(payload)); err != nil {
		return err
	}
	got := make([]byte, len(payload))
	if _, err := io.ReadFull(conn, got); err != nil {
		return err
	}
	if !bytes.Equal(got, payload) {
		return fmt.Errorf("logical stream payload changed")
	}
	return nil
}

func proxyIdentityNativeLifecycleDial(t *testing.T, dial func(context.Context, string, uint16) (net.Conn, error), domain string, port uint16) (net.Conn, context.Context) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), proxyIdentityNativeBudget)
	conn, err := dial(ctx, domain, port)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	t.Cleanup(func() { stop(); conn.Close(); cancel() })
	return conn, ctx
}

func proxyIdentityNativeLifecycleWait(t *testing.T, label string, ready func() (bool, error)) {
	t.Helper()
	deadline := time.NewTimer(proxyIdentityNativeBudget)
	defer deadline.Stop()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		ok, err := ready()
		if err != nil {
			t.Fatal(err)
		}
		if ok {
			return
		}
		select {
		case <-tick.C:
		case <-deadline.C:
			t.Fatalf("timed out waiting for %s", label)
		}
	}
}

// V10: no metadata bytes or duplicate accounting may reach payload-only user
// counters. Exercise the same real authentication and multiplexing as V03/V07.
func TestProxyIdentityNativePayloadCounters(t *testing.T) {
	for _, kind := range []string{
		"ss2022", "vless", "anytls", "hy2", "vless-mux",
		"ss2022-singmux-smux", "ss2022-singmux-yamux", "ss2022-singmux-h2mux", "hy2-relay",
	} {
		t.Run(kind, func(t *testing.T) {
			key := proxyIdentityNativeRandom(t, 32)
			rx := proxyIdentityNativeListen(t, key, proxyIdentityNativeEcho)
			f := proxyIdentityNativeFixtureFor(t, kind, key, rx, proxyIdentityNativeCertificate(t), func(options *proxyIdentityNativeOptions) {
				options.stats = true
			})
			manager := f.server.GetFeature(stats.ManagerType()).(stats.Manager)
			var totals [2]int64
			for round := range 2 {
				for user := range 2 {
					for _, marked := range []bool{false, true} {
						domain := "ordinary.example.net"
						if marked {
							domain = proxyIdentityNativeDomain
						}
						port := uint16(80)
						if user == 1 {
							port = 443 // The relay fixture selects the relayed user here.
						}
						conn, _ := proxyIdentityNativeLifecycleDial(t, f.dials[user], domain, port)
						payload := proxyIdentityNativeLifecyclePayload(fmt.Sprintf("stats/%s/user=%d/round=%d/marked=%v", kind, user, round, marked))
						if err := proxyIdentityNativeLifecycleExchange(conn, payload); err != nil {
							t.Fatal(err)
						}
						conn.Close()
						record := rx.take(t)
						f.check(t, record, user, marked)
						if !bytes.Equal(record.payload, payload) {
							t.Fatal("counter fixture backend payload changed")
						}
						totals[user] += int64(len(payload))
						proxyIdentityNativeLifecycleWait(t, "exact payload user counters", func() (bool, error) {
							ready := true
							for u, want := range totals {
								for _, direction := range []string{"uplink", "downlink"} {
									counter := manager.GetCounter("user>>>" + f.emails[u] + ">>>traffic>>>" + direction)
									var got int64
									if counter != nil {
										got = counter.Value()
									}
									if got < 0 || got > want {
										return false, fmt.Errorf("%s user=%d %s counted %d, want payload-only %d", kind, u, direction, got, want)
									}
									if got != want {
										ready = false
									}
								}
							}
							return ready, nil
						})
					}
				}
			}
		})
	}
}

func proxyIdentityNativeLifecycleHeldEcho(conn net.Conn) error {
	for {
		payload := make([]byte, proxyIdentityNativeSize)
		if _, err := io.ReadFull(conn, payload); err != nil {
			// Removal may terminate the old stream in the middle of its next
			// request. The capture still contains every byte read before EOF.
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil
			}
			return err
		}
		if _, err := io.Copy(conn, bytes.NewReader(payload)); err != nil {
			return err
		}
	}
}

func proxyIdentityNativeLifecycleOperation(t *testing.T, label string, operation func() error) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- operation() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
	case <-time.After(proxyIdentityNativeBudget):
		t.Fatalf("%s did not complete within budget", label)
	}
}

// V04: the old Unix stream was authenticated and opened before removal. A
// replacement with the same tag must have a new acceptance identity, while the
// old stream may either be closed by removal or retain only its old identity.
func TestProxyIdentityNativeInboundRecreation(t *testing.T) {
	for _, kind := range []string{"vless", "vless-mux"} {
		t.Run(kind, func(t *testing.T) {
			key := proxyIdentityNativeRandom(t, 32)
			rx := proxyIdentityNativeListen(t, key, proxyIdentityNativeLifecycleHeldEcho)
			f := proxyIdentityNativeFixtureFor(t, kind, key, rx, proxyIdentityNativeCertificate(t))
			oldID := f.inboundID
			oldConn, oldContext := proxyIdentityNativeLifecycleDial(t, f.dials[0], proxyIdentityNativeDomain, 80)
			oldPayload := proxyIdentityNativeLifecyclePayload("recreate/old/" + kind)
			if err := proxyIdentityNativeLifecycleExchange(oldConn, oldPayload); err != nil {
				t.Fatal(err)
			}
			manager := f.server.GetFeature(inbound.ManagerType()).(inbound.Manager)
			proxyIdentityNativeLifecycleOperation(t, "remove old inbound", func() error {
				return manager.RemoveHandler(context.Background(), proxyIdentityNativeTag)
			})
			proxyIdentityNativeLifecycleOperation(t, "re-add cloned inbound", func() error {
				return core.AddInboundHandler(f.server, f.cloneInbound())
			})
			handler, err := manager.GetHandler(context.Background(), proxyIdentityNativeTag)
			if err != nil {
				t.Fatal(err)
			}
			identity, ok := handler.(interface{ InboundInstanceID() string })
			if !ok || identity.InboundInstanceID() == "" || identity.InboundInstanceID() == oldID {
				t.Fatal("same-tag replacement reused or omitted the accepted inbound instance")
			}
			next := *f
			next.inboundID = identity.InboundInstanceID()
			// A fresh real client avoids relying on a retired client's carrier
			// reconnect policy. It retains the original fixture credentials.
			client := proxyIdentityNativeStart(t, f.cloneClient(t, 0))
			dial := func(ctx context.Context, domain string, port uint16) (net.Conn, error) {
				return core.Dial(ctx, client, xnet.TCPDestination(xnet.DomainAddress(domain), xnet.Port(port)))
			}
			newConn, _ := proxyIdentityNativeLifecycleDial(t, dial, proxyIdentityNativeDomain, 80)
			newPayload := proxyIdentityNativeLifecyclePayload("recreate/new/" + kind)
			if err := proxyIdentityNativeLifecycleExchange(newConn, newPayload); err != nil {
				t.Fatal(err)
			}
			newConn.Close()
			afterPayload := proxyIdentityNativeLifecyclePayload("recreate/old-after-replacement/" + kind)
			oldErr := proxyIdentityNativeLifecycleExchange(oldConn, afterPayload)
			if oldContext.Err() != nil {
				t.Fatalf("old stream neither completed nor retired before its deadline: %v", oldContext.Err())
			}
			oldConn.Close()
			seenOld, seenNew := false, false
			for range 2 {
				record := rx.take(t)
				switch {
				case bytes.HasPrefix(record.payload, oldPayload):
					if seenOld {
						t.Fatal("old stream produced more than one backend identity")
					}
					seenOld = true
					f.check(t, record, 0, true)
					tail := record.payload[len(oldPayload):]
					if !bytes.HasPrefix(afterPayload, tail) || oldErr == nil && !bytes.Equal(tail, afterPayload) {
						t.Fatal("old stream acquired extra bytes or another identity record after replacement")
					}
				case bytes.Equal(record.payload, newPayload):
					if seenNew {
						t.Fatal("replacement stream produced more than one backend identity")
					}
					seenNew = true
					next.check(t, record, 0, true)
				default:
					t.Fatal("unexpected old/replacement stream payload")
				}
			}
			if !seenOld || !seenNew {
				t.Fatal("missing original or replacement authenticated stream")
			}
		})
	}
}

func proxyIdentityNativeLifecycleObservation(t *testing.T, f *proxyIdentityNativeFixture) routing.ProxyIdentityObservation {
	t.Helper()
	observer, ok := f.server.GetFeature(routing.RouterType()).(routing.ProxyIdentityObserver)
	if !ok {
		t.Fatal("started router lacks proxy identity observation")
	}
	state, available := observer.ProxyIdentityInfo()
	if !available || state.InstanceID != f.server.ControlInstanceID() {
		t.Fatal("proxy identity observation is not bound to the actual server")
	}
	return state
}

func proxyIdentityNativeLifecycleRule(domain, tag string, key []byte) map[string]any {
	return map[string]any{
		"type": "field", "ruleTag": tag, "network": "tcp", "domain": []string{"full:" + domain},
		"port": "80,443", "outboundTag": "local-service",
		"proxyProtocol": map[string]any{"version": 2, "identity": map[string]any{"key": base64.StdEncoding.EncodeToString(key)}},
	}
}

// V03: one static VLESS credential deliberately has no email. Its plain-route
// positive control proves real authentication, while a separately authenticated
// admin control must never supply an identity to it or to an internal no-user dial.
func TestProxyIdentityNativeMissingIdentityFailsClosed(t *testing.T) {
	key := proxyIdentityNativeRandom(t, 32)
	rx := proxyIdentityNativeListen(t, key, proxyIdentityNativeEcho)
	const missingDomain = "missing-context.example.net"
	f := proxyIdentityNativeFixtureFor(t, "vless", key, rx, proxyIdentityNativeCertificate(t), func(options *proxyIdentityNativeOptions) {
		options.emails = [2]string{"", "NativeAdmin@landing.test"}
		options.prependRules = []any{proxyIdentityNativeLifecycleRule(missingDomain, "native:missing-context", key)}
	})
	for _, control := range []struct {
		user   int
		marked bool
	}{{0, false}, {1, true}} {
		domain := "ordinary.example.net"
		if control.marked {
			domain = proxyIdentityNativeDomain
		}
		conn, _ := proxyIdentityNativeLifecycleDial(t, f.dials[control.user], domain, 80)
		payload := proxyIdentityNativeLifecyclePayload(fmt.Sprintf("missing-user/control=%d", control.user))
		if err := proxyIdentityNativeLifecycleExchange(conn, payload); err != nil {
			t.Fatal(err)
		}
		conn.Close()
		record := rx.take(t)
		f.check(t, record, control.user, control.marked)
		if !bytes.Equal(record.payload, payload) {
			t.Fatal("authenticated missing-user positive control changed payload")
		}
	}
	for _, attempt := range []struct {
		name, domain string
		dial         func(context.Context, string, uint16) (net.Conn, error)
	}{
		{"authenticated-empty-email", proxyIdentityNativeDomain, f.dials[0]},
		{"internal-no-inbound-context", missingDomain, func(ctx context.Context, domain string, port uint16) (net.Conn, error) {
			// This is the explicit missing-context negative control, not a
			// substitute for any authenticated protocol's positive control.
			return core.Dial(ctx, f.server, xnet.TCPDestination(xnet.DomainAddress(domain), xnet.Port(port)))
		}},
	} {
		before := proxyIdentityNativeLifecycleObservation(t, f)
		conn, ctx := proxyIdentityNativeLifecycleDial(t, attempt.dial, attempt.domain, 80)
		payload := proxyIdentityNativeLifecyclePayload("missing-user/" + attempt.name)
		_, writeErr := conn.Write(payload)
		got := make([]byte, 1)
		n, readErr := conn.Read(got)
		conn.Close()
		if ctx.Err() != nil {
			t.Fatalf("%s timed out instead of failing closed", attempt.name)
		}
		if n != 0 || readErr == nil {
			t.Fatalf("%s returned application bytes or remained open: n=%d write=%v read=%v", attempt.name, n, writeErr, readErr)
		}
		proxyIdentityNativeLifecycleWait(t, attempt.name+" rejection", func() (bool, error) {
			after := proxyIdentityNativeLifecycleObservation(t, f)
			if after.Emitted != before.Emitted {
				return false, fmt.Errorf("%s emitted an identity or fell back to admin", attempt.name)
			}
			if after.Rejected > before.Rejected+1 {
				return false, fmt.Errorf("%s was counted as more than one rejected dispatch", attempt.name)
			}
			return after.Rejected == before.Rejected+1, nil
		})
	}
	// Join every receiver worker before inspecting negatives: an early producer
	// rejection need not dial Unix at all; a late rejection may open and close
	// an empty stream. Neither case may publish identity or raw fallback bytes.
	if err := rx.stop(); err != nil {
		t.Fatal(err)
	}
	for record := range rx.records {
		if record.claims != nil || len(record.record) != 0 || len(record.payload) != 0 {
			t.Fatal("missing user/context reached Unix with identity or fallback application bytes")
		}
		if record.err != nil && !errors.Is(record.err, io.EOF) {
			t.Fatalf("unexpected rejected-stream receiver error: %v", record.err)
		}
	}
}

// V06: distinct marked actions share one Freedom handler and VLESS Mux.Cool
// carriers. The receiver authenticates each with only its expected key and tag.
func TestProxyIdentityNativeDistinctRouteKeys(t *testing.T) {
	keys := [][]byte{proxyIdentityNativeRandom(t, 32), proxyIdentityNativeRandom(t, 32)}
	rx := proxyIdentityNativeListenKeys(t, keys, proxyIdentityNativeEcho)
	const secondTag = "native:second-identity"
	f := proxyIdentityNativeFixtureFor(t, "vless-mux", keys[0], rx, proxyIdentityNativeCertificate(t), func(options *proxyIdentityNativeOptions) {
		rule := proxyIdentityNativeLifecycleRule(proxyIdentityNativeDomain, secondTag, keys[1])
		rule["inboundTag"], rule["port"] = []string{proxyIdentityNativeTag}, "443"
		options.prependRules = []any{rule}
	})
	type expected struct {
		user, key int
		tag       string
	}
	want := make(map[string]expected)
	var jobs []func() error
	for round := range 2 {
		for user := range 2 {
			for _, route := range []struct {
				domain string
				port   uint16
				key    int
				tag    string
			}{
				{proxyIdentityNativeDomain, 80, 0, proxyIdentityNativeRule},
				{proxyIdentityNativeDomain, 443, 1, secondTag},
				{"ordinary.example.net", 80, -1, ""},
			} {
				payload := proxyIdentityNativeLifecyclePayload(fmt.Sprintf("two-keys/round=%d/user=%d/key=%d", round, user, route.key))
				want[string(payload)] = expected{user: user, key: route.key, tag: route.tag}
				jobs = append(jobs, func() error {
					ctx, cancel := context.WithTimeout(context.Background(), proxyIdentityNativeBudget)
					defer cancel()
					conn, err := f.dials[user](ctx, route.domain, route.port)
					if err != nil {
						return err
					}
					defer conn.Close()
					stop := context.AfterFunc(ctx, func() { conn.Close() })
					defer stop()
					return proxyIdentityNativeLifecycleExchange(conn, payload)
				})
			}
		}
	}
	errs := make(chan error, len(jobs))
	start := make(chan struct{})
	var workers sync.WaitGroup
	for _, job := range jobs {
		workers.Add(1)
		go func() { defer workers.Done(); <-start; errs <- job() }()
	}
	close(start)
	workers.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	if t.Failed() {
		return
	}
	for range jobs {
		record := rx.take(t)
		item, ok := want[string(record.payload)]
		if !ok {
			t.Fatal("two-key routes produced unknown, changed or duplicated payload")
		}
		delete(want, string(record.payload))
		f.check(t, record, item.user, item.key >= 0, item.tag)
		if record.key != item.key {
			t.Fatal("logical stream inherited a sibling route's identity key")
		}
		if item.key >= 0 {
			wrong, err := proxyidentity.New(keys[1-item.key])
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := wrong.OpenRecord(record.record); err == nil {
				t.Fatal("record authenticated with the other route's key")
			}
		}
	}
}
