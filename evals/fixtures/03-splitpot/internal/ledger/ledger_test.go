package ledger

import (
	"errors"
	"math"
	"testing"
	"time"
)

func TestParseAndFormatMoney(t *testing.T) {
	tests := []struct {
		raw     string
		cur     Currency
		want    int64
		wantFmt string
		wantErr bool
	}{
		{raw: "19.99", cur: CurrencyUSD, want: 1999, wantFmt: "$19.99"},
		{raw: "100", cur: CurrencyEUR, want: 10000, wantFmt: "€100.00"},
		{raw: "42.5", cur: CurrencyGBP, want: 4250, wantFmt: "£42.50"},
		{raw: "3500", cur: CurrencyJPY, want: 3500, wantFmt: "¥3500"},
		{raw: "3500.5", cur: CurrencyJPY, wantErr: true},
		{raw: "10.123", cur: CurrencyUSD, wantErr: true},
		{raw: "-5.00", cur: CurrencyUSD, wantErr: true},
		{raw: "10.+5", cur: CurrencyUSD, wantErr: true},
		{raw: "10.-0", cur: CurrencyUSD, wantErr: true},
		{raw: "10.+", cur: CurrencyUSD, wantErr: true},
	}

	for _, tc := range tests {
		got, err := ParseMinor(tc.raw, tc.cur)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseMinor(%q, %s) expected error, got %d", tc.raw, tc.cur, got)
			}
			continue
		}
		if err != nil {
			t.Fatalf("ParseMinor(%q, %s) unexpected err: %v", tc.raw, tc.cur, err)
		}
		if got != tc.want {
			t.Errorf("ParseMinor(%q, %s) = %d, want %d", tc.raw, tc.cur, got, tc.want)
		}
		if fmtGot := FormatMoney(got, tc.cur); fmtGot != tc.wantFmt {
			t.Errorf("FormatMoney(%d, %s) = %q, want %q", got, tc.cur, fmtGot, tc.wantFmt)
		}
	}

	// FormatMoney must handle math.MinInt64 without overflowing negation.
	if got := FormatMoney(math.MinInt64, CurrencyJPY); got != "-¥9223372036854775808" {
		t.Errorf("FormatMoney(MinInt64, JPY) = %q", got)
	}
}

func TestComputeSharesOverflowProtection(t *testing.T) {
	members := map[string]bool{"a": true, "b": true, "c": true}

	// Exact shares whose sum would wrap int64 back to 1000 must be rejected.
	_, err := ComputeShares(1000, SplitExact, []ShareInput{
		{MemberID: "a", Value: 6148914691236517206},
		{MemberID: "b", Value: 6148914691236517206},
		{MemberID: "c", Value: 6148914691236518204},
	}, members)
	if !errors.Is(err, ErrInvalidSplit) {
		t.Fatalf("overflowing SplitExact err = %v, want ErrInvalidSplit", err)
	}

	// Large total in SplitPercent must conserve exact minor units without int64 overflow.
	hugeTotal := int64(math.MaxInt64 / 2)
	allocs, err := ComputeShares(hugeTotal, SplitPercent, []ShareInput{
		{MemberID: "a", Value: 3334},
		{MemberID: "b", Value: 3333},
		{MemberID: "c", Value: 3333},
	}, members)
	if err != nil {
		t.Fatalf("large SplitPercent: %v", err)
	}
	var sum int64
	for _, a := range allocs {
		sum += a.AmountMinor
	}
	if sum != hugeTotal {
		t.Fatalf("large SplitPercent sum = %d, want %d", sum, hugeTotal)
	}
}

func TestComputeSharesConservationAndLargestRemainder(t *testing.T) {
	members := map[string]bool{"alice": true, "bob": true, "carol": true}

	// $100.00 split equally 3 ways -> 3334, 3333, 3333 (deterministic by ID).
	allocs, err := ComputeShares(10000, SplitEqual, []ShareInput{
		{MemberID: "carol"},
		{MemberID: "alice"},
		{MemberID: "bob"},
	}, members)
	if err != nil {
		t.Fatalf("SplitEqual: %v", err)
	}
	wantEqual := map[string]int64{"alice": 3334, "bob": 3333, "carol": 3333}
	var sum int64
	for _, a := range allocs {
		sum += a.AmountMinor
		if a.AmountMinor != wantEqual[a.MemberID] {
			t.Errorf("equal share[%s] = %d, want %d", a.MemberID, a.AmountMinor, wantEqual[a.MemberID])
		}
	}
	if sum != 10000 {
		t.Fatalf("equal sum = %d, want 10000", sum)
	}

	// Percent split: $10.00 across 33.34%, 33.33%, 33.33% -> largest remainder wins.
	pAllocs, err := ComputeShares(1000, SplitPercent, []ShareInput{
		{MemberID: "alice", Value: 3334},
		{MemberID: "bob", Value: 3333},
		{MemberID: "carol", Value: 3333},
	}, members)
	if err != nil {
		t.Fatalf("SplitPercent: %v", err)
	}
	var pSum int64
	for _, a := range pAllocs {
		pSum += a.AmountMinor
	}
	if pSum != 1000 {
		t.Fatalf("percent sum = %d, want 1000", pSum)
	}
}

func TestTripFXSnapshotAndLocking(t *testing.T) {
	now := time.Date(2026, 4, 1, 18, 0, 0, 0, time.UTC)
	trip, err := NewTrip("trip_lisbon", "Lisbon Weekend", CurrencyEUR, []Member{
		{ID: "ana", Name: "Ana"},
		{ID: "ben", Name: "Ben"},
	}, now)
	if err != nil {
		t.Fatalf("NewTrip: %v", err)
	}

	fx := DefaultFXTable()
	exp, err := trip.AddExpense(AddExpenseInput{
		ID:          "exp_1",
		Description: "Airport train",
		PaidBy:      "ana",
		AmountMinor: 2000, // $20.00 USD converted to EUR
		Currency:    CurrencyUSD,
		Mode:        SplitEqual,
		Shares:      []ShareInput{{MemberID: "ana"}, {MemberID: "ben"}},
	}, fx, now)
	if err != nil {
		t.Fatalf("AddExpense: %v", err)
	}
	// 20.00 USD / 1.08 EUR-per-USD = 18.52 EUR -> 1852 cents.
	if exp.BaseAmountMinor != 1852 {
		t.Fatalf("BaseAmountMinor = %d, want 1852", exp.BaseAmountMinor)
	}

	// Mutating FX table later must not alter stored expense snapshot.
	fx[CurrencyEUR] = 2.00
	if trip.Expenses[0].BaseAmountMinor != 1852 {
		t.Fatalf("historical expense mutated after FX update")
	}

	trip.Lock(now.Add(time.Hour))
	if _, err := trip.AddExpense(AddExpenseInput{
		ID:          "exp_2",
		Description: "Late gelato",
		PaidBy:      "ben",
		AmountMinor: 800,
		Currency:    CurrencyEUR,
		Mode:        SplitEqual,
		Shares:      []ShareInput{{MemberID: "ana"}, {MemberID: "ben"}},
	}, fx, now.Add(2*time.Hour)); !errors.Is(err, ErrTripLocked) {
		t.Fatalf("locked AddExpense err = %v, want ErrTripLocked", err)
	}

	// Repayments remain allowed while trip is locked.
	if _, err := trip.AddRepayment("rep_1", "ben", "ana", 926, "SEPA transfer", now.Add(3*time.Hour)); err != nil {
		t.Fatalf("AddRepayment while locked failed: %v", err)
	}
}
