package parser

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
	"gopkg.in/yaml.v3"

	"github.com/vmarin93/braid/internal/spec"
)

var (
	markdownParser = goldmark.New(goldmark.WithExtensions(extension.GFM))

	// yaml.v3 formats *yaml.TypeError items as "line N: <msg>" (which may span lines when quoting
	// multiline scalars) and syntax errors as "yaml: line N: <msg>".
	yamlTypeErrLineRe   = regexp.MustCompile(`(?s)^line (\d+): (.*)$`)
	yamlSyntaxErrLineRe = regexp.MustCompile(`(?s)^yaml: (?:line (\d+): )?(.*)$`)
	yamlDupKeyLineRe    = regexp.MustCompile(`already defined at line (\d+)`)
)

type yamlDecodeSpec struct {
	blockIndex int
	blockType  string
	openLine   int // 1-based line of opening "---" or "```<type>"; YAML line 1 is openLine + 1.
	fieldHint  string
}

type typedBlock interface {
	spec.Node
	Validate() []spec.ValidationError
}

// Parse splits optional frontmatter, groups ## headings into numbered chapters,
// preserves ordinary Markdown verbatim in MarkdownBlocks, and strictly decodes
// and validates all typed Braid blocks in a single pass.
//
// Even when validation errors are returned, the returned Document retains all
// structurally valid chapters and blocks so downstream stages (snippet file-slice
// resolution and D2 compilation) can validate them in the same pass.
func Parse(src []byte) (spec.Document, spec.ValidationErrors) {
	fmRes, fmErrs := SplitFrontmatter(src)

	var errs spec.ValidationErrors
	for _, e := range fmErrs {
		errs.Add(e)
	}

	var doc spec.Document
	if len(fmErrs) == 0 {
		doc.Frontmatter = fmRes.Frontmatter
	}

	if len(fmRes.Body) == 0 {
		return doc, errs
	}

	w := &bodyWalker{
		body:      fmRes.Body,
		lines:     newLineIndex(fmRes.Body, fmRes.BodyStartLine),
		doc:       &doc,
		errs:      &errs,
		usedSlugs: make(map[string]bool),
	}
	w.walk()

	return doc, errs
}

type bodyWalker struct {
	body       []byte
	lines      lineIndex
	doc        *spec.Document
	errs       *spec.ValidationErrors
	cursor     int
	blockIndex int
	usedSlugs  map[string]bool
}

func (w *bodyWalker) walk() {
	root := markdownParser.Parser().Parse(text.NewReader(w.body))

	for child := root.FirstChild(); child != nil; child = child.NextSibling() {
		switch node := child.(type) {
		case *ast.Heading:
			if node.Level != 2 {
				continue
			}
			w.handleChapterHeading(node)
		case *ast.FencedCodeBlock:
			lang := fencedLanguage(node, w.body)
			if !isTypedBlock(lang) {
				continue
			}
			w.handleTypedBlock(node, lang)
		case *ast.List:
			w.rejectNestedTypedBlocks(node)
		}
	}

	w.flushMarkdown(len(w.body))
}

