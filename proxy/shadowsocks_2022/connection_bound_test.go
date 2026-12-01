package shadowsocks_2022

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	stdnet "net"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/xtls/xray-core/app/commander"
	"github.com/xtls/xray-core/app/proxyman"
	"github.com/xtls/xray-core/app/proxyman/command"
	inboundapp "github.com/xtls/xray-core/app/proxyman/inbound"
	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/log"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/transport"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
)

const (
	ss2BoundOld       = "Alice@example.test@landing-a;mode=us"
	ss2BoundBystander = "Bob@example.test@landing-b;mode=us"
)

type ss2BoundLogger struct{ level log.Severity }

func (ss2BoundLogger) Handle(log.Message)       {}
func (l ss2BoundLogger) Severity() log.Severity { return l.level }

func ss2BoundSyncLogs(t *testing.T) {
	t.Helper()
	level := log.GetSeverity()
	log.RegisterHandler(ss2BoundLogger{level: level})
	t.Cleanup(func() { log.ReplaceWithSeverityLogger(level) })
}

type ss2BoundFixture struct {
	instance *core.Instance
	handler  *inboundapp.AlwaysOnInboundHandler
	inbound  *MultiUserInbound
	clients  []*ClientUDPSession
	sessions []*ServerUDPSession
	target   net.Destination
}

func newSS2BoundFixture(t *testing.T) *ss2BoundFixture {
	t.Helper()
	v, err := core.New(&core.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = v.Close() })
	if err := v.AddFeature(safetyDispatcher{call: func(context.Context, net.Destination) (*transport.Link, error) {
		return nil, io.ErrUnexpectedEOF
	}}); err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(context.Background(), core.XrayKey(1), v)
	h, err := inboundapp.NewAlwaysOnInboundHandler(ctx, "ss-bound", &proxyman.ReceiverConfig{
		Listen:   net.NewIPOrDomain(net.LocalHostIP),
		PortList: &net.PortList{Range: []*net.PortRange{{From: 0, To: 0}}},
	}, &MultiUserServerConfig{
		Method: MethodAES128GCM, Key: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 16)),
		Network: []net.Network{net.Network_UDP},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close() })
	i := h.GetInbound().(*MultiUserInbound)
	i.policyManager = safetyPolicy{time.Second}
	f := &ss2BoundFixture{instance: v, handler: h, inbound: i, target: net.UDPDestination(net.DomainAddress("backend.example.test"), 443)}
	for n, email := range []string{ss2BoundOld, ss2BoundBystander} {
		key := bytes.Repeat([]byte{byte(n + 2)}, 16)
		if err := i.AddUser(ctx, &protocol.MemoryUser{Email: email, Account: &MemoryAccount{Key: key}}); err != nil {
			t.Fatal(err)
		}
		codec, err := NewUDPPacketCodec(i.method, [][]byte{i.masterPSK, key})
		if err != nil {
			t.Fatal(err)
		}
		client, err := codec.NewClientSession()
		if err != nil {
			t.Fatal(err)
		}
		f.clients = append(f.clients, client)
		_, s, err := f.decode(t, n)
		if err != nil {
			t.Fatal(err)
		}
		f.sessions = append(f.sessions, s)
	}
	if i.udpSessions.epoch == nil || !h.ConnectionsWithClosing().CloseStateAvailable {
		t.Fatal("real constructor did not install the UDP lifecycle/closing contract")
	}
	return f
}

func (f *ss2BoundFixture) decode(t *testing.T, client int) (DecodedUDPPacket, *ServerUDPSession, error) {
	t.Helper()
	packet, err := f.clients[client].EncodePacket(f.target, []byte("ping"))
	if err != nil {
		t.Fatal(err)
	}
	defer packet.Release()
	var header [16]byte
	f.inbound.udpMasterCipher.Decrypt(header[:], packet.BytesTo(16))
	return f.inbound.decodeUDPPacket(binary.BigEndian.Uint64(header[:8]), binary.BigEndian.Uint64(header[8:]), header[:], packet.Bytes())
}

func (f *ss2BoundFixture) context() context.Context {
	return session.ContextWithInbound(context.Background(), &session.Inbound{
		Tag: f.handler.Tag(), User: f.sessions[0].User, LifecycleEpoch: f.inbound.udpSessions.epoch,
	})
}

