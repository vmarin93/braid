package render

import (
	"bytes"
	"fmt"
	stdhtml "html"
	"strconv"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
)

const chromaPrePrefix = `<pre class="chroma"`

type codeFormatOptions struct {
	ariaLabel      string
	lineNumbers    bool
	baseLineNumber int
	highlightLines []int
	ensureLF       bool
}

func highlightWithLexer(content string, lexer chroma.Lexer, opts codeFormatOptions) (string, error) {
	if lexer == nil {
		lexer = lexers.Fallback
	}
	lexer = chroma.Coalesce(lexer)

	iter, err := lexer.Tokenise(&chroma.TokeniseOptions{
		State:    "root",
		EnsureLF: opts.ensureLF,
	}, content)
	if err != nil {
		return "", fmt.Errorf("tokenize code: %w", err)
	}

	var buf bytes.Buffer
	buf.Grow(len(content) * 2)
	formatHighlightedCode(&buf, iter, opts)
	return buf.String(), nil
}

// formatHighlightedCode emits compact, zero-JS HTML for a Chroma token stream:
// unstyled tokens (whitespace, punctuation, plain identifiers) are written directly
// without <span> wrappers, and styled tokens are collapsed into the 11 coarse visual
// classes styled in syntax.css with adjacent same-class runs merged.
func formatHighlightedCode(buf *bytes.Buffer, iter chroma.Iterator, opts codeFormatOptions) {
	buf.WriteString(chromaPrePrefix)
	buf.WriteString(` role="region" aria-label="`)
	buf.WriteString(stdhtml.EscapeString(opts.ariaLabel))
	buf.WriteString(`" tabindex="0"><code>`)

	var highlightSet map[int]struct{}
	if len(opts.highlightLines) > 0 {
		highlightSet = make(map[int]struct{}, len(opts.highlightLines))
		for _, ln := range opts.highlightLines {
			highlightSet[ln] = struct{}{}
		}
	}

	lineNum := opts.baseLineNumber
	if lineNum <= 0 {
		lineNum = 1
	}

	inLine := false
	openClass := ""

	openLine := func() {
		if inLine {
			return
		}
		inLine = true
		if _, hl := highlightSet[lineNum]; hl {
			buf.WriteString(`<span class="line hl">`)
		} else {
			buf.WriteString(`<span class="line">`)
		}
		if opts.lineNumbers {
			buf.WriteString(`<span class="ln">`)
			buf.WriteString(strconv.Itoa(lineNum))
			buf.WriteString(`</span>`)
		}
		buf.WriteString(`<span class="cl">`)
	}

	closeSpan := func() {
		if openClass == "" {
			return
		}
		buf.WriteString(`</span>`)
		openClass = ""
	}

	closeLine := func() {
		if !inLine {
			return
		}
		closeSpan()
		buf.WriteString(`</span></span>`)
		inLine = false
		lineNum++
	}

	writeSegment := func(cls, text string) {
		if text == "" {
			return
		}
		openLine()
		if cls != openClass {
			closeSpan()
			if cls != "" {
				buf.WriteString(`<span class="`)
				buf.WriteString(cls)
				buf.WriteString(`">`)
				openClass = cls
			}
		}
		buf.WriteString(stdhtml.EscapeString(text))
	}

	for tok := iter(); tok != chroma.EOF; tok = iter() {
		if tok.Value == "" {
			continue
		}
		cls := coarseSyntaxClass(tok.Type)
		rest := tok.Value
		for {
			before, after, hasNL := strings.Cut(rest, "\n")
			if !hasNL {
				writeSegment(cls, rest)
				break
			}
			writeSegment(cls, before)
			openLine()
			closeSpan()
			buf.WriteByte('\n')
			closeLine()
			if after == "" {
				break
			}
			rest = after
		}
	}

	closeLine()
	buf.WriteString(`</code></pre>`)
}

// exactSyntaxClasses maps non-category Chroma token types to the coarse visual
// classes defined in internal/assets/styles/syntax.css.
var exactSyntaxClasses = map[chroma.TokenType]string{
	chroma.Keyword:            "k",
	chroma.KeywordConstant:    "k",
	chroma.KeywordDeclaration: "k",
	chroma.KeywordNamespace:   "k",
	chroma.KeywordPseudo:      "k",
	chroma.KeywordReserved:    "k",
	chroma.KeywordType:        "kt",
	chroma.NameClass:          "kt",
	chroma.NameNamespace:      "kt",
	chroma.NameException:      "kt",
	chroma.NameFunction:       "nf",
	chroma.NameFunctionMagic:  "nf",
	chroma.NameBuiltin:        "nf",
	chroma.NameBuiltinPseudo:  "nf",
	chroma.NameAttribute:      "na",
	chroma.NameTag:            "na",
	chroma.NameDecorator:      "na",
	chroma.GenericInserted:    "gi",
	chroma.GenericDeleted:     "gd",
	chroma.Error:              "err",
}

// coarseSyntaxClass maps a Chroma TokenType onto the 11 visual classes defined in
// internal/assets/styles/syntax.css, returning "" for unstyled tokens so they emit
// as plain escaped text with zero wrapper overhead.
func coarseSyntaxClass(tt chroma.TokenType) string {
	if cls, ok := exactSyntaxClasses[tt]; ok {
		return cls
	}
	switch {
	case tt.InSubCategory(chroma.LiteralString):
		return "s"
	case tt.InSubCategory(chroma.LiteralNumber):
		return "m"
	case tt.InCategory(chroma.Comment):
		return "c"
	case tt.InCategory(chroma.Operator):
		return "o"
	default:
		return ""
	}
}
