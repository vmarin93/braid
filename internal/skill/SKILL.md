---
name: braid
description: >-
  Compile visual, zero-JS HTML codebase walkthroughs and architecture explainers
  using the braid CLI. Use when the user asks to explain a codebase, module,
  pipeline, or system design visually, or requests a guided walkthrough or
  .braid/ document. Skip for brief Q&A or routine code edits.
---

# Braid Visual Explainers

Build scannable zero-JS walkthroughs with `d2`, `schema`, `transform`, `scenario`, `compare`, `steps`, `cards`, `snippet`, `accordion`.

## Workflow
1. Read source once with line numbers (`nl -ba <file>` or `grep -n` + `sed -n 'A,Bp'`).
2. Write `.braid/<slug>.md` (lowercase hyphenated slug).
3. Run `braid build <slug>` (validates all blocks, zero-JS HTML; skip `--help`, `braid validate`, `<script` greps).
4. Fix all errors in one edit and rebuild.

## Rules & Block Discipline
- **Zero-echo code:** Reference repo code via `snippet`, file-backed `compare`, or `transform`/`scenario` `snippet` (`file` + `lines`, forward slashes). Normal fences: CLI/pseudocode only.
- **Purposeful visuals:** Every block is optional — skip filler.
  - `metrics`: Operational constraints only (no LOC/file/node counts).
  - `chart`: Quantitative runtime/domain data (`bar|stacked-bar|donut` or SVG `line|grouped-bar`), never LOC/file counts.
  - `cards`: Conceptual contracts only, never file inventories.
  - `schema`: Data models — ERD from `fk:` + table cards (no duplicate `d2` ERD).
  - `transform`: Worked pipelines (2–6 stages: `rows`, `code`, `snippet`).
  - `scenario`: Switcher (2–6 tabs or `numbered: true`) syncing `gauge`, `readouts`, `chart`, `body`, `table` (`text|mono|chip`), `code`/`snippet`.
  - `accordion`: Deep dives, invariants, tests, trade-offs (closed unless `open: true`).
  - `callout`: Avoid `danger`/`warning`; put trade-offs in `compare` `why:` or `accordion`.
- **Syntax:** Top-level fences only (never in lists). Strict YAML rejects unknown keys, bad enums, `&`/`*` aliases; use `>` for prose with `: `. `title`/`subtitle` are plain text; Markdown works in `why`, `detail`, `summary`, `body`, `note`. Auto-numbered `##` headings (no `1.`/`Chapter 1:`). No raw HTML or `<script>`.

## Weave: Code Explainer
1. **Intro (2-3 sentences):** Goal and scope.
2. **Callers & Contract:** Invokers, inputs/outputs, consumers.
3. **Triaged Concepts (1-3):** `compare` (**Naive vs. Actual**) with `why:`.
4. **Journey (`##` Chapters):** Trace with `snippet`, `steps`, `cards`, `schema`, `transform`, `scenario`, `chart`, `d2` (`<= 8-10` nodes, semantic classes, `\n`-wrapped labels; `direction: down` for 5+ steps, `right` for 3-4 columns).
5. **Edge Cases & Deep Dives:** Table (`Edge Case | Where Handled | Why It Matters`) and/or `accordion`.

## Block Reference

Frontmatter (`accent`: `orange` default, or `blue|violet|teal|green|amber|rose|cyan`; `tone`: `neutral|positive|warning|danger`):
```yaml
title: Module Walkthrough
subtitle: Concise subtitle
accent: orange
metrics: [{label: SLA, value: "<50ms", tone: neutral}]
```

`d2` classes: `entry`, `core`, `related`, `aux`, `store`, `external`, `danger`, `async`.
```d2
direction: right
req.class: entry
handler.class: core
store.class: store
req -> handler -> store
```

```snippet
title: Core loop
file: path/to/file.go
lines: 10-25
highlight: [14, 18]
```

`compare` side: `code`+`lang` OR `file`+`lines` (+`highlight`).
```compare
title: Entrypoint separation
before: {title: Anti-Pattern, lang: go, code: "func main() { os.Exit(2) }"}
after: {title: Idiomatic, file: path/to/main.go, lines: 10-15, highlight: [12]}
why: Preserves defers and enables tests.
```

```cards
title: Contracts
items: [{title: Worker, file: path/to/file.go:10-25, summary: Processes jobs., tags: [core]}]
```

```steps
title: Flow
items: [{title: Parse, file: path/to/file.go:10-15, detail: Validates strictly.}]
```

`chart` (`bar|stacked-bar|donut`: `items:[{label,value}]`; `line|grouped-bar`: `x`+`series`, optional `x_label`/`y_label`):
```chart
type: line
title: Backoff
unit: s
x: ["1", "2", "3", "4"]
series: [{label: Base, values: [1, 2, 4, 8]}, {label: Jitter, values: [1.3, 2.6, 5.1, 10.4]}]
```

```callout
severity: info
title: Note
body: Rare notes only.
```

```accordion
title: Deep Dives
items: [{title: "Why int64 cents?", body: Avoids float drift.}]
```

`schema` (`role`: `domain|join|lookup|auth|log|queue`; `fk`: `table` or `table.column`):
```schema
title: Data Model
tables:
  - {name: users, role: auth, columns: [{name: id, type: UUID, pk: true}]}
  - {name: orders, role: domain, columns: [{name: id, type: SERIAL, pk: true}, {name: user_id, type: UUID, fk: users.id}]}
```

`transform` (2–6 stages; `rows`, `code`+`lang`, or `snippet`; `pruned: true`):
```transform
title: Receipt → DB
stages:
  - {title: Email, badge: .eml, rows: [{label: Tofu, value: "£5.00"}, {label: Milk, value: N/A, pruned: true}]}
  - {title: JSON, badge: Decimal, lang: json, code: '{"unit_price":"2.90"}'}
```

`scenario` (2–6; optional `numbered`, shared `gauge`, shared `columns` with `text|mono|chip`):
```scenario
title: Bucket Trace
numbered: true
gauge: {label: Tokens, min: -3, max: 5, unit: tok}
scenarios:
  - {label: Full, badge: Ready, tone: positive, gauge: {value: 5}, readouts: [{label: delay, value: 0ms}]}
  - {label: Debt, active: true, badge: Debt, tone: danger, gauge: {value: -2}, snippet: {file: limiter.go, lines: 40-52}}
```
