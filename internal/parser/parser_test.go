package parser

import (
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

	got, valErrs := Parse(src)
	if len(valErrs) > 0 {
		t.Fatalf("Parse() unexpected errors: %v", valErrs.Err())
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
					&spec.SnippetBlock{
						BlockIndex: 5,
						SourceLine: 93,
						Title:      "Half-up integer basis-point rounding helper",
						File:       "testdata/sample-src/invoice.go",
						Lines:      "76-81",
						Highlight:  []int{80},
						Collapsed:  true,
						StartLine:  76,
						EndLine:    81,
					},
					&spec.MarkdownBlock{
						SourceLine: 101,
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
						BlockIndex: 6,
						SourceLine: 111,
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
						BlockIndex: 7,
						SourceLine: 126,
						Severity:   spec.CalloutSeverityWarning,
						Title:      "Per-line rounding can drift ±1¢ vs. subtotal rounding",
						Body:       "Rounding discount and tax inside the line loop ensures every printed invoice line reconciles for VAT audits, but summing many fractional lines can differ by a cent from taxing the grand total once.",
					},
					&spec.CalloutBlock{
						BlockIndex: 8,
						SourceLine: 132,
						Severity:   spec.CalloutSeverityDanger,
						Title:      "Calculator.seen is not safe for concurrent goroutines",
						Body:       "Calculate reads and writes c.seen without synchronization. Wrap c.seen with a sync.RWMutex or replace with a transactional DB lookup before sharing a Calculator across HTTP handlers.",
					},
					&spec.CalloutBlock{
						BlockIndex: 9,
						SourceLine: 138,
						Severity:   spec.CalloutSeverityInfo,
						Title:      "Empty idempotency key bypasses caching",
						Body:       `Passing key == "" skips storing the result in c.seen (line 69), allowing preview calculations without polluting memory.`,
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
			got, valErrs := Parse([]byte(tc.src))
			if len(valErrs) > 0 {
				t.Fatalf("Parse() unexpected errors: %v", valErrs.Err())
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

	_, valErrs := Parse([]byte(src))
	if len(valErrs) == 0 {
		t.Fatal("Parse() expected validation errors, got none")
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
			Hint:       "allowed chart fields: type, title, unit, items (for bar/stacked-bar/donut) or x, series, x_label, y_label (for line/grouped-bar)",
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

	if diff := cmp.Diff(want, valErrs); diff != "" {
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
		{
			name: "YAML anchors and aliases are rejected before expansion",
			src: strings.Join([]string{
				"## Chapter",
				"",
				"```cards",
				"items:",
				"  - &item",
				"    title: A",
				"    summary: B",
				"  - *item",
				"```",
			}, "\n"),
			want: spec.ValidationErrors{{
				BlockIndex: 1,
				BlockType:  "cards",
				Line:       8,
				Message:    "YAML aliases are not allowed",
				Hint:       "inline the value directly instead of using YAML anchors/aliases (& and *)",
			}},
		},
		{
			name: "YAML binary tags are rejected in frontmatter and typed blocks",
			src: strings.Join([]string{
				"---",
				"title: !!binary AAA=",
				"---",
				"",
				"## Chapter",
				"",
				"```callout",
				"severity: info",
				"title: Ok",
				"body: !<tag:yaml.org,2002:binary> /+8=",
				"```",
			}, "\n"),
			want: spec.ValidationErrors{
				{
					BlockType: "frontmatter",
					Line:      2,
					Message:   "YAML !!binary tag is not allowed",
					Hint:      "use plain UTF-8 text instead of !!binary base64 values",
				},
				{
					BlockIndex: 1,
					BlockType:  "callout",
					Line:       10,
					Message:    "YAML !!binary tag is not allowed",
					Hint:       "use plain UTF-8 text instead of !!binary base64 values",
				},
			},
		},
		{
			name: "internal yaml-ignored fields are rejected by KnownFields",
			src: strings.Join([]string{
				"```snippet",
				"file: foo.go",
				"lines: 1-5",
				"startline: 1",
				"endline: 5",
				"blockindex: 99",
				"```",
			}, "\n"),
			want: spec.ValidationErrors{
				{
					BlockIndex: 1,
					BlockType:  "snippet",
					Line:       4,
					Message:    "field startline not found in type spec.SnippetBlock",
					Hint:       "allowed snippet fields: title, file, lines, highlight, collapsed",
				},
				{
					BlockIndex: 1,
					BlockType:  "snippet",
					Line:       5,
					Message:    "field endline not found in type spec.SnippetBlock",
					Hint:       "allowed snippet fields: title, file, lines, highlight, collapsed",
				},
				{
					BlockIndex: 1,
					BlockType:  "snippet",
					Line:       6,
					Message:    "field blockindex not found in type spec.SnippetBlock",
					Hint:       "allowed snippet fields: title, file, lines, highlight, collapsed",
				},
			},
		},
		{
			name: "comment-only typed YAML block fails required field validation",
			src: strings.Join([]string{
				"## Chapter",
				"",
				"```snippet",
				"# TODO: fill this in",
				"```",
			}, "\n"),
			want: spec.ValidationErrors{
				{
					BlockIndex: 1,
					BlockType:  "snippet",
					Line:       3,
					Message:    "file is required",
					Hint:       "set file to a repository-relative path",
				},
				{
					BlockIndex: 1,
					BlockType:  "snippet",
					Line:       3,
					Message:    "line range is empty",
					Hint:       `use a 1-based line or ascending range like "42" or "42-78"`,
				},
			},
		},
		{
			name: "CRLF document shifts YAML error line accurately",
			src: strings.Join([]string{
				"---",
				"title: CRLF Doc",
				"---",
				"",
				"## Chapter",
				"",
				"```chart",
				"type: bar",
				"titel: Typo",
				"items:",
				"  - label: A",
				"    value: 1",
				"```",
			}, "\r\n"),
			want: spec.ValidationErrors{{
				BlockIndex: 1,
				BlockType:  "chart",
				Line:       9,
				Message:    "field titel not found in type spec.ChartBlock",
				Hint:       "allowed chart fields: type, title, unit, items (for bar/stacked-bar/donut) or x, series, x_label, y_label (for line/grouped-bar)",
			}},
		},
		{
			name: "typed blocks nested inside lists are rejected with exact lines",
			src: strings.Join([]string{
				"---",
				"title: List Nesting",
				"---",
				"",
				"## Steps",
				"",
				"1. Inspect the code:",
				"",
				"   ```snippet",
				"   file: missing.go",
				"   lines: 1-999",
				"   ```",
				"",
				"   - Deeper bullet:",
				"",
				"     ```d2",
				"     a -> b",
				"     ```",
			}, "\n"),
			want: spec.ValidationErrors{
				{
					BlockType: "snippet",
					Line:      9,
					Message:   "typed snippet block cannot be nested inside a list",
					Hint:      "move the snippet fence to top level, unindented outside the list",
				},
				{
					BlockType: "d2",
					Line:      16,
					Message:   "typed d2 block cannot be nested inside a list",
					Hint:      "move the d2 fence to top level, unindented outside the list",
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, valErrs := Parse([]byte(tc.src))
			if len(valErrs) == 0 {
				t.Fatal("Parse() expected validation errors, got none")
			}
			if diff := cmp.Diff(tc.want, valErrs); diff != "" {
				t.Errorf("ValidationErrors mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestParsePreservesValidBlocksAlongsideErrors(t *testing.T) {
	src := strings.Join([]string{
		"---",
		"title: Partial",
		"metrics:",
		"  - label: Bad",
		"    value: \"1\"",
		"    tone: purple",
		"---",
		"",
		"## Chapter",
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
		"lines: 1-10",
		"```",
		"",
		"```d2",
		"a -> b",
		"```",
	}, "\n")

	gotDoc, gotErrs := Parse([]byte(src))

	wantErrs := spec.ValidationErrors{
		{
			BlockType: "frontmatter",
			Line:      1,
			Message:   `metric #1: invalid metric tone "purple"`,
			Hint:      "allowed: neutral, positive, warning, danger (or omit for neutral)",
		},
		{
			BlockIndex: 1,
			BlockType:  "chart",
			Line:       13,
			Message:    "field titel not found in type spec.ChartBlock",
			Hint:       "allowed chart fields: type, title, unit, items (for bar/stacked-bar/donut) or x, series, x_label, y_label (for line/grouped-bar)",
		},
	}
	if diff := cmp.Diff(wantErrs, gotErrs); diff != "" {
		t.Errorf("Parse errors mismatch (-want +got):\n%s", diff)
	}

	wantDoc := spec.Document{
		Chapters: []spec.Chapter{
			{
				Number: 1,
				ID:     "chapter",
				Title:  "Chapter",
				Nodes: []spec.Node{
					&spec.SnippetBlock{
						BlockIndex: 2,
						SourceLine: 19,
						File:       "internal/spec/blocks.go",
						Lines:      "1-10",
						StartLine:  1,
						EndLine:    10,
					},
					&spec.DiagramBlock{
						BlockIndex: 3,
						SourceLine: 24,
						Source:     "a -> b\n",
					},
				},
			},
		},
	}
	if diff := cmp.Diff(wantDoc, gotDoc); diff != "" {
		t.Errorf("Parse doc mismatch (-want +got):\n%s", diff)
	}
}

func TestParseAllowsNonTypedFencesInListsAndQuotedTypedFences(t *testing.T) {
	src := strings.Join([]string{
		"## Examples",
		"",
		"- Regular Go fence inside a list:",
		"",
		"  ```go",
		"  fmt.Println(\"ok\")",
		"  ```",
		"",
		"- Quoted typed fence inside a list blockquote:",
		"",
		"  > ```snippet",
		"  > file: example.go",
		"  > lines: 1-2",
		"  > ```",
	}, "\n")

	doc, valErrs := Parse([]byte(src))
	if len(valErrs) > 0 {
		t.Fatalf("Parse() unexpected errors: %v", valErrs.Err())
	}
	if len(doc.Chapters) != 1 || len(doc.Chapters[0].Nodes) != 1 {
		t.Fatalf("expected 1 chapter with 1 MarkdownBlock, got %+v", doc.Chapters)
	}
	if _, ok := doc.Chapters[0].Nodes[0].(*spec.MarkdownBlock); !ok {
		t.Fatalf("expected *spec.MarkdownBlock, got %T", doc.Chapters[0].Nodes[0])
	}
}

func TestParseCompareBlock(t *testing.T) {
	src := strings.Join([]string{
		"## Architecture",
		"",
		"```compare",
		"title: Separating main() from run()",
		"description: Keep process exit out of subcommand handlers.",
		"before:",
		"  title: Anti-Pattern",
		"  subtitle: Untestable & skips defers",
		"  lang: go",
		"  code: |",
		"    func main() {",
		"        os.Exit(2)",
		"    }",
		"after:",
		"  title: Actual Implementation",
		"  subtitle: Pure, injectable, signal-aware",
		"  file: cmd/braid/main.go",
		"  lines: 30-35",
		"  highlight: [31, 32]",
		"why_title: Why This Matters",
		"why: Keeping `main()` thin preserves `defer` cleanup.",
		"```",
	}, "\n")

	got, valErrs := Parse([]byte(src))
	if len(valErrs) > 0 {
		t.Fatalf("Parse() unexpected errors:\n%s", valErrs.Error())
	}

	want := spec.Document{
		Chapters: []spec.Chapter{
			{
				Number: 1,
				ID:     "architecture",
				Title:  "Architecture",
				Nodes: []spec.Node{
					&spec.CompareBlock{
						BlockIndex:  1,
						SourceLine:  3,
						Title:       "Separating main() from run()",
						Description: "Keep process exit out of subcommand handlers.",
						Before: spec.CompareSide{
							Title:    "Anti-Pattern",
							Subtitle: "Untestable & skips defers",
							Lang:     "go",
							Code:     "func main() {\n    os.Exit(2)\n}\n",
						},
						After: spec.CompareSide{
							Title:     "Actual Implementation",
							Subtitle:  "Pure, injectable, signal-aware",
							File:      "cmd/braid/main.go",
							Lines:     "30-35",
							Highlight: []int{31, 32},
							StartLine: 30,
							EndLine:   35,
						},
						WhyTitle: "Why This Matters",
						Why:      "Keeping `main()` thin preserves `defer` cleanup.",
					},
				},
			},
		},
	}

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Parse(compare) mismatch (-want +got):\n%s", diff)
	}
}

func TestParseCompareBlockErrors(t *testing.T) {
	src := strings.Join([]string{
		"## Errors",
		"",
		"```compare",
		"titel: Unknown top-level key",
		"before:",
		"  title: Naive",
		"  code: x := 1",
		"after:",
		"  title: Actual",
		"  code: x := 2",
		"```",
		"",
		"```compare",
		"before:",
		"  title: Naive",
		"  code: x := 1",
		"  highlight: [1]",
		"after:",
		"  title: Actual",
		"  file: cmd/braid/main.go",
		"  lines: 1-5",
		"  lang: go",
		"```",
	}, "\n")

	_, gotErrs := Parse([]byte(src))

	wantErrs := spec.ValidationErrors{
		{
			BlockIndex: 1,
			BlockType:  "compare",
			Line:       4,
			Message:    "field titel not found in type spec.CompareBlock",
			Hint:       "allowed compare fields: title, description, before, after, why_title, why (side fields: title, subtitle, lang, code, file, lines, highlight)",
		},
		{
			BlockIndex: 2,
			BlockType:  "compare",
			Line:       13,
			Message:    "before: highlight is not supported with inline code",
			Hint:       "remove highlight or switch to file + lines snippet mode",
		},
		{
			BlockIndex: 2,
			BlockType:  "compare",
			Line:       13,
			Message:    "after: lang is not supported with file snippet mode",
			Hint:       "remove lang (syntax highlighting is inferred from the file path)",
		},
	}

	if diff := cmp.Diff(wantErrs, gotErrs); diff != "" {
		t.Errorf("Parse(compare errors) mismatch (-want +got):\n%s", diff)
	}
}

func TestParseAccordionBlock(t *testing.T) {
	src := strings.Join([]string{
		"## Deep Dives",
		"",
		"```accordion",
		"title: Subtle Invariants & Trade-offs",
		"items:",
		"  - title: Why FormatMoney uses uint64 arithmetic",
		"    body: |",
		"      Negating `math.MinInt64` overflows signed `int64`.",
		"",
		"      - Safe across all 4 currencies",
		"  - title: What the test suite verifies",
		"    open: true",
		"    body: >",
		"      Covers rounding ties and concurrent writes.",
		"```",
	}, "\n")

	got, valErrs := Parse([]byte(src))
	if len(valErrs) > 0 {
		t.Fatalf("Parse() unexpected errors:\n%s", valErrs.Error())
	}

	want := spec.Document{
		Chapters: []spec.Chapter{
			{
				Number: 1,
				ID:     "deep-dives",
				Title:  "Deep Dives",
				Nodes: []spec.Node{
					&spec.AccordionBlock{
						BlockIndex: 1,
						SourceLine: 3,
						Title:      "Subtle Invariants & Trade-offs",
						Items: []spec.AccordionItem{
							{
								Title: "Why FormatMoney uses uint64 arithmetic",
								Body:  "Negating `math.MinInt64` overflows signed `int64`.\n\n- Safe across all 4 currencies\n",
								Open:  false,
							},
							{
								Title: "What the test suite verifies",
								Body:  "Covers rounding ties and concurrent writes.\n",
								Open:  true,
							},
						},
					},
				},
			},
		},
	}

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Parse(accordion) mismatch (-want +got):\n%s", diff)
	}
}

func TestParseAccordionBlockErrors(t *testing.T) {
	src := strings.Join([]string{
		"## Errors",
		"",
		"```accordion",
		"items:",
		"  - title: Unknown field test",
		"    tone: warning",
		"    body: Some details.",
		"```",
		"",
		"```accordion",
		"items:",
		"  - title: Missing body",
		"```",
		"",
		"- nested list item",
		"",
		"  ```accordion",
		"  items:",
		"    - title: Nested",
		"      body: Not allowed in list",
		"  ```",
	}, "\n")

	_, gotErrs := Parse([]byte(src))

	wantErrs := spec.ValidationErrors{
		{
			BlockIndex: 1,
			BlockType:  "accordion",
			Line:       6,
			Message:    "field tone not found in type spec.AccordionItem",
			Hint:       "allowed accordion fields: title, items (item fields: title, body, open)",
		},
		{
			BlockIndex: 2,
			BlockType:  "accordion",
			Line:       10,
			Message:    "item #1: body is required",
			Hint:       "add a Markdown body to item #1",
		},
		{
			BlockType: "accordion",
			Line:      17,
			Message:   "typed accordion block cannot be nested inside a list",
			Hint:      "move the accordion fence to top level, unindented outside the list",
		},
	}

	if diff := cmp.Diff(wantErrs, gotErrs); diff != "" {
		t.Errorf("Parse(accordion errors) mismatch (-want +got):\n%s", diff)
	}
}

func TestParseSchemaBlock(t *testing.T) {
	src := strings.Join([]string{
		"## Persistence",
		"",
		"```schema",
		"title: PostgreSQL Data Model",
		"tables:",
		"  - name: purchases",
		"    role: domain",
		"    note: \"`UNIQUE(date, store_id)`\"",
		"    columns:",
		"      - name: id",
		"        type: SERIAL",
		"        pk: true",
		"      - name: store_id",
		"        type: INT",
		"        fk: stores.id",
		"        note: CASCADE",
		"  - name: stores",
		"    role: lookup",
		"    columns:",
		"      - name: id",
		"        type: SERIAL",
		"        pk: true",
		"      - name: name",
		"        type: VARCHAR(50)",
		"note: Every table carries `created_at` via trigger.",
		"```",
	}, "\n")

	got, valErrs := Parse([]byte(src))
	if len(valErrs) > 0 {
		t.Fatalf("Parse() unexpected errors:\n%s", valErrs.Error())
	}

	want := spec.Document{
		Chapters: []spec.Chapter{
			{
				Number: 1,
				ID:     "persistence",
				Title:  "Persistence",
				Nodes: []spec.Node{
					&spec.SchemaBlock{
						BlockIndex: 1,
						SourceLine: 3,
						Title:      "PostgreSQL Data Model",
						Tables: []spec.SchemaTable{
							{
								Name: "purchases",
								Role: spec.SchemaTableRoleDomain,
								Note: "`UNIQUE(date, store_id)`",
								Columns: []spec.SchemaColumn{
									{Name: "id", Type: "SERIAL", PK: true},
									{Name: "store_id", Type: "INT", FK: "stores.id", Note: "CASCADE"},
								},
							},
							{
								Name: "stores",
								Role: spec.SchemaTableRoleLookup,
								Columns: []spec.SchemaColumn{
									{Name: "id", Type: "SERIAL", PK: true},
									{Name: "name", Type: "VARCHAR(50)"},
								},
							},
						},
						Note: "Every table carries `created_at` via trigger.",
					},
				},
			},
		},
	}

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Parse(schema) mismatch (-want +got):\n%s", diff)
	}
}

func TestParseSchemaBlockErrors(t *testing.T) {
	src := strings.Join([]string{
		"## Errors",
		"",
		"```schema",
		"tables:",
		"  - name: purchases",
		"    core: true",
		"    columns:",
		"      - name: id",
		"        type: SERIAL",
		"```",
		"",
		"```schema",
		"tables:",
		"  - name: purchases",
		"    role: fact",
		"    columns:",
		"      - name: store_id",
		"        type: INT",
		"        fk: stores",
		"```",
		"",
		"- nested list item",
		"",
		"  ```schema",
		"  tables:",
		"    - name: users",
		"      columns:",
		"        - name: id",
		"          type: UUID",
		"  ```",
	}, "\n")

	_, gotErrs := Parse([]byte(src))

	wantErrs := spec.ValidationErrors{
		{
			BlockIndex: 1,
			BlockType:  "schema",
			Line:       6,
			Message:    "field core not found in type spec.SchemaTable",
			Hint:       "allowed schema fields: title, tables, note (table fields: name, role, note, columns; column fields: name, type, pk, fk, note)",
		},
		{
			BlockIndex: 2,
			BlockType:  "schema",
			Line:       12,
			Message:    `table #1 (purchases): invalid role "fact"`,
			Hint:       "allowed: domain, join, lookup, auth, log, queue",
		},
		{
			BlockIndex: 2,
			BlockType:  "schema",
			Line:       12,
			Message:    `table #1 (purchases): column #1 (store_id): unknown fk target table "stores"`,
			Hint:       "defined tables: purchases",
		},
		{
			BlockType: "schema",
			Line:      24,
			Message:   "typed schema block cannot be nested inside a list",
			Hint:      "move the schema fence to top level, unindented outside the list",
		},
	}

	if diff := cmp.Diff(wantErrs, gotErrs); diff != "" {
		t.Errorf("Parse(schema errors) mismatch (-want +got):\n%s", diff)
	}
}

func TestParseTransformBlock(t *testing.T) {
	src := strings.Join([]string{
		"## Receipt Pipeline",
		"",
		"```transform",
		"title: Receipt Transformation",
		"stages:",
		"  - title: Inbound Email",
		"    badge: .eml",
		"    rows:",
		"      - label: \"2 × Tofu\"",
		"        value: \"£5.00\"",
		"        note: \"Clubcard Save `£0.80`\"",
		"      - label: \"1 × Oat Milk\"",
		"        value: Unavailable",
		"        pruned: true",
		"  - title: Validated Payload",
		"    badge: JSON",
		"    lang: json",
		"    code: |",
		"      {\"unit_price\": \"2.90\"}",
		"  - title: Persistence",
		"    badge: Go",
		"    snippet:",
		"      file: internal/invoice.go",
		"      lines: 10-20",
		"      highlight: [14]",
		"    note: Inserts into `ownership`.",
		"note: Based on `tests/unit/test_receipt_data.py`.",
		"```",
	}, "\n")

	got, valErrs := Parse([]byte(src))
	if len(valErrs) > 0 {
		t.Fatalf("Parse() unexpected validation errors: %v", valErrs)
	}

	want := spec.Document{
		Chapters: []spec.Chapter{
			{
				Number: 1,
				ID:     "receipt-pipeline",
				Title:  "Receipt Pipeline",
				Nodes: []spec.Node{
					&spec.TransformBlock{
						BlockIndex: 1,
						SourceLine: 3,
						Title:      "Receipt Transformation",
						Stages: []spec.TransformStage{
							{
								Title: "Inbound Email",
								Badge: ".eml",
								Rows: []spec.TransformRow{
									{Label: "2 × Tofu", Value: "£5.00", Note: "Clubcard Save `£0.80`"},
									{Label: "1 × Oat Milk", Value: "Unavailable", Pruned: true},
								},
							},
							{
								Title: "Validated Payload",
								Badge: "JSON",
								Lang:  "json",
								Code:  "{\"unit_price\": \"2.90\"}\n",
							},
							{
								Title: "Persistence",
								Badge: "Go",
								Snippet: &spec.SnippetRef{
									File:      "internal/invoice.go",
									Lines:     "10-20",
									Highlight: []int{14},
									StartLine: 10,
									EndLine:   20,
								},
								Note: "Inserts into `ownership`.",
							},
						},
						Note: "Based on `tests/unit/test_receipt_data.py`.",
					},
				},
			},
		},
	}

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Parse(transform) mismatch (-want +got):\n%s", diff)
	}
}

func TestParseTransformBlockErrors(t *testing.T) {
	src := strings.Join([]string{
		"## Errors",
		"",
		"```transform",
		"caption: old field name",
		"stages:",
		"  - title: A",
		"    rows:",
		"      - label: x",
		"  - title: B",
		"    code: y",
		"```",
		"",
		"```transform",
		"stages:",
		"  - title: Stage One",
		"    snippet:",
		"      file: a.go",
		"      lines: 1-3",
		"      startline: 1",
		"  - title: Stage Two",
		"    rows:",
		"      - label: ok",
		"```",
		"",
		"```transform",
		"stages:",
		"  - title: Only One",
		"    rows:",
		"      - label: \"\"",
		"```",
		"",
		"- nested list item",
		"",
		"  ```transform",
		"  stages:",
		"    - title: A",
		"      code: x",
		"    - title: B",
		"      code: y",
		"  ```",
	}, "\n")

	_, gotErrs := Parse([]byte(src))

	wantErrs := spec.ValidationErrors{
		{
			BlockIndex: 1,
			BlockType:  "transform",
			Line:       4,
			Message:    "field caption not found in type spec.TransformBlock",
			Hint:       "allowed transform fields: title, stages, note (stage fields: title, badge, rows, code, lang, snippet, note; row fields: label, value, note, pruned; snippet fields: file, lines, highlight)",
		},
		{
			BlockIndex: 2,
			BlockType:  "transform",
			Line:       19,
			Message:    "field startline not found in type spec.SnippetRef",
			Hint:       "allowed transform fields: title, stages, note (stage fields: title, badge, rows, code, lang, snippet, note; row fields: label, value, note, pruned; snippet fields: file, lines, highlight)",
		},
		{
			BlockIndex: 3,
			BlockType:  "transform",
			Line:       25,
			Message:    "transform requires between 2 and 6 stages (got 1)",
			Hint:       "provide between 2 and 6 stages",
		},
		{
			BlockIndex: 3,
			BlockType:  "transform",
			Line:       25,
			Message:    "stage #1 (Only One): row #1: label is required",
			Hint:       "add a label to row #1",
		},
		{
			BlockType: "transform",
			Line:      34,
			Message:   "typed transform block cannot be nested inside a list",
			Hint:      "move the transform fence to top level, unindented outside the list",
		},
	}

	if diff := cmp.Diff(wantErrs, gotErrs); diff != "" {
		t.Errorf("Parse(transform errors) mismatch (-want +got):\n%s", diff)
	}
}

func TestParseScenarioBlock(t *testing.T) {
	src := strings.Join([]string{
		"## Interactive Trace",
		"",
		"```scenario",
		"title: Token Bucket Lifecycle",
		"numbered: true",
		"gauge:",
		"  label: Bucket",
		"  min: -3",
		"  max: 5",
		"  unit: tokens",
		"columns:",
		"  - {label: Item}",
		"  - {label: Owner, kind: chip}",
		"  - {label: Paid, kind: mono}",
		"scenarios:",
		"  - label: Full",
		"    badge: Initialized",
		"    tone: positive",
		"    title: Starts at full burst",
		"    gauge: {value: 5, note: burst}",
		"    readouts:",
		"      - {label: tokens, value: \"+5.0\", tone: positive}",
		"    body: Starts at `burst`.",
		"    lang: go",
		"    code: lim := New(2, 5)",
		"  - label: Debt",
		"    active: true",
		"    badge: Debt (-2.0)",
		"    tone: danger",
		"    gauge: {value: -2, tone: danger}",
		"    chart:",
		"      type: donut",
		"      unit: £",
		"      items:",
		"        - {label: Alex, value: 7.5}",
		"        - {label: Maya, value: 10}",
		"    table:",
		"      title: Ledger",
		"      rows:",
		"        - [Tofu, Maya, \"£5.00\"]",
		"    snippet:",
		"      file: internal/limiter.go",
		"      lines: 10-20",
		"      highlight: [14]",
		"note: Derived from `limiter_test.go`.",
		"```",
	}, "\n")

	got, valErrs := Parse([]byte(src))
	if len(valErrs) > 0 {
		t.Fatalf("Parse() unexpected validation errors: %v", valErrs)
	}

	minVal := -3.0
	maxVal := 5.0
	v1 := 5.0
	v2 := -2.0
	c1 := 7.5
	c2 := 10.0

	want := spec.Document{
		Chapters: []spec.Chapter{
			{
				Number: 1,
				ID:     "interactive-trace",
				Title:  "Interactive Trace",
				Nodes: []spec.Node{
					&spec.ScenarioBlock{
						BlockIndex: 1,
						SourceLine: 3,
						Title:      "Token Bucket Lifecycle",
						Numbered:   true,
						Gauge: &spec.ScenarioGaugeSpec{
							Label: "Bucket",
							Min:   &minVal,
							Max:   &maxVal,
							Unit:  "tokens",
						},
						Columns: []spec.ScenarioColumn{
							{Label: "Item"},
							{Label: "Owner", Kind: spec.ScenarioColumnKindChip},
							{Label: "Paid", Kind: spec.ScenarioColumnKindMono},
						},
						Scenarios: []spec.ScenarioItem{
							{
								Label: "Full",
								Badge: "Initialized",
								Tone:  spec.MetricTonePositive,
								Title: "Starts at full burst",
								Gauge: &spec.ScenarioGauge{Value: &v1, Note: "burst"},
								Readouts: []spec.ScenarioReadout{
									{Label: "tokens", Value: "+5.0", Tone: spec.MetricTonePositive},
								},
								Body: "Starts at `burst`.",
								Lang: "go",
								Code: "lim := New(2, 5)",
							},
							{
								Label:  "Debt",
								Active: true,
								Badge:  "Debt (-2.0)",
								Tone:   spec.MetricToneDanger,
								Gauge:  &spec.ScenarioGauge{Value: &v2, Tone: spec.MetricToneDanger},
								Chart: &spec.ScenarioChart{
									Type: spec.ChartTypeDonut,
									Unit: "£",
									Items: []spec.ChartItem{
										{Label: "Alex", Value: &c1},
										{Label: "Maya", Value: &c2},
									},
								},
								Table: &spec.ScenarioTable{
									Title: "Ledger",
									Rows:  [][]string{{"Tofu", "Maya", "£5.00"}},
								},
								Snippet: &spec.SnippetRef{
									File:      "internal/limiter.go",
									Lines:     "10-20",
									Highlight: []int{14},
									StartLine: 10,
									EndLine:   20,
								},
							},
						},
						Note: "Derived from `limiter_test.go`.",
					},
				},
			},
		},
	}

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Parse(scenario) mismatch (-want +got):\n%s", diff)
	}
}

func TestParseScenarioBlockErrors(t *testing.T) {
	src := strings.Join([]string{
		"## Errors",
		"",
		"```scenario",
		"tabs: wrong field",
		"scenarios:",
		"  - {label: A, body: one}",
		"  - {label: B, body: two}",
		"```",
		"",
		"```scenario",
		"scenarios:",
		"  - label: Only One",
		"```",
		"",
		"- nested list item",
		"",
		"  ```scenario",
		"  scenarios:",
		"    - {label: A, body: one}",
		"    - {label: B, body: two}",
		"  ```",
	}, "\n")

	_, gotErrs := Parse([]byte(src))

	wantErrs := spec.ValidationErrors{
		{
			BlockIndex: 1,
			BlockType:  "scenario",
			Line:       4,
			Message:    "field tabs not found in type spec.ScenarioBlock",
			Hint:       "allowed scenario fields: title, numbered, gauge, columns, scenarios, note (scenario fields: label, active, badge, tone, title, gauge, readouts, body, chart, table, code, lang, snippet)",
		},
		{
			BlockIndex: 2,
			BlockType:  "scenario",
			Line:       10,
			Message:    "scenario requires between 2 and 6 scenarios (got 1)",
			Hint:       "provide between 2 and 6 scenarios",
		},
		{
			BlockIndex: 2,
			BlockType:  "scenario",
			Line:       10,
			Message:    "scenario #1 (Only One): must include at least one content view",
			Hint:       "add at least one of body, gauge, readouts, chart, table, code, or snippet",
		},
		{
			BlockType: "scenario",
			Line:      17,
			Message:   "typed scenario block cannot be nested inside a list",
			Hint:      "move the scenario fence to top level, unindented outside the list",
		},
	}

	if diff := cmp.Diff(wantErrs, gotErrs); diff != "" {
		t.Errorf("Parse(scenario errors) mismatch (-want +got):\n%s", diff)
	}
}

func TestParseSeriesChartBlocks(t *testing.T) {
	src := strings.Join([]string{
		"## Charts",
		"",
		"```chart",
		"type: line",
		"title: Backoff",
		"unit: s",
		"x_label: Attempt",
		"y_label: Delay",
		"x: [\"1\", \"2\", \"3\"]",
		"series:",
		"  - {label: Base, values: [1, 2, 4]}",
		"  - {label: Jitter, values: [1.2, 2.5, 5.0]}",
		"```",
		"",
		"```chart",
		"type: grouped-bar",
		"title: Tokens",
		"x: [small, med]",
		"series:",
		"  - {label: Baseline, values: [4000, 5000]}",
		"  - {label: Braid, values: [900, 1200]}",
		"```",
		"",
		"```chart",
		"type: line",
		"x: [\"a\", \"b\"]",
		"series:",
		"  - {label: NullPoint, values: [1, null]}",
		"```",
	}, "\n")

	gotDoc, gotErrs := Parse([]byte(src))

	wantErrs := spec.ValidationErrors{{
		BlockIndex: 3,
		BlockType:  "chart",
		Line:       28,
		Message:    "null list item is not allowed",
		Hint:       "remove empty list entries (such as a bare '-' or 'null')",
	}}
	if diff := cmp.Diff(wantErrs, gotErrs); diff != "" {
		t.Errorf("Parse(series chart) errors mismatch (-want +got):\n%s", diff)
	}

	if len(gotDoc.Chapters) != 1 || len(gotDoc.Chapters[0].Nodes) != 2 {
		t.Fatalf("got %d chapters / %d valid nodes, want 1 / 2", len(gotDoc.Chapters), len(gotDoc.Chapters[0].Nodes))
	}

	wantLine := &spec.ChartBlock{
		BlockIndex: 1,
		SourceLine: 3,
		Type:       spec.ChartTypeLine,
		Title:      "Backoff",
		Unit:       "s",
		XLabel:     "Attempt",
		YLabel:     "Delay",
		X:          []string{"1", "2", "3"},
		Series: []spec.ChartSeries{
			{Label: "Base", Values: []*float64{new(1.0), new(2.0), new(4.0)}},
			{Label: "Jitter", Values: []*float64{new(1.2), new(2.5), new(5.0)}},
		},
	}
	if diff := cmp.Diff(wantLine, gotDoc.Chapters[0].Nodes[0]); diff != "" {
		t.Errorf("parsed line chart mismatch (-want +got):\n%s", diff)
	}

	wantGrouped := &spec.ChartBlock{
		BlockIndex: 2,
		SourceLine: 15,
		Type:       spec.ChartTypeGroupedBar,
		Title:      "Tokens",
		X:          []string{"small", "med"},
		Series: []spec.ChartSeries{
			{Label: "Baseline", Values: []*float64{new(4000.0), new(5000.0)}},
			{Label: "Braid", Values: []*float64{new(900.0), new(1200.0)}},
		},
	}
	if diff := cmp.Diff(wantGrouped, gotDoc.Chapters[0].Nodes[1]); diff != "" {
		t.Errorf("parsed grouped-bar chart mismatch (-want +got):\n%s", diff)
	}
}
