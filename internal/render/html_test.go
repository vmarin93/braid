package render_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"unicode"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/net/html"

	"github.com/vmarin93/braid/internal/assets"
	"github.com/vmarin93/braid/internal/parser"
	"github.com/vmarin93/braid/internal/render"
	"github.com/vmarin93/braid/internal/resolver"
	"github.com/vmarin93/braid/internal/spec"
)

func TestRender_EndToEndSampleExplainer(t *testing.T) {
	t.Parallel()

	repoRoot := findTestRepoRoot(t)
	rootFS, err := os.OpenRoot(repoRoot)
	if err != nil {
		t.Fatalf("open repo root: %v", err)
	}
	defer func() { _ = rootFS.Close() }()

	src, err := rootFS.ReadFile("testdata/sample-explainer.md")
	if err != nil {
		t.Fatalf("read sample explainer: %v", err)
	}

	doc, parseErrs := parser.Parse(src)
	if len(parseErrs) > 0 {
		t.Fatalf("parse sample explainer unexpected errors:\n%s", parseErrs.Error())
	}

	fileResolver, err := resolver.NewFileResolver(repoRoot)
	if err != nil {
		t.Fatalf("create file resolver: %v", err)
	}

	res, valErrs, err := render.Render(t.Context(), doc, fileResolver)
	if err != nil {
		t.Fatalf("Render() unexpected runtime error: %v", err)
	}
	if len(valErrs) > 0 {
		t.Fatalf("Render() unexpected validation errors:\n%s", valErrs.Error())
	}

	wantCounts := struct {
		Chapters int
		Blocks   int
		Diagrams int
		Snippets int
	}{
		Chapters: 3,
		Blocks:   9, // 1 d2 + 1 cards + 1 steps + 2 snippets + 1 chart + 3 callouts
		Diagrams: 1,
		Snippets: 2,
	}
	gotCounts := struct {
		Chapters int
		Blocks   int
		Diagrams int
		Snippets int
	}{
		Chapters: res.ChapterCount,
		Blocks:   res.BlockCount,
		Diagrams: res.DiagramCount,
		Snippets: res.SnippetCount,
	}
	if diff := cmp.Diff(wantCounts, gotCounts); diff != "" {
		t.Errorf("Render() stats mismatch (-want +got):\n%s", diff)
	}

	out := string(res.HTML)
	assertValidZeroJSHTML(t, res.HTML)

	for _, want := range []string{
		"<!DOCTYPE html>",
		`<html lang="en" data-accent="orange">`,
		`<meta name="color-scheme" content="light dark">`,
		`<title>Invoice Calculator Walkthrough</title>`,
		`<div class="braid-scroll-progress"></div>`,
		`<h1 class="braid-hero-title">Invoice Calculator Walkthrough</h1>`,
		`<fieldset class="braid-theme-toggle">`,
		`data-theme-opt="system"`,
		`data-theme-opt="light"`,
		`data-theme-opt="dark"`,
		`<nav class="braid-chapter-nav" aria-label="Chapters">`,
		`<span class="braid-chapter-eyebrow" aria-hidden="true">Chapter 01</span>`,
		`data-tone="positive"`,
		`data-tone="warning"`,
		`data-tone="danger"`,
		`href="#architecture-data-flow"`,
		`href="#calculation-pipeline"`,
		`href="#rounding-concurrency-quirks"`,
		`<fieldset class="braid-callout-filter">`,
		`class="braid-chapter braid-callout-scope" id="rounding-concurrency-quirks"`,
		`tabindex="-1"`,
		`data-filter="all"`,
		`data-filter="info"`,
		`data-filter="warning"`,
		`data-filter="danger"`,
		`popover="auto"`,
		`<svg`,
		`braid-chart-stacked-bar`,
		`braid-cards-grid`,
		`braid-steps-list`,
		`braid-snippet-collapsible`,
		`testdata/sample-src/invoice.go`,
		`roundHalfUpBP`,
		`c.seen[key]`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered HTML missing expected content %q", want)
		}
	}

	// Sample explainer has no tip callouts, so the tip filter pill must be omitted from the body.
	body := htmlBody(t, out)
	if strings.Contains(body, `data-filter="tip"`) {
		t.Errorf("rendered body unexpectedly included unused tip filter option")
	}

	// Filter bar must sit inside Chapter 3 right before its callouts, not above Chapter 1.
	ch3Idx := strings.Index(body, `id="rounding-concurrency-quirks"`)
	filterIdx := strings.Index(body, `<fieldset class="braid-callout-filter">`)
	firstCalloutIdx := strings.Index(body, `class="braid-callout `)
	if ch3Idx < 0 || filterIdx < ch3Idx || firstCalloutIdx < filterIdx {
		t.Errorf("expected callout filter bar inside chapter 3 right before its first callout (ch3=%d filter=%d callout=%d)",
			ch3Idx, filterIdx, firstCalloutIdx)
	}

	// Deterministic compilation check: repeated renders produce byte-identical HTML.
	res2, valErrs2, err := render.Render(t.Context(), doc, fileResolver)
	if err != nil {
		t.Fatalf("second Render() unexpected runtime error: %v", err)
	}
	if len(valErrs2) > 0 {
		t.Fatalf("second Render() unexpected validation errors:\n%s", valErrs2.Error())
	}
	if diff := cmp.Diff(string(res.HTML), string(res2.HTML)); diff != "" {
		t.Errorf("Render() is not deterministic (-first +second):\n%s", diff)
	}
}

