---
name: braid
description: >-
  Compile visual, zero-JS HTML codebase walkthroughs and architecture explainers
  using the braid CLI. Use when the user asks to explain a codebase, module,
  pipeline, or system design visually, or requests a guided walkthrough or
  .braid/ document. Skip for brief Q&A or routine code edits.
---

# Braid Visual Explainers

Turn dense code into a scannable visual walkthrough using Braid blocks (`d2`, `compare`, `steps`, `cards`, `snippet`) wherever they clarify flow, contracts, or trade-offs.

## Workflow
1. Read source **once with line numbers** (`nl -ba <file>`, or `grep -n` + `sed -n 'A,Bp'`, 1-2 files per call) instead of reading unnumbered files and re-scanning.
2. Write `.braid/<slug>.md` (lowercase hyphenated slug).
3. Run `braid build <slug>` (compiles `.braid/<slug>.md` → `.braid/<slug>.html`, validates all blocks/diagrams/snippets, and guarantees zero-JS output — skip `--help`, `--version`, `braid validate`, and `<script` greps).
4. Fix all reported validation errors in one edit and rebuild.

## Rules & Block Discipline
- **Zero-echo code:** Reference repo code via `snippet` or file-backed `compare` sides (`file` + `lines`, forward slashes). Never paste repo source into Markdown fences; keep regular fences for CLI/pseudocode.
- **Purposeful visuals:** All visual blocks (`metrics`, `chart`, `cards`, `callout`, `compare`) are optional — never add filler.
- **Frontmatter `metrics`:** Real operational constraints only; ban vanity KPIs (LOC/file/node counts, `"0 bytes JS"`). Omit for single-module explainers unless constraints apply.
- **Block guardrails:**
  - `chart`: Quantitative runtime/domain data only (latency, cost, tokens), never LOC/file counts.
  - `cards`: Distinct conceptual contracts only, never file inventories or forced `quirk:` notes.
  - `callout`: Avoid `danger`/`warning` in Code Explainers; explain trade-offs in `compare`'s `why:` bar.
- **Syntax, titles & numbering:** Top-level typed fences only (never inside lists). Typed YAML rejects unknown keys, invalid enums, and `&`/`*` aliases; use `>` scalars for prose so `: ` never breaks YAML. Frontmatter `title`/`subtitle` and block `title` fields are plain text (no backticks); inline Markdown works in prose bodies (`why:`, `detail:`, `summary:`, `body:`). Braid auto-numbers every `##` heading (`01`, `02`, ...) — never prefix `##` headings with `1.` or `Chapter 1:`. No raw HTML or `<script>`.

## Weave: Code Explainer
1. **Intro (2-3 sentences):** How the module serves its goal; for single-module explainers, stay on technical mechanics.
2. **Callers & Contract:** Who invokes it, exact inputs/outputs, and downstream consumers.
3. **Triaged Concepts (1-3 max, if load-bearing):** `compare` for **Naive vs. Actual** *or* **Anti-Pattern vs. Idiomatic** — pick one framing, with `why:`.
4. **Data-Transformation Journey (`##` Chapters):** Trace data flow across unnumbered `##` chapters using `snippet` (`highlight` key lines; `collapsed: true` for helpers), `steps`, `cards`, and `d2` (`<= 8-10` nodes, built-in shapes, short `\n`-wrapped labels; `direction: down` for 5+ step or branching flows, `direction: right` only for compact 3-4 column architectures — never file inventories).
5. **Edge Cases & Guards:** Close with a Markdown table (`Edge Case | Where Handled | Why It Matters`).

## Block Reference

Frontmatter (`accent` optional: `blue` | `violet` | `teal` | `green` | `amber` | `rose` | `orange` | `cyan`; `metrics` optional, `tone`: `neutral` | `positive` | `warning` | `danger`):

```yaml
title: Module Walkthrough
subtitle: Concise subtitle
accent: teal
metrics:
  - label: SLA Budget
    value: "< 50ms p99"
    tone: neutral
```

```d2
direction: right
req -> handler -> store
```

```snippet
title: Core loop
file: path/to/file.go
lines: 10-25
highlight: [14, 18]
collapsed: false
```

`compare` side: either `code` (+ optional `lang`, no `highlight`) OR `file` + `lines` (+ optional `highlight`, no `lang`).

```compare
title: Thin entrypoint vs. process exit
before:
  title: Anti-Pattern
  subtitle: Hard to test, skips defers
  lang: go
  code: |
    func main() {
        os.Exit(2)
    }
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
    summary: >
      Processes queued jobs with bounded concurrency.
    tags: [core]
```

```steps
title: Data Flow
items:
  - title: Parse input
    file: path/to/file.go:10-15
    detail: >
      Validates payload and rejects unknown fields.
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
body: >
  Reserve callouts for rare info notes or non-explainer reviews.
```
