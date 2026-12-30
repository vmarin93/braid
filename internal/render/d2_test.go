package render

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/net/html"

	"github.com/vmarin93/braid/internal/spec"
)

func TestRenderDiagramValidAndPopoverStructure(t *testing.T) {
	t.Parallel()

	block := &spec.DiagramBlock{
		BlockIndex: 1,
		SourceLine: 25,
		Source: strings.Join([]string{
			"direction: right",
			`req: "Calculate(key, items)"`,
			`cache: "c.seen[key]?" {shape: diamond}`,
			`hit: "Return cached *Invoice"`,
			`req -> cache`,
			`cache -> hit: "hit"`,
		}, "\n"),
	}

	gotHTML, valErrs, err := RenderDiagram(t.Context(), block, 1)
	if err != nil {
		t.Fatalf("RenderDiagram() unexpected error: %v", err)
	}
	if len(valErrs) > 0 {
		t.Fatalf("RenderDiagram() unexpected validation errors: %v", valErrs)
	}

	out := string(gotHTML)

	for _, want := range []string{
		`<figure class="braid-diagram" role="group" aria-label="Diagram 1">`,
		`popovertarget="d2-zoom-1"`,
		`popovertargetaction="show"`,
		`aria-label="Expand Diagram 1"`,
		`<div class="braid-diagram-canvas" tabindex="0"><svg`,
		`<dialog id="d2-zoom-1" class="braid-diagram-popover" popover="auto" aria-label="Expanded Diagram 1">`,
		`popovertarget="d2-zoom-1" popovertargetaction="hide"`,
		`<div class="braid-diagram-popover-canvas" tabindex="0"><svg`,
		`preserveAspectRatio="xMidYMid meet"`,
		`prefers-color-scheme:dark`,
		`@layer d2{`,
		`font-family:braid-d2-font-`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("RenderDiagram() output missing %q", want)
		}
	}

	// Standalone RenderDiagram hoists inline+zoom @font-face into one <style> inside
	// <figure> (no per-SVG @font-face duplication) and replaces NeutralDefault/DarkMauve.
	if count := strings.Count(out, "@font-face{font-family:braid-d2-font-regular;"); count != 1 {
		t.Errorf("expected 1 hoisted regular @font-face, got %d", count)
	}
	if _, afterCanvas, ok := strings.Cut(out, `<div class="braid-diagram-canvas"`); !ok || strings.Contains(afterCanvas, "@font-face") {
		t.Errorf("expected zero @font-face rules inside inline/zoom <svg> elements")
	}
	for _, oldThemeHex := range []string{"#0d32b2", "#cba6f7"} {
		if strings.Contains(strings.ToLower(out), oldThemeHex) {
			t.Errorf("RenderDiagram() still emitted old default theme color %q", oldThemeHex)
		}
	}

	// Untitled diagrams must not inject role="img" or <title>Diagram 1</title> on the SVG,
	// and output must never contain XML declarations, version attrs, scripts, or commandfor.
	for _, forbidden := range []string{
		`<?xml`,
		`data-d2-version`,
		`<script`,
		`commandfor=`,
		`onclick=`,
		`onload=`,
		`role="img"`,
		`<title`,
	} {
		if strings.Contains(strings.ToLower(out), forbidden) {
			t.Errorf("RenderDiagram() output contains forbidden token %q", forbidden)
		}
	}

	if count := strings.Count(out, `<svg xmlns="http://www.w3.org/2000/svg"`); count != 2 {
		t.Errorf("RenderDiagram() emitted %d root <svg> elements, want 2 (inline + popover)", count)
	}

	// Inline SVG pins Scale: 1.0 (intrinsic width/height so small diagrams don't over-magnify),
	// whereas the popover SVG uses Scale: -1.0 + Center (viewBox-only with xMidYMid meet).
	inlineOpen, afterInline, ok := strings.Cut(out, `<div class="braid-diagram-canvas" tabindex="0">`)
	_ = inlineOpen
	if !ok {
		t.Fatal("missing inline canvas wrapper")
	}
	inlineSVGTag, _, _ := strings.Cut(afterInline, ">")
	if !strings.Contains(inlineSVGTag, `width="`) || !strings.Contains(inlineSVGTag, `height="`) {
		t.Errorf("inline outer <svg> should emit intrinsic width/height (Scale: 1.0), got: %s", inlineSVGTag)
	}
	_, afterZoom, ok := strings.Cut(out, `<div class="braid-diagram-popover-canvas" tabindex="0">`)
	if !ok {
		t.Fatal("missing popover canvas wrapper")
	}
	zoomSVGTag, _, _ := strings.Cut(afterZoom, ">")
	if strings.Contains(zoomSVGTag, `width="`) || !strings.Contains(zoomSVGTag, `preserveAspectRatio="xMidYMid meet"`) {
		t.Errorf("popover outer <svg> should be centered viewBox-only (Scale: -1.0, Center: true), got: %s", zoomSVGTag)
	}
}

