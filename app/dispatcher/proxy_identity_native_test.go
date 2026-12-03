package dispatcher_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	sm "github.com/sagernet/sing-mux"
	M "github.com/sagernet/sing/common/metadata"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol/proxyidentity"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/inbound"
	_ "github.com/xtls/xray-core/main/distro/all"
	"google.golang.org/protobuf/proto"
)

const (
	proxyIdentityNativeTag     = "native-identity-in"
	proxyIdentityNativeRule    = "native:proxy-identity"
	proxyIdentityNativeDomain  = "diagnostics.example.net"
	proxyIdentityNativeTLSName = "proxy-identity.example.net"
	proxyIdentityNativeBudget  = 10 * time.Second
	proxyIdentityNativeSize    = 8192
)

var proxyIdentityNativeEmails = [2]string{
	"NativeAlice@landing.test;bypass=finance,google;mode=us",
	"NativeBob@landing.test;bypass=finance;mode=hk",
}

type proxyIdentityNativePKI struct {
	cert, key []string
	der       []byte
}

func proxyIdentityNativeCertificate(t *testing.T) proxyIdentityNativePKI {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: proxyIdentityNativeTLSName},
		DNSNames: []string{proxyIdentityNativeTLSName}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true,
		KeyUsage:    x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	lines := func(kind string, data []byte) []string {
		return strings.Split(strings.TrimSpace(string(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: data}))), "\n")
	}
	return proxyIdentityNativePKI{cert: lines("CERTIFICATE", der), key: lines("PRIVATE KEY", keyDER), der: der}
}

func proxyIdentityNativeRandom(t *testing.T, size int) []byte {
	t.Helper()
	value := make([]byte, size)
	if _, err := rand.Read(value); err != nil {
		t.Fatal(err)
	}
	return value
}

func proxyIdentityNativePort(t *testing.T, udp bool) int {
	t.Helper()
	if udp {
		conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := conn.LocalAddr().(*net.UDPAddr).Port
		conn.Close()
		return port
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	return port
}

func proxyIdentityNativeStart(t *testing.T, config map[string]any) *core.Instance {
	t.Helper()
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	instance, err := core.StartInstance("json", raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		done := make(chan error, 1)
		go func() { done <- instance.Close() }()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("close native Core: %v", err)
			}
		case <-time.After(proxyIdentityNativeBudget):
			t.Error("native Core did not close within budget")
		}
	})
	return instance
}

type proxyIdentityNativeCapture struct {
	claims  *proxyidentity.Claims
	nonce   [proxyidentity.NonceSize]byte
	record  []byte
	key     int
	payload []byte
	err     error
}

type proxyIdentityNativeReceiver struct {
	path    string
	records chan proxyIdentityNativeCapture
	stop    func() error
}

type proxyIdentityNativeReadConn struct {
	net.Conn
	reader io.Reader
}

func (c *proxyIdentityNativeReadConn) Read(p []byte) (int, error) { return c.reader.Read(p) }

// The tap is below HTTP/TLS processing, so its bytes are the application wire
// stream after removing precisely one authenticated identity record.
type proxyIdentityNativeTap struct {
	net.Conn
	mu      sync.Mutex
	read    bytes.Buffer
	written bytes.Buffer
}

func (c *proxyIdentityNativeTap) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.mu.Lock()
	c.read.Write(p[:n])
	c.mu.Unlock()
	return n, err
}

func (c *proxyIdentityNativeTap) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	c.mu.Lock()
	c.written.Write(p[:n])
	c.mu.Unlock()
	return n, err
}

func (c *proxyIdentityNativeTap) snapshot(written bool) []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	if written {
		return bytes.Clone(c.written.Bytes())
	}
	return bytes.Clone(c.read.Bytes())
}

func proxyIdentityNativeListen(t *testing.T, key []byte, serve func(net.Conn) error) *proxyIdentityNativeReceiver {
	t.Helper()
	return proxyIdentityNativeListenKeys(t, [][]byte{key}, serve)
}

