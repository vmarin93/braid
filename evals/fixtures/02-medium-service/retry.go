package webhookd

import (
	"math"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// isRetryableStatus decides whether an HTTP response warrants another attempt.
// Only 2xx is success; 408 (Request Timeout), 429 (Too Many Requests), and 5xx
// are transient and retryable. All other 4xx codes indicate permanent client or
// schema rejections and skip retries straight to the dead-letter queue.
func isRetryableStatus(statusCode int) bool {
	if statusCode == http.StatusRequestTimeout || statusCode == http.StatusTooManyRequests {
		return true
	}
	return statusCode >= 500 && statusCode <= 599
}

// computeBackoff calculates the next retry delay using full jitter over
// [0, min(maxBackoff, base * 2^(attempt-1))]. If the receiver supplied a valid
// Retry-After header, it takes precedence (still clamped to maxBackoff so a
// hostile or misconfigured receiver cannot park a timer for days).
func computeBackoff(
	attempt int,
	base time.Duration,
	maxBackoff time.Duration,
	retryAfterHeader string,
	now time.Time,
	randFloat func() float64,
) time.Duration {
	if maxBackoff < base {
		maxBackoff = base
	}
	if ra, ok := parseRetryAfter(retryAfterHeader, now); ok {
		if ra < 0 {
			return 0
		}
		if ra > maxBackoff {
			return maxBackoff
		}
		return ra
	}

	if attempt < 1 {
		attempt = 1
	}
	exp := math.Pow(2, float64(attempt-1))
	// Clamp in float64 before converting to time.Duration so high attempts never wrap int64.
	ceilingF := math.Min(float64(base)*exp, float64(maxBackoff))
	if math.IsNaN(ceilingF) || ceilingF <= 0 {
		return 0
	}
	ceiling := time.Duration(ceilingF)

	r := rand.Float64
	if randFloat != nil {
		r = randFloat
	}
	sample := r()
	if sample < 0 {
		sample = 0
	}
	if sample > 1 {
		sample = 1
	}
	return time.Duration(float64(ceiling) * sample)
}

// parseRetryAfter supports both delta-seconds ("120") and RFC 7231 HTTP-date.
func parseRetryAfter(raw string, now time.Time) (time.Duration, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, false
	}
	if secs, err := strconv.ParseInt(raw, 10, 64); err == nil {
		const maxSecs = int64(math.MaxInt64 / time.Second)
		if secs >= maxSecs {
			return time.Duration(math.MaxInt64), true
		}
		if secs <= 0 {
			return 0, true
		}
		return time.Duration(secs) * time.Second, true
	}
	if t, err := http.ParseTime(raw); err == nil {
		return t.Sub(now), true
	}
	return 0, false
}
