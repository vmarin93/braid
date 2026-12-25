package ratelimit

import (
	"errors"
	"math"
	"sync"
	"testing"
	"time"
)

func TestNewValidation(t *testing.T) {
	tests := []struct {
		name    string
		rate    float64
		burst   int
		wantErr error
	}{
		{name: "negative rate", rate: -1, burst: 5, wantErr: ErrInvalidRate},
		{name: "NaN rate", rate: math.NaN(), burst: 5, wantErr: ErrInvalidRate},
		{name: "Inf rate", rate: math.Inf(1), burst: 5, wantErr: ErrInvalidRate},
		{name: "negative burst", rate: 10, burst: -1, wantErr: ErrInvalidBurst},
		{name: "zero rate valid", rate: 0, burst: 3, wantErr: nil},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := New(tc.rate, tc.burst, nil)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("New(%v, %d) err = %v, want %v", tc.rate, tc.burst, err, tc.wantErr)
			}
		})
	}
}

func TestAllowAndRefill(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	lim, err := New(10, 2, func() time.Time { return now })
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if !lim.AllowN(now, 2) {
		t.Fatal("initial burst of 2 should be allowed")
	}
	if lim.AllowN(now, 1) {
		t.Fatal("3rd token at same instant should be rejected")
	}

	// After 100ms at 10 tokens/sec, 1 token should be available.
	now = now.Add(100 * time.Millisecond)
	if !lim.AllowN(now, 1) {
		t.Fatal("expected 1 refilled token after 100ms")
	}
}

func TestBackwardClockSkewDoesNotDrainTokens(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	lim, err := New(10, 5, func() time.Time { return t0 })
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if !lim.AllowN(t0, 2) {
		t.Fatal("expected 2 tokens allowed")
	}
	// Timestamp jumps 30 seconds backward.
	skewed := t0.Add(-30 * time.Second)
	if got := lim.TokensAt(skewed); got != 3 {
		t.Fatalf("TokensAt(skewed) = %v, want 3", got)
	}
}

func TestReserveAndCancel(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	lim, err := New(2, 2, func() time.Time { return t0 })
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// Drain initial burst.
	if !lim.AllowN(t0, 2) {
		t.Fatal("drain burst failed")
	}

	// Reserving 2 tokens at 2/s requires waiting 1s.
	res := lim.ReserveN(t0, 2, 1500*time.Millisecond)
	if !res.OK() {
		t.Fatal("reservation within maxWait should succeed")
	}
	if got := res.DelayFrom(t0); got != time.Second {
		t.Fatalf("DelayFrom = %v, want 1s", got)
	}

	// Cancel immediately: restores 2 tokens back to 0 (since bucket was at -2).
	res.CancelAt(t0)
	if got := lim.TokensAt(t0); got != 0 {
		t.Fatalf("TokensAt after cancel = %v, want 0", got)
	}

	// Second cancel must be a no-op (never mint extra tokens).
	res.CancelAt(t0)
	if got := lim.TokensAt(t0); got != 0 {
		t.Fatalf("TokensAt after double cancel = %v, want 0", got)
	}

	// Expired reservation cannot be refunded even when bucket is below burst.
	lim2, err := New(2, 5, func() time.Time { return t0 })
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if !lim2.AllowN(t0, 5) {
		t.Fatal("drain burst failed")
	}
	res2 := lim2.ReserveN(t0, 2, 2*time.Second) // timeToAct = t0 + 1s, tokens = -2
	if !res2.OK() {
		t.Fatal("reservation should succeed")
	}
	tAfter := t0.Add(1500 * time.Millisecond) // tokens = -2 + 3 = 1.0 (< burst 5)
	res2.CancelAt(tAfter)
	if got := lim2.TokensAt(tAfter); got != 1 {
		t.Fatalf("expired cancel minted tokens: got %v, want 1", got)
	}

	// Backward-skewed CancelAt on an immediate reservation must not mint tokens.
	lim3, err := New(2, 5, func() time.Time { return t0 })
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	imm := lim3.ReserveN(t0, 2, 0) // timeToAct == t0, tokens = 3
	if !imm.OK() {
		t.Fatal("immediate reservation should succeed")
	}
	imm.CancelAt(t0.Add(-time.Millisecond))
	if got := lim3.TokensAt(t0); got != 3 {
		t.Fatalf("backward-skewed immediate cancel minted tokens: got %v, want 3", got)
	}
}

func TestSetLimitSettlesOldRateFirst(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	lim, err := New(1, 10, func() time.Time { return t0 })
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if !lim.AllowN(t0, 10) {
		t.Fatal("drain failed")
	}

	// 2 seconds pass at rate=1 -> 2 tokens accrued before switching to rate=100.
	t1 := t0.Add(2 * time.Second)
	if err := lim.SetLimitAt(t1, 100); err != nil {
		t.Fatalf("SetLimitAt: %v", err)
	}
	if got := lim.TokensAt(t1); got != 2 {
		t.Fatalf("TokensAt(t1) = %v, want 2 (must not apply new rate retroactively)", got)
	}
}

func TestZeroRateAndImpossibleBurst(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	lim, err := New(0, 2, func() time.Time { return t0 })
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if lim.ReserveN(t0, 3, time.Hour).OK() {
		t.Fatal("request exceeding burst must fail")
	}
	if !lim.AllowN(t0, 2) {
		t.Fatal("initial burst should succeed even with zero rate")
	}
	if lim.ReserveN(t0, 1, time.Hour).OK() {
		t.Fatal("future reservation at zero rate must fail without dividing by zero")
	}
}

func TestConcurrentAccess(t *testing.T) {
	lim, err := New(1000, 10, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 50 {
				if lim.Allow() {
					continue
				}
				res := lim.ReserveN(time.Now(), 1, 5*time.Millisecond)
				res.CancelAt(time.Now())
			}
		}()
	}
	wg.Wait()
}