func (f *ss2BoundFixture) assertClosing(t *testing.T, count uint64) {
	t.Helper()
	r := f.handler.ConnectionsWithClosing()
	if !r.CloseStateAvailable || r.Users[strings.ToLower(ss2BoundOld)] != nil || r.ClosingUsers[ss2BoundOld] != count || r.Users[strings.ToLower(ss2BoundBystander)] == nil || r.ClosingUsers[ss2BoundBystander] != 0 {
		t.Fatalf("lost coherent UDP ownership: %+v", r)
	}
	if packet, s, err := f.decode(t, 1); err != nil || s != f.sessions[1] || string(packet.Payload) != "ping" {
		t.Fatalf("closing A affected authenticated bystander B: %v", err)
	}
}

func TestSS2ClaimPublishesBeforeIO(t *testing.T) {
	ss2BoundSyncLogs(t)
	synctest.Test(t, func(t *testing.T) {
		f := newSS2BoundFixture(t)
		claimer, ok := any(f.inbound).(interface {
			ClaimUserSessions(func(string) bool) []func()
		})
		if !ok {
			t.Fatal("SS2 lacks the synchronous claim contract")
		}
		gates := []*userRouteQualificationUDPReader{newUserRouteQualificationUDPReader(), newUserRouteQualificationUDPReader()}
		for n, gate := range gates {
			defer gate.releaseRead()
			defer gate.releaseClose()
			conn := newSafetyDatagram()
			defer conn.Close()
			d := safetyDispatcher{call: func(context.Context, net.Destination) (*transport.Link, error) {
				return &transport.Link{Reader: gate, Writer: buf.Discard}, nil
			}}
			ctx := session.ContextWithInbound(context.Background(), &session.Inbound{User: f.sessions[n].User, LifecycleEpoch: f.inbound.udpSessions.epoch})
			if _, err := f.sessions[n].EnsureLink(ctx, conn, f.target, d, f.inbound.policyManager, nil); err != nil {
				t.Fatal(err)
			}
			<-gate.readEntered
		}
		closers := claimer.ClaimUserSessions(func(string) bool { return true })
		if len(closers) != 2 {
			t.Fatalf("claimed %d actual sessions, want 2", len(closers))
		}
		r := f.handler.ConnectionsWithClosing()
		if !r.CloseStateAvailable || len(r.Users) != 0 || r.ClosingUsers[ss2BoundOld] != 1 || r.ClosingUsers[ss2BoundBystander] != 1 {
			t.Errorf("claim left an invisible/live gap before I/O: %+v", r)
		}
		for n, gate := range gates {
			select {
			case <-gate.interruptEntered:
				t.Error("claim ran blocking I/O synchronously")
			default:
			}
			if f.sessions[n].BeginDispatch() {
				f.sessions[n].EndDispatch()
				t.Error("claimed session admitted a child before I/O")
			}
		}
		if len(claimer.ClaimUserSessions(func(string) bool { return true })) != 0 {
			t.Error("second claim selected the same objects")
		}
		done := make(chan struct{}, len(closers))
		for _, close := range closers {
			go func() { close(); done <- struct{}{} }()
		}
		for _, gate := range gates {
			<-gate.interruptEntered
		}
		for _, gate := range gates {
			gate.releaseRead()
			gate.releaseClose()
		}
		for range closers {
			<-done
		}
		synctest.Wait()
		r = f.handler.ConnectionsWithClosing()
		if !r.CloseStateAvailable || len(r.Users) != 0 || len(r.ClosingUsers) != 0 {
			t.Fatalf("completed claim retained state: %+v", r)
		}
	})
}

