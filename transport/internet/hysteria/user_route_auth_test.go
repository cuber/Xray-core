//go:build xray_testhooks

package hysteria

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/apernet/quic-go"
	"github.com/apernet/quic-go/http3"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/proxy/hysteria/account"
	"github.com/xtls/xray-core/transport/internet"
	"github.com/xtls/xray-core/transport/internet/quicrecovery"
	"github.com/xtls/xray-core/transport/internet/stat"
)

const (
	userRouteAuthOldEmail     = "old@synthetic.example;mode=us"
	userRouteAuthNewEmail     = "old@synthetic.example;mode=hk"
	userRouteAuthControlEmail = "control@synthetic.example;mode=hk"
	userRouteAuthPassword     = "11111111-2222-1333-8444-555555555555"
	userRouteAuthVRPassword   = "11111111-2222-2333-8444-555555555555"
	userRouteAuthControlAuth  = "synthetic-control-password"
)

// Negative control: validating only before publication admits the removed identity
// after a zero-result close snapshot. The same real-wire oracle is used below for AuthHTTP.
func TestUserRouteHy2AuthNegativeControl(t *testing.T) {
	for _, vr := range []bool{false, true} {
		t.Run(userRouteAuthAccountName(vr), func(t *testing.T) {
			f := newUserRouteAuthFixture(t)
			p := f.peer(t, userRouteAuthPeerOptions{validateBeforePublish: true})
			barrier := newUserRouteAuthBarrier(t, f.ctx, p.handler, userRouteAuthLookup)
			result := p.startAuth(t, f.credential(t, vr))
			barrier.wait(t)
			if err := f.validator.DelByEmail(userRouteAuthOldEmail); err != nil {
				t.Fatal(err)
			}
			if got := f.claimOld(); len(got) != 0 {
				t.Fatalf("unpublished negative control was claimed: %d", len(got))
			}
			barrier.release()
			p.requireAuth(t, result)
			_, dispatched := p.tcp(t, []byte("negative-control-old-payload"))
			if got := dispatched.conn.(*interConn).User(); got == nil || got.Email != userRouteAuthOldEmail {
				t.Fatalf("negative control did not expose stale dispatch: %v", got)
			}
			if p.conn.Context().Err() != nil {
				t.Fatal("negative control closed before exposing the invalid publication")
			}
			barrier.requireStages(t, userRouteAuthLookup, userRouteAuthPublished)
		})
	}
}

