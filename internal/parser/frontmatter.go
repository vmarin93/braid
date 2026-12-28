package parser

import (
	"bytes"
	"unicode/utf8"

	"github.com/vmarin93/braid/internal/spec"
)

var (
	utf8BOM              = []byte{0xEF, 0xBB, 0xBF}
	frontmatterDelimiter = []byte("---")
	newlineSep           = []byte{'\n'}
)

// FrontmatterResult holds decoded frontmatter, the remaining Markdown body,
// and the 1-based source line where Body starts.
type FrontmatterResult struct {
	Frontmatter   spec.Frontmatter
	Body          []byte
	BodyStartLine int
}

// SplitFrontmatter extracts and validates optional leading YAML frontmatter delimited
// by column-0 "---" lines. When frontmatter is properly terminated, Body and BodyStartLine
// are still populated even if YAML decoding or validation reports errors so callers can
// continue parsing the Markdown body in the same pass.
func SplitFrontmatter(src []byte) (FrontmatterResult, []spec.ValidationError) {
	if textErrs := validateTextInput(src); len(textErrs) > 0 {
		return FrontmatterResult{}, textErrs
	}

	src = bytes.TrimPrefix(src, utf8BOM)
	if len(src) == 0 {
		return FrontmatterResult{BodyStartLine: 1}, nil
	}

	firstLine, rest, hasNewline := bytes.Cut(src, newlineSep)
	if !isDelimiterLine(firstLine) {
		return FrontmatterResult{
			Body:          src,
			BodyStartLine: 1,
		}, nil
	}

	if !hasNewline {
		return FrontmatterResult{}, []spec.ValidationError{unterminatedFrontmatterError()}
	}

	yamlBytes, body, bodyStartLine, ok := extractFrontmatterBlock(rest)
	if !ok {
		return FrontmatterResult{}, []spec.ValidationError{unterminatedFrontmatterError()}
	}

	res := FrontmatterResult{
		Body:          body,
		BodyStartLine: bodyStartLine,
	}

	var fm spec.Frontmatter
	decodeErrs := decodeStrictYAML(yamlBytes, &fm, yamlDecodeSpec{
		blockType: "frontmatter",
		openLine:  1,
		fieldHint: "allowed frontmatter fields: title, subtitle, accent, metrics (metric fields: label, value, tone)",
	})
	if len(decodeErrs) > 0 {
		return res, decodeErrs
	}

	valErrs := fm.Validate()
	for i := range valErrs {
		valErrs[i].Line = 1
	}

	res.Frontmatter = fm
	return res, valErrs
}

// isDelimiterLine matches "---" at column 0 while ignoring trailing spaces, tabs, and CR
// so indented "---" inside YAML block scalars cannot terminate frontmatter early.
func isDelimiterLine(line []byte) bool {
	return bytes.Equal(bytes.TrimRight(line, " \t\r"), frontmatterDelimiter)
}

func extractFrontmatterBlock(rest []byte) ([]byte, []byte, int, bool) {
	pos := 0
	lineNum := 2 // rest begins immediately after the opening "---" on line 1.

	for pos < len(rest) {
		line, after, found := bytes.Cut(rest[pos:], newlineSep)
		if isDelimiterLine(line) {
			if len(after) == 0 {
				after = nil
			}
			return rest[:pos], after, lineNum + 1, true
		}
		if !found {
			break
		}
		pos += len(line) + 1
		lineNum++
	}

	return nil, nil, 0, false
}

func unterminatedFrontmatterError() spec.ValidationError {
	return spec.ValidationError{
		BlockType: "frontmatter",
		Line:      1,
		Message:   "unterminated frontmatter",
		Hint:      "add a closing --- line after the YAML frontmatter",
	}
}

func validateTextInput(src []byte) []spec.ValidationError {
	if bytes.IndexByte(src, 0) >= 0 {
		return []spec.ValidationError{{
			Message: "document contains NUL bytes",
			Hint:    "provide a UTF-8 text Markdown file without binary NUL bytes",
		}}
	}
	if !utf8.Valid(src) {
		return []spec.ValidationError{{
			Message: "document is not valid UTF-8 text",
			Hint:    "save the Markdown source file as valid UTF-8",
		}}
	}
	return nil
}
