package render

import (
	"bytes"
	"errors"
	"fmt"
	"html/template"
	"path/filepath"
	"strings"

	"github.com/alecthomas/chroma/v2"
	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"

	"github.com/vmarin93/braid/internal/spec"
)

const defaultCompareWhyTitle = "Why This Matters"

type compareSideView struct {
	Variant   string
	Title     string
	Subtitle  string
	Path      string
	LineBadge string
	Numbered  bool
	Code      template.HTML
}

type compareView struct {
	Title       string
	AriaLabel   string
	Description template.HTML
	Before      compareSideView
	After       compareSideView
	WhyTitle    string
	Why         template.HTML
}

var compareTmpl = template.Must(template.New("compare").Parse(
	`{{- define "compare-panel" -}}` +
		`<div class="braid-compare-panel" data-variant="{{ .Variant }}">` +
		`<div class="braid-compare-panel-head">` +
		`<div class="braid-compare-panel-heading">` +
		`<strong class="braid-compare-panel-title">{{ .Title }}</strong>` +
		`{{- if .Subtitle }}<span class="braid-compare-panel-subtitle">{{ .Subtitle }}</span>{{ end -}}` +
		`</div>` +
		`{{- if .Path -}}` +
		`<span class="braid-compare-panel-meta">` +
		`<code class="braid-compare-path">{{ .Path }}</code>` +
		`<span class="braid-compare-lines">{{ .LineBadge }}</span>` +
		`</span>` +
		`{{- end -}}` +
		`</div>` +
		`<div class="braid-compare-code{{ if not .Numbered }} braid-compare-code-inline{{ end }}">{{ .Code }}</div>` +
		`</div>` +
		`{{- end -}}` +
		`<figure class="braid-compare" role="group" aria-label="{{ .AriaLabel }}">` +
		`{{- if or .Title .Description -}}` +
		`<figcaption class="braid-compare-header">` +
		`{{- if .Title }}<span class="braid-compare-title">{{ .Title }}</span>{{ end -}}` +
		`{{- if .Description }}<p class="braid-compare-desc">{{ .Description }}</p>{{ end -}}` +
		`</figcaption>` +
		`{{- end -}}` +
		`<div class="braid-compare-grid">` +
		`{{- template "compare-panel" .Before -}}` +
		`{{- template "compare-panel" .After -}}` +
		`</div>` +
		`{{- if .Why -}}` +
		`<div class="braid-compare-why">` +
		`<span class="braid-compare-why-badge">{{ .WhyTitle }}</span>` +
		`<p class="braid-compare-why-body">{{ .Why }}</p>` +
		`</div>` +
		`{{- end -}}` +
		`</figure>`,
))

// RenderCompare compiles a validated CompareBlock into zero-JS stacked before/after
// code panels with an optional bottom takeaway bar.
//
// File-backed sides are resolved via reader and accumulate author-fixable
// ValidationErrors for both before and after in the same pass. System/runtime
// failures return err != nil.
func RenderCompare(block *spec.CompareBlock, reader SnippetReader) (template.HTML, []spec.ValidationError, error) {
	if block == nil {
		return "", nil, errors.New("render compare: block is nil")
	}

	if reader == nil && (block.Before.IsFileBacked() || block.After.IsFileBacked()) {
		return "", []spec.ValidationError{missingRootError(block.BlockMeta, block.BlockType())}, nil
	}

	var valErrs []spec.ValidationError

	beforeView, beforeErrs, err := renderCompareSide(block.BlockMeta, block.BlockType(), "before", "Before", block.Before, reader)
	if err != nil {
		return "", nil, err
	}
	valErrs = append(valErrs, beforeErrs...)

	afterView, afterErrs, err := renderCompareSide(block.BlockMeta, block.BlockType(), "after", "After", block.After, reader)
	if err != nil {
		return "", nil, err
	}
	valErrs = append(valErrs, afterErrs...)

	if len(valErrs) > 0 {
		return "", valErrs, nil
	}

	var descHTML template.HTML
	if trimmedDesc := strings.TrimSpace(block.Description); trimmedDesc != "" {
		descHTML, err = renderInlineMarkdown(trimmedDesc)
		if err != nil {
			return "", nil, fmt.Errorf("render compare: description: %w", err)
		}
	}

	var whyHTML template.HTML
	var whyTitle string
	if trimmedWhy := strings.TrimSpace(block.Why); trimmedWhy != "" {
		whyHTML, err = renderInlineMarkdown(trimmedWhy)
		if err != nil {
			return "", nil, fmt.Errorf("render compare: why: %w", err)
		}
		whyTitle = strings.TrimSpace(block.WhyTitle)
		if whyTitle == "" {
			whyTitle = defaultCompareWhyTitle
		}
	}

	title := strings.TrimSpace(block.Title)
	ariaLabel := title
	if ariaLabel == "" {
		ariaLabel = fmt.Sprintf("Code comparison: %s vs. %s", beforeView.Title, afterView.Title)
	}

	view := compareView{
		Title:       title,
		AriaLabel:   ariaLabel,
		Description: descHTML,
		Before:      beforeView,
		After:       afterView,
		WhyTitle:    whyTitle,
		Why:         whyHTML,
	}

	rendered, err := execHTML(compareTmpl, view, "compare template")
	if err != nil {
		return "", nil, err
	}
	return rendered, nil, nil
}