// rejectNestedTypedBlocks flags typed Braid fences indented inside list items so they
// are never silently left unvalidated as raw Markdown code blocks. Blockquotes and
// outer non-typed fences (such as ```markdown examples) are intentionally skipped.
func (w *bodyWalker) rejectNestedTypedBlocks(list *ast.List) {
	_ = ast.Walk(list, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node := n.(type) {
		case *ast.Blockquote:
			return ast.WalkSkipChildren, nil
		case *ast.FencedCodeBlock:
			lang := fencedLanguage(node, w.body)
			if !isTypedBlock(lang) {
				return ast.WalkSkipChildren, nil
			}
			openLine := w.lines.lineAt(lineStartOffset(w.body, node.Info.Segment.Start))
			w.errs.Add(spec.ValidationError{
				BlockType: lang,
				Line:      openLine,
				Message:   fmt.Sprintf("typed %s block cannot be nested inside a list", lang),
				Hint:      fmt.Sprintf("move the %s fence to top level, unindented outside the list", lang),
			})
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
}

func (w *bodyWalker) handleChapterHeading(h *ast.Heading) {
	start, end := w.headingByteRange(h)
	w.flushMarkdown(start)

	num := len(w.doc.Chapters) + 1
	title := extractHeadingText(h, w.body)
	id := w.uniqueSlug(title, num)

	w.doc.Chapters = append(w.doc.Chapters, spec.Chapter{
		Number: num,
		ID:     id,
		Title:  title,
	})
	w.cursor = end
}

func (w *bodyWalker) handleTypedBlock(fcb *ast.FencedCodeBlock, lang string) {
	start, end, closed := w.fencedBlockByteRange(fcb)
	w.flushMarkdown(start)

	w.blockIndex++
	openLine := w.lines.lineAt(start)
	meta := spec.BlockMeta{
		BlockIndex: w.blockIndex,
		SourceLine: openLine,
	}

	if !closed {
		w.errs.Add(spec.ValidationError{
			BlockIndex: meta.BlockIndex,
			BlockType:  lang,
			Line:       openLine,
			Message:    fmt.Sprintf("unterminated %s block", lang),
			Hint:       "add a closing fence line (``` or ~~~) matching the opening fence",
		})
		w.cursor = end
		return
	}

	content := fencedContent(fcb, w.body)
	node, blockErrs := decodeTypedBlock(lang, content, meta)
	for _, e := range blockErrs {
		w.errs.Add(e)
	}
	if len(blockErrs) == 0 && node != nil {
		w.appendNode(node)
	}

	w.cursor = end
}

func (w *bodyWalker) flushMarkdown(upTo int) {
	if upTo <= w.cursor {
		return
	}
	chunk := w.body[w.cursor:upTo]

	// Skip leading blank lines without stripping indentation from the first content line.
	offset := 0
	for offset < len(chunk) {
		line, _, found := bytes.Cut(chunk[offset:], newlineSep)
		if len(bytes.Trim(line, " \t\r")) > 0 {
			break
		}
		if !found {
			return
		}
		offset += len(line) + 1
	}

	trimmed := bytes.TrimRight(chunk[offset:], " \t\r\n")
	if len(trimmed) == 0 {
		return
	}

	w.appendNode(&spec.MarkdownBlock{
		SourceLine: w.lines.lineAt(w.cursor + offset),
		Source:     string(trimmed),
	})
}

func (w *bodyWalker) appendNode(n spec.Node) {
	if len(w.doc.Chapters) == 0 {
		w.doc.IntroNodes = append(w.doc.IntroNodes, n)
		return
	}
	last := &w.doc.Chapters[len(w.doc.Chapters)-1]
	last.Nodes = append(last.Nodes, n)
}

func (w *bodyWalker) headingByteRange(h *ast.Heading) (int, int) {
	if h.Lines().Len() == 0 {
		if pos := h.Pos(); pos >= 0 {
			start := lineStartOffset(w.body, pos)
			return start, nextLineOffset(w.body, start)
		}
		return w.cursor, w.cursor
	}

	firstSeg := h.Lines().At(0)
	lastSeg := h.Lines().At(h.Lines().Len() - 1)
	start := lineStartOffset(w.body, firstSeg.Start)
	end := afterSegmentLine(w.body, lastSeg)

	// Setext H2 headings ("Title\n---") place the underline on the line after lastSeg.
	firstLine, _, _ := bytes.Cut(w.body[start:], newlineSep)
	if !isATXHeading2(firstLine) && end < len(w.body) {
		end = nextLineOffset(w.body, end)
	}

	return start, end
}

func (w *bodyWalker) fencedBlockByteRange(fcb *ast.FencedCodeBlock) (int, int, bool) {
	start := lineStartOffset(w.body, fcb.Info.Segment.Start)
	openLine, _, _ := bytes.Cut(w.body[start:], newlineSep)
	fenceChar, fenceLen := parseOpeningFence(openLine)

	scanPos := nextLineOffset(w.body, start)
	if fcb.Lines().Len() > 0 {
		lastSeg := fcb.Lines().At(fcb.Lines().Len() - 1)
		scanPos = afterSegmentLine(w.body, lastSeg)
	}

	if scanPos >= len(w.body) {
		return start, len(w.body), false
	}

	closeLine, _, _ := bytes.Cut(w.body[scanPos:], newlineSep)
	if isClosingFence(closeLine, fenceChar, fenceLen) {
		return start, nextLineOffset(w.body, scanPos), true
	}

	return start, len(w.body), false
}

func (w *bodyWalker) uniqueSlug(title string, chapterNum int) string {
	base := spec.Slugify(title)
	if base == "" {
		base = fmt.Sprintf("chapter-%d", chapterNum)
	}
	if !w.usedSlugs[base] {
		w.usedSlugs[base] = true
		return base
	}
	for suffix := 2; ; suffix++ {
		candidate := fmt.Sprintf("%s-%d", base, suffix)
		if !w.usedSlugs[candidate] {
			w.usedSlugs[candidate] = true
			return candidate
		}
	}
}

func decodeTypedBlock(lang string, content []byte, meta spec.BlockMeta) (spec.Node, []spec.ValidationError) {
	if lang == "d2" {
		block := &spec.DiagramBlock{
			BlockMeta: meta,
			Source:    string(content),
		}
		return validateBlockNode(block, meta)
	}

	var target typedBlock
	var fieldHint string

	switch lang {
	case "chart":
		target = &spec.ChartBlock{BlockMeta: meta}
		fieldHint = "allowed chart fields: type, title, unit, items (for bar/stacked-bar/donut) or x, series, x_label, y_label (for line/grouped-bar)"
	case "cards":
		target = &spec.CardsBlock{BlockMeta: meta}
		fieldHint = "allowed cards fields: title, items (item fields: title, file, summary, tags, quirk)"
	case "steps":
		target = &spec.StepsBlock{BlockMeta: meta}
		fieldHint = "allowed steps fields: title, items (item fields: title, file, detail)"
	case "callout":
		target = &spec.CalloutBlock{BlockMeta: meta}
		fieldHint = "allowed callout fields: severity, title, body"
	case "snippet":
		target = &spec.SnippetBlock{BlockMeta: meta}
		fieldHint = "allowed snippet fields: title, file, lines, highlight, collapsed"
	case "compare":
		target = &spec.CompareBlock{BlockMeta: meta}
		fieldHint = "allowed compare fields: title, description, before, after, why_title, why (side fields: title, subtitle, lang, code, file, lines, highlight)"
	case "accordion":
		target = &spec.AccordionBlock{BlockMeta: meta}
		fieldHint = "allowed accordion fields: title, items (item fields: title, body, open)"
	case "schema":
		target = &spec.SchemaBlock{BlockMeta: meta}
		fieldHint = "allowed schema fields: title, tables, note (table fields: name, role, note, columns; column fields: name, type, pk, fk, note)"
	case "transform":
		target = &spec.TransformBlock{BlockMeta: meta}
		fieldHint = "allowed transform fields: title, stages, note (stage fields: title, badge, rows, code, lang, snippet, note; row fields: label, value, note, pruned; snippet fields: file, lines, highlight)"
	case "scenario":
		target = &spec.ScenarioBlock{BlockMeta: meta}
		fieldHint = "allowed scenario fields: title, numbered, gauge, columns, scenarios, note (scenario fields: label, active, badge, tone, title, gauge, readouts, body, chart, table, code, lang, snippet)"
	default:
		return nil, nil
	}

	decodeErrs := decodeStrictYAML(content, target, yamlDecodeSpec{
		blockIndex: meta.BlockIndex,
		blockType:  lang,
		openLine:   meta.SourceLine,
		fieldHint:  fieldHint,
	})
	if len(decodeErrs) > 0 {
		return nil, decodeErrs
	}

	return validateBlockNode(target, meta)
}

func validateBlockNode(node typedBlock, meta spec.BlockMeta) (spec.Node, []spec.ValidationError) {
	valErrs := node.Validate()
	if len(valErrs) == 0 {
		return node, nil
	}
	for i := range valErrs {
		valErrs[i].BlockIndex = meta.BlockIndex
		valErrs[i].Line = meta.SourceLine
	}
	return nil, valErrs
}

func decodeStrictYAML(raw []byte, dst any, cfg yamlDecodeSpec) []spec.ValidationError {
	nodeDec := yaml.NewDecoder(bytes.NewReader(raw))

	var root yaml.Node
	if err := nodeDec.Decode(&root); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return mapYAMLErrors(err, cfg)
	}

	// Reject a second YAML document hidden inside a block (e.g. after "...").
	var extra yaml.Node
	if err := nodeDec.Decode(&extra); !errors.Is(err, io.EOF) {
		return []spec.ValidationError{{
			BlockIndex: cfg.blockIndex,
			BlockType:  cfg.blockType,
			Line:       cfg.openLine,
			Message:    cfg.blockType + " must contain a single YAML mapping",
			Hint:       "remove extra YAML document separators (such as '...') inside " + cfg.blockType,
		}}
	}

	// Guard against yaml.v3 alias-bomb amplification and silently ignored null roots/keys/items.
	if treeErrs := checkDisallowedYAMLNodes(&root, cfg); len(treeErrs) > 0 {
		return treeErrs
	}

	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(dst); err != nil {
		return mapYAMLErrors(err, cfg)
	}

	return nil
}

func checkDisallowedYAMLNodes(root *yaml.Node, cfg yamlDecodeSpec) []spec.ValidationError {
	if root == nil || root.Kind != yaml.DocumentNode || len(root.Content) == 0 {
		return nil
	}
	doc := root.Content[0]
	if isYAMLNullNode(doc) {
		return []spec.ValidationError{{
			BlockIndex: cfg.blockIndex,
			BlockType:  cfg.blockType,
			Line:       shiftedYAMLLine(doc.Line, cfg.openLine),
			Message:    cfg.blockType + " must be a YAML mapping, not null",
			Hint:       "provide YAML key-value fields or leave the block empty if optional",
		}}
	}

	var errs []spec.ValidationError
	walkDisallowedYAMLNodes(doc, cfg, &errs)
	return errs
}

func walkDisallowedYAMLNodes(n *yaml.Node, cfg yamlDecodeSpec, errs *[]spec.ValidationError) {
	if n == nil {
		return
	}
	switch n.Kind {
	case yaml.AliasNode:
		*errs = append(*errs, spec.ValidationError{
			BlockIndex: cfg.blockIndex,
			BlockType:  cfg.blockType,
			Line:       shiftedYAMLLine(n.Line, cfg.openLine),
			Message:    "YAML aliases are not allowed",
			Hint:       "inline the value directly instead of using YAML anchors/aliases (& and *)",
		})
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			key := n.Content[i]
			val := n.Content[i+1]
			switch {
			case key.Kind == yaml.AliasNode:
				walkDisallowedYAMLNodes(key, cfg, errs)
			case isYAMLNullNode(key):
				*errs = append(*errs, spec.ValidationError{
					BlockIndex: cfg.blockIndex,
					BlockType:  cfg.blockType,
					Line:       shiftedYAMLLine(key.Line, cfg.openLine),
					Message:    "null YAML mapping key is not allowed",
					Hint:       cfg.fieldHint,
				})
			default:
				walkDisallowedYAMLNodes(key, cfg, errs)
			}
			walkDisallowedYAMLNodes(val, cfg, errs)
		}
	case yaml.SequenceNode:
		for _, item := range n.Content {
			switch {
			case item.Kind == yaml.AliasNode:
				walkDisallowedYAMLNodes(item, cfg, errs)
			case isYAMLNullNode(item):
				*errs = append(*errs, spec.ValidationError{
					BlockIndex: cfg.blockIndex,
					BlockType:  cfg.blockType,
					Line:       shiftedYAMLLine(item.Line, cfg.openLine),
					Message:    "null list item is not allowed",
					Hint:       "remove empty list entries (such as a bare '-' or 'null')",
				})
			default:
				walkDisallowedYAMLNodes(item, cfg, errs)
			}
		}
	case yaml.ScalarNode:
		if n.ShortTag() == "!!binary" {
			*errs = append(*errs, spec.ValidationError{
				BlockIndex: cfg.blockIndex,
				BlockType:  cfg.blockType,
				Line:       shiftedYAMLLine(n.Line, cfg.openLine),
				Message:    "YAML !!binary tag is not allowed",
				Hint:       "use plain UTF-8 text instead of !!binary base64 values",
			})
		}
	case yaml.DocumentNode:
	}
}

