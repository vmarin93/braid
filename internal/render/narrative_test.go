package render

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/vmarin93/braid/internal/spec"
)

func TestRenderCards(t *testing.T) {
	t.Parallel()

	block := &spec.CardsBlock{
		Title: "Core Types & Functions",
		Items: []spec.CardItem{
			{
				Title:   "LineItem",
				File:    "testdata/sample-src/invoice.go:12-17",
				Summary: "Single billable SKU with `TaxRateBP` in **basis points** (`1900` = 19.00%).",
				Tags:    []string{"input", "money"},
				Quirk:   "Uses `1/10000` units, *not* percentages; wraps `Result<T>` safely.",
			},
			{
				Title:   "Invoice",
				Summary: "Immutable output holding totals in ~~dollars~~ cents.",
			},
		},
	}

	gotHTML, err := RenderCards(block)
	if err != nil {
		t.Fatalf("RenderCards() unexpected error: %v", err)
	}

	out := string(gotHTML)
	assertNoScriptOrZgotmplZ(t, out)

	for _, want := range []string{
		`<figure class="braid-cards" role="group" aria-label="Core Types &amp; Functions">`,
		`<figcaption class="braid-cards-title">Core Types &amp; Functions</figcaption>`,
		`<ul class="braid-cards-grid" role="list">`,
		`<span class="braid-card-title">LineItem</span><code class="braid-file-pill">testdata/sample-src/invoice.go:12-17</code>`,
		`<p class="braid-card-summary">Single billable SKU with <code>TaxRateBP</code> in <strong>basis points</strong> (<code>1900</code> = 19.00%).</p>`,
		`<p class="braid-card-quirk"><span class="braid-card-quirk-label">Quirk</span> Uses <code>1/10000</code> units, <em>not</em> percentages; wraps <code>Result&lt;T&gt;</code> safely.</p>`,
		`<ul class="braid-card-tags" role="list"><li class="braid-tag">input</li><li class="braid-tag">money</li></ul>`,
		`<p class="braid-card-summary">Immutable output holding totals in <del>dollars</del> cents.</p>`,
		`</figure>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("cards HTML missing %q\nfull output:\n%s", want, out)
		}
	}

	if got := strings.Count(out, `class="braid-file-pill"`); got != 1 {
		t.Errorf("file pill count = %d, want 1\noutput:\n%s", got, out)
	}
	if got := strings.Count(out, `class="braid-card-quirk"`); got != 1 {
		t.Errorf("quirk count = %d, want 1\noutput:\n%s", got, out)
	}
	if got := strings.Count(out, `class="braid-card-tags"`); got != 1 {
		t.Errorf("tag list count = %d, want 1\noutput:\n%s", got, out)
	}
}

func TestRenderCardsInlineConstraintsAndUntitled(t *testing.T) {
	t.Parallel()

	block := &spec.CardsBlock{
		Items: []spec.CardItem{
			{
				Title:   "Generic Cache",
				Summary: "# Not a heading\n\nSecond sentence with Option<T> and [docs](https://example.com).",
				Quirk:   "- Not a list item",
			},
		},
	}

	gotHTML, err := RenderCards(block)
	if err != nil {
		t.Fatalf("RenderCards() unexpected error: %v", err)
	}

	out := string(gotHTML)
	assertNoScriptOrZgotmplZ(t, out)

	if strings.Contains(out, `<figcaption`) {
		t.Errorf("untitled cards should omit <figcaption>\noutput:\n%s", out)
	}
	for _, forbidden := range []string{"<h1", "<ul class=\"\"", "<li>Not a list", "<p class=\"braid-card-summary\"><p>", "raw HTML omitted"} {
		if strings.Contains(out, forbidden) {
			t.Errorf("inline card field emitted forbidden markup %q\noutput:\n%s", forbidden, out)
		}
	}

	for _, want := range []string{
		`<figure class="braid-cards" role="group" aria-label="Concept cards">`,
		`<p class="braid-card-summary"># Not a heading Second sentence with Option&lt;T&gt; and <a href="https://example.com">docs</a>.</p>`,
		`<p class="braid-card-quirk"><span class="braid-card-quirk-label">Quirk</span> - Not a list item</p>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("cards HTML missing %q\nfull output:\n%s", want, out)
		}
	}
}

func TestRenderSteps(t *testing.T) {
	t.Parallel()

	items := make([]spec.StepItem, 0, 10)
	items = append(items,
		spec.StepItem{
			Title:  "Check idempotency cache",
			File:   "testdata/sample-src/invoice.go:41-43",
			Detail: "Look up `key` in `c.seen`; return cached `*Invoice` on **retry**.",
		},
		spec.StepItem{
			Title:  "Validate items",
			Detail: "Reject empty slices with `ErrEmptyItems`.",
		},
	)
	for len(items) < 10 {
		items = append(items, spec.StepItem{
			Title:  "Step",
			Detail: "Continue pipeline.",
		})
	}

	gotHTML, err := RenderSteps(&spec.StepsBlock{
		Title: "Request Lifecycle",
		Items: items,
	})
	if err != nil {
		t.Fatalf("RenderSteps() unexpected error: %v", err)
	}

	out := string(gotHTML)
	assertNoScriptOrZgotmplZ(t, out)

	for _, want := range []string{
		`<figure class="braid-steps" role="group" aria-label="Request Lifecycle">`,
		`<figcaption class="braid-steps-title">Request Lifecycle</figcaption>`,
		`<ol class="braid-steps-list" role="list">`,
		`<span class="braid-step-num" aria-hidden="true">01</span>`,
		`<span class="braid-step-title">Check idempotency cache</span><code class="braid-file-pill">testdata/sample-src/invoice.go:41-43</code>`,
		`<p class="braid-step-detail">Look up <code>key</code> in <code>c.seen</code>; return cached <code>*Invoice</code> on <strong>retry</strong>.</p>`,
		`<span class="braid-step-num" aria-hidden="true">02</span>`,
		`<span class="braid-step-num" aria-hidden="true">10</span>`,
		`</ol></figure>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("steps HTML missing %q\nfull output:\n%s", want, out)
		}
	}

	if got := strings.Count(out, `class="braid-file-pill"`); got != 1 {
		t.Errorf("file pill count = %d, want 1\noutput:\n%s", got, out)
	}
}