func TestRender_CalloutFilterThreshold(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		severities     []spec.CalloutSeverity
		wantFilterBar  bool
		wantPresentIDs []string
		wantAbsentIDs  []string
	}{
		{
			name:          "zero callouts omits filter bar",
			severities:    nil,
			wantFilterBar: false,
		},
		{
			name:          "single callout omits filter bar",
			severities:    []spec.CalloutSeverity{spec.CalloutSeverityWarning},
			wantFilterBar: false,
		},
		{
			name:          "multiple callouts of same severity omits filter bar",
			severities:    []spec.CalloutSeverity{spec.CalloutSeverityInfo, spec.CalloutSeverityInfo},
			wantFilterBar: false,
		},
		{
			name:           "two distinct severities shows only present filter options",
			severities:     []spec.CalloutSeverity{spec.CalloutSeverityDanger, spec.CalloutSeverityTip},
			wantFilterBar:  true,
			wantPresentIDs: []string{`data-filter="all"`, `data-filter="tip"`, `data-filter="danger"`},
			wantAbsentIDs:  []string{`data-filter="info"`, `data-filter="warning"`},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			nodes := make([]spec.Node, 0, len(tc.severities))
			for _, sev := range tc.severities {
				nodes = append(nodes, &spec.CalloutBlock{
					Severity: sev,
					Title:    "Note " + string(sev),
					Body:     "Body text.",
				})
			}

			doc := spec.Document{
				Frontmatter: spec.Frontmatter{Title: "Filter Test"},
				IntroNodes:  nodes,
			}

			res, valErrs, err := render.Render(t.Context(), doc, nil)
			if err != nil {
				t.Fatalf("Render() error: %v", err)
			}
			if len(valErrs) > 0 {
				t.Fatalf("Render() validation errors: %v", valErrs)
			}

			assertValidZeroJSHTML(t, res.HTML)
			body := htmlBody(t, string(res.HTML))
			gotFilterBar := strings.Contains(body, `<fieldset class="braid-callout-filter">`)
			if gotFilterBar != tc.wantFilterBar {
				t.Fatalf("filter bar presence = %v, want %v", gotFilterBar, tc.wantFilterBar)
			}
			for _, attr := range tc.wantPresentIDs {
				if !strings.Contains(body, attr) {
					t.Errorf("missing expected filter option %q", attr)
				}
			}
			for _, attr := range tc.wantAbsentIDs {
				if strings.Contains(body, attr) {
					t.Errorf("unexpected filter option %q", attr)
				}
			}
		})
	}

	t.Run("multiple chapters get independent filter groups placed directly before first callout", func(t *testing.T) {
		t.Parallel()

		doc := spec.Document{
			Frontmatter: spec.Frontmatter{Title: "Scoped Filters"},
			Chapters: []spec.Chapter{
				{
					Number: 1,
					ID:     "first",
					Title:  "First",
					Nodes: []spec.Node{
						&spec.MarkdownBlock{Source: "Lead-in prose."},
						&spec.CalloutBlock{Severity: spec.CalloutSeverityInfo, Title: "I", Body: "Info."},
						&spec.CalloutBlock{Severity: spec.CalloutSeverityWarning, Title: "W", Body: "Warn."},
					},
				},
				{
					Number: 2,
					ID:     "second",
					Title:  "Second",
					Nodes: []spec.Node{
						&spec.CalloutBlock{Severity: spec.CalloutSeverityTip, Title: "T", Body: "Tip."},
						&spec.CalloutBlock{Severity: spec.CalloutSeverityDanger, Title: "D", Body: "Danger."},
					},
				},
			},
		}

		res, valErrs, err := render.Render(t.Context(), doc, nil)
		if err != nil || len(valErrs) > 0 {
			t.Fatalf("Render() failed: valErrs=%v err=%v", valErrs, err)
		}

		assertValidZeroJSHTML(t, res.HTML)
		body := htmlBody(t, string(res.HTML))
		for _, want := range []string{
			`name="braid-callout-filter-ch-1"`,
			`name="braid-callout-filter-ch-2"`,
			`<span>All</span> <span class="braid-filter-count">2</span>`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("missing expected filter markup %q", want)
			}
		}
		proseIdx := strings.Index(body, "Lead-in prose.")
		filterIdx := strings.Index(body, `name="braid-callout-filter-ch-1"`)
		calloutIdx := strings.Index(body, `data-severity="info"`)
		if proseIdx < 0 || filterIdx < proseIdx || calloutIdx < filterIdx {
			t.Errorf("expected filter bar between prose and first callout (prose=%d filter=%d callout=%d)",
				proseIdx, filterIdx, calloutIdx)
		}
	})
}

func TestRender_FallbacksAndDefaults(t *testing.T) {
	t.Parallel()

	t.Run("empty document renders clean default shell", func(t *testing.T) {
		t.Parallel()

		res, valErrs, err := render.Render(t.Context(), spec.Document{}, nil)
		if err != nil || len(valErrs) > 0 {
			t.Fatalf("Render() failed: valErrs=%v err=%v", valErrs, err)
		}

		assertValidZeroJSHTML(t, res.HTML)
		out := string(res.HTML)
		if !strings.Contains(out, `<html lang="en" data-accent="orange">`) {
			t.Errorf("expected default orange accent attribute on <html>")
		}
		if !strings.Contains(out, `<fieldset class="braid-theme-toggle">`) {
			t.Errorf("expected zero-JS theme toggle in hero even without chapters")
		}
		if !strings.Contains(out, `<title>Walkthrough</title>`) {
			t.Errorf("expected default title fallback")
		}
		if strings.Contains(out, `<nav class="braid-chapter-nav"`) {
			t.Errorf("expected chapter nav bar to be omitted when no chapters exist")
		}
	})

	t.Run("explicit accent emits data-accent and missing title falls back to first chapter", func(t *testing.T) {
		t.Parallel()

		doc := spec.Document{
			Frontmatter: spec.Frontmatter{
				Accent:  spec.AccentColorGreen,
				Metrics: []spec.Metric{{Label: "Packages", Value: "5"}},
			},
			Chapters: []spec.Chapter{
				{
					Number: 1,
					ID:     "pipeline-overview",
					Title:  "Pipeline Overview",
					Nodes:  []spec.Node{&spec.MarkdownBlock{Source: "Hello."}},
				},
			},
		}

		res, valErrs, err := render.Render(t.Context(), doc, nil)
		if err != nil || len(valErrs) > 0 {
			t.Fatalf("Render() failed: valErrs=%v err=%v", valErrs, err)
		}

		assertValidZeroJSHTML(t, res.HTML)
		out := string(res.HTML)
		if !strings.Contains(out, `<html lang="en" data-accent="green">`) {
			t.Errorf("expected data-accent=green on <html>")
		}
		if !strings.Contains(out, `<title>Pipeline Overview</title>`) {
			t.Errorf("expected first chapter title fallback in <title>")
		}
		if !strings.Contains(out, `data-tone="neutral"`) {
			t.Errorf("expected empty metric tone to default to neutral")
		}
		if !strings.Contains(out, `<nav class="braid-chapter-nav" aria-label="Chapters">`) {
			t.Errorf("expected top chapter nav bar when chapters exist")
		}
		if !strings.Contains(out, `<span class="braid-chapter-eyebrow" aria-hidden="true">Chapter 01</span>`) {
			t.Errorf("expected styled chapter eyebrow pill")
		}
	})
}