func TestRenderDiagramNoDuplicateIDsAndScopedStylesAcrossCopiesAndDiagrams(t *testing.T) {
	t.Parallel()

	// Exercise shadow-filter, fill-pattern overlays, gradients, arrows, and literal text
	// referencing "url(#shadow-filter)" to prove text nodes are never corrupted.
	src := strings.Join([]string{
		`a: "Use filter: url(#shadow-filter)" { style.shadow: true }`,
		`b: "Service B" { style.shadow: true; style.fill-pattern: dots }`,
		`c: "Gradient" { style.fill: "linear-gradient(#ff0000, #0000ff)" }`,
		`a -> b: "calls"`,
		`b -> c`,
	}, "\n")

	out1, valErrs, err := RenderDiagram(t.Context(), &spec.DiagramBlock{Source: src}, 1)
	if err != nil || len(valErrs) > 0 {
		t.Fatalf("RenderDiagram(1) failed: valErrs=%v err=%v", valErrs, err)
	}

	out2, valErrs, err := RenderDiagram(t.Context(), &spec.DiagramBlock{Source: src}, 2)
	if err != nil || len(valErrs) > 0 {
		t.Fatalf("RenderDiagram(2) failed: valErrs=%v err=%v", valErrs, err)
	}

	combined := string(out1) + string(out2)
	ids := collectHTMLIDs(t, combined)
	if len(ids) < 10 {
		t.Fatalf("expected at least 10 DOM/SVG ids across 2 diagrams, got %d (%v)", len(ids), ids)
	}

	seen := make(map[string]int, len(ids))
	for _, id := range ids {
		seen[id]++
		if seen[id] > 1 {
			t.Errorf("duplicate DOM/SVG id %q found across rendered diagrams", id)
		}
	}

	// Verify shadow-filter definitions & references are uniquely scoped.
	for _, want := range []string{
		`id="braid-d2-1-inline-shadow-filter"`,
		`url(#braid-d2-1-inline-shadow-filter)`,
		`id="braid-d2-1-zoom-shadow-filter"`,
		`url(#braid-d2-1-zoom-shadow-filter)`,
		`id="braid-d2-2-inline-shadow-filter"`,
		`url(#braid-d2-2-inline-shadow-filter)`,
	} {
		if !strings.Contains(combined, want) {
			t.Errorf("combined output missing scoped shadow filter token %q", want)
		}
	}

	// Visible label text must remain untouched (structural XML rewrite, not global replace).
	if !strings.Contains(string(out1), `Use filter: url(#shadow-filter)`) {
		t.Errorf("visible diagram label text containing url(#shadow-filter) was corrupted")
	}

	// Unscoped .dots-overlay rules must be scoped to each SVG's .d2-<hash> so hidden
	// popovers and later diagrams never clobber inline fill patterns.
	for _, styleText := range collectStyleTexts(t, combined) {
		if idx := strings.Index(styleText, ".dots-overlay{"); idx != -1 {
			prefix := styleText[max(0, idx-20):idx]
			if !strings.Contains(prefix, ".d2-") {
				t.Errorf("unscoped .dots-overlay rule found in <style>: ...%q", styleText[max(0, idx-20):min(len(styleText), idx+40)])
			}
		}
	}
}

func TestRenderDiagramUsesAuthoredTitleAndEscapesHTML(t *testing.T) {
	t.Parallel()

	block := &spec.DiagramBlock{
		Source: strings.Join([]string{
			`vars: { d2-config: { title: "Auth <Flow> & \"Checks\"" } }`,
			`a -> b`,
		}, "\n"),
	}

	gotHTML, valErrs, err := RenderDiagram(t.Context(), block, 3)
	if err != nil || len(valErrs) > 0 {
		t.Fatalf("RenderDiagram() failed: valErrs=%v err=%v", valErrs, err)
	}

	out := string(gotHTML)
	if !strings.Contains(out, `aria-label="Auth &lt;Flow&gt; &amp; &#34;Checks&#34;"`) {
		t.Errorf("expected escaped authored title in aria-label, got:\n%s", out[:min(len(out), 500)])
	}
	if !strings.Contains(out, `id="d2-zoom-3"`) {
		t.Errorf("expected popover id d2-zoom-3")
	}
	if !strings.Contains(out, `role="img"`) {
		t.Errorf("expected authored title to keep D2 SVG role=\"img\"")
	}
}

