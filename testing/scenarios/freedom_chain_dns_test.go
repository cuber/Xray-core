package scenarios

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/testing/servers/tcp"
)

func freedomChainProxy(kind string, port net.Port) map[string]any {
	out := map[string]any{"tag": "hop", "protocol": kind}
	peer := map[string]any{"address": "proxy.bound.test", "port": port.Value()}
	if kind == "socks" {
		out["settings"] = map[string]any{"servers": []any{peer}}
	} else {
		peer["users"] = []any{map[string]any{"id": "39c316c1-6333-4dc5-b742-d8bf9dbd231f", "encryption": "none"}}
		out["settings"] = map[string]any{"vnext": []any{peer}}
	}
	out["streamSettings"] = map[string]any{"sockopt": map[string]any{"domainStrategy": "ForceIPv4"}}
	return out
}

func TestFreedomBoundDNSDialerProxyChains(t *testing.T) {
	for _, kind := range []string{"socks", "vless"} {
		for _, freedomFirst := range []bool{false, true} {
			for _, network := range []net.Network{net.Network_TCP, net.Network_UDP} {
				t.Run(fmt.Sprintf("%s/freedomFirst=%t/%s", kind, freedomFirst, network), func(t *testing.T) {
					a := startFreedomDNS(t, "127.0.0.1")
					b := startFreedomDNS(t, "127.0.0.1")
					plain := startFreedomDNS(t, "127.0.0.1")
					port := tcp.PickPort()
					serverConfig := freedomConfig(a, b, plain, "socket")
					settings := map[string]any{"auth": "noauth", "udp": true, "ip": "127.0.0.1"}
					if kind == "vless" {
						settings = map[string]any{"decryption": "none", "clients": []any{map[string]any{"id": "39c316c1-6333-4dc5-b742-d8bf9dbd231f"}}}
					}
					serverConfig["inbounds"] = []any{map[string]any{"tag": "proxy", "listen": "127.0.0.1", "port": port.Value(), "protocol": kind, "settings": settings}}
					serverConfig["routing"] = map[string]any{"rules": []any{map[string]any{"type": "field", "inboundTag": []string{"proxy"}, "outboundTag": "exit-b"}}}
					startFreedomInstance(t, serverConfig)
					clientConfig := freedomConfig(a, b, plain, "socket")
					root := freedomOutbound("exit-a", "socket")
					hop := freedomChainProxy(kind, port)
					if !freedomFirst {
						root, hop = hop, root
						root["tag"], hop["tag"] = "exit-a", "hop"
					}
					root["streamSettings"].(map[string]any)["sockopt"].(map[string]any)["dialerProxy"] = "hop"
					clientConfig["outbounds"] = []any{freedomOutbound("direct", ""), root, hop}
					// A bound view on the proxy handler must not resolve that
					// handler's server name. Only the unbound view knows it.
					proxyTag := "hop"
					if !freedomFirst {
						proxyTag = "exit-a"
					}
					poison := startFreedomDNS(t)
					clientConfig["dns"].(map[string]any)["servers"] = []any{a.server("exit-a"), poison.server(proxyTag), plain.server()}
					if !freedomFirst {
						clientConfig["dns"].(map[string]any)["servers"] = []any{poison.server(proxyTag), plain.server()}
					}
					client := startFreedomInstance(t, clientConfig)
					target := freedomEcho(t, net.LocalHostIP)
					if network == net.Network_UDP {
						target = freedomUDPEcho(t)
					}
					target.Address = net.DomainAddress("business.bound.test")
					ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
					defer cancel()
					ctx = session.SetForcedOutboundTagToContext(ctx, "exit-a")
					conn, err := core.Dial(ctx, client.core, target)
					if err != nil {
						t.Fatal(err)
					}
					defer conn.Close()
					for i := 0; i < 3; i++ {
						body := bytes.Repeat([]byte{byte(i + 1)}, 128+i)
						if _, err := conn.Write(body); err != nil {
							t.Fatal(err)
						}
						got := make([]byte, len(body))
						if _, err := io.ReadFull(conn, got); err != nil || !bytes.Equal(body, got) {
							t.Fatalf("chain payload: %v, equal=%t", err, bytes.Equal(body, got))
						}
					}
					if plain.count("proxy.bound.test") == 0 || poison.count("proxy.bound.test") != 0 {
						t.Fatal("proxy-server DNS borrowed a business-target binding")
					}
					if freedomFirst {
						if a.count("business.bound.test") == 0 || b.count("business.bound.test") != 0 {
							t.Fatal("outer Freedom did not resolve its own business target")
						}
					} else if b.count("business.bound.test") == 0 || a.count("business.bound.test") != 0 {
						t.Fatal("final Freedom did not resolve its own business target")
					}
				})
			}
		}
	}
}
