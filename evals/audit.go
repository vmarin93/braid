package main

import (
	"bytes"
	"cmp"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// BraidBlockCounts tracks rendered Braid visual block containers found in HTML.
type BraidBlockCounts struct {
	Diagrams   int `json:"diagrams"`
	Charts     int `json:"charts"`
	Cards      int `json:"cards"`
	Steps      int `json:"steps"`
	Callouts   int `json:"callouts"`
	Snippets   int `json:"snippets"`
	Compares   int `json:"compares"`
	Accordions int `json:"accordions"`
	Schemas    int `json:"schemas"`
	Transforms int `json:"transforms"`
	Scenarios  int `json:"scenarios"`
}

func (c BraidBlockCounts) Total() int {
	return c.Diagrams + c.Charts + c.Cards + c.Steps + c.Callouts + c.Snippets + c.Compares + c.Accordions + c.Schemas + c.Transforms + c.Scenarios
}

// AuditResult summarizes deterministic checks on a generated HTML explainer (and
// optional Markdown source) after an eval cell finishes.
type AuditResult struct {
	HTMLFound      bool             `json:"html_found"`
	HTMLPath       string           `json:"html_path,omitempty"`
	HTMLBytes      int              `json:"html_bytes"`
	MDPath         string           `json:"md_path,omitempty"`
	MDBytes        int              `json:"md_bytes,omitempty"`
	ExtraHTMLFiles []string         `json:"extra_html_files,omitempty"`
	ZeroJS         bool             `json:"zero_js"`
	JSViolations   []string         `json:"js_violations,omitempty"`
	SelfContained  bool             `json:"self_contained"`
	ExternalRefs   []string         `json:"external_refs,omitempty"`
	SVGCount       int              `json:"svg_count"`
	HasStyle       bool             `json:"has_style"`
	HeadingCount   int              `json:"heading_count"`
	DetailsCount   int              `json:"details_count"`
	TableCount     int              `json:"table_count"`
	CodeBlockCount int              `json:"code_block_count"`
	BraidBlocks    BraidBlockCounts `json:"braid_blocks"`
}

// SnapshotFiles records all regular files under dir (as slash-normalized relative
// paths) while skipping metadata and skill directories (.git, .agents, .claude).
func SnapshotFiles(dir string) (map[string]struct{}, error) {
	files := make(map[string]struct{})
	err := walkRegularFiles(dir, func(rel, _ string, _ fs.DirEntry) error {
		files[rel] = struct{}{}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("snapshot files in %q: %w", dir, err)
	}
	return files, nil
}

func walkRegularFiles(dir string, fn func(rel, abs string, d fs.DirEntry) error) error {
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == dir {
			return nil
		}
		if d.IsDir() {
			if isIgnoredAuditDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return fmt.Errorf("relative path for %q: %w", path, err)
		}
		return fn(filepath.ToSlash(rel), path, d)
	})
}

func isIgnoredAuditDir(name string) bool {
	switch name {
	case ".git", ".agents", ".claude":
		return true
	}
	return false
}

type discoveredFile struct {
	rel     string
	abs     string
	size    int64
	modNano int64
}

