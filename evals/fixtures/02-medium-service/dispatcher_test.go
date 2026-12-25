package webhookd

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func waitForState(t *testing.T, store Store, id string, want DeliveryState) Delivery {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if d, ok := store.GetDelivery(id); ok && d.State == want {
			return d
		}
		time.Sleep(10 * time.Millisecond)
	}
	d, _ := store.GetDelivery(id)
	t.Fatalf("delivery %s state = %q, want %q (attempts=%d)", id, d.State, want, len(d.Attempts))
	return Delivery{}
}

func TestSignAndVerifyWithRotationAndReplayWindow(t *testing.T) {
	now := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	payload := []byte(`{"invoice":"inv_123"}`)

	hdr := Sign(payload, now, "new_secret", "old_secret")

	if err := Verify(hdr, payload, "new_secret", now.Add(time.Minute), 5*time.Minute); err != nil {
		t.Fatalf("Verify(new_secret) unexpected err: %v", err)
	}
	if err := Verify(hdr, payload, "old_secret", now.Add(time.Minute), 5*time.Minute); err != nil {
		t.Fatalf("Verify(old_secret) unexpected err during rotation: %v", err)
	}
	if err := Verify(hdr, payload, "wrong_secret", now, 5*time.Minute); !errors.Is(err, ErrSignatureMismatch) {
		t.Fatalf("Verify(wrong_secret) err = %v, want ErrSignatureMismatch", err)
	}
	if err := Verify(hdr, payload, "new_secret", now.Add(10*time.Minute), 5*time.Minute); !errors.Is(err, ErrTimestampOutOfWindow) {
		t.Fatalf("Verify(stale) err = %v, want ErrTimestampOutOfWindow", err)
	}
}

func TestEndToEndDeliveryAndIdempotency(t *testing.T) {
	var gotSig atomic.Value
	var gotBody atomic.Value

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotSig.Store(r.Header.Get(HeaderSignature))
		gotBody.Store(string(b))
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()

	store := NewMemoryStore()
	store.PutEndpoint(Endpoint{
		ID:            "ep_billing",
		URL:           srv.URL,
		SigningSecret: "whsec_live",
		Enabled:       true,
	})

	disp := NewDispatcher(store, Config{Workers: 2, BaseBackoff: 5 * time.Millisecond})
	defer func() { _ = disp.Close(context.Background()) }()

	ev := Event{ID: "evt_01", Topic: "invoice.paid", Payload: []byte(`{"amount":4200}`)}
	dlv, err := disp.Enqueue(ev, "ep_billing")
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}

	// Duplicate enqueue for same (event, endpoint) must be rejected.
	if _, err := disp.Enqueue(ev, "ep_billing"); !errors.Is(err, ErrDuplicateDelivery) {
		t.Fatalf("duplicate Enqueue err = %v, want ErrDuplicateDelivery", err)
	}

	done := waitForState(t, store, dlv.ID, StateDelivered)
	if len(done.Attempts) != 1 || done.Attempts[0].StatusCode != http.StatusAccepted {
		t.Fatalf("unexpected attempts: %+v", done.Attempts)
	}

	sig, _ := gotSig.Load().(string)
	body, _ := gotBody.Load().(string)
	if err := Verify(sig, []byte(body), "whsec_live", time.Now(), time.Minute); err != nil {
		t.Fatalf("receiver signature verification failed: %v", err)
	}
}

func TestRetryTransient5xxThenSucceed(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if hits.Add(1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	store := NewMemoryStore()
	store.PutEndpoint(Endpoint{ID: "ep_flaky", URL: srv.URL, SigningSecret: "sec", Enabled: true})

	disp := NewDispatcher(store, Config{
		Workers:     2,
		MaxAttempts: 4,
		BaseBackoff: 5 * time.Millisecond,
		MaxBackoff:  20 * time.Millisecond,
		RandFloat64: func() float64 { return 0.5 },
	})
	defer func() { _ = disp.Close(context.Background()) }()

	dlv, err := disp.Enqueue(Event{ID: "evt_retry", Topic: "order.created", Payload: []byte(`{}`)}, "ep_flaky")
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}

	done := waitForState(t, store, dlv.ID, StateDelivered)
	if len(done.Attempts) != 3 {
		t.Fatalf("attempts = %d, want 3", len(done.Attempts))
	}
}

