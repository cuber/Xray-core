package freedom

import (
	"bufio"
	"bytes"
	"testing"

	"github.com/pires/go-proxyproto"

	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/session"
)

func TestForwardingHeaderTCPToUnix(t *testing.T) {
	for _, ip := range []string{"192.0.2.12", "2001:db8::12"} {
		for _, version := range []byte{1, 2} {
			inbound := &session.Inbound{Source: net.TCPDestination(net.ParseAddress(ip), 1234), Local: net.TCPDestination(net.ParseAddress(ip), 4433)}
			header, err := forwardingHeader(version, inbound, &net.UnixAddr{Name: "/private/callback.sock", Net: "unix"})
			if err != nil {
				t.Fatal(err)
			}
			var wire bytes.Buffer
			if _, err := header.WriteTo(&wire); err != nil {
				t.Fatal(err)
			}
			got, err := proxyproto.Read(bufio.NewReader(&wire))
			if err != nil {
				t.Fatal(err)
			}
			if got.Command != proxyproto.PROXY || got.SourceAddr.String() != net.JoinHostPort(ip, "1234") || got.DestinationAddr.String() != net.JoinHostPort(ip, "4433") {
				t.Fatalf("lost accepted tuple: %+v", got)
			}
		}
	}
}

func TestForwardingHeaderRejectsMissingTCPMetadata(t *testing.T) {
	good := net.TCPDestination(net.ParseAddress("192.0.2.12"), 1234)
	for _, inbound := range []*session.Inbound{nil, {}, {Source: good}, {Source: good, Local: net.TCPDestination(net.DomainAddress("example.test"), 4433)}} {
		if _, err := forwardingHeader(2, inbound, &net.UnixAddr{Net: "unix"}); err == nil {
			t.Fatalf("accepted missing metadata: %+v", inbound)
		}
	}
}

func TestForwardingHeaderNonUnixPreservesBackend(t *testing.T) {
	inbound := &session.Inbound{Source: net.TCPDestination(net.ParseAddress("192.0.2.12"), 1234)}
	backend := &net.TCPAddr{IP: net.ParseIP("198.51.100.14"), Port: 9999}
	header, err := forwardingHeader(2, inbound, backend)
	if err != nil || header.DestinationAddr.String() != backend.String() {
		t.Fatalf("TCP backend changed: %+v %v", header, err)
	}
	unix := &session.Inbound{Source: net.UnixDestination(net.DomainAddress("/tmp/source.sock"))}
	header, err = forwardingHeader(2, unix, &net.UnixAddr{Name: "/tmp/backend.sock", Net: "unix"})
	if err != nil || header.TransportProtocol != proxyproto.UnixStream {
		t.Fatalf("Unix-origin behavior changed: %+v %v", header, err)
	}
}