func proxyIdentityNativeListenKeys(t *testing.T, keys [][]byte, serve func(net.Conn) error) *proxyIdentityNativeReceiver {
	t.Helper()
	codecs := make([]*proxyidentity.Codec, len(keys))
	for i, key := range keys {
		codec, err := proxyidentity.New(key)
		if err != nil {
			t.Fatal(err)
		}
		codecs[i] = codec
	}
	if len(codecs) == 0 {
		t.Fatal("Unix identity receiver requires a test key")
	}
	// Darwin's sockaddr_un is only 104 bytes; t.TempDir includes long test names.
	dir, err := os.MkdirTemp("/tmp", "xi-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "rx.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	rx := &proxyIdentityNativeReceiver{path: path, records: make(chan proxyIdentityNativeCapture, 128)}
	var mu sync.Mutex
	active := make(map[net.Conn]struct{})
	var workers sync.WaitGroup
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			active[conn] = struct{}{}
			mu.Unlock()
			workers.Add(1)
			go func() {
				defer workers.Done()
				defer func() {
					conn.Close()
					mu.Lock()
					delete(active, conn)
					mu.Unlock()
				}()
				conn.SetDeadline(time.Now().Add(proxyIdentityNativeBudget))
				capture := proxyIdentityNativeCapture{key: -1}
				first := make([]byte, proxyidentity.PrefixSize)
				n, readErr := io.ReadFull(conn, first)
				capture.err = readErr
				if readErr != nil {
					capture.payload = bytes.Clone(first[:n])
				}
				var stream net.Conn = conn
				if capture.err == nil {
					if bytes.Equal(first[:12], []byte("\r\n\r\n\x00\r\nQUIT\n")) {
						capture.record = bytes.Clone(first)
						var size int
						size, capture.err = proxyidentity.RecordSize(first)
						if capture.err == nil {
							record := make([]byte, size)
							copy(record, first)
							_, capture.err = io.ReadFull(conn, record[len(first):])
							if capture.err == nil {
								capture.record = record
								capture.err = proxyidentity.ErrRecord
								for i, codec := range codecs {
									claims, nonce, err := codec.OpenRecord(record)
									if err == nil {
										capture.claims, capture.nonce, capture.err, capture.key = claims, nonce, nil, i
										break
									}
								}
							}
						}
					} else {
						stream = &proxyIdentityNativeReadConn{Conn: conn, reader: io.MultiReader(bytes.NewReader(first), conn)}
					}
				}
				if capture.err == nil {
					tap := &proxyIdentityNativeTap{Conn: stream}
					capture.err = serve(tap)
					capture.payload = tap.snapshot(false)
				}
				rx.records <- capture
			}()
		}
	}()
	var stopOnce sync.Once
	var stopErr error
	rx.stop = func() error {
		stopOnce.Do(func() {
			listener.Close()
			<-stopped // Accept cannot add another worker past this point.
			mu.Lock()
			for conn := range active {
				conn.Close()
			}
			mu.Unlock()
			done := make(chan struct{})
			go func() { workers.Wait(); close(done) }()
			select {
			case <-done:
				close(rx.records)
			case <-time.After(proxyIdentityNativeBudget):
				stopErr = fmt.Errorf("Unix receiver workers did not retire within budget")
			}
		})
		return stopErr
	}
	t.Cleanup(func() {
		if err := rx.stop(); err != nil {
			t.Error(err)
			return
		}
		for record := range rx.records {
			t.Errorf("unexpected extra Unix stream: identity=%v bytes=%d err=%v", record.claims != nil, len(record.payload), record.err)
		}
	})
	return rx
}

func (rx *proxyIdentityNativeReceiver) take(t *testing.T) proxyIdentityNativeCapture {
	t.Helper()
	select {
	case record, ok := <-rx.records:
		if !ok {
			t.Fatal("Unix receiver stopped before the expected stream arrived")
		}
		if record.err != nil {
			t.Fatalf("Unix receiver: %v", record.err)
		}
		return record
	case <-time.After(proxyIdentityNativeBudget):
		t.Fatal("timed out waiting for Unix receiver")
		return proxyIdentityNativeCapture{}
	}
}

func proxyIdentityNativeEcho(conn net.Conn) error {
	payload := make([]byte, proxyIdentityNativeSize)
	if _, err := io.ReadFull(conn, payload); err != nil {
		return err
	}
	_, err := io.Copy(conn, bytes.NewReader(payload))
	return err
}

type proxyIdentityNativeFixture struct {
	server        *core.Instance
	inboundID     string
	inboundConfig *core.InboundHandlerConfig
	clientConfigs [2]map[string]any
	emails        [2]string
	dials         [2]func(context.Context, string, uint16) (net.Conn, error)
	started       time.Time
}

type proxyIdentityNativeOptions struct {
	emails       [2]string
	stats        bool
	prependRules []any
}