// DiscoverAndAudit finds newly generated .html (and optional .md) artifacts in
// workDir compared to preRun, then runs AuditHTML on the primary HTML file.
func DiscoverAndAudit(workDir string, preRun map[string]struct{}, arm Arm) (AuditResult, error) {
	var htmlFiles []discoveredFile
	var mdFiles []discoveredFile

	err := walkRegularFiles(workDir, func(rel, abs string, d fs.DirEntry) error {
		if _, existed := preRun[rel]; existed {
			return nil
		}

		ext := strings.ToLower(filepath.Ext(rel))
		if ext != ".html" && ext != ".htm" && ext != ".md" {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return fmt.Errorf("stat %q: %w", rel, err)
		}
		entry := discoveredFile{
			rel:     rel,
			abs:     abs,
			size:    info.Size(),
			modNano: info.ModTime().UnixNano(),
		}
		if ext == ".md" {
			mdFiles = append(mdFiles, entry)
		} else {
			htmlFiles = append(htmlFiles, entry)
		}
		return nil
	})
	if err != nil {
		return AuditResult{}, fmt.Errorf("scan workspace %q: %w", workDir, err)
	}

	var res AuditResult
	if len(htmlFiles) == 0 {
		if md, ok := selectMarkdownFile("", mdFiles, arm); ok {
			res.MDPath = md.rel
			res.MDBytes = int(md.size)
		}
		return res, nil
	}

	sortHTMLCandidates(htmlFiles, arm)
	primary := htmlFiles[0]

	//nolint:gosec // G304: primary.abs was discovered inside the eval workspace by WalkDir.
	data, err := os.ReadFile(primary.abs)
	if err != nil {
		return AuditResult{}, fmt.Errorf("read generated HTML %q: %w", primary.rel, err)
	}

	res = AuditHTML(data)
	res.HTMLFound = true
	res.HTMLPath = primary.rel
	res.HTMLBytes = len(data)
	for _, extra := range htmlFiles[1:] {
		res.ExtraHTMLFiles = append(res.ExtraHTMLFiles, extra.rel)
	}

	if md, ok := selectMarkdownFile(primary.rel, mdFiles, arm); ok {
		res.MDPath = md.rel
		res.MDBytes = int(md.size)
	}
	return res, nil
}

func sortHTMLCandidates(files []discoveredFile, arm Arm) {
	slices.SortFunc(files, func(a, b discoveredFile) int {
		if arm == ArmBraid {
			aBraid := isBraidDirPath(a.rel)
			bBraid := isBraidDirPath(b.rel)
			if aBraid != bBraid {
				if aBraid {
					return -1
				}
				return 1
			}
		}
		// Prefer newest, then largest, then deterministic path order.
		if c := cmp.Compare(b.modNano, a.modNano); c != 0 {
			return c
		}
		if c := cmp.Compare(b.size, a.size); c != 0 {
			return c
		}
		return cmp.Compare(a.rel, b.rel)
	})
}

func selectMarkdownFile(htmlRel string, mdFiles []discoveredFile, arm Arm) (discoveredFile, bool) {
	if len(mdFiles) == 0 {
		return discoveredFile{}, false
	}

	// Exact sibling stem match (e.g. .braid/foo.html -> .braid/foo.md) wins first.
	if htmlRel != "" {
		wantStem := strings.TrimSuffix(htmlRel, filepath.Ext(htmlRel)) + ".md"
		for _, f := range mdFiles {
			if f.rel == wantStem {
				return f, true
			}
		}
	}

	if arm == ArmBraid {
		var inBraid []discoveredFile
		for _, f := range mdFiles {
			if isBraidDirPath(f.rel) {
				inBraid = append(inBraid, f)
			}
		}
		if len(inBraid) > 0 {
			slices.SortFunc(inBraid, func(a, b discoveredFile) int {
				if c := cmp.Compare(b.modNano, a.modNano); c != 0 {
					return c
				}
				return cmp.Compare(a.rel, b.rel)
			})
			return inBraid[0], true
		}
	}

	if len(mdFiles) == 1 {
		return mdFiles[0], true
	}
	return discoveredFile{}, false
}

func isBraidDirPath(rel string) bool {
	return strings.HasPrefix(rel, ".braid/")
}