func TestRenderDiagramPinsConfigAgainstAuthorOverrides(t *testing.T) {
	t.Parallel()

	// Scale, sketch, and theme-overrides from vars.d2-config must not override Braid defaults.
	block := &spec.DiagramBlock{
		Source: strings.Join([]string{
			`vars: {`,
			`  d2-config: {`,
			`    scale: 500`,
			`    sketch: true`,
			`    pad: 500`,
			`    theme-overrides: { B1: "#ff00ff" }`,
			`  }`,
			`}`,
			`a -> b`,
		}, "\n"),
	}

	gotHTML, valErrs, err := RenderDiagram(t.Context(), block, 1)
	if err != nil || len(valErrs) > 0 {
		t.Fatalf("RenderDiagram() failed: valErrs=%v err=%v", valErrs, err)
	}

	out := string(gotHTML)
	for _, forbidden := range []string{
		`#ff00ff`,
		`sketch-overlay`,
		`width="35000"`,
	} {
		if strings.Contains(strings.ToLower(out), forbidden) {
			t.Errorf("vars.d2-config override leaked %q into rendered output", forbidden)
		}
	}
}

func TestRenderDiagramSyntaxErrorsMapToDocumentLines(t *testing.T) {
	t.Parallel()

	t.Run("multiple syntax errors with SourceLine", func(t *testing.T) {
		t.Parallel()

		block := &spec.DiagramBlock{
			BlockIndex: 2,
			SourceLine: 40,
			Source: strings.Join([]string{
				"a -> b",
				`c: "unterminated string`,
			}, "\n"),
		}

		gotHTML, valErrs, err := RenderDiagram(t.Context(), block, 1)
		if err != nil {
			t.Fatalf("RenderDiagram() unexpected runtime error: %v", err)
		}
		if gotHTML != "" {
			t.Errorf("expected empty HTML on syntax error, got %d bytes", len(gotHTML))
		}
		if len(valErrs) == 0 {
			t.Fatal("expected ValidationErrors for broken D2 syntax, got none")
		}

		first := valErrs[0]
		if first.BlockIndex != 2 || first.BlockType != "d2" {
			t.Errorf("metadata mismatch: BlockIndex=%d BlockType=%q", first.BlockIndex, first.BlockType)
		}
		// SourceLine 40 is ```d2, line 1 of body is 41 ("a -> b"), line 2 is 42.
		if first.Line != 42 {
			t.Errorf("Line = %d, want 42 (SourceLine 40 + 2)", first.Line)
		}
		if first.Message == "" || first.Hint == "" {
			t.Errorf("expected non-empty message and hint, got %+v", first)
		}
	})

	t.Run("zero SourceLine preserves zero line without fabricating line 1", func(t *testing.T) {
		t.Parallel()

		block := &spec.DiagramBlock{
			BlockIndex: 1,
			Source:     `c: "unterminated`,
		}

		_, valErrs, err := RenderDiagram(t.Context(), block, 1)
		if err != nil {
			t.Fatalf("RenderDiagram() unexpected runtime error: %v", err)
		}
		if len(valErrs) == 0 {
			t.Fatal("expected validation error, got none")
		}
		if valErrs[0].Line != 0 {
			t.Errorf("Line = %d, want 0 when block.SourceLine is unset", valErrs[0].Line)
		}
		// Stripping the shifted prelude range prefix keeps error messages clean.
		if strings.HasPrefix(valErrs[0].Message, "1") {
			t.Errorf("Message leaked shifted prelude line number: %q", valErrs[0].Message)
		}
	})

	t.Run("first body line error subtracts prelude offset accurately", func(t *testing.T) {
		t.Parallel()

		block := &spec.DiagramBlock{
			BlockIndex: 1,
			SourceLine: 15,
			Source:     `bad: "unterminated on line 1`,
		}

		_, valErrs, err := RenderDiagram(t.Context(), block, 1)
		if err != nil {
			t.Fatalf("RenderDiagram() unexpected runtime error: %v", err)
		}
		if len(valErrs) == 0 {
			t.Fatal("expected validation error, got none")
		}
		if valErrs[0].Line != 16 {
			t.Errorf("Line = %d, want 16 (SourceLine 15 + 1)", valErrs[0].Line)
		}
	})
}

