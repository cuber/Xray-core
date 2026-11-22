package mux_test

import (
	"bytes"
	"testing"

	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/mux"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/session"
)

func TestOrdinaryMuxCannotOverrideAcceptedSource(t *testing.T) {
	claimed := &session.Inbound{
		Source: net.TCPDestination(net.ParseAddress("192.0.2.99"), 1234),
		Local:  net.TCPDestination(net.ParseAddress("198.51.100.99"), 4433),
	}
	frame := mux.FrameMetadata{Target: net.TCPDestination(net.DomainAddress("example.test"), 443), SessionID: 1, SessionStatus: mux.SessionStatusNew, Inbound: claimed}
	wire := buf.New()
	defer wire.Release()
	if err := frame.WriteTo(wire); err != nil {
		t.Fatal(err)
	}
	for _, reverse := range []bool{false, true} {
		var got mux.FrameMetadata
		if err := got.Unmarshal(bytes.NewReader(wire.Bytes()), reverse); err != nil {
			t.Fatal(err)
		}
		if !reverse && got.Inbound != nil {
			t.Fatal("ordinary Mux trusted claimed source metadata")
		}
		if reverse && (got.Inbound == nil || got.Inbound.Source != claimed.Source || got.Inbound.Local != claimed.Local) {
			t.Fatalf("reverse Mux compatibility changed: %+v", got.Inbound)
		}
	}
}
