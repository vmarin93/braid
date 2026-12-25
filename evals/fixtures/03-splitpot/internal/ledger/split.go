package ledger

import (
	"cmp"
	"errors"
	"fmt"
	"math/bits"
	"slices"
)

// SplitMode defines how an expense's base-currency total is divided among members.
type SplitMode string

const (
	SplitEqual   SplitMode = "equal"
	SplitExact   SplitMode = "exact"
	SplitPercent SplitMode = "percent"
)

const totalBasisPoints = 10000 // 100.00% expressed in integer basis points

var (
	// ErrInvalidSplit indicates malformed split participants, mode, or sum.
	ErrInvalidSplit = errors.New("ledger: invalid split")
	// ErrUnknownMember indicates a payer or participant not belonging to the trip.
	ErrUnknownMember = errors.New("ledger: unknown trip member")
)

// ShareInput specifies one participant's contribution rule for an expense.
// Value interpretation depends on SplitMode:
//   - SplitEqual: ignored
//   - SplitExact: amount in the trip's base-currency minor units
//   - SplitPercent: basis points (e.g. 2500 == 25.00%), must sum to 10000
type ShareInput struct {
	MemberID string `json:"member_id"`
	Value    int64  `json:"value,omitempty"`
}

// Allocation is the finalized minor-unit amount owed by one member in the
// trip's base currency.
type Allocation struct {
	MemberID    string `json:"member_id"`
	AmountMinor int64  `json:"amount_minor"`
}

// ComputeShares divides totalBaseMinor across inputs according to mode while
// guaranteeing exact penny conservation: sum(allocations) == totalBaseMinor.
//
// For SplitEqual and SplitPercent, fractional minor units are distributed via
// the Largest-Remainder (Hamilton) method with deterministic tie-breaking by
// ascending MemberID so no cent is ever dropped or silently shifted to the payer.
func ComputeShares(
	totalBaseMinor int64,
	mode SplitMode,
	inputs []ShareInput,
	validMembers map[string]bool,
) ([]Allocation, error) {
	if totalBaseMinor <= 0 {
		return nil, fmt.Errorf("%w: total must be positive", ErrInvalidSplit)
	}
	if len(inputs) == 0 {
		return nil, fmt.Errorf("%w: at least one participant required", ErrInvalidSplit)
	}

	seen := make(map[string]bool, len(inputs))
	normalized := make([]ShareInput, 0, len(inputs))
	for _, in := range inputs {
		if !validMembers[in.MemberID] {
			return nil, fmt.Errorf("%w: %q", ErrUnknownMember, in.MemberID)
		}
		if seen[in.MemberID] {
			return nil, fmt.Errorf("%w: duplicate participant %q", ErrInvalidSplit, in.MemberID)
		}
		seen[in.MemberID] = true
		normalized = append(normalized, in)
	}

	// Sort participants by MemberID so equal-remainder tie-breaking is always
	// independent of HTML form field order or map iteration order.
	slices.SortFunc(normalized, func(a, b ShareInput) int {
		return cmp.Compare(a.MemberID, b.MemberID)
	})

	switch mode {
	case SplitEqual:
		return splitEqual(totalBaseMinor, normalized), nil
	case SplitExact:
		return splitExact(totalBaseMinor, normalized)
	case SplitPercent:
		return splitPercent(totalBaseMinor, normalized)
	default:
		return nil, fmt.Errorf("%w: unknown mode %q", ErrInvalidSplit, mode)
	}
}

func splitEqual(total int64, inputs []ShareInput) []Allocation {
	n := int64(len(inputs))
	base := total / n
	rem := total % n

	out := make([]Allocation, len(inputs))
	for i, in := range inputs {
		share := base
		if int64(i) < rem {
			share++
		}
		out[i] = Allocation{MemberID: in.MemberID, AmountMinor: share}
	}
	return out
}

func splitExact(total int64, inputs []ShareInput) ([]Allocation, error) {
	var sum int64
	out := make([]Allocation, len(inputs))
	for i, in := range inputs {
		if in.Value < 0 {
			return nil, fmt.Errorf("%w: negative exact share for %s", ErrInvalidSplit, in.MemberID)
		}
		if in.Value > total-sum {
			return nil, fmt.Errorf("%w: exact shares exceed total %d", ErrInvalidSplit, total)
		}
		sum += in.Value
		out[i] = Allocation{MemberID: in.MemberID, AmountMinor: in.Value}
	}
	if sum != total {
		return nil, fmt.Errorf("%w: exact shares sum to %d, want %d", ErrInvalidSplit, sum, total)
	}
	return out, nil
}

func splitPercent(total int64, inputs []ShareInput) ([]Allocation, error) {
	var bpsSum int64
	for _, in := range inputs {
		if in.Value < 0 {
			return nil, fmt.Errorf("%w: negative percent for %s", ErrInvalidSplit, in.MemberID)
		}
		if in.Value > totalBasisPoints-bpsSum {
			return nil, fmt.Errorf("%w: percent shares exceed %d bps", ErrInvalidSplit, totalBasisPoints)
		}
		bpsSum += in.Value
	}
	if bpsSum != totalBasisPoints {
		return nil, fmt.Errorf("%w: percent shares sum to %d bps, want %d", ErrInvalidSplit, bpsSum, totalBasisPoints)
	}

	type piece struct {
		idx       int
		memberID  string
		floor     int64
		remainder uint64
	}

	pieces := make([]piece, len(inputs))
	var floorSum int64
	for i, in := range inputs {
		// Use 128-bit multiplication so large totals cannot overflow int64 before division.
		hi, lo := bits.Mul64(uint64(total), uint64(in.Value))
		q, rem := bits.Div64(hi, lo, totalBasisPoints)
		fl := int64(q)
		pieces[i] = piece{
			idx:       i,
			memberID:  in.MemberID,
			floor:     fl,
			remainder: rem,
		}
		floorSum += fl
	}

	leftover := int(total - floorSum)
	// Sort in place by largest remainder descending, tie-broken by MemberID ascending.
	slices.SortFunc(pieces, func(a, b piece) int {
		if c := cmp.Compare(b.remainder, a.remainder); c != 0 {
			return c
		}
		return cmp.Compare(a.memberID, b.memberID)
	})
	for i := range leftover {
		pieces[i].floor++
	}

	out := make([]Allocation, len(pieces))
	for _, p := range pieces {
		out[p.idx] = Allocation{MemberID: p.memberID, AmountMinor: p.floor}
	}
	return out, nil
}