func TestRenderDiagramDisallowedFeaturesFailValidation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		source      string
		wantMessage string
		wantHint    string
	}{
		{
			name:        "empty source",
			source:      "   \n\t ",
			wantMessage: "d2 diagram source is empty",
			wantHint:    "add at least one node or edge",
		},
		{
			name:        "comment-only source",
			source:      "# just a comment\n",
			wantMessage: "d2 diagram has no shapes or connections",
			wantHint:    "add at least one node or edge",
		},
		{
			name:        "config-only source",
			source:      `vars: { d2-config: { title: "Empty" } }`,
			wantMessage: "d2 diagram has no shapes or connections",
			wantHint:    "add at least one node or edge",
		},
		{
			name: "multi-board layers rejected",
			source: strings.Join([]string{
				`a -> b`,
				`layers: { detail: { x -> y } }`,
			}, "\n"),
			wantMessage: "multi-board D2 features",
			wantHint:    "separate d2 blocks",
		},
		{
			name: "multi-board animated steps rejected without tween blowup",
			source: strings.Join([]string{
				`vars: { d2-config: { animate-interval: 100 } }`,
				`a -> b`,
				`steps: { 1: { b -> c } }`,
			}, "\n"),
			wantMessage: "multi-board D2 features",
			wantHint:    "separate d2 blocks",
		},
		{
			name:        "external icon url on shape",
			source:      `db: "Postgres" { icon: https://icons.terrastruct.com/dev/postgresql.svg }`,
			wantMessage: `shape "db" uses icon/image which is not supported in offline diagrams`,
			wantHint:    "built-in D2 shapes",
		},
		{
			name:        "local icon path on shape",
			source:      `db: "Postgres" { icon: ./assets/pg.svg }`,
			wantMessage: `shape "db" uses icon/image which is not supported in offline diagrams`,
			wantHint:    "built-in D2 shapes",
		},
		{
			name:        "image shape",
			source:      `pic: "Logo" { shape: image; icon: https://example.com/logo.png }`,
			wantMessage: `shape "pic" uses icon/image which is not supported in offline diagrams`,
			wantHint:    "built-in D2 shapes",
		},
		{
			name:        "grain fill-pattern rejected upfront",
			source:      `box: "Grain" { style.fill-pattern: grain }`,
			wantMessage: `fill-pattern: grain`,
			wantHint:    "use dots, lines, or paper instead of grain",
		},
		{
			name:        "javascript link on shape",
			source:      `a: "Click" { link: "javascript:alert(1)" }`,
			wantMessage: `unsafe url scheme`,
			wantHint:    "use http, https, mailto",
		},
		{
			name:        "data url link on connection",
			source:      `a -> b: "go" { link: "data:text/html,<script>alert(1)</script>" }`,
			wantMessage: `unsafe url scheme`,
			wantHint:    "use http, https, mailto",
		},
		{
			name:        "file url link on shape",
			source:      `a: "Secret" { link: "file:///etc/passwd" }`,
			wantMessage: `unsafe url scheme`,
			wantHint:    "use http, https, mailto",
		},
		{
			name:        "non-allowlisted ftp link on shape",
			source:      `a: "Files" { link: "ftp://example.com/archive.tar.gz" }`,
			wantMessage: `shape "a" uses disallowed link URL "ftp://example.com/archive.tar.gz"`,
			wantHint:    "use http, https, mailto",
		},
		{
			name:        "non-allowlisted ftp link inside d2 markdown label",
			source:      "note: |md\n  [files](ftp://example.com/a)\n|",
			wantMessage: `unsafe href "ftp://example.com/a"`,
			wantHint:    "use http, https, mailto",
		},
		{
			name:        "filesystem import disabled",
			source:      `...@other.d2`,
			wantMessage: `import`,
			wantHint:    "D2 file imports (@...) are disabled",
		},
		{
			name: "script tag inside d2 markdown label",
			source: strings.Join([]string{
				`note: |md`,
				`  <script>alert(1)</script>`,
				`|`,
			}, "\n"),
			wantMessage: "script",
			wantHint:    "raw HTML",
		},
		{
			name: "latex mmlToken external CSS url fetch blocked",
			source: strings.Join([]string{
				`eq: |latex`,
				`  \mmlToken{mi}[style="background-image:url(https://evil.example/beacon)"]{x}`,
				`|`,
			}, "\n"),
			wantMessage: "external CSS reference",
			wantHint:    "external image/CSS references",
		},
		{
			name: "latex mmlToken external color url fetch blocked",
			source: strings.Join([]string{
				`eq: |latex`,
				`  \mmlToken{mi}[color="url(https://evil.example/p.svg#g)"]{x}`,
				`|`,
			}, "\n"),
			wantMessage: "external CSS reference",
			wantHint:    "external image/CSS references",
		},
		{
			name:        "unknown class on shape rejected with built-in hint",
			source:      "api.class: nonexistent\napi -> db",
			wantMessage: `shape "api" uses unknown class "nonexistent"`,
			wantHint:    "entry, core, related, aux, store, external, danger, async",
		},
		{
			name:        "uppercase built-in class rejected to preserve CSS matching",
			source:      "api.class: Core\napi -> db",
			wantMessage: `shape "api" uses unknown class "Core"`,
			wantHint:    "entry, core, related, aux, store, external, danger, async",
		},
		{
			name:        "unknown class on connection rejected with built-in hint",
			source:      "a -> b: \"call\" { class: bogus_edge }",
			wantMessage: `uses unknown class "bogus_edge"`,
			wantHint:    "entry, core, related, aux, store, external, danger, async",
		},
		{
			name:        "shape-only store class on connection rejected",
			source:      "a -> b { class: store }",
			wantMessage: `uses shape-only class "store" on a connection`,
			wantHint:    "use async or danger on connections",
		},
		{
			name: "latex mmlToken javascript href blocked",
			source: strings.Join([]string{
				`eq: |latex`,
				`  \mmlToken{mi}[href="javascript:alert(1)"]{x}`,
				`|`,
			}, "\n"),
			wantMessage: "unsafe href",
			wantHint:    "use http, https, mailto",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			block := &spec.DiagramBlock{
				BlockIndex: 3,
				SourceLine: 10,
				Source:     tc.source,
			}

			gotHTML, valErrs, err := RenderDiagram(t.Context(), block, 1)
			if err != nil {
				t.Fatalf("RenderDiagram() unexpected runtime error: %v", err)
			}
			if gotHTML != "" {
				t.Errorf("expected empty HTML, got %d bytes", len(gotHTML))
			}
			if len(valErrs) == 0 {
				t.Fatalf("expected validation error containing %q, got none", tc.wantMessage)
			}

			got := valErrs[0]
			if got.BlockIndex != 3 || got.BlockType != "d2" {
				t.Errorf("metadata mismatch: got BlockIndex=%d BlockType=%q", got.BlockIndex, got.BlockType)
			}
			if !strings.Contains(strings.ToLower(got.Message), strings.ToLower(tc.wantMessage)) {
				t.Errorf("Message = %q, want substring %q", got.Message, tc.wantMessage)
			}
			if !strings.Contains(got.Hint, tc.wantHint) {
				t.Errorf("Hint = %q, want substring %q", got.Hint, tc.wantHint)
			}
		})
	}
}

