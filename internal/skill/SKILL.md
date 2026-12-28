---
name: braid
description: >-
  Compile visual, zero-JS HTML codebase walkthroughs and architecture explainers
  using the braid CLI. Use when the user asks to explain a codebase, module,
  pipeline, or system design visually, or requests a guided walkthrough or
  .braid/ document. Skip for brief Q&A or routine code edits.
---

# Braid Visual Explainers

Turn dense code into a scannable walkthrough with Braid blocks (`d2`, `compare`, `steps`, `cards`, `snippet`, `accordion`).

## Workflow
1. Read source **once with line numbers** (`nl -ba <file>` or `grep -n` + `sed -n 'A,Bp'`).
2. Write `.braid/<slug>.md` (lowercase hyphenated slug).
3. Run `braid build <slug>` (validates all blocks/diagrams/snippets and guarantees zero-JS HTML — skip `--help`, `--version`, `braid validate`, `<script` greps).
4. Fix all reported errors in one edit and rebuild.

## Rules & Block Discipline
- **Zero-echo code:** Reference repo code via `snippet` or file-backed `compare` sides (`file` + `lines`, forward slashes). Never paste repo source into Markdown fences; keep regular fences for CLI/pseudocode.
- **Purposeful visuals:** All visual blocks (`metrics`, `chart`, `cards`, `callout`, `compare`, `accordion`) are optional — never add filler.
- **Frontmatter `metrics`:** Operational constraints only; ban vanity KPIs (LOC/file/node counts, `"0 bytes JS"`). Omit unless constraints apply.
- **Block guardrails:**
  - `chart`: Quantitative runtime/domain data only (latency, cost, tokens), never LOC/file counts.
  - `cards`: Distinct conceptual contracts only, never file inventories or forced `quirk:` notes.
  - `accordion`: Deep dives, invariants, test coverage, trade-offs; write `title` as a question/sentence (closed by default unless `open: true`).
  - `callout`: Avoid `danger`/`warning` in Code Explainers; put trade-offs in `compare`'s `why:` or `accordion`.
- **Syntax & numbering:** Top-level typed fences only (never in lists). Typed YAML rejects unknown keys, bad enums, and `&`/`*` aliases; use `>` scalars for prose with `: `. `title`/`subtitle` are plain text; Markdown works in bodies (`why:`, `detail:`, `summary:`, `body:`). Braid auto-numbers `##` headings (`01`, `02`, ...) — never prefix `1.` or `Chapter 1:`. No raw HTML or `<script>`.

## Weave: Code Explainer
1. **Intro (2-3 sentences):** How the module serves its goal; keep single-module explainers technical.
2. **Callers & Contract:** Who invokes it, inputs/outputs, and downstream consumers.
3. **Triaged Concepts (1-3 max, if load-bearing):** `compare` for **Naive vs. Actual** *or* **Anti-Pattern vs. Idiomatic**, with `why:`.
4. **Data-Transformation Journey (`##` Chapters):** Trace flow across unnumbered `##` chapters using `snippet` (`highlight` key lines; `collapsed: true` for helpers), `steps`, `cards`, and `d2` (`<= 8-10` nodes, semantic classes instead of hex `style.fill`, `\n`-wrapped labels; `direction: down` for 5+ step/branching flows, `direction: right` for compact 3-4 column views).
5. **Edge Cases & Deep Dives:** Close with a Markdown table (`Edge Case | Where Handled | Why It Matters`) and/or an `accordion` for invariants, test coverage, and trade-offs.

## Block Reference

Frontmatter (`accent`: `blue|violet|teal|green|amber|rose|orange|cyan`; `metrics` `tone`: `neutral|positive|warning|danger`):

```yaml
title: Module Walkthrough
subtitle: Concise subtitle
accent: teal
metrics:
  - label: SLA Budget
    value: "< 50ms p99"
    tone: neutral
```

`d2` built-in classes: `entry`, `core`, `related`, `aux`, `store` (cylinder), `external` (dashed), `danger`, `async` (dashed edge).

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

`compare` side: `code` (+ optional `lang`) OR `file` + `lines` (+ optional `highlight`).

```compare
title: Thin entrypoint vs. process exit
before:
  title: Anti-Pattern
  subtitle: Hard to test, skips defers
  lang: go
  code: |
    func main() { os.Exit(2) }
after:
  title: Idiomatic
  subtitle: Injectable, returns exit code
  file: path/to/main.go
  lines: 10-15
  highlight: [12]
why: >
  Preserves defers, enables in-process tests, and safely handles `Scale: -1.0`.
```

```cards
title: Core Contracts
items:
  - title: Worker
    file: path/to/file.go:10-25
    summary: Processes queued jobs with bounded concurrency.
    tags: [core]
```

```steps
title: Data Flow
items:
  - title: Parse input
    file: path/to/file.go:10-15
    detail: Validates payload and rejects unknown fields.
```

```chart
type: stacked-bar
title: Latency Breakdown
unit: ms
items:
  - label: Parse
    value: 12
    note: AST walk
  - label: Render
    value: 28
```

```callout
severity: info
title: Operational note
body: Reserve callouts for rare info notes or non-explainer reviews.
```

```accordion
title: Deep Dives & Trade-offs
items:
  - title: Why totals use int64 minor units instead of floats
    body: >
      Integer cents avoid IEEE-754 drift; `FormatMoney` uses `uint64` math so
      `math.MinInt64` formats safely.
```
