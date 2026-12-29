---
name: braid
description: >-
  Compile visual, zero-JS HTML codebase walkthroughs and architecture explainers
  using the braid CLI. Use when the user asks to explain a codebase, module,
  pipeline, or system design visually, or requests a guided walkthrough or
  .braid/ document. Skip for brief Q&A or routine code edits.
---

# Braid Visual Explainers

Build scannable zero-JS walkthroughs with `d2`, `schema`, `transform`, `compare`, `steps`, `cards`, `snippet`, `accordion`.

## Workflow
1. Read source once with line numbers (`nl -ba <file>` or `grep -n` + `sed -n 'A,Bp'`).
2. Write `.braid/<slug>.md` (lowercase hyphenated slug).
3. Run `braid build <slug>` (validates all blocks, guarantees zero-JS HTML — skip `--help`, `braid validate`, `<script` greps).
4. Fix all reported errors in one edit and rebuild.

## Rules & Block Discipline
- **Zero-echo code:** Reference repo code via `snippet`, file-backed `compare`, or `transform` `snippet` (`file` + `lines`, forward slashes). Normal fences are for CLI/pseudocode only.
- **Purposeful visuals:** Every block is optional — never add filler.
  - `metrics`: Operational constraints only; no vanity KPIs (LOC/file/node counts, `"0 bytes JS"`).
  - `chart`: Quantitative runtime/domain data only (latency, cost, tokens), never LOC/file counts.
  - `cards`: Distinct conceptual contracts only, never file inventories or forced `quirk:`.
  - `schema`: Data models — generates ERD from `fk:` + table cards (no duplicate `d2` ERD). `role`: `domain|join|lookup|auth|log|queue`.
  - `transform`: Worked pipelines (2–6 stages via `rows`, `code`, or `snippet`).
  - `accordion`: Deep dives, invariants, tests, trade-offs; question/sentence `title` (closed unless `open: true`).
  - `callout`: Avoid `danger`/`warning` in Code Explainers; put trade-offs in `compare`'s `why:` or `accordion`.
- **Syntax:** Top-level typed fences only (never in lists). Strict YAML rejects unknown keys, bad enums, `&`/`*` aliases; use `>` scalars for prose with `: `. `title`/`subtitle` are plain text; Markdown works in `why`, `detail`, `summary`, `body`, `note`. Auto-numbered `##` headings — never prefix `1.` or `Chapter 1:`. No raw HTML or `<script>`.

## Weave: Code Explainer
1. **Intro (2-3 sentences):** Goal and scope.
2. **Callers & Contract:** Invokers, inputs/outputs, consumers.
3. **Triaged Concepts (1-3):** `compare` (**Naive vs. Actual** or **Anti-Pattern vs. Idiomatic**) with `why:`.
4. **Journey (`##` Chapters):** Trace flow using `snippet` (`highlight`, `collapsed: true` for helpers), `steps`, `cards`, `schema`, `transform`, and `d2` (`<= 8-10` nodes, semantic classes over `style.fill`, `\n`-wrapped labels; `direction: down` for 5+ step/branching flows, `direction: right` for 3-4 columns).
5. **Edge Cases & Deep Dives:** Markdown table (`Edge Case | Where Handled | Why It Matters`) and/or `accordion`.

## Block Reference

Frontmatter (`accent`: `blue|violet|teal|green|amber|rose|orange|cyan`; `tone`: `neutral|positive|warning|danger`):
```yaml
title: Module Walkthrough
subtitle: Concise subtitle
accent: teal
metrics:
  - {label: SLA, value: "<50ms", tone: neutral}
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
collapsed: false
```

`compare` side: `code` (+ `lang`) OR `file` + `lines` (+ `highlight`).
```compare
title: Entrypoint separation
before: {title: Anti-Pattern, lang: go, code: "func main() { os.Exit(2) }"}
after: {title: Idiomatic, file: path/to/main.go, lines: 10-15, highlight: [12]}
why: Preserves defers and enables in-process tests.
```

```cards
title: Contracts
items:
  - {title: Worker, file: path/to/file.go:10-25, summary: Processes queued jobs., tags: [core]}
```

```steps
title: Flow
items:
  - {title: Parse, file: path/to/file.go:10-15, detail: Validates payload strictly.}
```

```chart
type: stacked-bar
title: Latency
unit: ms
items:
  - {label: Parse, value: 12}
  - {label: Render, value: 28}
```

```callout
severity: info
title: Note
body: Reserve callouts for rare notes or reviews.
```

```accordion
title: Deep Dives
items:
  - {title: "Why int64 cents?", body: Avoids IEEE-754 drift.}
```

`schema` (`role`: `domain|join|lookup|auth|log|queue`; `fk`: `table` or `table.column`):
```schema
title: Data Model
tables:
  - name: users
    role: auth
    columns: [{name: id, type: UUID, pk: true}]
  - name: orders
    role: domain
    note: "`UNIQUE(user_id, ref)`"
    columns:
      - {name: id, type: SERIAL, pk: true}
      - {name: user_id, type: UUID, fk: users.id, note: CASCADE}
note: Timestamps set by trigger.
```

`transform` (2–6 stages; one of `rows`, `code`+`lang`, or `snippet: {file, lines, highlight}`; mark dropped rows `pruned: true`):
```transform
title: Receipt → DB
stages:
  - title: Raw Email
    badge: .eml
    rows:
      - {label: "2× Tofu", value: "£5.00"}
      - {label: Oat Milk, value: Unavailable, pruned: true}
  - title: JSON
    badge: Decimal
    lang: json
    code: '{"unit_price":"2.90"}'
note: Based on `tests/receipt_test.py`.
```
