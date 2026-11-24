package scenarios

import (
	"bytes"
	"context"
	"fmt"
	stdnet "net"
	"testing"
	"time"

	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/routing"
)

func freedomUDPEcho(t *testing.T) net.Destination {
	t.Helper()
	conn, err := stdnet.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		body := make([]byte, 65535)
		for {
			n, peer, err := conn.ReadFrom(body)
			if err != nil {
				return
			}
			if _, err := conn.WriteTo(body[:n], peer); err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		_ = conn.Close()
		<-done
	})
	return net.UDPDestination(net.LocalHostIP, net.Port(conn.LocalAddr().(*stdnet.UDPAddr).Port))
}

func TestFreedomBoundDNSUDPMultipleTargets(t *testing.T) {
	for _, firstDomain := range []bool{false, true} {
		for _, timeoutOnly := range []bool{false, true} {
			t.Run(fmt.Sprintf("firstDomain=%t/timeoutOnly=%t", firstDomain, timeoutOnly), func(t *testing.T) {
				a := startFreedomDNS(t, "127.0.0.1")
				a.fail("missing.bound.test")
				b := startFreedomDNS(t, "127.0.0.1")
				plain := startFreedomDNS(t, "127.0.0.1")
				s := startFreedomInstance(t, freedomConfig(a, b, plain, "socket"))
				first := freedomUDPEcho(t)
				second := freedomUDPEcho(t)
				initial := first
				if firstDomain {
					initial.Address = net.DomainAddress("first.bound.test")
				}
				ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
				defer cancel()
				ctx = context.WithValue(ctx, core.XrayKey(1), s.core)
				ctx = session.ContextWithTimeoutOnly(ctx, timeoutOnly)
				ctx = session.SetForcedOutboundTagToContext(ctx, "exit-a")
				dispatcher := s.core.GetFeature(routing.DispatcherType()).(routing.Dispatcher)
				link, err := dispatcher.Dispatch(ctx, initial)
				if err != nil {
					t.Fatal(err)
				}
				defer link.Writer.(interface{ Close() error }).Close()
				defer link.Reader.(interface{ Interrupt() }).Interrupt()
				reader, ok := link.Reader.(buf.TimeoutReader)
				if !ok {
					t.Fatal("fixture requires a bounded UDP response reader")
				}
				for index, target := range []net.Destination{
					initial,
					net.UDPDestination(net.DomainAddress("later.bound.test"), second.Port),
					first,
					net.UDPDestination(net.DomainAddress("later.bound.test"), first.Port),
				} {
					body := bytes.Repeat([]byte{byte(index + 1)}, 128+index)
					packet := buf.FromBytes(body)
					copyTarget := target
					packet.UDP = &copyTarget
					if err := link.Writer.WriteMultiBuffer(buf.MultiBuffer{packet}); err != nil {
						t.Fatal(err)
					}
					reply, err := reader.ReadMultiBufferTimeout(2 * time.Second)
					if err != nil {
						t.Fatalf("target%d: %v", index, err)
					}
					if len(reply) != 1 || !bytes.Equal(reply[0].Bytes(), body) || reply[0].UDP == nil || reply[0].UDP.Port != target.Port || reply[0].UDP.Address != initial.Address {
						buf.ReleaseMulti(reply)
						t.Fatalf("target%d reply payload/source changed", index)
					}
					buf.ReleaseMulti(reply)
				}
				// One failed second target must be dropped without falling back to
				// another DNS view or preventing the next valid packet in the batch.
				bad := buf.FromBytes([]byte("must not arrive"))
				bad.UDP = &net.Destination{Network: net.Network_UDP, Address: net.DomainAddress("missing.bound.test"), Port: second.Port}
				good := buf.FromBytes([]byte("after failed lookup"))
				good.UDP = &second
				if err := link.Writer.WriteMultiBuffer(buf.MultiBuffer{bad, good}); err != nil {
					t.Fatal(err)
				}
				reply, err := reader.ReadMultiBufferTimeout(2 * time.Second)
				if err != nil {
					t.Fatal(err)
				}
				if len(reply) != 1 || string(reply[0].Bytes()) != "after failed lookup" {
					buf.ReleaseMulti(reply)
					t.Fatal("failed domain escaped or poisoned the remaining batch")
				}
				buf.ReleaseMulti(reply)
				for _, domain := range []string{"later.bound.test", "missing.bound.test"} {
					if a.count(domain) == 0 || b.count(domain) != 0 || plain.count(domain) != 0 {
						t.Fatalf("%s query escaped its own outbound view", domain)
					}
				}
				if got := a.count("later.bound.test"); got != 1 {
					t.Fatalf("UDP per-session address was not stable/cached: %d lookups", got)
				}
			})
		}
	}
}