func TestRenderStepsUntitled(t *testing.T) {
	t.Parallel()

	gotHTML, err := RenderSteps(&spec.StepsBlock{
		Items: []spec.StepItem{{Title: "Start", Detail: "Boot service."}},
	})
	if err != nil {
		t.Fatalf("RenderSteps() unexpected error: %v", err)
	}

	out := string(gotHTML)
	assertNoScriptOrZgotmplZ(t, out)

	if strings.Contains(out, `<figcaption`) {
		t.Errorf("untitled steps should omit <figcaption>\noutput:\n%s", out)
	}
	if !strings.Contains(out, `<figure class="braid-steps" role="group" aria-label="Execution steps">`) {
		t.Errorf("untitled steps missing fallback aria-label\noutput:\n%s", out)
	}
}

func TestRenderCalloutSeveritiesAndMarkdownBody(t *testing.T) {
	t.Parallel()

	tests := []struct {
		severity  spec.CalloutSeverity
		wantBadge string
	}{
		{severity: spec.CalloutSeverityInfo, wantBadge: "Info"},
		{severity: spec.CalloutSeverityTip, wantBadge: "Tip"},
		{severity: spec.CalloutSeverityWarning, wantBadge: "Warning"},
		{severity: spec.CalloutSeverityDanger, wantBadge: "Danger"},
	}

	for _, tc := range tests {
		t.Run(string(tc.severity), func(t *testing.T) {
			t.Parallel()

			gotHTML, err := RenderCallout(&spec.CalloutBlock{
				Severity: tc.severity,
				Title:    "Concurrency Note",
				Body:     "Wrap `c.seen` with a `sync.RWMutex`.\n\n- Prevents map data races\n- Keeps **reads** concurrent",
			})
			if err != nil {
				t.Fatalf("RenderCallout(%q) unexpected error: %v", tc.severity, err)
			}

			out := string(gotHTML)
			assertNoScriptOrZgotmplZ(t, out)

			for _, want := range []string{
				`<div class="braid-callout braid-callout-` + string(tc.severity) + `" role="note" data-severity="` + string(tc.severity) + `" aria-label="` + tc.wantBadge + `: Concurrency Note">`,
				`<span class="braid-callout-badge">` + tc.wantBadge + `</span>`,
				`<span class="braid-callout-title">Concurrency Note</span>`,
				`<div class="braid-prose braid-callout-body"><p>Wrap <code>c.seen</code> with a <code>sync.RWMutex</code>.</p>`,
				`<ul>`,
				`<li>Prevents map data races</li>`,
				`<li>Keeps <strong>reads</strong> concurrent</li>`,
			} {
				if !strings.Contains(out, want) {
					t.Errorf("callout %q HTML missing %q\nfull output:\n%s", tc.severity, want, out)
				}
			}
		})
	}
}

