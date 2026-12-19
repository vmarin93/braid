package parser

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/vmarin93/braid/internal/spec"
)

func TestParseGoldenSample(t *testing.T) {
	src, err := os.ReadFile("../../testdata/sample-explainer.md")
	if err != nil {
		t.Fatalf("read sample explainer: %v", err)
	}

	got, err := Parse(src)
	if err != nil {
		t.Fatalf("Parse() unexpected error: %v", err)
	}

	want := spec.Document{
		Frontmatter: spec.Frontmatter{
			Title:    "Invoice Calculator Walkthrough",
			Subtitle: "Cent-exact billing math, per-line VAT rounding, and retry idempotency in invoice.go",
			Metrics: []spec.Metric{
				{Label: "Source Size", Value: "81 LOC", Tone: spec.MetricToneNeutral},
				{Label: "Arithmetic", Value: "Integer Cents", Tone: spec.MetricTonePositive},
				{Label: "Rounding Drift", Value: "±1¢ / line", Tone: spec.MetricToneWarning},
				{Label: "Concurrency", Value: "Not Thread-Safe", Tone: spec.MetricToneDanger},
			},
		},
		IntroNodes: []spec.Node{
			&spec.MarkdownBlock{
				SourceLine: 19,
				Source:     "`testdata/sample-src/invoice.go` implements a deterministic invoice calculator using integer cents and basis points (`10000 bp = 100%`) to avoid IEEE-754 floating-point drift.",
			},
		},
		Chapters: []spec.Chapter{
			{
				Number: 1,
				ID:     "architecture-data-flow",
				Title:  "Architecture & Data Flow",
				Nodes: []spec.Node{
					&spec.MarkdownBlock{
						SourceLine: 23,
						Source:     "`Calculator.Calculate` guards against duplicate retries via an in-memory map, iterates line items sequentially, and accumulates subtotal, discount, and tax totals in cents.",
					},
					&spec.DiagramBlock{
						BlockIndex: 1,
						SourceLine: 25,
						Source: strings.Join([]string{
							"direction: right",
							"",
							`req: "Calculate(key, discountBP, items)"`,
							`cache: "c.seen[key]?" {shape: diamond}`,
							`hit: "Return cached *Invoice"`,
							`loop: "Per-Line Loop\ngross -> discount -> net -> tax"`,
							`store: "Store c.seen[key]\n(if key != empty)"`,
							`out: "Final *Invoice"`,
							"",
							"req -> cache",
							`cache -> hit: "hit"`,
							`cache -> loop: "miss"`,
							"loop -> store",
							"store -> out",
							"",
						}, "\n"),
					},
					&spec.CardsBlock{
						BlockIndex: 2,
						SourceLine: 42,
						Title:      "Core Types & Functions",
						Items: []spec.CardItem{
							{
								Title:   "LineItem",
								File:    "testdata/sample-src/invoice.go:12-17",
								Summary: "Single billable SKU priced in integer cents with a per-item tax rate in basis points.",
								Tags:    []string{"input", "money"},
								Quirk:   "TaxRateBP uses 1/10000 units (1900 = 19.00%), not percentages.",
							},
							{
								Title:   "Invoice",
								File:    "testdata/sample-src/invoice.go:20-28",
								Summary: "Immutable-by-convention output holding subtotal, discount, tax, and final total in cents.",
								Tags:    []string{"output"},
							},
							{
								Title:   "Calculator",
								File:    "testdata/sample-src/invoice.go:31-37",
								Summary: "Stateful facade holding the in-memory idempotency cache map[string]*Invoice.",
								Tags:    []string{"stateful", "idempotency"},
								Quirk:   "Plain Go map without sync.RWMutex; concurrent calls will race.",
							},
							{
								Title:   "roundHalfUpBP",
								File:    "testdata/sample-src/invoice.go:76-81",
								Summary: "Integer half-up rounding helper for basis-point rates.",
								Tags:    []string{"math", "pure"},
							},
						},
					},
				},
			},
			{
				Number: 2,
				ID:     "calculation-pipeline",
				Title:  "Calculation Pipeline",
				Nodes: []spec.Node{
					&spec.MarkdownBlock{
						SourceLine: 67,
						Source:     "Every invoice moves through four deterministic stages. Discount is always deducted **before** tax is computed on the discounted net amount.",
					},
					&spec.StepsBlock{
						BlockIndex: 3,
						SourceLine: 69,
						Title:      "Request Lifecycle",
						Items: []spec.StepItem{
							{
								Title:  "Check idempotency cache",
								File:   "testdata/sample-src/invoice.go:41-43",
								Detail: "Look up key in c.seen; return cached *Invoice immediately on retry.",
							},
							{
								Title:  "Validate non-empty items",
								File:   "testdata/sample-src/invoice.go:44-46",
								Detail: "Reject empty item slices with ErrEmptyItems before allocating an Invoice.",
							},
							{
								Title:  "Compute per-line gross, discount, net, and tax",
								File:   "testdata/sample-src/invoice.go:54-66",
								Detail: "Reject non-positive Qty with ErrInvalidQty, then round discount and tax independently per line.",
							},
							{
								Title:  "Finalize total and memoize key",
								File:   "testdata/sample-src/invoice.go:68-72",
								Detail: "Set TotalCents = Subtotal - Discount + Tax and save to c.seen when key is non-empty.",
							},
						},
					},
					&spec.SnippetBlock{
						BlockIndex: 4,
						SourceLine: 86,
						Title:      "Per-line discount-before-tax loop and cache write",
						File:       "testdata/sample-src/invoice.go",
						Lines:      "54-72",
						Highlight:  []int{59, 61, 69},
						StartLine:  54,
						EndLine:    72,
					},
					&spec.MarkdownBlock{
						SourceLine: 93,
						Source: strings.Join([]string{
							"### Example Breakdown ($100.00 gross, 10% discount, 19% VAT)",
							"",
							"| Field | Formula | Result (cents) |",
							"| :--- | :--- | ---: |",
							"| Gross subtotal | `1 * 10000` | `10000` |",
							"| Discount (`1000 bp`) | `roundHalfUpBP(10000, 1000)` | `-1000` |",
							"| Net taxable base | `10000 - 1000` | `9000` |",
							"| Tax (`1900 bp`) | `roundHalfUpBP(9000, 1900)` | `+1710` |",
							"| **Final total** | `10000 - 1000 + 1710` | **`10710`** |",
						}, "\n"),
					},
					&spec.ChartBlock{
						BlockIndex: 5,
						SourceLine: 103,
						Type:       spec.ChartTypeStackedBar,
						Title:      "Final Invoice Composition (10710¢ total)",
						Unit:       "¢",
						Items: []spec.ChartItem{
							{Label: "Net Revenue", Value: new(float64(9000)), Note: "Subtotal after 10% discount"},
							{Label: "VAT Tax", Value: new(float64(1710)), Note: "19% applied to net"},
						},
					},
				},
			},
			{
				Number: 3,
				ID:     "rounding-concurrency-quirks",
				Title:  "Rounding & Concurrency Quirks",
				Nodes: []spec.Node{
					&spec.CalloutBlock{
						BlockIndex: 6,
						SourceLine: 118,
						Severity:   spec.CalloutSeverityWarning,
						Title:      "Per-line rounding can drift ±1¢ vs. subtotal rounding",
						Body:       "Rounding discount and tax inside the line loop ensures every printed invoice line reconciles for VAT audits, but summing many fractional lines can differ by a cent from taxing the grand total once.",
					},
					&spec.CalloutBlock{
						BlockIndex: 7,
						SourceLine: 124,
						Severity:   spec.CalloutSeverityDanger,
						Title:      "Calculator.seen is not safe for concurrent goroutines",
						Body:       "Calculate reads and writes c.seen without synchronization. Wrap c.seen with a sync.RWMutex or replace with a transactional DB lookup before sharing a Calculator across HTTP handlers.",
					},
					&spec.CalloutBlock{
						BlockIndex: 8,
						SourceLine: 130,
						Severity:   spec.CalloutSeverityInfo,
						Title:      "Empty idempotency key bypasses caching",
						Body:       `Passing key == "" skips storing the result in c.seen (line 69), allowing preview calculations without polluting memory.`,
					},
					&spec.SnippetBlock{
						BlockIndex: 9,
						SourceLine: 136,
						Title:      "Half-up integer basis-point rounding helper",
						File:       "testdata/sample-src/invoice.go",
						Lines:      "76-81",
						Highlight:  []int{80},
						Collapsed:  true,
						StartLine:  76,
						EndLine:    81,
					},
				},
			},
		},
	}

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Parse(sample-explainer.md) mismatch (-want +got):\n%s", diff)
	}
}