func TestRender_IDSanitizationAndCollisionSafety(t *testing.T) {
	t.Parallel()

	doc := spec.Document{
		Frontmatter: spec.Frontmatter{
			Title:    `Walkthrough <script>alert(1)</script>`,
			Subtitle: `Sub "quoted" & <img src=x onerror=alert(1)>`,
			Metrics: []spec.Metric{
				{Label: `<b>Metric</b>`, Value: `100%`, Tone: spec.MetricTonePositive},
			},
		},
		IntroNodes: []spec.Node{
			&spec.DiagramBlock{
				BlockIndex: 1,
				SourceLine: 5,
				Source:     "a: {style.shadow: true}\na -> b",
			},
		},
		Chapters: []spec.Chapter{
			{
				Number: 1,
				ID:     "braid-main", // collides with reserved <main id="braid-main">
				Title:  `Reserved <script>Collision</script>`,
				Nodes: []spec.Node{
					&spec.MarkdownBlock{
						Source: "Auto <data:image/png;base64,iVBOR> and ![tracker](https://evil.example/px.png).",
					},
					&spec.DiagramBlock{
						BlockIndex: 2,
						SourceLine: 15,
						Source:     "x -> y",
					},
				},
			},
			{
				Number: 2,
				ID:     "d2-zoom-2", // collides with the second diagram's popover ID
				Title:  "Diagram Popover Collision",
				Nodes:  []spec.Node{&spec.MarkdownBlock{Source: "No collision."}},
			},
			{
				Number: 3,
				ID:     "my chapter <bad id>", // spaces and HTML chars must be slug-sanitized
				Title:  "Adversarial ID",
				Nodes:  []spec.Node{&spec.MarkdownBlock{Source: "Sanitized."}},
			},
			{
				Number: 4,
				ID:     "braid-d2-1-inline-shadow-filter", // collides with D2 internal SVG <filter id>
				Title:  "SVG Internal ID Collision",
				Nodes:  []spec.Node{&spec.MarkdownBlock{Source: "Still unique."}},
			},
		},
	}

	res, valErrs, err := render.Render(t.Context(), doc, nil)
	if err != nil || len(valErrs) > 0 {
		t.Fatalf("Render() failed: valErrs=%v err=%v", valErrs, err)
	}

	assertValidZeroJSHTML(t, res.HTML)
	body := htmlBody(t, string(res.HTML))
	for _, want := range []string{
		`id="d2-zoom-1"`,
		`id="d2-zoom-2"`,
		`id="braid-main-2"`,
		`id="d2-zoom-2-2"`,
		`id="my-chapter-bad-id"`,
		`href="#my-chapter-bad-id"`,
		`id="braid-d2-1-inline-shadow-filter-2"`,
		`&lt;script&gt;alert(1)&lt;/script&gt;`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing expected sanitized/unique markup %s", want)
		}
	}
	for _, forbidden := range []string{`<img`, `evil.example`, `href="data:`} {
		if strings.Contains(strings.ToLower(body), forbidden) {
			t.Errorf("rendered body unexpectedly contains %q", forbidden)
		}
	}
}

func TestRender_AccumulatesAllValidationErrorsInOnePass(t *testing.T) {
	t.Parallel()

	reader := stubSnippetReader{
		errs: map[string]error{
			"missing.go": fmt.Errorf("missing.go: %w", os.ErrNotExist),
			"small.go":   fmt.Errorf("small.go lines 1-50 exceed file length (5 lines): %w", resolver.ErrLineOutOfRange),
		},
	}

	doc := spec.Document{
		Frontmatter: spec.Frontmatter{Title: "Broken Doc"},
		IntroNodes: []spec.Node{
			&spec.DiagramBlock{
				BlockIndex: 1,
				SourceLine: 10,
				Source:     `a -> "unclosed`,
			},
		},
		Chapters: []spec.Chapter{
			{
				Number: 1,
				ID:     "broken",
				Title:  "Broken Chapter",
				Nodes: []spec.Node{
					&spec.SnippetBlock{
						BlockIndex: 2,
						SourceLine: 20,
						File:       "missing.go",
						Lines:      "1-3",
						StartLine:  1,
						EndLine:    3,
					},
					&spec.SnippetBlock{
						BlockIndex: 3,
						SourceLine: 30,
						File:       "small.go",
						Lines:      "1-50",
						StartLine:  1,
						EndLine:    50,
					},
				},
			},
		},
	}

	res, valErrs, err := render.Render(t.Context(), doc, reader)
	if err != nil {
		t.Fatalf("Render() unexpected runtime error: %v", err)
	}
	if len(res.HTML) != 0 {
		t.Errorf("expected empty HTML when validation errors occur, got %d bytes", len(res.HTML))
	}
	if len(valErrs) != 3 {
		t.Fatalf("expected 3 accumulated validation errors, got %d:\n%s", len(valErrs), valErrs.Error())
	}

	gotTypes := []string{valErrs[0].BlockType, valErrs[1].BlockType, valErrs[2].BlockType}
	wantTypes := []string{"d2", "snippet", "snippet"}
	if diff := cmp.Diff(wantTypes, gotTypes); diff != "" {
		t.Errorf("validation error block types mismatch (-want +got):\n%s", diff)
	}
}

func TestRender_RuntimeErrors(t *testing.T) {
	t.Parallel()

	t.Run("nil context", func(t *testing.T) {
		t.Parallel()
		//nolint:staticcheck // Intentionally testing nil context guard.
		_, _, err := render.Render(nil, spec.Document{}, nil)
		if err == nil {
			t.Fatal("expected error for nil context")
		}
	})

	t.Run("canceled context", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		_, _, err := render.Render(ctx, spec.Document{}, nil)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	})

	t.Run("invalid accent color", func(t *testing.T) {
		t.Parallel()
		doc := spec.Document{
			Frontmatter: spec.Frontmatter{
				Accent: spec.AccentColor("magenta"),
			},
		}
		_, _, err := render.Render(t.Context(), doc, nil)
		if err == nil {
			t.Fatal("expected error for invalid accent color")
		}
	})

	t.Run("invalid metric tone", func(t *testing.T) {
		t.Parallel()
		doc := spec.Document{
			Frontmatter: spec.Frontmatter{
				Metrics: []spec.Metric{{Label: "X", Value: "1", Tone: spec.MetricTone("bogus")}},
			},
		}
		_, _, err := render.Render(t.Context(), doc, nil)
		if err == nil {
			t.Fatal("expected error for invalid metric tone")
		}
	})

	t.Run("nil node", func(t *testing.T) {
		t.Parallel()
		doc := spec.Document{
			IntroNodes: []spec.Node{nil},
		}
		_, _, err := render.Render(t.Context(), doc, nil)
		if err == nil {
			t.Fatal("expected error for nil node")
		}
	})
}