func isYAMLNullNode(n *yaml.Node) bool {
	return n != nil && n.Kind == yaml.ScalarNode && n.ShortTag() == "!!null"
}

func shiftedYAMLLine(yamlLine, openLine int) int {
	if yamlLine <= 0 {
		return openLine
	}
	return openLine + yamlLine
}

func mapYAMLErrors(err error, cfg yamlDecodeSpec) []spec.ValidationError {
	if typeErr, ok := errors.AsType[*yaml.TypeError](err); ok {
		errs := make([]spec.ValidationError, 0, len(typeErr.Errors))
		for _, rawMsg := range typeErr.Errors {
			line, msg := parseYAMLErrorLine(yamlTypeErrLineRe, rawMsg, cfg.openLine)
			msg = shiftDuplicateKeyLine(msg, cfg.openLine)
			errs = append(errs, spec.ValidationError{
				BlockIndex: cfg.blockIndex,
				BlockType:  cfg.blockType,
				Line:       line,
				Message:    msg,
				Hint:       yamlErrorHint(msg, cfg),
			})
		}
		return errs
	}

	line, msg := parseYAMLErrorLine(yamlSyntaxErrLineRe, err.Error(), cfg.openLine)
	return []spec.ValidationError{{
		BlockIndex: cfg.blockIndex,
		BlockType:  cfg.blockType,
		Line:       line,
		Message:    "invalid YAML: " + msg,
		Hint:       "fix YAML syntax in " + cfg.blockType + " (check indentation, colons, and quotes)",
	}}
}