func TestParseValid(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want spec.Document
	}{
		{
			name: "empty input",
			src:  "",
			want: spec.Document{},
		},
		{
			name: "frontmatter only without body",
			src:  "---\ntitle: Only Meta\n---\n",
			want: spec.Document{
				Frontmatter: spec.Frontmatter{Title: "Only Meta"},
			},
		},
		{
			name: "intro markdown with H1, H3, normal code fence, and typed block before chapters",
			src: strings.Join([]string{
				"# Doc Title",
				"",
				"### Subheading",
				"",
				"```go",
				`fmt.Println("## Not a chapter")`,
				"```",
				"",
				"~~~CALLOUT",
				"severity: TIP",
				"title: Intro Tip",
				"body: Works before chapters.",
				"~~~",
			}, "\n"),
			want: spec.Document{
				IntroNodes: []spec.Node{
					&spec.MarkdownBlock{
						SourceLine: 1,
						Source: strings.Join([]string{
							"# Doc Title",
							"",
							"### Subheading",
							"",
							"```go",
							`fmt.Println("## Not a chapter")`,
							"```",
						}, "\n"),
					},
					&spec.CalloutBlock{
						BlockIndex: 1,
						SourceLine: 9,
						Severity:   spec.CalloutSeverityTip,
						Title:      "Intro Tip",
						Body:       "Works before chapters.",
					},
				},
			},
		},
		{
			name: "chapter slugs deduplicate collisions and fall back on empty or symbol titles",
			src: strings.Join([]string{
				"## Edge Cases 2",
				"First.",
				"",
				"## Edge Cases",
				"Second.",
				"",
				"## Edge Cases",
				"Third.",
				"",
				"## ???",
				"Fourth.",
				"",
				"##",
				"Fifth.",
			}, "\n"),
			want: spec.Document{
				Chapters: []spec.Chapter{
					{
						Number: 1,
						ID:     "edge-cases-2",
						Title:  "Edge Cases 2",
						Nodes:  []spec.Node{&spec.MarkdownBlock{SourceLine: 2, Source: "First."}},
					},
					{
						Number: 2,
						ID:     "edge-cases",
						Title:  "Edge Cases",
						Nodes:  []spec.Node{&spec.MarkdownBlock{SourceLine: 5, Source: "Second."}},
					},
					{
						Number: 3,
						ID:     "edge-cases-3",
						Title:  "Edge Cases",
						Nodes:  []spec.Node{&spec.MarkdownBlock{SourceLine: 8, Source: "Third."}},
					},
					{
						Number: 4,
						ID:     "chapter-4",
						Title:  "???",
						Nodes:  []spec.Node{&spec.MarkdownBlock{SourceLine: 11, Source: "Fourth."}},
					},
					{
						Number: 5,
						ID:     "chapter-5",
						Title:  "",
						Nodes:  []spec.Node{&spec.MarkdownBlock{SourceLine: 14, Source: "Fifth."}},
					},
				},
			},
		},
		{
			name: "inline markdown in H2 title extracts clean plain text",
			src:  "## The `Calculate` & *Math* Flow\n\nBody.\n",
			want: spec.Document{
				Chapters: []spec.Chapter{
					{
						Number: 1,
						ID:     "the-calculate-math-flow",
						Title:  "The Calculate & Math Flow",
						Nodes:  []spec.Node{&spec.MarkdownBlock{SourceLine: 3, Source: "Body."}},
					},
				},
			},
		},
		{
			name: "setext H2 consumes underline without leaking dashes into body",
			src:  "Setext Chapter\n---\n\nParagraph.\n",
			want: spec.Document{
				Chapters: []spec.Chapter{
					{
						Number: 1,
						ID:     "setext-chapter",
						Title:  "Setext Chapter",
						Nodes:  []spec.Node{&spec.MarkdownBlock{SourceLine: 4, Source: "Paragraph."}},
					},
				},
			},
		},
		{
			name: "empty ATX H2 after ## inside non-typed code fence preserves fence intact",
			src: strings.Join([]string{
				"```text",
				"##",
				"```",
				"",
				"##",
				"Chapter body.",
			}, "\n"),
			want: spec.Document{
				IntroNodes: []spec.Node{
					&spec.MarkdownBlock{
						SourceLine: 1,
						Source:     "```text\n##\n```",
					},
				},
				Chapters: []spec.Chapter{
					{
						Number: 1,
						ID:     "chapter-1",
						Title:  "",
						Nodes: []spec.Node{
							&spec.MarkdownBlock{SourceLine: 6, Source: "Chapter body."},
						},
					},
				},
			},
		},
		{
			name: "heading extracts autolinks, unescapes entities and backslash punctuation once, and folds multiline code spans",
			src: strings.Join([]string{
				`## API https://api.example.com <dev@example.com>`,
				"",
				`## A &amp; B &mdash; \*Notes\* \&amp; &#x27;ok&#x27;`,
				"",
				"`foo",
				"bar`",
				"---",
				"Done.",
			}, "\n"),
			want: spec.Document{
				Chapters: []spec.Chapter{
					{
						Number: 1,
						ID:     "api-https-api-example-com-dev-example-com",
						Title:  "API https://api.example.com dev@example.com",
					},
					{
						Number: 2,
						ID:     "a-b-notes-amp-ok",
						Title:  "A & B — *Notes* &amp; 'ok'",
					},
					{
						Number: 3,
						ID:     "foo-bar",
						Title:  "foo bar",
						Nodes: []spec.Node{
							&spec.MarkdownBlock{SourceLine: 8, Source: "Done."},
						},
					},
				},
			},
		},
		{
			name: "tab after fenced language tag still dispatches typed block",
			src:  "```d2\tmeta\na -> b\n```\n",
			want: spec.Document{
				IntroNodes: []spec.Node{
					&spec.DiagramBlock{
						BlockIndex: 1,
						SourceLine: 1,
						Source:     "a -> b\n",
					},
				},
			},
		},
		{
			name: "CRLF input parses frontmatter, chapter, and typed block with exact line numbers",
			src:  "---\r\ntitle: CRLF Doc\r\n---\r\n\r\n## Flow\r\n\r\n```d2\r\na -> b\r\n```\r\n",
			want: spec.Document{
				Frontmatter: spec.Frontmatter{Title: "CRLF Doc"},
				Chapters: []spec.Chapter{
					{
						Number: 1,
						ID:     "flow",
						Title:  "Flow",
						Nodes: []spec.Node{
							&spec.DiagramBlock{
								BlockIndex: 1,
								SourceLine: 7,
								Source:     "a -> b\r\n",
							},
						},
					},
				},
			},
		},
		{
			name: "typed fence inside blockquote or four-backtick example stays plain markdown",
			src: strings.Join([]string{
				"## Escaped Examples",
				"",
				"> ```chart",
				"> not dispatched",
				"> ```",
				"",
				"````markdown",
				"```chart",
				"type: bar",
				"```",
				"````",
			}, "\n"),
			want: spec.Document{
				Chapters: []spec.Chapter{
					{
						Number: 1,
						ID:     "escaped-examples",
						Title:  "Escaped Examples",
						Nodes: []spec.Node{
							&spec.MarkdownBlock{
								SourceLine: 3,
								Source: strings.Join([]string{
									"> ```chart",
									"> not dispatched",
									"> ```",
									"",
									"````markdown",
									"```chart",
									"type: bar",
									"```",
									"````",
								}, "\n"),
							},
						},
					},
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse([]byte(tc.src))
			if err != nil {
				t.Fatalf("Parse() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("Parse() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestParseMultiErrorCollection(t *testing.T) {
	src := strings.Join([]string{
		"---",
		"title: Broken Doc",
		"metrics:",
		"  - label: Health",
		"    value: Bad",
		"    tone: purple",
		"---",
		"",
		"## Chapter One",
		"",
		"```d2",
		"```",
		"",
		"```chart",
		"type: bar",
		"titel: Typo",
		"items:",
		"  - label: A",
		"    value: 1",
		"```",
		"",
		"```snippet",
		"file: internal/spec/blocks.go",
		"lines: 20-10",
		"highlight: [0]",
		"```",
		"",
		"```callout",
		"```",
	}, "\n")

	doc, err := Parse([]byte(src))
	if err == nil {
		t.Fatal("Parse() expected validation errors, got nil")
	}
	if diff := cmp.Diff(spec.Document{}, doc); diff != "" {
		t.Errorf("Parse() on error must return empty Document (-want +got):\n%s", diff)
	}

	valErrs, ok := errors.AsType[*spec.ValidationErrors](err)
	if !ok {
		t.Fatalf("expected *spec.ValidationErrors, got %T: %v", err, err)
	}

	want := spec.ValidationErrors{
		{
			BlockType: "frontmatter",
			Line:      1,
			Message:   `metric #1: invalid metric tone "purple"`,
			Hint:      "allowed: neutral, positive, warning, danger (or omit for neutral)",
		},
		{
			BlockIndex: 1,
			BlockType:  "d2",
			Line:       11,
			Message:    "d2 diagram source is empty",
			Hint:       "add at least one node or edge (e.g. a -> b)",
		},
		{
			BlockIndex: 2,
			BlockType:  "chart",
			Line:       16,
			Message:    "field titel not found in type spec.ChartBlock",
			Hint:       "allowed chart fields: type, title, unit, items (item fields: label, value, note)",
		},
		{
			BlockIndex: 3,
			BlockType:  "snippet",
			Line:       22,
			Message:    `invalid line range "20-10": end line 10 is before start line 20`,
			Hint:       `use a 1-based line or ascending range like "42" or "42-78"`,
		},
		{
			BlockIndex: 3,
			BlockType:  "snippet",
			Line:       22,
			Message:    "highlight line 0 must be >= 1",
			Hint:       "use 1-based line numbers inside the snippet range",
		},
		{
			BlockIndex: 4,
			BlockType:  "callout",
			Line:       28,
			Message:    `invalid callout severity ""`,
			Hint:       "allowed: info, tip, warning, danger",
		},
		{
			BlockIndex: 4,
			BlockType:  "callout",
			Line:       28,
			Message:    "title is required",
			Hint:       "add a concise callout title",
		},
		{
			BlockIndex: 4,
			BlockType:  "callout",
			Line:       28,
			Message:    "body is required",
			Hint:       "add a body explaining the quirk or takeaway",
		},
	}

	if diff := cmp.Diff(want, *valErrs); diff != "" {
		t.Errorf("ValidationErrors mismatch (-want +got):\n%s", diff)
	}
}

func TestParseBlockErrors(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want spec.ValidationErrors
	}{
		{
			name: "unterminated frontmatter stops early",
			src:  "---\ntitle: Unclosed\n## Chapter\n```d2\n```\n",
			want: spec.ValidationErrors{{
				BlockType: "frontmatter",
				Line:      1,
				Message:   "unterminated frontmatter",
				Hint:      "add a closing --- line after the YAML frontmatter",
			}},
		},
		{
			name: "unterminated typed block at EOF",
			src:  "## Chapter\n\n```chart\ntype: bar\n",
			want: spec.ValidationErrors{{
				BlockIndex: 1,
				BlockType:  "chart",
				Line:       3,
				Message:    "unterminated chart block",
				Hint:       "add a closing fence line (``` or ~~~) matching the opening fence",
			}},
		},
		{
			name: "YAML syntax error inside typed block reports exact shifted line",
			src: strings.Join([]string{
				"## Chapter",
				"",
				"```cards",
				"title: Ok",
				"  bad: indent",
				"```",
			}, "\n"),
			want: spec.ValidationErrors{{
				BlockIndex: 1,
				BlockType:  "cards",
				Line:       5,
				Message:    "invalid YAML: mapping values are not allowed in this context",
				Hint:       "fix YAML syntax in cards (check indentation, colons, and quotes)",
			}},
		},
		{
			name: "second YAML document inside typed block is rejected",
			src: strings.Join([]string{
				"```steps",
				"title: First",
				"...",
				"title: Second",
				"```",
			}, "\n"),
			want: spec.ValidationErrors{{
				BlockIndex: 1,
				BlockType:  "steps",
				Line:       1,
				Message:    "steps must contain a single YAML mapping",
				Hint:       "remove extra YAML document separators (such as '...') inside steps",
			}},
		},
		{
			name: "multiline YAML scalar type error shifts line without leaking YAML line prefix",
			src: strings.Join([]string{
				"## Chapter",
				"",
				"```snippet",
				"file: foo.go",
				"lines: 1-10",
				"collapsed: |",
				"  not",
				"  bool",
				"```",
			}, "\n"),
			want: spec.ValidationErrors{{
				BlockIndex: 1,
				BlockType:  "snippet",
				Line:       6,
				Message:    "cannot unmarshal !!str `not\nbool\n` into bool",
				Hint:       "check YAML field types (snippet expects a YAML mapping matching its schema)",
			}},
		},
		{
			name: "duplicate YAML key shifts both error line and already-defined line",
			src: strings.Join([]string{
				"---",
				"title: Doc",
				"---",
				"",
				"## Chapter",
				"",
				"```callout",
				"severity: info",
				"title: First",
				"title: Second",
				"body: Hi",
				"```",
			}, "\n"),
			want: spec.ValidationErrors{{
				BlockIndex: 1,
				BlockType:  "callout",
				Line:       10,
				Message:    `mapping key "title" already defined at line 9`,
				Hint:       "check YAML structure and field names in callout",
			}},
		},
		{
			name: "null YAML root, mapping key, and list item are rejected",
			src: strings.Join([]string{
				"---",
				"null",
				"---",
				"",
				"```cards",
				"null: ignored",
				"items:",
				"  - title: A",
				"    summary: B",
				"  -",
				"```",
			}, "\n"),
			want: spec.ValidationErrors{
				{
					BlockType: "frontmatter",
					Line:      2,
					Message:   "frontmatter must be a YAML mapping, not null",
					Hint:      "provide YAML key-value fields or leave the block empty if optional",
				},
				{
					BlockIndex: 1,
					BlockType:  "cards",
					Line:       6,
					Message:    "null YAML mapping key is not allowed",
					Hint:       "allowed cards fields: title, items (item fields: title, file, summary, tags, quirk)",
				},
				{
					BlockIndex: 1,
					BlockType:  "cards",
					Line:       10,
					Message:    "null list item is not allowed",
					Hint:       "remove empty list entries (such as a bare '-' or 'null')",
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := Parse([]byte(tc.src))
			if err == nil {
				t.Fatal("Parse() expected error, got nil")
			}
			if diff := cmp.Diff(spec.Document{}, doc); diff != "" {
				t.Errorf("Parse() on error must return empty Document (-want +got):\n%s", diff)
			}
			valErrs, ok := errors.AsType[*spec.ValidationErrors](err)
			if !ok {
				t.Fatalf("expected *spec.ValidationErrors, got %T: %v", err, err)
			}
			if diff := cmp.Diff(tc.want, *valErrs); diff != "" {
				t.Errorf("ValidationErrors mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