func TestUserRouteHy2AuthPublicationSchedules(t *testing.T) {
	schedules := []struct {
		name   string
		stop   userRouteAuthStage
		claims int
		stages []userRouteAuthStage
	}{
		{
			name: "lookup-R-S-P", stop: userRouteAuthLookup, claims: 0,
			stages: []userRouteAuthStage{userRouteAuthLookup, userRouteAuthPublished},
		},
		{
			name: "P-R-S-validation", stop: userRouteAuthPublished, claims: 1,
			stages: []userRouteAuthStage{userRouteAuthLookup, userRouteAuthPublished},
		},
		{
			name: "P-validation-R-S-AuthOK", stop: userRouteAuthValidated, claims: 1,
			stages: []userRouteAuthStage{userRouteAuthLookup, userRouteAuthPublished, userRouteAuthValidated},
		},
	}
	for _, vr := range []bool{false, true} {
		for _, schedule := range schedules {
			t.Run(userRouteAuthAccountName(vr)+"/"+schedule.name, func(t *testing.T) {
				f := newUserRouteAuthFixture(t)
				auth := f.credential(t, vr)
				control := f.peer(t, userRouteAuthPeerOptions{})
				control.requireAuth(t, control.startAuth(t, userRouteAuthControlAuth))
				control.tcp(t, []byte("control-before-revocation"))
				control.udp(t, 1, []byte("control-udp-before-revocation"))
				p := f.peer(t, userRouteAuthPeerOptions{})
				barrier := newUserRouteAuthBarrier(t, f.ctx, p.handler, schedule.stop)
				result := p.startAuth(t, auth)
				barrier.wait(t)

				if err := f.validator.DelByEmail(userRouteAuthOldEmail); err != nil {
					t.Fatal(err)
				}
				if f.validator.Get(auth) != nil {
					t.Fatal("acknowledged removal retained the ordinary/VR credential")
				}
				claimed := f.claimOld()
				if len(claimed) != schedule.claims {
					t.Fatalf("close snapshot selected %d old connections, want %d", len(claimed), schedule.claims)
				}
				if len(claimed) != 0 {
					if claimed[0] != quicrecovery.Conn(p.server) {
						t.Fatal("close snapshot selected another QUIC connection")
					}
					if got := f.claimOld(); len(got) != 0 {
						t.Fatal("overlapping claim selected the old connection twice")
					}
					if err := claimed[0].(internet.QuicCloser).CloseByControl("synthetic revocation"); err != nil {
						t.Fatal(err)
					}
					p.requireClosed(t)
					f.stats.CloseFinished(claimed[0])
					// The real HTTP/3 request is still at the channel barrier. A returned
					// close callback must not erase ownership before that work retires.
					if got := f.stats.ClosingUsers()[userRouteAuthOldEmail]; got != 1 {
						t.Fatalf("paused native auth lost its closing obligation: %d", got)
					}
					select {
					case <-p.serveDone:
						t.Fatal("native HTTP/3 server retired before the paused handler")
					default:
					}
				}
				barrier.release()
				if r := p.authResult(t, result); r.err == nil && r.status == StatusAuthOK {
					t.Fatal("revoked authentication escaped on the wire after confirmation")
				}
				p.requireClosed(t)
				userRouteAuthWait(t, p.serveDone, "revoked native auth retirement")
				p.requireNoDispatch(t, 0)
				barrier.requireStages(t, schedule.stages...)
				live, closing := f.stats.Census()
				if live[userRouteAuthOldEmail] != 0 || closing != 0 || len(f.stats.ClosingUsers()) != 0 || live[userRouteAuthControlEmail] != 1 {
					t.Fatalf("revocation census: live=%v closing=%d byUser=%v", live, closing, f.stats.ClosingUsers())
				}

				// A fresh, verified QUIC connection cannot authenticate with the removed
				// credential, while the unrelated authenticated peer still carries TCP/UDP.
				reconnect := f.peer(t, userRouteAuthPeerOptions{})
				if r := reconnect.authResult(t, reconnect.startAuth(t, auth)); r.err == nil && r.status == StatusAuthOK {
					t.Fatal("removed ordinary/VR credential authenticated on reconnect")
				}
				control.tcp(t, []byte("control-after-revocation"))
				control.udp(t, 2, []byte("control-udp-after-revocation"))
			})
		}
	}
}