func TestEmbeddedStyleCSS_SafeAndOffline(t *testing.T) {
	t.Parallel()

	css := assets.StyleCSS
	if strings.TrimSpace(css) == "" {
		t.Fatal("embedded StyleCSS is empty")
	}

	lower := strings.ToLower(css)
	for _, forbidden := range []string{"</style", "<script", "@import", "url(", "image-set("} {
		if strings.Contains(lower, forbidden) {
			t.Errorf("embedded style.css contains disallowed sequence %q", forbidden)
		}
	}
}

func assertValidZeroJSHTML(t *testing.T, docBytes []byte) {
	t.Helper()

	root, err := html.Parse(bytes.NewReader(docBytes))
	if err != nil {
		t.Fatalf("parse rendered HTML: %v", err)
	}

	seenIDs := make(map[string]bool)
	var idRefs []string

	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			tag := strings.ToLower(n.Data)
			switch tag {
			case "script", "iframe", "object", "embed", "link", "base":
				t.Errorf("rendered HTML contains forbidden <%s> element", tag)
			}

			for _, attr := range n.Attr {
				key := strings.ToLower(attr.Key)
				val := attr.Val
				if len(key) > 2 && strings.HasPrefix(key, "on") {
					t.Errorf("rendered HTML contains forbidden inline event handler %q on <%s>", attr.Key, n.Data)
				}
				if tag == "meta" && key == "http-equiv" && strings.EqualFold(strings.TrimSpace(val), "refresh") {
					t.Errorf("rendered HTML contains forbidden <meta http-equiv=%q>", val)
				}
				switch key {
				case "id":
					if val == "" {
						continue
					}
					if strings.IndexFunc(val, unicode.IsSpace) != -1 {
						t.Errorf("rendered HTML contains whitespace in id %q on <%s>", val, n.Data)
					}
					if seenIDs[val] {
						t.Errorf("rendered HTML contains duplicate element id %q", val)
					}
					seenIDs[val] = true
				case "aria-labelledby":
					for ref := range strings.FieldsSeq(val) {
						idRefs = append(idRefs, ref)
					}
				case "popovertarget":
					if val != "" {
						idRefs = append(idRefs, val)
					}
				case "href", "xlink:href", "src", "action", "formaction":
					trimmed := strings.ToLower(strings.TrimSpace(val))
					for _, bad := range []string{"javascript:", "vbscript:", "data:"} {
						if strings.HasPrefix(trimmed, bad) {
							t.Errorf("rendered HTML contains forbidden URL scheme %q in %s on <%s>", val, attr.Key, n.Data)
						}
					}
					if tag == "a" && key == "href" && strings.HasPrefix(val, "#") && len(val) > 1 {
						idRefs = append(idRefs, val[1:])
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)

	for _, ref := range idRefs {
		if !seenIDs[ref] {
			t.Errorf("rendered HTML contains broken internal reference to missing id %q", ref)
		}
	}
}

func htmlBody(t *testing.T, doc string) string {
	t.Helper()

	_, body, ok := strings.Cut(doc, "<body>")
	if !ok {
		t.Fatalf("rendered HTML missing <body> tag")
	}
	return body
}

func findTestRepoRoot(t *testing.T) string {
	t.Helper()

	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("get working directory: %v", err)
	}
	root, err := resolver.FindRoot(wd)
	if err != nil {
		t.Fatalf("find repo root from %q: %v", wd, err)
	}
	return root
}

type stubSnippetReader struct {
	errs map[string]error
}

func (s stubSnippetReader) ReadSlice(relPath string, _, _ int) (resolver.SliceResult, error) {
	if err, ok := s.errs[relPath]; ok {
		return resolver.SliceResult{}, err
	}
	return resolver.SliceResult{}, fmt.Errorf("%q: %w", relPath, os.ErrNotExist)
}

func TestRender_CompareBlockCountsAndNoCalloutFilter(t *testing.T) {
	t.Parallel()

	repoRoot := findTestRepoRoot(t)
	fileResolver, err := resolver.NewFileResolver(repoRoot)
	if err != nil {
		t.Fatalf("create file resolver: %v", err)
	}

	doc := spec.Document{
		Frontmatter: spec.Frontmatter{Title: "Compare Integration"},
		Chapters: []spec.Chapter{
			{
				Number: 1,
				ID:     "patterns",
				Title:  "Patterns",
				Nodes: []spec.Node{
					&spec.CompareBlock{
						BlockIndex: 1,
						SourceLine: 5,
						Title:      "Half-Up Rounding",
						Before: spec.CompareSide{
							Title: "Naive",
							Lang:  "go",
							Code:  "tax := int64(float64(net) * 0.19)\n",
						},
						After: spec.CompareSide{
							Title:     "Actual",
							File:      "testdata/sample-src/invoice.go",
							Lines:     "76-81",
							StartLine: 76,
							EndLine:   81,
							Highlight: []int{80},
						},
						Why: "Integer basis points eliminate float drift.",
					},
					&spec.CalloutBlock{
						BlockIndex: 2,
						SourceLine: 20,
						Severity:   spec.CalloutSeverityWarning,
						Title:      "Single warning",
						Body:       "Only one callout severity exists in this chapter.",
					},
				},
			},
		},
	}

	res, valErrs, err := render.Render(t.Context(), doc, fileResolver)
	if err != nil {
		t.Fatalf("Render() unexpected error: %v", err)
	}
	if len(valErrs) > 0 {
		t.Fatalf("Render() unexpected validation errors:\n%s", valErrs.Error())
	}

	if res.BlockCount != 2 || res.SnippetCount != 1 {
		t.Errorf("Render() counts = (blocks=%d, snippets=%d), want (2, 1)", res.BlockCount, res.SnippetCount)
	}

	assertValidZeroJSHTML(t, res.HTML)
	body := htmlBody(t, string(res.HTML))
	if strings.Contains(body, `braid-callout-filter`) {
		t.Errorf("compare why bar unexpectedly triggered callout filter bar")
	}
	if !strings.Contains(body, `braid-compare-why`) || !strings.Contains(body, `roundHalfUpBP`) {
		t.Errorf("rendered HTML missing expected compare panel or resolved file slice")
	}
}

func TestRender_DiagramFontHoistingAcrossMultipleDiagrams(t *testing.T) {
	t.Parallel()

	doc := spec.Document{
		Frontmatter: spec.Frontmatter{
			Title:  "Multi-Diagram Fonts",
			Accent: spec.AccentColorTeal,
		},
		Chapters: []spec.Chapter{
			{
				Number: 1,
				ID:     "first",
				Title:  "First Diagram",
				Nodes: []spec.Node{
					&spec.DiagramBlock{
						BlockIndex: 1,
						SourceLine: 10,
						Source: strings.Join([]string{
							`alpha: "Alpha Entry" { class: entry }`,
							`beta: "Beta Core" { class: core }`,
							`alpha -> beta: "request"`,
						}, "\n"),
					},
				},
			},
			{
				Number: 2,
				ID:     "second",
				Title:  "Second Diagram",
				Nodes: []spec.Node{
					&spec.DiagramBlock{
						BlockIndex: 2,
						SourceLine: 25,
						Source: strings.Join([]string{
							`zebra: "Zebra Queue" { class: aux }`,
							`vault: "Vault DB" { class: store }`,
							`zebra -> vault: "persist" { class: async }`,
						}, "\n"),
					},
				},
			},
		},
	}

	res, valErrs, err := render.Render(t.Context(), doc, nil)
	if err != nil {
		t.Fatalf("Render() unexpected error: %v", err)
	}
	if len(valErrs) > 0 {
		t.Fatalf("Render() unexpected validation errors:\n%s", valErrs.Error())
	}

	assertValidZeroJSHTML(t, res.HTML)
	out := string(res.HTML)
	head, body, ok := strings.Cut(out, "<body>")
	if !ok {
		t.Fatal("rendered HTML missing <body>")
	}

	// Zero @font-face declarations should remain inside individual <svg> elements in <body>.
	if strings.Contains(body, "@font-face") {
		t.Errorf("expected zero @font-face declarations in <body>, found %d", strings.Count(body, "@font-face"))
	}

	// Each used standard weight (regular, bold) must be emitted exactly once in <head>
	// across both diagrams and both inline/zoom views.
	if got := strings.Count(head, "@font-face{font-family:braid-d2-font-regular;"); got != 1 {
		t.Errorf("regular @font-face count in <head> = %d, want 1", got)
	}
	if got := strings.Count(head, "@font-face{font-family:braid-d2-font-bold;"); got != 1 {
		t.Errorf("bold @font-face count in <head> = %d, want 1", got)
	}
	if !strings.Contains(body, "font-family:braid-d2-font-regular") || !strings.Contains(body, "font-family:braid-d2-font-bold") {
		t.Errorf("expected SVG styles in <body> to reference hoisted braid-d2-font-* families")
	}

	// Verify deterministic output across repeated renders.
	res2, _, err := render.Render(t.Context(), doc, nil)
	if err != nil {
		t.Fatalf("second Render() error: %v", err)
	}
	if diff := cmp.Diff(string(res.HTML), string(res2.HTML)); diff != "" {
		t.Errorf("multi-diagram Render() is not deterministic (-first +second):\n%s", diff)
	}
}

func TestRender_FeatureGatedCSS(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		doc          spec.Document
		wantBlocks   int
		wantInHead   []string
		absentInHead []string
	}{
		{
			name: "prose-only omits unused block and syntax CSS",
			doc: spec.Document{
				Frontmatter: spec.Frontmatter{Title: "Prose Only"},
				IntroNodes: []spec.Node{
					&spec.MarkdownBlock{Source: "Plain paragraph with `inline` code."},
				},
			},
			wantInHead: []string{".braid-prose{", ".braid-file-pill{"},
			absentInHead: []string{
				".braid-cards-grid{",
				".braid-steps-list{",
				".braid-callout{",
				".braid-chart-ring{",
				".braid-snippet{",
				".braid-compare{",
				".braid-accordion-item{",
				".braid-schema-table{",
				".braid-diagram-popover",
				"pre.chroma{",
			},
		},
		{
			name: "prose with table keeps table scrollbar fallback without syntax CSS",
			doc: spec.Document{
				Frontmatter: spec.Frontmatter{Title: "Prose Table"},
				IntroNodes: []spec.Node{
					&spec.MarkdownBlock{Source: "| A | B |\n| --- | --- |\n| 1 | 2 |"},
				},
			},
			wantInHead:   []string{".braid-prose{", ".braid-table-wrap::-webkit-scrollbar{"},
			absentInHead: []string{"pre.chroma{", ".braid-snippet{", ".braid-diagram-popover"},
		},
		{
			name: "prose with code fence includes syntax CSS without snippet CSS",
			doc: spec.Document{
				Frontmatter: spec.Frontmatter{Title: "Prose Code"},
				IntroNodes: []spec.Node{
					&spec.MarkdownBlock{Source: "```go\npackage main\n```"},
				},
			},
			wantInHead:   []string{".braid-prose{", "pre.chroma{"},
			absentInHead: []string{".braid-snippet{", ".braid-compare{", ".braid-diagram-popover"},
		},
		{
			name: "callout without code omits syntax CSS while keeping prose CSS",
			doc: spec.Document{
				Frontmatter: spec.Frontmatter{Title: "Plain Callout"},
				IntroNodes: []spec.Node{
					&spec.CalloutBlock{
						Severity: spec.CalloutSeverityInfo,
						Title:    "Note",
						Body:     "Plain markdown with `inline` code.",
					},
				},
			},
			wantInHead:   []string{".braid-callout{", ".braid-prose{"},
			absentInHead: []string{"pre.chroma{", ".braid-snippet{", ".braid-diagram-popover"},
		},
		{
			name: "callout pulls prose CSS and only pulls syntax CSS when body has code block",
			doc: spec.Document{
				Frontmatter: spec.Frontmatter{Title: "Callout Code"},
				IntroNodes: []spec.Node{
					&spec.CalloutBlock{
						Severity: spec.CalloutSeverityWarning,
						Title:    "Watch out",
						Body:     "Example:\n\n```sh\nrm -rf /tmp/x\n```",
					},
				},
			},
			wantInHead:   []string{".braid-callout{", ".braid-prose{", "pre.chroma{"},
			absentInHead: []string{".braid-diagram-popover", ".braid-chart-ring{", ".braid-snippet{", ".braid-accordion-item{"},
		},
		{
			name: "accordion pulls accordion and prose CSS without syntax when body has no code fence",
			doc: spec.Document{
				Frontmatter: spec.Frontmatter{Title: "Accordion Plain"},
				IntroNodes: []spec.Node{
					&spec.AccordionBlock{
						Title: "Invariants",
						Items: []spec.AccordionItem{{
							Title: "Why totals use int64 cents",
							Body:  "Avoids binary floating-point rounding drift.",
						}},
					},
				},
			},
			wantBlocks:   1,
			wantInHead:   []string{".braid-accordion-item{", ".braid-prose{"},
			absentInHead: []string{"pre.chroma{", ".braid-callout{", ".braid-snippet{", ".braid-diagram-popover"},
		},
		{
			name: "accordion pulls prose code-block syntax CSS when body includes a fenced code block",
			doc: spec.Document{
				Frontmatter: spec.Frontmatter{Title: "Accordion Code"},
				IntroNodes: []spec.Node{
					&spec.AccordionBlock{
						Items: []spec.AccordionItem{{
							Title: "Reproducing locally",
							Body:  "Run:\n\n```sh\ngo test -race ./...\n```",
						}},
					},
				},
			},
			wantBlocks:   1,
			wantInHead:   []string{".braid-accordion-item{", ".braid-prose{", ".braid-prose pre.chroma{"},
			absentInHead: []string{".braid-callout{", ".braid-diagram-popover", ".braid-chart-ring{", ".braid-snippet{"},
		},
		{
			name: "cards-only keeps shared file-pill and inline-code styles without prose partial",
			doc: spec.Document{
				Frontmatter: spec.Frontmatter{Title: "Cards Only"},
				IntroNodes: []spec.Node{
					&spec.CardsBlock{
						Items: []spec.CardItem{{
							Title:   "Router",
							File:    "cmd/main.go",
							Summary: "Dispatches `build` and `validate`.",
						}},
					},
				},
			},
			wantInHead:   []string{".braid-cards-grid{", ".braid-file-pill{"},
			absentInHead: []string{".braid-prose{", ".braid-diagram-popover", ".braid-chart-ring{", "pre.chroma{"},
		},
		{
			name: "steps chart compare and diagram enable only their own partials",
			doc: spec.Document{
				Frontmatter: spec.Frontmatter{Title: "Mixed Blocks"},
				IntroNodes: []spec.Node{
					&spec.StepsBlock{
						Items: []spec.StepItem{{Title: "Step 1", Detail: "Do thing"}},
					},
					&spec.ChartBlock{
						Type:  spec.ChartTypeBar,
						Items: []spec.ChartItem{{Label: "A", Value: new(10.0)}},
					},
					&spec.CompareBlock{
						Before: spec.CompareSide{Title: "Old", Lang: "go", Code: "x := 1"},
						After:  spec.CompareSide{Title: "New", Lang: "go", Code: "x := 2"},
					},
					&spec.DiagramBlock{
						BlockIndex: 1,
						SourceLine: 1,
						Source:     "a -> b",
					},
				},
			},
			wantInHead: []string{
				".braid-steps-list{",
				".braid-chart-ring{",
				".braid-compare{",
				".braid-diagram-popover",
				"pre.chroma{",
			},
			absentInHead: []string{
				".braid-prose{",
				".braid-cards-grid{",
				".braid-callout{",
				".braid-snippet{",
				".braid-accordion-item{",
				".braid-schema-table{",
			},
		},
		{
			name: "schema without foreign keys or note enables only schema CSS",
			doc: spec.Document{
				Frontmatter: spec.Frontmatter{Title: "Flat Schema"},
				IntroNodes: []spec.Node{
					&spec.SchemaBlock{
						Title: "Settings",
						Tables: []spec.SchemaTable{
							{
								Name:    "settings",
								Role:    spec.SchemaTableRoleLookup,
								Columns: []spec.SchemaColumn{{Name: "key", Type: "TEXT", PK: true}},
							},
						},
					},
				},
			},
			wantBlocks:   1,
			wantInHead:   []string{".braid-schema-table{"},
			absentInHead: []string{".braid-diagram-popover", ".braid-prose{", "pre.chroma{", ".braid-accordion-item{"},
		},
		{
			name: "schema with foreign keys and note enables schema, diagram, and prose CSS",
			doc: spec.Document{
				Frontmatter: spec.Frontmatter{Title: "Relational Schema"},
				IntroNodes: []spec.Node{
					&spec.SchemaBlock{
						Title: "Data Model",
						Tables: []spec.SchemaTable{
							{
								Name:    "users",
								Role:    spec.SchemaTableRoleAuth,
								Columns: []spec.SchemaColumn{{Name: "id", Type: "UUID", PK: true}},
							},
							{
								Name: "orders",
								Role: spec.SchemaTableRoleDomain,
								Columns: []spec.SchemaColumn{
									{Name: "id", Type: "SERIAL", PK: true},
									{Name: "user_id", Type: "UUID", FK: "users.id"},
								},
							},
						},
						Note: "Enforced with `ON DELETE CASCADE`.",
					},
				},
			},
			wantBlocks:   1,
			wantInHead:   []string{".braid-schema-table{", ".braid-diagram-popover", ".braid-prose{"},
			absentInHead: []string{"pre.chroma{", ".braid-cards-grid{", ".braid-accordion-item{"},
		},
		{
			name: "schema note with fenced code block enables syntax CSS",
			doc: spec.Document{
				Frontmatter: spec.Frontmatter{Title: "Schema Note Code"},
				IntroNodes: []spec.Node{
					&spec.SchemaBlock{
						Tables: []spec.SchemaTable{
							{
								Name:    "events",
								Role:    spec.SchemaTableRoleLog,
								Columns: []spec.SchemaColumn{{Name: "id", Type: "BIGSERIAL", PK: true}},
							},
						},
						Note: "Trigger:\n\n```sql\nCREATE TRIGGER set_updated_at BEFORE UPDATE ON events;\n```",
					},
				},
			},
			wantBlocks:   1,
			wantInHead:   []string{".braid-schema-table{", ".braid-prose{", ".braid-prose pre.chroma{"},
			absentInHead: []string{".braid-diagram-popover", ".braid-cards-grid{", ".braid-accordion-item{", ".braid-transform-stage{"},
		},
		{
			name: "row-only transform without note enables only transform CSS",
			doc: spec.Document{
				Frontmatter: spec.Frontmatter{Title: "Row Transform"},
				IntroNodes: []spec.Node{
					&spec.TransformBlock{
						Title: "Pipeline",
						Stages: []spec.TransformStage{
							{Title: "Input", Rows: []spec.TransformRow{{Label: "a", Value: "1"}, {Label: "noise", Pruned: true}}},
							{Title: "Output", Rows: []spec.TransformRow{{Label: "b", Value: "2"}}},
						},
					},
				},
			},
			wantBlocks:   1,
			wantInHead:   []string{".braid-transform-stage{"},
			absentInHead: []string{"pre.chroma{", ".braid-prose{", ".braid-schema-table{", ".braid-diagram-popover"},
		},
		{
			name: "transform with inline code and note enables transform, syntax, and prose CSS",
			doc: spec.Document{
				Frontmatter: spec.Frontmatter{Title: "Code Transform"},
				IntroNodes: []spec.Node{
					&spec.TransformBlock{
						Stages: []spec.TransformStage{
							{Title: "Input", Rows: []spec.TransformRow{{Label: "raw"}}},
							{Title: "JSON", Lang: "json", Code: `{"ok": true}`},
						},
						Note: "Verified by unit tests.",
					},
				},
			},
			wantBlocks:   1,
			wantInHead:   []string{".braid-transform-stage{", "pre.chroma{", ".braid-prose{"},
			absentInHead: []string{".braid-schema-table{", ".braid-diagram-popover", ".braid-accordion-item{"},
		},
		{
			name: "row-only transform whose note contains fenced code enables syntax CSS",
			doc: spec.Document{
				Frontmatter: spec.Frontmatter{Title: "Transform Note Code"},
				IntroNodes: []spec.Node{
					&spec.TransformBlock{
						Stages: []spec.TransformStage{
							{Title: "Input", Rows: []spec.TransformRow{{Label: "a", Value: "1"}}},
							{Title: "Output", Rows: []spec.TransformRow{{Label: "b", Value: "2"}}},
						},
						Note: "Fixture:\n\n```sh\ngo test ./...\n```",
					},
				},
			},
			wantBlocks:   1,
			wantInHead:   []string{".braid-transform-stage{", ".braid-prose{", ".braid-prose pre.chroma{"},
			absentInHead: []string{".braid-schema-table{", ".braid-diagram-popover", ".braid-accordion-item{", ".braid-scenario-frame{"},
		},
		{
			name: "readout-only scenario without chart, body, note, or code enables only scenario CSS",
			doc: spec.Document{
				Frontmatter: spec.Frontmatter{Title: "Readout Scenario"},
				IntroNodes: []spec.Node{
					&spec.ScenarioBlock{
						Title: "Modes",
						Scenarios: []spec.ScenarioItem{
							{Label: "Fast", Readouts: []spec.ScenarioReadout{{Label: "p99", Value: "8ms"}}},
							{Label: "Safe", Readouts: []spec.ScenarioReadout{{Label: "p99", Value: "24ms"}}},
						},
					},
				},
			},
			wantBlocks:   1,
			wantInHead:   []string{".braid-scenario-frame{"},
			absentInHead: []string{".braid-chart-ring{", ".braid-prose{", "pre.chroma{", ".braid-transform-stage{"},
		},
		{
			name: "scenario with chart, body, and inline code enables scenario, chart, prose, and syntax CSS",
			doc: spec.Document{
				Frontmatter: spec.Frontmatter{Title: "Full Scenario"},
				IntroNodes: []spec.Node{
					&spec.ScenarioBlock{
						Scenarios: []spec.ScenarioItem{
							{
								Label: "Split",
								Body:  "Shares costs evenly.",
								Chart: &spec.ChartBlock{
									Type:  spec.ChartTypeDonut,
									Items: []spec.ChartItem{{Label: "Alex", Value: new(5.0)}, {Label: "Maya", Value: new(5.0)}},
								},
								Lang: "sql",
								Code: "SELECT 1;",
							},
							{
								Label: "Single",
								Body:  "Single owner.",
							},
						},
					},
				},
			},
			wantBlocks:   1,
			wantInHead:   []string{".braid-scenario-frame{", ".braid-chart-ring{", ".braid-prose{", "pre.chroma{"},
			absentInHead: []string{".braid-diagram-popover", ".braid-schema-table{", ".braid-transform-stage{"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			res, valErrs, err := render.Render(t.Context(), tc.doc, nil)
			if err != nil || len(valErrs) > 0 {
				t.Fatalf("Render() failed: valErrs=%v err=%v", valErrs, err)
			}
			assertValidZeroJSHTML(t, res.HTML)
			if tc.wantBlocks > 0 && res.BlockCount != tc.wantBlocks {
				t.Errorf("BlockCount = %d, want %d", res.BlockCount, tc.wantBlocks)
			}

			head, _, ok := strings.Cut(string(res.HTML), "<body>")
			if !ok {
				t.Fatal("rendered HTML missing <body>")
			}
			for _, want := range tc.wantInHead {
				if !strings.Contains(head, want) {
					t.Errorf("<head> CSS missing expected rule %q", want)
				}
			}
			for _, absent := range tc.absentInHead {
				if strings.Contains(head, absent) {
					t.Errorf("<head> CSS unexpectedly included unused selector %q", absent)
				}
			}
		})
	}
}

