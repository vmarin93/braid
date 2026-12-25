// Package webhookd implements an asynchronous webhook delivery service with
// HMAC-SHA256 signing, secret rotation, idempotency deduplication, bounded
// worker concurrency, exponential backoff, and dead-letter queueing.
package webhookd

import (
	"errors"
	"net/http"
	"time"
)

var (
	// ErrDuplicateDelivery is returned when (eventID, endpointID) was already accepted.
	ErrDuplicateDelivery = errors.New("webhookd: duplicate event delivery")
	// ErrEndpointNotFound is returned when dispatching to an unknown endpoint ID.
	ErrEndpointNotFound = errors.New("webhookd: endpoint not found")
	// ErrEndpointDisabled is returned when the target endpoint is paused.
	ErrEndpointDisabled = errors.New("webhookd: endpoint disabled")
	// ErrQueueFull is returned when the bounded work queue cannot accept new jobs.
	ErrQueueFull = errors.New("webhookd: delivery queue full")
	// ErrDispatcherClosed is returned after Close has been called.
	ErrDispatcherClosed = errors.New("webhookd: dispatcher closed")
	// ErrDeliveryNotFound is returned when looking up or replaying an unknown delivery.
	ErrDeliveryNotFound = errors.New("webhookd: delivery not found")
	// ErrNotDeadLettered is returned when attempting to replay a non-DLQ delivery.
	ErrNotDeadLettered = errors.New("webhookd: delivery is not in dead-letter state")
)

// DeliveryState tracks the lifecycle of one (event, endpoint) delivery attempt chain.
type DeliveryState string

const (
	StatePending    DeliveryState = "pending"
	StateInFlight   DeliveryState = "in_flight"
	StateDelivered  DeliveryState = "delivered"
	StateDeadLetter DeliveryState = "dead_letter"
)

// Endpoint describes a registered webhook receiver.
type Endpoint struct {
	ID             string
	URL            string
	SigningSecret  string
	PreviousSecret string // optional prior secret honored during zero-downtime key rotation
	Enabled        bool
}

// Event is an immutable domain payload published for delivery.
type Event struct {
	ID        string
	Topic     string
	Payload   []byte
	CreatedAt time.Time
}

// AttemptRecord captures telemetry from a single HTTP POST attempt.
type AttemptRecord struct {
	Number     int
	StartedAt  time.Time
	Duration   time.Duration
	StatusCode int
	Error      string
}

// Delivery tracks a single Event dispatched to a single Endpoint.
type Delivery struct {
	ID            string
	EventID       string
	EndpointID    string
	Topic         string
	Payload       []byte
	State         DeliveryState
	Attempts      []AttemptRecord
	NextAttemptAt time.Time
	UpdatedAt     time.Time
}

// Config tunes dispatcher concurrency, timeouts, and retry behavior.
type Config struct {
	Workers        int
	QueueSize      int
	MaxAttempts    int
	RequestTimeout time.Duration
	BaseBackoff    time.Duration
	MaxBackoff     time.Duration
	HTTPClient     *http.Client
	Clock          func() time.Time
	RandFloat64    func() float64 // returns [0.0, 1.0) for deterministic jitter in tests
}

func (c Config) withDefaults() Config {
	if c.Workers <= 0 {
		c.Workers = 4
	}
	if c.QueueSize <= 0 {
		c.QueueSize = 64
	}
	if c.MaxAttempts <= 0 {
		c.MaxAttempts = 4
	}
	if c.RequestTimeout <= 0 {
		c.RequestTimeout = 5 * time.Second
	}
	if c.BaseBackoff <= 0 {
		c.BaseBackoff = 250 * time.Millisecond
	}
	if c.MaxBackoff <= 0 {
		c.MaxBackoff = 30 * time.Second
	}
	if c.HTTPClient == nil {
		c.HTTPClient = &http.Client{}
	}
	if c.Clock == nil {
		c.Clock = time.Now
	}
	return c
}