func parseYAMLErrorLine(re *regexp.Regexp, rawMsg string, openLine int) (int, string) {
	m := re.FindStringSubmatch(rawMsg)
	if m == nil {
		return openLine, rawMsg
	}
	if m[1] == "" {
		return openLine, m[2]
	}
	yamlLine, err := strconv.Atoi(m[1])
	if err != nil || yamlLine <= 0 {
		return openLine, m[2]
	}
	// YAML content starts on the line immediately after the opening delimiter/fence.
	return openLine + yamlLine, m[2]
}

func shiftDuplicateKeyLine(msg string, openLine int) string {
	return yamlDupKeyLineRe.ReplaceAllStringFunc(msg, func(match string) string {
		sub := yamlDupKeyLineRe.FindStringSubmatch(match)
		if len(sub) != 2 {
			return match
		}
		n, err := strconv.Atoi(sub[1])
		if err != nil || n <= 0 {
			return match
		}
		return "already defined at line " + strconv.Itoa(openLine+n)
	})
}

func yamlErrorHint(msg string, cfg yamlDecodeSpec) string {
	switch {
	case strings.Contains(msg, "not found in type"):
		return cfg.fieldHint
	case strings.Contains(msg, "cannot unmarshal"):
		return "check YAML field types (" + cfg.blockType + " expects a YAML mapping matching its schema)"
	default:
		return "check YAML structure and field names in " + cfg.blockType
	}
}

