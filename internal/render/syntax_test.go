package render

import (
	"bytes"
	"strings"
	"testing"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/google/go-cmp/cmp"
)

func TestCoarseSyntaxClass(t *testing.T) {
	t.Parallel()

	tests := []struct {
		tt   chroma.TokenType
		want string
	}{
		{chroma.Keyword, "k"},
		{chroma.KeywordDeclaration, "k"},
		{chroma.KeywordNamespace, "k"},
		{chroma.KeywordConstant, "k"},
		{chroma.KeywordType, "kt"},
		{chroma.NameClass, "kt"},
		{chroma.NameFunction, "nf"},
		{chroma.NameBuiltin, "nf"},
		{chroma.LiteralString, "s"},
		{chroma.LiteralStringDouble, "s"},
		{chroma.LiteralStringEscape, "s"},
		{chroma.LiteralNumber, "m"},
		{chroma.LiteralNumberInteger, "m"},
		{chroma.LiteralNumberFloat, "m"},
		{chroma.CommentSingle, "c"},
		{chroma.CommentMultiline, "c"},
		{chroma.CommentPreproc, "c"},
		{chroma.Operator, "o"},
		{chroma.OperatorWord, "o"},
		{chroma.NameAttribute, "na"},
		{chroma.NameTag, "na"},
		{chroma.NameDecorator, "na"},
		{chroma.GenericInserted, "gi"},
		{chroma.GenericDeleted, "gd"},
		{chroma.Error, "err"},
		{chroma.TextWhitespace, ""},
		{chroma.Punctuation, ""},
		{chroma.NameOther, ""},
		{chroma.Text, ""},
	}

	for _, tc := range tests {
		if got := coarseSyntaxClass(tc.tt); got != tc.want {
			t.Errorf("coarseSyntaxClass(%v) = %q, want %q", tc.tt, got, tc.want)
		}
	}
}

