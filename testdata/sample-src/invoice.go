package invoice

import "errors"

var (
	ErrEmptyItems = errors.New("invoice must have at least one line item")
	ErrInvalidQty = errors.New("line item quantity must be positive")
)

// LineItem represents a single billable SKU priced in integer cents.
// TaxRateBP uses basis points (e.g., 1900 = 19.00%).
type LineItem struct {
	SKU       string
	Qty       int
	UnitCents int64
	TaxRateBP int64
}

// Invoice holds the finalized breakdown in integer cents.
type Invoice struct {
	IdempotencyKey string
	DiscountBP     int64
	Items          []LineItem
	SubtotalCents  int64
	DiscountCents  int64
	TaxCents       int64
	TotalCents     int64
}

// Calculator computes deterministic cent-exact invoices and deduplicates retries.
type Calculator struct {
	seen map[string]*Invoice
}

func NewCalculator() *Calculator {
	return &Calculator{seen: make(map[string]*Invoice)}
}

// Calculate builds an Invoice or returns the cached result for a repeated key.
func (c *Calculator) Calculate(key string, discountBP int64, items []LineItem) (*Invoice, error) {
	if cached, ok := c.seen[key]; ok {
		return cached, nil
	}
	if len(items) == 0 {
		return nil, ErrEmptyItems
	}

	inv := &Invoice{
		IdempotencyKey: key,
		DiscountBP:     discountBP,
		Items:          items,
	}

	for _, item := range items {
		if item.Qty <= 0 {
			return nil, ErrInvalidQty
		}
		gross := int64(item.Qty) * item.UnitCents
		discount := roundHalfUpBP(gross, discountBP)
		net := gross - discount
		tax := roundHalfUpBP(net, item.TaxRateBP)

		inv.SubtotalCents += gross
		inv.DiscountCents += discount
		inv.TaxCents += tax
	}

	inv.TotalCents = inv.SubtotalCents - inv.DiscountCents + inv.TaxCents
	if key != "" {
		c.seen[key] = inv
	}
	return inv, nil
}

// roundHalfUpBP applies a basis-point rate (1/10000) with half-up integer rounding.
func roundHalfUpBP(amount, rateBP int64) int64 {
	if amount <= 0 || rateBP <= 0 {
		return 0
	}
	return (amount*rateBP + 5000) / 10000
}
