package assets

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestMinifyCSS(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "strips comments whitespace and trailing semicolons",
			in:   "/* header */\n.a {\n  color: red;\n  background: blue;\n}\n",
			want: ".a{color:red;background:blue}",
		},
		{
			name: "preserves spaces around calc and nth-child operators",
			in:   ".a { max-block-size: calc(92dvh - 6rem); min-inline-size: calc(4ch + var(--space-3)); } li:nth-child(2n + 1) { color: red; }",
			want: ".a{max-block-size:calc(92dvh - 6rem);min-inline-size:calc(4ch + var(--space-3))}li:nth-child(2n + 1){color:red}",
		},
		{
			name: "preserves spaces around plus operators and descendant before pseudo-class",
			in:   ":root { --expr: 10px + 20px; } .edge-label-wash + text.fill-N2 { fill: red; } .braid-prose :where(h3, h4) { margin: 0; }",
			want: ":root{--expr:10px + 20px}.edge-label-wash + text.fill-N2{fill:red}.braid-prose :where(h3,h4){margin:0}",
		},
		{
			name: "preserves backslash-escaped punctuation before brace and whitespace",
			in:   `.a { --x: foo\; } .foo\: .bar { color: red; } .a\> .b { color: blue; }`,
			want: `.a{--x:foo\;}.foo\: .bar{color:red}.a\> .b{color:blue}`,
		},
		{
			name: "preserves media supports color-mix and shadow syntax",
			in:   "@media (min-width: 42rem) and (max-width: 60rem) { @supports not (scrollbar-color: auto) { .x { color: color-mix(in oklab, var(--a) 88%, transparent); box-shadow: 0 6px 18px -4px rgb(15 23 42 / 0.06); } } }",
			want: "@media (min-width:42rem) and (max-width:60rem){@supports not (scrollbar-color:auto){.x{color:color-mix(in oklab,var(--a) 88%,transparent);box-shadow:0 6px 18px -4px rgb(15 23 42 / 0.06)}}}",
		},
		{
			name: "preserves quoted strings and escapes",
			in:   `:root[data-accent="violet"]::before { content: "a /* not a comment */ \"b\""; }`,
			want: `:root[data-accent="violet"]::before{content:"a /* not a comment */ \"b\""}`,
		},
		{
			name: "preserves empty custom property token both mid-block and before brace",
			in:   ":root { --empty: ; --x: 1px; } .b { --tail: ; }",
			want: ":root{--empty: ;--x:1px}.b{--tail: }",
		},
		{
			name: "comment between tokens preserves separator",
			in:   ".a { margin: 1px/*sep*/2px; }",
			want: ".a{margin:1px 2px}",
		},
		{
			name: "handles unclosed comment and unclosed string at EOF without panicking",
			in:   ".a { color: red; } /* unclosed",
			want: ".a{color:red}",
		},
		{
			name: "preserves unclosed string verbatim at EOF",
			in:   `.a { content: "unclosed`,
			want: `.a{content:"unclosed`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := minifyCSS(tc.in)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("minifyCSS() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestEmbeddedCSS_MinifiedAndSharedPrimitivesInCore(t *testing.T) {
	t.Parallel()

	if strings.Contains(StyleCSS, "/*") {
		t.Errorf("minified StyleCSS still contains comment start")
	}
	if strings.Contains(StyleCSS, "\n") {
		t.Errorf("minified StyleCSS should be single-line without newlines")
	}

	rawTotal := len(coreCSS) + len(proseCSS) + len(cardsCSS) + len(stepsCSS) +
		len(calloutCSS) + len(chartCSS) + len(snippetCSS) + len(compareCSS) +
		len(accordionCSS) + len(schemaCSS) + len(transformCSS) + len(scenarioCSS) +
		len(diagramCSS) + len(syntaxCSS)
	if len(StyleCSS) >= rawTotal {
		t.Errorf("minified StyleCSS (%d B) should be smaller than raw partials (%d B)", len(StyleCSS), rawTotal)
	}

	// Shared primitives must be available in core so cards/steps/compare work without FeatureProse.
	coreOnly := AssembleCSS(0)
	for _, want := range []string{
		".braid-file-pill{",
		":where(.braid-card-summary,.braid-card-quirk,.braid-step-detail,.braid-compare-desc,.braid-compare-why-body) code{",
	} {
		if !strings.Contains(coreOnly, want) {
			t.Errorf("core CSS missing shared primitive %q", want)
		}
	}

	// Critical calc() spacing must survive minification in embedded partials.
	for _, want := range []string{
		"calc(4ch + var(--space-3) + var(--space-4))",
		"calc(92dvh - 6rem)",
		"calc(var(--radius-md) - 1px)",
	} {
		if !strings.Contains(StyleCSS, want) {
			t.Errorf("minified StyleCSS corrupted calc() expression %q", want)
		}
	}
}