func TestUserRouteHy2NativePreboundChildren(t *testing.T) {
	for _, vr := range []bool{false, true} {
		for _, retireFirst := range []bool{false, true} {
			order := "callback-before-retirement"
			if retireFirst {
				order = "retirement-before-callback"
			}
			t.Run(userRouteAuthAccountName(vr)+"/"+order, func(t *testing.T) {
				f := newUserRouteAuthFixture(t)
				auth := f.credential(t, vr)
				p := f.peer(t, userRouteAuthPeerOptions{holdRetirement: true})
				p.requireAuth(t, p.startAuth(t, auth))
				payload := []byte("old-native-tcp-payload")
				client, tcp := p.tcp(t, payload)
				udpPayload := []byte("old-native-udp-payload")
				udp := p.udp(t, 1, udpPayload)
				bound := tcp.conn.(*interConn).User()
				if bound == nil || bound.Email != userRouteAuthOldEmail || (bound != f.old) != vr || udp.conn.(*InterConn).User() != bound {
					t.Fatal("native TCP/UDP did not bind the same ordinary/VR identity")
				}
				control := f.peer(t, userRouteAuthPeerOptions{})
				control.requireAuth(t, control.startAuth(t, userRouteAuthControlAuth))
				control.tcp(t, []byte("unrelated-native-before-close"))
				control.udp(t, 1, []byte("unrelated-native-udp-before-close"))

				if err := f.validator.DelByEmail(userRouteAuthOldEmail); err != nil {
					t.Fatal(err)
				}
				f.addUser(t, userRouteAuthNewEmail, userRouteAuthPassword)
				if current := f.validator.Get(auth); current == nil || current.Email != userRouteAuthNewEmail {
					t.Fatal("replacement account was not admitted")
				}
				if tcp.conn.(*interConn).User() != bound || udp.conn.(*InterConn).User() != bound || bound.Email != userRouteAuthOldEmail {
					t.Fatal("account replacement rewrote a native pre-bound child")
				}
				claimed := f.claimOld()
				if len(claimed) != 1 || claimed[0] != quicrecovery.Conn(p.server) {
					t.Fatalf("pre-bound owner claim=%v", claimed)
				}
				if err := claimed[0].(internet.QuicCloser).CloseByControl("synthetic pre-bound revocation"); err != nil {
					t.Fatal(err)
				}
				p.requireClosed(t)
				userRouteAuthWait(t, p.retireReady, "native HTTP/3 handler join")
				if retireFirst {
					p.allowRetirement()
					userRouteAuthWait(t, p.serveDone, "native QUIC registry retirement")
				} else {
					f.stats.CloseFinished(claimed[0])
				}
				if got := f.stats.ClosingUsers()[userRouteAuthOldEmail]; got != 1 {
					t.Fatalf("unfinished %s lost exact-user closing ownership: %d", order, got)
				}
				if got := f.claimOld(); len(got) != 0 {
					t.Fatal("native owner was claimed twice")
				}
				if retireFirst {
					f.stats.CloseFinished(claimed[0])
				} else {
					p.allowRetirement()
					userRouteAuthWait(t, p.serveDone, "native QUIC registry retirement")
				}
				userRouteAuthWait(t, tcp.done, "native pre-bound TCP child")
				userRouteAuthWait(t, udp.done, "native pre-bound UDP feed child")
				if tcp.bytes != int64(len(payload)) || udp.bytes != int64(4+len(udpPayload)) {
					t.Fatalf("native payload counters changed after close: tcp=%d udp=%d", tcp.bytes, udp.bytes)
				}
				if n, err := client.Read(make([]byte, 1)); err == nil || n != 0 {
					t.Fatalf("revoked native stream remained readable: n=%d err=%v", n, err)
				}
				if n, err := udp.conn.Read(make([]byte, 64)); n != 0 || err != io.EOF {
					t.Fatalf("revoked native UDP feed remained readable: n=%d err=%v", n, err)
				}
				p.requireNoDispatch(t, 2)
				live, closing := f.stats.Census()
				if live[userRouteAuthOldEmail] != 0 || closing != 0 || len(f.stats.ClosingUsers()) != 0 || live[userRouteAuthControlEmail] != 1 {
					t.Fatalf("pre-bound retirement census: live=%v closing=%d byUser=%v", live, closing, f.stats.ClosingUsers())
				}
				control.tcp(t, []byte("unrelated-native-after-close"))
				control.udp(t, 2, []byte("unrelated-native-udp-after-close"))
				replacement := f.peer(t, userRouteAuthPeerOptions{})
				replacement.requireAuth(t, replacement.startAuth(t, auth))
				_, nextTCP := replacement.tcp(t, []byte("replacement-native-payload"))
				nextUDP := replacement.udp(t, 1, []byte("replacement-native-udp-payload"))
				if nextTCP.conn.(*interConn).User().Email != userRouteAuthNewEmail || nextUDP.conn.(*InterConn).User().Email != userRouteAuthNewEmail {
					t.Fatal("replacement native TCP/UDP did not acquire the current exact identity")
				}
			})
		}
	}
}