func proxyIdentityNativeCloneJSON(t *testing.T, config map[string]any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	var clone map[string]any
	if err := json.Unmarshal(raw, &clone); err != nil {
		t.Fatal(err)
	}
	return clone
}

func (f *proxyIdentityNativeFixture) cloneInbound() *core.InboundHandlerConfig {
	return proto.Clone(f.inboundConfig).(*core.InboundHandlerConfig)
}

func (f *proxyIdentityNativeFixture) cloneClient(t *testing.T, user int) map[string]any {
	t.Helper()
	return proxyIdentityNativeCloneJSON(t, f.clientConfigs[user])
}

// This dialer creates a real authenticated SS2022 carrier. It never supplies a
// session.Inbound or MemoryUser; only the server can establish the identity.
type proxyIdentityNativeSingDialer struct {
	instance *core.Instance
	lifetime context.Context
}

func (d proxyIdentityNativeSingDialer) DialContext(ctx context.Context, _ string, dest M.Socksaddr) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// sing-mux cancels its connect-only context when offerNew returns. Unlike
	// net.Dialer, core.Dial retains the context for the entire logical stream.
	conn, err := core.Dial(d.lifetime, d.instance, xnet.TCPDestination(xnet.ParseAddress(dest.AddrString()), xnet.Port(dest.Port)))
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(d.lifetime, func() { conn.Close() })
	return &proxyIdentityNativeCarrier{Conn: conn, stop: stop}, nil
}

type proxyIdentityNativeCarrier struct {
	net.Conn
	stop func() bool
}

func (c *proxyIdentityNativeCarrier) Close() error {
	c.stop()
	return c.Conn.Close()
}

func (proxyIdentityNativeSingDialer) ListenPacket(context.Context, M.Socksaddr) (net.PacketConn, error) {
	return nil, os.ErrInvalid
}

