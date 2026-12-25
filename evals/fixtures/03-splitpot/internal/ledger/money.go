// Package ledger implements SplitPot's core financial domain: multi-currency
// integer money arithmetic, immutable FX snapshots, largest-remainder expense
// splitting, and trip settlement locking.
package ledger

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Currency is an ISO-4217 currency code supported by SplitPot.
type Currency string

const (
	CurrencyUSD Currency = "USD"
	CurrencyEUR Currency = "EUR"
	CurrencyGBP Currency = "GBP"
	CurrencyJPY Currency = "JPY"
)

var (
	// ErrInvalidCurrency is returned for unsupported currency codes.
	ErrInvalidCurrency = errors.New("ledger: unsupported currency")
	// ErrInvalidAmount is returned when an amount string cannot be parsed cleanly.
	ErrInvalidAmount = errors.New("ledger: invalid money amount")
	// ErrMissingFXRate is returned when no exchange rate is available for a currency.
	ErrMissingFXRate = errors.New("ledger: missing FX rate")
)

// ParseCurrency validates and normalizes a currency code.
func ParseCurrency(raw string) (Currency, error) {
	c := Currency(strings.ToUpper(strings.TrimSpace(raw)))
	switch c {
	case CurrencyUSD, CurrencyEUR, CurrencyGBP, CurrencyJPY:
		return c, nil
	default:
		return "", fmt.Errorf("%w: %q", ErrInvalidCurrency, raw)
	}
}

// MinorDigits returns the number of decimal digits for minor units.
// JPY uses whole yen (0 decimals), while USD/EUR/GBP use cents/pence (2).
func (c Currency) MinorDigits() int {
	if c == CurrencyJPY {
		return 0
	}
	return 2
}

// Symbol returns the display symbol for UI rendering.
func (c Currency) Symbol() string {
	switch c {
	case CurrencyUSD:
		return "$"
	case CurrencyEUR:
		return "€"
	case CurrencyGBP:
		return "£"
	case CurrencyJPY:
		return "¥"
	default:
		return string(c) + " "
	}
}

// ParseMinor parses a human-entered decimal string (e.g. "42.50" for USD or
// "3500" for JPY) directly into minor units without using float64, avoiding
// binary floating-point representation drift (e.g. 19.99 * 100 == 1998.9999).
func ParseMinor(raw string, cur Currency) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, ErrInvalidAmount
	}
	if strings.HasPrefix(s, "-") {
		return 0, fmt.Errorf("%w: negative amounts are not allowed", ErrInvalidAmount)
	}
	s = strings.TrimPrefix(s, "+")

	digits := cur.MinorDigits()
	wholePart, fracPart, hasDot := strings.Cut(s, ".")
	if hasDot && digits == 0 {
		return 0, fmt.Errorf("%w: %s does not support fractional units", ErrInvalidAmount, cur)
	}
	if len(fracPart) > digits {
		return 0, fmt.Errorf("%w: at most %d decimal places for %s", ErrInvalidAmount, digits, cur)
	}
	if wholePart == "" && fracPart == "" {
		return 0, ErrInvalidAmount
	}
	if !allASCIIDigits(wholePart) || !allASCIIDigits(fracPart) {
		return 0, ErrInvalidAmount
	}

	var whole int64
	if wholePart != "" {
		v, err := strconv.ParseInt(wholePart, 10, 64)
		if err != nil {
			return 0, ErrInvalidAmount
		}
		whole = v
	}

	var frac int64
	if digits > 0 {
		padded := fracPart + strings.Repeat("0", digits-len(fracPart))
		v, err := strconv.ParseInt(padded, 10, 64)
		if err != nil {
			return 0, ErrInvalidAmount
		}
		frac = v
	}

	scale := pow10(digits)
	if whole > (math.MaxInt64-frac)/scale {
		return 0, fmt.Errorf("%w: overflow", ErrInvalidAmount)
	}
	return whole*scale + frac, nil
}

// FormatMoney renders minor units into a signed human-readable string.
func FormatMoney(minor int64, cur Currency) string {
	neg := minor < 0
	var abs uint64
	if neg {
		// Two's complement negation in uint64 handles math.MinInt64 without overflow.
		abs = uint64(-(minor + 1)) + 1
	} else {
		abs = uint64(minor)
	}

	prefix := cur.Symbol()
	if neg {
		prefix = "-" + prefix
	}

	digits := cur.MinorDigits()
	if digits == 0 {
		return fmt.Sprintf("%s%d", prefix, abs)
	}
	scale := uint64(pow10(digits))
	return fmt.Sprintf("%s%d.%0*d", prefix, abs/scale, digits, abs%scale)
}

// FXSnapshot records the exchange rate applied at expense creation time.
// Rate expresses how many major units of BaseCurrency equal 1 major unit of
// ExpenseCurrency (e.g. 1.08 EUR->USD means 1 EUR = 1.08 USD).
// Snapshots are stored immutably on each Expense so future FX fluctuations
// never rewrite historical trip balances.
type FXSnapshot struct {
	From Currency `json:"from"`
	To   Currency `json:"to"`
	Rate float64  `json:"rate"`
}

// FXTable holds static reference rates expressed as major units of USD per 1
// major unit of each currency, used to derive pair snapshots.
type FXTable map[Currency]float64

// DefaultFXTable returns deterministic reference FX rates for local runs.
func DefaultFXTable() FXTable {
	return FXTable{
		CurrencyUSD: 1.0,
		CurrencyEUR: 1.08,
		CurrencyGBP: 1.27,
		CurrencyJPY: 0.0067,
	}
}

// Snapshot computes the pair FX rate from -> to.
func (t FXTable) Snapshot(from, to Currency) (FXSnapshot, error) {
	if from == to {
		return FXSnapshot{From: from, To: to, Rate: 1.0}, nil
	}
	fromUSD, okFrom := t[from]
	toUSD, okTo := t[to]
	if !okFrom || !okTo || !isValidRate(fromUSD) || !isValidRate(toUSD) {
		return FXSnapshot{}, fmt.Errorf("%w: %s->%s", ErrMissingFXRate, from, to)
	}
	return FXSnapshot{From: from, To: to, Rate: fromUSD / toUSD}, nil
}

// ConvertToBase converts minor units in snap.From into minor units in snap.To,
// adjusting for differing minor-unit exponents (e.g. JPY 0 decimals -> EUR 2)
// and rounding half-away-from-zero.
func ConvertToBase(amountMinor int64, snap FXSnapshot) (int64, error) {
	if !isValidRate(snap.Rate) {
		return 0, ErrMissingFXRate
	}
	if snap.From == snap.To {
		return amountMinor, nil
	}
	majorFrom := float64(amountMinor) / float64(pow10(snap.From.MinorDigits()))
	majorTo := majorFrom * snap.Rate
	minorTo := majorTo * float64(pow10(snap.To.MinorDigits()))
	return int64(math.Round(minorTo)), nil
}

func allASCIIDigits(s string) bool {
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isValidRate(r float64) bool {
	return r > 0 && !math.IsNaN(r) && !math.IsInf(r, 0)
}

func pow10(n int) int64 {
	res := int64(1)
	for range n {
		res *= 10
	}
	return res
}