type userRouteAuthFixture struct {
	ctx       context.Context
	cancel    context.CancelFunc
	validator *account.Validator
	stats     *internet.QuicStatsSet
	old       *protocol.MemoryUser
	packet    net.PacketConn
	transport *quic.Transport
	listener  *quic.Listener
	clientTLS *tls.Config
	peers     []*userRouteAuthPeer
	requests  sync.WaitGroup
}

type userRouteAuthPeerOptions struct {
	validateBeforePublish bool
	holdRetirement        bool
}

type userRouteAuthPeer struct {
	fixture       *userRouteAuthFixture
	conn          *quic.Conn
	server        *quic.Conn
	handler       *httpHandler
	http          *http3.ClientConn
	authFinished  chan struct{}
	authOnce      sync.Once
	retireReady   chan struct{}
	retireRelease chan struct{}
	retireOnce    sync.Once
	serveDone     chan struct{}
	dispatches    chan *userRouteAuthDispatch
	mu            sync.Mutex
	children      []*userRouteAuthDispatch
}

type userRouteAuthDispatch struct {
	conn  stat.Connection
	done  chan struct{}
	bytes int64 // read only after done closes
}

type userRouteAuthResult struct {
	status int
	err    error
}

func newUserRouteAuthFixture(t *testing.T) *userRouteAuthFixture {
	t.Helper()
	serverTLS, clientTLS := userRouteAuthTLS(t)
	packet, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	transport := &quic.Transport{Conn: packet}
	listener, err := transport.Listen(serverTLS, userRouteAuthQUICConfig())
	if err != nil {
		transport.Close()
		packet.Close()
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	f := &userRouteAuthFixture{
		ctx: ctx, cancel: cancel, validator: account.NewValidator(), stats: &internet.QuicStatsSet{},
		packet: packet, transport: transport, listener: listener, clientTLS: clientTLS,
	}
	f.old = f.addUser(t, userRouteAuthOldEmail, userRouteAuthPassword)
	f.addUser(t, userRouteAuthControlEmail, userRouteAuthControlAuth)
	t.Cleanup(func() {
		for _, p := range f.peers {
			p.allowRetirement()
			p.conn.CloseWithError(closeErrCodeOK, "synthetic fixture cleanup")
			p.server.CloseWithError(closeErrCodeOK, "synthetic fixture cleanup")
		}
		cancel()
		for _, p := range f.peers {
			userRouteAuthWait(t, p.serveDone, "HTTP/3 server retirement")
			p.mu.Lock()
			children := append([]*userRouteAuthDispatch(nil), p.children...)
			p.mu.Unlock()
			for _, child := range children {
				userRouteAuthWait(t, child.done, "native child retirement")
			}
		}
		finished := make(chan struct{})
		go func() { f.requests.Wait(); close(finished) }()
		userRouteAuthWait(t, finished, "HTTP/3 clients")
		listener.Close()
		transport.Close()
		packet.Close()
	})
	return f
}

func userRouteAuthTLS(t *testing.T) (*tls.Config, *tls.Config) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "synthetic.example"},
		DNSNames: []string{"synthetic.example"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	server := &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
		MinVersion:   tls.VersionTLS13, NextProtos: []string{"h3"},
	}
	client := &tls.Config{RootCAs: roots, ServerName: "synthetic.example", MinVersion: tls.VersionTLS13, NextProtos: []string{"h3"}}
	return server, client
}

func userRouteAuthQUICConfig() *quic.Config {
	return &quic.Config{
		EnableDatagrams: true, MaxDatagramFrameSize: MaxDatagramFrameSize,
		AssumePeerMaxDatagramFrameSize: MaxDatagramFrameSize, DisablePathManager: true,
	}
}

func (f *userRouteAuthFixture) addUser(t *testing.T, email, auth string) *protocol.MemoryUser {
	t.Helper()
	acc, err := (&account.Account{Auth: auth}).AsAccount()
	if err != nil {
		t.Fatal(err)
	}
	user := &protocol.MemoryUser{Email: email, Account: acc}
	if err := f.validator.Add(user); err != nil {
		t.Fatal(err)
	}
	return user
}