func TestRender_SchemaSharesDiagramIDsAndHoistedFonts(t *testing.T) {
	t.Parallel()

	doc := spec.Document{
		Frontmatter: spec.Frontmatter{Title: "Diagram + Schema", Accent: spec.AccentColorGreen},
		IntroNodes: []spec.Node{
			&spec.DiagramBlock{
				BlockIndex: 1,
				SourceLine: 1,
				Source:     "a.class: entry\nb.class: core\na -> b: calls",
			},
			&spec.SchemaBlock{
				BlockIndex: 2,
				SourceLine: 10,
				Title:      "Persistence",
				Tables: []spec.SchemaTable{
					{
						Name:    "users",
						Role:    spec.SchemaTableRoleAuth,
						Columns: []spec.SchemaColumn{{Name: "id", Type: "UUID", PK: true}},
					},
					{
						Name: "purchases",
						Role: spec.SchemaTableRoleDomain,
						Columns: []spec.SchemaColumn{
							{Name: "id", Type: "SERIAL", PK: true},
							{Name: "user_id", Type: "UUID", FK: "users.id"},
						},
					},
				},
			},
		},
	}

	res, valErrs, err := render.Render(t.Context(), doc, nil)
	if err != nil || len(valErrs) > 0 {
		t.Fatalf("Render() failed: valErrs=%v err=%v", valErrs, err)
	}
	assertValidZeroJSHTML(t, res.HTML)

	if res.BlockCount != 2 || res.DiagramCount != 2 {
		t.Errorf("counts = (blocks=%d, diagrams=%d), want (2, 2)", res.BlockCount, res.DiagramCount)
	}

	head, body, ok := strings.Cut(string(res.HTML), "<body>")
	if !ok {
		t.Fatal("rendered HTML missing <body>")
	}
	if strings.Contains(body, "@font-face") {
		t.Errorf("expected zero @font-face declarations in <body>")
	}
	if got := strings.Count(head, "@font-face{font-family:braid-d2-font-regular;"); got != 1 {
		t.Errorf("regular @font-face count in <head> = %d, want 1", got)
	}
	if !strings.Contains(body, `id="d2-zoom-1"`) || !strings.Contains(body, `id="d2-zoom-2"`) {
		t.Errorf("expected distinct popover IDs d2-zoom-1 and d2-zoom-2 across d2 and schema blocks")
	}
}

