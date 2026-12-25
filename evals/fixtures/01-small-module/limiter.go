// Package ratelimit implements a thread-safe, lazy-refill token-bucket rate
// limiter supporting burst reservations, cancellations, and live rate updates.
package ratelimit

import (
	"errors"
	"math"
	"sync"
	"time"
)

var (
	// ErrInvalidRate is returned when a negative refill rate is configured.
	ErrInvalidRate = errors.New("ratelimit: rate must be non-negative and finite")
	// ErrInvalidBurst is returned when a negative burst capacity is configured.
	ErrInvalidBurst = errors.New("ratelimit: burst must be non-negative")
)

// Clock supplies the current timestamp. Injecting a clock keeps tests
// deterministic and lets callers supply monotonic-safe time sources.
type Clock func() time.Time

// Limiter controls how frequently events may happen using a token bucket.
// Tokens refill continuously on demand (no background goroutine) and may dip
// below zero to represent future reservations that callers must wait out.
type Limiter struct {
	mu         sync.Mutex
	rate       float64 // tokens per second
	burst      int
	tokens     float64
	lastRefill time.Time
	clock      Clock
}

// Reservation holds a future claim on tokens issued by ReserveN.
type Reservation struct {
	ok        bool
	lim       *Limiter
	tokens    int
	timeToAct time.Time
	canceled  bool
}

// New creates a Limiter allowing rate tokens/second with maximum burst size.
// The bucket starts full (tokens == burst). A rate of 0 permits only the
// initial burst and never refills.
func New(rate float64, burst int, clock Clock) (*Limiter, error) {
	if math.IsNaN(rate) || math.IsInf(rate, 0) || rate < 0 {
		return nil, ErrInvalidRate
	}
	if burst < 0 {
		return nil, ErrInvalidBurst
	}
	if clock == nil {
		clock = time.Now
	}
	now := clock()
	return &Limiter{
		rate:       rate,
		burst:      burst,
		tokens:     float64(burst),
		lastRefill: now,
		clock:      clock,
	}, nil
}

// Allow reports whether a single event may happen right now without waiting.
func (l *Limiter) Allow() bool {
	return l.AllowN(l.clock(), 1)
}

// AllowN reports whether n events may happen at time now without waiting.
func (l *Limiter) AllowN(now time.Time, n int) bool {
	return l.ReserveN(now, n, 0).OK()
}

// ReserveN reserves n tokens at time now, succeeding only if the required wait
// does not exceed maxWait. If n <= 0, it succeeds immediately without spending
// tokens. If n > burst, it fails immediately because no wait can accumulate
// more than burst tokens in a single take.
func (l *Limiter) ReserveN(now time.Time, n int, maxWait time.Duration) *Reservation {
	if n <= 0 {
		return &Reservation{ok: true, lim: l, timeToAct: now}
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if n > l.burst {
		return &Reservation{ok: false}
	}

	now, tokens := l.advance(now)

	// Remaining tokens after satisfying this request; negative means debt.
	after := tokens - float64(n)
	var waitDuration time.Duration
	if after < 0 {
		if l.rate == 0 {
			return &Reservation{ok: false}
		}
		waitDuration = durationFromTokens(-after, l.rate)
	}

	if maxWait < 0 || waitDuration > maxWait {
		return &Reservation{ok: false}
	}

	timeToAct := now.Add(waitDuration)
	l.lastRefill = now
	l.tokens = after

	return &Reservation{
		ok:        true,
		lim:       l,
		tokens:    n,
		timeToAct: timeToAct,
	}
}

// SetLimitAt updates the refill rate at time now. Accrued tokens are settled at
// the previous rate first so the new rate does not retroactively rewrite past
// elapsed time.
func (l *Limiter) SetLimitAt(now time.Time, newRate float64) error {
	if math.IsNaN(newRate) || math.IsInf(newRate, 0) || newRate < 0 {
		return ErrInvalidRate
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	now, tokens := l.advance(now)
	l.lastRefill = now
	l.tokens = tokens
	l.rate = newRate
	return nil
}

// SetBurstAt updates the maximum burst capacity at time now. If the current
// balance exceeds the new burst, it is clamped down immediately.
func (l *Limiter) SetBurstAt(now time.Time, newBurst int) error {
	if newBurst < 0 {
		return ErrInvalidBurst
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	now, tokens := l.advance(now)
	l.lastRefill = now
	l.burst = newBurst
	if tokens > float64(newBurst) {
		tokens = float64(newBurst)
	}
	l.tokens = tokens
	return nil
}

// TokensAt returns the available token balance at time now without mutating
// limiter state. Negative values indicate reserved future debt.
func (l *Limiter) TokensAt(now time.Time) float64 {
	l.mu.Lock()
	defer l.mu.Unlock()

	_, tokens := l.advance(now)
	return tokens
}

// advance calculates the token balance at time now without writing back to l.
// Caller must hold l.mu.
func (l *Limiter) advance(now time.Time) (time.Time, float64) {
	// Guard against wall-clock jumps or out-of-order timestamps: never let a
	// negative elapsed duration drain tokens or shift lastRefill backward.
	if now.Before(l.lastRefill) {
		now = l.lastRefill
	}

	elapsed := now.Sub(l.lastRefill)
	delta := elapsed.Seconds() * l.rate
	tokens := l.tokens + delta
	if maxTokens := float64(l.burst); tokens > maxTokens {
		tokens = maxTokens
	}
	return now, tokens
}

// OK reports whether the reservation was granted.
func (r *Reservation) OK() bool {
	return r != nil && r.ok
}

// DelayFrom returns how long the caller must wait from now before acting.
// Returns 0 if the reservation is ready immediately, or math.MaxInt64 if not OK.
func (r *Reservation) DelayFrom(now time.Time) time.Duration {
	if !r.OK() {
		return time.Duration(math.MaxInt64)
	}
	delay := r.timeToAct.Sub(now)
	if delay < 0 {
		return 0
	}
	return delay
}

// CancelAt returns unused reserved tokens to the limiter at time now.
// Double-canceling is a safe no-op, and expired reservations cannot be refunded
// because their slot in time has already elapsed.
func (r *Reservation) CancelAt(now time.Time) {
	if !r.OK() || r.tokens <= 0 {
		return
	}

	l := r.lim
	l.mu.Lock()
	defer l.mu.Unlock()

	if r.canceled {
		return
	}
	r.canceled = true

	// Clamp backward clock skew before checking expiration so a skewed
	// timestamp cannot refund an immediate or already-elapsed reservation.
	now, tokens := l.advance(now)
	if !r.timeToAct.After(now) {
		return
	}

	tokens += float64(r.tokens)
	if maxTokens := float64(l.burst); tokens > maxTokens {
		tokens = maxTokens
	}
	l.lastRefill = now
	l.tokens = tokens
}

func durationFromTokens(tokens, rate float64) time.Duration {
	secs := tokens / rate
	// Clamp before int64 conversion to avoid duration overflow on tiny rates.
	maxSecs := float64(math.MaxInt64) / float64(time.Second)
	if secs >= maxSecs {
		return time.Duration(math.MaxInt64)
	}
	return time.Duration(math.Ceil(secs * float64(time.Second)))
}