func (f *userRouteAuthFixture) credential(t *testing.T, vr bool) string {
	t.Helper()
	auth := userRouteAuthPassword
	if vr {
		auth = userRouteAuthVRPassword
	}
	user := f.validator.Get(auth)
	if user == nil || user.Email != f.old.Email || (user != f.old) != vr {
		t.Fatalf("ordinary/VR fixture did not take the intended lookup path: vr=%v user=%v", vr, user)
	}
	return auth
}

func (f *userRouteAuthFixture) peer(t *testing.T, options userRouteAuthPeerOptions) *userRouteAuthPeer {
	t.Helper()
	conn, err := quic.DialAddr(f.ctx, f.packet.LocalAddr().String(), f.clientTLS.Clone(), userRouteAuthQUICConfig())
	if err != nil {
		t.Fatal(err)
	}
	server, err := f.listener.Accept(f.ctx)
	if err != nil {
		conn.CloseWithError(closeErrCodeOK, "synthetic accept failed")
		t.Fatal(err)
	}
	state := conn.ConnectionState().TLS
	if !state.HandshakeComplete || state.NegotiatedProtocol != "h3" || len(state.VerifiedChains) == 0 {
		conn.CloseWithError(closeErrCodeOK, "synthetic TLS verification failed")
		server.CloseWithError(closeErrCodeOK, "synthetic TLS verification failed")
		t.Fatal("fixture did not verify a real TLS/QUIC handshake")
	}
	p := &userRouteAuthPeer{
		fixture: f, conn: conn, server: server, authFinished: make(chan struct{}),
		retireReady: make(chan struct{}), retireRelease: make(chan struct{}), serveDone: make(chan struct{}),
		dispatches: make(chan *userRouteAuthDispatch, 16),
	}
	p.handler = &httpHandler{
		validator: f.validator, config: &Config{DisablePadding: true, UdpIdleTimeout: 60},
		masqHandler: http.NotFoundHandler(), quicParams: &internet.QuicParams{Congestion: "reno"},
		quicStats: f.stats, addConn: p.dispatch, conn: server,
	}
	if !options.holdRetirement {
		p.allowRetirement()
	}
	f.stats.Add(quicrecovery.Conn(server))
	f.peers = append(f.peers, p)
	h3 := &http3.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer p.authOnce.Do(func() { close(p.authFinished) })
			if options.validateBeforePublish {
				userRouteAuthBrokenBeforePublish(p.handler, w, r)
			} else {
				p.handler.ServeHTTP(w, r)
			}
		}),
		StreamDispatcher: p.handler.StreamDispatcher,
	}
	go func() {
		defer close(p.serveDone)
		_ = h3.ServeQUICConn(server)
		server.CloseWithError(closeErrCodeOK, "synthetic HTTP/3 retired")
		close(p.retireReady)
		<-p.retireRelease
		f.stats.Remove(quicrecovery.Conn(server))
	}()
	p.http = (&http3.Transport{}).NewClientConn(conn)
	return p
}

func (p *userRouteAuthPeer) allowRetirement() {
	p.retireOnce.Do(func() { close(p.retireRelease) })
}

func (p *userRouteAuthPeer) dispatch(conn stat.Connection) {
	child := &userRouteAuthDispatch{conn: conn, done: make(chan struct{})}
	p.mu.Lock()
	p.children = append(p.children, child)
	p.mu.Unlock()
	p.dispatches <- child
	go func() {
		defer close(child.done)
		defer conn.Close()
		child.bytes, _ = io.Copy(conn, conn)
	}()
}