func TestRenderMarkdownProseTableAndCode(t *testing.T) {
	t.Parallel()

	src := strings.Join([]string{
		"### Example Breakdown ($100.00 gross)",
		"",
		"Discount is applied **before** `VAT` (~~legacy~~).",
		"",
		"| Field | Formula | Result (cents) |",
		"| :--- | :--- | ---: |",
		"| Gross subtotal | `1 * 10000` | `10000` |",
		"| **Final total** | `10000 - 1000 + 1710` | **`10710`** |",
		"",
		"```go",
		"package main",
		"",
		"func main() {}",
		"```",
		"",
		"```go",
		"```",
		"",
		"    indented fallback block",
	}, "\n")

	gotHTML, err := RenderMarkdown(&spec.MarkdownBlock{Source: src})
	if err != nil {
		t.Fatalf("RenderMarkdown() unexpected error: %v", err)
	}

	out := string(gotHTML)
	assertNoScriptOrZgotmplZ(t, out)

	for _, want := range []string{
		`<div class="braid-prose">`,
		`<h3>Example Breakdown ($100.00 gross)</h3>`,
		`<p>Discount is applied <strong>before</strong> <code>VAT</code> (<del>legacy</del>).</p>`,
		`<div class="braid-table-wrap" role="region" aria-label="Data table" tabindex="0"><table>`,
		`<th scope="col" style="text-align:left">Field</th>`,
		`<th scope="col" style="text-align:right">Result (cents)</th>`,
		`<td style="text-align:left"><code>1 * 10000</code></td>`,
		`</table>` + "\n" + `</div>`,
		`<pre class="chroma" role="region" aria-label="Go code block" tabindex="0"><code>`,
		`<span class="k">package</span>`,
		`<pre class="chroma" role="region" aria-label="Go code block" tabindex="0"><code></code></pre>`,
		`<pre class="chroma" role="region" aria-label="Code block" tabindex="0"><code>`,
		`indented fallback block`,
		`</div>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("markdown HTML missing %q\nfull output:\n%s", want, out)
		}
	}

	// Prose code blocks are pseudocode/CLI examples, not repo slices, so they omit line numbers.
	for _, forbidden := range []string{`class="ln"`, `class="lnt"`} {
		if strings.Contains(out, forbidden) {
			t.Errorf("prose code block unexpectedly rendered line numbers (%q)\noutput:\n%s", forbidden, out)
		}
	}
}

func TestRenderMarkdownEmptySource(t *testing.T) {
	t.Parallel()

	gotHTML, err := RenderMarkdown(&spec.MarkdownBlock{Source: "   \n\t\n  "})
	if err != nil {
		t.Fatalf("RenderMarkdown() unexpected error: %v", err)
	}
	if diff := cmp.Diff("", string(gotHTML)); diff != "" {
		t.Errorf("RenderMarkdown(whitespace) mismatch (-want +got):\n%s", diff)
	}
}

func TestRenderNarrativeEscapesUntrustedAndBlocksJS(t *testing.T) {
	t.Parallel()

	t.Run("cards XSS and dangerous links", func(t *testing.T) {
		t.Parallel()

		gotHTML, err := RenderCards(&spec.CardsBlock{
			Title: `<script>alert("t")</script>`,
			Items: []spec.CardItem{
				{
					Title:   `<img src=x onerror=alert(1)>`,
					File:    `a.go" onclick="evil()`,
					Summary: `<script>alert(1)</script> [click](javascript:alert(2))`,
					Quirk:   `<svg onload=evil()> [bad](data:text/html,<script>x</script>)`,
					Tags:    []string{`<b>tag</b>`},
				},
			},
		})
		if err != nil {
			t.Fatalf("RenderCards() unexpected error: %v", err)
		}

		out := string(gotHTML)
		if strings.Contains(out, "ZgotmplZ") {
			t.Errorf("cards HTML contains ZgotmplZ\noutput:\n%s", out)
		}
		for _, forbidden := range []string{"<script", "<img", "<svg", "<b>", "javascript:", "data:text/html"} {
			if strings.Contains(strings.ToLower(out), forbidden) {
				t.Errorf("cards HTML contains forbidden %q\noutput:\n%s", forbidden, out)
			}
		}
		for _, want := range []string{
			`&lt;script&gt;alert(&#34;t&#34;)&lt;/script&gt;`,
			`&lt;img src=x onerror=alert(1)&gt;`,
			`a.go&#34; onclick=&#34;evil()`,
			`&lt;script&gt;alert(1)&lt;/script&gt; <a href="">click</a>`,
			`&lt;svg onload=evil()&gt; <a href="">bad</a>`,
			`&lt;b&gt;tag&lt;/b&gt;`,
		} {
			if !strings.Contains(out, want) {
				t.Errorf("cards escaped HTML missing %q\noutput:\n%s", want, out)
			}
		}
	})

	t.Run("steps XSS and dangerous links", func(t *testing.T) {
		t.Parallel()

		gotHTML, err := RenderSteps(&spec.StepsBlock{
			Title: `<script>alert(1)</script>`,
			Items: []spec.StepItem{
				{
					Title:  `<b>Step</b>`,
					File:   `<img src=x onerror=alert(1)>`,
					Detail: `<script>evil()</script> [run](javascript:alert(1))`,
				},
			},
		})
		if err != nil {
			t.Fatalf("RenderSteps() unexpected error: %v", err)
		}

		out := string(gotHTML)
		if strings.Contains(out, "ZgotmplZ") {
			t.Errorf("steps HTML contains ZgotmplZ\noutput:\n%s", out)
		}
		for _, forbidden := range []string{"<script", "<img", "<b>", "javascript:"} {
			if strings.Contains(strings.ToLower(out), forbidden) {
				t.Errorf("steps HTML contains forbidden %q\noutput:\n%s", forbidden, out)
			}
		}
		for _, want := range []string{
			`&lt;script&gt;alert(1)&lt;/script&gt;`,
			`&lt;b&gt;Step&lt;/b&gt;`,
			`&lt;img src=x onerror=alert(1)&gt;`,
			`&lt;script&gt;evil()&lt;/script&gt; <a href="">run</a>`,
		} {
			if !strings.Contains(out, want) {
				t.Errorf("steps escaped HTML missing %q\noutput:\n%s", want, out)
			}
		}
	})

	t.Run("callout XSS and raw HTML omitted", func(t *testing.T) {
		t.Parallel()

		gotHTML, err := RenderCallout(&spec.CalloutBlock{
			Severity: spec.CalloutSeverityDanger,
			Title:    `<script>alert(1)</script>`,
			Body:     "<script>alert(2)</script>\n\n<img src=x onerror=alert(3)>\n\n[bad](javascript:alert(4))",
		})
		if err != nil {
			t.Fatalf("RenderCallout() unexpected error: %v", err)
		}

		out := string(gotHTML)
		assertNoScriptOrZgotmplZ(t, out)
		for _, unescaped := range []string{"<script", "<img"} {
			if strings.Contains(strings.ToLower(out), unescaped) {
				t.Errorf("callout HTML contains unescaped tag %q\noutput:\n%s", unescaped, out)
			}
		}
	})

	t.Run("markdown raw HTML, dangerous links, and adversarial fence info", func(t *testing.T) {
		t.Parallel()

		src := strings.Join([]string{
			`<script>alert(1)</script>`,
			``,
			`<div onclick="evil()">hi</div>`,
			``,
			`[link](javascript:alert(1))`,
			``,
			"```go\"onclick=\"evil()",
			`<script>alert("code")</script>`,
			"```",
		}, "\n")

		gotHTML, err := RenderMarkdown(&spec.MarkdownBlock{Source: src})
		if err != nil {
			t.Fatalf("RenderMarkdown() unexpected error: %v", err)
		}

		out := string(gotHTML)
		assertNoScriptOrZgotmplZ(t, out)
		if !strings.Contains(out, `aria-label="Code block"`) {
			t.Errorf("adversarial fence info should fall back to generic Code block aria-label\noutput:\n%s", out)
		}
		if !strings.Contains(out, `&lt;script&gt;`) {
			t.Errorf("code block should escape literal <script> content\noutput:\n%s", out)
		}
	})
}