func TestRender_TransformSnippetCountsAndZeroJS(t *testing.T) {
	t.Parallel()

	repoRoot := findTestRepoRoot(t)
	fileResolver, err := resolver.NewFileResolver(repoRoot)
	if err != nil {
		t.Fatalf("create file resolver: %v", err)
	}

	doc := spec.Document{
		Frontmatter: spec.Frontmatter{Title: "Transform Integration"},
		IntroNodes: []spec.Node{
			&spec.TransformBlock{
				BlockIndex: 1,
				SourceLine: 4,
				Title:      "Invoice Flow",
				Stages: []spec.TransformStage{
					{
						Title: "Input",
						Rows:  []spec.TransformRow{{Label: "qty", Value: "2"}},
					},
					{
						Title: "Model",
						Snippet: &spec.SnippetRef{
							File:      "testdata/sample-src/invoice.go",
							Lines:     "1-5",
							StartLine: 1,
							EndLine:   5,
						},
					},
				},
			},
		},
	}

	res, valErrs, err := render.Render(t.Context(), doc, fileResolver)
	if err != nil || len(valErrs) > 0 {
		t.Fatalf("Render() failed: valErrs=%v err=%v", valErrs, err)
	}
	assertValidZeroJSHTML(t, res.HTML)

	if res.BlockCount != 1 || res.SnippetCount != 1 {
		t.Errorf("counts = (blocks=%d, snippets=%d), want (1, 1)", res.BlockCount, res.SnippetCount)
	}
	head, _, ok := strings.Cut(string(res.HTML), "<body>")
	if !ok {
		t.Fatal("rendered HTML missing <body>")
	}
	for _, want := range []string{".braid-transform-stage{", "pre.chroma{"} {
		if !strings.Contains(head, want) {
			t.Errorf("<head> missing %q", want)
		}
	}
}

