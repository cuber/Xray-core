package burst

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/features/routing"
	"github.com/xtls/xray-core/transport/internet/tagged"
)

func TestFailureThresholdStreakAndRecovery(t *testing.T) {
	for _, threshold := range []int{1, 3} {
		h := NewHealthPing(context.Background(), nil, &HealthPingConfig{
			SamplingCount: 25, Interval: int64(time.Second), FailureThreshold: int32(threshold),
		})
		h.PutResult("probe", 20*time.Millisecond)
		result := h.Results["probe"]
		for i := 1; i <= threshold; i++ {
			h.PutResult("probe", rttFailed)
			stats := result.GetWithCache()
			if stats.Alive != (i < threshold) || stats.Fail != i || stats.ConsecutiveFailures != i || stats.FailureThreshold != threshold || stats.Average != 20*time.Millisecond {
				t.Fatalf("threshold %d, failure %d: %+v", threshold, i, stats)
			}
		}
		for i := 1; i <= 3; i++ {
			h.PutResult("probe", 30*time.Millisecond)
			if stats := result.GetWithCache(); stats.Alive != (i == 3) || stats.ConsecutiveFailures != 0 {
				t.Fatalf("threshold %d, recovery %d: %+v", threshold, i, stats)
			}
		}
		h.PutResult("probe", rttFailed)
		h.PutResult("probe", 30*time.Millisecond)
		if result.Get().ConsecutiveFailures != 0 {
			t.Fatal("interrupted failure streak was not reset")
		}
		if threshold == 3 && !result.Get().Alive {
			t.Fatal("a tolerated failure incorrectly entered recovery")
		}
	}
}

func TestFailureThresholdColdStartAndStale(t *testing.T) {
	h := NewHealthPing(context.Background(), nil, &HealthPingConfig{SamplingCount: 3, FailureThreshold: 3})
	h.PutResult("probe", rttFailed)
	result := h.Results["probe"]
	if result.Get().Alive {
		t.Fatal("first failure admitted without a success")
	}
	for range 3 {
		h.PutResult("probe", time.Millisecond)
	}
	if !result.Get().Alive {
		t.Fatal("did not recover")
	}
	for _, rtt := range result.rtts {
		rtt.time = time.Now().Add(-2 * result.validity)
	}
	if result.GetWithCache().Alive {
		t.Fatal("stale cache retained health")
	}
	h.PutResult("probe", rttFailed)
	if result.Get().Alive || result.Get().ConsecutiveFailures != 1 {
		t.Fatal("stale gap borrowed old health")
	}
	for range 2 {
		h.PutResult("probe", time.Millisecond)
		if result.Get().Alive {
			t.Fatal("stale gap skipped recovery streak")
		}
	}
	h.PutResult("probe", time.Millisecond)
	if !result.Get().Alive {
		t.Fatal("stale recovery did not finish")
	}
	h.Cleanup(nil)
	if len(h.Results) != 0 {
		t.Fatal("removed outbound retained policy state")
	}
}

func TestFailureThresholdProtobufBounds(t *testing.T) {
	for _, tc := range []struct {
		threshold, sampling int32
		valid               bool
	}{
		{0, 0, true},
		{1, 1, true},
		{3, 25, true},
		{1000, 1000, true},
		{-1, 25, false},
		{1001, 2000, false},
		{3, 2, false},
		{11, 0, false},
	} {
		err := ValidatePingGroups([]*HealthPingGroup{{SubjectSelector: []string{"probe"}, PingConfig: &HealthPingConfig{
			FailureThreshold: tc.threshold, SamplingCount: tc.sampling,
		}}})
		if (err == nil) != tc.valid {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
}

func TestFailureThresholdCountsRetryOnce(t *testing.T) {
	old := tagged.Dialer
	t.Cleanup(func() { tagged.Dialer = old })
	var fail atomic.Bool
	var dials atomic.Int32
	tagged.Dialer = func(ctx context.Context, _ routing.Dispatcher, dest xnet.Destination, _ string) (xnet.Conn, error) {
		dials.Add(1)
		if fail.Load() {
			return nil, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp", dest.NetAddr())
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	t.Cleanup(server.Close)
	h := NewHealthPing(context.Background(), nil, &HealthPingConfig{
		Destination: server.URL, Timeout: int64(time.Second), SamplingCount: 25, FailureThreshold: 3,
		Retry: &ProbeRetryConfig{MaxRetries: 3, InitialBackoff: int64(time.Millisecond), MaxBackoff: int64(time.Millisecond)},
	})
	h.Check([]string{"probe"})
	if !h.Results["probe"].Get().Alive {
		t.Fatal("initial HTTP204 was not healthy")
	}
	fail.Store(true)
	dials.Store(0)
	for round := 1; round <= 3; round++ {
		h.Check([]string{"probe"})
		s := h.Results["probe"].Get()
		if s.Alive != (round < 3) || s.Fail != round || s.All != round+1 || s.ConsecutiveFailures != round || dials.Load() != int32(round*4) {
			t.Fatalf("round %d: %+v, dials %d", round, s, dials.Load())
		}
	}
}
