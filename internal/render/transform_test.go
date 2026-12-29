package render

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/net/html"

	"github.com/vmarin93/braid/internal/resolver"
	"github.com/vmarin93/braid/internal/spec"
)

func TestRenderTransform_RowsInlineCodeAndSnippet(t *testing.T) {
	t.Parallel()

	reader := &fakeSnippetReader{
		slices: map[string]resolver.SliceResult{
			"internal/parse.go": {
				Path:       "internal/parse.go",
				Filename:   "parse.go",
				StartLine:  10,
				EndLine:    12,
				TotalLines: 40,
				Content:    "func normalize(x int) int {\n\treturn x * 2\n}",
			},
		},
	}

	block := &spec.TransformBlock{
		BlockIndex: 1,
		SourceLine: 5,
		Title:      "Receipt → Database Pipeline",
		Stages: []spec.TransformStage{
			{
				Title: "Inbound Email HTML",
				Badge: ".eml",
				Rows: []spec.TransformRow{
					{Label: "**2 × Tofu**", Value: "£5.00", Note: "Clubcard Save `£0.80`"},
					{Label: "1 × Oat Milk", Value: "Unavailable", Pruned: true},
					{Label: "Service Charge", Value: "£3.50"},
				},
				Note: "Parsed from `tests/fixtures/tesco.eml`.",
			},
			{
				Title: "Pydantic Payload",
				Badge: "Decimal",
				Lang:  "json",
				Code:  "{\"unit_price\": \"2.90\"}\n",
			},
			{
				Title: "Persistence",
				Badge: "Go",
				Snippet: &spec.SnippetRef{
					File:      "internal/parse.go",
					Lines:     "10-12",
					Highlight: []int{11},
					StartLine: 10,
					EndLine:   12,
				},
			},
		},
		Note: "Based on `tests/unit/test_receipt_data.py`.",
	}

	got, valErrs, err := RenderTransform(block, reader)
	if err != nil {
		t.Fatalf("RenderTransform() unexpected error: %v", err)
	}
	if len(valErrs) > 0 {
		t.Fatalf("RenderTransform() unexpected validation errors: %v", valErrs)
	}

	htmlStr := string(got)
	if strings.Contains(strings.ToLower(htmlStr), "<script") {
		t.Fatalf("RenderTransform() emitted forbidden <script tag:\n%s", htmlStr)
	}

	wantSubstrings := []string{
		`<figure class="braid-transform" role="group" aria-label="Receipt → Database Pipeline">`,
		`<figcaption class="braid-transform-title">Receipt → Database Pipeline</figcaption>`,
		`<ol class="braid-transform-stages" data-stages="3" role="list">`,
		`<span class="braid-transform-stage-num" aria-hidden="true">01</span>`,
		`<span class="braid-transform-stage-num" aria-hidden="true">02</span>`,
		`<span class="braid-transform-stage-num" aria-hidden="true">03</span>`,
		`<span class="braid-transform-badge">.eml</span>`,
		`<strong>2 × Tofu</strong>`,
		`<code>£0.80</code>`,
		`<li class="braid-transform-row" data-pruned>`,
		`<del class="braid-transform-del">1 × Oat Milk</del><span class="visually-hidden"> (pruned)</span>`,
		`<del class="braid-transform-del">Unavailable</del>`,
		`<footer class="braid-transform-stage-note">Parsed from <code>tests/fixtures/tesco.eml</code>.</footer>`,
		`<div class="braid-transform-code-wrap braid-code-shell"><div class="braid-transform-code braid-code-frame braid-code-inline">`,
		`<details class="braid-transform-code-wrap braid-code-shell braid-code-disclosure"><summary class="braid-transform-code-meta braid-code-bar">`,
		`<code class="braid-transform-path braid-code-path">internal/parse.go</code>`,
		`<span class="braid-transform-lines braid-code-lines">L10–12</span>`,
		`class="line hl"`,
		`<div class="braid-prose braid-transform-note"><p>Based on <code>tests/unit/test_receipt_data.py</code>.</p>`,
	}
	for _, want := range wantSubstrings {
		if !strings.Contains(htmlStr, want) {
			t.Errorf("RenderTransform() output missing %q\nHTML:\n%s", want, htmlStr)
		}
	}
}

