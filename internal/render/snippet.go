package render

import (
	"bytes"
	"errors"
	"fmt"
	stdhtml "html"
	"html/template"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alecthomas/chroma/v2"
	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"

	"github.com/vmarin93/braid/internal/resolver"
	"github.com/vmarin93/braid/internal/spec"
)

// SnippetReader resolves bounded 1-based line slices from a repository.
// Satisfied directly by *resolver.FileResolver. Custom implementations should
// wrap os.ErrNotExist or resolver.Err* sentinels for author-fixable errors;
// all other errors are surfaced as runtime failures.
type SnippetReader interface {
	ReadSlice(relPath string, startLine, endLine int) (resolver.SliceResult, error)
}

type snippetView struct {
	Collapsed bool
	Title     string
	Path      string
	LineBadge string
	Code      template.HTML
}

var snippetTmpl = template.Must(template.New("snippet").Parse(
	`{{- if .Collapsed -}}` +
		`<details class="braid-snippet braid-snippet-collapsible">` +
		`<summary class="braid-snippet-header">` +
		`{{- if .Title }}<span class="braid-snippet-title">{{ .Title }}</span>{{ end -}}` +
		`<span class="braid-snippet-meta">` +
		`<code class="braid-snippet-path">{{ .Path }}</code>` +
		`<span class="braid-snippet-lines">{{ .LineBadge }}</span>` +
		`</span>` +
		`</summary>` +
		`<div class="braid-snippet-code">{{ .Code }}</div>` +
		`</details>` +
		`{{- else -}}` +
		`<figure class="braid-snippet">` +
		`<figcaption class="braid-snippet-header">` +
		`{{- if .Title }}<span class="braid-snippet-title">{{ .Title }}</span>{{ end -}}` +
		`<span class="braid-snippet-meta">` +
		`<code class="braid-snippet-path">{{ .Path }}</code>` +
		`<span class="braid-snippet-lines">{{ .LineBadge }}</span>` +
		`</span>` +
		`</figcaption>` +
		`<div class="braid-snippet-code">{{ .Code }}</div>` +
		`</figure>` +
		`{{- end -}}`,
))

// RenderSnippet resolves block's file slice via reader, highlights it with Chroma
// using CSS classes, and returns zero-JS semantic HTML.
//
// Author-fixable reference issues (missing file, out-of-range lines, path escapes,
// missing reader) are returned as ValidationErrors so callers can collect all
// document issues in one pass. System/runtime failures (e.g. permission denied or
// I/O errors) are returned as the final error.
func RenderSnippet(block *spec.SnippetBlock, reader SnippetReader) (template.HTML, []spec.ValidationError, error) {
	if block == nil {
		return "", nil, errors.New("render snippet: block is nil")
	}
	if reader == nil {
		return "", []spec.ValidationError{missingRootValidationError(block)}, nil
	}

	slice, err := reader.ReadSlice(block.File, block.StartLine, block.EndLine)
	if err != nil {
		if valErr, ok := mapSnippetReadError(block, err); ok {
			return "", []spec.ValidationError{valErr}, nil
		}
		return "", nil, fmt.Errorf("read snippet %q: %w", block.File, err)
	}

	displayPath := slice.Path
	if displayPath == "" {
		displayPath = block.File
	}
	startLine := slice.StartLine
	if startLine == 0 {
		startLine = block.StartLine
	}
	endLine := slice.EndLine
	if endLine == 0 {
		endLine = block.EndLine
	}
	filename := slice.Filename
	if filename == "" {
		filename = filepath.Base(displayPath)
	}

	ariaLabel := snippetAriaLabel(block.Title, displayPath, startLine, endLine)
	highlighted, err := highlightCode(slice.Content, filename, startLine, block.Highlight, ariaLabel)
	if err != nil {
		return "", nil, fmt.Errorf("highlight snippet %q: %w", displayPath, err)
	}

	var out bytes.Buffer
	view := snippetView{
		Collapsed: block.Collapsed,
		Title:     strings.TrimSpace(block.Title),
		Path:      displayPath,
		LineBadge: formatLineBadge(startLine, endLine),
		//nolint:gosec // G203: Chroma escapes every source token with html.EscapeString and our PreWrapper escapes aria-label.
		Code: template.HTML(highlighted),
	}
	if err := snippetTmpl.Execute(&out, view); err != nil {
		return "", nil, fmt.Errorf("execute snippet template for %q: %w", displayPath, err)
	}

	//nolint:gosec // G203: Output is produced by html/template with auto-escaped metadata and Chroma-escaped code.
	return template.HTML(out.String()), nil, nil
}

type accessiblePreWrapper struct {
	ariaLabel string
}

func (w accessiblePreWrapper) Start(code bool, styleAttr string) string {
	attrs := fmt.Sprintf(`%s role="region" aria-label="%s" tabindex="0"`, styleAttr, stdhtml.EscapeString(w.ariaLabel))
	if code {
		return fmt.Sprintf(`<pre%s><code>`, attrs)
	}
	return fmt.Sprintf(`<pre%s>`, attrs)
}

func (accessiblePreWrapper) End(code bool) string {
	if code {
		return `</code></pre>`
	}
	return `</pre>`
}

