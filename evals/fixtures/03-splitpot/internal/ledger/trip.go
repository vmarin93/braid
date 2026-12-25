package ledger

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	// ErrTripLocked is returned when mutating expenses on a settled/locked trip.
	ErrTripLocked = errors.New("ledger: trip is locked for settlement")
	// ErrInvalidTrip is returned when creating a trip with missing name or members.
	ErrInvalidTrip = errors.New("ledger: invalid trip")
	// ErrInvalidExpense is returned when an expense has missing description or invalid payer.
	ErrInvalidExpense = errors.New("ledger: invalid expense")
	// ErrInvalidRepayment is returned for zero/negative or self repayments.
	ErrInvalidRepayment = errors.New("ledger: invalid repayment")
)

// Member represents a person participating in a trip.
type Member struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Expense is one shared purchase logged against a trip.
type Expense struct {
	ID              string       `json:"id"`
	IdempotencyKey  string       `json:"idempotency_key,omitempty"`
	Description     string       `json:"description"`
	PaidBy          string       `json:"paid_by"`
	OriginalMinor   int64        `json:"original_minor"`
	OriginalCur     Currency     `json:"original_currency"`
	FX              FXSnapshot   `json:"fx"`
	BaseAmountMinor int64        `json:"base_amount_minor"` // converted into Trip.BaseCurrency using FX
	Mode            SplitMode    `json:"mode"`
	Allocations     []Allocation `json:"allocations"`
	CreatedAt       time.Time    `json:"created_at"`
}

// Repayment records a direct settlement transfer between two trip members in
// the trip's base currency.
type Repayment struct {
	ID          string    `json:"id"`
	FromMember  string    `json:"from_member"`
	ToMember    string    `json:"to_member"`
	AmountMinor int64     `json:"amount_minor"`
	Note        string    `json:"note,omitempty"`
	RecordedAt  time.Time `json:"recorded_at"`
}

// Trip is the aggregate root owning members, expenses, repayments, and lock state.
// Version is incremented on every mutation for optimistic concurrency control.
type Trip struct {
	ID           string      `json:"id"`
	Name         string      `json:"name"`
	BaseCurrency Currency    `json:"base_currency"`
	Members      []Member    `json:"members"`
	Expenses     []Expense   `json:"expenses"`
	Repayments   []Repayment `json:"repayments"`
	LockedAt     *time.Time  `json:"locked_at,omitempty"`
	Version      int64       `json:"version"`
	CreatedAt    time.Time   `json:"created_at"`
}

// NewTrip constructs a validated Trip with at least two unique members.
func NewTrip(id, name string, base Currency, members []Member, now time.Time) (Trip, error) {
	name = strings.TrimSpace(name)
	if id == "" || name == "" {
		return Trip{}, fmt.Errorf("%w: id and name are required", ErrInvalidTrip)
	}
	if _, err := ParseCurrency(string(base)); err != nil {
		return Trip{}, err
	}
	if len(members) < 2 {
		return Trip{}, fmt.Errorf("%w: at least 2 members required", ErrInvalidTrip)
	}

	seen := make(map[string]bool, len(members))
	clean := make([]Member, 0, len(members))
	for _, m := range members {
		m.ID = strings.TrimSpace(m.ID)
		m.Name = strings.TrimSpace(m.Name)
		if m.ID == "" || m.Name == "" || seen[m.ID] {
			return Trip{}, fmt.Errorf("%w: duplicate or empty member %q", ErrInvalidTrip, m.ID)
		}
		seen[m.ID] = true
		clean = append(clean, m)
	}

	return Trip{
		ID:           id,
		Name:         name,
		BaseCurrency: base,
		Members:      clean,
		Version:      1,
		CreatedAt:    now,
	}, nil
}

// MemberSet returns a lookup map of member IDs belonging to the trip.
func (t Trip) MemberSet() map[string]bool {
	set := make(map[string]bool, len(t.Members))
	for _, m := range t.Members {
		set[m.ID] = true
	}
	return set
}

