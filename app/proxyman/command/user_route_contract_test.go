package command_test

import (
	"context"
	"strings"
	"testing"
	"time"

	handlercmd "github.com/xtls/xray-core/app/proxyman/command"
	routercmd "github.com/xtls/xray-core/app/router/command"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/proxy/shadowsocks_2022"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestUserRouteNativeBoundIdentityAndRevocation(t *testing.T) {
	const suffix = ";bypass=google;mode=us"
	f := startConnFixtureWith(t, func(config map[string]any) {
		config["api"].(map[string]any)["services"] = []string{"HandlerService", "RoutingService"}
		for _, entry := range config["inbounds"].([]any) {
			in := entry.(map[string]any)
			clients, _ := in["settings"].(map[string]any)["clients"].([]any)
			for _, raw := range clients {
				client := raw.(map[string]any)
				email, _ := client["email"].(string)
				if strings.HasPrefix(email, "alice@") || strings.HasPrefix(email, "carol@") || strings.HasPrefix(email, "dave@") || strings.HasPrefix(email, "erin@") {
					client["email"] = email + suffix
				}
			}
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for _, name := range []string{"alice", "carol", "dave", "erin"} {
		conn := f.hold(t, name)
		email := name + "@conns.test" + suffix
		var tag string
		switch name {
		case "alice":
			tag = "ss-in"
		case "carol":
			tag = "vless-in"
		case "dave":
			tag = "trojan-in"
		case "erin":
			tag = "hy2-in"
		}
		report, err := f.api.GetConnections(ctx, &handlercmd.GetConnectionsRequest{Tags: []string{tag}, Users: []string{email}, UserRows: true, IncludeClosingUsers: true})
		if err != nil {
			t.Fatal(err)
		}
		row := report.Inbounds[0]
		info, err := f.routing.GetUserMatcherInfo(ctx, &routercmd.GetUserMatcherInfoRequest{})
		if err != nil || info.InstanceId != report.InstanceId {
			t.Fatalf("Routing/Handler instance mismatch: %v %v", info, err)
		}
		if len(report.InstanceId) != 32 || len(row.InboundInstanceId) != 32 || !row.GetCloseState().GetAvailable() || len(row.Users) != 1 {
			t.Fatalf("unavailable bound state: %v", report)
		}
		identity := row.Users[0].RouteIdentity
		if identity.GetStatus() != protocol.UserRouteIdentityStatus_VALID || identity.Principal != name || identity.Landing != "conns.test" || len(identity.Attributes) != 2 {
			t.Fatalf("bound identity: %v", identity)
		}
		closed, err := f.api.CloseConnections(ctx, &handlercmd.CloseConnectionsRequest{Tags: []string{tag}, Users: []string{email}, Reason: "spec028 native test"})
		if err != nil || closed.InstanceId != report.InstanceId || closed.Inbounds[0].InboundInstanceId != row.InboundInstanceId {
			t.Fatalf("close instance: %v %v", closed, err)
		}
		deadline := time.Now().Add(2 * time.Second)
		for {
			after, err := f.api.GetConnections(ctx, &handlercmd.GetConnectionsRequest{Tags: []string{tag}, Users: []string{email}, UserRows: true, IncludeClosingUsers: true})
			if err != nil {
				t.Fatal(err)
			}
			in := after.Inbounds[0]
			if in.GetCloseState().GetAvailable() && len(in.Users) == 0 && len(in.CloseState.Users) == 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("owned work did not retire: %v", after)
			}
			time.Sleep(time.Millisecond)
		}
		if err := echoOnce(conn); err == nil {
			t.Fatalf("%s forwarded after zero-live/zero-closing proof", name)
		}
	}
}

func TestUserRouteAPIAdmissionBeforeMutation(t *testing.T) {
	f := startConnFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	bad := &protocol.User{Email: "alice@landing;mode=US", Account: serial.ToTypedMessage(&shadowsocks_2022.Account{Key: "ZmVkY2JhOTg3NjU0MzIxMA=="})}
	_, err := f.api.AlterInbound(ctx, &handlercmd.AlterInboundRequest{Tag: "ss-in", Operation: serial.ToTypedMessage(&handlercmd.AddUserOperation{User: bad})})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("bad admission: %v", err)
	}
	users, err := f.api.GetInboundUsers(ctx, &handlercmd.GetInboundUserRequest{Tag: "ss-in"})
	if err != nil || len(users.Users) != 2 {
		t.Fatalf("bad admission mutated users: %v %v", users, err)
	}
	for _, request := range []*handlercmd.GetConnectionsRequest{
		{IncludeClosingUsers: true},
		{IncludeClosingUsers: true, UserRows: true, Users: []string{""}},
	} {
		if _, err := f.api.GetConnections(ctx, request); status.Code(err) != codes.InvalidArgument {
			t.Fatalf("invalid closing opt-in: %v", err)
		}
	}
}

func TestUserRouteInboundReplacementChangesInstance(t *testing.T) {
	f := startConnFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	before, err := f.api.GetConnections(ctx, &handlercmd.GetConnectionsRequest{Tags: []string{"ss-in"}, UserRows: true, IncludeClosingUsers: true})
	if err != nil {
		t.Fatal(err)
	}
	list, err := f.api.ListInbounds(ctx, &handlercmd.ListInboundsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, config := range list.Inbounds {
		if config.Tag != "ss-in" {
			continue
		}
		if _, err := f.api.RemoveInbound(ctx, &handlercmd.RemoveInboundRequest{Tag: config.Tag}); err != nil {
			t.Fatal(err)
		}
		if _, err := f.api.AddInbound(ctx, &handlercmd.AddInboundRequest{Inbound: config}); err != nil {
			t.Fatal(err)
		}
	}
	after, err := f.api.GetConnections(ctx, &handlercmd.GetConnectionsRequest{Tags: []string{"ss-in"}, UserRows: true, IncludeClosingUsers: true})
	if err != nil || after.InstanceId != before.InstanceId || after.Inbounds[0].InboundInstanceId == before.Inbounds[0].InboundInstanceId {
		t.Fatalf("replacement identity: %v %v", after, err)
	}
	second := startConnFixture(t)
	other, err := second.api.GetConnections(ctx, &handlercmd.GetConnectionsRequest{})
	if err != nil || other.InstanceId == before.InstanceId {
		t.Fatalf("second Core reused identity: %v %v", other, err)
	}
}