func highlightCode(content, filename string, startLine int, highlightLines []int, ariaLabel string) (string, error) {
	lexer := lexers.Match(filename)
	if lexer == nil {
		lexer = lexers.Fallback
	}
	lexer = chroma.Coalesce(lexer)

	// Disable EnsureLF and append a single trailing newline so Chroma's line boundaries
	// match resolver.sliceLines 1-for-1 (preserving single/trailing blank lines and bare '\r').
	iter, err := lexer.Tokenise(&chroma.TokeniseOptions{
		State:    "root",
		EnsureLF: false,
	}, content+"\n")
	if err != nil {
		return "", fmt.Errorf("tokenize %q: %w", filename, err)
	}

	opts := []chromahtml.Option{
		chromahtml.WithClasses(true),
		chromahtml.WithLineNumbers(true),
		chromahtml.BaseLineNumber(startLine),
		chromahtml.WithPreWrapper(accessiblePreWrapper{ariaLabel: ariaLabel}),
	}
	// Chroma compares HighlightLines against (BaseLineNumber + lineIndex), so file line numbers map directly.
	if ranges := buildHighlightRanges(highlightLines); len(ranges) > 0 {
		opts = append(opts, chromahtml.HighlightLines(ranges))
	}

	formatter := chromahtml.New(opts...)
	var buf bytes.Buffer
	if err := formatter.Format(&buf, styles.Fallback, iter); err != nil {
		return "", fmt.Errorf("format %q: %w", filename, err)
	}

	return buf.String(), nil
}

func buildHighlightRanges(lines []int) [][2]int {
	if len(lines) == 0 {
		return nil
	}

	sorted := slices.Clone(lines)
	slices.Sort(sorted)

	ranges := make([][2]int, 0, len(sorted))
	start := sorted[0]
	end := sorted[0]
	for _, line := range sorted[1:] {
		if line <= end+1 {
			if line > end {
				end = line
			}
			continue
		}
		ranges = append(ranges, [2]int{start, end})
		start = line
		end = line
	}
	ranges = append(ranges, [2]int{start, end})

	return ranges
}

func formatLineBadge(startLine, endLine int) string {
	if startLine == endLine {
		return fmt.Sprintf("L%d", startLine)
	}
	return fmt.Sprintf("L%d–%d", startLine, endLine)
}

func snippetAriaLabel(title, displayPath string, startLine, endLine int) string {
	lineDesc := fmt.Sprintf("lines %d-%d", startLine, endLine)
	if startLine == endLine {
		lineDesc = fmt.Sprintf("line %d", startLine)
	}
	trimmed := strings.TrimSpace(title)
	if trimmed != "" {
		return fmt.Sprintf("%s (%s, %s)", trimmed, displayPath, lineDesc)
	}
	return fmt.Sprintf("Code snippet: %s, %s", displayPath, lineDesc)
}

func missingRootValidationError(block *spec.SnippetBlock) spec.ValidationError {
	return spec.ValidationError{
		BlockIndex: block.BlockIndex,
		BlockType:  block.BlockType(),
		Line:       block.SourceLine,
		Message:    "cannot resolve snippet without a repository root",
		Hint:       "run inside a git repository or pass --root to point at the repository root",
	}
}

func mapSnippetReadError(block *spec.SnippetBlock, err error) (spec.ValidationError, bool) {
	valErr := spec.ValidationError{
		BlockIndex: block.BlockIndex,
		BlockType:  block.BlockType(),
		Line:       block.SourceLine,
	}

	switch {
	case errors.Is(err, resolver.ErrResolverNotInitialized):
		return missingRootValidationError(block), true
	case errors.Is(err, os.ErrNotExist):
		valErr.Message = fmt.Sprintf("snippet file %q not found", block.File)
		valErr.Hint = "verify the repository-relative path in file"
	case errors.Is(err, resolver.ErrAbsolutePath):
		msg := err.Error()
		hint := "use a path relative to the repository root instead of an absolute path"
		if base, suggestion, ok := strings.Cut(msg, " (try "); ok && strings.HasSuffix(suggestion, ")") {
			msg = base
			hint = "try " + strings.TrimSuffix(suggestion, ")")
		}
		valErr.Message = msg
		valErr.Hint = hint
	case errors.Is(err, resolver.ErrPathEscapesRoot):
		valErr.Message = err.Error()
		valErr.Hint = "reference a regular file inside the repository root (outside .git)"
	case errors.Is(err, resolver.ErrSymlinkNotAllowed):
		valErr.Message = err.Error()
		valErr.Hint = "reference the target file directly instead of a symlink"
	case errors.Is(err, resolver.ErrInvalidPath):
		valErr.Message = err.Error()
		valErr.Hint = "set file to a valid repository-relative file path"
	case errors.Is(err, resolver.ErrInvalidLineRange):
		valErr.Message = err.Error()
		valErr.Hint = `use a 1-based line or ascending range like "42" or "42-78"`
	case errors.Is(err, resolver.ErrLineOutOfRange):
		valErr.Message = err.Error()
		valErr.Hint = "adjust lines to fit within the file's actual line count"
	case errors.Is(err, resolver.ErrNotRegularFile):
		valErr.Message = err.Error()
		valErr.Hint = "set file to a regular source file, not a directory or special file"
	case errors.Is(err, resolver.ErrBinaryFile):
		valErr.Message = err.Error()
		valErr.Hint = "reference a UTF-8 text source file instead of a binary file"
	case errors.Is(err, resolver.ErrFileTooLarge):
		valErr.Message = err.Error()
		valErr.Hint = "reference a smaller text source file"
	default:
		return spec.ValidationError{}, false
	}

	return valErr, true
}