func TestRenderTransform_EscapesUntrustedHTML(t *testing.T) {
	t.Parallel()

	block := &spec.TransformBlock{
		Title: `<script>alert(1)</script>`,
		Stages: []spec.TransformStage{
			{
				Title: `<img src=x onerror=alert(1)>`,
				Badge: `<b>bad</b>`,
				Rows: []spec.TransformRow{
					{
						Label: `<script>bad()</script>`,
						Value: `[click](javascript:alert(1))`,
						Note:  `<svg onload=alert(1)>`,
					},
				},
				Note: `<script>evil()</script>`,
			},
			{
				Title: "Stage 2",
				Lang:  "html",
				Code:  `<script>alert("code")</script>`,
			},
		},
		Note: `<script>alert("note")</script>`,
	}

	got, valErrs, err := RenderTransform(block, nil)
	if err != nil || len(valErrs) > 0 {
		t.Fatalf("RenderTransform() failed: valErrs=%v err=%v", valErrs, err)
	}

	htmlStr := string(got)
	root, err := html.Parse(strings.NewReader(htmlStr))
	if err != nil {
		t.Fatalf("html.Parse() failed: %v", err)
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			tag := strings.ToLower(n.Data)
			if tag == "script" || tag == "img" || tag == "svg" {
				t.Errorf("RenderTransform() emitted unescaped <%s> element:\n%s", tag, htmlStr)
			}
			for _, a := range n.Attr {
				key := strings.ToLower(a.Key)
				if strings.HasPrefix(key, "on") {
					t.Errorf("RenderTransform() emitted inline handler %s on <%s>", a.Key, tag)
				}
				if key == "href" && strings.HasPrefix(strings.ToLower(strings.TrimSpace(a.Val)), "javascript:") {
					t.Errorf("RenderTransform() emitted javascript: href %q", a.Val)
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
}

func TestRenderTransform_SnippetErrorsAccumulatedInOnePass(t *testing.T) {
	t.Parallel()

	reader := &fakeSnippetReader{
		errs: map[string]error{
			"missing.go": os.ErrNotExist,
			"short.go":   resolver.ErrLineOutOfRange,
		},
	}

	block := &spec.TransformBlock{
		BlockIndex: 4,
		SourceLine: 30,
		Stages: []spec.TransformStage{
			{
				Title:   "First",
				Snippet: &spec.SnippetRef{File: "missing.go", Lines: "1-5", StartLine: 1, EndLine: 5},
			},
			{
				Title:   "Second",
				Snippet: &spec.SnippetRef{File: "short.go", Lines: "90-100", StartLine: 90, EndLine: 100},
			},
		},
	}

	got, valErrs, err := RenderTransform(block, reader)
	if err != nil {
		t.Fatalf("RenderTransform() unexpected runtime error: %v", err)
	}
	if got != "" {
		t.Errorf("RenderTransform() returned non-empty HTML on snippet errors: %q", got)
	}

	wantErrs := []spec.ValidationError{
		{
			BlockIndex: 4,
			BlockType:  "transform",
			Line:       30,
			Message:    `stage #1 (First): snippet: snippet file "missing.go" not found`,
			Hint:       "verify the repository-relative path in file",
		},
		{
			BlockIndex: 4,
			BlockType:  "transform",
			Line:       30,
			Message:    "stage #2 (Second): snippet: " + resolver.ErrLineOutOfRange.Error(),
			Hint:       "adjust lines to fit within the file's actual line count",
		},
	}
	if diff := cmp.Diff(wantErrs, valErrs); diff != "" {
		t.Errorf("RenderTransform() validation errors mismatch (-want +got):\n%s", diff)
	}
}

func TestRenderTransform_MissingReaderAndDefensiveErrors(t *testing.T) {
	t.Parallel()

	t.Run("nil block", func(t *testing.T) {
		t.Parallel()
		if _, _, err := RenderTransform(nil, nil); err == nil {
			t.Fatal("RenderTransform(nil) error = nil, want error")
		}
	})

	t.Run("snippet stage with nil reader returns validation error", func(t *testing.T) {
		t.Parallel()
		block := &spec.TransformBlock{
			BlockIndex: 2,
			SourceLine: 12,
			Stages: []spec.TransformStage{
				{Title: "Rows", Rows: []spec.TransformRow{{Label: "a"}}},
				{Title: "Code", Snippet: &spec.SnippetRef{File: "a.go", Lines: "1", StartLine: 1, EndLine: 1}},
			},
		}
		_, valErrs, err := RenderTransform(block, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(valErrs) != 1 || !strings.Contains(valErrs[0].Message, "without a repository root") {
			t.Fatalf("valErrs = %v, want missing root error", valErrs)
		}
	})

	t.Run("runtime reader failure propagates as error", func(t *testing.T) {
		t.Parallel()
		boom := errors.New("disk I/O error")
		reader := &fakeSnippetReader{errs: map[string]error{"a.go": boom}}
		block := &spec.TransformBlock{
			Stages: []spec.TransformStage{
				{Title: "S1", Snippet: &spec.SnippetRef{File: "a.go", Lines: "1", StartLine: 1, EndLine: 1}},
				{Title: "S2", Code: "ok"},
			},
		}
		_, _, err := RenderTransform(block, reader)
		if !errors.Is(err, boom) {
			t.Fatalf("err = %v, want wrapped %v", err, boom)
		}
	})

	t.Run("stage with missing body rejected defensively", func(t *testing.T) {
		t.Parallel()
		block := &spec.TransformBlock{
			Stages: []spec.TransformStage{
				{Title: "Empty"},
				{Title: "S2", Code: "ok"},
			},
		}
		if _, _, err := RenderTransform(block, nil); err == nil {
			t.Fatal("RenderTransform(missing body) error = nil, want error")
		}
	})
}
