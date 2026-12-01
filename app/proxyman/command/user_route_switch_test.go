package command_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	handlercmd "github.com/xtls/xray-core/app/proxyman/command"
	"github.com/xtls/xray-core/app/router"
	routercmd "github.com/xtls/xray-core/app/router/command"
	statscmd "github.com/xtls/xray-core/app/stats/command"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/serial"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

type userRouteMarker struct {
	address string
	hits    atomic.Int64
}

func newUserRouteMarker(t *testing.T, marker string) *userRouteMarker {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	m := &userRouteMarker{address: listener.Addr().String()}
	t.Cleanup(func() { listener.Close() })
	udp, err := net.ListenPacket("udp", m.address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { udp.Close() })
	go func() {
		var data [32]byte
		for {
			_, addr, err := udp.ReadFrom(data[:])
			if err != nil {
				return
			}
			m.hits.Add(1)
			udp.WriteTo([]byte(marker), addr)
		}
	}()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				for {
					var request [4]byte
					if _, err := io.ReadFull(conn, request[:]); err != nil {
						return
					}
					m.hits.Add(1)
					if _, err := io.WriteString(conn, marker); err != nil {
						return
					}
				}
			}()
		}
	}()
	return m
}

func userRouteExchange(conn net.Conn) (string, error) {
	conn.SetDeadline(time.Now().Add(time.Second))
	defer conn.SetDeadline(time.Time{})
	if _, err := io.WriteString(conn, "ping"); err != nil {
		return "", err
	}
	var response [4]byte
	_, err := io.ReadFull(conn, response[:])
	return string(response[:]), err
}

type userRouteSwitchFixture struct {
	*connFixture
	stats        statscmd.StatsServiceClient
	tag, subject string
	control      string
	markers      []*userRouteMarker
	removeCloses bool
}

