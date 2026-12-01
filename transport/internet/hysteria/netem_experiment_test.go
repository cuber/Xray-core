//go:build linux

package hysteria

import (
	"testing"
	"time"

	"github.com/xtls/xray-core/transport/internet"
)

type netemArmFence struct {
	h    *lossyHy2
	done <-chan struct{}
}

func newNetemArmFence(t *testing.T, h *lossyHy2) netemArmFence {
	t.Helper()
	if h.serverStats == nil || h.serverStats.Report(false).ConnectionsActive != 1 || h.client.conn == nil {
		t.Fatal("experiment requires one real active connection at each end")
	}
	return netemArmFence{h: h, done: h.client.conn.Context().Done()}
}

func (f netemArmFence) assertClosed(t *testing.T) {
	t.Helper()
	if f.h == nil {
		t.Fatal("experiment did not establish its cleanup fence")
	}
	select {
	case <-f.done:
	default:
		t.Fatal("previous experiment's QUIC connection is still running")
	}
	if f.h.client.conn != nil || f.h.client.tr != nil || f.h.client.pktConn != nil || !f.h.client.forced {
		t.Fatal("previous experiment's client transport did not converge")
	}
	if f.h.serverStats.Report(false).ConnectionsActive != 0 {
		t.Fatal("previous experiment's server connection is still active")
	}
	select {
	case <-f.h.listener.acceptDone:
	default:
		t.Fatal("previous experiment's listener accept loop is still running")
	}
	f.h.listener.mu.Lock()
	closed, remaining := f.h.listener.closed, len(f.h.listener.connections)
	f.h.listener.mu.Unlock()
	if !closed || remaining != 0 {
		t.Fatalf("previous experiment's listener did not converge: closed=%v connections=%d", closed, remaining)
	}
}

func netemSampleNS(raw []time.Duration) []int64 {
	out := make([]int64, len(raw))
	for i, d := range raw {
		out[i] = d.Nanoseconds()
	}
	return out
}

func netemCountersDelta(t *testing.T, before, after internet.QuicCounters) internet.QuicCounters {
	t.Helper()
	delta := func(name string, b, a uint64) uint64 {
		if a < b {
			t.Fatalf("counter %s decreased: %d -> %d", name, b, a)
		}
		return a - b
	}
	return internet.QuicCounters{
		PacketsSent:        delta("PacketsSent", before.PacketsSent, after.PacketsSent),
		BytesSent:          delta("BytesSent", before.BytesSent, after.BytesSent),
		PacketsReceived:    delta("PacketsReceived", before.PacketsReceived, after.PacketsReceived),
		BytesReceived:      delta("BytesReceived", before.BytesReceived, after.BytesReceived),
		PacketsLost:        delta("PacketsLost", before.PacketsLost, after.PacketsLost),
		BytesLost:          delta("BytesLost", before.BytesLost, after.BytesLost),
		SpuriousLosses:     delta("SpuriousLosses", before.SpuriousLosses, after.SpuriousLosses),
		PTOCount:           delta("PTOCount", before.PTOCount, after.PTOCount),
		CopiesSent:         delta("CopiesSent", before.CopiesSent, after.CopiesSent),
		CopyBytesSent:      delta("CopyBytesSent", before.CopyBytesSent, after.CopyBytesSent),
		CopiesSkipped:      delta("CopiesSkipped", before.CopiesSkipped, after.CopiesSkipped),
		DuplicatesReceived: delta("DuplicatesReceived", before.DuplicatesReceived, after.DuplicatesReceived),
	}
}
