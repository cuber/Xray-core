package scenarios

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	stdnet "net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	mdns "github.com/miekg/dns"
	dnscommand "github.com/xtls/xray-core/app/dns/command"
	statscommand "github.com/xtls/xray-core/app/stats/command"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/core"
	_ "github.com/xtls/xray-core/main/distro/all"
	"github.com/xtls/xray-core/testing/servers/dnsfixture"
	"github.com/xtls/xray-core/testing/servers/tcp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

type freedomDNSFixture struct {
	address string
	mu      sync.Mutex
	queries map[string]int
	ips     []stdnet.IP
	empty   map[string]bool
}

func startFreedomDNS(t *testing.T, ips ...string) *freedomDNSFixture {
	t.Helper()
	f := &freedomDNSFixture{queries: make(map[string]int), empty: make(map[string]bool)}
	for _, ip := range ips {
		f.ips = append(f.ips, stdnet.ParseIP(ip))
	}
	f.address = dnsfixture.Start(t, "udp", mdns.HandlerFunc(func(w mdns.ResponseWriter, request *mdns.Msg) {
		answer := new(mdns.Msg)
		answer.SetReply(request)
		for _, question := range request.Question {
			f.mu.Lock()
			f.queries[question.Name]++
			empty := f.empty[question.Name]
			f.mu.Unlock()
			if empty {
				continue
			}
			for _, ip := range f.ips {
				header := mdns.RR_Header{Name: question.Name, Class: mdns.ClassINET, Ttl: 60}
				if question.Qtype == mdns.TypeA && ip.To4() != nil {
					header.Rrtype = mdns.TypeA
					answer.Answer = append(answer.Answer, &mdns.A{Hdr: header, A: ip})
				}
				if question.Qtype == mdns.TypeAAAA && ip.To4() == nil {
					header.Rrtype = mdns.TypeAAAA
					answer.Answer = append(answer.Answer, &mdns.AAAA{Hdr: header, AAAA: ip})
				}
			}
		}
		_ = w.WriteMsg(answer)
	}))
	return f
}

func (f *freedomDNSFixture) fail(domain string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.empty[mdns.Fqdn(domain)] = true
}

func (f *freedomDNSFixture) count(domain string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.queries[mdns.Fqdn(domain)]
}

func (f *freedomDNSFixture) server(tags ...string) map[string]any {
	host, port, _ := stdnet.SplitHostPort(f.address)
	p, _ := net.PortFromString(port)
	s := map[string]any{"address": host, "port": p.Value(), "queryStrategy": "UseIPv4", "timeoutMs": 100}
	if len(tags) > 0 {
		s["outboundTags"] = tags
	}
	return s
}

type freedomInstance struct {
	core  *core.Instance
	stats statscommand.StatsServiceClient
	dns   dnscommand.DNSServiceClient
}

func startFreedomInstance(t *testing.T, config map[string]any) freedomInstance {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "xray-fdns-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	config["api"] = map[string]any{"tag": "api", "listen": dir + "/api.sock,0600", "services": []string{"DNSService", "StatsService"}}
	config["log"] = map[string]any{"loglevel": "none"}
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	instance, err := core.StartInstance("json", raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = instance.Close() })
	conn, err := grpc.NewClient("unix://"+dir+"/api.sock", grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return freedomInstance{core: instance, stats: statscommand.NewStatsServiceClient(conn), dns: dnscommand.NewDNSServiceClient(conn)}
}

func freedomOutbound(tag, spelling string) map[string]any {
	out := map[string]any{"tag": tag, "protocol": "freedom", "settings": map[string]any{"finalRules": []map[string]any{{"action": "allow"}}}}
	switch spelling {
	case "target":
		out["targetStrategy"] = "ForceIPv4"
	case "legacy":
		out["settings"].(map[string]any)["domainStrategy"] = "ForceIPv4"
	case "socket":
		out["streamSettings"] = map[string]any{"sockopt": map[string]any{"domainStrategy": "ForceIPv4"}}
	}
	return out
}

