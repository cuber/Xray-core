package scenarios

import (
	"bytes"
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	statscommand "github.com/xtls/xray-core/app/stats/command"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/testing/servers/tcp"
)

func TestFreedomBoundDNSVLESSExactAccounting(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		for _, mux := range []bool{false, true} {
			for _, sniff := range []bool{false, true} {
				t.Run(fmt.Sprintf("domain=%t/mux=%t/sniff=%t", enabled, mux, sniff), func(t *testing.T) {
					a := startFreedomDNS(t, "127.0.0.1")
					b := startFreedomDNS(t, "127.0.0.1")
					plain := startFreedomDNS(t, "127.0.0.1")
					config := freedomConfig(a, b, plain, "target")
					config["stats"] = map[string]any{"domainTraffic": map[string]any{"enabled": enabled, "bucketIntervalSeconds": 1}}
					port := tcp.PickPort()
					clients := []any{
						map[string]any{"id": "fb4dbbc8-a636-4d28-868c-f64f9bb3d7c0", "email": "alice"},
						map[string]any{"id": "197a6b56-9722-4e60-a364-6594e0f861b0", "email": "bob"},
					}
					config["inbounds"] = []any{map[string]any{
						"tag": "vless-test", "listen": "127.0.0.1", "port": port.Value(), "protocol": "vless",
						"settings": map[string]any{"decryption": "none", "clients": clients},
						"sniffing": map[string]any{"enabled": sniff, "destOverride": []string{"http", "tls"}, "routeOnly": false},
					}}
					config["routing"] = map[string]any{"domainStrategy": "AsIs", "rules": []any{
						map[string]any{"type": "field", "user": []string{"alice"}, "outboundTag": "exit-a"},
						map[string]any{"type": "field", "user": []string{"bob"}, "outboundTag": "exit-b"},
					}}
					server := startFreedomInstance(t, config)
					var outbounds []any
					for _, item := range clients {
						user := item.(map[string]any)
						outbounds = append(outbounds, map[string]any{
							"tag": user["email"], "protocol": "vless",
							"settings": map[string]any{"vnext": []any{map[string]any{
								"address": "127.0.0.1", "port": port.Value(),
								"users": []any{map[string]any{"id": user["id"], "encryption": "none"}},
							}}},
							"mux": map[string]any{"enabled": mux, "concurrency": 8},
						})
					}
					// Creating the client after the server also detects accidental use
					// of the last-created Core's global DNS client by server Freedom.
					client := startFreedomInstance(t, map[string]any{"outbounds": outbounds})
					echo := freedomEcho(t, net.LocalHostIP)
					const streams = 4
					const size = 4096
					var wg sync.WaitGroup
					for _, user := range []string{"alice", "bob"} {
						for _, domain := range []string{"one.bound.test", "two.bound.test"} {
							for i := 0; i < streams; i++ {
								wg.Add(1)
								go func() {
									defer wg.Done()
									body := bytes.Repeat([]byte{byte('a' + i)}, size)
									if sniff {
										copy(body, "GET / HTTP/1.1\r\nHost: "+domain+"\r\n\r\n")
									}
									if err := freedomExchange(client.core, user, "", domain, echo.Port, body); err != nil {
										t.Errorf("%s/%s stream%d: %v", user, domain, i, err)
									}
								}()
							}
						}
					}
					wg.Wait()
					for _, user := range []string{"alice", "bob"} {
						assertFreedomStats(t, server, user, 2*streams*size)
					}
					time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(time.Second)) + 20*time.Millisecond)
					ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
					defer cancel()
					response, err := server.stats.GetDomainTrafficBuckets(ctx, &statscommand.GetDomainTrafficBucketsRequest{})
					if err != nil {
						t.Fatal(err)
					}
					if response.Enabled != enabled || (!enabled && len(response.Buckets) != 0) {
						t.Fatalf("disabled-domain behavior changed: %v", response)
					}
					totals := make(map[[2]string][2]uint64)
					for _, bucket := range response.Buckets {
						for _, entry := range bucket.Entries {
							if entry.User != "alice" && entry.User != "bob" {
								continue
							}
							key := [2]string{entry.User, entry.Domain}
							value := totals[key]
							value[0] += entry.UplinkBytes
							value[1] += entry.DownlinkBytes
							totals[key] = value
						}
					}
					if enabled {
						if len(totals) != 4 {
							t.Fatalf("wrong domain attribution (including unknown): %v", totals)
						}
						for _, user := range []string{"alice", "bob"} {
							for _, domain := range []string{"one.bound.test", "two.bound.test"} {
								if got := totals[[2]string{user, domain}]; got != [2]uint64{streams * size, streams * size} {
									t.Fatalf("%s/%s = %v, want%d/%d", user, domain, got, streams*size, streams*size)
								}
							}
						}
					}
					for _, domain := range []string{"one.bound.test", "two.bound.test"} {
						if a.count(domain) == 0 || b.count(domain) == 0 || plain.count(domain) != 0 {
							t.Fatalf("%s resolver isolation lost", domain)
						}
					}
				})
			}
		}
	}
}

func assertFreedomStats(t *testing.T, instance freedomInstance, user string, want int64) {
	t.Helper()
	for _, direction := range []string{"uplink", "downlink"} {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		for {
			response, err := instance.stats.GetStats(ctx, &statscommand.GetStatsRequest{Name: "user>>>" + user + ">>>traffic>>>" + direction})
			if err != nil {
				t.Fatal(err)
			}
			got := response.GetStat().GetValue()
			if got == want {
				break
			}
			if got > want || ctx.Err() != nil {
				t.Fatalf("%s/%s=%d, want%d", user, direction, got, want)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}