func fencedLanguage(fcb *ast.FencedCodeBlock, src []byte) string {
	if fcb.Info == nil {
		return ""
	}
	info := fcb.Info.Segment.Value(src)
	if i := bytes.IndexAny(info, " \t"); i != -1 {
		info = info[:i]
	}
	return strings.ToLower(string(info))
}

func isTypedBlock(lang string) bool {
	switch lang {
	case "d2", "chart", "cards", "steps", "callout", "snippet", "compare", "accordion", "schema", "transform", "scenario":
		return true
	}
	return false
}

func fencedContent(fcb *ast.FencedCodeBlock, src []byte) []byte {
	var buf bytes.Buffer
	for i := range fcb.Lines().Len() {
		seg := fcb.Lines().At(i)
		for range seg.Padding {
			buf.WriteByte(' ')
		}
		buf.Write(seg.Value(src))
	}
	return buf.Bytes()
}

func extractHeadingText(h *ast.Heading, src []byte) string {
	var b strings.Builder
	_ = ast.Walk(h, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch t := n.(type) {
		case *ast.AutoLink:
			b.Write(t.Label(src))
		case *ast.Text:
			val := t.Segment.Value(src)
			if t.IsRaw() {
				writeFoldedNewlines(&b, val)
			} else {
				writeUnescapedMarkdownText(&b, val)
			}
			if t.SoftLineBreak() || t.HardLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.String:
			b.Write(t.Value)
		}
		return ast.WalkContinue, nil
	})
	return strings.TrimSpace(b.String())
}