func proxyIdentityNativeFixtureFor(t *testing.T, kind string, key []byte, rx *proxyIdentityNativeReceiver, pki proxyIdentityNativePKI, configure ...func(*proxyIdentityNativeOptions)) *proxyIdentityNativeFixture {
	t.Helper()
	f := &proxyIdentityNativeFixture{started: time.Now(), emails: proxyIdentityNativeEmails}
	if kind == "hy2-relay" {
		// Core024 deliberately forbids structured relay identities. Test that
		// contract with plain identities; attrs are covered by native Hy2 above.
		f.emails = [2]string{"NativeOwner@landing.test", "NativeRelay@landing.test"}
	}
	opts := proxyIdentityNativeOptions{emails: f.emails}
	for _, apply := range configure {
		apply(&opts)
	}
	f.emails = opts.emails
	port := proxyIdentityNativePort(t, kind == "hy2" || kind == "hy2-relay")
	secret := func() string { return base64.StdEncoding.EncodeToString(proxyIdentityNativeRandom(t, 16)) }
	master := secret()
	credentials := [2]string{secret(), secret()}
	ids := [2]string{}
	for i := range ids {
		b := proxyIdentityNativeRandom(t, 16)
		b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
		ids[i] = fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
	}
	serverTLS := map[string]any{"certificates": []any{map[string]any{"certificate": pki.cert, "key": pki.key}}}
	clientTLS := map[string]any{
		"serverName": proxyIdentityNativeTLSName, "disableSystemRoot": true,
		"certificates": []any{map[string]any{"usage": "verify", "certificate": pki.cert}},
	}
	stream := func(settings map[string]any) map[string]any {
		return map[string]any{"network": "raw", "security": "tls", "tlsSettings": settings}
	}
	in := map[string]any{"tag": proxyIdentityNativeTag, "listen": "127.0.0.1", "port": port}
	var clients []any
	for i, email := range f.emails {
		user := map[string]any{"email": email}
		switch {
		case strings.HasPrefix(kind, "ss2022"), kind == "anytls":
			user["password"] = credentials[i]
		case strings.HasPrefix(kind, "vless"):
			user["id"] = ids[i]
		case strings.HasPrefix(kind, "hy2"):
			user["auth"] = credentials[i]
			if kind == "hy2-relay" && i == 0 {
				user["relay"] = []string{f.emails[1]}
			}
		default:
			t.Fatalf("unknown native protocol %q", kind)
		}
		clients = append(clients, user)
	}
	switch {
	case strings.HasPrefix(kind, "ss2022"):
		in["protocol"] = "shadowsocks"
		in["settings"] = map[string]any{"method": "2022-blake3-aes-128-gcm", "password": master, "clients": clients, "network": "tcp"}
		if strings.Contains(kind, "singmux-") {
			in["singMux"] = map[string]any{"enabled": true, "maxStreams": 32}
		}
	case strings.HasPrefix(kind, "vless"):
		in["protocol"], in["settings"], in["streamSettings"] = "vless", map[string]any{"decryption": "none", "clients": clients}, stream(serverTLS)
	case kind == "anytls":
		in["protocol"], in["settings"], in["streamSettings"] = "anytls", map[string]any{"clients": clients}, stream(serverTLS)
	case strings.HasPrefix(kind, "hy2"):
		serverTLS["alpn"], clientTLS["alpn"] = []string{"h3"}, []string{"h3"}
		in["protocol"], in["settings"] = "hysteria", map[string]any{"version": 2, "clients": clients}
		in["streamSettings"] = map[string]any{"network": "hysteria", "security": "tls", "tlsSettings": serverTLS, "hysteriaSettings": map[string]any{"version": 2}}
	}
	base := func(ins, outs []any) map[string]any {
		return map[string]any{
			"log": map[string]any{"loglevel": "error", "access": "none"}, "inbounds": ins, "outbounds": outs,
			"policy": map[string]any{"levels": map[string]any{"0": map[string]any{"handshake": 3, "connIdle": 15, "uplinkOnly": 1, "downlinkOnly": 1}}},
		}
	}
	serverConfig := base([]any{in}, []any{
		map[string]any{"tag": "block", "protocol": "blackhole"},
		map[string]any{"tag": "local-service", "protocol": "freedom", "settings": map[string]any{
			"redirect": "unix:" + rx.path, "finalRules": []any{map[string]any{"action": "allow"}},
		}},
	})
	serverConfig["routing"] = map[string]any{"domainStrategy": "AsIs", "rules": []any{
		map[string]any{
			"type": "field", "ruleTag": proxyIdentityNativeRule, "inboundTag": []string{proxyIdentityNativeTag},
			"network": "tcp", "domain": []string{"full:" + proxyIdentityNativeDomain}, "port": "80,443", "outboundTag": "local-service",
			"proxyProtocol": map[string]any{"version": 2, "identity": map[string]any{"key": base64.StdEncoding.EncodeToString(key)}},
		},
		map[string]any{
			"type": "field", "ruleTag": "native:plain", "inboundTag": []string{proxyIdentityNativeTag}, "network": "tcp",
			"domain": []string{"full:ordinary.example.net", "full:" + proxyIdentityNativeDomain}, "outboundTag": "local-service",
		},
	}}
	if opts.stats {
		serverConfig["stats"] = map[string]any{}
		level := serverConfig["policy"].(map[string]any)["levels"].(map[string]any)["0"].(map[string]any)
		level["statsUserUplink"], level["statsUserDownlink"] = true, true
	}
	if len(opts.prependRules) != 0 {
		routingConfig := serverConfig["routing"].(map[string]any)
		routingConfig["rules"] = append(append([]any{}, opts.prependRules...), routingConfig["rules"].([]any)...)
	}
	f.server = proxyIdentityNativeStart(t, serverConfig)
	handler, err := f.server.GetFeature(inbound.ManagerType()).(inbound.Manager).GetHandler(context.Background(), proxyIdentityNativeTag)
	if err != nil {
		t.Fatal(err)
	}
	identity, ok := handler.(interface{ InboundInstanceID() string })
	if !ok || identity.InboundInstanceID() == "" {
		t.Fatal("started native inbound has no runtime instance identity")
	}
	f.inboundID = identity.InboundInstanceID()
	f.inboundConfig = &core.InboundHandlerConfig{
		Tag:              handler.Tag(),
		ReceiverSettings: proto.Clone(handler.ReceiverSettings()).(*serial.TypedMessage),
		ProxySettings:    proto.Clone(handler.ProxySettings()).(*serial.TypedMessage),
	}
	makeOutbound := func(i int) map[string]any {
		out := map[string]any{"tag": "native-client"}
		switch {
		case strings.HasPrefix(kind, "ss2022"):
			out["protocol"] = "shadowsocks"
			out["settings"] = map[string]any{"address": "127.0.0.1", "port": port, "method": "2022-blake3-aes-128-gcm", "password": master + ":" + credentials[i]}
		case strings.HasPrefix(kind, "vless"):
			out["protocol"], out["streamSettings"] = "vless", stream(clientTLS)
			out["settings"] = map[string]any{"address": "127.0.0.1", "port": port, "id": ids[i], "encryption": "none"}
			if kind == "vless-mux" {
				out["mux"] = map[string]any{"enabled": true, "concurrency": 8}
			}
		case kind == "anytls":
			out["protocol"], out["streamSettings"] = "anytls", stream(clientTLS)
			out["settings"] = map[string]any{"address": "127.0.0.1", "port": port, "password": credentials[i]}
		case strings.HasPrefix(kind, "hy2"):
			out["protocol"], out["sendThrough"] = "hysteria", "127.0.0.1"
			out["settings"] = map[string]any{"version": 2, "address": "127.0.0.1", "port": port}
			out["streamSettings"] = map[string]any{"network": "hysteria", "security": "tls", "tlsSettings": clientTLS, "hysteriaSettings": map[string]any{"version": 2, "auth": credentials[i]}}
		}
		return out
	}
	for i := range f.dials {
		out := makeOutbound(i)
		outs := []any{out}
		if kind == "hy2-relay" {
			owner := makeOutbound(0)
			owner["tag"] = "native-owner"
			owner["streamSettings"].(map[string]any)["hysteriaSettings"].(map[string]any)["session"] = map[string]any{
				"minConnections": 1, "maxConnections": 1, "streamsPerConnection": 32, "scaleUpStreams": 16,
			}
			owner["streamSettings"].(map[string]any)["finalmask"] = map[string]any{"quicParams": map[string]any{"keepAlivePeriod": 10}}
			// Both users share this one client's owner pool, rather than creating
			// a separate QUIC connection that would miss the relay-child path.
			relay := map[string]any{"tag": "native-relay", "protocol": "hysteria", "settings": map[string]any{
				"version": 2, "relay": map[string]any{"session": "native-owner", "auth": credentials[1]},
			}}
			clientConfig := base(nil, []any{owner, relay})
			clientConfig["routing"] = map[string]any{"rules": []any{map[string]any{
				"type": "field", "domain": []string{"full:ordinary.example.net", "full:" + proxyIdentityNativeDomain},
				"port": "443", "outboundTag": "native-relay",
			}}}
			client := proxyIdentityNativeStart(t, clientConfig)
			for user := range f.dials {
				f.clientConfigs[user] = proxyIdentityNativeCloneJSON(t, clientConfig)
				f.dials[user] = func(ctx context.Context, domain string, port uint16) (net.Conn, error) {
					return core.Dial(ctx, client, xnet.TCPDestination(xnet.DomainAddress(domain), xnet.Port(port)))
				}
			}
			break
		}
		clientConfig := base(nil, outs)
		f.clientConfigs[i] = proxyIdentityNativeCloneJSON(t, clientConfig)
		client := proxyIdentityNativeStart(t, clientConfig)
		if _, muxProtocol, ok := strings.Cut(kind, "singmux-"); ok {
			lifetime, cancel := context.WithTimeout(context.Background(), 3*proxyIdentityNativeBudget)
			t.Cleanup(cancel)
			muxClient, err := sm.NewClient(sm.Options{
				Dialer: proxyIdentityNativeSingDialer{instance: client, lifetime: lifetime}, Protocol: muxProtocol,
				MaxConnections: 1, MinStreams: 32, Padding: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { muxClient.Close() })
			f.dials[i] = func(ctx context.Context, domain string, port uint16) (net.Conn, error) {
				return muxClient.DialContext(ctx, "tcp", M.ParseSocksaddrHostPort(domain, port))
			}
		} else {
			f.dials[i] = func(ctx context.Context, domain string, port uint16) (net.Conn, error) {
				return core.Dial(ctx, client, xnet.TCPDestination(xnet.DomainAddress(domain), xnet.Port(port)))
			}
		}
	}
	return f
}

func (f *proxyIdentityNativeFixture) check(t *testing.T, record proxyIdentityNativeCapture, user int, marked bool, ruleTags ...string) {
	t.Helper()
	ruleTag := proxyIdentityNativeRule
	if len(ruleTags) == 1 {
		ruleTag = ruleTags[0]
	} else if len(ruleTags) > 1 {
		t.Fatal("one expected identity rule tag is required")
	}
	if !marked {
		if record.claims != nil {
			t.Fatalf("ordinary same-handler stream inherited identity: %v", record.claims)
		}
		return
	}
	c := record.claims
	if c == nil {
		t.Fatal("marked logical stream arrived without identity")
	}
	if c.Email != f.emails[user] || c.CoreInstanceId != f.server.ControlInstanceID() ||
		c.InboundInstanceId != f.inboundID || c.InboundTag != proxyIdentityNativeTag || c.RuleTag != ruleTag {
		t.Fatalf("wrong authenticated logical identity: got=%v user=%q core=%q inbound=%q", c, f.emails[user], f.server.ControlInstanceID(), f.inboundID)
	}
	if c.IssuedUnixNs < f.started.UnixNano() || c.IssuedUnixNs > time.Now().UnixNano() {
		t.Fatalf("identity timestamp outside the real exchange: %d", c.IssuedUnixNs)
	}
}

// Core030 V03/V06/V07 and the binary-stream portion of V10/V16. There are no
// fabricated authenticated sessions, external sites or installed executables.
func TestProxyIdentityNativeAuthenticatedProtocols(t *testing.T) {
	for _, kind := range []string{
		"ss2022", "vless", "anytls", "hy2", "vless-mux",
		"ss2022-singmux-smux", "ss2022-singmux-yamux", "ss2022-singmux-h2mux", "hy2-relay",
	} {
		t.Run(kind, func(t *testing.T) {
			key := proxyIdentityNativeRandom(t, 32)
			rx := proxyIdentityNativeListen(t, key, proxyIdentityNativeEcho)
			f := proxyIdentityNativeFixtureFor(t, kind, key, rx, proxyIdentityNativeCertificate(t))
			type expectation struct {
				user   int
				marked bool
			}
			want := make(map[string]expectation)
			var jobs []func() error
			for round := range 3 {
				for user := range 2 {
					for _, marked := range []bool{true, false} {
						for _, port := range []uint16{80, 443} {
							if kind == "hy2-relay" && (user == 0 && port != 80 || user == 1 && port != 443) {
								continue // Port chooses owner versus relayed user on one pool.
							}
							domain := proxyIdentityNativeDomain
							if !marked {
								domain = "ordinary.example.net"
							}
							payload := make([]byte, proxyIdentityNativeSize)
							for j := range payload {
								payload[j] = byte(j)
							}
							copy(payload, fmt.Sprintf("native/%s/user=%d/round=%d/marked=%t/port=%d\x00", kind, user, round, marked, port))
							want[string(payload)] = expectation{user: user, marked: marked}
							jobs = append(jobs, func() error {
								ctx, cancel := context.WithTimeout(context.Background(), proxyIdentityNativeBudget)
								defer cancel()
								conn, err := f.dials[user](ctx, domain, port)
								if err != nil {
									return err
								}
								// core.Dial's CNC connection deliberately has no-op deadlines.
								stop := context.AfterFunc(ctx, func() { conn.Close() })
								defer stop()
								defer conn.Close()
								if _, err := io.Copy(conn, bytes.NewReader(payload)); err != nil {
									return err
								}
								got := make([]byte, len(payload))
								if _, err := io.ReadFull(conn, got); err != nil {
									return err
								}
								if !bytes.Equal(got, payload) {
									return fmt.Errorf("application echo changed for user %d port %d marked=%v", user, port, marked)
								}
								return nil
							})
						}
					}
				}
			}
			start := make(chan struct{})
			errs := make(chan error, len(jobs))
			var workers sync.WaitGroup
			for _, job := range jobs {
				workers.Add(1)
				go func() { defer workers.Done(); <-start; errs <- job() }()
			}
			close(start)
			workers.Wait()
			close(errs)
			for err := range errs {
				if err != nil {
					t.Errorf("native exchange: %v", err)
				}
			}
			if t.Failed() {
				return
			}
			nonces := make(map[[proxyidentity.NonceSize]byte]bool)
			for range jobs {
				record := rx.take(t)
				expected, ok := want[string(record.payload)]
				if !ok {
					t.Fatalf("unknown, duplicated or changed application bytes (%d bytes)", len(record.payload))
				}
				delete(want, string(record.payload))
				f.check(t, record, expected.user, expected.marked)
				if expected.marked {
					if nonces[record.nonce] {
						t.Fatal("two logical streams reused an identity nonce")
					}
					nonces[record.nonce] = true
				}
			}
		})
	}
}