func TestRenderDiagramAllowsSafeFeaturesAndIsDeterministic(t *testing.T) {
	t.Parallel()

	block := &spec.DiagramBlock{
		Source: strings.Join([]string{
			`docs: "Docs" { link: https://example.com/docs }`,
			`sec: "Section" { link: "#chapter-02" }`,
			`md: |md`,
			`  **Bold** [spec](https://example.com)`,
			`|`,
			`db: {`,
			`  shape: sql_table`,
			`  id: int {constraint: primary_key}`,
			`}`,
			`docs -> sec`,
			`sec -> db`,
		}, "\n"),
	}

	first, valErrs, err := RenderDiagram(t.Context(), block, 1)
	if err != nil || len(valErrs) > 0 {
		t.Fatalf("RenderDiagram() #1 failed: valErrs=%v err=%v", valErrs, err)
	}
	second, valErrs, err := RenderDiagram(t.Context(), block, 1)
	if err != nil || len(valErrs) > 0 {
		t.Fatalf("RenderDiagram() #2 failed: valErrs=%v err=%v", valErrs, err)
	}

	if diff := cmp.Diff(string(first), string(second)); diff != "" {
		t.Errorf("RenderDiagram() is not deterministic (-first +second):\n%s", diff)
	}

	out := string(first)
	for _, want := range []string{`https://example.com/docs`, `#chapter-02`, `>PK<`, `Bold`} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in rendered SVG", want)
		}
	}
}

func TestRenderDiagramCollectsMultipleTargetViolationsInOnePass(t *testing.T) {
	t.Parallel()

	block := &spec.DiagramBlock{
		BlockIndex: 5,
		SourceLine: 99,
		Source: strings.Join([]string{
			`a: "A" { icon: https://example.com/a.svg }`,
			`b: "B" { link: "ftp://example.com/file" }`,
			`a -> b`,
		}, "\n"),
	}

	gotHTML, valErrs, err := RenderDiagram(t.Context(), block, 1)
	if err != nil {
		t.Fatalf("RenderDiagram() unexpected runtime error: %v", err)
	}
	if gotHTML != "" {
		t.Errorf("expected empty HTML, got %d bytes", len(gotHTML))
	}

	want := []spec.ValidationError{
		{
			BlockIndex: 5,
			BlockType:  "d2",
			Line:       99,
			Message:    `shape "a" uses icon/image which is not supported in offline diagrams`,
			Hint:       hintD2BuiltInShapes,
		},
		{
			BlockIndex: 5,
			BlockType:  "d2",
			Line:       99,
			Message:    `shape "b" uses disallowed link URL "ftp://example.com/file"`,
			Hint:       hintD2SafeLinks,
		},
	}
	if diff := cmp.Diff(want, valErrs); diff != "" {
		t.Errorf("validation errors mismatch (-want +got):\n%s", diff)
	}
}

