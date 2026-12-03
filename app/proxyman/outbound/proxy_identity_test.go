package outbound

import (
	"testing"

	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/proxy"
	"github.com/xtls/xray-core/transport/internet"
	"github.com/xtls/xray-core/transport/internet/headers/noop"
	"github.com/xtls/xray-core/transport/internet/tcp"
)

type identityAcceptingProxy struct{ proxy.Outbound }

func (identityAcceptingProxy) ValidateProxyIdentityTarget() error { return nil }

func TestProxyIdentityRejectsTransportWrapping(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*internet.MemoryStreamConfig)
		valid  bool
	}{
		{"plain-tcp", func(*internet.MemoryStreamConfig) {}, true},
		{"explicit-noop", func(s *internet.MemoryStreamConfig) {
			s.ProtocolSettings = &tcp.Config{HeaderSettings: serial.ToTypedMessage(&noop.ConnectionConfig{})}
		}, true},
		{"tls", func(s *internet.MemoryStreamConfig) { s.SecurityType = "tls" }, false},
		{"security-object", func(s *internet.MemoryStreamConfig) { s.SecuritySettings = struct{}{} }, false},
		{"header", func(s *internet.MemoryStreamConfig) {
			s.ProtocolSettings = &tcp.Config{HeaderSettings: &serial.TypedMessage{}}
		}, false},
		{"other-transport", func(s *internet.MemoryStreamConfig) { s.ProtocolName = "websocket" }, false},
		{"download", func(s *internet.MemoryStreamConfig) { s.DownloadSettings = &internet.MemoryStreamConfig{} }, false},
		{"destination", func(s *internet.MemoryStreamConfig) { s.Destination = &net.Destination{} }, false},
		{"chained", func(s *internet.MemoryStreamConfig) {
			s.SocketSettings = &internet.SocketConfig{DialerProxy: "another"}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stream := &internet.MemoryStreamConfig{ProtocolName: "tcp", ProtocolSettings: &tcp.Config{}}
			tc.mutate(stream)
			handler := &Handler{streamSettings: stream, proxy: identityAcceptingProxy{}}
			if (handler.ValidateProxyIdentityTarget() == nil) != tc.valid {
				t.Fatal("incorrect local transport identity admission")
			}
		})
	}
}
