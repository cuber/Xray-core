package inbound_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"testing"
	"time"

	xproxy "golang.org/x/net/proxy"
)

func TestStreamCloseCancelsPendingVLESSHandshake(t *testing.T) {
	for _, network := range []string{"tcp", "unix"} {
		t.Run(network, func(t *testing.T) {
			backend, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer backend.Close()
			hello := make(chan error, 1)
			peerClosed := make(chan error, 1)
			go func() {
				conn, err := backend.Accept()
				if err != nil {
					hello <- err
					peerClosed <- err
					return
				}
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(5 * time.Second))
				header := make([]byte, 5)
				_, err = io.ReadFull(conn, header)
				if err == nil && header[0] != 22 {
					err = fmt.Errorf("received non-TLS record: %x", header)
				}
				hello <- err
				_, err = io.Copy(io.Discard, conn)
				peerClosed <- err
			}()
			port := contractPort(t)
			inbound := map[string]any{"tag": "socks", "listen": "127.0.0.1", "port": port, "protocol": "socks", "settings": map[string]any{"auth": "noauth"}}
			address := fmt.Sprintf("127.0.0.1:%d", port)
			var forward xproxy.Dialer = &net.Dialer{Timeout: time.Second}
			if network == "unix" {
				address = filepath.Join(contractUnixDir(t), "s.sock")
				inbound["listen"] = address
				delete(inbound, "port")
				forward = unixSOCKSForward{path: address}
			}
			raw, err := json.Marshal(map[string]any{
				"log":      map[string]any{"loglevel": "none", "access": "none"},
				"inbounds": []any{inbound},
				"outbounds": []any{map[string]any{
					"protocol": "vless",
					"settings": map[string]any{"vnext": []any{map[string]any{
						"address": "127.0.0.1", "port": backend.Addr().(*net.TCPAddr).Port,
						"users": []any{map[string]any{"id": "00000000-0000-4000-8000-000000000001", "encryption": "none"}},
					}}},
					"streamSettings": map[string]any{"network": "tcp", "security": "tls", "tlsSettings": map[string]any{"serverName": "localhost"}},
				}},
			})
			if err != nil {
				t.Fatal(err)
			}
			x := contractInstance(t, string(raw))
			dialer, err := xproxy.SOCKS5("tcp", address, nil, forward)
			if err != nil {
				t.Fatal(err)
			}
			conn, err := dialer.Dial("tcp", "example.test:443")
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			conn.SetDeadline(time.Now().Add(5 * time.Second))
			if _, err := conn.Write([]byte("pending-request")); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-hello:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("VLESS did not begin its TLS handshake")
			}
			started := time.Now()
			if err := x.Close(); err != nil {
				t.Fatal(err)
			}
			elapsed := time.Since(started)
			t.Logf("%s Core.Close during a pending VLESS TLS handshake: %v", network, elapsed)
			if elapsed >= time.Second {
				t.Fatalf("Core.Close retained canceled VLESS dial work for %v", elapsed)
			}
			select {
			case err := <-peerClosed:
				if err != nil {
					t.Fatalf("handshake socket did not close cleanly: %v", err)
				}
			case <-time.After(time.Second):
				t.Fatal("retired VLESS dial left its handshake socket open")
			}
		})
	}
}
