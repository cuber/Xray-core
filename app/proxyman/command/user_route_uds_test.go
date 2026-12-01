package command_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	stdnet "net"
	"os"
	"path/filepath"
	"testing"
	"time"

	handlercmd "github.com/xtls/xray-core/app/proxyman/command"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/proxy/vless"
	"github.com/xtls/xray-core/proxy/vless/encoding"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func TestUserRouteNativeTCPAndUDS(t *testing.T) {
	for _, network := range []string{"tcp", "unix"} {
		t.Run(network, func(t *testing.T) {
			echo, err := stdnet.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer echo.Close()
			go func() {
				for {
					c, err := echo.Accept()
					if err != nil {
						return
					}
					go func() { defer c.Close(); io.Copy(c, c) }()
				}
			}()
			port, apiPort := quicStatsPort(t), quicStatsPort(t)
			address := fmt.Sprintf("127.0.0.1:%d", port)
			const id = "11111111-2222-4333-8444-555555555555"
			const email = "Alice@home;mode=us"
			in := map[string]any{"tag": "entry", "protocol": "vless", "listen": "127.0.0.1", "port": port, "settings": map[string]any{"decryption": "none", "clients": []any{map[string]any{"id": id, "email": email}}}}
			if network == "unix" {
				dir, err := os.MkdirTemp("", "userroute-")
				if err != nil {
					t.Fatal(err)
				}
				defer os.RemoveAll(dir)
				address = filepath.Join(dir, "in.sock")
				in["listen"] = address
				delete(in, "port")
			}
			raw, err := json.Marshal(map[string]any{
				"log":       map[string]any{"loglevel": "none", "access": "none"},
				"api":       map[string]any{"tag": "api", "listen": fmt.Sprintf("127.0.0.1:%d", apiPort), "services": []string{"HandlerService"}},
				"inbounds":  []any{in},
				"outbounds": []any{map[string]any{"tag": "block", "protocol": "blackhole"}, map[string]any{"tag": "allowed", "protocol": "freedom", "settings": map[string]any{"finalRules": []any{map[string]any{"action": "allow"}}}}},
				"routing":   map[string]any{"rules": []any{map[string]any{"type": "field", "user": []string{"landing:home;attr:mode=us"}, "outboundTag": "allowed"}}},
			})
			if err != nil {
				t.Fatal(err)
			}
			x, err := core.StartInstance("json", raw)
			if err != nil {
				t.Fatal(err)
			}
			defer x.Close()
			conn, err := stdnet.DialTimeout(network, address, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			conn.SetDeadline(time.Now().Add(5 * time.Second))
			account, err := (&vless.Account{Id: id, Encryption: "none"}).AsAccount()
			if err != nil {
				t.Fatal(err)
			}
			request := &protocol.RequestHeader{Version: 0, Command: protocol.RequestCommandTCP, Address: net.LocalHostIP, Port: net.Port(echo.Addr().(*stdnet.TCPAddr).Port), User: &protocol.MemoryUser{Email: email, Account: account}}
			if err := encoding.EncodeRequestHeader(conn, request, &encoding.Addons{}); err != nil {
				t.Fatal(err)
			}
			if _, err := conn.Write([]byte("ping")); err != nil {
				t.Fatal(err)
			}
			if _, err := encoding.DecodeResponseHeader(conn, request); err != nil {
				t.Fatal(err)
			}
			payload := make([]byte, 4)
			if _, err := io.ReadFull(conn, payload); err != nil || string(payload) != "ping" {
				t.Fatalf("typed route backend: %q %v", payload, err)
			}
			grpcConn, err := grpc.NewClient(fmt.Sprintf("127.0.0.1:%d", apiPort), grpc.WithTransportCredentials(insecure.NewCredentials()))
			if err != nil {
				t.Fatal(err)
			}
			defer grpcConn.Close()
			api := handlercmd.NewHandlerServiceClient(grpcConn)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			requestState := &handlercmd.GetConnectionsRequest{Tags: []string{"entry"}, UserRows: true, IncludeClosingUsers: true, Users: []string{email}}
			before, err := api.GetConnections(ctx, requestState)
			if err != nil || !before.Inbounds[0].GetCloseState().GetAvailable() || len(before.Inbounds[0].Users) != 1 {
				t.Fatalf("UDS binding unavailable: %v %v", before, err)
			}
			if _, err := api.CloseConnections(ctx, &handlercmd.CloseConnectionsRequest{Tags: []string{"entry"}, Users: []string{email}}); err != nil {
				t.Fatal(err)
			}
			for {
				after, err := api.GetConnections(ctx, requestState)
				if err != nil {
					t.Fatal(err)
				}
				row := after.Inbounds[0]
				if row.GetCloseState().GetAvailable() && len(row.Users) == 0 && len(row.CloseState.Users) == 0 {
					break
				}
				time.Sleep(time.Millisecond)
			}
			if err := echoOnce(conn); err == nil {
				t.Fatal("old identity forwarded after confirmed retirement")
			}
		})
	}
}
