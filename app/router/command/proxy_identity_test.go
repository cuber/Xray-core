package command_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xtls/xray-core/app/router"
	"github.com/xtls/xray-core/app/router/command"
	appstats "github.com/xtls/xray-core/app/stats"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol/proxyidentity"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/routing"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const identityEmailCanary = "RawEmailControlPlaneCanary@example.test@landing;mode=us"

var identityKeyCanary = []byte("proxy-key-canary0123456789abcdef")

type identityRPCFixture struct {
	instance *core.Instance
	router   *router.Router
	client   command.RoutingServiceClient
	path     string
	backend  *net.UnixListener
}

func identityRPCContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func newIdentityRPCFixture(t *testing.T, enabled, registered bool) *identityRPCFixture {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	apiAddr := listener.Addr().String()
	listener.Close()
	dir := t.TempDir()
	// Darwin's sockaddr_un cannot hold testing.T's long generated directory.
	socketDir, err := os.MkdirTemp("/tmp", "core030-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(socketDir) })
	backend, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(socketDir, "backend.sock"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { backend.Close() })
	services := []string{"HandlerService"}
	if registered {
		services = append(services, "RoutingService")
	}
	marked := map[string]any{
		"type": "field", "ruleTag": "service:identity", "network": "tcp",
		"domain": []string{"full:identity.example.test"}, "outboundTag": "local-service",
	}
	if enabled {
		marked["proxyProtocol"] = map[string]any{"version": 2, "identity": map[string]any{"key": base64.StdEncoding.EncodeToString(identityKeyCanary)}}
	}
	raw, err := json.Marshal(map[string]any{
		"api": map[string]any{"tag": "api", "listen": apiAddr, "services": services},
		"outbounds": []any{
			map[string]any{"tag": "local-service", "protocol": "freedom", "settings": map[string]any{"redirect": "unix:" + backend.Addr().String()}},
			map[string]any{"tag": "direct", "protocol": "freedom"},
		},
		"routing": map[string]any{"rules": []any{
			marked,
			map[string]any{"type": "field", "ruleTag": "plain", "network": "tcp", "outboundTag": "direct"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := core.LoadConfig("json", file)
	file.Close()
	if err != nil {
		t.Fatal(err)
	}
	x, err := core.New(loaded)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { x.Close() })
	if err := x.Start(); err != nil {
		t.Fatal(err)
	}
	conn, err := grpc.NewClient(apiAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return &identityRPCFixture{
		instance: x, router: x.GetFeature(routing.RouterType()).(*router.Router),
		client: command.NewRoutingServiceClient(conn), path: path, backend: backend,
	}
}

func identityRouteContext() *command.RoutingContext {
	return &command.RoutingContext{Network: xnet.Network_TCP, TargetDomain: "identity.example.test", TargetPort: 443, InboundTag: "entry", User: identityEmailCanary}
}

func identitySelectedAction(t *testing.T, f *identityRPCFixture) *proxyidentity.Action {
	t.Helper()
	route, err := f.router.PickRoute(command.AsRoutingContext(identityRouteContext()))
	if err != nil {
		t.Fatal(err)
	}
	action := route.(interface{ GetProxyIdentityAction() *proxyidentity.Action }).GetProxyIdentityAction()
	if action == nil {
		t.Fatal("marked loaded rule has no action")
	}
	return action
}

func assertIdentitySecretsAbsent(t *testing.T, message proto.Message, extra ...string) {
	t.Helper()
	wire, err := proto.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := protojson.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	canaries := append([]string{string(identityKeyCanary), base64.StdEncoding.EncodeToString(identityKeyCanary)}, extra...)
	for _, canary := range canaries {
		if bytes.Contains(wire, []byte(canary)) || bytes.Contains(encoded, []byte(canary)) || strings.Contains(fmt.Sprint(message), canary) {
			t.Fatal("secret canary escaped runtime observation")
		}
	}
}

func TestProxyIdentityRPCStartedInstancesAndAvailability(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprintf("enabled-%t", enabled), func(t *testing.T) {
			f := newIdentityRPCFixture(t, enabled, true)
			ctx := identityRPCContext(t)
			info, err := f.client.GetProxyIdentityInfo(ctx, &command.GetProxyIdentityInfoRequest{})
			if err != nil {
				t.Fatal(err)
			}
			var wantTags []string
			if enabled {
				wantTags = []string{"service:identity"}
			}
			if info.InstanceId != f.instance.ControlInstanceID() || info.ProxyProtocolVersion != 2 || info.IdentityVersion != 1 || info.Algorithm != "AES-256-GCM" || info.Scope != "tcp-local-unix" || !slices.Equal(info.RuleTags, wantTags) || info.Emitted != 0 || info.Rejected != 0 || info.Encryptions != 0 {
				t.Fatalf("loaded capability mismatch: %v", info)
			}
			assertIdentitySecretsAbsent(t, info, identityEmailCanary)
			if err := os.Remove(f.path); err != nil {
				t.Fatal(err)
			}
			after, err := f.client.GetProxyIdentityInfo(ctx, &command.GetProxyIdentityInfoRequest{})
			if err != nil || !proto.Equal(info, after) {
				t.Fatalf("runtime observation depended on startup file: %v %v", after, err)
			}
			other := newIdentityRPCFixture(t, enabled, true)
			second, err := other.client.GetProxyIdentityInfo(ctx, &command.GetProxyIdentityInfoRequest{})
			if err != nil || second.InstanceId == info.InstanceId || second.InstanceId != other.instance.ControlInstanceID() {
				t.Fatalf("new Core did not have its own instance: %v %v", second, err)
			}
		})
	}
	f := newIdentityRPCFixture(t, false, false)
	if info, err := f.client.GetProxyIdentityInfo(identityRPCContext(t), &command.GetProxyIdentityInfoRequest{}); info != nil || status.Code(err) != codes.Unimplemented {
		t.Fatalf("unregistered service: %v %v", info, err)
	}
}

func TestProxyIdentityRPCTestRouteDoesNotSealOrDial(t *testing.T) {
	f := newIdentityRPCFixture(t, true, true)
	ctx := identityRPCContext(t)
	for _, selectors := range [][]string{nil, {"proxy_identity", "rule", "user"}, {"outbound", "user"}, {"user"}, {"proxy_identity", "rule"}, {"outbound"}} {
		result, err := f.client.TestRoute(ctx, &command.TestRouteRequest{RoutingContext: identityRouteContext(), FieldSelectors: selectors})
		if err != nil {
			t.Fatal(err)
		}
		wantUser := ""
		if len(selectors) == 0 || slices.Contains(selectors, "user") {
			wantUser = identityEmailCanary
		}
		if !result.Simulated || result.User != wantUser {
			t.Fatal("simulation changed provenance or legacy user selector semantics")
		}
		if len(selectors) == 0 || slices.Contains(selectors, "proxy_identity") {
			if action := result.ProxyIdentity; action == nil || !action.Enabled || action.IdentityVersion != 1 || action.ProxyProtocolVersion != 2 || result.RuleTag != "service:identity" {
				t.Fatalf("missing selected action: %v", result)
			}
			assertIdentitySecretsAbsent(t, result.ProxyIdentity, identityEmailCanary)
		}
		assertIdentitySecretsAbsent(t, result)
	}
	info, err := f.client.GetProxyIdentityInfo(ctx, &command.GetProxyIdentityInfoRequest{})
	if err != nil || info.Emitted != 0 || info.Rejected != 0 || info.Encryptions != 0 {
		t.Fatalf("TestRoute performed encryption: %v %v", info, err)
	}
	assertIdentitySecretsAbsent(t, info, identityEmailCanary)
	f.backend.SetDeadline(time.Now())
	if conn, err := f.backend.Accept(); err == nil {
		conn.Close()
		t.Fatal("TestRoute dialed the backend")
	} else if timeout, ok := err.(net.Error); !ok || !timeout.Timeout() {
		t.Fatal(err)
	}
	plain := identityRouteContext()
	plain.TargetDomain = "plain.example.test"
	result, err := f.client.TestRoute(ctx, &command.TestRouteRequest{RoutingContext: plain})
	if err != nil || result.ProxyIdentity != nil || result.RuleTag != "plain" || result.User != identityEmailCanary || !result.Simulated {
		t.Fatalf("unmarked route behavior changed: %v %v", result, err)
	}
}

func TestProxyIdentityRPCLoadedActionCountersAndRuleLifecycle(t *testing.T) {
	f := newIdentityRPCFixture(t, true, true)
	ctx := identityRPCContext(t)
	action := identitySelectedAction(t, f)
	claims := &proxyidentity.Claims{CoreInstanceId: f.instance.ControlInstanceID(), InboundInstanceId: "inbound-fixture", InboundTag: "entry", Email: identityEmailCanary, RuleTag: "service:identity", IssuedUnixNs: time.Now().UnixNano()}
	for range 3 {
		if _, err := action.SealRecord(claims); err != nil {
			t.Fatal(err)
		}
	}
	// Exercise the runtime counter projection independently of the writer. The
	// producer/partial-write acceptance belongs to the Freedom data-plane tests.
	action.Written()
	action.Written()
	action.Reject()
	info, err := f.client.GetProxyIdentityInfo(ctx, &command.GetProxyIdentityInfoRequest{})
	if err != nil || info.Emitted != 2 || info.Rejected != 1 || info.Encryptions != 3 {
		t.Fatalf("loaded counters: %v %v", info, err)
	}
	assertIdentitySecretsAbsent(t, info, identityEmailCanary)
	// Both the user matcher provider and public inspection APIs must be clones
	// of the already-redacted published rule, not pointers into startup secrets.
	checkRules := func(response *command.ListRuleResponse) {
		assertIdentitySecretsAbsent(t, response)
		for _, item := range response.Rules {
			if item.RuleTag == "service:identity" {
				if action := item.Rule.GetProxyProtocol(); action == nil || action.Version != 2 || action.Identity == nil || len(action.Identity.Key) != 0 {
					t.Fatal("rule action missing or key not redacted")
				}
				item.Rule.ProxyProtocol.Identity.Key = bytes.Clone(identityKeyCanary)
			}
		}
	}
	listed, err := f.client.ListRule(ctx, &command.ListRuleRequest{})
	if err != nil {
		t.Fatal(err)
	}
	checkRules(listed)
	direct, err := command.NewRoutingServer(f.router, nil).ListRule(ctx, &command.ListRuleRequest{})
	if err != nil {
		t.Fatal(err)
	}
	checkRules(direct)
	// Embedding only the stable interface deliberately selects ListRule's
	// fallback provider rather than the optional UserMatchers provider.
	wrapped := struct{ routing.Router }{f.router}
	fallback, err := command.NewRoutingServer(wrapped, nil).ListRule(ctx, &command.ListRuleRequest{})
	if err != nil {
		t.Fatal(err)
	}
	checkRules(fallback)
	for _, route := range f.router.ListRule() {
		if detailed, ok := route.(interface{ GetRule() *router.RoutingRule }); ok {
			rule := detailed.GetRule()
			assertIdentitySecretsAbsent(t, rule)
			if rule.GetProxyProtocol().GetIdentity() != nil {
				rule.ProxyProtocol.Identity.Key = bytes.Clone(identityKeyCanary)
			}
		}
	}
	for _, item := range f.router.UserMatchers().Rules {
		assertIdentitySecretsAbsent(t, item.Rule)
		if item.Rule.GetProxyProtocol().GetIdentity() != nil {
			item.Rule.ProxyProtocol.Identity.Key = bytes.Clone(identityKeyCanary)
		}
	}
	listed, err = f.client.ListRule(ctx, &command.ListRuleRequest{})
	if err != nil {
		t.Fatal(err)
	}
	checkRules(listed)
	info.RuleTags[0] = "mutated-response"
	after, err := f.client.GetProxyIdentityInfo(ctx, &command.GetProxyIdentityInfoRequest{})
	if err != nil || !slices.Equal(after.RuleTags, []string{"service:identity"}) {
		t.Fatal("response mutation changed runtime snapshot")
	}
	if _, err := f.client.RemoveRule(ctx, &command.RemoveRuleRequest{RuleTag: "service:identity"}); err != nil {
		t.Fatal(err)
	}
	empty, err := f.client.GetProxyIdentityInfo(ctx, &command.GetProxyIdentityInfoRequest{})
	if err != nil || len(empty.RuleTags) != 0 || empty.Emitted != 0 || empty.Rejected != 0 || empty.Encryptions != 0 || empty.InstanceId != f.instance.ControlInstanceID() {
		t.Fatalf("retired rule retained in loaded snapshot: %v %v", empty, err)
	}
}

func identityClientForServer(t *testing.T, service command.RoutingServiceServer) command.RoutingServiceClient {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	command.RegisterRoutingServiceServer(server, service)
	done := make(chan struct{})
	go func() { defer close(done); _ = server.Serve(lis) }()
	conn, err := grpc.NewClient(lis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		server.Stop()
		<-done
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(); server.Stop(); <-done })
	return command.NewRoutingServiceClient(conn)
}

func TestProxyIdentityRPCUnsupportedRouters(t *testing.T) {
	r := new(router.Router)
	if err := r.Init(context.Background(), &router.Config{}, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	for _, service := range []command.RoutingServiceServer{
		command.NewRoutingServer(struct{ routing.Router }{r}, nil),
		command.NewRoutingServer(r, nil),
		&command.UnimplementedRoutingServiceServer{},
	} {
		client := identityClientForServer(t, service)
		if info, err := client.GetProxyIdentityInfo(identityRPCContext(t), &command.GetProxyIdentityInfoRequest{}); info != nil || status.Code(err) != codes.Unimplemented {
			t.Fatalf("unsupported/no-instance/legacy implementation: %v %v", info, err)
		}
	}
}

func TestProxyIdentityRPCRoutingEventsSeparateSimulation(t *testing.T) {
	f := newIdentityRPCFixture(t, true, true)
	for _, tc := range []struct {
		name                 string
		selectors            []string
		wantUser, wantAction bool
	}{
		{"all", nil, true, true},
		{"user", []string{"user"}, true, false},
		{"user-and-action", []string{"user", "proxy_identity", "rule"}, true, true},
		{"without-user", []string{"proxy_identity", "rule"}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			channel := appstats.NewChannel(&appstats.ChannelConfig{BufferSize: 8, SubscriberLimit: 1, Blocking: true})
			if err := channel.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { channel.Close() })
			client := identityClientForServer(t, command.NewRoutingServer(f.router, channel))
			ctx := identityRPCContext(t)
			stream, err := client.SubscribeRoutingStats(ctx, &command.SubscribeRoutingStatsRequest{FieldSelectors: tc.selectors})
			if err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(5 * time.Second)
			for len(channel.Subscribers()) == 0 {
				if time.Now().After(deadline) {
					t.Fatal("routing stream did not subscribe")
				}
				time.Sleep(time.Millisecond)
			}
			selected, err := client.TestRoute(ctx, &command.TestRouteRequest{RoutingContext: identityRouteContext(), FieldSelectors: tc.selectors, PublishResult: true})
			if err != nil {
				t.Fatal(err)
			}
			wantUser := ""
			if tc.wantUser {
				wantUser = identityEmailCanary
			}
			published, err := stream.Recv()
			if err != nil || !published.Simulated || !proto.Equal(selected, published) || published.User != wantUser {
				t.Fatalf("published simulation lost provenance or selector semantics: %v %v", published, err)
			}
			assertIdentitySecretsAbsent(t, published)
			route, err := f.router.PickRoute(command.AsRoutingContext(identityRouteContext()))
			if err != nil {
				t.Fatal(err)
			}
			channel.Publish(ctx, route)
			real, err := stream.Recv()
			if err != nil || real.Simulated || real.User != wantUser || (real.ProxyIdentity != nil) != tc.wantAction {
				t.Fatalf("dispatch event changed provenance or selector semantics: %v %v", real, err)
			}
			assertIdentitySecretsAbsent(t, real)
			if tc.wantAction {
				if !real.ProxyIdentity.Enabled {
					t.Fatal("selected action was not enabled")
				}
				assertIdentitySecretsAbsent(t, published.ProxyIdentity, identityEmailCanary)
				assertIdentitySecretsAbsent(t, real.ProxyIdentity, identityEmailCanary)
			}
			projected := command.AsProtobufMessage(nil)(command.AsRoutingRoute(published))
			if !proto.Equal(projected, published) {
				t.Fatal("serialized routing-event projection lost provenance/action")
			}
		})
	}
}

func TestProxyIdentityRPCConcurrentLoadedRuleSnapshots(t *testing.T) {
	f := newIdentityRPCFixture(t, true, true)
	ctx := identityRPCContext(t)
	var wg sync.WaitGroup
	for worker := range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 20 {
				if worker == 0 {
					tag := fmt.Sprintf("plain-%d", i)
					rule := &router.RoutingRule{RuleTag: tag, Networks: []xnet.Network{xnet.Network_TCP}, TargetTag: &router.RoutingRule_Tag{Tag: "direct"}}
					if _, err := f.client.AddRule(ctx, &command.AddRuleRequest{Config: serial.ToTypedMessage(&router.Config{Rule: []*router.RoutingRule{rule}}), ShouldAppend: true}); err != nil {
						t.Error(err)
						return
					}
					if _, err := f.client.RemoveRule(ctx, &command.RemoveRuleRequest{RuleTag: tag}); err != nil {
						t.Error(err)
						return
					}
				} else {
					info, err := f.client.GetProxyIdentityInfo(ctx, &command.GetProxyIdentityInfoRequest{})
					if err != nil || !slices.Equal(info.RuleTags, []string{"service:identity"}) || info.InstanceId != f.instance.ControlInstanceID() {
						t.Errorf("mixed snapshot: %v %v", info, err)
						return
					}
				}
			}
		}()
	}
	wg.Wait()
}