func freedomConfig(a, b, plain *freedomDNSFixture, spelling string) map[string]any {
	return map[string]any{
		"stats":     map[string]any{"domainTraffic": map[string]any{"enabled": true, "bucketIntervalSeconds": 1}},
		"policy":    map[string]any{"levels": map[string]any{"0": map[string]any{"statsUserUplink": true, "statsUserDownlink": true}}},
		"dns":       map[string]any{"servers": []any{a.server("exit-a"), b.server("exit-b"), plain.server()}},
		"outbounds": []any{freedomOutbound("direct", ""), freedomOutbound("exit-a", spelling), freedomOutbound("exit-b", spelling)},
	}
}

func freedomEcho(t *testing.T, address net.Address) net.Destination {
	t.Helper()
	s := &tcp.Server{Listen: address, MsgProcessor: func(b []byte) []byte { return b }}
	dest, err := s.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return dest
}

func freedomExchange(instance *core.Instance, tag, user, domain string, port net.Port, body []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ctx = session.ContextWithInbound(ctx, &session.Inbound{User: &protocol.MemoryUser{Email: user}})
	ctx = session.SetForcedOutboundTagToContext(ctx, tag)
	conn, err := core.Dial(ctx, instance, net.TCPDestination(net.DomainAddress(domain), port))
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err = conn.Write(body); err != nil {
		return err
	}
	got := make([]byte, len(body))
	if _, err = io.ReadFull(conn, got); err != nil {
		return err
	}
	if !bytes.Equal(got, body) {
		return fmt.Errorf("corrupted payload from %s", tag)
	}
	return nil
}