func TestRenderDiagramRuntimeErrors(t *testing.T) {
	t.Parallel()

	t.Run("nil context", func(t *testing.T) {
		t.Parallel()
		var nilCtx context.Context
		_, _, err := RenderDiagram(nilCtx, &spec.DiagramBlock{Source: "a -> b"}, 1)
		if err == nil {
			t.Fatal("expected error for nil context")
		}
	})

	t.Run("canceled context", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		_, valErrs, err := RenderDiagram(ctx, &spec.DiagramBlock{Source: "a -> b"}, 1)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if len(valErrs) > 0 {
			t.Errorf("expected no validation errors on canceled context, got %v", valErrs)
		}
	})

	t.Run("nil block", func(t *testing.T) {
		t.Parallel()
		_, _, err := RenderDiagram(t.Context(), nil, 1)
		if err == nil {
			t.Fatal("expected error for nil block")
		}
	})

	t.Run("non-positive diagramNum", func(t *testing.T) {
		t.Parallel()
		_, _, err := RenderDiagram(t.Context(), &spec.DiagramBlock{Source: "a -> b"}, 0)
		if err == nil {
			t.Fatal("expected error for diagramNum=0")
		}
	})

	t.Run("per-diagram timeout becomes validation error while parent stays alive", func(t *testing.T) {
		t.Parallel()
		block := &spec.DiagramBlock{
			BlockIndex: 2,
			SourceLine: 15,
			Source:     "a -> b",
		}
		gotHTML, valErrs, err := renderDiagramWithTimeout(t.Context(), block, 1, newDiagramFontRegistry(), true, "", time.Nanosecond)
		if err != nil {
			t.Fatalf("renderDiagramWithTimeout() unexpected runtime error: %v", err)
		}
		if gotHTML != "" {
			t.Errorf("renderDiagramWithTimeout() HTML = %q, want empty", gotHTML)
		}
		if len(valErrs) != 1 {
			t.Fatalf("valErrs len = %d, want 1: %v", len(valErrs), valErrs)
		}
		if !strings.Contains(valErrs[0].Message, "timed out") {
			t.Errorf("valErrs[0].Message = %q, want substring %q", valErrs[0].Message, "timed out")
		}
		if valErrs[0].BlockIndex != 2 || valErrs[0].Line != 15 {
			t.Errorf("valErrs[0] metadata = (block=%d, line=%d), want (2, 15)", valErrs[0].BlockIndex, valErrs[0].Line)
		}
	})
}

