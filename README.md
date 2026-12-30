# Braid

**Markdown-first visual codebase explainers with zero JavaScript.**

Braid is a single native Go binary that compiles compact, human-readable Markdown documents (`.braid/<slug>.md`) into standalone, offline-ready HTML walkthroughs (`.braid/<slug>.html`) — designed for coding agents and engineers alike.

Instead of asking an LLM to hand-author hundreds of lines of CSS, raw SVG coordinates, and copy-pasted source files, the agent writes structured Markdown + typed YAML/D2 blocks and Braid deterministically renders the visual layout, diagrams, charts, and syntax-highlighted code slices.

## Core Guarantees

- **Single Source of Truth:** `.braid/<slug>.md` stays compact, git-diffable, and directly readable by both humans and future agent turns; `.braid/<slug>.html` is its deterministic compiled view.
- **Zero-Echo Code Snippets:** Agents cite real repo code by `file` + `lines` (+ optional `highlight`) instead of echoing source files into Markdown. Braid resolves slices directly from disk with strict repository-root containment (rejecting `..`, symlink escapes, absolute paths, and out-of-range lines).
- **0 Bytes of JavaScript:** Compiled HTML files contain zero `<script>` tags and zero inline `on*=` event handlers. Interactivity — Light/Dark/System theme toggle, scenario tabs, fullscreen diagram zoom (`popover`), callout filters (`:has()`), and collapsible deep dives (`<details>`) — is pure HTML + modern CSS.
- **Single-Pass Multi-Error Validation:** `braid build` and `braid validate` check every YAML field (`KnownFields(true)`), enum, D2 diagram, and file-slice line bound in one pass and print *all* errors with actionable hints before exiting non-zero.

## Install

Requires **Go 1.27.5+** with `$GOBIN` or `$GOPATH/bin` (typically `~/go/bin`) on your `PATH`. No Node, Python, or external runtime dependencies.

### From GitHub (recommended)

```bash
go install github.com/vmarin93/braid/cmd/braid@latest
braid --version
```

### From a local clone

```bash
git clone https://github.com/vmarin93/braid.git
cd braid
go install ./cmd/braid
braid --version
```

### Install the Agent Skill

Braid embeds a compact progressive-disclosure `SKILL.md` so coding agents automatically know when and how to write `.braid/` explainers:

```bash
# Workspace-local install (auto-detects git repo root; defaults to --agent agy)
braid skill install

# User-global install across Antigravity, Claude Code, and Codex
braid skill install --global --agent all

# Or inspect the embedded skill directly
braid skill
```

Supported `--agent` targets: `agy` (default), `claude`, `codex`, or `all`.

## Quickstart

From a local clone of this repo, try compiling the included golden example ([testdata/sample-explainer.md](testdata/sample-explainer.md), referencing [testdata/sample-src/invoice.go](testdata/sample-src/invoice.go)):

```bash
braid build testdata/sample-explainer.md -o /tmp/sample-explainer.html
```

Or in any repository with the skill installed, ask your coding agent:

> *"Explain how `<module or feature>` works visually using braid."*

The agent writes `.braid/<slug>.md`, runs `braid build <slug>`, fixes any reported validation errors in one pass, and hands you `.braid/<slug>.html` to open directly in any modern browser.

## CLI Reference

| Command | Description |
| :--- | :--- |
| `braid build <input.md\|slug> [--root dir] [-o out.html]` | Validate and compile a Braid Markdown document into a standalone zero-JS HTML file. A bare `<slug>` resolves to `.braid/<slug>.md` → `.braid/<slug>.html`. |
| `braid validate <input.md\|slug> [--root dir]` | Run full single-pass validation (frontmatter, YAML schemas, D2 compilation, snippet bounds) without writing HTML. |
| `braid skill` | Print the embedded `SKILL.md` to `stdout`. |
| `braid skill install [--global] [--root dir] [--agent agy\|claude\|codex\|all]` | Atomically install `SKILL.md` into workspace or user-global agent skill directories. |
| `braid version` (`-v`, `--version`) | Print the installed Braid version. |