func (p *userRouteAuthPeer) startAuth(t *testing.T, auth string) <-chan userRouteAuthResult {
	t.Helper()
	req := (&http.Request{
		Method: http.MethodPost, URL: &url.URL{Scheme: "https", Host: URLHost, Path: URLPath},
		Header: http.Header{RequestHeaderAuth: []string{auth}},
	}).WithContext(p.fixture.ctx)
	result := make(chan userRouteAuthResult, 1)
	p.fixture.requests.Add(1)
	go func() {
		defer p.fixture.requests.Done()
		resp, err := p.http.RoundTrip(req)
		r := userRouteAuthResult{err: err}
		if resp != nil {
			r.status = resp.StatusCode
			resp.Body.Close()
		}
		result <- r
	}()
	return result
}

func (p *userRouteAuthPeer) authResult(t *testing.T, result <-chan userRouteAuthResult) userRouteAuthResult {
	t.Helper()
	select {
	case r := <-result:
		userRouteAuthWait(t, p.authFinished, "AuthHTTP completion")
		return r
	case <-p.fixture.ctx.Done():
		t.Fatalf("AuthHTTP did not complete: %v", p.fixture.ctx.Err())
		return userRouteAuthResult{}
	}
}

func (p *userRouteAuthPeer) requireAuth(t *testing.T, result <-chan userRouteAuthResult) {
	t.Helper()
	if r := p.authResult(t, result); r.err != nil || r.status != StatusAuthOK {
		t.Fatalf("native AuthHTTP failed: status=%d err=%v", r.status, r.err)
	}
}

func (p *userRouteAuthPeer) requireClosed(t *testing.T) {
	t.Helper()
	userRouteAuthWait(t, p.server.Context().Done(), "server QUIC cancellation")
	userRouteAuthWait(t, p.conn.Context().Done(), "client QUIC CONNECTION_CLOSE")
	var remote *quic.ApplicationError
	if !errors.As(context.Cause(p.conn.Context()), &remote) || !remote.Remote || remote.ErrorCode != closeErrCodeOK {
		t.Fatalf("native peer did not receive the server's close: %v", context.Cause(p.conn.Context()))
	}
}

func (p *userRouteAuthPeer) requireNoDispatch(t *testing.T, want int) {
	t.Helper()
	if stream, err := p.conn.OpenStream(); err == nil {
		stream.CancelRead(0)
		stream.CancelWrite(0)
		t.Fatal("revoked native QUIC still admitted a TCP stream")
	}
	// The server and all its request dispatchers have joined; even an implementation
	// that accepts a locally queued datagram cannot deliver it to this retired owner.
	_ = p.conn.SendDatagram([]byte{0, 0, 0, 2, 'x'})
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.children) != want {
		t.Fatalf("revoked native owner dispatched %d children, want %d", len(p.children), want)
	}
}

func (p *userRouteAuthPeer) nextDispatch(t *testing.T) *userRouteAuthDispatch {
	t.Helper()
	select {
	case child := <-p.dispatches:
		return child
	case <-p.fixture.ctx.Done():
		t.Fatal("native child did not dispatch")
		return nil
	}
}

func (p *userRouteAuthPeer) tcp(t *testing.T, payload []byte) (*interConn, *userRouteAuthDispatch) {
	t.Helper()
	stream, err := p.conn.OpenStreamSync(p.fixture.ctx)
	if err != nil {
		t.Fatal(err)
	}
	client := &interConn{stream: stream, client: true}
	deadline, _ := p.fixture.ctx.Deadline()
	client.SetDeadline(deadline)
	if _, err := client.Write(payload); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(payload))
	if _, err := io.ReadFull(client, got); err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("native TCP echo: got=%q err=%v", got, err)
	}
	child := p.nextDispatch(t)
	if _, ok := child.conn.(*interConn); !ok {
		t.Fatalf("TCP fixture dispatched %T, not native interConn", child.conn)
	}
	return client, child
}

