---
name: braid
description: >-
  Compile visual, zero-JS HTML codebase walkthroughs and architecture explainers
  using the braid CLI. Use when the user asks to explain a codebase, module,
  pipeline, or system design visually, or requests a guided walkthrough or
  .braid/ document. Skip for brief Q&A or routine code edits.
---

# Braid Visual Explainers

Turn dense code into a visually compelling, scannable artifact that helps humans build a mental model far faster than walls of prose. Lean into Braid's visual blocks (`d2`, `compare`, `steps`, `cards`, `snippet`) wherever they clarify flow, contracts, or trade-offs.

## Workflow
1. Read source files **once with line numbers**: if your reader omits line numbers, use `nl -ba <file>` (or `grep -n` + `nl -ba <file> | sed -n 'A,Bp'`, 1-2 files per command) **instead of** reading unnumbered files and re-scanning later.
2. Write `.braid/<slug>.md` (lowercase hyphenated slug).
3. Run `braid build <slug>` (or `braid build <path.md> [--root <dir>] [-o <out.html>]`) — validates everything before writing; skip `braid validate`.
4. Fix all reported validation errors in one edit and rebuild.

## Rules & Block Discipline
- **Zero-echo code:** Reference repo code via `snippet` or file-backed `compare` sides (`file` + `lines`, forward slashes). Never paste repo source into Markdown fences; keep regular fences for CLI commands or pseudocode.
- **Purposeful visuals, no filler:** Never force every block type — `metrics`, `chart`, `cards`, `callout`, and `compare` are all optional.
- **Frontmatter `metrics` (optional):** Ban vanity KPIs (LOC/file/node counts, slogans like `"0 bytes JS"` or `"1 pass"`). Omit for single-module explainers unless real operational constraints apply.
- **Block guardrails:**
  - `chart`: Quantitative runtime/domain data only (latency, cost, tokens). Never LOC-per-file or file counts.
  - `cards`: Distinct conceptual contracts only — never one-card-per-file inventories or forced `quirk:` notes.
  - `callout`: Never `danger`/`warning` in a Code Explainer (reads like a bug to fix). Use `compare`'s `why:` bar instead.
- **Strict syntax:** Top-level typed fences only (never in lists). Typed YAML rejects unknown keys, invalid enums, and `&`/`*` aliases; use `>` block scalars for prose fields so `: ` never breaks YAML. No raw HTML or `<script>`.

## Weave: Code Explainer
1. **Intro (2-3 sentences):** State how this module serves the app's business goal; for single-module explainers, stop talking about the rest of the app and stay on technical mechanics.
2. **Callers & Contract:** Who invokes it, exact input entering, exact output leaving, and who consumes it.
3. **Triaged Concepts (1-3 max, only if load-bearing):** Use `compare` for **Naive vs. Actual** *or* **Anti-Pattern vs. Idiomatic** — pick **one** framing (never mash `"Naive / Anti-Pattern"`), with `why:`.
4. **Data-Transformation Journey (`##` Chapters):** Trace callers and data flow across progressive chapters, breaking up prose with `snippet` (`highlight` key lines; `collapsed: true` for helpers), `steps`, `cards`, and `d2` (`<= 8-10` nodes, `direction: right`, built-in shapes) where diagrams clarify handoffs or branching (never box-per-file inventories).
5. **Non-Obvious Edge Cases & Guards:** Close with a Markdown table (`Edge Case | Where Handled | Why It Matters`).

## Block Reference

Frontmatter (`metrics` optional; `tone`: `neutral` | `positive` | `warning` | `danger`):

```yaml
title: Module Walkthrough
subtitle: Concise subtitle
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