// MemberName returns the display name for memberID, falling back to memberID.
func (t Trip) MemberName(memberID string) string {
	for _, m := range t.Members {
		if m.ID == memberID {
			return m.Name
		}
	}
	return memberID
}

// IsLocked reports whether the trip has been frozen for final settlement.
func (t Trip) IsLocked() bool {
	return t.LockedAt != nil
}

// AddExpenseInput carries user-provided fields for creating an Expense.
type AddExpenseInput struct {
	ID             string
	IdempotencyKey string
	Description    string
	PaidBy         string
	AmountMinor    int64
	Currency       Currency
	Mode           SplitMode
	Shares         []ShareInput
}

// AddExpense validates, converts to the trip's base currency via an immutable
// FX snapshot, computes penny-exact shares, and appends the Expense.
func (t *Trip) AddExpense(in AddExpenseInput, fx FXTable, now time.Time) (Expense, error) {
	if t.IsLocked() {
		return Expense{}, ErrTripLocked
	}
	desc := strings.TrimSpace(in.Description)
	if desc == "" {
		return Expense{}, fmt.Errorf("%w: description is required", ErrInvalidExpense)
	}
	if in.AmountMinor <= 0 {
		return Expense{}, fmt.Errorf("%w: amount must be positive", ErrInvalidExpense)
	}

	members := t.MemberSet()
	if !members[in.PaidBy] {
		return Expense{}, fmt.Errorf("%w: payer %q", ErrUnknownMember, in.PaidBy)
	}

	snap, err := fx.Snapshot(in.Currency, t.BaseCurrency)
	if err != nil {
		return Expense{}, err
	}
	baseMinor, err := ConvertToBase(in.AmountMinor, snap)
	if err != nil {
		return Expense{}, err
	}
	if baseMinor <= 0 {
		return Expense{}, fmt.Errorf("%w: converted base amount rounds to zero", ErrInvalidExpense)
	}

	allocs, err := ComputeShares(baseMinor, in.Mode, in.Shares, members)
	if err != nil {
		return Expense{}, err
	}

	exp := Expense{
		ID:              in.ID,
		IdempotencyKey:  strings.TrimSpace(in.IdempotencyKey),
		Description:     desc,
		PaidBy:          in.PaidBy,
		OriginalMinor:   in.AmountMinor,
		OriginalCur:     in.Currency,
		FX:              snap,
		BaseAmountMinor: baseMinor,
		Mode:            in.Mode,
		Allocations:     allocs,
		CreatedAt:       now,
	}
	t.Expenses = append(t.Expenses, exp)
	t.Version++
	return exp, nil
}

// AddRepayment records a repayment between two distinct trip members.
// Repayments are allowed even while a trip is locked so members can pay down
// their final frozen settlement plan.
func (t *Trip) AddRepayment(id, fromID, toID string, amountMinor int64, note string, now time.Time) (Repayment, error) {
	if amountMinor <= 0 {
		return Repayment{}, fmt.Errorf("%w: amount must be positive", ErrInvalidRepayment)
	}
	if fromID == toID {
		return Repayment{}, fmt.Errorf("%w: cannot repay yourself", ErrInvalidRepayment)
	}
	members := t.MemberSet()
	if !members[fromID] || !members[toID] {
		return Repayment{}, ErrUnknownMember
	}

	rep := Repayment{
		ID:          id,
		FromMember:  fromID,
		ToMember:    toID,
		AmountMinor: amountMinor,
		Note:        strings.TrimSpace(note),
		RecordedAt:  now,
	}
	t.Repayments = append(t.Repayments, rep)
	t.Version++
	return rep, nil
}

// Lock freezes new expenses so the settlement numbers stop moving while members
// execute bank transfers.
func (t *Trip) Lock(now time.Time) {
	if t.IsLocked() {
		return
	}
	ts := now
	t.LockedAt = &ts
	t.Version++
}

// Reopen unlocks a trip so forgotten receipts can still be added.
func (t *Trip) Reopen() {
	if !t.IsLocked() {
		return
	}
	t.LockedAt = nil
	t.Version++
}