func TestFormatHighlightedCode_CompactAndCoalesced(t *testing.T) {
	t.Parallel()

	t.Run("omits unstyled spans and coalesces adjacent coarse classes", func(t *testing.T) {
		t.Parallel()

		tokens := []chroma.Token{
			{Type: chroma.KeywordDeclaration, Value: "func"},
			{Type: chroma.TextWhitespace, Value: " "},
			{Type: chroma.NameFunction, Value: "greet"},
			{Type: chroma.Punctuation, Value: "("},
			{Type: chroma.NameOther, Value: "name"},
			{Type: chroma.TextWhitespace, Value: " "},
			{Type: chroma.KeywordType, Value: "string"},
			{Type: chroma.Punctuation, Value: ")"},
			{Type: chroma.TextWhitespace, Value: " "},
			{Type: chroma.LiteralStringDouble, Value: `"hi`},
			{Type: chroma.LiteralStringEscape, Value: `\n`},
			{Type: chroma.LiteralStringDouble, Value: `"`},
		}

		var buf bytes.Buffer
		formatHighlightedCode(&buf, chroma.Literator(tokens...), codeFormatOptions{
			ariaLabel: `Go "snippet"`,
		})

		want := `<pre class="chroma" role="region" aria-label="Go &#34;snippet&#34;" tabindex="0"><code>` +
			`<span class="line"><span class="cl">` +
			`<span class="k">func</span> <span class="nf">greet</span>(name <span class="kt">string</span>) <span class="s">&#34;hi\n&#34;</span>` +
			`</span></span></code></pre>`
		if diff := cmp.Diff(want, buf.String()); diff != "" {
			t.Errorf("formatHighlightedCode() mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("splits multi-line tokens cleanly across highlighted lines", func(t *testing.T) {
		t.Parallel()

		tokens := []chroma.Token{
			{Type: chroma.CommentMultiline, Value: "/* a\nb */\n"},
			{Type: chroma.Keyword, Value: "return"},
			{Type: chroma.TextWhitespace, Value: " "},
			{Type: chroma.LiteralNumberInteger, Value: "42"},
			{Type: chroma.TextWhitespace, Value: "\n"},
		}

		var buf bytes.Buffer
		formatHighlightedCode(&buf, chroma.Literator(tokens...), codeFormatOptions{
			ariaLabel:      "Comment test",
			lineNumbers:    true,
			baseLineNumber: 10,
			highlightLines: []int{11},
		})

		want := `<pre class="chroma" role="region" aria-label="Comment test" tabindex="0"><code>` +
			`<span class="line"><span class="ln">10</span><span class="cl"><span class="c">/* a</span>` + "\n" + `</span></span>` +
			`<span class="line hl"><span class="ln">11</span><span class="cl"><span class="c">b */</span>` + "\n" + `</span></span>` +
			`<span class="line"><span class="ln">12</span><span class="cl"><span class="k">return</span> <span class="m">42</span>` + "\n" + `</span></span>` +
			`</code></pre>`
		if diff := cmp.Diff(want, buf.String()); diff != "" {
			t.Errorf("formatHighlightedCode() multi-line mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("real Go lexer omits w p nx spans", func(t *testing.T) {
		t.Parallel()

		src := "package main\n\nfunc add(a, b int) int {\n\treturn a + b\n}\n"
		out, err := highlightWithLexer(src, lexers.Get("go"), codeFormatOptions{
			ariaLabel:      "Go code",
			lineNumbers:    true,
			baseLineNumber: 1,
		})
		if err != nil {
			t.Fatalf("highlightWithLexer() error: %v", err)
		}
		for _, forbidden := range []string{`class="w"`, `class="p"`, `class="nx"`, `class="kn"`, `class="kd"`} {
			if strings.Contains(out, forbidden) {
				t.Errorf("compact highlighted output unexpectedly contains %s:\n%s", forbidden, out)
			}
		}
		for _, want := range []string{`<span class="k">package</span>`, `<span class="k">func</span>`, `<span class="nf">add</span>`, `<span class="kt">int</span>`, `<span class="o">+</span>`} {
			if !strings.Contains(out, want) {
				t.Errorf("compact highlighted output missing %s:\n%s", want, out)
			}
		}
	})

	t.Run("handles empty input, blank lines in multiline tokens, diff classes, default base line, and XSS escaping", func(t *testing.T) {
		t.Parallel()

		var emptyBuf bytes.Buffer
		formatHighlightedCode(&emptyBuf, chroma.Literator(), codeFormatOptions{ariaLabel: "Empty"})
		if diff := cmp.Diff(`<pre class="chroma" role="region" aria-label="Empty" tabindex="0"><code></code></pre>`, emptyBuf.String()); diff != "" {
			t.Errorf("empty input mismatch (-want +got):\n%s", diff)
		}

		tokens := []chroma.Token{
			{Type: chroma.CommentMultiline, Value: "/*\n\n*/\n"},
			{Type: chroma.GenericDeleted, Value: "-old <script>&\"'\n"},
			{Type: chroma.GenericInserted, Value: "+new\n"},
		}
		var buf bytes.Buffer
		formatHighlightedCode(&buf, chroma.Literator(tokens...), codeFormatOptions{
			ariaLabel:      "Diff",
			lineNumbers:    true,
			baseLineNumber: 0, // defaults to 1
			highlightLines: []int{4, 4, 99},
		})
		want := `<pre class="chroma" role="region" aria-label="Diff" tabindex="0"><code>` +
			`<span class="line"><span class="ln">1</span><span class="cl"><span class="c">/*</span>` + "\n" + `</span></span>` +
			`<span class="line"><span class="ln">2</span><span class="cl">` + "\n" + `</span></span>` +
			`<span class="line"><span class="ln">3</span><span class="cl"><span class="c">*/</span>` + "\n" + `</span></span>` +
			`<span class="line hl"><span class="ln">4</span><span class="cl"><span class="gd">-old &lt;script&gt;&amp;&#34;&#39;</span>` + "\n" + `</span></span>` +
			`<span class="line"><span class="ln">5</span><span class="cl"><span class="gi">+new</span>` + "\n" + `</span></span>` +
			`</code></pre>`
		if diff := cmp.Diff(want, buf.String()); diff != "" {
			t.Errorf("edge-case formatHighlightedCode() mismatch (-want +got):\n%s", diff)
		}
	})
}
