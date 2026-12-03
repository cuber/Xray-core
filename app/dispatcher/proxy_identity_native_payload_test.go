package dispatcher_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"

	"golang.org/x/net/http2"
)

func proxyIdentityNativeApplicationTLS(t *testing.T, pki proxyIdentityNativePKI) (*tls.Config, *tls.Config) {
	t.Helper()
	pair, err := tls.X509KeyPair([]byte(strings.Join(pki.cert, "\n")), []byte(strings.Join(pki.key, "\n")))
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(pki.der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	return &tls.Config{Certificates: []tls.Certificate{pair}, NextProtos: []string{"h2"}, MinVersion: tls.VersionTLS12},
		&tls.Config{RootCAs: roots, ServerName: proxyIdentityNativeTLSName, NextProtos: []string{"h2"}, MinVersion: tls.VersionTLS12}
}

func proxyIdentityNativeHTTPServe(mode string, serverTLS *tls.Config) func(net.Conn) error {
	return func(conn net.Conn) error {
		if mode == "http1" {
			req, err := http.ReadRequest(bufio.NewReader(conn))
			if err != nil {
				return err
			}
			defer req.Body.Close()
			body, err := io.ReadAll(io.LimitReader(req.Body, 16<<10))
			if err != nil {
				return err
			}
			if req.Method != http.MethodPost || req.ProtoMajor != 1 || req.URL.Path != "/identity-wire" {
				return fmt.Errorf("unexpected HTTP/1 request: %s %s %s", req.Method, req.URL, req.Proto)
			}
			response := &http.Response{
				StatusCode: http.StatusOK, ProtoMajor: 1, ProtoMinor: 1, Header: make(http.Header),
				ContentLength: int64(len(body)), Body: io.NopCloser(bytes.NewReader(body)), Close: true,
			}
			return response.Write(conn)
		}
		if mode == "tls-h2" {
			secure := tls.Server(conn, serverTLS.Clone())
			ctx, cancel := context.WithTimeout(context.Background(), proxyIdentityNativeBudget)
			defer cancel()
			if err := secure.HandshakeContext(ctx); err != nil {
				return err
			}
			if secure.ConnectionState().NegotiatedProtocol != "h2" {
				return fmt.Errorf("application TLS did not negotiate h2")
			}
			conn = secure
		}
		served := make(chan error, 1)
		server := &http2.Server{}
		server.ServeConn(conn, &http2.ServeConnOpts{Handler: http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			body, err := io.ReadAll(io.LimitReader(req.Body, 16<<10))
			req.Body.Close()
			if err == nil && (req.Method != http.MethodPost || req.ProtoMajor != 2 || req.URL.Path != "/identity-wire") {
				err = fmt.Errorf("unexpected HTTP/2 request: %s %s %s", req.Method, req.URL, req.Proto)
			}
			if err == nil {
				w.Header().Set("Content-Length", fmt.Sprint(len(body)))
				_, err = w.Write(body)
			} else {
				w.WriteHeader(http.StatusBadRequest)
			}
			served <- err
		})})
		select {
		case err := <-served:
			return err
		default:
			return fmt.Errorf("HTTP/2 connection ended without a request")
		}
	}
}

func proxyIdentityNativeHTTPExchange(ctx context.Context, conn net.Conn, mode, domain string, body []byte, clientTLS *tls.Config) ([]byte, error) {
	tap := &proxyIdentityNativeTap{Conn: conn}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	scheme := "http"
	var application net.Conn = tap
	if mode == "tls-h2" {
		scheme = "https"
		secure := tls.Client(tap, clientTLS.Clone())
		if err := secure.HandshakeContext(ctx); err != nil {
			return nil, err
		}
		if secure.ConnectionState().NegotiatedProtocol != "h2" {
			return nil, fmt.Errorf("client did not negotiate application h2")
		}
		application = secure
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, scheme+"://"+domain+"/identity-wire", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	var response *http.Response
	var client *http2.ClientConn
	if mode == "http1" {
		req.Close = true
		if err := req.Write(application); err != nil {
			return nil, err
		}
		response, err = http.ReadResponse(bufio.NewReader(application), req)
	} else {
		transport := &http2.Transport{AllowHTTP: mode == "h2c"}
		client, err = transport.NewClientConn(application)
		if err == nil {
			defer client.Close()
			response, err = client.RoundTrip(req)
		}
	}
	if err != nil {
		return nil, err
	}
	got, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK || !bytes.Equal(got, body) {
		return nil, fmt.Errorf("HTTP application response changed: status=%d body=%x", response.StatusCode, got)
	}
	if client != nil {
		// PING/ACK confirms that the peer consumed all preceding request and
		// control bytes. Close the underlying logical stream before TLS.Close
		// can enqueue a new alert into the asynchronously closing Core pipe.
		if err := client.Ping(ctx); err != nil {
			return nil, err
		}
		conn.Close()
		client.Close()
	}
	return tap.snapshot(true), nil
}

// Core030 V10: independently capture the client and backend wire bytes. TLS/H2
// compares actual encrypted application records, not a synthetic ClientHello.
func TestProxyIdentityNativeApplicationBytes(t *testing.T) {
	for _, kind := range []string{"ss2022", "vless", "anytls", "hy2"} {
		for _, mode := range []string{"http1", "h2c", "tls-h2"} {
			t.Run(kind+"/"+mode, func(t *testing.T) {
				pki := proxyIdentityNativeCertificate(t)
				serverTLS, clientTLS := proxyIdentityNativeApplicationTLS(t, pki)
				key := proxyIdentityNativeRandom(t, 32)
				rx := proxyIdentityNativeListen(t, key, proxyIdentityNativeHTTPServe(mode, serverTLS))
				f := proxyIdentityNativeFixtureFor(t, kind, key, rx, pki)
				for user := range 2 {
					for _, marked := range []bool{true, false} {
						domain := proxyIdentityNativeDomain
						if !marked {
							domain = "ordinary.example.net"
						}
						port := uint16(80)
						if mode == "tls-h2" {
							port = 443
						}
						ctx, cancel := context.WithTimeout(context.Background(), proxyIdentityNativeBudget)
						conn, err := f.dials[user](ctx, domain, port)
						if err != nil {
							cancel()
							t.Fatal(err)
						}
						body := []byte(fmt.Sprintf("%s/%s/user=%d/marked=%v/", kind, mode, user, marked) + strings.Repeat("\x00\xff\r\nwire", 128))
						wire, err := proxyIdentityNativeHTTPExchange(ctx, conn, mode, domain, body, clientTLS)
						cancel()
						if err != nil {
							t.Fatal(err)
						}
						record := rx.take(t)
						f.check(t, record, user, marked)
						if len(wire) == 0 || !bytes.Equal(wire, record.payload) {
							t.Fatalf("%s wire bytes changed: client=%d sha256=%x backend=%d sha256=%x", mode,
								len(wire), sha256.Sum256(wire), len(record.payload), sha256.Sum256(record.payload))
						}
					}
				}
			})
		}
	}
}