func TestSanitizeAndScopeSVGDirectEdgeCases(t *testing.T) {
	t.Parallel()

	t.Run("rewrites xml-escaped ids, percent-encoded href, and aria-labelledby without mutating text", func(t *testing.T) {
		t.Parallel()

		raw := `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" class="d2-999 d2-svg" aria-labelledby="t1">` +
			`<title id="t1">Keep id="a&amp;b" and url(#f1)</title>` +
			`<style>@font-face{src:url("data:font/woff2;base64,AAEA")}.x{fill:URL('#f1')}</style>` +
			`<defs><filter id="f1"></filter></defs>` +
			`<g id="a&amp;b" filter="url(#f1)"><a xlink:href="#a%26b"><text>literal url(#f1)</text></a></g>` +
			`</svg>`

		got, _, reason, _, err := sanitizeAndScopeSVG([]byte(raw), "p1")
		if err != nil || reason != "" {
			t.Fatalf("sanitizeAndScopeSVG() failed: reason=%q err=%v", reason, err)
		}
		for _, want := range []string{
			`aria-labelledby="p1-t1"`,
			`id="p1-t1"`,
			`id="p1-f1"`,
			`id="p1-a&amp;b"`,
			`filter="url(#p1-f1)"`,
			`fill:URL('#p1-f1')`,
			`data:font/woff2;base64,AAEA`,
			`xlink:href="#p1-a%26b"`,
			`Keep id=&#34;a&amp;b&#34; and url(#f1)`,
			`literal url(#f1)`,
		} {
			if !strings.Contains(got, want) {
				t.Errorf("sanitized SVG missing %q\ngot: %s", want, got)
			}
		}
	})

	rejected := []struct {
		name string
		svg  string
	}{
		{name: "script tag", svg: `<svg><script>alert(1)</script></svg>`},
		{name: "set animation element", svg: `<svg><a><set attributeName="href" to="javascript:alert(1)"/></a></svg>`},
		{name: "animate element", svg: `<svg><a><animate attributeName="href" values="javascript:alert(1)"/></a></svg>`},
		{name: "animateMotion element", svg: `<svg><rect><animateMotion path="M0,0 L10,10"/></rect></svg>`},
		{name: "animateTransform element", svg: `<svg><rect><animateTransform attributeName="transform" type="rotate" from="0" to="360"/></rect></svg>`},
		{name: "inline onload", svg: `<svg onload="alert(1)"><rect/></svg>`},
		{name: "foreignObject", svg: `<svg><foreignObject><div>hi</div></foreignObject></svg>`},
		{name: "image element", svg: `<svg><image href="https://example.com/a.png"/></svg>`},
		{name: "feImage element", svg: `<svg><defs><filter id="f"><feImage href="https://example.com/a.png"/></filter></defs></svg>`},
		{name: "external use href", svg: `<svg><use href="https://example.com/sprite.svg#x"/></svg>`},
		{name: "javascript a href", svg: `<svg><a href="javascript:alert(1)"><rect/></a></svg>`},
		{name: "style css escape", svg: `<svg><rect style="background:\75 rl(https://evil.example/a)"/></svg>`},
		{name: "style image-set", svg: `<svg><rect style="background:image-set('https://evil.example/a' 1x)"/></svg>`},
		{name: "style tag entity script injection", svg: `<svg><style>&lt;script&gt;alert(1)&lt;/script&gt;</style></svg>`},
		{name: "style tag CDATA script injection", svg: `<svg><style><![CDATA[<script>alert(1)</script>]]></style></svg>`},
		{name: "style tag comment-split breakout", svg: `<svg><style>&lt;/st<!--x-->yle&gt;&lt;script&gt;alert(1)&lt;/script&gt;</style></svg>`},
		{name: "style tag nested element", svg: `<svg><style><script>alert(1)</script></style></svg>`},
		{name: "style tag @import", svg: `<svg><style>@import "https://evil.example/x.css";</style></svg>`},
		{name: "style tag external url", svg: `<svg><style>.a{background:url("https://evil.example/beacon.png")}</style></svg>`},
		{name: "style tag data image url", svg: `<svg><style>.a{background:url("data:image/svg+xml;base64,PHN2Zz4=")}</style></svg>`},
		{name: "style tag image-set", svg: `<svg><style>.a{background:image-set("https://evil.example/a" 1x)}</style></svg>`},
		{name: "style tag backslash escape", svg: `<svg><style>.a{background:\75 rl(https://evil.example/a)}</style></svg>`},
		{name: "xml proc inst", svg: `<?xml-stylesheet href="https://evil.example/x.css"?><svg/>`},
		{name: "xml doctype", svg: `<!DOCTYPE svg><svg/>`},
	}

	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, _, reason, _, err := sanitizeAndScopeSVG([]byte(tc.svg), "p1")
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if reason == "" {
				t.Errorf("sanitizeAndScopeSVG(%s) accepted disallowed SVG", tc.name)
			}
		})
	}
}