// AuditHTML parses HTML bytes with golang.org/x/net/html and checks zero-JS
// compliance, offline self-containment, and structural visual signals.
func AuditHTML(htmlBytes []byte) AuditResult {
	res := AuditResult{
		HTMLBytes:     len(htmlBytes),
		ZeroJS:        true,
		SelfContained: true,
	}

	root, err := html.Parse(bytes.NewReader(htmlBytes))
	if err != nil {
		res.ZeroJS = false
		res.SelfContained = false
		res.JSViolations = append(res.JSViolations, fmt.Sprintf("html parse error: %v", err))
		return res
	}

	var walk func(n *html.Node, inPopover, inVisuallyHidden, inSchema, inScenario bool, svgDepth, preDepth int)
	walk = func(n *html.Node, inPopover, inVisuallyHidden, inSchema, inScenario bool, svgDepth, preDepth int) {
		if n.Type == html.ElementNode {
			tag := strings.ToLower(n.Data)
			nextInPopover := inPopover || hasClass(n, "braid-diagram-popover")
			nextInVisuallyHidden := inVisuallyHidden || hasClass(n, "visually-hidden")
			nextInSchema := inSchema || hasClass(n, "braid-schema")
			nextInScenario := inScenario || hasClass(n, "braid-scenario")

			checkZeroJSNode(n, tag, &res)
			checkSelfContainedNode(n, tag, &res)

			// Count structural elements outside Braid's duplicate zoom lightbox so
			// diagrams and content blocks are compared 1:1 against baseline HTML.
			nextSVGDepth := svgDepth
			nextPreDepth := preDepth
			switch tag {
			case "svg":
				// Exclude decorative legend swatches (e.g. line-chart dash keys) so
				// SVGCount tracks real diagrams and charts 1:1.
				if !nextInPopover && svgDepth == 0 && !hasClass(n, "braid-chart-line-swatch") {
					res.SVGCount++
				}
				nextSVGDepth++
			case "pre":
				if !nextInPopover && preDepth == 0 {
					res.CodeBlockCount++
				}
				nextPreDepth++
			case "style":
				cssText := collectTextContent(n)
				if strings.TrimSpace(cssText) != "" {
					res.HasStyle = true
					checkCSSExternalRefs(cssText, "<style>", &res)
				}
			case "h1", "h2", "h3", "h4", "h5", "h6":
				if !nextInPopover {
					res.HeadingCount++
				}
			case "details":
				if !nextInPopover {
					res.DetailsCount++
				}
			case "table":
				// Exclude screen-reader fallback tables (e.g. inside SVG charts) so
				// TableCount tracks visible rendered tables only.
				if !nextInPopover && !nextInVisuallyHidden {
					res.TableCount++
				}
			}

			countBraidBlocks(n, inSchema, inScenario, &res.BraidBlocks)

			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, nextInPopover, nextInVisuallyHidden, nextInSchema, nextInScenario, nextSVGDepth, nextPreDepth)
			}
			return
		}

		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, inPopover, inVisuallyHidden, inSchema, inScenario, svgDepth, preDepth)
		}
	}
	walk(root, false, false, false, false, 0, 0)

	res.ZeroJS = len(res.JSViolations) == 0
	res.SelfContained = len(res.ExternalRefs) == 0
	return res
}

func checkZeroJSNode(n *html.Node, tag string, res *AuditResult) {
	if tag == "script" {
		res.JSViolations = append(res.JSViolations, "<script> element")
	}
	for _, attr := range n.Attr {
		key := strings.ToLower(attr.Key)
		if len(key) > 2 && strings.HasPrefix(key, "on") {
			res.JSViolations = append(res.JSViolations, fmt.Sprintf("inline event handler %s on <%s>", attr.Key, tag))
		}
		if isURLAttr(key) {
			trimmed := strings.ToLower(strings.TrimSpace(attr.Val))
			if strings.HasPrefix(trimmed, "javascript:") || strings.HasPrefix(trimmed, "vbscript:") {
				res.JSViolations = append(res.JSViolations, fmt.Sprintf("script URL %q in %s on <%s>", truncateRef(attr.Val), attr.Key, tag))
			}
		}
	}
}

func checkSelfContainedNode(n *html.Node, tag string, res *AuditResult) {
	for _, attr := range n.Attr {
		key := strings.ToLower(attr.Key)
		if key == "style" {
			checkCSSExternalRefs(attr.Val, fmt.Sprintf("<%s style>", tag), res)
			continue
		}

		if !isResourceAttr(tag, key) {
			continue
		}

		if key == "srcset" {
			for _, candidateURL := range parseSrcsetURLs(attr.Val) {
				if isExternalOrFileRef(candidateURL) {
					res.ExternalRefs = append(res.ExternalRefs, fmt.Sprintf("<%s srcset=%q>", tag, truncateRef(candidateURL)))
				}
			}
			continue
		}

		if isExternalOrFileRef(attr.Val) {
			res.ExternalRefs = append(res.ExternalRefs, fmt.Sprintf("<%s %s=%q>", tag, key, truncateRef(attr.Val)))
		}
	}
}

