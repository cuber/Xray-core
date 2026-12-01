package singmux_test

import (
	"context"
	"testing"
	"time"

	handler "github.com/xtls/xray-core/app/proxyman/command"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/proxy/shadowsocks_2022"
)

func TestUserRouteDynamicSingMux(t *testing.T) {
	for _, kind := range []string{"h2mux", "smux", "yamux"} {
		t.Run(kind, func(t *testing.T) {
			const old, updated = "Alice@home;mode=us", "Alice@home;mode=hk"
			f := newFixture(t, func(config map[string]any) {
				for _, raw := range config["inbounds"].([]any) {
					in := raw.(map[string]any)
					if in["tag"] == "ss-in" {
						for _, raw := range in["settings"].(map[string]any)["clients"].([]any) {
							client := raw.(map[string]any)
							if client["email"] == "loop" {
								client["email"] = old
							}
						}
					}
				}
				routing := config["routing"].(map[string]any)
				routing["rules"] = append([]any{
					map[string]any{"type": "field", "user": []string{"landing:home;attr:mode=us"}, "outboundTag": "a"},
					map[string]any{"type": "field", "user": []string{"landing:home;attr:mode=hk"}, "outboundTag": "b"},
				}, routing["rules"].([]any)...)
			})
			client := newLoopClient(t, f.loopPort, kind, false, 1)
			open, err := streamDialer(client)("user.test:80")
			if err != nil {
				t.Fatal(err)
			}
			defer open.Close()
			if marker, err := exchange(open, "old"); err != nil || marker != "A" {
				t.Fatalf("old typed route: %q %v", marker, err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			alter := func(op *serial.TypedMessage) {
				t.Helper()
				if _, err := f.api.AlterInbound(ctx, &handler.AlterInboundRequest{Tag: "ss-in", Operation: op}); err != nil {
					t.Fatal(err)
				}
			}
			before, err := f.api.GetConnections(ctx, &handler.GetConnectionsRequest{Tags: []string{"ss-in"}, Users: []string{old}, UserRows: true, IncludeClosingUsers: true})
			if err != nil || len(before.GetInbounds()) != 1 || len(before.Inbounds[0].Users) != 1 || !before.Inbounds[0].GetCloseState().GetAvailable() {
				t.Fatalf("old carrier unavailable: %v %v", before, err)
			}
			alter(serial.ToTypedMessage(&handler.RemoveUserOperation{Email: old}))
			alter(serial.ToTypedMessage(&handler.AddUserOperation{User: &protocol.User{
				Email: updated, Account: serial.ToTypedMessage(&shadowsocks_2022.Account{Key: userKeys["loop"]}),
			}}))
			refused, err := streamDialer(client)("user.test:80")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := exchange(refused, "removed"); err == nil {
				t.Fatal("old sing-mux carrier accepted new work with removed identity")
			}
			refused.Close()
			if err := echoAgain(open, "still-old"); err != nil {
				t.Fatal("new-stream refusal interrupted existing old stream:", err)
			}
			if _, err := f.api.CloseConnections(ctx, &handler.CloseConnectionsRequest{Tags: []string{"ss-in"}, Users: []string{old}}); err != nil {
				t.Fatal(err)
			}
			for {
				state, err := f.api.GetConnections(ctx, &handler.GetConnectionsRequest{Tags: []string{"ss-in"}, Users: []string{old}, UserRows: true, IncludeClosingUsers: true})
				if err != nil || len(state.GetInbounds()) != 1 || state.InstanceId != before.InstanceId || state.Inbounds[0].InboundInstanceId != before.Inbounds[0].InboundInstanceId {
					t.Fatalf("closing lost same-instance proof: %v %v", state, err)
				}
				row := state.Inbounds[0]
				if row.GetCloseState().GetAvailable() && len(row.Users) == 0 && len(row.CloseState.Users) == 0 {
					break
				}
				time.Sleep(time.Millisecond)
			}
			if err := echoAgain(open, "after-close"); err == nil {
				t.Fatal("old stream forwarded after closing confirmation")
			}
			client.Close()
			reconnected := newLoopClient(t, f.loopPort, kind, false, 1)
			fresh, err := streamDialer(reconnected)("user.test:80")
			if err != nil {
				t.Fatal(err)
			}
			defer fresh.Close()
			if marker, err := exchange(fresh, "new"); err != nil || marker != "B" {
				t.Fatalf("unchanged credential did not route by new attrs: %q %v", marker, err)
			}
			state, err := f.api.GetConnections(ctx, &handler.GetConnectionsRequest{Tags: []string{"ss-in"}, Users: []string{updated}, UserRows: true})
			if err != nil || len(state.GetInbounds()) != 1 || len(state.Inbounds[0].Users) != 1 || state.Inbounds[0].Users[0].User != updated {
				t.Fatalf("new carrier not bound to replacement identity: %v %v", state, err)
			}
		})
	}
}