## Block Catalog

Every `##` heading automatically becomes a numbered chapter (`Chapter 01`, `Chapter 02`, …) wired to a sticky wrapping top chapter bar. Optional YAML frontmatter sets `title`, `subtitle`, `accent` (`orange` default, plus `blue`, `violet`, `teal`, `green`, `amber`, `rose`, `cyan`), and top-level `metrics[]`.

| Block | Purpose | Highlights |
| :--- | :--- | :--- |
| `d2` | Architecture & flow diagrams | Compiled to inline SVG with light/dark OKLCH theming, built-in semantic classes (`entry`, `core`, `related`, `aux`, `store`, `external`, `danger`, `async`), page-level `@font-face` deduplication, and zero-JS `popover` zoom. |
| `snippet` | Zero-echo code excerpts | Resolved directly from disk via `file` + `lines` + optional `highlight`; Chroma syntax highlighting with real line numbers; collapsed by default (`open: true` optional). |
| `compare` | Side-by-side Naive vs. Actual | Supports inline `code`+`lang` or file-backed `file`+`lines` on either side, paired with a `why:` explanation. |
| `cards` | Conceptual contracts & types | Categorical accent grid with optional `file` pills, `tags`, and `quirk` callouts. |
| `steps` | Execution & request lifecycles | Numbered vertical pipeline with optional `file` references and Markdown `detail`. |
| `chart` | Quantitative runtime visuals | Pure CSS (`bar`, `stacked-bar`, `donut`) and inline SVG (`line` with signed-value support, `grouped-bar`) with accessible fallbacks. |
| `schema` | Data models & relationships | Single YAML source generates both a crow's-foot D2 ERD (when `fk:` links exist) and role-styled table cards (`domain`, `join`, `lookup`, `auth`, `log`, `queue`). |
| `transform` | Worked data pipelines | Responsive 2–6 stage horizontal flow supporting annotated `rows` (with `pruned: true` strike-through), inline `code`, or zero-echo `snippet` stages. |
| `scenario` | Interactive state switchers | Pure-CSS `:has(:checked)` tabs (2–6 scenarios, optional `numbered: true`) synchronizing a signed `gauge`, `readouts`, `chart`, `body`, `table` (with colored chips), and `code`/`snippet`. |
| `accordion` | Deep dives, invariants & trade-offs | Collapsible native `<details>` cards with smooth CSS `::details-content` transitions and full Markdown bodies. |
| `callout` | High-signal warnings & quirks | Severity-badged callouts (`info`, `warning`, `danger`, `tip`) paired with a pure-CSS `:has()` severity filter bar. |

Run `braid skill` to view the compact YAML reference for all 11 blocks.

## Architecture

```text
  .braid/<slug>.md  ──▶  internal/parser   ──▶  spec.Document (+ ValidationErrors)
                         (goldmark + yaml)              │
                                                        ▼
  repo source files ──▶  internal/resolver ──▶  internal/render  ──▶  .braid/<slug>.html
  (--root containment)   (SnippetReader)        (D2 SVG + Chroma      (single file, 0 B JS,
                                                 + CSS/SVG charts      feature-gated CSS)
                                                 + html/template)
```

| Package | Responsibility |
| :--- | :--- |
| `cmd/braid` | Thin CLI entrypoint (`build`, `validate`, `skill`, `version`). |
| `internal/spec` | Pure domain types, closed validated enums, and multi-error collector (`ValidationErrors`). |
| `internal/resolver` | Upward git-root discovery and traversal/symlink-safe file-slice reader. |
| `internal/parser` | Strict YAML frontmatter + `goldmark` AST walker + single-pass block decoding. |
| `internal/render` | Zero-JS HTML/SVG renderers, compact Chroma formatter, D2 compilation & font hoisting. |
| `internal/assets` | Embedded modular CSS partials (`//go:embed`), build-time minifier, and feature-gated assembly. |
| `internal/skill` | Embedded `SKILL.md` and atomic multi-agent installer. |
| `internal/fsutil` | Atomic file writes and directory-path guards shared by CLI and skill installer. |
| `evals/` | Local A/B eval harness comparing Baseline raw HTML vs. Braid via `agy --output-format stream-json`. |