func TestRenderNarrativeErrors(t *testing.T) {
	t.Parallel()

	t.Run("nil cards", func(t *testing.T) {
		t.Parallel()
		if _, err := RenderCards(nil); err == nil || !strings.Contains(err.Error(), "block is nil") {
			t.Errorf("RenderCards(nil) err = %v, want block is nil", err)
		}
	})

	t.Run("nil steps", func(t *testing.T) {
		t.Parallel()
		if _, err := RenderSteps(nil); err == nil || !strings.Contains(err.Error(), "block is nil") {
			t.Errorf("RenderSteps(nil) err = %v, want block is nil", err)
		}
	})

	t.Run("nil markdown", func(t *testing.T) {
		t.Parallel()
		if _, err := RenderMarkdown(nil); err == nil || !strings.Contains(err.Error(), "block is nil") {
			t.Errorf("RenderMarkdown(nil) err = %v, want block is nil", err)
		}
	})

	t.Run("callout nil and invalid severity", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name    string
			block   *spec.CalloutBlock
			wantErr string
		}{
			{
				name:    "nil block",
				block:   nil,
				wantErr: "block is nil",
			},
			{
				name:    "empty severity",
				block:   &spec.CalloutBlock{Severity: "", Title: "T", Body: "B"},
				wantErr: "unsupported callout severity",
			},
			{
				name:    "unknown severity",
				block:   &spec.CalloutBlock{Severity: spec.CalloutSeverity("warn"), Title: "T", Body: "B"},
				wantErr: "unsupported callout severity",
			},
			{
				name:    "class injection severity",
				block:   &spec.CalloutBlock{Severity: spec.CalloutSeverity("info braid-hidden"), Title: "T", Body: "B"},
				wantErr: "unsupported callout severity",
			},
		} {
			if _, err := RenderCallout(tc.block); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("RenderCallout(%s) err = %v, want substring %q", tc.name, err, tc.wantErr)
			}
		}
	})
}

