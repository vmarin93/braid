package render

import (
	"errors"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"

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
	Open      bool
	Title     string
	Path      string
	LineBadge string
	Code      template.HTML
}

var snippetTmpl = template.Must(template.New("snippet").Parse(
	`<details class="braid-snippet braid-code-shell braid-code-disclosure braid-snippet-collapsible"{{ if .Open }} open{{ end }}>` +
		`<summary class="braid-snippet-header braid-code-bar">` +
		`{{- if .Title }}<span class="braid-snippet-title">{{ .Title }}</span>{{ end -}}` +
		`<span class="braid-snippet-meta">` +
		`<code class="braid-snippet-path braid-code-path">{{ .Path }}</code>` +
		`<span class="braid-snippet-lines braid-code-lines">{{ .LineBadge }}</span>` +
		`</span>` +
		`</summary>` +
		`<div class="braid-snippet-code braid-code-frame">{{ .Code }}</div>` +
		`</details>`,
))

type codePanelView struct {
	Path      string
	LineBadge string
	Numbered  bool
	Code      template.HTML
}

type resolvedSnippet struct {
	Path      string
	LineBadge string
	Code      template.HTML
}

func renderCodeOrSnippet(
	meta spec.BlockMeta,
	blockType, msgPrefix, snippetErrLabel, codeErrLabel, title string,
	snippet *spec.SnippetRef,
	code, lang string,
	reader SnippetReader,
) (codePanelView, []spec.ValidationError, error) {
	if snippet != nil {
		resolved, valErr, err := resolveAndHighlightSnippet(
			meta,
			blockType,
			msgPrefix,
			snippetErrLabel,
			title,
			*snippet,
			reader,
		)
		if err != nil {
			return codePanelView{}, nil, err
		}
		if valErr != nil {
			return codePanelView{}, []spec.ValidationError{*valErr}, nil
		}
		return codePanelView{
			Path:      resolved.Path,
			LineBadge: resolved.LineBadge,
			Numbered:  true,
			Code:      resolved.Code,
		}, nil, nil
	}

	highlighted, err := highlightInlineCode(code, lang, title+" code example")
	if err != nil {
		return codePanelView{}, nil, fmt.Errorf("highlight %s: %w", codeErrLabel, err)
	}
	return codePanelView{
		//nolint:gosec // G203: formatHighlightedCode escapes every source token and aria-label with html.EscapeString.
		Code: template.HTML(highlighted),
	}, nil, nil
}

func highlightInlineCode(content, lang, ariaLabel string) (string, error) {
	var lexer chroma.Lexer
	if trimmed := strings.TrimSpace(lang); trimmed != "" {
		lexer = lexers.Get(trimmed)
	}

	// Strip a single trailing newline (standard for YAML block scalars) so inline
	// code panels do not emit a blank trailing line at the bottom.
	normalized := strings.TrimSuffix(content, "\n")
	normalized = strings.TrimSuffix(normalized, "\r")

	highlighted, err := highlightWithLexer(normalized, lexer, codeFormatOptions{
		ariaLabel: ariaLabel,
		ensureLF:  true,
	})
	if err != nil {
		return "", fmt.Errorf("highlight inline code (%q): %w", lang, err)
	}
	return highlighted, nil
}

func resolveAndHighlightSnippet(
	meta spec.BlockMeta,
	blockType, msgPrefix, errLabel, title string,
	ref spec.SnippetRef,
	reader SnippetReader,
) (resolvedSnippet, *spec.ValidationError, error) {
	reqStart, reqEnd, rangeErr := ref.Range()
	if rangeErr != nil {
		//nolint:nilerr // Author-fixable line range syntax errors are collected as ValidationErrors, not runtime errors.
		return resolvedSnippet{}, &spec.ValidationError{
			BlockIndex: meta.BlockIndex,
			BlockType:  blockType,
			Line:       meta.SourceLine,
			Message:    msgPrefix + rangeErr.Error(),
			Hint:       `use a 1-based line or ascending range like "42" or "42-78"`,
		}, nil
	}

	slice, err := reader.ReadSlice(ref.File, reqStart, reqEnd)
	if err != nil {
		if valErr, ok := mapSliceReadError(meta, blockType, ref.File, msgPrefix, err); ok {
			return resolvedSnippet{}, &valErr, nil
		}
		return resolvedSnippet{}, nil, fmt.Errorf("read %s %q: %w", errLabel, ref.File, err)
	}

	displayPath := slice.Path
	if displayPath == "" {
		displayPath = ref.File
	}
	startLine := slice.StartLine
	if startLine == 0 {
		startLine = reqStart
	}
	endLine := slice.EndLine
	if endLine == 0 {
		endLine = reqEnd
	}
	filename := slice.Filename
	if filename == "" {
		filename = filepath.Base(displayPath)
	}

	ariaLabel := snippetAriaLabel(title, displayPath, startLine, endLine)
	highlighted, err := highlightCode(slice.Content, filename, startLine, ref.Highlight, ariaLabel)
	if err != nil {
		return resolvedSnippet{}, nil, fmt.Errorf("highlight %s %q: %w", errLabel, displayPath, err)
	}

	return resolvedSnippet{
		Path:      displayPath,
		LineBadge: formatLineBadge(startLine, endLine),
		//nolint:gosec // G203: formatHighlightedCode escapes every source token and aria-label with html.EscapeString.
		Code: template.HTML(highlighted),
	}, nil, nil
}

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
		return "", []spec.ValidationError{missingRootError(block.BlockMeta, block.BlockType())}, nil
	}

	resolved, valErr, err := resolveAndHighlightSnippet(block.BlockMeta, block.BlockType(), "", "snippet", block.Title, block.SnippetRef, reader)
	if err != nil {
		return "", nil, err
	}
	if valErr != nil {
		return "", []spec.ValidationError{*valErr}, nil
	}

	view := snippetView{
		Open:      block.Open,
		Title:     strings.TrimSpace(block.Title),
		Path:      resolved.Path,
		LineBadge: resolved.LineBadge,
		Code:      resolved.Code,
	}
	rendered, err := execHTML(snippetTmpl, view, fmt.Sprintf("snippet template for %q", resolved.Path))
	if err != nil {
		return "", nil, err
	}

	return rendered, nil, nil
}