func renderCompareSide(
	meta spec.BlockMeta,
	blockType, variant, defaultTitle string,
	side spec.CompareSide,
	reader SnippetReader,
) (compareSideView, []spec.ValidationError, error) {
	title := strings.TrimSpace(side.Title)
	if title == "" {
		title = defaultTitle
	}
	subtitle := strings.TrimSpace(side.Subtitle)

	if side.IsFileBacked() {
		slice, err := reader.ReadSlice(side.File, side.StartLine, side.EndLine)
		if err != nil {
			if valErr, ok := mapSliceReadError(meta, blockType, side.File, variant+": ", err); ok {
				return compareSideView{}, []spec.ValidationError{valErr}, nil
			}
			return compareSideView{}, nil, fmt.Errorf("read compare %s snippet %q: %w", variant, side.File, err)
		}

		displayPath := slice.Path
		if displayPath == "" {
			displayPath = side.File
		}
		startLine := slice.StartLine
		if startLine == 0 {
			startLine = side.StartLine
		}
		endLine := slice.EndLine
		if endLine == 0 {
			endLine = side.EndLine
		}
		filename := slice.Filename
		if filename == "" {
			filename = filepath.Base(displayPath)
		}

		ariaLabel := snippetAriaLabel(title, displayPath, startLine, endLine)
		highlighted, err := highlightCode(slice.Content, filename, startLine, side.Highlight, ariaLabel)
		if err != nil {
			return compareSideView{}, nil, fmt.Errorf("highlight compare %s snippet %q: %w", variant, displayPath, err)
		}

		return compareSideView{
			Variant:   variant,
			Title:     title,
			Subtitle:  subtitle,
			Path:      displayPath,
			LineBadge: formatLineBadge(startLine, endLine),
			Numbered:  true,
			//nolint:gosec // G203: Chroma escapes every source token with html.EscapeString and our PreWrapper escapes aria-label.
			Code: template.HTML(highlighted),
		}, nil, nil
	}

	ariaLabel := title + " code example"
	highlighted, err := highlightInlineCode(side.Code, side.Lang, ariaLabel)
	if err != nil {
		return compareSideView{}, nil, fmt.Errorf("highlight compare %s code: %w", variant, err)
	}

	return compareSideView{
		Variant:  variant,
		Title:    title,
		Subtitle: subtitle,
		Numbered: false,
		//nolint:gosec // G203: Chroma escapes every source token with html.EscapeString and our PreWrapper escapes aria-label.
		Code: template.HTML(highlighted),
	}, nil, nil
}

func highlightInlineCode(content, lang, ariaLabel string) (string, error) {
	var lexer chroma.Lexer
	if trimmed := strings.TrimSpace(lang); trimmed != "" {
		lexer = lexers.Get(trimmed)
	}
	if lexer == nil {
		lexer = lexers.Fallback
	}
	lexer = chroma.Coalesce(lexer)

	// Strip a single trailing newline (standard for YAML block scalars) so Chroma does not
	// emit a blank trailing line at the bottom of inline comparison panels.
	normalized := strings.TrimSuffix(content, "\n")
	normalized = strings.TrimSuffix(normalized, "\r")

	iter, err := lexer.Tokenise(&chroma.TokeniseOptions{
		State:    "root",
		EnsureLF: true,
	}, normalized)
	if err != nil {
		return "", fmt.Errorf("tokenize inline code (%q): %w", lang, err)
	}

	formatter := chromahtml.New(
		chromahtml.WithClasses(true),
		chromahtml.WithPreWrapper(accessiblePreWrapper{ariaLabel: ariaLabel}),
	)
	var buf bytes.Buffer
	if err := formatter.Format(&buf, styles.Fallback, iter); err != nil {
		return "", fmt.Errorf("format inline code (%q): %w", lang, err)
	}
	return buf.String(), nil
}