func TestRenderNarrativeAdversarialRegressions(t *testing.T) {
	t.Parallel()

	t.Run("inline markdown preserves 4-space and tab indented lines after blank lines", func(t *testing.T) {
		t.Parallel()

		gotCards, err := RenderCards(&spec.CardsBlock{
			Items: []spec.CardItem{{
				Title:   "Invoice",
				Summary: "Calculates totals:\n\n    net = gross - discount\n\nThen applies `VAT`.",
				Quirk:   "First line.\n\n\tSecond indented line.\n\nThird line.",
				Tags:    []string{"  ", "\t"},
			}},
		})
		if err != nil {
			t.Fatalf("RenderCards() unexpected error: %v", err)
		}
		out := string(gotCards)
		assertNoScriptOrZgotmplZ(t, out)
		for _, want := range []string{
			`<p class="braid-card-summary">Calculates totals: net = gross - discount Then applies <code>VAT</code>.</p>`,
			`<p class="braid-card-quirk"><span class="braid-card-quirk-label">Quirk</span> First line. Second indented line. Third line.</p>`,
		} {
			if !strings.Contains(out, want) {
				t.Errorf("cards indented inline prose missing %q\noutput:\n%s", want, out)
			}
		}
		if strings.Contains(out, `class="braid-card-tags"`) {
			t.Errorf("whitespace-only tags should omit tag list\noutput:\n%s", out)
		}

		gotSteps, err := RenderSteps(&spec.StepsBlock{
			Items: []spec.StepItem{{
				Title:  "Compute",
				Detail: "Step start:\n\n    indented formula\n\nDone.",
			}},
		})
		if err != nil {
			t.Fatalf("RenderSteps() unexpected error: %v", err)
		}
		if !strings.Contains(string(gotSteps), `<p class="braid-step-detail">Step start: indented formula Done.</p>`) {
			t.Errorf("steps indented inline detail truncated\noutput:\n%s", gotSteps)
		}
	})

	t.Run("leading line-1 indentation preserved in markdown and callout", func(t *testing.T) {
		t.Parallel()

		gotCode, err := RenderMarkdown(&spec.MarkdownBlock{
			Source: "    indented line 1\n    indented line 2",
		})
		if err != nil {
			t.Fatalf("RenderMarkdown() unexpected error: %v", err)
		}
		outCode := string(gotCode)
		assertNoScriptOrZgotmplZ(t, outCode)
		if !strings.Contains(outCode, `<pre class="chroma" role="region" aria-label="Code block" tabindex="0"><code>`) {
			t.Errorf("leading indented code block was not rendered as code block\noutput:\n%s", outCode)
		}

		gotCallout, err := RenderCallout(&spec.CalloutBlock{
			Severity: spec.CalloutSeverityInfo,
			Body:     "  - first\n  - second",
		})
		if err != nil {
			t.Fatalf("RenderCallout() unexpected error: %v", err)
		}
		outCallout := string(gotCallout)
		assertNoScriptOrZgotmplZ(t, outCallout)
		if !strings.Contains(outCallout, `aria-label="Info"`) || strings.Contains(outCallout, `braid-callout-title`) {
			t.Errorf("untitled callout header mismatch\noutput:\n%s", outCallout)
		}
		if !strings.Contains(outCallout, "<ul>\n<li>first</li>\n<li>second</li>\n</ul>") {
			t.Errorf("indented sibling list in callout corrupted into nested list\noutput:\n%s", outCallout)
		}
	})

	t.Run("inline markdown suppresses img tags while keeping escaped alt text", func(t *testing.T) {
		t.Parallel()

		gotHTML, err := RenderCards(&spec.CardsBlock{
			Items: []spec.CardItem{{
				Title:   "Card",
				Summary: "![banner](https://evil.example/pixel.png) and ![](https://evil.example/track.gif)",
				Quirk:   "![bad `code`](javascript:alert(1))",
			}},
		})
		if err != nil {
			t.Fatalf("RenderCards() unexpected error: %v", err)
		}

		out := string(gotHTML)
		assertNoScriptOrZgotmplZ(t, out)
		for _, forbidden := range []string{"<img", "evil.example", "pixel.png", "track.gif"} {
			if strings.Contains(strings.ToLower(out), forbidden) {
				t.Errorf("inline markdown leaked %q\noutput:\n%s", forbidden, out)
			}
		}
		for _, want := range []string{
			`<p class="braid-card-summary">banner and</p>`,
			`<p class="braid-card-quirk"><span class="braid-card-quirk-label">Quirk</span> bad <code>code</code></p>`,
		} {
			if !strings.Contains(out, want) {
				t.Errorf("inline image alt text missing %q\noutput:\n%s", want, out)
			}
		}
	})

	t.Run("prose and callout markdown suppress img tags while keeping escaped alt text", func(t *testing.T) {
		t.Parallel()

		md := "See ![arch diagram](https://evil.example/tracker.png) and ![`inline` <ok>](local.png)."
		gotProse, err := RenderMarkdown(&spec.MarkdownBlock{Source: md})
		if err != nil {
			t.Fatalf("RenderMarkdown() unexpected error: %v", err)
		}
		gotCallout, err := RenderCallout(&spec.CalloutBlock{
			Severity: spec.CalloutSeverityInfo,
			Title:    "Offline",
			Body:     md,
		})
		if err != nil {
			t.Fatalf("RenderCallout() unexpected error: %v", err)
		}

		for label, out := range map[string]string{
			"prose":   string(gotProse),
			"callout": string(gotCallout),
		} {
			assertNoScriptOrZgotmplZ(t, out)
			for _, forbidden := range []string{"<img", "evil.example", "tracker.png", "local.png"} {
				if strings.Contains(strings.ToLower(out), forbidden) {
					t.Errorf("%s leaked %q\noutput:\n%s", label, forbidden, out)
				}
			}
			for _, want := range []string{"arch diagram", "<code>inline</code>"} {
				if !strings.Contains(out, want) {
					t.Errorf("%s missing escaped alt text %q\noutput:\n%s", label, want, out)
				}
			}
		}
	})

	t.Run("autolinks enforce the same URL allowlist in prose and inline markdown", func(t *testing.T) {
		t.Parallel()

		md := strings.Join([]string{
			"<data:image/png;base64,iVBORw0KGgo=>",
			"<ftp://example.com/archive.tar.gz>",
			"<ssh://git@example.com/repo>",
			"<https://example.com/docs>",
			"<dev@example.com>",
		}, " ")

		gotProse, err := RenderMarkdown(&spec.MarkdownBlock{Source: md})
		if err != nil {
			t.Fatalf("RenderMarkdown() unexpected error: %v", err)
		}
		gotCard, err := RenderCards(&spec.CardsBlock{
			Items: []spec.CardItem{{Title: "AutoLinks", Summary: md}},
		})
		if err != nil {
			t.Fatalf("RenderCards() unexpected error: %v", err)
		}

		for label, out := range map[string]string{
			"prose": string(gotProse),
			"card":  string(gotCard),
		} {
			assertNoScriptOrZgotmplZ(t, out)
			for _, forbidden := range []string{
				`href="data:`,
				`href="ftp:`,
				`href="ssh:`,
			} {
				if strings.Contains(strings.ToLower(out), forbidden) {
					t.Errorf("%s emitted disallowed autolink %q\noutput:\n%s", label, forbidden, out)
				}
			}
			for _, want := range []string{
				`<a href="https://example.com/docs">https://example.com/docs</a>`,
				`<a href="mailto:dev@example.com">dev@example.com</a>`,
				`ftp://example.com/archive.tar.gz`,
			} {
				if !strings.Contains(out, want) {
					t.Errorf("%s missing expected autolink/text %q\noutput:\n%s", label, want, out)
				}
			}
		}
	})

	t.Run("GFM task list renders accessible spans without input elements", func(t *testing.T) {
		t.Parallel()

		gotHTML, err := RenderMarkdown(&spec.MarkdownBlock{
			Source: "- [x] Validate schema\n- [ ] Render HTML",
		})
		if err != nil {
			t.Fatalf("RenderMarkdown() unexpected error: %v", err)
		}

		out := string(gotHTML)
		assertNoScriptOrZgotmplZ(t, out)
		if strings.Contains(strings.ToLower(out), "<input") {
			t.Errorf("task list emitted unlabeled <input> element\noutput:\n%s", out)
		}
		for _, want := range []string{
			`<span class="braid-task-check" data-checked="true" aria-hidden="true">✓</span><span class="visually-hidden">Done: </span>Validate schema`,
			`<span class="braid-task-check" data-checked="false" aria-hidden="true">○</span><span class="visually-hidden">To do: </span>Render HTML`,
		} {
			if !strings.Contains(out, want) {
				t.Errorf("task list HTML missing %q\noutput:\n%s", want, out)
			}
		}
	})

	t.Run("reference-definition-only markdown omits empty prose wrapper", func(t *testing.T) {
		t.Parallel()

		gotHTML, err := RenderMarkdown(&spec.MarkdownBlock{
			Source: "[docs]: https://example.com",
		})
		if err != nil {
			t.Fatalf("RenderMarkdown() unexpected error: %v", err)
		}
		if diff := cmp.Diff("", string(gotHTML)); diff != "" {
			t.Errorf("RenderMarkdown(link ref only) mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("tab-separated fence info, header-only table, and CRLF input", func(t *testing.T) {
		t.Parallel()

		src := "| Col A | Col B |\r\n| --- | --- |\r\n\r\n```go\tmeta\r\npackage main\r\n```"
		gotHTML, err := RenderMarkdown(&spec.MarkdownBlock{Source: src})
		if err != nil {
			t.Fatalf("RenderMarkdown() unexpected error: %v", err)
		}

		out := string(gotHTML)
		assertNoScriptOrZgotmplZ(t, out)
		for _, want := range []string{
			`<th scope="col">Col A</th>`,
			`<th scope="col">Col B</th>`,
			`aria-label="Go code block"`,
			`<span class="k">package</span>`,
		} {
			if !strings.Contains(out, want) {
				t.Errorf("markdown CRLF/tab-fence HTML missing %q\noutput:\n%s", want, out)
			}
		}
	})

	t.Run("dangerous URL obfuscation matrix and link title escaping", func(t *testing.T) {
		t.Parallel()

		md := strings.Join([]string{
			`[mixed](JaVaScRiPt:alert(1))`,
			`[entity](&#x6a;avascript:alert(1))`,
			`[colon](javascript&#58;alert(1))`,
			`[tab](&#x09;javascript:alert(1))`,
			`[midtab](java&#x09;script:alert(1))`,
			`[vbs](vbscript:msgbox(1))`,
			`[svg](data:image/svg+xml;base64,PHN2Zz4=)`,
			`[title](https://example.com "a\" onclick=\"evil()")`,
			`[anchor](#chapter-1)`,
			`[rel](docs/guide.md)`,
		}, " ")

		gotProse, err := RenderMarkdown(&spec.MarkdownBlock{Source: md})
		if err != nil {
			t.Fatalf("RenderMarkdown() unexpected error: %v", err)
		}
		gotCard, err := RenderCards(&spec.CardsBlock{
			Items: []spec.CardItem{{Title: "Links", Summary: md}},
		})
		if err != nil {
			t.Fatalf("RenderCards() unexpected error: %v", err)
		}

		for label, out := range map[string]string{
			"prose": string(gotProse),
			"card":  string(gotCard),
		} {
			for _, forbidden := range []string{"javascript:", "vbscript:", "data:image/svg", `<script`, "ZgotmplZ"} {
				if strings.Contains(strings.ToLower(out), forbidden) {
					t.Errorf("%s leaked dangerous token %q\noutput:\n%s", label, forbidden, out)
				}
			}
			for _, want := range []string{
				`<a href="">mixed</a>`,
				`<a href="">entity</a>`,
				`<a href="">colon</a>`,
				`<a href="">tab</a>`,
				`<a href="">midtab</a>`,
				`<a href="">vbs</a>`,
				`<a href="">svg</a>`,
				`<a href="https://example.com" title="a&quot; onclick=&quot;evil()">title</a>`,
				`<a href="#chapter-1">anchor</a>`,
				`<a href="docs/guide.md">rel</a>`,
			} {
				if !strings.Contains(out, want) {
					t.Errorf("%s missing expected safe link %q\noutput:\n%s", label, want, out)
				}
			}
		}
	})
}

func TestRenderAccordion(t *testing.T) {
	t.Parallel()

	t.Run("all closed by default with explicit open opt-in and rich Markdown body", func(t *testing.T) {
		t.Parallel()

		gotHTML, err := RenderAccordion(&spec.AccordionBlock{
			Title: "Deep Dives & Trade-offs",
			Items: []spec.AccordionItem{
				{
					Title: "Why FormatMoney uses uint64 arithmetic for negative values",
					Body:  "Negating `math.MinInt64` overflows signed `int64`.\n\n- Handles `-9223372036854775808` safely\n- Verified across **4 currencies**",
				},
				{
					Title: "What the automated test suite covers",
					Open:  true,
					Body:  "Run with race detection:\n\n```sh\ngo test -race ./...\n```",
				},
			},
		})
		if err != nil {
			t.Fatalf("RenderAccordion() unexpected error: %v", err)
		}

		out := string(gotHTML)
		assertNoScriptOrZgotmplZ(t, out)

		for _, want := range []string{
			`<figure class="braid-accordion" role="group" aria-label="Deep Dives &amp; Trade-offs">`,
			`<figcaption class="braid-accordion-title">Deep Dives &amp; Trade-offs</figcaption>`,
			`<details class="braid-accordion-item"><summary class="braid-accordion-summary"><span class="braid-accordion-item-title">Why FormatMoney uses uint64 arithmetic for negative values</span></summary>`,
			`<div class="braid-prose braid-accordion-body"><p>Negating <code>math.MinInt64</code> overflows signed <code>int64</code>.</p>`,
			`<li>Handles <code>-9223372036854775808</code> safely</li>`,
			`<li>Verified across <strong>4 currencies</strong></li>`,
			`<details class="braid-accordion-item" open><summary class="braid-accordion-summary"><span class="braid-accordion-item-title">What the automated test suite covers</span></summary>`,
			`<pre class="chroma"`,
		} {
			if !strings.Contains(out, want) {
				t.Errorf("accordion HTML missing %q\nfull output:\n%s", want, out)
			}
		}

		if got := strings.Count(out, `<details class="braid-accordion-item" open>`); got != 1 {
			t.Errorf("open details count = %d, want 1\noutput:\n%s", got, out)
		}
		if strings.Contains(out, ` name="`) {
			t.Errorf("accordion should be non-exclusive (no name attribute on <details>)\noutput:\n%s", out)
		}
	})

	t.Run("untitled fallback aria-label and XSS escaping", func(t *testing.T) {
		t.Parallel()

		gotHTML, err := RenderAccordion(&spec.AccordionBlock{
			Items: []spec.AccordionItem{
				{
					Title: `<script>alert(1)</script> Why <T> matters`,
					Body:  "<script>alert(2)</script>\n\nSafe [link](javascript:alert(3))",
				},
			},
		})
		if err != nil {
			t.Fatalf("RenderAccordion() unexpected error: %v", err)
		}

		out := string(gotHTML)
		assertNoScriptOrZgotmplZ(t, out)

		if strings.Contains(out, `<figcaption`) {
			t.Errorf("untitled accordion should omit <figcaption>\noutput:\n%s", out)
		}
		if strings.Contains(out, ` open>`) {
			t.Errorf("accordion items should all be closed by default\noutput:\n%s", out)
		}
		for _, want := range []string{
			`<figure class="braid-accordion" role="group" aria-label="Deep dives">`,
			`&lt;script&gt;alert(1)&lt;/script&gt; Why &lt;T&gt; matters`,
			`<a href="">link</a>`,
		} {
			if !strings.Contains(out, want) {
				t.Errorf("accordion HTML missing %q\nfull output:\n%s", want, out)
			}
		}
	})

	t.Run("nil block returns error", func(t *testing.T) {
		t.Parallel()

		if _, err := RenderAccordion(nil); err == nil {
			t.Fatal("RenderAccordion(nil) error = nil, want non-nil")
		}
	})
}