func highlightCode(content, filename string, startLine int, highlightLines []int, ariaLabel string) (string, error) {
	// Disable EnsureLF and append a single trailing newline so line boundaries match
	// resolver.sliceLines 1-for-1 (preserving single/trailing blank lines and bare '\r').
	highlighted, err := highlightWithLexer(content+"\n", lexers.Match(filename), codeFormatOptions{
		ariaLabel:      ariaLabel,
		lineNumbers:    true,
		baseLineNumber: startLine,
		highlightLines: highlightLines,
		ensureLF:       false,
	})
	if err != nil {
		return "", fmt.Errorf("highlight %q: %w", filename, err)
	}
	return highlighted, nil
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

func missingRootError(meta spec.BlockMeta, blockType string) spec.ValidationError {
	return spec.ValidationError{
		BlockIndex: meta.BlockIndex,
		BlockType:  blockType,
		Line:       meta.SourceLine,
		Message:    "cannot resolve snippet without a repository root",
		Hint:       "run inside a git repository or pass --root to point at the repository root",
	}
}

var snippetErrorHints = []struct {
	target error
	hint   string
}{
	{resolver.ErrPathEscapesRoot, "reference a regular file inside the repository root (outside .git)"},
	{resolver.ErrSymlinkNotAllowed, "reference the target file directly instead of a symlink"},
	{resolver.ErrInvalidPath, "set file to a valid repository-relative file path"},
	{resolver.ErrInvalidLineRange, `use a 1-based line or ascending range like "42" or "42-78"`},
	{resolver.ErrLineOutOfRange, "adjust lines to fit within the file's actual line count"},
	{resolver.ErrNotRegularFile, "set file to a regular source file, not a directory or special file"},
	{resolver.ErrBinaryFile, "reference a UTF-8 text source file instead of a binary file"},
	{resolver.ErrFileTooLarge, "reference a smaller text source file"},
}

func mapSliceReadError(meta spec.BlockMeta, blockType, file, msgPrefix string, err error) (spec.ValidationError, bool) {
	valErr := spec.ValidationError{
		BlockIndex: meta.BlockIndex,
		BlockType:  blockType,
		Line:       meta.SourceLine,
	}

	switch {
	case errors.Is(err, resolver.ErrResolverNotInitialized):
		rootErr := missingRootError(meta, blockType)
		if msgPrefix != "" {
			rootErr.Message = msgPrefix + rootErr.Message
		}
		return rootErr, true
	case errors.Is(err, os.ErrNotExist):
		valErr.Message = fmt.Sprintf("%ssnippet file %q not found", msgPrefix, file)
		valErr.Hint = "verify the repository-relative path in file"
		if looksLikeFileLineSuffix(file) {
			valErr.Hint = "put line numbers in the separate lines: field instead of appending :start-end to file"
		}
		return valErr, true
	case errors.Is(err, resolver.ErrAbsolutePath):
		hint := "use a path relative to the repository root instead of an absolute path"
		msg := err.Error()
		if absErr, ok := errors.AsType[*resolver.AbsolutePathError](err); ok {
			msg = fmt.Sprintf("%s: %q", resolver.ErrAbsolutePath, absErr.Path)
			if absErr.Suggestion != "" {
				hint = fmt.Sprintf("try %q", absErr.Suggestion)
			}
		}
		valErr.Message = msgPrefix + msg
		valErr.Hint = hint
		return valErr, true
	}

	for _, entry := range snippetErrorHints {
		if errors.Is(err, entry.target) {
			valErr.Message = msgPrefix + err.Error()
			valErr.Hint = entry.hint
			return valErr, true
		}
	}

	return spec.ValidationError{}, false
}

func looksLikeFileLineSuffix(file string) bool {
	idx := strings.LastIndexByte(file, ':')
	if idx <= 0 || idx+1 >= len(file) {
		return false
	}
	_, _, err := spec.ParseLineRange(file[idx+1:])
	return err == nil
}
