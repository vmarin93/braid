---
name: braid
description: >-
  Compile visual, zero-JS HTML codebase walkthroughs and architecture explainers
  using the braid CLI. Use when the user asks to explain a codebase, module,
  pipeline, or system design visually, or requests a guided walkthrough or
  .braid/ document. Skip for brief Q&A or routine code edits.
---

# Braid Visual Explainers

## Workflow
1. Inspect source files first and note exact repo-relative paths and 1-based line ranges.
2. Write `.braid/<slug>.md` (lowercase hyphenated slug).
3. Run `braid build <slug>` directly (or `braid build <path.md> [--root <dir>] [-o <out.html>]`) — it validates everything before writing, so skip a separate `braid validate` call.
4. Fix all reported validation errors in one edit and rebuild.

## Rules
- **Zero-echo code:** Reference repository code with `snippet` blocks (`file` + `lines`, forward slashes). Never copy-paste source files into Markdown code blocks; reserve regular fenced code for short CLI commands or pseudocode.
- **Strict syntax:** Top-level typed fences only (never inside lists). Typed YAML rejects unknown keys, invalid enums, and `&`/`*` aliases; quote values containing `: `. Never write raw HTML or `<script>`.

## Weave: Code Explainer
Write a guided narrative that connects business intent to real execution:
1. **Domain & Goal (Frontmatter + Intro):** Open with `title`, `subtitle`, 2-4 `metrics`, and 2-3 sentences explaining the business/user problem this code solves and how the design achieves it.
2. **Fundamental Concepts (Triage to 1-3 max):** Explain only the most critical language, runtime, or ecosystem mechanics needed to grasp this code (e.g., `Stat` vs `Lstat`, atomic `rename(2)`). Ground each with a concrete **Naive / Anti-Pattern vs. Actual** contrast (via a 2-column Markdown table or `callout` + `snippet`), not abstract theory.
3. **End-to-End Stack-Trace Journey (`##` Chapters):** Walk from the entry trigger to the final output across 3-5 progressive chapters:
   - `d2` diagram (<= 8-10 nodes, `direction: right`, built-in shapes only) for the call graph / data flow.
   - `steps` naming exact callers and `file:lines`, interleaved with `snippet` blocks (`highlight` pivotal lines; `collapsed: true` for helpers).
   - `cards` for core types/boundaries; `chart` (<= 6 items) only when real numbers clarify a trade-off.
4. **Subtle Details & Gotchas:** Close with 2-3 non-obvious details worth remembering and failure modes using `callout` blocks and an edge-case table.

## Block Reference

Frontmatter (`tone`: `neutral` | `positive` | `warning` | `danger`, default `neutral`):

```yaml
title: Module Walkthrough
subtitle: Concise subtitle
metrics:
  - label: Size
    value: "120 LOC"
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

```cards
title: Core Components
items:
  - title: Worker
    file: path/to/file.go:10-25
    summary: Processes queued jobs.
    tags: [core]
    quirk: Not safe for concurrent reuse.
```

```steps
title: Request Flow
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
severity: warning
title: Non-obvious invariant
body: Explain the gotcha and how callers avoid it.
```
