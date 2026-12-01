package command_test

import (
	"context"
	"fmt"
	"net"
	"testing"
	"time"

	handlercmd "github.com/xtls/xray-core/app/proxyman/command"
	"github.com/xtls/xray-core/common/serial"
)

// This exercises protocol-triggered retirement, without an explicit close RPC.
// Delayed closer publication is tested independently in the inbound package.
func TestUserRouteAutomaticRemovalVisibility(t *testing.T) {
	for _, kind := range []string{"anytls", "ss2022"} {
		t.Run(kind, func(t *testing.T) {
			f := newUserRouteSwitchFixture(t, kind, func(config map[string]any) {
				if kind == "ss2022" {
					for _, raw := range config["inbounds"].([]any) {
						in := raw.(map[string]any)
						if in["tag"] == "door-bob" {
							in["settings"].(map[string]any)["network"] = "tcp,udp"
						}
					}
				}
			})
			old := f.subject + "@conns.test"
			control := f.dial(t, f.control, "AUTO")
			var flow net.Conn
			if kind == "anytls" {
				flow = f.dial(t, f.subject, "AUTO")
			} else {
				var err error
				flow, err = net.Dial("udp", fmt.Sprintf("127.0.0.1:%d", f.udp))
				if err != nil {
					t.Fatal(err)
				}
				if got, err := userRouteExchange(flow); err != nil || got != "AUTO" {
					t.Fatalf("positive UDP exchange: %q %v", got, err)
				}
			}
			defer flow.Close()
			var controlUDP net.Conn
			if kind == "ss2022" {
				var err error
				controlUDP, err = net.Dial("udp", fmt.Sprintf("127.0.0.1:%d", f.doors[f.control]))
				if err != nil {
					t.Fatal(err)
				}
				defer controlUDP.Close()
				if got, err := userRouteExchange(controlUDP); err != nil || got != "AUTO" {
					t.Fatalf("positive unrelated UDP: %q %v", got, err)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			request := &handlercmd.GetConnectionsRequest{Tags: []string{f.tag}, Users: []string{old}, UserRows: true, IncludeClosingUsers: true}
			before, err := f.api.GetConnections(ctx, request)
			if err != nil || len(before.GetInbounds()) != 1 {
				t.Fatalf("positive snapshot: %v %v", before, err)
			}
			row := before.Inbounds[0]
			if before.InstanceId == "" || row.InboundInstanceId == "" || !row.GetCloseState().GetAvailable() ||
				row.GetTruncated() || row.GetCloseState().GetTruncated() || len(row.Users) != 1 || row.Users[0].User != old {
				t.Fatalf("positive per-user owner not visible: %v", before)
			}
			counts := row.Users[0].Counts
			if kind == "ss2022" && counts.GetUdpSessions() == 0 || kind == "anytls" && counts.GetTcp() == 0 {
				t.Fatalf("missing real protocol ownership: %v", counts)
			}
			if _, err := f.api.AlterInbound(ctx, &handlercmd.AlterInboundRequest{Tag: f.tag, Operation: serial.ToTypedMessage(&handlercmd.RemoveUserOperation{Email: old})}); err != nil {
				t.Fatal(err)
			}
			for {
				after, err := f.api.GetConnections(ctx, request)
				if err != nil || after.InstanceId != before.InstanceId || len(after.Inbounds) != 1 || after.Inbounds[0].InboundInstanceId != row.InboundInstanceId {
					t.Fatalf("automatic retirement lost instance: %v %v", after, err)
				}
				state := after.Inbounds[0]
				if state.GetCloseState().GetAvailable() && !state.GetTruncated() && !state.GetCloseState().GetTruncated() && len(state.Users) == 0 && len(state.CloseState.Users) == 0 {
					break
				}
				if ctx.Err() != nil {
					t.Fatalf("automatic retirement did not finish: %v", after)
				}
				time.Sleep(time.Millisecond)
			}
			var hits int64
			for _, marker := range f.markers {
				hits += marker.hits.Load()
			}
			_, retiredErr := userRouteExchange(flow)
			if retiredErr == nil {
				t.Fatal("removed protocol account still forwards")
			}
			if kind == "anytls" {
				if e, ok := retiredErr.(net.Error); ok && e.Timeout() {
					t.Fatalf("timeout is not terminal TCP retirement evidence: %v", retiredErr)
				}
			}
			for _, marker := range f.markers {
				hits -= marker.hits.Load()
			}
			if hits != 0 {
				t.Fatal("backend accepted a removed identity after available zero")
			}
			if got, err := userRouteExchange(control); err != nil || got != "AUTO" {
				t.Fatalf("unrelated original connection changed: %q %v", got, err)
			}
			if controlUDP != nil {
				if got, err := userRouteExchange(controlUDP); err != nil || got != "AUTO" {
					t.Fatalf("unrelated original UDP session changed: %q %v", got, err)
				}
			}
			users, err := f.api.GetInboundUsers(ctx, &handlercmd.GetInboundUserRequest{Tag: f.tag})
			if err != nil || len(users.GetUsers()) == 0 {
				t.Fatalf("remaining account inventory unavailable: %v %v", users, err)
			}
			for _, user := range users.Users {
				if user.GetEmail() == old {
					t.Fatalf("removed account still published: %v", users)
				}
			}
		})
	}
}
