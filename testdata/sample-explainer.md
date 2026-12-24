---
title: Invoice Calculator Walkthrough
subtitle: Cent-exact billing math, per-line VAT rounding, and retry idempotency in invoice.go
metrics:
  - label: Source Size
    value: "81 LOC"
    tone: neutral
  - label: Arithmetic
    value: Integer Cents
    tone: positive
  - label: Rounding Drift
    value: "±1¢ / line"
    tone: warning
  - label: Concurrency
    value: Not Thread-Safe
    tone: danger
---

`testdata/sample-src/invoice.go` implements a deterministic invoice calculator using integer cents and basis points (`10000 bp = 100%`) to avoid IEEE-754 floating-point drift.

## Architecture & Data Flow

`Calculator.Calculate` guards against duplicate retries via an in-memory map, iterates line items sequentially, and accumulates subtotal, discount, and tax totals in cents.

```d2
direction: right

req: "Calculate(key, discountBP, items)"
cache: "c.seen[key]?" {shape: diamond}
hit: "Return cached *Invoice"
loop: "Per-Line Loop\ngross -> discount -> net -> tax"
store: "Store c.seen[key]\n(if key != empty)"
out: "Final *Invoice"

req -> cache
cache -> hit: "hit"
cache -> loop: "miss"
loop -> store
store -> out
```

```cards
title: Core Types & Functions
items:
  - title: LineItem
    file: testdata/sample-src/invoice.go:12-17
    summary: Single billable SKU priced in integer cents with a per-item tax rate in basis points.
    tags: [input, money]
    quirk: TaxRateBP uses 1/10000 units (1900 = 19.00%), not percentages.
  - title: Invoice
    file: testdata/sample-src/invoice.go:20-28
    summary: Immutable-by-convention output holding subtotal, discount, tax, and final total in cents.
    tags: [output]
  - title: Calculator
    file: testdata/sample-src/invoice.go:31-37
    summary: Stateful facade holding the in-memory idempotency cache map[string]*Invoice.
    tags: [stateful, idempotency]
    quirk: Plain Go map without sync.RWMutex; concurrent calls will race.
  - title: roundHalfUpBP
    file: testdata/sample-src/invoice.go:76-81
    summary: Integer half-up rounding helper for basis-point rates.
    tags: [math, pure]
```

## Calculation Pipeline

Every invoice moves through four deterministic stages. Discount is always deducted **before** tax is computed on the discounted net amount.

```steps
title: Request Lifecycle
items:
  - title: Check idempotency cache
    file: testdata/sample-src/invoice.go:41-43
    detail: Look up key in c.seen; return cached *Invoice immediately on retry.
  - title: Validate non-empty items
    file: testdata/sample-src/invoice.go:44-46
    detail: Reject empty item slices with ErrEmptyItems before allocating an Invoice.
  - title: Compute per-line gross, discount, net, and tax
    file: testdata/sample-src/invoice.go:54-66
    detail: Reject non-positive Qty with ErrInvalidQty, then round discount and tax independently per line.
  - title: Finalize total and memoize key
    file: testdata/sample-src/invoice.go:68-72
    detail: Set TotalCents = Subtotal - Discount + Tax and save to c.seen when key is non-empty.
```

```snippet
title: Per-line discount-before-tax loop and cache write
file: testdata/sample-src/invoice.go
lines: 54-72
highlight: [59, 61, 69]
```

```snippet
title: Half-up integer basis-point rounding helper
file: testdata/sample-src/invoice.go
lines: 76-81
highlight: [80]
collapsed: true
```

### Example Breakdown ($100.00 gross, 10% discount, 19% VAT)

| Field | Formula | Result (cents) |
| :--- | :--- | ---: |
| Gross subtotal | `1 * 10000` | `10000` |
| Discount (`1000 bp`) | `roundHalfUpBP(10000, 1000)` | `-1000` |
| Net taxable base | `10000 - 1000` | `9000` |
| Tax (`1900 bp`) | `roundHalfUpBP(9000, 1900)` | `+1710` |
| **Final total** | `10000 - 1000 + 1710` | **`10710`** |

```chart
type: stacked-bar
title: Final Invoice Composition (10710¢ total)
unit: ¢
items:
  - label: Net Revenue
    value: 9000
    note: Subtotal after 10% discount
  - label: VAT Tax
    value: 1710
    note: 19% applied to net
```

## Rounding & Concurrency Quirks

```callout
severity: warning
title: Per-line rounding can drift ±1¢ vs. subtotal rounding
body: Rounding discount and tax inside the line loop ensures every printed invoice line reconciles for VAT audits, but summing many fractional lines can differ by a cent from taxing the grand total once.
```

```callout
severity: danger
title: Calculator.seen is not safe for concurrent goroutines
body: Calculate reads and writes c.seen without synchronization. Wrap c.seen with a sync.RWMutex or replace with a transactional DB lookup before sharing a Calculator across HTTP handlers.
```

```callout
severity: info
title: Empty idempotency key bypasses caching
body: Passing key == "" skips storing the result in c.seen (line 69), allowing preview calculations without polluting memory.
```
