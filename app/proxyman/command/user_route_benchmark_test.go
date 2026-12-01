package command_test

import (
	"encoding/json"
	"fmt"
	"io"
	stdnet "net"
	"testing"
	"time"

	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/proxy/vless"
	"github.com/xtls/xray-core/proxy/vless/encoding"
)

// Frozen-baseline-compatible whole-path control: a fresh authenticated VLESS
// stream, Router + Dispatcher, and one four-byte loopback echo per iteration.
func BenchmarkUserRouteWholePath(b *testing.B) {
	for _, unused := range []bool{false, true} {
		b.Run(fmt.Sprint(unused), func(b *testing.B) {
			echo, err := stdnet.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				b.Fatal(err)
			}
			defer echo.Close()
			go func() {
				for {
					conn, err := echo.Accept()
					if err != nil {
						return
					}
					go func() { defer conn.Close(); io.Copy(conn, conn) }()
				}
			}()
			reserved, err := stdnet.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				b.Fatal(err)
			}
			port := reserved.Addr().(*stdnet.TCPAddr).Port
			reserved.Close()
			const id = "11111111-2222-4333-8444-555555555555"
			rules := []any{map[string]any{"type": "field", "user": []string{"domain:landing"}, "outboundTag": "direct"}}
			if unused {
				rules = append(rules, map[string]any{"type": "field", "user": []string{"landing:unused;attr:mode=us"}, "outboundTag": "direct"})
			}
			raw, err := json.Marshal(map[string]any{
				"log":       map[string]any{"loglevel": "none", "access": "none"},
				"inbounds":  []any{map[string]any{"tag": "entry", "protocol": "vless", "listen": "127.0.0.1", "port": port, "settings": map[string]any{"decryption": "none", "clients": []any{map[string]any{"id": id, "email": "Alice@landing"}}}}},
				"outbounds": []any{map[string]any{"tag": "direct", "protocol": "freedom", "settings": map[string]any{"finalRules": []any{map[string]any{"action": "allow"}}}}},
				"routing":   map[string]any{"rules": rules},
			})
			if err != nil {
				b.Fatal(err)
			}
			x, err := core.StartInstance("json", raw)
			if err != nil {
				b.Fatal(err)
			}
			defer x.Close()
			account, err := (&vless.Account{Id: id, Encryption: "none"}).AsAccount()
			if err != nil {
				b.Fatal(err)
			}
			request := &protocol.RequestHeader{Version: 0, Command: protocol.RequestCommandTCP, Address: net.LocalHostIP, Port: net.Port(echo.Addr().(*stdnet.TCPAddr).Port), User: &protocol.MemoryUser{Email: "Alice@landing", Account: account}}
			address := fmt.Sprintf("127.0.0.1:%d", port)
			payload := []byte("ping")
			reply := make([]byte, 4)
			b.ReportAllocs()
			for b.Loop() {
				conn, err := stdnet.DialTimeout("tcp", address, time.Second)
				if err != nil {
					b.Fatal(err)
				}
				conn.SetDeadline(time.Now().Add(3 * time.Second))
				if err := encoding.EncodeRequestHeader(conn, request, &encoding.Addons{}); err != nil {
					conn.Close()
					b.Fatal(err)
				}
				if _, err := conn.Write(payload); err != nil {
					conn.Close()
					b.Fatal(err)
				}
				if _, err := encoding.DecodeResponseHeader(conn, request); err != nil {
					conn.Close()
					b.Fatal(err)
				}
				if _, err := io.ReadFull(conn, reply); err != nil || string(reply) != "ping" {
					conn.Close()
					b.Fatalf("echo: %q %v", reply, err)
				}
				conn.Close()
			}
		})
	}
}