func TestSS2BoundedCloseBlockedInterrupt(t *testing.T) {
	ss2BoundSyncLogs(t)
	for _, workFirst := range []bool{false, true} {
		t.Run(fmt.Sprintf("work-first=%t", workFirst), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newSS2BoundFixture(t)
				gate := newUserRouteQualificationUDPReader()
				defer gate.releaseRead()
				defer gate.releaseClose()
				conn := newSafetyDatagram()
				defer conn.Close()
				link := &transport.Link{Reader: gate, Writer: buf.Discard}
				d := safetyDispatcher{call: func(context.Context, net.Destination) (*transport.Link, error) { return link, nil }}
				active := f.sessions[0]
				if _, err := active.EnsureLink(f.context(), conn, f.target, d, f.inbound.policyManager, nil); err != nil {
					t.Fatal(err)
				}
				<-gate.readEntered
				if !active.BeginDispatch() {
					t.Fatal("live session refused its child")
				}
				childEnded := false
				defer func() {
					if !childEnded {
						active.EndDispatch()
					}
				}()
				type result struct {
					closed  inboundapp.ConnectionCounts
					pending uint64
				}
				done := make(chan result, 1)
				go func() {
					closed, pending := f.handler.CloseConnections(func(email string) bool { return email == ss2BoundOld }, time.Millisecond)
					done <- result{closed, pending}
				}()
				<-gate.interruptEntered
				time.Sleep(2 * time.Millisecond)
				synctest.Wait()
				returned := false
				select {
				case r := <-done:
					returned = true
					if r.closed.UDPSessions != 1 || r.pending != 1 {
						t.Errorf("blocked session was not counted pending: %+v", r)
					}
				default:
					t.Error("CloseConnections exceeded its bound behind a real SS2 Interrupt")
				}
				f.assertClosing(t, 1)
				if active.BeginDispatch() {
					active.EndDispatch()
					t.Error("claimed session admitted a new child")
				}
				again, pending := f.handler.CloseConnections(func(email string) bool { return email == ss2BoundOld }, time.Millisecond)
				if again != (inboundapp.ConnectionCounts{}) || pending != 0 {
					t.Error("overlapping close counted the same session twice")
				}
				if workFirst {
					gate.releaseRead()
					active.EndDispatch()
					childEnded = true
					synctest.Wait()
					f.assertClosing(t, 1)
					gate.releaseClose()
				} else {
					gate.releaseClose()
					synctest.Wait()
					f.assertClosing(t, 1)
					gate.releaseRead()
					synctest.Wait()
					f.assertClosing(t, 1)
					active.EndDispatch()
					childEnded = true
				}
				if !returned {
					<-done
				}
				synctest.Wait()
				f.assertClosing(t, 0)
				if _, retained := f.inbound.udpSessions.sessions.Load(active.SessionID); retained {
					t.Fatal("fully retired session retained history")
				}
			})
		})
	}
}

func TestSS2BoundedCloseInitializing(t *testing.T) {
	ss2BoundSyncLogs(t)
	synctest.Test(t, func(t *testing.T) {
		f := newSS2BoundFixture(t)
		gate := newUserRouteQualificationUDPReader()
		defer gate.releaseClose()
		conn := newSafetyDatagram()
		defer conn.Close()
		entered, release := make(chan context.Context, 1), make(chan struct{})
		d := safetyDispatcher{call: func(ctx context.Context, _ net.Destination) (*transport.Link, error) {
			entered <- ctx
			<-release
			return &transport.Link{Reader: gate, Writer: buf.Discard}, nil
		}}
		done := make(chan error, 1)
		go func() {
			_, err := f.sessions[0].EnsureLink(f.context(), conn, f.target, d, f.inbound.policyManager, nil)
			done <- err
		}()
		ctx := <-entered
		closed, pending := f.handler.CloseConnections(func(email string) bool { return email == ss2BoundOld }, time.Millisecond)
		if closed.UDPSessions != 1 || pending != 0 || ctx.Err() != context.Canceled {
			t.Errorf("initializing dispatch was not fenced/canceled: %+v pending=%d err=%v", closed, pending, ctx.Err())
		}
		f.assertClosing(t, 1)
		close(release)
		<-gate.interruptEntered
		f.assertClosing(t, 1)
		gate.releaseClose()
		if err := <-done; err == nil {
			t.Fatal("late dispatcher link revived a claimed session")
		}
		synctest.Wait()
		f.assertClosing(t, 0)
	})
}

func TestSS2RemoveUserStillSynchronous(t *testing.T) {
	ss2BoundSyncLogs(t)
	synctest.Test(t, func(t *testing.T) {
		f := newSS2BoundFixture(t)
		gate := newUserRouteQualificationUDPReader()
		defer gate.releaseRead()
		defer gate.releaseClose()
		conn := newSafetyDatagram()
		defer conn.Close()
		d := safetyDispatcher{call: func(context.Context, net.Destination) (*transport.Link, error) {
			return &transport.Link{Reader: gate, Writer: buf.Discard}, nil
		}}
		if _, err := f.sessions[0].EnsureLink(f.context(), conn, f.target, d, f.inbound.policyManager, nil); err != nil {
			t.Fatal(err)
		}
		<-gate.readEntered
		done := make(chan error, 1)
		go func() { done <- f.inbound.RemoveUser(context.Background(), ss2BoundOld) }()
		<-gate.interruptEntered
		synctest.Wait()
		returned := false
		select {
		case err := <-done:
			returned = true
			t.Errorf("RemoveUser returned before its synchronous close finished: %v", err)
		default:
		}
		if f.inbound.GetUser(context.Background(), ss2BoundOld) != nil {
			t.Error("blocked removal retained authorization")
		}
		if f.inbound.TryLock() {
			f.inbound.Unlock()
		} else {
			t.Error("blocked removal retained its authorization lock")
		}
		f.assertClosing(t, 1)
		gate.releaseClose()
		if !returned {
			if err := <-done; err != nil {
				t.Error(err)
			}
		}
		f.assertClosing(t, 1)
		gate.releaseRead()
		synctest.Wait()
		f.assertClosing(t, 0)
	})
}

