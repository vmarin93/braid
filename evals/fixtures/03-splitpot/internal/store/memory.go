// Package store provides thread-safe trip persistence with deep-copy isolation,
// optimistic version checks, and idempotent expense creation.
package store

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"example.com/splitpot/internal/ledger"
)

var (
	// ErrTripNotFound is returned when a trip ID does not exist.
	ErrTripNotFound = errors.New("store: trip not found")
	// ErrVersionConflict is returned when an update targets a stale or invalid Trip.Version.
	ErrVersionConflict = errors.New("store: optimistic version conflict")
)

// Store defines the persistence boundary consumed by HTTP handlers.
type Store interface {
	CreateTrip(name string, base ledger.Currency, members []ledger.Member) (ledger.Trip, error)
	GetTrip(id string) (ledger.Trip, error)
	ListTrips() []ledger.Trip
	AddExpense(tripID string, expectedVersion int64, in ledger.AddExpenseInput) (ledger.Trip, ledger.Expense, error)
	AddRepayment(tripID string, expectedVersion int64, fromID, toID string, amountMinor int64, note string) (ledger.Trip, ledger.Repayment, error)
	SetLocked(tripID string, expectedVersion int64, locked bool) (ledger.Trip, error)
}

type expenseIdemKey struct {
	tripID string
	key    string
}

// MemoryStore is an in-memory Store safe for concurrent HTTP requests.
type MemoryStore struct {
	mu          sync.RWMutex
	trips       map[string]ledger.Trip
	idempotency map[expenseIdemKey]string // -> expenseID
	fx          ledger.FXTable
	clock       func() time.Time
	seq         int64
}

// NewMemoryStore creates an initialized MemoryStore.
func NewMemoryStore(fx ledger.FXTable, clock func() time.Time) *MemoryStore {
	if fx == nil {
		fx = ledger.DefaultFXTable()
	}
	if clock == nil {
		clock = time.Now
	}
	return &MemoryStore{
		trips:       make(map[string]ledger.Trip),
		idempotency: make(map[expenseIdemKey]string),
		fx:          fx,
		clock:       clock,
	}
}

func (s *MemoryStore) CreateTrip(name string, base ledger.Currency, members []ledger.Member) (ledger.Trip, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.seq++
	id := fmt.Sprintf("trip_%04d", s.seq)
	trip, err := ledger.NewTrip(id, name, base, members, s.clock())
	if err != nil {
		return ledger.Trip{}, err
	}
	s.trips[id] = cloneTrip(trip)
	return cloneTrip(trip), nil
}

func (s *MemoryStore) GetTrip(id string) (ledger.Trip, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	trip, ok := s.trips[id]
	if !ok {
		return ledger.Trip{}, ErrTripNotFound
	}
	return cloneTrip(trip), nil
}

func (s *MemoryStore) ListTrips() []ledger.Trip {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]ledger.Trip, 0, len(s.trips))
	for _, t := range s.trips {
		out = append(out, cloneTrip(t))
	}
	slices.SortFunc(out, func(a, b ledger.Trip) int {
		return cmp.Compare(a.ID, b.ID)
	})
	return out
}

// AddExpense applies an expense to tripID. If in.IdempotencyKey matches a
// previously recorded expense on the same trip, the existing expense is returned
// without creating a duplicate even if expectedVersion has since advanced.
func (s *MemoryStore) AddExpense(tripID string, expectedVersion int64, in ledger.AddExpenseInput) (ledger.Trip, ledger.Expense, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	trip, ok := s.trips[tripID]
	if !ok {
		return ledger.Trip{}, ledger.Expense{}, ErrTripNotFound
	}

	trimmedKey := strings.TrimSpace(in.IdempotencyKey)
	in.IdempotencyKey = trimmedKey
	if trimmedKey != "" {
		k := expenseIdemKey{tripID: tripID, key: trimmedKey}
		if existingID, exists := s.idempotency[k]; exists {
			for _, e := range trip.Expenses {
				if e.ID == existingID {
					return cloneTrip(trip), cloneExpense(e), nil
				}
			}
		}
	}

	if err := checkVersion(trip.Version, expectedVersion); err != nil {
		return ledger.Trip{}, ledger.Expense{}, err
	}

	s.seq++
	in.ID = fmt.Sprintf("exp_%04d", s.seq)
	exp, err := trip.AddExpense(in, s.fx, s.clock())
	if err != nil {
		return ledger.Trip{}, ledger.Expense{}, err
	}

	s.trips[tripID] = cloneTrip(trip)
	if trimmedKey != "" {
		s.idempotency[expenseIdemKey{tripID: tripID, key: trimmedKey}] = exp.ID
	}
	return cloneTrip(trip), cloneExpense(exp), nil
}

func (s *MemoryStore) AddRepayment(
	tripID string,
	expectedVersion int64,
	fromID, toID string,
	amountMinor int64,
	note string,
) (ledger.Trip, ledger.Repayment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	trip, ok := s.trips[tripID]
	if !ok {
		return ledger.Trip{}, ledger.Repayment{}, ErrTripNotFound
	}
	if err := checkVersion(trip.Version, expectedVersion); err != nil {
		return ledger.Trip{}, ledger.Repayment{}, err
	}

	s.seq++
	id := fmt.Sprintf("rep_%04d", s.seq)
	rep, err := trip.AddRepayment(id, fromID, toID, amountMinor, note, s.clock())
	if err != nil {
		return ledger.Trip{}, ledger.Repayment{}, err
	}
	s.trips[tripID] = cloneTrip(trip)
	return cloneTrip(trip), rep, nil
}

func (s *MemoryStore) SetLocked(tripID string, expectedVersion int64, locked bool) (ledger.Trip, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	trip, ok := s.trips[tripID]
	if !ok {
		return ledger.Trip{}, ErrTripNotFound
	}
	if err := checkVersion(trip.Version, expectedVersion); err != nil {
		return ledger.Trip{}, err
	}

	if locked {
		trip.Lock(s.clock())
	} else {
		trip.Reopen()
	}
	s.trips[tripID] = cloneTrip(trip)
	return cloneTrip(trip), nil
}

func checkVersion(current, expected int64) error {
	if expected < 0 || (expected > 0 && current != expected) {
		return ErrVersionConflict
	}
	return nil
}

func cloneTrip(t ledger.Trip) ledger.Trip {
	t.Members = slices.Clone(t.Members)
	t.Repayments = slices.Clone(t.Repayments)
	if t.LockedAt != nil {
		cp := *t.LockedAt
		t.LockedAt = &cp
	}
	if len(t.Expenses) > 0 {
		exps := make([]ledger.Expense, len(t.Expenses))
		for i, e := range t.Expenses {
			exps[i] = cloneExpense(e)
		}
		t.Expenses = exps
	}
	return t
}

func cloneExpense(e ledger.Expense) ledger.Expense {
	e.Allocations = slices.Clone(e.Allocations)
	return e
}