func isURLAttr(key string) bool {
	switch key {
	case "href", "xlink:href", "src", "action", "formaction", "data", "poster":
		return true
	}
	return false
}

// isResourceAttr matches attributes that cause the browser to fetch an external
// asset on load or render (intentionally excluding clickable <a href> hyperlinks).
func isResourceAttr(tag, key string) bool {
	switch tag {
	case "link":
		return key == "href"
	case "script", "img", "iframe", "embed", "audio", "video", "source", "track":
		return key == "src" || key == "srcset" || key == "poster"
	case "object":
		return key == "data"
	case "image": // SVG <image href|xlink:href>
		return key == "href" || key == "xlink:href"
	}
	return false
}

func isExternalOrFileRef(raw string) bool {
	val := strings.TrimSpace(raw)
	if val == "" || strings.HasPrefix(val, "#") {
		return false
	}
	lower := strings.ToLower(val)
	if strings.HasPrefix(lower, "data:") {
		return false
	}
	if strings.HasPrefix(lower, "javascript:") || strings.HasPrefix(lower, "vbscript:") {
		// Script URLs are tracked under ZeroJS violations rather than external asset refs.
		return false
	}
	return true
}

// parseSrcsetURLs extracts candidate URLs per WHATWG HTML §4.8.4.3.6 without
// splitting on internal commas inside data: URIs (e.g. data:image/png;base64,AA==).
func parseSrcsetURLs(raw string) []string {
	var urls []string
	i := 0
	n := len(raw)

	for i < n {
		for i < n && (isASCIIWhitespace(raw[i]) || raw[i] == ',') {
			i++
		}
		if i >= n {
			break
		}

		start := i
		for i < n && !isASCIIWhitespace(raw[i]) {
			i++
		}
		token := raw[start:i]

		// Trim trailing candidate-separating commas (never touching internal data: commas).
		trimmed := strings.TrimRight(token, ",")
		if trimmed != "" {
			urls = append(urls, trimmed)
		}
		if len(trimmed) < len(token) {
			continue
		}

		// Skip optional descriptor (e.g. "2x", "480w") up to the next unparenthesized comma.
		parenDepth := 0
		for i < n {
			ch := raw[i]
			i++
			switch ch {
			case '(':
				parenDepth++
			case ')':
				if parenDepth > 0 {
					parenDepth--
				}
			case ',':
				if parenDepth == 0 {
					goto nextCandidate
				}
			}
		}
	nextCandidate:
	}

	return urls
}

func isASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}

// checkCSSExternalRefs performs a single-pass byte scan over CSS skipping
// /* ... */ comments and quoted string literals outside url(...), avoiding
// strings.ToLower byte-offset drift on multi-byte UTF-8 characters.
func checkCSSExternalRefs(css, source string, res *AuditResult) {
	n := len(css)
	for i := 0; i < n; {
		// Skip CSS comments.
		if css[i] == '/' && i+1 < n && css[i+1] == '*' {
			i += 2
			for i+1 < n && (css[i] != '*' || css[i+1] != '/') {
				i++
			}
			if i+1 < n {
				i += 2
			} else {
				i = n
			}
			continue
		}

		// Skip quoted strings outside url(...) (e.g. content: "url(https://...)").
		if css[i] == '\'' || css[i] == '"' {
			i = skipCSSString(css, i)
			continue
		}

		// Detect @import at-rule at an identifier boundary.
		if css[i] == '@' && (i == 0 || !isCSSIdentByte(css[i-1])) && hasASCIIPrefixFold(css[i+1:], "import") {
			after := i + 1 + len("import")
			if after == n || !isCSSIdentByte(css[after]) {
				res.ExternalRefs = append(res.ExternalRefs, fmt.Sprintf("CSS @import in %s", source))
				i = after
				continue
			}
		}

		// Detect url(...) at an identifier boundary.
		if (i == 0 || !isCSSIdentByte(css[i-1])) && hasASCIIPrefixFold(css[i:], "url(") {
			rawURL, nextIdx := parseCSSURLArg(css, i+len("url("))
			if isExternalOrFileRef(rawURL) {
				res.ExternalRefs = append(res.ExternalRefs, fmt.Sprintf("CSS url(%q) in %s", truncateRef(rawURL), source))
			}
			i = nextIdx
			continue
		}

		i++
	}
}