func TestRender_MultipleScenariosUseDistinctRadioGroupsAndResolveSnippets(t *testing.T) {
	t.Parallel()

	repoRoot := findTestRepoRoot(t)
	fileResolver, err := resolver.NewFileResolver(repoRoot)
	if err != nil {
		t.Fatalf("NewFileResolver() error: %v", err)
	}

	doc := spec.Document{
		Frontmatter: spec.Frontmatter{Title: "Scenario Integration"},
		IntroNodes: []spec.Node{
			&spec.ScenarioBlock{
				BlockIndex: 1,
				SourceLine: 4,
				Title:      "First Switcher",
				Scenarios: []spec.ScenarioItem{
					{Label: "A", Body: "First option."},
					{
						Label: "B",
						Snippet: &spec.SnippetRef{
							File:      "testdata/sample-src/invoice.go",
							Lines:     "1-5",
							StartLine: 1,
							EndLine:   5,
						},
					},
				},
			},
			&spec.ScenarioBlock{
				BlockIndex: 2,
				SourceLine: 20,
				Title:      "Second Switcher",
				Scenarios: []spec.ScenarioItem{
					{Label: "X", Body: "X option."},
					{Label: "Y", Body: "Y option."},
				},
			},
		},
	}

	res, valErrs, err := render.Render(t.Context(), doc, fileResolver)
	if err != nil || len(valErrs) > 0 {
		t.Fatalf("Render() failed: valErrs=%v err=%v", valErrs, err)
	}
	assertValidZeroJSHTML(t, res.HTML)

	if res.BlockCount != 2 || res.SnippetCount != 1 {
		t.Errorf("counts = (blocks=%d, snippets=%d), want (2, 1)", res.BlockCount, res.SnippetCount)
	}
	body := string(res.HTML)
	for _, want := range []string{`name="braid-scen-1"`, `name="braid-scen-2"`, `testdata/sample-src/invoice.go`} {
		if !strings.Contains(body, want) {
			t.Errorf("HTML missing %q", want)
		}
	}
}