## A/B Benchmark Results

Measured with the local harness (`go run ./evals`) across the 3 committed synthetic Go fixtures in [`evals/fixtures/`](evals/fixtures/manifest.yaml) — `01-small-module` (`ratelimit`, ~245 non-test LOC), `02-medium-service` (`webhookd`, ~785 non-test LOC), and `03-splitpot` (`splitpot`, ~1,790 non-test LOC full-stack web app) — comparing **Baseline raw zero-JS HTML** against **Braid** on **`gemini-helium-high`** (effort: `high`, 3/3 complete pairs):

### Aggregate Summary (3/3 Fixtures)

| Metric | Baseline (Raw HTML) | Braid | Delta |
| :--- | ---: | ---: | ---: |
| **Output tokens** (incl. thinking) | 137,422 | 40,606 | **-70.5%** |
| **Visible output tokens** | 112,205 | 24,066 | **-78.6%** |
| **Total tokens** (uncached input + output) | 482,605 | 196,139 | **-59.4%** |
| **Effective input** (input + cache read) | 2,489,750 | 959,419 | **-61.5%** |
| **Combined wall-clock time** | 504.8s | 201.3s | **-60.1%** |
| **Tool calls** | 74 | 41 | **-44.6%** |
| **Zero-JS HTML pass** | 3/3 | 3/3 | — |
| **Braid ≤ 1 build retry** | — | 3/3 (max 1) | — |

### Per-Fixture Breakdown

| Fixture | Arm | Output | Visible | Total | Time | Tools | Retries | SVGs | Blocks | HTML | MD |
| :--- | :--- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `01-small-module` | baseline | 50,477 | 39,231 | 174,785 | 164.2s | 21 | 0 | 5 | — | 100.0 KB | — |
| `01-small-module` | **braid** | **10,321** | **6,166** | **47,600** | **55.5s** | **8** | 0 | 3 | 14 | 182.3 KB | 15.4 KB |
| `02-medium-service` | baseline | 41,955 | 35,471 | 140,087 | 168.9s | 22 | 0 | 2 | — | 97.9 KB | — |
| `02-medium-service` | **braid** | **13,268** | **7,920** | **61,794** | **59.5s** | **10** | 1 | 3 | 17 | 210.5 KB | 20.3 KB |
| `03-splitpot` | baseline | 44,990 | 37,503 | 167,733 | 171.7s | 31 | 0 | 3 | — | 96.6 KB | — |
| `03-splitpot` | **braid** | **17,017** | **9,980** | **86,745** | **86.2s** | **23** | 1 | 4 | 14 | 221.3 KB | 23.8 KB |

*Notes:* `output_tokens` includes `thinking_tokens` (`Visible = output_tokens - thinking_tokens`). `Total = uncached input_tokens + output_tokens`. Baseline runs with `--disable-slash-commands` and no Braid skill. Run the suite locally with `go run ./evals` (outputs saved to gitignored `evals/runs/<timestamp>/`, including a dogfooded `report.html`).

## Development

Toolchain versions (`go`, `golangci-lint`, `gotestsum`, `lefthook`, `gopls`) are pinned in [mise.toml](mise.toml):

```bash
mise install      # install pinned toolchain
mise run lint     # golangci-lint + formatting check
mise run test     # gotestsum with -race across all packages
mise run install  # go install ./cmd/braid
```

## License

[MIT](LICENSE) © 2026 Vasile Marin
