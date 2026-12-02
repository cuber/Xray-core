package command_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xtls/xray-core/app/observatory/command"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/outbound"
	"github.com/xtls/xray-core/proxy/freedom"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

func TestGetProbeConfigRPC(t *testing.T) {
	f := newTrackFixture(t, true)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	response, err := f.observatory.GetProbeConfig(ctx, &command.GetProbeConfigRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if response.InstanceId == "" || response.SnapshotUnixMs <= 0 || !response.GetConfig().GetAvailable() || len(response.Config.Groups) != 1 {
		t.Fatalf("missing runtime identity/config: %v", response)
	}
	g := response.Config.Groups[0]
	if len(g.Subjects) != 2 || g.TimeoutMs != 1000 || g.HttpMethod != "HEAD" || g.KeepAlive || g.Http2 {
		t.Fatalf("incorrect loaded policy: %v", g)
	}
	second, err := f.observatory.GetProbeConfig(ctx, &command.GetProbeConfigRequest{})
	if err != nil || second.InstanceId != response.InstanceId {
		t.Fatalf("unstable process identity: %v %v", second, err)
	}
}

type probeConfigFixture struct {
	instance *core.Instance
	conn     *grpc.ClientConn
	client   command.ObservatoryServiceClient
	path     string
}

func startProbeConfigCore(t *testing.T, config map[string]any, registered bool) *probeConfigFixture {
	t.Helper()
	apiPort := unusedPort(t)
	services := []string{"HandlerService"}
	if registered {
		services = append(services, "ObservatoryService")
	}
	config["api"] = map[string]any{"tag": "api", "listen": fmt.Sprintf("127.0.0.1:%d", apiPort), "services": services}
	if config["outbounds"] == nil {
		config["outbounds"] = []any{map[string]any{"tag": "direct", "protocol": "freedom"}}
	}
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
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
	conn, err := grpc.NewClient(fmt.Sprintf("127.0.0.1:%d", apiPort), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return &probeConfigFixture{instance: x, conn: conn, client: command.NewObservatoryServiceClient(conn), path: path}
}

func (f *probeConfigFixture) snapshot(t *testing.T) *command.GetProbeConfigResponse {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	value, err := f.client.GetProbeConfig(ctx, &command.GetProbeConfigRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if value.InstanceId != f.instance.ControlInstanceID() || value.SnapshotUnixMs <= 0 || value.Config == nil {
		t.Fatalf("missing shared runtime identity or config presence: %v", value)
	}
	return value
}

func TestGetProbeConfigRPCAvailability(t *testing.T) {
	for _, tc := range []struct {
		name, section string
		settings      any
		registered    bool
		available     bool
		kind, reason  string
		groups        int
	}{
		{"disabled-burst", "burstObservatory", map[string]any{"pingConfig": map[string]any{}}, true, true, "burst", "", 0},
		{"default-burst", "burstObservatory", map[string]any{"subjectSelector": []string{"no-match-"}, "pingConfig": map[string]any{"timeout": "0s", "interval": "0s", "sampling": 0}}, true, true, "burst", "", 1},
		{"empty-policy", "burstObservatory", map[string]any{"subjectSelector": []string{"no-match-"}, "pingConfig": map[string]any{}}, true, true, "burst", "", 1},
		{"legacy-unavailable", "observatory", map[string]any{}, true, false, "legacy", "legacy_observer_not_supported", 0},
		{"unregistered", "burstObservatory", map[string]any{"pingConfig": map[string]any{}}, false, false, "", "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := startProbeConfigCore(t, map[string]any{tc.section: tc.settings}, tc.registered)
			if !tc.registered {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if value, err := f.client.GetProbeConfig(ctx, &command.GetProbeConfigRequest{}); status.Code(err) != codes.Unimplemented || value != nil {
					t.Fatalf("unregistered service = %v, %v", value, err)
				}
				return
			}
			value := f.snapshot(t).Config
			if value.Available != tc.available || value.Kind != tc.kind || value.UnavailableReason != tc.reason || value.Generation != nil || len(value.Groups) != tc.groups {
				t.Fatalf("availability = %v", value)
			}
			if tc.groups == 1 {
				g := value.Groups[0]
				method := "HEAD"
				if !g.SubjectsAvailable || len(g.Subjects) != 0 || g.Destination != "https://connectivitycheck.gstatic.com/generate_204" || g.HttpMethod != method || g.TimeoutMs != 5000 || g.IntervalMs != 60000 || g.KeepAlive || g.Http2 || g.Retry == nil || g.Retry.MaxRetries != 0 || g.Retry.InitialBackoffMs != 100 || g.Retry.MaxBackoffMs != 400 {
					t.Fatalf("effective default = %v", g)
				}
			}
		})
	}
}

func TestGetProbeConfigRPCRuntimeAndDiskIndependence(t *testing.T) {
	var requests atomic.Int32
	var rawDestinationUsed atomic.Bool
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		user, password, ok := r.BasicAuth()
		if ok && user == "user" && password == "credential" && r.URL.Query().Get("token") == "credential" {
			rawDestinationUsed.Store(true)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(endpoint.Close)
	rawURL := strings.Replace(endpoint.URL, "://", "://user:credential@", 1) + "/base?token=credential&status_only=1#credential"
	config := map[string]any{
		"outbounds": []any{
			map[string]any{"tag": "probe-a", "protocol": "freedom"},
			map[string]any{"tag": "other-a", "protocol": "freedom"},
			map[string]any{"tag": "follower-a", "protocol": "freedom"},
			map[string]any{"tag": "transport", "protocol": "freedom"},
		},
		"burstObservatory": map[string]any{
			"pingGroups": []any{
				map[string]any{"subjectSelector": []string{"probe-", "probe-special"}, "pingConfig": map[string]any{
					"destination": rawURL, "probeOutboundTag": "transport", "httpMethod": "GET", "timeout": "750ms", "interval": "1h", "sampling": 3,
					"keepAlive": true, "http2": true, "failureThreshold": 2, "retry": map[string]any{"maxRetries": 2, "initialBackoff": "2ms", "maxBackoff": "5ms"},
					"destinationsByPrefix": map[string]string{"probe-special": endpoint.URL + "/special?token=credential"},
				}},
				map[string]any{"subjectSelector": []string{"other-"}, "pingConfig": map[string]any{"destination": endpoint.URL + "/other", "interval": "1h"}},
			},
			"track": []any{map[string]any{"probe": "probe-a", "outbounds": []string{"follower-a"}}},
		},
	}
	f := startProbeConfigCore(t, config, true)
	before := f.snapshot(t)
	if !before.Config.Available || len(before.Config.Groups) != 2 || before.Config.Generation != nil || strings.Contains(before.String(), "credential") {
		t.Fatalf("loaded sanitized policy = %v", before)
	}
	g := before.Config.Groups[0]
	if g.GroupIndex != 0 || !slices.Equal(g.Subjects, []string{"probe-a"}) || !slices.Equal(g.Selectors, []string{"probe-", "probe-special"}) || g.ProbeOutboundTag != "transport" || !g.SubjectsAvailable || g.TimeoutMs != 750 || g.IntervalMs != 3600000 || g.SamplingCount != 3 || !g.KeepAlive || !g.Http2 || g.FailureThreshold != 2 || g.Retry.MaxRetries != 2 || g.Retry.InitialBackoffMs != 2 || g.Retry.MaxBackoffMs != 5 || g.EffectiveDestinations["probe-a"] != g.Destination {
		t.Fatalf("loaded group = %v", g)
	}
	if before.Config.Groups[1].GroupIndex != 1 || !slices.Equal(before.Config.Groups[1].Subjects, []string{"other-a"}) {
		t.Fatalf("loaded second group = %v", before.Config.Groups[1])
	}
	for _, remove := range []bool{false, true} {
		if remove {
			if err := os.Remove(f.path); err != nil {
				t.Fatal(err)
			}
		} else if err := os.WriteFile(f.path, []byte("not a valid configuration"), 0o600); err != nil {
			t.Fatal(err)
		}
		after := f.snapshot(t)
		if !proto.Equal(after.Config, before.Config) || after.InstanceId != before.InstanceId || after.SnapshotUnixMs < before.SnapshotUnixMs {
			t.Fatal("RPC reread disk configuration or changed process identity")
		}
	}
	// Current membership follows the real runtime manager, not the original config file.
	if err := core.AddOutboundHandler(f.instance, &core.OutboundHandlerConfig{Tag: "probe-special-new", ProxySettings: serial.ToTypedMessage(&freedom.Config{})}); err != nil {
		t.Fatal(err)
	}
	afterAdd := f.snapshot(t)
	if !slices.Equal(afterAdd.Config.Groups[0].Subjects, []string{"probe-a", "probe-special-new"}) || !strings.Contains(afterAdd.Config.Groups[0].EffectiveDestinations["probe-special-new"], "/special?") {
		t.Fatalf("runtime addition = %v", afterAdd)
	}
	manager := f.instance.GetFeature(outbound.ManagerType()).(outbound.Manager)
	if err := manager.RemoveHandler(context.Background(), "probe-special-new"); err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(f.snapshot(t).Config, before.Config) {
		t.Fatal("runtime removal was not reflected")
	}
	// Old RPC paths and messages remain usable while probing and new reads run.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 30 {
				value, err := f.client.GetProbeConfig(ctx, &command.GetProbeConfigRequest{})
				if err != nil || !proto.Equal(value.GetConfig(), before.Config) {
					t.Errorf("concurrent snapshot = %v, %v", value, err)
				}
			}
		})
	}
	wg.Go(func() {
		for range 20 {
			force := &command.SetForceDownResponse{}
			if err := f.conn.Invoke(ctx, "/xray.core.app.observatory.command.ObservatoryService/SetForceDown", &command.SetForceDownRequest{Entries: []*command.ForceDownEntry{{OutboundTag: "probe-a", Reason: "test"}}}, force); err != nil || len(force.Entries) != 1 {
				t.Errorf("old SetForceDown = %v, %v", force, err)
			}
			if err := f.conn.Invoke(ctx, "/xray.core.app.observatory.command.ObservatoryService/GetForceDown", &command.GetForceDownRequest{}, &command.GetForceDownResponse{}); err != nil {
				t.Error(err)
			}
			track := &command.GetTrackResponse{}
			if err := f.conn.Invoke(ctx, "/xray.core.app.observatory.command.ObservatoryService/GetTrack", &command.GetTrackRequest{}, track); err != nil || len(track.Groups) != 1 || track.Groups[0].Probe != "probe-a" || !slices.Equal(track.Groups[0].Outbounds, []string{"follower-a"}) {
				t.Errorf("old GetTrack = %v, %v", track, err)
			}
			if err := f.conn.Invoke(ctx, "/xray.core.app.observatory.command.ObservatoryService/GetOutboundStatus", &command.GetOutboundStatusRequest{}, &command.GetOutboundStatusResponse{}); err != nil {
				t.Error(err)
			}
		}
	})
	wg.Wait()
	eventually(t, "the actual unsanitized local probe", 5*time.Second, func() bool { return requests.Load() > 0 && rawDestinationUsed.Load() })
	// A second instance must not reuse the process identity, even for the same policy.
	second := startProbeConfigCore(t, config, true)
	if got := second.snapshot(t).InstanceId; got == before.InstanceId {
		t.Fatal("new instance reused previous process identity")
	}
}

func TestGetProbeConfigRPCOlderServer(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	old := command.ObservatoryService_ServiceDesc
	old.Methods = slices.DeleteFunc(slices.Clone(old.Methods), func(method grpc.MethodDesc) bool { return method.MethodName == "GetProbeConfig" })
	server.RegisterService(&old, command.UnimplementedObservatoryServiceServer{})
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	t.Cleanup(func() {
		server.Stop()
		listener.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	conn, err := grpc.NewClient(listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	value, err := command.NewObservatoryServiceClient(conn).GetProbeConfig(ctx, &command.GetProbeConfigRequest{})
	if status.Code(err) != codes.Unimplemented || value != nil {
		t.Fatalf("old server returned a fabricated snapshot: %v, %v", value, err)
	}
}

func TestGetProbeConfigRPCRequiresObserver(t *testing.T) {
	x, err := core.StartInstance("json", []byte(`{"api":{"tag":"api","services":["ObservatoryService"]},"outbounds":[{"protocol":"freedom","tag":"direct"}]}`))
	if x != nil {
		x.Close()
	}
	if err == nil || !strings.Contains(err.Error(), "dependencies") {
		t.Fatalf("service without its observer dependency = %v", err)
	}
}
