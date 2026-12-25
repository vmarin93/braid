package webhookd

import (
	"cmp"
	"fmt"
	"slices"
	"sync"
	"time"
)

// Store abstracts persistence for endpoints, idempotency tracking, deliveries,
// and dead-letter recovery.
type Store interface {
	PutEndpoint(ep Endpoint)
	GetEndpoint(id string) (Endpoint, bool)
	CreateDelivery(ev Event, ep Endpoint, now time.Time) (Delivery, error)
	RollbackDelivery(id string)
	GetDelivery(id string) (Delivery, bool)
	MarkInFlight(id string, now time.Time) error
	RecordAttempt(id string, rec AttemptRecord, nextState DeliveryState, nextAttempt time.Time, now time.Time) error
	ListDeadLetters() []Delivery
	RequeueDeadLetter(id string, now time.Time) (Delivery, error)
	RevertDeadLetter(id string, now time.Time)
}

type deliveryKey struct {
	eventID    string
	endpointID string
}

// MemoryStore is a concurrency-safe in-memory Store implementation that returns
// defensive copies so callers cannot mutate shared delivery slices concurrently.
type MemoryStore struct {
	mu          sync.RWMutex
	endpoints   map[string]Endpoint
	deliveries  map[string]Delivery
	idempotency map[deliveryKey]string
	seq         int64
}

// NewMemoryStore initializes an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		endpoints:   make(map[string]Endpoint),
		deliveries:  make(map[string]Delivery),
		idempotency: make(map[deliveryKey]string),
	}
}

func (s *MemoryStore) PutEndpoint(ep Endpoint) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.endpoints[ep.ID] = ep
}

func (s *MemoryStore) GetEndpoint(id string) (Endpoint, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ep, ok := s.endpoints[id]
	return ep, ok
}

func (s *MemoryStore) CreateDelivery(ev Event, ep Endpoint, now time.Time) (Delivery, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := deliveryKey{eventID: ev.ID, endpointID: ep.ID}
	if _, exists := s.idempotency[key]; exists {
		return Delivery{}, ErrDuplicateDelivery
	}

	s.seq++
	id := fmt.Sprintf("dlv_%06d", s.seq)
	d := Delivery{
		ID:         id,
		EventID:    ev.ID,
		EndpointID: ep.ID,
		Topic:      ev.Topic,
		Payload:    slices.Clone(ev.Payload),
		State:      StatePending,
		UpdatedAt:  now,
	}
	s.deliveries[id] = d
	s.idempotency[key] = id
	return cloneDelivery(d), nil
}

// RollbackDelivery removes an uncommitted delivery and its idempotency entry
// when enqueueing into the worker channel fails (e.g. ErrQueueFull).
func (s *MemoryStore) RollbackDelivery(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	d, ok := s.deliveries[id]
	if !ok {
		return
	}
	delete(s.idempotency, deliveryKey{eventID: d.EventID, endpointID: d.EndpointID})
	delete(s.deliveries, id)
}

func (s *MemoryStore) GetDelivery(id string) (Delivery, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	d, ok := s.deliveries[id]
	if !ok {
		return Delivery{}, false
	}
	return cloneDelivery(d), true
}

func (s *MemoryStore) MarkInFlight(id string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	d, ok := s.deliveries[id]
	if !ok {
		return ErrDeliveryNotFound
	}
	d.State = StateInFlight
	d.UpdatedAt = now
	s.deliveries[id] = d
	return nil
}

// RecordAttempt appends an attempt record (assigning a monotonically increasing
// Number under lock) and transitions the delivery to nextState.
func (s *MemoryStore) RecordAttempt(
	id string,
	rec AttemptRecord,
	nextState DeliveryState,
	nextAttempt time.Time,
	now time.Time,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	d, ok := s.deliveries[id]
	if !ok {
		return ErrDeliveryNotFound
	}
	rec.Number = len(d.Attempts) + 1
	d.Attempts = append(d.Attempts, rec)
	d.State = nextState
	d.NextAttemptAt = nextAttempt
	d.UpdatedAt = now
	s.deliveries[id] = d
	return nil
}

func (s *MemoryStore) ListDeadLetters() []Delivery {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var out []Delivery
	for _, d := range s.deliveries {
		if d.State == StateDeadLetter {
			out = append(out, cloneDelivery(d))
		}
	}
	slices.SortFunc(out, func(a, b Delivery) int {
		return cmp.Compare(a.ID, b.ID)
	})
	return out
}

// RequeueDeadLetter resets a dead-lettered delivery back to StatePending so an
// operator can replay it after fixing a broken receiver endpoint.
func (s *MemoryStore) RequeueDeadLetter(id string, now time.Time) (Delivery, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	d, ok := s.deliveries[id]
	if !ok {
		return Delivery{}, ErrDeliveryNotFound
	}
	if d.State != StateDeadLetter {
		return Delivery{}, ErrNotDeadLettered
	}
	d.State = StatePending
	d.NextAttemptAt = time.Time{}
	d.UpdatedAt = now
	s.deliveries[id] = d
	return cloneDelivery(d), nil
}

// RevertDeadLetter restores a delivery back to StateDeadLetter if pushing a
// replayed item into the worker queue fails.
func (s *MemoryStore) RevertDeadLetter(id string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	d, ok := s.deliveries[id]
	if !ok {
		return
	}
	d.State = StateDeadLetter
	d.UpdatedAt = now
	s.deliveries[id] = d
}

func cloneDelivery(d Delivery) Delivery {
	d.Payload = slices.Clone(d.Payload)
	d.Attempts = slices.Clone(d.Attempts)
	return d
}
