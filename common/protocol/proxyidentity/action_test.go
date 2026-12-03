package proxyidentity

import (
	"sync"
	"testing"
)

func TestActionCountersAndRotationLimit(t *testing.T) {
	action, err := NewAction(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := action.SealRecord(nil); err == nil {
		t.Fatal("missing claims encrypted")
	}
	if emitted, rejected := action.Stats(); emitted != 0 || rejected != 1 || action.Encryptions() != 1 {
		t.Fatal("failed encoding reservation or rejection not accounted")
	}
	var workers sync.WaitGroup
	for range 4 {
		workers.Go(func() {
			for range 100 {
				action.Written()
				action.Reject()
			}
		})
	}
	workers.Wait()
	if emitted, rejected := action.Stats(); emitted != 400 || rejected != 401 {
		t.Fatalf("counter race: emitted=%d rejected=%d", emitted, rejected)
	}
	action.encrypted.Store(1<<32 - 1)
	if record, err := action.SealRecord(&Claims{}); err == nil || record != nil || action.Encryptions() != 1<<32-1 {
		t.Fatal("exhausted action kept encrypting")
	}
	if _, err := NewAction(make([]byte, 31)); err == nil {
		t.Fatal("short key admitted")
	}
}

func BenchmarkActionSealRecord(b *testing.B) {
	action, err := NewAction(make([]byte, 32))
	if err != nil {
		b.Fatal(err)
	}
	claims := &Claims{CoreInstanceId: "core", InboundInstanceId: "inbound", InboundTag: "ss-auto-in", Email: "alice@example.net", RuleTag: "identity", IssuedUnixNs: 1}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := action.SealRecord(claims); err != nil {
			b.Fatal(err)
		}
	}
}