func ss2BoundRPC(t *testing.T, f *ss2BoundFixture) command.HandlerServiceClient {
	t.Helper()
	v := f.instance
	if err := v.AddFeature(safetyInboundManager{handler: f.handler}); err != nil {
		t.Fatal(err)
	}
	if err := v.AddFeature(safetyOutboundManager{}); err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(context.Background(), core.XrayKey(1), v)
	obj, err := common.CreateObject(ctx, &command.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Start(); err != nil {
		t.Fatal(err)
	}
	s := grpc.NewServer()
	obj.(commander.Service).Register(s)
	ln := bufconn.Listen(1 << 20)
	done := make(chan struct{})
	go func() { defer close(done); _ = s.Serve(ln) }()
	t.Cleanup(func() { s.Stop(); _ = ln.Close(); <-done })
	conn, err := grpc.NewClient("passthrough:///ss2-bound", grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithContextDialer(func(ctx context.Context, _ string) (stdnet.Conn, error) { return ln.DialContext(ctx) }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return command.NewHandlerServiceClient(conn)
}

func TestSS2BoundedCloseRealRPC(t *testing.T) {
	ss2BoundSyncLogs(t)
	f := newSS2BoundFixture(t)
	api := ss2BoundRPC(t, f)
	gate := newUserRouteQualificationUDPReader()
	defer gate.releaseRead()
	defer gate.releaseClose()
	conn := newSafetyDatagram()
	defer conn.Close()
	d := safetyDispatcher{call: func(context.Context, net.Destination) (*transport.Link, error) {
		return &transport.Link{Reader: gate, Writer: buf.Discard}, nil
	}}
	if _, err := f.sessions[0].EnsureLink(f.context(), conn, f.target, d, f.inbound.policyManager, nil); err != nil {
		t.Fatal(err)
	}
	<-gate.readEntered
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	started := time.Now()
	response, err := api.CloseConnections(ctx, &command.CloseConnectionsRequest{Tags: []string{f.handler.Tag()}, Users: []string{ss2BoundOld}, Reason: "blocked-interrupt qualification"})
	if err != nil {
		t.Fatalf("real SS2 close exceeded RPC bound: %v", err)
	}
	if len(response.Inbounds) != 1 || response.Inbounds[0].Closed.UdpSessions != 1 || response.Inbounds[0].Pending != 1 {
		t.Fatalf("RPC lost pending session: %v", response)
	}
	if elapsed := time.Since(started); elapsed >= 3*time.Second {
		t.Fatalf("RPC exceeded Core026 three-second budget: %v", elapsed)
	}
	read := func(want uint64) {
		t.Helper()
		r, err := api.GetConnections(ctx, &command.GetConnectionsRequest{Tags: []string{f.handler.Tag()}, UserRows: true, IncludeClosingUsers: true, Users: []string{ss2BoundOld}})
		if err != nil || len(r.GetInbounds()) != 1 {
			t.Fatalf("RPC closing observation failed: %v %v", r, err)
		}
		row := r.Inbounds[0]
		if r.InstanceId != response.InstanceId || row.InboundInstanceId != response.Inbounds[0].InboundInstanceId || !row.CloseState.GetAvailable() || len(row.Users) != 0 {
			t.Fatalf("RPC lost same-instance coherent closing contract: %v", r)
		}
		var count uint64
		for _, user := range row.CloseState.Users {
			if user.User == ss2BoundOld {
				count += user.Objects
			}
		}
		if count != want {
			t.Fatalf("closing=%d want=%d: %v", count, want, r)
		}
	}
	read(1)
	again, err := api.CloseConnections(ctx, &command.CloseConnectionsRequest{Tags: []string{f.handler.Tag()}, Users: []string{ss2BoundOld}})
	if err != nil || len(again.GetInbounds()) != 1 || again.Inbounds[0].Pending != 0 || again.Inbounds[0].Closed.UdpSessions != 0 {
		t.Fatalf("RPC close was not idempotent: %v %v", again, err)
	}
	read(1)
	gate.releaseClose()
	read(1)
	gate.releaseRead()
	deadline := time.Now().Add(time.Second)
	for {
		if _, retained := f.inbound.udpSessions.sessions.Load(f.sessions[0].SessionID); !retained {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("released RPC close did not retire its response worker")
		}
		time.Sleep(time.Millisecond)
	}
	read(0)
	f.assertClosing(t, 0)
}
