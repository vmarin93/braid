package store

import (
	"errors"
	"testing"
	"time"

	"example.com/splitpot/internal/ledger"
)

func TestOptimisticLockingAndIdempotency(t *testing.T) {
	fixedNow := func() time.Time { return time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC) }
	st := NewMemoryStore(ledger.DefaultFXTable(), fixedNow)

	trip, err := st.CreateTrip("Tokyo Trip", ledger.CurrencyJPY, []ledger.Member{
		{ID: "kai", Name: "Kai"},
		{ID: "mia", Name: "Mia"},
	})
	if err != nil {
		t.Fatalf("CreateTrip: %v", err)
	}

	in := ledger.AddExpenseInput{
		IdempotencyKey: "req-ramen-1",
		Description:    "Ramen dinner",
		PaidBy:         "kai",
		AmountMinor:    3600,
		Currency:       ledger.CurrencyJPY,
		Mode:           ledger.SplitEqual,
		Shares:         []ledger.ShareInput{{MemberID: "kai"}, {MemberID: "mia"}},
	}

	updated, exp1, err := st.AddExpense(trip.ID, trip.Version, in)
	if err != nil {
		t.Fatalf("first AddExpense: %v", err)
	}

	// Double-submit with same IdempotencyKey (even with surrounding whitespace)
	// succeeds idempotently even after Trip.Version has advanced.
	retryIn := in
	retryIn.IdempotencyKey = "  req-ramen-1  "
	again, exp2, err := st.AddExpense(trip.ID, trip.Version, retryIn)
	if err != nil {
		t.Fatalf("idempotent retry AddExpense: %v", err)
	}
	if exp2.ID != exp1.ID || len(again.Expenses) != 1 {
		t.Fatalf("idempotent retry created duplicate: exp1=%s exp2=%s len=%d", exp1.ID, exp2.ID, len(again.Expenses))
	}

	// Negative expectedVersion must not bypass optimistic concurrency control.
	inNeg := in
	inNeg.IdempotencyKey = "req-neg-ver"
	if _, _, err := st.AddExpense(trip.ID, -1, inNeg); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("negative version err = %v, want ErrVersionConflict", err)
	}

	// A different expense using stale version 1 must fail with ErrVersionConflict.
	in2 := in
	in2.IdempotencyKey = "req-coffee-2"
	in2.Description = "Matcha"
	if _, _, err := st.AddExpense(trip.ID, trip.Version, in2); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("stale version err = %v, want ErrVersionConflict", err)
	}

	// Mutating returned trip slice must not affect stored state.
	updated.Expenses[0].Description = "TAMPERED"
	reloaded, err := st.GetTrip(trip.ID)
	if err != nil {
		t.Fatalf("GetTrip: %v", err)
	}
	if reloaded.Expenses[0].Description != "Ramen dinner" {
		t.Fatalf("store was mutated through returned slice: %q", reloaded.Expenses[0].Description)
	}
}
