package command_test

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	handlercmd "github.com/xtls/xray-core/app/proxyman/command"
	routercmd "github.com/xtls/xray-core/app/router/command"
	"github.com/xtls/xray-core/core"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

// The old executable is an explicit, operator-supplied control. No downloaded
// release or repository path is silently substituted by the public test.
func TestUserRouteOlderCoreReconnect(t *testing.T) {
	old := os.Getenv("XRAY_USERROUTE_OLD_CORE")
	if old == "" {
		t.Skip("set XRAY_USERROUTE_OLD_CORE to the frozen pre-feature executable")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	endpoint := listener.Addr().String()
	listener.Close()
	config, err := json.Marshal(map[string]any{
		"api":       map[string]any{"tag": "api", "listen": endpoint, "services": []string{"HandlerService", "RoutingService"}},
		"outbounds": []any{map[string]any{"tag": "block", "protocol": "blackhole"}},
		"routing": map[string]any{"domainStrategy": "AsIs", "rules": []any{
			map[string]any{"type": "field", "network": "tcp,udp", "outboundTag": "block"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "compat.json")
	if err := os.WriteFile(path, config, 0o600); err != nil {
		t.Fatal(err)
	}
	log, err := os.Create(filepath.Join(dir, "old.log"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { log.Close() })
	process := exec.Command(old, "run", "-config", path)
	process.Stdout, process.Stderr = log, log
	if err := process.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- process.Wait() }()
	stopped := false
	stopOld := func() {
		if stopped {
			return
		}
		stopped = true
		process.Process.Signal(os.Interrupt)
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("old control did not stop cleanly: %v", err)
			}
		case <-time.After(5 * time.Second):
			process.Process.Kill()
			<-done
			t.Error("old control required forced cleanup")
		}
	}
	t.Cleanup(stopOld)
	conn, err := grpc.NewClient(endpoint, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	routing := routercmd.NewRoutingServiceClient(conn)
	deadline := time.Now().Add(5 * time.Second)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_, err = routing.GetUserMatcherInfo(ctx, &routercmd.GetUserMatcherInfoRequest{})
		cancel()
		if status.Code(err) == codes.Unimplemented {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("old control did not expose an unavailable capability: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	previous, err := handlercmd.NewHandlerServiceClient(conn).GetConnections(ctx, &handlercmd.GetConnectionsRequest{UserRows: true, IncludeClosingUsers: true})
	cancel()
	if err != nil || previous.InstanceId != "" {
		t.Fatalf("old control unexpectedly advertises instance-aware revocation: %v %v", previous, err)
	}
	stopOld()
	current, err := core.StartInstance("json", config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { current.Close() })
	// Keep the original gRPC client. A restarted endpoint must be re-negotiated,
	// not treated as the same capability/instance from its unchanged address.
	conn.ResetConnectBackoff()
	ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	info, err := routing.GetUserMatcherInfo(ctx, &routercmd.GetUserMatcherInfoRequest{}, grpc.WaitForReady(true))
	if err != nil || info.GetGrammarVersion() != 1 || info.GetInstanceId() == "" {
		t.Fatalf("same-channel capability did not refresh: %v %v", info, err)
	}
	snapshot, err := handlercmd.NewHandlerServiceClient(conn).GetConnections(ctx, &handlercmd.GetConnectionsRequest{UserRows: true, IncludeClosingUsers: true})
	if err != nil || snapshot.InstanceId == "" || snapshot.InstanceId == previous.InstanceId || snapshot.InstanceId != info.InstanceId {
		t.Fatalf("same-channel snapshot did not refresh: %v %v", snapshot, err)
	}
}
