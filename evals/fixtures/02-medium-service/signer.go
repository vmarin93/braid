package webhookd

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	// HeaderSignature carries the versioned HMAC-SHA256 digest(s) and timestamp:
	// "t=<unix_seconds>,v1=<hex>[,v1=<rotated_hex>]".
	HeaderSignature = "X-Webhook-Signature"
	// HeaderDeliveryID lets receivers deduplicate retried deliveries idempotently.
	HeaderDeliveryID = "X-Webhook-Delivery-Id"
	// HeaderEventTopic identifies the event schema/topic.
	HeaderEventTopic = "X-Webhook-Topic"

	defaultReplayTolerance = 5 * time.Minute
)

var (
	// ErrInvalidSignatureHeader indicates malformed signature header syntax.
	ErrInvalidSignatureHeader = errors.New("webhookd: invalid signature header")
	// ErrTimestampOutOfWindow indicates a stale or far-future signed timestamp.
	ErrTimestampOutOfWindow = errors.New("webhookd: signature timestamp outside replay window")
	// ErrSignatureMismatch indicates no v1 digest matched the receiver's secret.
	ErrSignatureMismatch = errors.New("webhookd: signature mismatch")
)

// Sign builds a versioned HMAC-SHA256 signature header over "<unix_ts>.<payload>".
// When previousSecret is non-empty, both the current and previous digests are
// emitted as separate v1= entries so receivers can rotate secrets without downtime.
func Sign(payload []byte, ts time.Time, secret, previousSecret string) string {
	unixStr := strconv.FormatInt(ts.Unix(), 10)
	primary := hex.EncodeToString(computeHMAC(unixStr, payload, secret))
	if previousSecret == "" || previousSecret == secret {
		return fmt.Sprintf("t=%s,v1=%s", unixStr, primary)
	}
	secondary := hex.EncodeToString(computeHMAC(unixStr, payload, previousSecret))
	return fmt.Sprintf("t=%s,v1=%s,v1=%s", unixStr, primary, secondary)
}

// Verify checks HeaderSignature against secret and enforces a ±tolerance replay
// window relative to now. Comparison uses constant-time hmac.Equal to prevent
// timing side channels.
func Verify(header string, payload []byte, secret string, now time.Time, tolerance time.Duration) error {
	if tolerance <= 0 {
		tolerance = defaultReplayTolerance
	}

	var unixStr string
	var digests []string
	for part := range strings.SplitSeq(header, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok || v == "" {
			return ErrInvalidSignatureHeader
		}
		switch k {
		case "t":
			unixStr = v
		case "v1":
			digests = append(digests, v)
		}
	}
	if unixStr == "" || len(digests) == 0 {
		return ErrInvalidSignatureHeader
	}

	unixSec, err := strconv.ParseInt(unixStr, 10, 64)
	if err != nil {
		return ErrInvalidSignatureHeader
	}
	signedAt := time.Unix(unixSec, 0)
	// Check both directions directly to avoid negating math.MinInt64 on far-future timestamps.
	if now.Sub(signedAt) > tolerance || signedAt.Sub(now) > tolerance {
		return ErrTimestampOutOfWindow
	}

	expected := computeHMAC(unixStr, payload, secret)
	for _, candidateHex := range digests {
		candidate, decErr := hex.DecodeString(candidateHex)
		if decErr != nil {
			continue
		}
		if hmac.Equal(expected, candidate) {
			return nil
		}
	}
	return ErrSignatureMismatch
}

func computeHMAC(unixStr string, payload []byte, secret string) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(unixStr))
	mac.Write([]byte("."))
	mac.Write(payload)
	return mac.Sum(nil)
}
