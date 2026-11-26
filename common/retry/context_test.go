package retry_test

import (
	"context"
	stderrors "errors"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/retry"
)

func TestBackoffContextAlreadyCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	calls := 0
	err := retry.ExponentialBackoffContext(ctx, 5, 200).On(func() error {
		calls++
		return errorTestOnly
	})
	if !stderrors.Is(err, context.Canceled) || calls != 0 {
		t.Fatalf("err=%v calls=%d; want canceled without a call", err, calls)
	}
}

func TestBackoffContextCancellationDuringMethod(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	err := retry.ExponentialBackoffContext(ctx, 5, 200).On(func() error {
		calls++
		cancel()
		return ctx.Err()
	})
	if !stderrors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("err=%v calls=%d; want canceled after one call", err, calls)
	}
}

func TestBackoffContextCancellationDuringWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		calls := 0
		finished := make(chan error, 1)
		go func() {
			finished <- retry.ExponentialBackoffContext(ctx, 5, 200).On(func() error {
				calls++
				return errorTestOnly
			})
		}()
		synctest.Wait()
		if calls != 2 {
			t.Fatalf("calls=%d; want two before the first nonzero backoff", calls)
		}
		start := time.Now()
		cancel()
		if err := <-finished; !stderrors.Is(err, context.Canceled) {
			t.Fatalf("err=%v; want canceled", err)
		}
		if calls != 2 || time.Since(start) != 0 {
			t.Fatalf("calls=%d elapsed=%v; wait was not interrupted", calls, time.Since(start))
		}
	})
}

func TestBackoffContextDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		start := time.Now()
		calls := 0
		err := retry.ExponentialBackoffContext(ctx, 5, 200).On(func() error {
			calls++
			return errorTestOnly
		})
		if !stderrors.Is(err, context.DeadlineExceeded) || calls != 2 || time.Since(start) != 50*time.Millisecond {
			t.Fatalf("err=%v calls=%d elapsed=%v", err, calls, time.Since(start))
		}
	})
}

func TestBackoffContextPreservesUncanceledSchedule(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, contextual := range []bool{false, true} {
			strategy := retry.ExponentialBackoff(5, 200)
			if contextual {
				strategy = retry.ExponentialBackoffContext(context.Background(), 5, 200)
			}
			start := time.Now()
			var calls []time.Duration
			err := strategy.On(func() error {
				calls = append(calls, time.Since(start))
				return errorTestOnly
			})
			want := []time.Duration{0, 0, 200 * time.Millisecond, 600 * time.Millisecond, 1200 * time.Millisecond}
			if !reflect.DeepEqual(calls, want) || time.Since(start) != 2*time.Second || errors.Cause(err) != retry.ErrRetryFailed {
				t.Fatalf("contextual=%v calls=%v elapsed=%v err=%v", contextual, calls, time.Since(start), err)
			}
		}
	})
}

func TestBackoffContextSuccessfulMethodOwnsResource(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	err := retry.ExponentialBackoffContext(ctx, 5, 200).On(func() error {
		calls++
		cancel()
		return nil
	})
	if err != nil || calls != 1 {
		t.Fatalf("err=%v calls=%d; success must reach the resource owner", err, calls)
	}
}

func TestBackoffContextDoesNotCancelAnotherRequest(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_ = retry.ExponentialBackoffContext(ctx, 5, 200).On(func() error { return errorTestOnly })
	calls := 0
	err := retry.ExponentialBackoffContext(context.Background(), 5, 200).On(func() error {
		calls++
		if calls == 1 {
			return errorTestOnly
		}
		return nil
	})
	if err != nil || calls != 2 {
		t.Fatalf("err=%v calls=%d; another request was affected", err, calls)
	}
}
