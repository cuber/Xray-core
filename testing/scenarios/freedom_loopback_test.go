package scenarios

import (
	"bytes"
	"testing"

	"github.com/xtls/xray-core/common/net"
)

// Removing WDA's DNS workaround must not be confused with generic loopback
// deduplication: re-entering the dispatcher still wraps the same user twice.
func TestFreedomBoundDNSLoopbackAccountingBoundary(t *testing.T) {
	for _, mode := range []string{"direct", "loopback", "pre-resolved-loopback"} {
		t.Run(mode, func(t *testing.T) {
			resolver := startFreedomDNS(t, "127.0.0.1")
			config := map[string]any{
				"stats":  map[string]any{},
				"policy": map[string]any{"levels": map[string]any{"0": map[string]any{"statsUserUplink": true, "statsUserDownlink": true}}},
				"dns":    map[string]any{"servers": []any{resolver.server()}},
				"outbounds": []any{
					freedomOutbound("direct", "target"),
				},
			}
			tag, multiplier := "direct", 1
			if mode != "direct" {
				tag, multiplier = "loop", 2
				loop := map[string]any{"tag": tag, "protocol": "loopback", "settings": map[string]any{"inboundTag": "resolved"}}
				if mode == "pre-resolved-loopback" {
					loop["targetStrategy"] = "ForceIPv4"
				}
				config["outbounds"] = append(config["outbounds"].([]any), loop)
				config["routing"] = map[string]any{"rules": []any{
					map[string]any{"type": "field", "inboundTag": []string{"resolved"}, "outboundTag": "direct"},
				}}
			}
			s := startFreedomInstance(t, config)
			echo := freedomEcho(t, net.LocalHostIP)
			if err := freedomExchange(s.core, tag, "alice", "loop.bound.test", echo.Port, bytes.Repeat([]byte{19}, 4096)); err != nil {
				t.Fatal(err)
			}
			assertFreedomStats(t, s, "alice", int64(multiplier*4096))
			if resolver.count("loop.bound.test") == 0 {
				t.Fatal("the control did not resolve its real domain")
			}
		})
	}
}
