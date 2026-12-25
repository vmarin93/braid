package webhookd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

const maxResponseBodyBytes = 4096

type workItem struct {
	deliveryID string
	attempt    int // 1-based attempt number within the current dispatch cycle
}

// Dispatcher fans out webhook deliveries across a bounded worker pool with
// non-blocking backpressure, context-aware retry timers, and graceful shutdown.
type Dispatcher struct {
	cfg   Config
	store Store

	queue chan workItem

	mu     sync.Mutex
	closed bool

	timerCtx    context.Context
	timerCancel context.CancelFunc

	reqCtx    context.Context
	reqCancel context.CancelFunc

	workersWG sync.WaitGroup
	timersWG  sync.WaitGroup
}

// NewDispatcher creates and starts a Dispatcher backed by store.
func NewDispatcher(store Store, cfg Config) *Dispatcher {
	cfg = cfg.withDefaults()
	timerCtx, timerCancel := context.WithCancel(context.Background())
	reqCtx, reqCancel := context.WithCancel(context.Background())

	d := &Dispatcher{
		cfg:         cfg,
		store:       store,
		queue:       make(chan workItem, cfg.QueueSize),
		timerCtx:    timerCtx,
		timerCancel: timerCancel,
		reqCtx:      reqCtx,
		reqCancel:   reqCancel,
	}

	for range cfg.Workers {
		d.workersWG.Add(1)
		go d.worker()
	}
	return d
}

// Enqueue validates endpoint state, enforces idempotency via Store, and submits
// the delivery to the bounded worker queue without blocking callers. If the
// queue is full or closed, the uncommitted delivery is rolled back cleanly.
func (d *Dispatcher) Enqueue(ev Event, endpointID string) (Delivery, error) {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return Delivery{}, ErrDispatcherClosed
	}
	d.mu.Unlock()

	ep, ok := d.store.GetEndpoint(endpointID)
	if !ok {
		return Delivery{}, ErrEndpointNotFound
	}
	if !ep.Enabled {
		return Delivery{}, ErrEndpointDisabled
	}

	dlv, err := d.store.CreateDelivery(ev, ep, d.cfg.Clock())
	if err != nil {
		return Delivery{}, err
	}

	if err := d.push(workItem{deliveryID: dlv.ID, attempt: 1}); err != nil {
		d.store.RollbackDelivery(dlv.ID)
		return Delivery{}, err
	}
	return dlv, nil
}

// ReplayDeadLetter moves a dead-lettered delivery back into the worker queue
// with a fresh retry budget, reverting to DLQ if the queue cannot accept it.
func (d *Dispatcher) ReplayDeadLetter(deliveryID string) (Delivery, error) {
	dlv, err := d.store.RequeueDeadLetter(deliveryID, d.cfg.Clock())
	if err != nil {
		return Delivery{}, err
	}
	if err := d.push(workItem{deliveryID: dlv.ID, attempt: 1}); err != nil {
		d.store.RevertDeadLetter(dlv.ID, d.cfg.Clock())
		return Delivery{}, err
	}
	return dlv, nil
}

// Close stops accepting new deliveries, cancels pending retry timers, and waits
// for in-flight HTTP requests to finish or ctx to expire (canceling lingering
// HTTP requests if ctx times out).
func (d *Dispatcher) Close(ctx context.Context) error {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return nil
	}
	d.closed = true
	d.timerCancel()
	close(d.queue)
	d.mu.Unlock()

	done := make(chan struct{})
	go func() {
		// Wait for workers before timers so no worker can add to timersWG during Wait.
		d.workersWG.Wait()
		d.timersWG.Wait()
		d.reqCancel()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		d.reqCancel()
		return ctx.Err()
	}
}

func (d *Dispatcher) push(item workItem) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return ErrDispatcherClosed
	}
	select {
	case d.queue <- item:
		return nil
	default:
		return ErrQueueFull
	}
}