func cloneUserRouteMap(t *testing.T, value map[string]any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func newUserRouteSwitchFixture(t *testing.T, kind string, extra ...func(map[string]any)) *userRouteSwitchFixture {
	t.Helper()
	f := new(userRouteSwitchFixture)
	var outbound, apiAddress string
	switch kind {
	case "ss2022":
		f.tag, f.subject, outbound = "ss-in", "alice", "ss-alice"
	case "vless", "vless-mux":
		f.tag, f.subject, outbound = "vless-in", "carol", "vless-carol"
	case "trojan":
		f.tag, f.subject, outbound = "trojan-in", "dave", "trojan-dave"
	case "hy2":
		f.tag, f.subject, outbound = "hy2-in", "erin", "hy2-erin"
	case "anytls":
		f.tag, f.subject, outbound, f.removeCloses = "anytls-in", "frank", "anytls-frank", true
	default:
		t.Fatal("unsupported switch fixture")
	}
	controlDoor, anytlsDoor := quicStatsPort(t), quicStatsPort(t)
	byMarker := map[string]*userRouteMarker{}
	for _, marker := range []string{"AUTO", "US__", "WIRE", "BB__", "MISS"} {
		m := newUserRouteMarker(t, marker)
		byMarker[marker] = m
		f.markers = append(f.markers, m)
	}
	f.connFixture = startConnFixtureWith(t, func(config map[string]any) {
		api := config["api"].(map[string]any)
		api["services"] = []string{"HandlerService", "RoutingService", "StatsService"}
		apiAddress = api["listen"].(string)
		config["stats"] = map[string]any{"domainTraffic": map[string]any{"enabled": true, "bucketIntervalSeconds": 1}}
		config["policy"] = map[string]any{"levels": map[string]any{"0": map[string]any{"statsUserUplink": true, "statsUserDownlink": true}}}
		inbounds, outbounds := config["inbounds"].([]any), config["outbounds"].([]any)
		rules := config["routing"].(map[string]any)["rules"].([]any)
		if kind == "anytls" {
			ca, cert, key := quicStatsPKI(t)
			port := quicStatsPort(t)
			inbounds = append(inbounds, map[string]any{
				"tag": f.tag, "protocol": "anytls", "listen": "127.0.0.1", "port": port,
				"settings":       map[string]any{"clients": []any{map[string]any{"email": "frank@conns.test", "password": "frank-secret"}}},
				"streamSettings": map[string]any{"network": "raw", "security": "tls", "tlsSettings": map[string]any{"certificates": []any{map[string]any{"certificate": cert, "key": key}}}},
			})
			outbounds = append(outbounds, map[string]any{
				"tag": outbound, "protocol": "anytls", "settings": map[string]any{"address": "127.0.0.1", "port": port, "password": "frank-secret"},
				"streamSettings": map[string]any{"network": "raw", "security": "tls", "tlsSettings": map[string]any{"serverName": "quic-stats.test", "disableSystemRoot": true, "certificates": []any{map[string]any{"usage": "verify", "certificate": ca}}}},
			})
			inbounds = append(inbounds, map[string]any{"tag": "door-frank", "protocol": "dokodemo-door", "listen": "127.0.0.1", "port": anytlsDoor, "settings": map[string]any{"address": "google.route.test", "port": 443, "network": "tcp"}})
			rules = append(rules, map[string]any{"type": "field", "inboundTag": []string{"door-frank"}, "outboundTag": outbound})
		}
		var selectedIn, selectedOut map[string]any
		for _, raw := range inbounds {
			in := raw.(map[string]any)
			if in["tag"] == f.tag {
				selectedIn = in
			}
			if in["tag"] == "door-"+f.subject {
				in["settings"].(map[string]any)["address"] = "google.route.test"
			}
		}
		for _, raw := range outbounds {
			out := raw.(map[string]any)
			if out["tag"] == outbound {
				selectedOut = out
				if kind == "vless" {
					delete(out, "mux")
				}
			}
		}
		if selectedIn == nil || selectedOut == nil {
			t.Fatal("missing native fixture protocol")
		}
		if kind == "ss2022" {
			f.control = "bob"
		} else {
			f.control = "control"
			clients := selectedIn["settings"].(map[string]any)["clients"].([]any)
			control := cloneUserRouteMap(t, clients[0].(map[string]any))
			control["email"] = "control@conns.test"
			client := cloneUserRouteMap(t, selectedOut)
			client["tag"] = "client-control"
			settings := client["settings"].(map[string]any)
			switch kind {
			case "vless", "vless-mux":
				control["id"], settings["id"] = "22222222-3333-4444-8555-666666666666", "22222222-3333-4444-8555-666666666666"
			case "hy2":
				control["auth"] = "control-secret"
				client["streamSettings"].(map[string]any)["hysteriaSettings"].(map[string]any)["auth"] = "control-secret"
			default:
				control["password"], settings["password"] = "control-secret", "control-secret"
			}
			selectedIn["settings"].(map[string]any)["clients"] = append(clients, control)
			outbounds = append(outbounds, client)
			inbounds = append(inbounds, map[string]any{"tag": "door-control", "protocol": "dokodemo-door", "listen": "127.0.0.1", "port": controlDoor, "settings": map[string]any{"address": "google.route.test", "port": 443, "network": "tcp"}})
			rules = append(rules, map[string]any{"type": "field", "inboundTag": []string{"door-control"}, "outboundTag": "client-control"})
		}
		for marker, m := range byMarker {
			outbounds = append(outbounds, map[string]any{"tag": marker, "protocol": "freedom", "settings": map[string]any{"redirect": m.address, "finalRules": []any{map[string]any{"action": "allow"}}}})
		}
		for _, rule := range []map[string]any{
			{"user": []string{"landing:conns.test;attr:bypass=google;attr:mode=us"}, "network": "tcp", "domain": []string{"full:google.route.test"}, "outboundTag": "WIRE"},
			{"user": []string{"landing:conns.test;attr:mode=us"}, "outboundTag": "US__"},
			{"user": []string{"landing:other.test;attr:mode=us"}, "outboundTag": "BB__"},
			{"user": []string{"landing:conns.test"}, "outboundTag": "AUTO"},
			{"network": "tcp,udp", "outboundTag": "MISS"},
		} {
			rule["type"], rule["inboundTag"], rule["ruleTag"] = "field", []string{f.tag}, "policy-"+rule["outboundTag"].(string)
			rules = append(rules, rule)
		}
		config["inbounds"], config["outbounds"] = inbounds, outbounds
		config["routing"].(map[string]any)["domainStrategy"] = "AsIs"
		config["routing"].(map[string]any)["rules"] = rules
		for _, mutate := range extra {
			mutate(config)
		}
	})
	if kind == "anytls" {
		f.doors["frank"] = anytlsDoor
	}
	if f.control == "control" {
		f.doors[f.control] = controlDoor
	}
	conn, err := grpc.NewClient(apiAddress, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	f.stats = statscmd.NewStatsServiceClient(conn)
	return f
}

func (f *userRouteSwitchFixture) dial(t *testing.T, name, want string) net.Conn {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", f.doors[name]), time.Second)
		if err == nil {
			var got string
			got, err = userRouteExchange(conn)
			if err == nil {
				if got != want {
					conn.Close()
					t.Fatalf("%s reached %q, want %q", name, got, want)
				}
				t.Cleanup(func() { conn.Close() })
				return conn
			}
			conn.Close()
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s reconnect did not reach backend: %v", name, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (f *userRouteSwitchFixture) account(t *testing.T, email string) *protocol.User {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	response, err := f.api.GetInboundUsers(ctx, &handlercmd.GetInboundUserRequest{Tag: f.tag})
	if err != nil {
		t.Fatal(err)
	}
	for _, user := range response.Users {
		if user.Email == email {
			return user
		}
	}
	t.Fatalf("runtime account %q missing", email)
	return nil
}

func (f *userRouteSwitchFixture) traffic(t *testing.T, email string) map[string]int64 {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	response, err := f.stats.QueryStats(ctx, &statscmd.QueryStatsRequest{Pattern: "user>>>" + email + ">>>traffic>>>"})
	if err != nil {
		t.Fatal(err)
	}
	result := map[string]int64{}
	for _, stat := range response.Stat {
		result[stat.Name] = stat.Value
	}
	if len(result) != 2 {
		t.Fatalf("missing raw Stats for %q: %v", email, result)
	}
	return result
}

func (f *userRouteSwitchFixture) closeIdentity(t *testing.T, email string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	request := &handlercmd.GetConnectionsRequest{Tags: []string{f.tag}, Users: []string{email}, UserRows: true, IncludeClosingUsers: true}
	before, err := f.api.GetConnections(ctx, request)
	if err != nil || before.GetInstanceId() == "" || len(before.GetInbounds()) != 1 || before.Inbounds[0].GetInboundInstanceId() == "" ||
		!before.Inbounds[0].GetCloseState().GetAvailable() || before.Inbounds[0].GetTruncated() || before.Inbounds[0].GetCloseState().GetTruncated() {
		t.Fatalf("closing unavailable: %v %v", before, err)
	}
	instance, inbound := before.InstanceId, before.Inbounds[0].InboundInstanceId
	if !f.removeCloses && len(before.Inbounds[0].Users) != 1 {
		t.Fatalf("old cached connection was not observable: %v", before)
	}
	if _, err := f.api.CloseConnections(ctx, &handlercmd.CloseConnectionsRequest{Tags: []string{f.tag}, Users: []string{email}}); err != nil {
		t.Fatal(err)
	}
	for {
		after, err := f.api.GetConnections(ctx, request)
		if err != nil || len(after.GetInbounds()) != 1 || after.InstanceId != instance || after.Inbounds[0].InboundInstanceId != inbound {
			t.Fatalf("closing proof lost instance: %v %v", after, err)
		}
		row := after.Inbounds[0]
		if row.GetCloseState().GetAvailable() && !row.GetTruncated() && !row.GetCloseState().GetTruncated() && len(row.Users) == 0 && len(row.CloseState.Users) == 0 {
			return
		}
		if ctx.Err() != nil {
			t.Fatalf("old identity did not retire: %v", after)
		}
		time.Sleep(time.Millisecond)
	}
}

func (f *userRouteSwitchFixture) replaceIdentity(t *testing.T, old, updated string) {
	t.Helper()
	user := f.account(t, old)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := f.api.AlterInbound(ctx, &handlercmd.AlterInboundRequest{Tag: f.tag, Operation: serial.ToTypedMessage(&handlercmd.RemoveUserOperation{Email: old})}); err != nil {
		t.Fatal(err)
	}
	user.Email = updated
	if _, err := f.api.AlterInbound(ctx, &handlercmd.AlterInboundRequest{Tag: f.tag, Operation: serial.ToTypedMessage(&handlercmd.AddUserOperation{User: user})}); err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(f.account(t, updated), user) {
		t.Fatal("applied account differs from requested identity")
	}
}

func TestUserRouteNativeHotRuleReplacement(t *testing.T) {
	f := newUserRouteSwitchFixture(t, "vless-mux")
	old := f.dial(t, f.subject, "AUTO")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	original, err := f.routing.ListRule(ctx, &routercmd.ListRuleRequest{})
	if err != nil {
		t.Fatal(err)
	}
	config := &router.Config{}
	for _, item := range original.Rules {
		rule := proto.Clone(item.Rule).(*router.RoutingRule)
		if rule.RuleTag == "policy-AUTO" {
			rule.TargetTag = &router.RoutingRule_Tag{Tag: "US__"}
		}
		config.Rule = append(config.Rule, rule)
	}
	if _, err := f.routing.AddRule(ctx, &routercmd.AddRuleRequest{Config: serial.ToTypedMessage(config)}); err != nil {
		t.Fatal(err)
	}
	current, err := f.routing.ListRule(ctx, &routercmd.ListRuleRequest{})
	if err != nil || current.RulesGeneration <= original.RulesGeneration {
		t.Fatalf("rule generation did not advance: %v %v", current, err)
	}
	f.dial(t, f.subject, "US__")
	if got, err := userRouteExchange(old); err != nil || got != "AUTO" {
		t.Fatalf("rule reload moved an existing flow: %q %v", got, err)
	}
	bad := proto.Clone(config).(*router.Config)
	bad.Rule[0].UserEmail = []string{"landing:conns.test;attr:mode=US"}
	if _, err := f.routing.AddRule(ctx, &routercmd.AddRuleRequest{Config: serial.ToTypedMessage(bad)}); err == nil {
		t.Fatal("invalid runtime rule accepted")
	}
	after, err := f.routing.ListRule(ctx, &routercmd.ListRuleRequest{})
	if err != nil || !proto.Equal(after, current) {
		t.Fatalf("failed update changed generation/compiled rules: %v %v", after, err)
	}
	f.dial(t, f.subject, "US__")
	if _, err := f.routing.RemoveRule(ctx, &routercmd.RemoveRuleRequest{RuleTag: "policy-AUTO"}); err != nil {
		t.Fatal(err)
	}
	f.dial(t, f.subject, "MISS")
	restore := &router.Config{}
	for _, item := range original.Rules {
		restore.Rule = append(restore.Rule, item.Rule)
	}
	if _, err := f.routing.AddRule(ctx, &routercmd.AddRuleRequest{Config: serial.ToTypedMessage(restore)}); err != nil {
		t.Fatal(err)
	}
	f.dial(t, f.subject, "AUTO")
}

func TestUserRouteDynamicSS2022UDP(t *testing.T) {
	f := newUserRouteSwitchFixture(t, "ss2022")
	conn, err := net.Dial("udp", fmt.Sprintf("127.0.0.1:%d", f.udp))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if got, err := userRouteExchange(conn); err != nil || got != "AUTO" {
		t.Fatalf("initial UDP route: %q %v", got, err)
	}
	old := "alice@conns.test"
	updated := "alice@conns.test;bypass=google;mode=us"
	f.replaceIdentity(t, old, updated)
	// SS2 revokes cached UDP sessions on removal; the same local socket and
	// credential must authenticate to the replacement identity on its next packet.
	if got, err := userRouteExchange(conn); err != nil || got != "US__" {
		t.Fatalf("UDP used old attributes or TCP-only bypass: %q %v", got, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	response, err := f.api.GetConnections(ctx, &handlercmd.GetConnectionsRequest{Tags: []string{f.tag}, UserRows: true, IncludeClosingUsers: true, Users: []string{old, updated}})
	if err != nil || len(response.GetInbounds()) != 1 || len(response.Inbounds[0].Users) != 1 || response.Inbounds[0].Users[0].User != updated || response.Inbounds[0].Users[0].Counts.UdpSessions != 1 {
		t.Fatalf("UDP runtime owner is not replacement identity: %v %v", response, err)
	}
}

func TestUserRouteDynamicRawDomainCounters(t *testing.T) {
	f := newUserRouteSwitchFixture(t, "ss2022")
	old := "alice@conns.test"
	updated := "alice@conns.test;mode=us"
	flow := f.dial(t, f.subject, "AUTO")
	f.replaceIdentity(t, old, updated)
	f.closeIdentity(t, old)
	flow.Close()
	f.dial(t, f.subject, "US__")
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	for {
		response, err := f.stats.GetDomainTrafficBuckets(ctx, &statscmd.GetDomainTrafficBucketsRequest{})
		if err != nil || !response.GetEnabled() {
			t.Fatalf("domain traffic unavailable: %v %v", response, err)
		}
		totals := map[string][2]uint64{}
		for _, bucket := range response.Buckets {
			for _, entry := range bucket.Entries {
				if entry.User == old || entry.User == updated {
					if entry.Domain != "google.route.test" {
						t.Fatalf("identity landing leaked into destination: %v", entry)
					}
					value := totals[entry.User]
					value[0] += entry.UplinkBytes
					value[1] += entry.DownlinkBytes
					totals[entry.User] = value
				}
			}
		}
		if totals[old] == [2]uint64{4, 4} && totals[updated] == [2]uint64{4, 4} {
			return
		}
		for user, total := range totals {
			if total[0] > 4 || total[1] > 4 {
				t.Fatalf("raw identity %s double-counted: %v", user, total)
			}
		}
		if ctx.Err() != nil {
			t.Fatalf("raw old/new domain totals did not settle: %v", totals)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestUserRouteDynamicAttributesNative(t *testing.T) {
	for _, kind := range []string{"ss2022", "vless", "vless-mux", "trojan", "hy2", "anytls"} {
		t.Run(kind, func(t *testing.T) {
			f := newUserRouteSwitchFixture(t, kind)
			plain := f.subject + "@conns.test"
			original := f.account(t, plain)
			oldEmail, oldMarker := plain, "AUTO"
			flow := f.dial(t, f.subject, oldMarker)
			control := f.dial(t, f.control, "AUTO")
			for _, step := range []struct{ suffix, marker string }{
				{"@conns.test;mode=us", "US__"},
				{"@conns.test;bypass=google;mode=us", "WIRE"},
				{"@other.test;bypass=google;mode=us", "BB__"},
				{"@conns.test;bypass=finance,google", "AUTO"},
				{"@conns.test", "AUTO"},
			} {
				newEmail := f.subject + step.suffix
				t.Logf("%s -> %s, expected backend %s", oldEmail, newEmail, step.marker)
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				bad := proto.Clone(original).(*protocol.User)
				bad.Email = f.subject + "@conns.test;mode=US"
				_, err := f.api.AlterInbound(ctx, &handlercmd.AlterInboundRequest{Tag: f.tag, Operation: serial.ToTypedMessage(&handlercmd.AddUserOperation{User: bad})})
				if status.Code(err) != codes.InvalidArgument || !proto.Equal(f.account(t, oldEmail).Account, original.Account) {
					t.Fatalf("invalid update changed current account: %v", err)
				}
				if _, err := f.api.AlterInbound(ctx, &handlercmd.AlterInboundRequest{Tag: f.tag, Operation: serial.ToTypedMessage(&handlercmd.RemoveUserOperation{Email: oldEmail})}); err != nil {
					t.Fatal(err)
				}
				updated := proto.Clone(original).(*protocol.User)
				updated.Email = newEmail
				if _, err := f.api.AlterInbound(ctx, &handlercmd.AlterInboundRequest{Tag: f.tag, Operation: serial.ToTypedMessage(&handlercmd.AddUserOperation{User: updated})}); err != nil {
					t.Fatal(err)
				}
				cancel()
				if !proto.Equal(f.account(t, newEmail), updated) {
					t.Fatal("runtime identity/credential differs from applied update")
				}
				got, err := userRouteExchange(flow)
				if f.removeCloses {
					if err == nil {
						t.Fatal("AnyTLS removal did not revoke existing carrier")
					}
				} else if err != nil || got != oldMarker {
					t.Fatalf("existing flow was silently rewritten: %q %v", got, err)
				}
				var cachedChild net.Conn
				if kind == "vless-mux" {
					// Adding an account does not rewrite the identity cached by an
					// authenticated carrier. A new child still uses the old attrs.
					cachedChild = f.dial(t, f.subject, oldMarker)
				}
				if kind == "hy2" {
					refused, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", f.doors[f.subject]), time.Second)
					if err != nil {
						t.Fatal(err)
					}
					_, err = userRouteExchange(refused)
					refused.Close()
					if err == nil {
						t.Fatal("Hy2 accepted a new stream with a removed cached identity")
					}
					if got, err := userRouteExchange(flow); err != nil || got != oldMarker {
						t.Fatalf("Hy2 child refusal interrupted existing stream: %q %v", got, err)
					}
				}
				f.closeIdentity(t, oldEmail)
				oldTraffic := f.traffic(t, oldEmail)
				var beforeHits int64
				for _, marker := range f.markers {
					beforeHits += marker.hits.Load()
				}
				if _, err := userRouteExchange(flow); err == nil {
					t.Fatal("old connection forwarded after same-instance retirement")
				}
				if cachedChild != nil {
					if _, err := userRouteExchange(cachedChild); err == nil {
						t.Fatal("old carrier child forwarded after retirement")
					}
					cachedChild.Close()
				}
				var afterHits int64
				for _, marker := range f.markers {
					afterHits += marker.hits.Load()
				}
				if afterHits != beforeHits {
					t.Fatal("backend accepted old payload after retirement")
				}
				flow.Close()
				flow = f.dial(t, f.subject, step.marker)
				for key, value := range f.traffic(t, oldEmail) {
					// Returning to a previous raw identity legitimately resumes that counter.
					if oldEmail != newEmail && value != oldTraffic[key] {
						t.Fatalf("new identity incremented old Stats %s: %d -> %d", key, oldTraffic[key], value)
					}
				}
				for key, value := range f.traffic(t, newEmail) {
					if value < 4 || !strings.Contains(key, newEmail) {
						t.Fatalf("new raw identity not accounted: %s=%d", key, value)
					}
				}
				if got, err := userRouteExchange(control); err != nil || got != "AUTO" {
					t.Fatalf("unrelated user interrupted by targeted change: %q %v", got, err)
				}
				oldEmail, oldMarker = newEmail, step.marker
			}
		})
	}
}