func TestPermanent4xxSkipsRetriesStraightToDLQAndReplay(t *testing.T) {
	var fail atomic.Bool
	fail.Store(true)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if fail.Load() {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	store := NewMemoryStore()
	store.PutEndpoint(Endpoint{ID: "ep_strict", URL: srv.URL, SigningSecret: "sec", Enabled: true})

	disp := NewDispatcher(store, Config{Workers: 1, MaxAttempts: 5, BaseBackoff: 5 * time.Millisecond})
	defer func() { _ = disp.Close(context.Background()) }()

	dlv, err := disp.Enqueue(Event{ID: "evt_bad", Topic: "user.updated", Payload: []byte(`{}`)}, "ep_strict")
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}

	dlq := waitForState(t, store, dlv.ID, StateDeadLetter)
	if len(dlq.Attempts) != 1 {
		t.Fatalf("permanent 400 should not retry; got %d attempts", len(dlq.Attempts))
	}
	if len(store.ListDeadLetters()) != 1 {
		t.Fatalf("ListDeadLetters() len = %d, want 1", len(store.ListDeadLetters()))
	}

	// Receiver fixes its schema and operator replays the dead letter.
	fail.Store(false)
	if _, err := disp.ReplayDeadLetter(dlv.ID); err != nil {
		t.Fatalf("ReplayDeadLetter: %v", err)
	}
	replayed := waitForState(t, store, dlv.ID, StateDelivered)
	if len(replayed.Attempts) != 2 {
		t.Fatalf("replayed attempts = %d, want 2", len(replayed.Attempts))
	}
}

func TestRetryAfterHeaderClampedToMaxBackoff(t *testing.T) {
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	got := computeBackoff(1, 100*time.Millisecond, 10*time.Second, "3600", now, func() float64 { return 0.5 })
	if got != 10*time.Second {
		t.Fatalf("computeBackoff with Retry-After=3600 = %v, want clamped 10s", got)
	}
	if gotHuge := computeBackoff(1, 100*time.Millisecond, 10*time.Second, "99999999999999", now, nil); gotHuge != 10*time.Second {
		t.Fatalf("computeBackoff with huge Retry-After = %v, want 10s", gotHuge)
	}
	if gotExp := computeBackoff(100, 250*time.Millisecond, 30*time.Second, "", now, func() float64 { return 1.0 }); gotExp != 30*time.Second {
		t.Fatalf("computeBackoff with attempt=100 = %v, want 30s", gotExp)
	}
}

func TestFarFutureTimestampRejectedAndColonKeysDoNotCollide(t *testing.T) {
	now := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	payload := []byte(`{"ok":true}`)
	farFuture := time.Unix(99999999999999, 0)
	hdr := Sign(payload, farFuture, "sec", "")
	if err := Verify(hdr, payload, "sec", now, 5*time.Minute); !errors.Is(err, ErrTimestampOutOfWindow) {
		t.Fatalf("far-future Verify err = %v, want ErrTimestampOutOfWindow", err)
	}

	store := NewMemoryStore()
	epC := Endpoint{ID: "c", URL: "http://example.invalid", Enabled: true}
	epBC := Endpoint{ID: "b:c", URL: "http://example.invalid", Enabled: true}
	if _, err := store.CreateDelivery(Event{ID: "a:b"}, epC, now); err != nil {
		t.Fatalf("CreateDelivery 1: %v", err)
	}
	if _, err := store.CreateDelivery(Event{ID: "a"}, epBC, now); err != nil {
		t.Fatalf("CreateDelivery 2 collided on colon delimiter: %v", err)
	}
}

func TestQueueFullRollsBackStoreSoRetrySucceeds(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-release
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	store := NewMemoryStore()
	store.PutEndpoint(Endpoint{ID: "ep", URL: srv.URL, SigningSecret: "sec", Enabled: true})

	disp := NewDispatcher(store, Config{Workers: 1, QueueSize: 1, RequestTimeout: 2 * time.Second})
	defer func() { _ = disp.Close(context.Background()) }()

	// First fills the single worker; second fills the single queue slot.
	dlv1, err := disp.Enqueue(Event{ID: "e1", Payload: []byte(`{}`)}, "ep")
	if err != nil {
		t.Fatalf("Enqueue e1: %v", err)
	}
	time.Sleep(20 * time.Millisecond) // let worker pull e1
	if _, err := disp.Enqueue(Event{ID: "e2", Payload: []byte(`{}`)}, "ep"); err != nil {
		t.Fatalf("Enqueue e2: %v", err)
	}

	// Third hits ErrQueueFull and must roll back so e3 is not poisoned as duplicate.
	if _, err := disp.Enqueue(Event{ID: "e3", Payload: []byte(`{}`)}, "ep"); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("Enqueue e3 err = %v, want ErrQueueFull", err)
	}

	close(release)
	waitForState(t, store, dlv1.ID, StateDelivered)
	dlv3, err := disp.Enqueue(Event{ID: "e3", Payload: []byte(`{}`)}, "ep")
	if err != nil {
		t.Fatalf("retry Enqueue e3 after drain failed: %v", err)
	}
	waitForState(t, store, dlv3.ID, StateDelivered)
}