func TestRender_ScenarioWithEmbeddedSVGCharts(t *testing.T) {
	t.Parallel()

	doc := spec.Document{
		Frontmatter: spec.Frontmatter{Title: "Scenario SVG Charts"},
		IntroNodes: []spec.Node{
			&spec.ScenarioBlock{
				BlockIndex: 1,
				SourceLine: 4,
				Title:      "Scaling Modes",
				Scenarios: []spec.ScenarioItem{
					{
						Label: "Backoff",
						Chart: &spec.ChartBlock{
							Type:  spec.ChartTypeLine,
							Title: "Retry Delay",
							Unit:  "s",
							X:     []string{"1", "2", "3"},
							Series: []spec.ChartSeries{
								{Label: "Base", Values: []*float64{new(1.0), new(2.0), new(4.0)}},
								{Label: "Jitter", Values: []*float64{new(1.2), new(2.5), new(5.1)}},
							},
						},
					},
					{
						Label: "Tokens",
						Chart: &spec.ChartBlock{
							Type:  spec.ChartTypeGroupedBar,
							Title: "Arm Comparison",
							X:     []string{"Small", "Medium"},
							Series: []spec.ChartSeries{
								{Label: "Baseline", Values: []*float64{new(9000.0), new(12000.0)}},
								{Label: "Braid", Values: []*float64{new(2200.0), new(3000.0)}},
							},
						},
					},
				},
			},
		},
	}

	res, valErrs, err := render.Render(t.Context(), doc, nil)
	if err != nil || len(valErrs) > 0 {
		t.Fatalf("Render() failed: valErrs=%v err=%v", valErrs, err)
	}
	assertValidZeroJSHTML(t, res.HTML)

	out := string(res.HTML)
	head, _, ok := strings.Cut(out, "<body>")
	if !ok {
		t.Fatal("rendered HTML missing <body>")
	}
	for _, want := range []string{".braid-scenario-frame{", ".braid-chart-svg{"} {
		if !strings.Contains(head, want) {
			t.Errorf("<head> missing %q", want)
		}
	}
	for _, want := range []string{
		`class="braid-chart-svg-wrap" tabindex="0"`,
		`class="braid-chart-line-swatch"`,
		`class="braid-chart-bar-rect"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("body missing %q", want)
		}
	}
}
