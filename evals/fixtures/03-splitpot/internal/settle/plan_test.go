package settle

import (
	"testing"
	"time"

	"example.com/splitpot/internal/ledger"
)

func TestComputeCollapsesDebtChainAndHonorsRepayments(t *testing.T) {
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	trip, err := ledger.NewTrip("trip_chain", "Mountain Cabin", ledger.CurrencyUSD, []ledger.Member{
		{ID: "alice", Name: "Alice"},
		{ID: "bob", Name: "Bob"},
		{ID: "carol", Name: "Carol"},
	}, now)
	if err != nil {
		t.Fatalf("NewTrip: %v", err)
	}

	fx := ledger.DefaultFXTable()
	// Alice pays $60 for Alice + Bob (Bob owes Alice $30).
	if _, err := trip.AddExpense(ledger.AddExpenseInput{
		ID:          "exp_1",
		Description: "Groceries",
		PaidBy:      "alice",
		AmountMinor: 6000,
		Currency:    ledger.CurrencyUSD,
		Mode:        ledger.SplitEqual,
		Shares:      []ledger.ShareInput{{MemberID: "alice"}, {MemberID: "bob"}},
	}, fx, now); err != nil {
		t.Fatalf("AddExpense 1: %v", err)
	}

	// Bob pays $60 for Bob + Carol (Carol owes Bob $30).
	// Net positions: Alice +$30, Bob $0, Carol -$30 -> collapses to 1 transfer!
	if _, err := trip.AddExpense(ledger.AddExpenseInput{
		ID:          "exp_2",
		Description: "Firewood",
		PaidBy:      "bob",
		AmountMinor: 6000,
		Currency:    ledger.CurrencyUSD,
		Mode:        ledger.SplitEqual,
		Shares:      []ledger.ShareInput{{MemberID: "bob"}, {MemberID: "carol"}},
	}, fx, now); err != nil {
		t.Fatalf("AddExpense 2: %v", err)
	}

	plan, err := Compute(trip)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if len(plan.Transfers) != 1 {
		t.Fatalf("transfers len = %d, want 1 (%+v)", len(plan.Transfers), plan.Transfers)
	}
	tr := plan.Transfers[0]
	if tr.FromID != "carol" || tr.ToID != "alice" || tr.AmountMinor != 3000 {
		t.Fatalf("transfer = %+v, want carol -> alice 3000", tr)
	}

	// Recording Carol's repayment settles the entire trip.
	if _, err := trip.AddRepayment("rep_1", "carol", "alice", 3000, "Venmo", now); err != nil {
		t.Fatalf("AddRepayment: %v", err)
	}
	settledPlan, err := Compute(trip)
	if err != nil {
		t.Fatalf("Compute after repayment: %v", err)
	}
	if !settledPlan.FullySettled {
		t.Fatalf("expected FullySettled=true, got transfers=%+v", settledPlan.Transfers)
	}
}