func parseCSSURLArg(css string, start int) (string, int) {
	n := len(css)
	i := start
	for i < n && isASCIIWhitespace(css[i]) {
		i++
	}
	if i >= n {
		return "", n
	}

	if css[i] == '\'' || css[i] == '"' {
		quote := css[i]
		i++
		valStart := i
		for i < n {
			if css[i] == '\\' && i+1 < n {
				i += 2
				continue
			}
			if css[i] == quote {
				val := css[valStart:i]
				i++
				for i < n && css[i] != ')' {
					i++
				}
				if i < n {
					i++
				}
				return val, i
			}
			i++
		}
		return css[valStart:n], n
	}

	valStart := i
	for i < n && css[i] != ')' {
		if css[i] == '\\' && i+1 < n {
			i += 2
			continue
		}
		i++
	}
	val := strings.TrimSpace(css[valStart:i])
	if i < n {
		i++
	}
	return val, i
}

func skipCSSString(css string, start int) int {
	quote := css[start]
	i := start + 1
	for i < len(css) {
		if css[i] == '\\' && i+1 < len(css) {
			i += 2
			continue
		}
		if css[i] == quote {
			return i + 1
		}
		i++
	}
	return len(css)
}

func hasASCIIPrefixFold(s, lowerPrefix string) bool {
	if len(s) < len(lowerPrefix) {
		return false
	}
	for i := range len(lowerPrefix) {
		b := s[i]
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		if b != lowerPrefix[i] {
			return false
		}
	}
	return true
}

func isCSSIdentByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '-' || b >= 0x80
}

func countBraidBlocks(n *html.Node, inSchema, inScenario bool, counts *BraidBlockCounts) {
	for _, attr := range n.Attr {
		if !strings.EqualFold(attr.Key, "class") {
			continue
		}
		for cls := range strings.FieldsSeq(attr.Val) {
			switch cls {
			case "braid-diagram":
				// A schema block's generated ERD nests .braid-diagram; count the
				// schema once rather than double-counting it as a separate diagram block.
				if !inSchema {
					counts.Diagrams++
				}
			case "braid-chart":
				// A scenario panel may embed .braid-chart; count the scenario once.
				if !inScenario {
					counts.Charts++
				}
			case "braid-cards":
				counts.Cards++
			case "braid-steps":
				counts.Steps++
			case "braid-callout":
				counts.Callouts++
			case "braid-snippet":
				counts.Snippets++
			case "braid-compare":
				counts.Compares++
			case "braid-accordion":
				counts.Accordions++
			case "braid-schema":
				counts.Schemas++
			case "braid-transform":
				counts.Transforms++
			case "braid-scenario":
				counts.Scenarios++
			}
		}
	}
}

func hasClass(n *html.Node, want string) bool {
	for _, attr := range n.Attr {
		if !strings.EqualFold(attr.Key, "class") {
			continue
		}
		for cls := range strings.FieldsSeq(attr.Val) {
			if cls == want {
				return true
			}
		}
	}
	return false
}

func collectTextContent(n *html.Node) string {
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode {
			b.WriteString(c.Data)
		}
	}
	return b.String()
}

func truncateRef(s string) string {
	const maxRunes = 96
	s = strings.TrimSpace(s)
	count := 0
	for i := range s {
		if count == maxRunes {
			return s[:i] + "..."
		}
		count++
	}
	return s
}