func writeFoldedNewlines(b *strings.Builder, raw []byte) {
	for i := 0; i < len(raw); i++ {
		if raw[i] == '\r' && i+1 < len(raw) && raw[i+1] == '\n' {
			b.WriteByte(' ')
			i++
			continue
		}
		if raw[i] == '\n' || raw[i] == '\r' {
			b.WriteByte(' ')
			continue
		}
		b.WriteByte(raw[i])
	}
}

// writeUnescapedMarkdownText decodes CommonMark backslash punctuation escapes and HTML
// character references in a single pass so escaped sequences like "\&amp;" remain literal.
func writeUnescapedMarkdownText(b *strings.Builder, raw []byte) {
	const maxEntityLen = 34
	for i := 0; i < len(raw); {
		if raw[i] == '\\' && i+1 < len(raw) && util.IsPunct(raw[i+1]) {
			b.WriteByte(raw[i+1])
			i += 2
			continue
		}
		if raw[i] == '&' {
			limit := min(len(raw), i+maxEntityLen)
			if semi := bytes.IndexByte(raw[i:limit], ';'); semi > 1 {
				candidate := raw[i : i+semi+1]
				resolved := util.ResolveNumericReferences(candidate)
				if bytes.Equal(resolved, candidate) {
					resolved = util.ResolveEntityNames(candidate)
				}
				if !bytes.Equal(resolved, candidate) {
					b.Write(resolved)
					i += semi + 1
					continue
				}
			}
		}
		b.WriteByte(raw[i])
		i++
	}
}

func parseOpeningFence(line []byte) (byte, int) {
	trimmed := bytes.TrimLeft(line, " ")
	if len(trimmed) == 0 {
		return 0, 0
	}
	ch := trimmed[0]
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	return ch, n
}

func isClosingFence(line []byte, fenceChar byte, minLen int) bool {
	if fenceChar == 0 || minLen < 3 {
		return false
	}
	spaces := 0
	for spaces < len(line) && line[spaces] == ' ' {
		spaces++
	}
	if spaces > 3 {
		return false
	}
	rest := line[spaces:]
	count := 0
	for count < len(rest) && rest[count] == fenceChar {
		count++
	}
	if count < minLen {
		return false
	}
	return len(bytes.Trim(rest[count:], " \t\r")) == 0
}

func isATXHeading2(line []byte) bool {
	spaces := 0
	for spaces < len(line) && line[spaces] == ' ' {
		spaces++
	}
	if spaces > 3 {
		return false
	}
	rest := line[spaces:]
	if len(rest) < 2 || rest[0] != '#' || rest[1] != '#' {
		return false
	}
	if len(rest) == 2 {
		return true
	}
	return rest[2] == ' ' || rest[2] == '\t' || rest[2] == '\r'
}

func lineStartOffset(src []byte, offset int) int {
	if offset <= 0 {
		return 0
	}
	if offset > len(src) {
		offset = len(src)
	}
	nl := bytes.LastIndexByte(src[:offset], '\n')
	if nl == -1 {
		return 0
	}
	return nl + 1
}

// nextLineOffset returns the byte offset immediately after the line starting at lineStart.
func nextLineOffset(src []byte, lineStart int) int {
	if lineStart >= len(src) {
		return len(src)
	}
	nl := bytes.IndexByte(src[lineStart:], '\n')
	if nl == -1 {
		return len(src)
	}
	return lineStart + nl + 1
}

// afterSegmentLine returns the byte offset immediately after the line ending at seg.Stop.
func afterSegmentLine(src []byte, seg text.Segment) int {
	if seg.Stop > seg.Start && seg.Stop <= len(src) && src[seg.Stop-1] == '\n' {
		return seg.Stop
	}
	return nextLineOffset(src, seg.Stop)
}

type lineIndex struct {
	starts    []int
	startLine int
}

func newLineIndex(body []byte, startLine int) lineIndex {
	starts := []int{0}
	for i, b := range body {
		if b == '\n' && i+1 < len(body) {
			starts = append(starts, i+1)
		}
	}
	return lineIndex{
		starts:    starts,
		startLine: startLine,
	}
}

func (idx lineIndex) lineAt(offset int) int {
	if len(idx.starts) == 0 {
		return idx.startLine
	}
	if offset < 0 {
		offset = 0
	}
	pos, found := slices.BinarySearch(idx.starts, offset)
	if found {
		return idx.startLine + pos
	}
	return idx.startLine + pos - 1
}