func (d *Dispatcher) worker() {
	defer d.workersWG.Done()
	for item := range d.queue {
		d.process(item)
	}
}

func (d *Dispatcher) process(item workItem) {
	dlv, ok := d.store.GetDelivery(item.deliveryID)
	if !ok {
		return
	}
	ep, ok := d.store.GetEndpoint(dlv.EndpointID)
	if !ok || !ep.Enabled {
		_ = d.store.RecordAttempt(dlv.ID, AttemptRecord{
			StartedAt: d.cfg.Clock(),
			Error:     "endpoint unavailable",
		}, StateDeadLetter, time.Time{}, d.cfg.Clock())
		return
	}

	now := d.cfg.Clock()
	if err := d.store.MarkInFlight(dlv.ID, now); err != nil {
		return
	}

	statusCode, retryAfter, reqErr := d.sendOnce(ep, dlv, now)
	finishedAt := d.cfg.Clock()

	rec := AttemptRecord{
		StartedAt:  now,
		Duration:   finishedAt.Sub(now),
		StatusCode: statusCode,
	}
	if reqErr != nil {
		rec.Error = reqErr.Error()
	}

	if reqErr == nil && statusCode >= 200 && statusCode <= 299 {
		_ = d.store.RecordAttempt(dlv.ID, rec, StateDelivered, time.Time{}, finishedAt)
		return
	}

	retryable := reqErr != nil || isRetryableStatus(statusCode)
	if !retryable || item.attempt >= d.cfg.MaxAttempts {
		_ = d.store.RecordAttempt(dlv.ID, rec, StateDeadLetter, time.Time{}, finishedAt)
		return
	}

	delay := computeBackoff(item.attempt, d.cfg.BaseBackoff, d.cfg.MaxBackoff, retryAfter, finishedAt, d.cfg.RandFloat64)
	nextAt := finishedAt.Add(delay)
	_ = d.store.RecordAttempt(dlv.ID, rec, StatePending, nextAt, finishedAt)
	d.scheduleRetry(workItem{deliveryID: dlv.ID, attempt: item.attempt + 1}, delay)
}

func (d *Dispatcher) sendOnce(ep Endpoint, dlv Delivery, now time.Time) (int, string, error) {
	ctx, cancel := context.WithTimeout(d.reqCtx, d.cfg.RequestTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep.URL, bytes.NewReader(dlv.Payload))
	if err != nil {
		return 0, "", fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(HeaderDeliveryID, dlv.ID)
	req.Header.Set(HeaderEventTopic, dlv.Topic)
	req.Header.Set(HeaderSignature, Sign(dlv.Payload, now, ep.SigningSecret, ep.PreviousSecret))

	resp, err := d.cfg.HTTPClient.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()

	// Drain up to 4 KiB so the underlying TCP connection can be reused without
	// allowing a misbehaving receiver to exhaust worker memory.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxResponseBodyBytes))
	return resp.StatusCode, resp.Header.Get("Retry-After"), nil
}

func (d *Dispatcher) scheduleRetry(next workItem, delay time.Duration) {
	// Gate Add(1) under d.mu so Close() cannot race timersWG.Wait() with Add(1).
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return
	}
	d.timersWG.Add(1)
	d.mu.Unlock()

	go func() {
		defer d.timersWG.Done()
		timer := time.NewTimer(delay)
		defer timer.Stop()

		select {
		case <-d.timerCtx.Done():
			return
		case <-timer.C:
			err := d.push(next)
			if err == nil || errors.Is(err, ErrDispatcherClosed) {
				return
			}
			// Only dead-letter on backpressure (ErrQueueFull), never on shutdown.
			now := d.cfg.Clock()
			_ = d.store.RecordAttempt(next.deliveryID, AttemptRecord{
				StartedAt: now,
				Error:     err.Error(),
			}, StateDeadLetter, time.Time{}, now)
		}
	}()
}
