package freedom

import (
	"bytes"
	"context"
	"io"
	stdnet "net"
	"testing"
	"time"

	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
)

func identityFreedomConfig() *Config {
	return &Config{DestinationOverride: &DestinationOverride{
		Network: net.Network_UNIX,
		Server:  &protocol.ServerEndpoint{Address: net.NewIPOrDomain(net.DomainAddress("/tmp/identity-test.sock"))},
	}}
}

func TestProxyIdentityFreedomTarget(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*Handler)
		valid  bool
	}{
		{"local", func(*Handler) {}, true},
		{"coalesce-v2", func(h *Handler) { h.config.ProxyProtocol = 2 }, true},
		{"no-config", func(h *Handler) { h.config = nil }, false},
		{"no-redirect", func(h *Handler) { h.config.DestinationOverride = nil }, false},
		{"tcp", func(h *Handler) { h.config.DestinationOverride.Network = net.Network_TCP }, false},
		{"relative", func(h *Handler) {
			h.config.DestinationOverride.Server.Address = net.NewIPOrDomain(net.DomainAddress("relative.sock"))
		}, false},
		{"ip-address", func(h *Handler) { h.config.DestinationOverride.Server.Address = net.NewIPOrDomain(net.LocalHostIP) }, false},
		{"empty-address", func(h *Handler) { h.config.DestinationOverride.Server.Address = &net.IPOrDomain{} }, false},
		{"v1", func(h *Handler) { h.config.ProxyProtocol = 1 }, false},
		{"unknown-version", func(h *Handler) { h.config.ProxyProtocol = 3 }, false},
		{"chain", func(h *Handler) { h.usesDialerProxy = true }, false},
		{"fragment", func(h *Handler) { h.config.Fragment = &Fragment{} }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := &Handler{config: identityFreedomConfig()}
			tc.mutate(h)
			if (h.ValidateProxyIdentityTarget() == nil) != tc.valid {
				t.Fatal("wrong identity target admission")
			}
		})
	}
}

type identityShortWriter struct {
	bytes.Buffer
	limit, calls int
	err          error
}

func (w *identityShortWriter) Write(p []byte) (int, error) {
	w.calls++
	n := min(len(p), w.limit)
	if n < 0 {
		return n, nil
	}
	w.Buffer.Write(p[:n])
	return n, w.err
}

func TestProxyIdentityRecordPartialWrites(t *testing.T) {
	w := &identityShortWriter{limit: 3}
	record := []byte("synthetic-framed-identity")
	if err := writeIdentityRecord(w, record); err != nil || !bytes.Equal(w.Bytes(), record) || w.calls <= 1 {
		t.Fatalf("short writes lost or replayed bytes: %v %q", err, w.Bytes())
	}
	for _, tc := range []struct {
		limit int
		err   error
	}{
		{0, nil}, {-1, nil}, {3, io.ErrClosedPipe},
	} {
		w := &identityShortWriter{limit: tc.limit, err: tc.err}
		if err := writeIdentityRecord(w, record); err == nil || w.calls != 1 {
			t.Fatal("failed header write retried or succeeded")
		}
	}
}

func TestProxyIdentityWriteCancellation(t *testing.T) {
	writer, peer := stdnet.Pipe()
	defer writer.Close()
	defer peer.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- withIdentityWrite(ctx, writer, func() error {
			close(started)
			return writeIdentityRecord(writer, []byte("blocked-identity-record"))
		})
	}()
	<-started
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("canceled blocked prefix succeeded")
		}
	case <-time.After(time.Second):
		t.Fatal("cancel waited for the two-second header deadline")
	}
	called := false
	if err := withIdentityWrite(ctx, writer, func() error { called = true; return nil }); err == nil || called {
		t.Fatal("already canceled prefix attempted an I/O write")
	}
}
