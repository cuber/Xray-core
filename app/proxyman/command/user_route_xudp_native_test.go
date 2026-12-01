package command_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	stdnet "net"
	"os"
	"path/filepath"
	"testing"
	"time"

	handlercmd "github.com/xtls/xray-core/app/proxyman/command"
	"github.com/xtls/xray-core/common/buf"
	coreerrors "github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/mux"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/proxy/vless/encoding"
)

type nativeUserRouteXUDP struct {
	stdnet.Conn
	request *protocol.RequestHeader
	decoded bool
}

func dialNativeUserRouteXUDP(t *testing.T, f *userRouteSwitchFixture, network, address, email string) *nativeUserRouteXUDP {
	t.Helper()
	account, err := f.account(t, email).ToMemoryUser()
	if err != nil {
		t.Fatal(err)
	}
	conn, err := stdnet.DialTimeout(network, address, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	request := &protocol.RequestHeader{Command: protocol.RequestCommandMux, User: account}
	if err := encoding.EncodeRequestHeader(conn, request, &encoding.Addons{}); err != nil {
		t.Fatal(err)
	}
	return &nativeUserRouteXUDP{Conn: conn, request: request}
}

func (c *nativeUserRouteXUDP) send(id [8]byte, stream uint16, status mux.SessionStatus) error {
	c.SetWriteDeadline(time.Now().Add(time.Second))
	defer c.SetWriteDeadline(time.Time{})
	frame := buf.New()
	defer frame.Release()
	target := net.UDPDestination(net.DomainAddress("google.route.test"), 443)
	meta := mux.FrameMetadata{Target: target, SessionID: stream, SessionStatus: status, GlobalID: id}
	if status != mux.SessionStatusEnd {
		meta.Option.Set(mux.OptionData)
		frame.UDP = &target
	}
	if err := meta.WriteTo(frame); err != nil {
		return err
	}
	if status != mux.SessionStatusEnd {
		if _, err := serial.WriteUint16(frame, 4); err != nil {
			return err
		}
		if _, err := frame.Write([]byte("ping")); err != nil {
			return err
		}
	}
	_, err := c.Write(frame.Bytes())
	return err
}

func (c *nativeUserRouteXUDP) receive(stream uint16) (string, error) {
	c.SetReadDeadline(time.Now().Add(time.Second))
	defer c.SetReadDeadline(time.Time{})
	if !c.decoded {
		if _, err := encoding.DecodeResponseHeader(c, c.request); err != nil {
			return "", err
		}
		c.decoded = true
	}
	for range 16 {
		var meta mux.FrameMetadata
		if err := meta.Unmarshal(c, false); err != nil {
			return "", err
		}
		if meta.Option.Has(mux.OptionData) {
			size, err := serial.ReadUint16(c)
			if err != nil {
				return "", err
			}
			payload := make([]byte, size)
			if _, err := io.ReadFull(c, payload); err != nil {
				return "", err
			}
			if meta.SessionID == stream {
				return string(payload), nil
			}
		}
		if meta.SessionID == stream && meta.SessionStatus == mux.SessionStatusEnd {
			return "", io.EOF
		}
	}
	return "", fmt.Errorf("no response for XUDP stream %d", stream)
}

func TestUserRouteNativeXUDPAttributeReattachment(t *testing.T) {
	for _, network := range []string{"tcp", "unix"} {
		for _, detached := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/detached=%t", network, detached), func(t *testing.T) {
				var address string
				if network == "unix" {
					directory, err := os.MkdirTemp("", "ur-xudp-")
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() { os.RemoveAll(directory) })
					address = filepath.Join(directory, "in.sock")
				}
				f := newUserRouteSwitchFixture(t, "vless-mux", func(config map[string]any) {
					for _, raw := range config["inbounds"].([]any) {
						in := raw.(map[string]any)
						if in["tag"] != "vless-in" {
							continue
						}
						if network == "unix" {
							in["listen"] = address
							delete(in, "port")
						} else {
							address = fmt.Sprintf("127.0.0.1:%d", in["port"].(int))
						}
					}
				})
				const old, changed, control = "carol@conns.test", "carol@conns.test;bypass=google;mode=us", "control@conns.test"
				id, controlID := [8]byte{0x28, 0x58, 1}, [8]byte{0x28, 0x58, 2}
				flow := dialNativeUserRouteXUDP(t, f, network, address, old)
				bystander := dialNativeUserRouteXUDP(t, f, network, address, control)
				exchange := func(c *nativeUserRouteXUDP, global [8]byte, stream uint16, status mux.SessionStatus, want string) {
					t.Helper()
					if err := c.send(global, stream, status); err != nil {
						t.Fatal(err)
					}
					if got, err := c.receive(stream); err != nil || got != want {
						t.Fatalf("XUDP backend = %q, want %q: %v", got, want, err)
					}
				}
				exchange(flow, id, 1, mux.SessionStatusNew, "AUTO")
				exchange(bystander, controlID, 1, mux.SessionStatusNew, "AUTO")
				if detached {
					if err := flow.send(id, 1, mux.SessionStatusEnd); err != nil {
						t.Fatal(err)
					}
					exchange(flow, id, 2, mux.SessionStatusNew, "AUTO")
					if err := flow.send(id, 2, mux.SessionStatusEnd); err != nil {
						t.Fatal(err)
					}
					flow.Close()
				}
				var retained *mux.XUDP
				deadline := time.Now().Add(2 * time.Second)
				for {
					mux.XUDPManager.Lock()
					retained = mux.XUDPManager.Map[id]
					ready := retained != nil && (!detached || retained.Status == mux.Expiring)
					mux.XUDPManager.Unlock()
					if ready {
						break
					}
					if time.Now().After(deadline) {
						t.Fatal("old native XUDP never reached its retained state")
					}
					time.Sleep(time.Millisecond)
				}
				f.replaceIdentity(t, old, changed)
				before := make([]int64, len(f.markers))
				for i, marker := range f.markers {
					before[i] = marker.hits.Load()
				}
				conflict := dialNativeUserRouteXUDP(t, f, network, address, changed)
				err := conflict.send(id, 1, mux.SessionStatusNew)
				if err == nil {
					var got string
					got, err = conflict.receive(1)
					if err == nil {
						t.Fatalf("new identity hijacked old GlobalID: %q", got)
					}
				}
				var timed stdnet.Error
				if errors.As(err, &timed) && timed.Timeout() {
					t.Fatalf("timeout is not definitive XUDP refusal: %v", err)
				}
				if !errors.Is(coreerrors.Cause(err), io.EOF) && !errors.Is(err, stdnet.ErrClosed) {
					t.Fatalf("unexpected XUDP refusal error: %v", err)
				}
				conflict.Close()
				mux.XUDPManager.Lock()
				preserved := mux.XUDPManager.Map[id] == retained
				mux.XUDPManager.Unlock()
				if !preserved {
					t.Fatal("rejecting the conflicting identity evicted the old retained XUDP")
				}
				for i, marker := range f.markers {
					if marker.hits.Load() != before[i] {
						t.Fatal("cross-owner rejection forwarded a datagram")
					}
				}
				if !detached {
					exchange(flow, id, 1, mux.SessionStatusKeep, "AUTO")
				}
				f.closeIdentity(t, old)
				mux.XUDPManager.Lock()
				gone := mux.XUDPManager.Map[id] == nil
				mux.XUDPManager.Unlock()
				if !gone {
					t.Fatal("available retirement zero left an old GlobalID")
				}
				exchange(bystander, controlID, 1, mux.SessionStatusKeep, "AUTO")
				reconnected := dialNativeUserRouteXUDP(t, f, network, address, changed)
				exchange(reconnected, id, 1, mux.SessionStatusNew, "US__")
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				state, err := f.api.GetConnections(ctx, &handlercmd.GetConnectionsRequest{
					Tags: []string{f.tag}, Users: []string{changed}, UserRows: true, IncludeClosingUsers: true,
				})
				if err != nil || len(state.GetInbounds()) != 1 || len(state.Inbounds[0].Users) != 1 ||
					state.Inbounds[0].Users[0].User != changed || !state.Inbounds[0].GetCloseState().GetAvailable() {
					t.Fatalf("new XUDP identity not observable: %v %v", state, err)
				}
			})
		}
	}
}
