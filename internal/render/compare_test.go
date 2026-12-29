package render

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/vmarin93/braid/internal/resolver"
	"github.com/vmarin93/braid/internal/spec"
)

func TestRenderCompareMixedInlineAndSnippet(t *testing.T) {
	t.Parallel()

	reader := &fakeSnippetReader{
		slices: map[string]resolver.SliceResult{
			"cmd/braid/main.go": {
				Path:       "cmd/braid/main.go",
				Filename:   "main.go",
				StartLine:  30,
				EndLine:    32,
				TotalLines: 100,
				Content: strings.Join([]string{
					"func main() {",
					"\tctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)",
					"\tos.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))",
				}, "\n"),
			},
		},
	}

	block := &spec.CompareBlock{
		BlockIndex:  2,
		SourceLine:  18,
		Title:       "Separating main() from run()",
		Description: "Keep `os.Exit` at the outermost edge.",
		Before: spec.CompareSide{
			Title:    "Anti-Pattern",
			Subtitle: "Untestable & skips defers",
			Lang:     "go",
			Code:     "func main() {\n\tos.Exit(2)\n}\n",
		},
		After: spec.CompareSide{
			Title:     "Actual Implementation",
			Subtitle:  "Pure, injectable, signal-aware",
			File:      "cmd/braid/main.go",
			Lines:     "30-32",
			StartLine: 30,
			EndLine:   32,
			Highlight: []int{31, 32},
		},
		Why: "Keeping `main()` thin lets tests call `run()` in-process.",
	}

	gotHTML, valErrs, err := RenderCompare(block, reader)
	if err != nil {
		t.Fatalf("RenderCompare() unexpected error: %v", err)
	}
	if len(valErrs) > 0 {
		t.Fatalf("RenderCompare() unexpected validation errors: %v", valErrs)
	}

	out := string(gotHTML)
	for _, want := range []string{
		`<figure class="braid-compare" role="group" aria-label="Separating main() from run()">`,
		`<span class="braid-compare-title">Separating main() from run()</span>`,
		`<p class="braid-compare-desc">Keep <code>os.Exit</code> at the outermost edge.</p>`,
		`<div class="braid-compare-grid">`,
		`<details class="braid-compare-panel braid-code-disclosure" data-variant="before">`,
		`<summary class="braid-compare-panel-head">`,
		`<strong class="braid-compare-panel-title">Anti-Pattern</strong>`,
		`<span class="braid-compare-panel-subtitle">Untestable &amp; skips defers</span>`,
		`<div class="braid-compare-code braid-code-frame braid-code-inline">`,
		`aria-label="Anti-Pattern code example"`,
		`<details class="braid-compare-panel braid-code-disclosure" data-variant="after">`,
		`<strong class="braid-compare-panel-title">Actual Implementation</strong>`,
		`<code class="braid-compare-path">cmd/braid/main.go</code>`,
		`<span class="braid-compare-lines">L30–32</span>`,
		`<span class="line"><span class="ln">30</span>`,
		`<span class="line hl"><span class="ln">31</span>`,
		`<span class="line hl"><span class="ln">32</span>`,
		`<div class="braid-compare-why">`,
		`<span class="braid-compare-why-badge">Why This Matters</span>`,
		`<p class="braid-compare-why-body">Keeping <code>main()</code> thin lets tests call <code>run()</code> in-process.</p>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered compare HTML missing %q\nfull output:\n%s", want, out)
		}
	}

	// Inline panel must not contain line numbers, and takeaway must not register as a callout.
	beforePart, _, ok := strings.Cut(out, `data-variant="after"`)
	if !ok {
		t.Fatalf("missing after panel in output")
	}
	if strings.Contains(beforePart, `class="ln"`) {
		t.Errorf("inline before panel unexpectedly rendered line numbers:\n%s", beforePart)
	}
	if count := strings.Count(beforePart, `class="line"`); count != 3 {
		t.Errorf("inline before panel line count = %d, want 3:\n%s", count, beforePart)
	}
	for _, forbidden := range []string{"braid-callout", "data-severity", "<script", "onclick="} {
		if strings.Contains(strings.ToLower(out), forbidden) {
			t.Errorf("rendered compare HTML unexpectedly contains %q", forbidden)
		}
	}
}

func TestRenderCompareBothInlineWithoutReaderAndEscaping(t *testing.T) {
	t.Parallel()

	block := &spec.CompareBlock{
		Before: spec.CompareSide{
			Title: `Naive <script>`,
			Code:  "<script>alert(1)</script>",
		},
		After: spec.CompareSide{
			Title: "Actual",
			Lang:  "go",
			Code:  "safe := true",
		},
		WhyTitle: "Key Invariant",
		Why:      "Avoid `<script>` and `Result<T>` raw HTML.",
	}

	gotHTML, valErrs, err := RenderCompare(block, nil)
	if err != nil {
		t.Fatalf("RenderCompare() unexpected error: %v", err)
	}
	if len(valErrs) > 0 {
		t.Fatalf("RenderCompare() unexpected validation errors: %v", valErrs)
	}

	out := string(gotHTML)
	for _, want := range []string{
		`aria-label="Code comparison: Naive &lt;script&gt; vs. Actual"`,
		`<span class="braid-compare-why-badge">Key Invariant</span>`,
		`<code>&lt;script&gt;</code>`,
		`<code>Result&lt;T&gt;</code>`,
		`&lt;script&gt;alert(1)&lt;/script&gt;`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered compare HTML missing %q\nfull output:\n%s", want, out)
		}
	}
	if strings.Contains(out, "<script>alert") {
		t.Errorf("unescaped script tag in compare HTML:\n%s", out)
	}
}

func TestRenderCompareCollectsBothSideValidationErrors(t *testing.T) {
	t.Parallel()

	reader := &fakeSnippetReader{
		errs: map[string]error{
			"missing.go": os.ErrNotExist,
			"short.go":   resolver.ErrLineOutOfRange,
		},
	}

	block := &spec.CompareBlock{
		BlockIndex: 3,
		SourceLine: 40,
		Before: spec.CompareSide{
			Title:     "Before",
			File:      "missing.go",
			Lines:     "1-5",
			StartLine: 1,
			EndLine:   5,
		},
		After: spec.CompareSide{
			Title:     "After",
			File:      "short.go",
			Lines:     "50-60",
			StartLine: 50,
			EndLine:   60,
		},
	}

	gotHTML, valErrs, err := RenderCompare(block, reader)
	if err != nil {
		t.Fatalf("RenderCompare() unexpected runtime error: %v", err)
	}
	if gotHTML != "" {
		t.Errorf("RenderCompare() expected empty HTML on validation errors, got %q", gotHTML)
	}

	wantErrs := []spec.ValidationError{
		{
			BlockIndex: 3,
			BlockType:  "compare",
			Line:       40,
			Message:    `before: snippet file "missing.go" not found`,
			Hint:       "verify the repository-relative path in file",
		},
		{
			BlockIndex: 3,
			BlockType:  "compare",
			Line:       40,
			Message:    "after: " + resolver.ErrLineOutOfRange.Error(),
			Hint:       "adjust lines to fit within the file's actual line count",
		},
	}
	if diff := cmp.Diff(wantErrs, valErrs); diff != "" {
		t.Errorf("RenderCompare() validation errors mismatch (-want +got):\n%s", diff)
	}
}

func TestRenderCompareNilReaderAndRuntimeErrors(t *testing.T) {
	t.Parallel()

	t.Run("nil block", func(t *testing.T) {
		t.Parallel()
		if _, _, err := RenderCompare(nil, nil); err == nil {
			t.Fatal("RenderCompare(nil, nil) error = nil, want error")
		}
	})

	t.Run("nil reader with file-backed side returns validation error", func(t *testing.T) {
		t.Parallel()
		block := &spec.CompareBlock{
			BlockIndex: 1,
			SourceLine: 10,
			Before:     spec.CompareSide{Title: "Naive", Code: "x := 1"},
			After:      spec.CompareSide{Title: "Actual", File: "a.go", Lines: "1-2", StartLine: 1, EndLine: 2},
		}
		_, valErrs, err := RenderCompare(block, nil)
		if err != nil {
			t.Fatalf("unexpected runtime error: %v", err)
		}
		want := []spec.ValidationError{{
			BlockIndex: 1,
			BlockType:  "compare",
			Line:       10,
			Message:    "cannot resolve snippet without a repository root",
			Hint:       "run inside a git repository or pass --root to point at the repository root",
		}}
		if diff := cmp.Diff(want, valErrs); diff != "" {
			t.Errorf("valErrs mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("runtime I/O error surfaces as error", func(t *testing.T) {
		t.Parallel()
		ioErr := errors.New("permission denied")
		reader := &fakeSnippetReader{
			errs: map[string]error{"a.go": ioErr},
		}
		block := &spec.CompareBlock{
			Before: spec.CompareSide{Title: "Naive", File: "a.go", Lines: "1-2", StartLine: 1, EndLine: 2},
			After:  spec.CompareSide{Title: "Actual", Code: "x := 2"},
		}
		_, _, err := RenderCompare(block, reader)
		if !errors.Is(err, ioErr) {
			t.Fatalf("RenderCompare() error = %v, want wrapped %v", err, ioErr)
		}
	})
}