func (p *userRouteAuthPeer) udp(t *testing.T, id uint32, payload []byte) *userRouteAuthDispatch {
	t.Helper()
	packet := make([]byte, 4+len(payload))
	binary.BigEndian.PutUint32(packet, id)
	copy(packet[4:], payload)
	if err := p.conn.SendDatagram(packet); err != nil {
		t.Fatal(err)
	}
	got, err := p.conn.ReceiveDatagram(p.fixture.ctx)
	if err != nil || !bytes.Equal(got, packet) {
		t.Fatalf("native UDP echo: got=%q err=%v", got, err)
	}
	child := p.nextDispatch(t)
	if _, ok := child.conn.(*InterConn); !ok {
		t.Fatalf("UDP fixture dispatched %T, not native InterConn", child.conn)
	}
	return child
}

func (f *userRouteAuthFixture) claimOld() []internet.QuicConn {
	return f.stats.Claim(func(email string) bool { return email == userRouteAuthOldEmail })
}

func userRouteAuthAccountName(vr bool) string {
	if vr {
		return "VR-copy"
	}
	return "ordinary"
}

func userRouteAuthWait(t *testing.T, done <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

// A deliberately invalid test-only schedule. It must remain detectably unsafe;
// this is not a production authentication fallback or hook-controlled bypass.
func userRouteAuthBrokenBeforePublish(h *httpHandler, w http.ResponseWriter, r *http.Request) {
	h.Lock()
	defer h.Unlock()
	user := h.validator.Get(r.Header.Get(RequestHeaderAuth))
	if user == nil {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if current := h.validator.GetByEmail(user.Email); current == nil || current.Email != user.Email {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	userRouteAuthAfterLookup(h, user)
	h.auth, h.user = true, user
	h.quicStats.SetUser(quicrecovery.Conn(h.conn), user.Email)
	userRouteAuthAfterPublish(h, user)
	w.WriteHeader(StatusAuthOK)
}

type userRouteAuthBarrier struct {
	ctx      context.Context
	arrived  chan struct{}
	resume   chan struct{}
	once     sync.Once
	mu       sync.Mutex
	stages   []userRouteAuthStage
	timedOut bool
}

func newUserRouteAuthBarrier(t *testing.T, ctx context.Context, target *httpHandler, stop userRouteAuthStage) *userRouteAuthBarrier {
	t.Helper()
	b := &userRouteAuthBarrier{ctx: ctx, arrived: make(chan struct{}), resume: make(chan struct{})}
	hook := &userRouteAuthObserver{observe: func(stage userRouteAuthStage, h *httpHandler, user *protocol.MemoryUser) {
		if h != target || user.Email != userRouteAuthOldEmail {
			return
		}
		b.mu.Lock()
		b.stages = append(b.stages, stage)
		b.mu.Unlock()
		if stage == stop {
			close(b.arrived)
			select {
			case <-b.resume:
			case <-ctx.Done():
				b.mu.Lock()
				b.timedOut = true
				b.mu.Unlock()
			}
		}
	}}
	if !userRouteAuthTestObserver.CompareAndSwap(nil, hook) {
		t.Fatal("a tagged AuthHTTP test observer is already installed")
	}
	t.Cleanup(func() {
		b.release()
		if !userRouteAuthTestObserver.CompareAndSwap(hook, nil) {
			t.Error("tagged AuthHTTP observer ownership changed")
		}
	})
	return b
}

func (b *userRouteAuthBarrier) wait(t *testing.T) {
	t.Helper()
	select {
	case <-b.arrived:
	case <-b.ctx.Done():
		t.Fatalf("AuthHTTP did not reach the deterministic barrier: %v", b.ctx.Err())
	}
}

func (b *userRouteAuthBarrier) release() {
	b.once.Do(func() { close(b.resume) })
}

func (b *userRouteAuthBarrier) requireStages(t *testing.T, want ...userRouteAuthStage) {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.timedOut || len(b.stages) != len(want) {
		t.Fatalf("AuthHTTP hook sequence=%v want=%v timedOut=%v", b.stages, want, b.timedOut)
	}
	for i := range want {
		if b.stages[i] != want[i] {
			t.Fatalf("AuthHTTP hook sequence=%v want=%v", b.stages, want)
		}
	}
}
