// Package settle computes net trip balances and simplifies group debts into
// the minimum practical set of bank transfers.
package settle

import (
	"cmp"
	"errors"
	"slices"

	"example.com/splitpot/internal/ledger"
)

// ErrConservationViolated signals a corrupted ledger whose net balances do not
// sum to zero.
var ErrConservationViolated = errors.New("settle: net balances do not sum to zero")

// Balance summarizes one member's financial position in the trip's base currency.
// Positive NetMinor means the group owes this member; negative means they owe.
type Balance struct {
	MemberID   string `json:"member_id"`
	MemberName string `json:"member_name"`
	PaidMinor  int64  `json:"paid_minor"`
	OwedMinor  int64  `json:"owed_minor"`
	NetMinor   int64  `json:"net_minor"`
}

// Transfer is one recommended payment from a debtor to a creditor.
type Transfer struct {
	FromID      string `json:"from_id"`
	FromName    string `json:"from_name"`
	ToID        string `json:"to_id"`
	ToName      string `json:"to_name"`
	AmountMinor int64  `json:"amount_minor"`
}

// Plan holds both per-member balances and the simplified settlement transfers.
type Plan struct {
	TripID       string          `json:"trip_id"`
	BaseCurrency ledger.Currency `json:"base_currency"`
	TotalSpent   int64           `json:"total_spent"`
	Balances     []Balance       `json:"balances"`
	Transfers    []Transfer      `json:"transfers"`
	FullySettled bool            `json:"fully_settled"`
}

// Compute aggregates every expense and repayment on trip into net balances,
// enforces zero-sum conservation, and greedily pairs the largest debtor with
// the largest creditor until all balances clear.
func Compute(trip ledger.Trip) (Plan, error) {
	paid := make(map[string]int64, len(trip.Members))
	owed := make(map[string]int64, len(trip.Members))
	net := make(map[string]int64, len(trip.Members))

	var totalSpent int64
	for _, exp := range trip.Expenses {
		totalSpent += exp.BaseAmountMinor
		paid[exp.PaidBy] += exp.BaseAmountMinor
		net[exp.PaidBy] += exp.BaseAmountMinor
		for _, alloc := range exp.Allocations {
			owed[alloc.MemberID] += alloc.AmountMinor
			net[alloc.MemberID] -= alloc.AmountMinor
		}
	}

	for _, rep := range trip.Repayments {
		// Sending a repayment reduces the sender's debt (raises net toward 0)
		// and reduces the recipient's credit (lowers net toward 0).
		net[rep.FromMember] += rep.AmountMinor
		net[rep.ToMember] -= rep.AmountMinor
	}

	balances := make([]Balance, 0, len(trip.Members))
	var netSum int64
	for _, m := range trip.Members {
		n := net[m.ID]
		netSum += n
		balances = append(balances, Balance{
			MemberID:   m.ID,
			MemberName: m.Name,
			PaidMinor:  paid[m.ID],
			OwedMinor:  owed[m.ID],
			NetMinor:   n,
		})
	}
	if netSum != 0 {
		return Plan{}, ErrConservationViolated
	}

	slices.SortFunc(balances, func(a, b Balance) int {
		if c := cmp.Compare(b.NetMinor, a.NetMinor); c != 0 {
			return c
		}
		return cmp.Compare(a.MemberID, b.MemberID)
	})

	transfers := simplifyDebts(balances)
	return Plan{
		TripID:       trip.ID,
		BaseCurrency: trip.BaseCurrency,
		TotalSpent:   totalSpent,
		Balances:     balances,
		Transfers:    transfers,
		FullySettled: len(transfers) == 0,
	}, nil
}

type position struct {
	id     string
	name   string
	amount int64 // always positive magnitude
}

func simplifyDebts(balances []Balance) []Transfer {
	var debtors []position
	var creditors []position

	for _, b := range balances {
		switch {
		case b.NetMinor < 0:
			debtors = append(debtors, position{id: b.MemberID, name: b.MemberName, amount: -b.NetMinor})
		case b.NetMinor > 0:
			creditors = append(creditors, position{id: b.MemberID, name: b.MemberName, amount: b.NetMinor})
		}
	}

	var transfers []Transfer
	for len(debtors) > 0 && len(creditors) > 0 {
		sortPositions(debtors)
		sortPositions(creditors)

		d := &debtors[0]
		c := &creditors[0]
		amt := min(d.amount, c.amount)

		transfers = append(transfers, Transfer{
			FromID:      d.id,
			FromName:    d.name,
			ToID:        c.id,
			ToName:      c.name,
			AmountMinor: amt,
		})

		d.amount -= amt
		c.amount -= amt
		if d.amount == 0 {
			debtors = debtors[1:]
		}
		if c.amount == 0 {
			creditors = creditors[1:]
		}
	}
	return transfers
}

// sortPositions orders largest magnitude first, tie-broken by ascending ID so
// settlement plans stay stable across page reloads.
func sortPositions(ps []position) {
	slices.SortFunc(ps, func(a, b position) int {
		if c := cmp.Compare(b.amount, a.amount); c != 0 {
			return c
		}
		return cmp.Compare(a.id, b.id)
	})
}
