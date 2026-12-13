package eth

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

var errRateLimited = errors.New("429 too many requests")

var errReverted = errors.New("execution reverted: insufficient balance")

func TestDo_ReturnsFirstProviderResult(t *testing.T) {
	a := stubClient(t, "a")
	p := newStubPool(t, time.Second, time.Minute, a)

	var seen []EthClient
	got, err := do(context.Background(), p, func(_ context.Context, e EthClient) (int, error) {
		seen = append(seen, e)
		return 42, nil
	})
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	if got != 42 {
		t.Errorf("result = %d, want 42", got)
	}
	if len(seen) != 1 || seen[0] != a {
		t.Errorf("fn was called %d times, want exactly once on the first provider", len(seen))
	}
}

func TestDo_RetryableErrorFallsBackToNextProvider(t *testing.T) {
	a := stubClient(t, "a")
	b := stubClient(t, "b")
	p := newStubPool(t, time.Second, time.Minute, a, b)

	rec := new(logRecorder)
	p.logger = slog.New(rec)

	var seen []EthClient
	got, err := do(context.Background(), p, func(_ context.Context, e EthClient) (int, error) {
		seen = append(seen, e)
		if e == a {
			return 0, errRateLimited
		}
		return 7, nil
	})
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	if got != 7 {
		t.Errorf("result = %d, want 7 (from the second provider)", got)
	}
	if len(seen) != 2 || seen[0] != a || seen[1] != b {
		t.Errorf("call order = %v, want [a b]", seen)
	}

	if !p.providers[0].inCooldown(time.Now()) {
		t.Error("failed provider was not put into cooldown")
	}
	if p.providers[1].inCooldown(time.Now()) {
		t.Error("healthy provider was put into cooldown")
	}
	if _, ok := rec.find("ethpool provider failed"); !ok {
		t.Error("no log record for the failed provider")
	}
}

func TestDo_NonRetryableErrorStopsImmediately(t *testing.T) {
	a := stubClient(t, "a")
	b := stubClient(t, "b")
	p := newStubPool(t, time.Second, time.Minute, a, b)

	calls := 0
	_, err := do(context.Background(), p, func(_ context.Context, e EthClient) (int, error) {
		calls++
		if e == a {
			return 0, errReverted
		}
		return 1, nil
	})
	if !errors.Is(err, errReverted) {
		t.Fatalf("err = %v, want %v unwrapped", err, errReverted)
	}
	if calls != 1 {
		t.Errorf("fn called %d times, want 1 (reverts must not rotate providers)", calls)
	}
	if p.providers[0].inCooldown(time.Now()) {
		t.Error("a revert must not cool down the provider")
	}
}

func TestDo_AllProvidersFail(t *testing.T) {
	a := stubClient(t, "a")
	b := stubClient(t, "b")
	p := newStubPool(t, time.Second, time.Minute, a, b)

	_, err := do(context.Background(), p, func(context.Context, EthClient) (int, error) {
		return 0, errRateLimited
	})
	if err == nil {
		t.Fatal("do succeeded although every provider failed")
	}
	if !strings.Contains(err.Error(), "all 2 rpc providers failed") {
		t.Errorf("err = %q, want it to mention both providers", err)
	}
	if !errors.Is(err, errRateLimited) {
		t.Errorf("err = %v, want the last error wrapped", err)
	}
}

func TestDo_CanceledContextSkipsCall(t *testing.T) {
	p := newStubPool(t, time.Second, time.Minute, stubClient(t, "a"))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	calls := 0
	_, err := do(ctx, p, func(context.Context, EthClient) (int, error) {
		calls++
		return 0, nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if calls != 0 {
		t.Errorf("fn called %d times, want 0 (context already canceled)", calls)
	}
}

func TestDo_CanceledContextDuringCall(t *testing.T) {
	p := newStubPool(t, time.Second, time.Minute, stubClient(t, "a"))

	ctx, cancel := context.WithCancel(context.Background())
	_, err := do(ctx, p, func(context.Context, EthClient) (int, error) {
		cancel()
		return 0, errRateLimited
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestDo_RequestTimeoutIsRetryable(t *testing.T) {
	a := stubClient(t, "a")
	b := stubClient(t, "b")
	p := newStubPool(t, 50*time.Millisecond, time.Minute, a, b)

	start := time.Now()
	got, err := do(context.Background(), p, func(callCtx context.Context, e EthClient) (int, error) {
		if e == a {
			<-callCtx.Done() // simulate a hanging provider until requestTimeout
			return 0, callCtx.Err()
		}
		return 9, nil
	})
	elapsed := time.Since(start)

	if err != nil {
		t.Fatalf("do: %v", err)
	}
	if got != 9 {
		t.Errorf("result = %d, want 9 (timeout must rotate to the next provider)", got)
	}
	if elapsed < 50*time.Millisecond {
		t.Errorf("elapsed = %v, want >= 50ms (requestTimeout not applied)", elapsed)
	}
	if !p.providers[0].inCooldown(time.Now()) {
		t.Error("timed out provider was not put into cooldown")
	}
}

func TestDo_SkipsProvidersInCooldown(t *testing.T) {
	a := stubClient(t, "a")
	b := stubClient(t, "b")
	p := newStubPool(t, time.Second, time.Minute, a, b)

	p.providers[0].markCooldown(time.Minute) // a is cooling down

	var seen []EthClient
	got, err := do(context.Background(), p, func(_ context.Context, e EthClient) (int, error) {
		seen = append(seen, e)
		return 5, nil
	})
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	if got != 5 {
		t.Errorf("result = %d, want 5", got)
	}
	if len(seen) != 1 || seen[0] != b {
		t.Errorf("fn saw %d providers, want only the healthy one", len(seen))
	}
}

func TestDo_AllProvidersCoolingStillCallsSomeone(t *testing.T) {
	a := stubClient(t, "a")
	b := stubClient(t, "b")
	p := newStubPool(t, time.Second, time.Minute, a, b)

	p.providers[0].markCooldown(time.Minute)
	p.providers[1].markCooldown(time.Minute)

	got, err := do(context.Background(), p, func(context.Context, EthClient) (int, error) {
		return 11, nil
	})
	if err != nil {
		t.Fatalf("do must still call a provider when everyone is cooling: %v", err)
	}
	if got != 11 {
		t.Errorf("result = %d, want 11", got)
	}
}

func TestDo_RoundRobinStartIndex(t *testing.T) {
	a := stubClient(t, "a")
	b := stubClient(t, "b")
	p := newStubPool(t, time.Second, time.Minute, a, b)

	var order []EthClient
	for i := 0; i < 3; i++ {
		_, err := do(context.Background(), p, func(_ context.Context, e EthClient) (int, error) {
			order = append(order, e)
			return 1, nil
		})
		if err != nil {
			t.Fatalf("call %d: %v", i+1, err)
		}
	}

	if len(order) != 3 || order[0] != a || order[1] != b || order[2] != a {
		t.Errorf("rotation order = %v, want [a b a]", order)
	}
}

func TestDo_EmptyPoolReturnsError(t *testing.T) {
	p := newStubPool(t, time.Second, time.Minute)

	_, err := do(context.Background(), p, func(context.Context, EthClient) (int, error) {
		t.Fatal("fn must not run on an empty pool")
		return 0, nil
	})
	if err == nil {
		t.Fatal("do on an empty pool = nil error, want failure (must not panic)")
	}
}
