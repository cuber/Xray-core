package shadowsocks_2022

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/transport"
)

type userRouteQualificationUDPReader struct {
	readEntered, interruptEntered chan struct{}
	readRelease, closeRelease     chan struct{}
	readOnce, interruptOnce       sync.Once
	readReleased, closeReleased   sync.Once
}

func newUserRouteQualificationUDPReader() *userRouteQualificationUDPReader {
	return &userRouteQualificationUDPReader{
		readEntered: make(chan struct{}), interruptEntered: make(chan struct{}),
		readRelease: make(chan struct{}), closeRelease: make(chan struct{}),
	}
}

func (r *userRouteQualificationUDPReader) ReadMultiBuffer() (buf.MultiBuffer, error) {
	r.readOnce.Do(func() { close(r.readEntered) })
	<-r.readRelease
	return nil, io.EOF
}

func (r *userRouteQualificationUDPReader) Interrupt() {
	r.interruptOnce.Do(func() { close(r.interruptEntered) })
	<-r.closeRelease
}

func (r *userRouteQualificationUDPReader) releaseRead() {
	r.readReleased.Do(func() { close(r.readRelease) })
}

func (r *userRouteQualificationUDPReader) releaseClose() {
	r.closeReleased.Do(func() { close(r.closeRelease) })
}

func TestUserRouteQualificationSS2AutomaticRemovalObligation(t *testing.T) {
	for _, childFirst := range []bool{false, true} {
		name := "callback-first"
		if childFirst {
			name = "child-first"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				i := safetyMulti(t)
				defer i.Close()
				epoch := new(session.LifecycleEpoch)
				i.udpSessions.epoch = epoch
				i.udpSessions.validateUser = func(user *protocol.MemoryUser) bool {
					current := i.GetUser(context.Background(), user.Email)
					return current != nil && current.Email == user.Email
				}
				const old = "Alice@example.test@landing-a;mode=us"
				const control = "Bob@example.test@landing-b;mode=us"
				clients := make([]*ClientUDPSession, 2)
				for n, email := range []string{old, control} {
					key := bytes.Repeat([]byte{byte(n + 2)}, 16)
					if err := i.AddUser(context.Background(), &protocol.MemoryUser{Email: email, Account: &MemoryAccount{Key: key}}); err != nil {
						t.Fatal(err)
					}
					codec, err := NewUDPPacketCodec(i.method, [][]byte{i.masterPSK, key})
					if err != nil {
						t.Fatal(err)
					}
					clients[n], err = codec.NewClientSession()
					if err != nil {
						t.Fatal(err)
					}
				}
				target := net.UDPDestination(net.DomainAddress("backend.example.test"), 443)
				decode := func(client *ClientUDPSession) (DecodedUDPPacket, *ServerUDPSession, error) {
					t.Helper()
					packet, err := client.EncodePacket(target, []byte("ping"))
					if err != nil {
						t.Fatal(err)
					}
					defer packet.Release()
					var header [16]byte
					i.udpMasterCipher.Decrypt(header[:], packet.BytesTo(16))
					return i.decodeUDPPacket(binary.BigEndian.Uint64(header[:8]), binary.BigEndian.Uint64(header[8:]), header[:], packet.Bytes())
				}
				_, active, err := decode(clients[0])
				if err != nil {
					t.Fatal(err)
				}
				_, bystander, err := decode(clients[1])
				if err != nil {
					t.Fatal(err)
				}
				gate := newUserRouteQualificationUDPReader()
				defer gate.releaseRead()
				defer gate.releaseClose()
				childRelease, childDone := make(chan struct{}), make(chan struct{})
				var childReleased sync.Once
				releaseChild := func() { childReleased.Do(func() { close(childRelease) }) }
				defer releaseChild()
				conn := newSafetyDatagram()
				defer conn.Close()
				ctx := session.ContextWithInbound(context.Background(), &session.Inbound{User: active.User, LifecycleEpoch: epoch})
				link := &transport.Link{Reader: gate, Writer: buf.Discard}
				d := safetyDispatcher{call: func(context.Context, net.Destination) (*transport.Link, error) { return link, nil }}
				if _, err := active.EnsureLink(ctx, conn, target, d, i.policyManager, nil); err != nil {
					t.Fatal(err)
				}
				<-gate.readEntered
				if !active.BeginDispatch() {
					t.Fatal("live protocol session refused its owned child")
				}
				go func() { <-childRelease; active.EndDispatch(); close(childDone) }()
				removed := make(chan error, 1)
				go func() { removed <- i.RemoveUser(context.Background(), old) }()
				<-gate.interruptEntered
				synctest.Wait()
				unlocked := i.TryLock()
				if unlocked {
					i.Unlock()
				} else {
					t.Error("RemoveUser holds the inbound authorization lock across a blocked UDP link interrupt")
				}
				assertClosing := func() {
					t.Helper()
					synctest.Wait()
					version, ready := epoch.SnapshotVersion()
					live, closing := i.UserSessions(), i.ClosingUserSessions()
					retained, present := i.udpSessions.sessions.Load(active.SessionID)
					if !ready || !epoch.Unchanged(version) || live[old] != 0 || closing[old] != 1 || live[control] != 1 || closing[control] != 0 || !present || retained != active {
						t.Fatalf("automatic close lost actual registry ownership: live=%v closing=%v retained=%t coherent=%t", live, closing, present && retained == active, ready)
					}
					if active.BeginDispatch() || i.CloseUserSessions(func(email string) bool { return email == old }) != 0 {
						t.Fatal("removed session admitted work or was counted twice")
					}
				}
				assertClosing()
				if i.GetUser(context.Background(), old) != nil {
					t.Fatal("removal did not revoke admission before closing")
				}
				if unlocked {
					packet, again, err := decode(clients[1])
					if err != nil || again != bystander || string(packet.Payload) != "ping" {
						t.Fatalf("blocked old close stopped unrelated UDP authentication: %v", err)
					}
				}
				if childFirst {
					releaseChild()
					<-childDone
					gate.releaseRead()
					assertClosing()
					gate.releaseClose()
					if err := <-removed; err != nil {
						t.Fatal(err)
					}
				} else {
					gate.releaseClose()
					if err := <-removed; err != nil {
						t.Fatal(err)
					}
					assertClosing()
					gate.releaseRead()
					assertClosing()
					releaseChild()
					<-childDone
				}
				synctest.Wait()
				if _, retained := i.udpSessions.sessions.Load(active.SessionID); retained || i.ClosingUserSessions()[old] != 0 || i.UserSessions()[old] != 0 {
					t.Fatal("completed automatic removal left an obligation/history")
				}
				if _, _, err := decode(clients[0]); err == nil {
					t.Fatal("removed credential authenticated another UDP packet")
				}
				packet, again, err := decode(clients[1])
				if err != nil || again != bystander || string(packet.Payload) != "ping" {
					t.Fatalf("automatic removal changed unrelated UDP session: %v", err)
				}
			})
		})
	}
}