func TestRenderDiagramWideRibbonMode(t *testing.T) {
	t.Parallel()

	// Long horizontal chain exceeds wideDiagramMinWidth (1350px) and aspect ratio (3.5:1),
	// so RenderDiagram switches to scrollable 1:1 wide-ribbon mode instead of crushing labels.
	block := &spec.DiagramBlock{
		BlockIndex: 2,
		SourceLine: 10,
		Source: strings.Join([]string{
			"direction: right",
			`s1: "Incoming Request"`,
			`s2: "Auth & Rate Limit"`,
			`s3: "Parse & Validate"`,
			`s4: "Idempotency Lookup"`,
			`s5: "Compute & Persist"`,
			`s6: "Emit Response"`,
			`s1 -> s2 -> s3 -> s4 -> s5 -> s6`,
		}, "\n"),
	}

	gotHTML, valErrs, err := RenderDiagram(t.Context(), block, 1)
	if err != nil {
		t.Fatalf("RenderDiagram() unexpected error: %v", err)
	}
	if len(valErrs) > 0 {
		t.Fatalf("RenderDiagram() unexpected validation errors: %v", valErrs)
	}

	out := string(gotHTML)
	for _, want := range []string{
		`<figure class="braid-diagram braid-diagram-wide" role="group" aria-label="Diagram 1">`,
		`<span class="braid-diagram-hint">Scroll horizontally or expand</span>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("wide diagram output missing %q", want)
		}
	}

	// Wide diagrams keep intrinsic width/height (Scale: 1.0) in the zoom popover too.
	_, afterZoom, ok := strings.Cut(out, `<div class="braid-diagram-popover-canvas" tabindex="0">`)
	if !ok {
		t.Fatal("missing popover canvas wrapper")
	}
	zoomSVGTag, _, _ := strings.Cut(afterZoom, ">")
	if !strings.Contains(zoomSVGTag, `width="`) || !strings.Contains(zoomSVGTag, `height="`) {
		t.Errorf("wide diagram popover <svg> should keep intrinsic width/height (Scale: 1.0), got: %s", zoomSVGTag)
	}
}

func TestRenderDiagramSemanticClassesAndCustomClasses(t *testing.T) {
	t.Parallel()

	block := &spec.DiagramBlock{
		Source: strings.Join([]string{
			"classes: {",
			`  custom_note: { style.fill: "#fef9c3" }`,
			"}",
			`classes.custom_edge: { style.stroke-width: 3 }`,
			`req: "HTTP Request" { class: entry }`,
			`svc: "Order Engine" { class: core }`,
			`sub: "Line Items" { class: related }`,
			`cache: "Redis Cache" { class: aux }`,
			`db: "Postgres" { class: store }`,
			`stripe: "Stripe API" { class: external }`,
			`dlq: "Dead Letter" { class: danger }`,
			`note: "Author Custom" { class: custom_note }`,
			`orders: {`,
			`  shape: sql_table`,
			`  class: core`,
			`  id: int { constraint: primary_key }`,
			`}`,
			`req -> svc: "sync"`,
			`svc -> sub: "1 : N"`,
			`svc -> cache: "lookup" { class: custom_edge }`,
			`svc -> db: "write"`,
			`svc -> stripe: "charge" { class: async }`,
			`svc -> dlq: "fail" { class: danger }`,
			`svc -> orders`,
			`svc -> note`,
		}, "\n"),
	}

	gotHTML, valErrs, err := RenderDiagram(t.Context(), block, 1)
	if err != nil {
		t.Fatalf("RenderDiagram() unexpected runtime error: %v", err)
	}
	if len(valErrs) > 0 {
		t.Fatalf("RenderDiagram() unexpected validation errors: %v", valErrs)
	}

	out := string(gotHTML)
	for _, want := range []string{
		` entry"`,
		` core"`,
		` related"`,
		` aux"`,
		` store"`,
		` external"`,
		` danger"`,
		` async"`,
		` custom_note"`,
		` custom_edge"`,
		`stroke-dasharray:`,
		`text-bold`,
		`#fef9c3`,
		`class_header`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("semantic diagram output missing %q", want)
		}
	}
}

func TestHoistStyleFonts_PrefixOverlapAndColonWhitespace(t *testing.T) {
	t.Parallel()

	fonts := newDiagramFontRegistry()
	css := `@font-face{font-family:myfont;src:url(data:font/woff2;base64,AAA)}` +
		`@font-face{font-family:myfont-bold;src:url(data:font/woff2;base64,BBB)}` +
		`.a{font-family:myfont-bold;}` +
		`.b{font-family: "myfont", sans-serif;}` +
		`.c{font-family: myfont-bold, 'myfont';}` +
		`.d{--my-font-family:myfont;}`

	got := hoistStyleFonts(css, fonts, "")
	if strings.Contains(got, "@font-face") {
		t.Fatalf("hoistStyleFonts() left @font-face in SVG style:\n%s", got)
	}

	for _, want := range []string{
		`.a{font-family:braid-d2-font-custom-2;}`,
		`.b{font-family: braid-d2-font-custom-1, sans-serif;}`,
		`.c{font-family: braid-d2-font-custom-2, braid-d2-font-custom-1;}`,
		`.d{--my-font-family:myfont;}`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("hoistStyleFonts() missing %q\ngot:\n%s", want, got)
		}
	}
	if strings.Contains(got, "braid-d2-font-custom-1-bold") {
		t.Errorf("hoistStyleFonts() corrupted prefix-overlapping font name:\n%s", got)
	}
}

func collectHTMLIDs(t *testing.T, markup string) []string {
	t.Helper()

	doc, err := html.Parse(strings.NewReader(markup))
	if err != nil {
		t.Fatalf("parse HTML: %v", err)
	}

	var ids []string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			for _, attr := range n.Attr {
				if attr.Key == "id" && attr.Val != "" {
					ids = append(ids, attr.Val)
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return ids
}

func collectStyleTexts(t *testing.T, markup string) []string {
	t.Helper()

	doc, err := html.Parse(strings.NewReader(markup))
	if err != nil {
		t.Fatalf("parse HTML: %v", err)
	}

	var styles []string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "style" && n.FirstChild != nil {
			styles = append(styles, n.FirstChild.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return styles
}