func TestFreedomBoundDNSJSON(t *testing.T) {
	for _, spelling := range []string{"target", "legacy", "socket"} {
		t.Run(spelling, func(t *testing.T) {
			a := startFreedomDNS(t, "127.0.0.1")
			b := startFreedomDNS(t, "127.0.0.1")
			plain := startFreedomDNS(t, "127.0.0.1")
			s := startFreedomInstance(t, freedomConfig(a, b, plain, spelling))
			echo := freedomEcho(t, net.LocalHostIP)
			var warmQueries [2]int
			for round := 0; round < 2; round++ {
				for _, tag := range []string{"exit-a", "exit-b"} {
					if err := freedomExchange(s.core, tag, "alice", "same.bound.test", echo.Port, bytes.Repeat([]byte{37}, 4096)); err != nil {
						t.Fatal(err)
					}
				}
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				for {
					views, err := s.dns.ListServers(ctx, &dnscommand.ListServersRequest{})
					if err != nil {
						cancel()
						t.Fatal(err)
					}
					if views.Servers[0].CacheEntries == 1 && views.Servers[1].CacheEntries == 1 {
						break
					}
					if ctx.Err() != nil {
						cancel()
						t.Fatal("bound DNS views did not populate their caches")
					}
					time.Sleep(time.Millisecond)
				}
				cancel()
				queries := [2]int{a.count("same.bound.test"), b.count("same.bound.test")}
				if round == 0 {
					warmQueries = queries
				} else if queries != warmQueries {
					t.Fatalf("warm views performed more queries: %v -> %v", warmQueries, queries)
				}
			}
			if warmQueries[0] < 1 || warmQueries[1] < 1 || plain.count("same.bound.test") != 0 {
				t.Fatalf("bound JSON queries A/B/default=%d/%d/%d, want bound views only", a.count("same.bound.test"), b.count("same.bound.test"), plain.count("same.bound.test"))
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			servers, err := s.dns.ListServers(ctx, &dnscommand.ListServersRequest{})
			if err != nil {
				t.Fatal(err)
			}
			if len(servers.Servers) != 3 || servers.Servers[0].CacheEntries != 1 || servers.Servers[1].CacheEntries != 1 || servers.Servers[2].CacheEntries != 0 {
				t.Fatalf("runtime DNS views do not match actual queries: %v", servers.Servers)
			}
			for _, direction := range []string{"uplink", "downlink"} {
				counter, err := s.stats.GetStats(ctx, &statscommand.GetStatsRequest{Name: "user>>>alice>>>traffic>>>" + direction})
				if err != nil || counter.GetStat().GetValue() != 4*4096 {
					t.Fatalf("%s counter=%v err=%v, want%d", direction, counter, err, 4*4096)
				}
			}
		})
	}
}

func TestFreedomBoundDNSForceFailure(t *testing.T) {
	a := startFreedomDNS(t)
	b := startFreedomDNS(t, "127.0.0.1")
	plain := startFreedomDNS(t, "127.0.0.1")
	s := startFreedomInstance(t, freedomConfig(a, b, plain, "target"))
	echo := freedomEcho(t, net.LocalHostIP)
	if err := freedomExchange(s.core, "exit-a", "alice", "empty.bound.test", echo.Port, []byte("must not arrive")); err == nil {
		t.Fatal("forced empty bound answer reached the unrestricted resolver/echo")
	}
	if plain.count("empty.bound.test") != 0 || a.count("empty.bound.test") == 0 {
		t.Fatal("forced failure did not stay within its DNS view")
	}
	if err := freedomExchange(s.core, "exit-b", "alice", "empty.bound.test", echo.Port, []byte(strings.Repeat("ok", 32))); err != nil {
		t.Fatalf("failed view poisoned another outbound: %v", err)
	}
}

func TestFreedomBoundDNSFinalRulesAndUnbound(t *testing.T) {
	a := startFreedomDNS(t, "127.0.0.1")
	b := startFreedomDNS(t, "127.0.0.1")
	plain := startFreedomDNS(t, "127.0.0.1")
	config := freedomConfig(a, b, plain, "socket")
	outs := config["outbounds"].([]any)
	outs[1].(map[string]any)["settings"] = map[string]any{"finalRules": []any{
		map[string]any{"action": "block", "ip": []string{"127.0.0.0/8"}, "blockDelay": "0-0"},
	}}
	config["outbounds"] = append(outs, freedomOutbound("unbound", "socket"))
	s := startFreedomInstance(t, config)
	echo := freedomEcho(t, net.LocalHostIP)
	if err := freedomExchange(s.core, "exit-a", "alice", "denied.bound.test", echo.Port, []byte("blocked")); err == nil {
		t.Fatal("finalRules allowed a denied bound answer")
	}
	if a.count("denied.bound.test") == 0 || plain.count("denied.bound.test") != 0 {
		t.Fatal("finalRules pre-resolution escaped its outbound DNS view")
	}
	if err := freedomExchange(s.core, "unbound", "alice", "plain.bound.test", echo.Port, []byte("unrestricted")); err != nil {
		t.Fatal(err)
	}
	if plain.count("plain.bound.test") != 1 || a.count("plain.bound.test") != 0 || b.count("plain.bound.test") != 0 {
		t.Fatal("unbound Freedom consumed a restricted DNS server")
	}
}

func TestFreedomBoundDNSIPv6AndHosts(t *testing.T) {
	a := startFreedomDNS(t, "::1")
	b := startFreedomDNS(t, "127.0.0.1")
	plain := startFreedomDNS(t, "127.0.0.1")
	config := freedomConfig(a, b, plain, "socket")
	dns := config["dns"].(map[string]any)
	dns["servers"].([]any)[0].(map[string]any)["queryStrategy"] = "UseIPv6"
	dns["hosts"] = map[string]any{"static.bound.test": "127.0.0.1"}
	config["outbounds"].([]any)[1].(map[string]any)["streamSettings"] = map[string]any{"sockopt": map[string]any{"domainStrategy": "ForceIPv6"}}
	s := startFreedomInstance(t, config)
	echo6 := freedomEcho(t, net.LocalHostIPv6)
	if err := freedomExchange(s.core, "exit-a", "alice", "v6.bound.test", echo6.Port, []byte("IPv6")); err != nil {
		t.Fatal(err)
	}
	if a.count("v6.bound.test") != 1 || plain.count("v6.bound.test") != 0 {
		t.Fatal("IPv6 lookup did not stay in its own view")
	}
	echo4 := freedomEcho(t, net.LocalHostIP)
	if err := freedomExchange(s.core, "exit-b", "alice", "static.bound.test", echo4.Port, []byte("hosts")); err != nil {
		t.Fatal(err)
	}
	if b.count("static.bound.test") != 0 || plain.count("static.bound.test") != 0 {
		t.Fatal("static hosts lost precedence over the bound view")
	}
}
