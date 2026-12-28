package render

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/url"
	"strconv"
	"strings"

	"github.com/d2lang/d2/d2layouts/d2dagrelayout"
	"github.com/d2lang/d2/d2lib"
	"github.com/d2lang/d2/d2parser"
	"github.com/d2lang/d2/d2renderers/d2svg"
	"github.com/d2lang/d2/d2target"
	"github.com/d2lang/d2/d2themes/d2themescatalog"

	"github.com/vmarin93/braid/internal/spec"
)

const (
	defaultDiagramPad    int64   = 24
	defaultDiagramLayout         = "dagre"
	wideDiagramMinWidth  float64 = 1350
	wideDiagramMinAspect float64 = 3.5

	hintD2BuiltInShapes = "remove icon or shape: image and use built-in D2 shapes (e.g. cylinder, queue, person, cloud)"
	hintD2SafeLinks     = "use http, https, mailto, #anchor, or a relative link"
	hintD2OfflineMarkup = "remove raw HTML, scripts, event handlers, or external image/CSS references from the diagram"
)

type diagramView struct {
	AriaLabel string
	PopoverID string
	IsWide    bool
	InlineSVG template.HTML
	ZoomSVG   template.HTML
}

var diagramTmpl = template.Must(template.New("diagram").Parse(
	`<figure class="braid-diagram{{ if .IsWide }} braid-diagram-wide{{ end }}" role="group" aria-label="{{ .AriaLabel }}">` +
		`<div class="braid-diagram-toolbar">` +
		`{{ if .IsWide }}<span class="braid-diagram-hint">Scroll horizontally or expand</span>{{ end }}` +
		`<button type="button" class="braid-diagram-zoom-btn" popovertarget="{{ .PopoverID }}" popovertargetaction="show" aria-label="Expand {{ .AriaLabel }}">Expand</button>` +
		`</div>` +
		`<div class="braid-diagram-canvas" tabindex="0">{{ .InlineSVG }}</div>` +
		`<dialog id="{{ .PopoverID }}" class="braid-diagram-popover" popover="auto" aria-label="Expanded {{ .AriaLabel }}">` +
		`<div class="braid-diagram-popover-bar">` +
		`<span class="braid-diagram-popover-title">{{ .AriaLabel }}</span>` +
		`<button type="button" class="braid-diagram-close-btn" popovertarget="{{ .PopoverID }}" popovertargetaction="hide">Close</button>` +
		`</div>` +
		`<div class="braid-diagram-popover-canvas" tabindex="0">{{ .ZoomSVG }}</div>` +
		`</dialog>` +
		`</figure>`,
))

// RenderDiagram compiles a validated DiagramBlock with Dagre into inline light/dark
// SVG markup paired with a zero-JS popover zoom lightbox.
//
// Author-fixable D2 syntax, layout-config, and safety errors (disallowed icons,
// multi-board directives, unsafe links, or external CSS/image refs) are returned as
// ValidationErrors so callers can collect all document issues in one pass. Context
// cancellation and unexpected runtime failures are returned as the final error.
func RenderDiagram(ctx context.Context, block *spec.DiagramBlock, diagramNum int) (template.HTML, []spec.ValidationError, error) {
	if ctx == nil {
		return "", nil, errors.New("render diagram: context is nil")
	}
	if err := ctx.Err(); err != nil {
		return "", nil, fmt.Errorf("render diagram: %w", err)
	}
	if block == nil {
		return "", nil, errors.New("render diagram: block is nil")
	}
	if diagramNum <= 0 {
		return "", nil, fmt.Errorf("render diagram: diagramNum must be >= 1 (got %d)", diagramNum)
	}
	if strings.TrimSpace(block.Source) == "" {
		return "", []spec.ValidationError{
			diagramValidationError(block, 0, "d2 diagram source is empty", "add at least one node or edge (e.g. a -> b)"),
		}, nil
	}

	// Pin styling, layout, scale, and non-animated compilation here so d2svg inherits
	// them from diagram.Config and vars.d2-config cannot override them.
	compileOpts := &d2lib.CompileOptions{
		Layout:             new(defaultDiagramLayout),
		LayoutFunc:         d2dagrelayout.DefaultLayout,
		ThemeID:            new(d2themescatalog.NeutralDefault.ID),
		DarkThemeID:        new(d2themescatalog.DarkMauve.ID),
		Sketch:             new(false),
		ThemeOverrides:     &d2target.ThemeOverrides{},
		DarkThemeOverrides: &d2target.ThemeOverrides{},
		Pad:                new(defaultDiagramPad),
		Scale:              new(1.0),
		AnimateTweens:      new(false),
		// Leave FS nil to disable @imports outside internal/resolver, and leave Ruler nil
		// so each compile allocates a goroutine-safe ruler while sharing font atlases.
	}

	diagram, _, err := d2lib.Compile(ctx, block.Source, compileOpts)
	if err != nil {
		if isContextError(ctx, err) {
			return "", nil, fmt.Errorf("compile d2 diagram: %w", err)
		}
		return "", mapD2CompileErrors(block, err), nil
	}

	if valErrs := validateDiagramTarget(block, diagram); len(valErrs) > 0 {
		return "", valErrs, nil
	}

	// Compile once, serialize SVG twice with distinct salts so inline and popover copies
	// never share DOM IDs or unscoped CSS overlay rules under zero-JS rendering.
	// Compact diagrams shrink inline via max-inline-size: 100% and fit the zoom lightbox
	// with Scale -1.0 + Center; ultra-wide ribbons keep 1:1 Scale in both views so text
	// stays legible with horizontal scroll instead of crushing labels below readable size.
	inlineSVG, dims, valErrs, err := renderSVGVariant(ctx, block, diagram, diagramNum, "inline", 1.0, false)
	if err != nil || len(valErrs) > 0 {
		return "", valErrs, err
	}

	isWide := dims.isWideRibbon()
	zoomScale := -1.0
	zoomCenter := true
	if isWide {
		zoomScale = 1.0
		zoomCenter = false
	}

	zoomSVG, _, valErrs, err := renderSVGVariant(ctx, block, diagram, diagramNum, "zoom", zoomScale, zoomCenter)
	if err != nil || len(valErrs) > 0 {
		return "", valErrs, err
	}

	view := diagramView{
		AriaLabel: diagramAriaLabel(diagram, diagramNum),
		PopoverID: fmt.Sprintf("d2-zoom-%d", diagramNum),
		IsWide:    isWide,
		//nolint:gosec // G203: D2 SVG output is structurally verified zero-JS and offline-safe via sanitizeAndScopeSVG.
		InlineSVG: template.HTML(inlineSVG),
		//nolint:gosec // G203: D2 SVG output is structurally verified zero-JS and offline-safe via sanitizeAndScopeSVG.
		ZoomSVG: template.HTML(zoomSVG),
	}
	rendered, err := execHTML(diagramTmpl, view, "diagram template")
	if err != nil {
		return "", nil, err
	}

	return rendered, nil, nil
}

type svgDimensions struct {
	width  float64
	height float64
}

func (d svgDimensions) isWideRibbon() bool {
	if d.width <= wideDiagramMinWidth || d.height <= 0 {
		return false
	}
	return d.width/d.height >= wideDiagramMinAspect
}

func renderSVGVariant(
	ctx context.Context,
	block *spec.DiagramBlock,
	diagram *d2target.Diagram,
	diagramNum int,
	variant string,
	scale float64,
	center bool,
) (string, svgDimensions, []spec.ValidationError, error) {
	salt := fmt.Sprintf("braid-d2-%d-%s", diagramNum, variant)
	// Leave Title empty so d2svg only sets role="img" + <title> when the author sets
	// vars.d2-config.title; otherwise <figure>/<dialog> aria-labels name the diagram
	// without hiding interactive SVG links from screen readers or adding hover tooltips.
	renderOpts := &d2svg.RenderOpts{
		NoXMLTag:    new(true),
		OmitVersion: new(true),
		Salt:        &salt,
		Scale:       &scale,
		Center:      &center,
	}

	rawSVG, err := d2svg.RenderContext(ctx, diagram, renderOpts)
	if err != nil {
		if isContextError(ctx, err) {
			return "", svgDimensions{}, nil, fmt.Errorf("render d2 svg (%s): %w", variant, err)
		}
		return "", svgDimensions{}, []spec.ValidationError{
			diagramValidationError(block, 0, err.Error(), d2ErrorHint(err.Error())),
		}, nil
	}

	scoped, dims, reason, hint, err := sanitizeAndScopeSVG(rawSVG, salt)
	if err != nil {
		return "", svgDimensions{}, nil, fmt.Errorf("process d2 svg (%s): %w", variant, err)
	}
	if reason != "" {
		return "", svgDimensions{}, []spec.ValidationError{
			diagramValidationError(block, 0, "rendered d2 diagram contains disallowed markup: "+reason, hint),
		}, nil
	}

	return scoped, dims, nil, nil
}

func diagramValidationError(block *spec.DiagramBlock, line int, msg, hint string) spec.ValidationError {
	if line <= 0 {
		line = block.SourceLine
	}
	return spec.ValidationError{
		BlockIndex: block.BlockIndex,
		BlockType:  block.BlockType(),
		Line:       line,
		Message:    msg,
		Hint:       hint,
	}
}

func diagramAriaLabel(diagram *d2target.Diagram, diagramNum int) string {
	if diagram.Config != nil {
		if title := strings.TrimSpace(diagram.Config.Title); title != "" {
			return title
		}
	}
	return fmt.Sprintf("Diagram %d", diagramNum)
}

func isContextError(ctx context.Context, err error) bool {
	return ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

func mapD2CompileErrors(block *spec.DiagramBlock, err error) []spec.ValidationError {
	var parseErr *d2parser.ParseError
	if errors.As(err, &parseErr) && len(parseErr.Errors) > 0 {
		out := make([]spec.ValidationError, 0, len(parseErr.Errors))
		for _, d2Err := range parseErr.Errors {
			line := block.SourceLine
			msg := strings.TrimSpace(d2Err.Message)
			if block.SourceLine > 0 {
				// d2ast.Position.Line is 0-based inside the fenced block body;
				// SourceLine points at the opening ```d2 fence line.
				line = block.SourceLine + d2Err.Range.Start.Line + 1
				msg = strings.TrimPrefix(msg, d2Err.Range.String()+": ")
			}
			out = append(out, diagramValidationError(block, line, msg, d2ErrorHint(msg)))
		}
		return out
	}

	msg := strings.TrimSpace(err.Error())
	return []spec.ValidationError{diagramValidationError(block, 0, msg, d2ErrorHint(msg))}
}

func d2ErrorHint(msg string) string {
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "import"):
		return "D2 file imports (@...) are disabled; inline diagram nodes directly"
	case strings.Contains(lower, "tala") || strings.Contains(lower, "layout"):
		return "only the built-in dagre layout engine is supported"
	case strings.Contains(lower, "html element") || strings.Contains(lower, "<script"):
		return "remove raw HTML tags from D2 Markdown labels"
	case strings.Contains(lower, "unsafe url scheme") || strings.Contains(lower, "unsafe link") || strings.Contains(lower, "unsafe href"):
		return hintD2SafeLinks
	default:
		return "check D2 syntax for unclosed quotes/braces, arrow operators (->), and valid shape properties"
	}
}

func validateDiagramTarget(block *spec.DiagramBlock, diagram *d2target.Diagram) []spec.ValidationError {
	var errs []spec.ValidationError

	if len(diagram.Layers) > 0 || len(diagram.Scenarios) > 0 || len(diagram.Steps) > 0 {
		errs = append(errs, diagramValidationError(
			block, 0,
			"multi-board D2 features (layers, scenarios, steps) are not supported",
			"split multi-board diagrams into separate d2 blocks",
		))
	}

	if len(diagram.Shapes) == 0 && len(diagram.Connections) == 0 && len(errs) == 0 {
		return []spec.ValidationError{
			diagramValidationError(block, 0, "d2 diagram has no shapes or connections", "add at least one node or edge (e.g. a -> b)"),
		}
	}

	checkShape := func(s d2target.Shape, label string) {
		if s.Icon != nil || strings.EqualFold(s.Type, d2target.ShapeImage) {
			errs = append(errs, diagramValidationError(
				block, 0,
				fmt.Sprintf("%s uses icon/image which is not supported in offline diagrams", label),
				hintD2BuiltInShapes,
			))
		}
		if strings.EqualFold(s.FillPattern, "grain") {
			errs = append(errs, diagramValidationError(
				block, 0,
				fmt.Sprintf("%s uses fill-pattern: grain which embeds raster PNG images", label),
				"use dots, lines, or paper instead of grain",
			))
		}
		if s.Link != "" && !isSafeURL([]byte(s.Link)) {
			errs = append(errs, diagramValidationError(
				block, 0,
				fmt.Sprintf("%s uses disallowed link URL %q", label, s.Link),
				hintD2SafeLinks,
			))
		}
	}

	checkConn := func(c d2target.Connection, label string) {
		if c.Icon != nil {
			errs = append(errs, diagramValidationError(
				block, 0,
				fmt.Sprintf("%s uses icon which is not supported in offline diagrams", label),
				"remove icon from the connection and use a text label instead",
			))
		}
		if c.Link != "" && !isSafeURL([]byte(c.Link)) {
			errs = append(errs, diagramValidationError(
				block, 0,
				fmt.Sprintf("%s uses disallowed link URL %q", label, c.Link),
				hintD2SafeLinks,
			))
		}
	}

	checkShape(diagram.Root, "diagram root")
	for _, s := range diagram.Shapes {
		checkShape(s, fmt.Sprintf("shape %q", s.ID))
	}
	for _, c := range diagram.Connections {
		checkConn(c, fmt.Sprintf("connection %q", c.ID))
	}
	if diagram.Legend != nil {
		for _, s := range diagram.Legend.Shapes {
			checkShape(s, fmt.Sprintf("legend shape %q", s.ID))
		}
		for _, c := range diagram.Legend.Connections {
			checkConn(c, fmt.Sprintf("legend connection %q", c.ID))
		}
	}

	return errs
}

// sanitizeAndScopeSVG validates every SVG XML token against Braid's zero-JS and offline
// invariants, scopes D2's unscoped <style> overlay selectors to the SVG's diagramHash,
// and prefixes un-salted element IDs structurally without mutating visible text nodes.
func sanitizeAndScopeSVG(rawSVG []byte, prefix string) (scoped string, dims svgDimensions, reason, hint string, err error) {
	diagramHash, dims, unscoped, err := scanSVGMetadata(rawSVG)
	if err != nil {
		return "", svgDimensions{}, "", "", err
	}

	dec := xml.NewDecoder(bytes.NewReader(rawSVG))
	var out strings.Builder
	out.Grow(len(rawSVG) + 256)
	styleDepth := 0
	var styleBuf strings.Builder

	for {
		tok, tokErr := dec.Token()
		if errors.Is(tokErr, io.EOF) {
			return out.String(), dims, "", "", nil
		}
		if tokErr != nil {
			return "", svgDimensions{}, "", "", fmt.Errorf("parse svg xml: %w", tokErr)
		}

		switch t := tok.(type) {
		case xml.ProcInst:
			return "", dims, fmt.Sprintf("contains XML processing instruction <?%s?>", t.Target), hintD2OfflineMarkup, nil
		case xml.Directive:
			return "", dims, "contains XML directive", hintD2OfflineMarkup, nil
		case xml.StartElement:
			if styleDepth > 0 {
				return "", dims, fmt.Sprintf("contains nested <%s> element inside <style>", t.Name.Local), hintD2OfflineMarkup, nil
			}
			local := strings.ToLower(t.Name.Local)
			if isDisallowedSVGElement(local) {
				return "", dims, fmt.Sprintf("contains <%s> element", t.Name.Local), hintD2OfflineMarkup, nil
			}

			out.WriteByte('<')
			out.WriteString(t.Name.Local)
			for _, attr := range t.Attr {
				attrName := strings.ToLower(attr.Name.Local)
				if len(attrName) > 2 && strings.HasPrefix(attrName, "on") {
					return "", dims, fmt.Sprintf("contains inline event handler attribute %q", attr.Name.Local), hintD2OfflineMarkup, nil
				}

				val := attr.Value
				switch attrName {
				case "href":
					if local == "a" {
						if !isSafeURL([]byte(val)) {
							return "", dims, fmt.Sprintf("contains unsafe href %q", val), hintD2SafeLinks, nil
						}
					} else if !strings.HasPrefix(val, "#") {
						return "", dims, fmt.Sprintf("contains external href %q on <%s>", val, t.Name.Local), hintD2OfflineMarkup, nil
					}
					val = rewriteFragmentRef(val, prefix, unscoped)
				case "id":
					if _, needsPrefix := unscoped[val]; needsPrefix {
						val = prefix + "-" + val
					}
				case "aria-labelledby", "aria-describedby":
					val = rewriteIDList(val, prefix, unscoped)
				default:
					if hasDisallowedCSSRef(val, attrName == "style") {
						return "", dims, fmt.Sprintf("contains external CSS reference in %q attribute", attr.Name.Local), hintD2OfflineMarkup, nil
					}
					val = rewriteCSSURLRefs(val, prefix, unscoped)
				}

				out.WriteByte(' ')
				out.WriteString(formatXMLAttrName(attr.Name))
				out.WriteString(`="`)
				if err := xml.EscapeText(&out, []byte(val)); err != nil {
					return "", svgDimensions{}, "", "", fmt.Errorf("escape svg attr %q: %w", attr.Name.Local, err)
				}
				out.WriteByte('"')
			}
			out.WriteByte('>')
			if local == "style" {
				styleDepth++
			}
		case xml.EndElement:
			if strings.EqualFold(t.Name.Local, "style") && styleDepth > 0 {
				styleDepth--
				if styleDepth == 0 {
					css := styleBuf.String()
					styleBuf.Reset()
					if reason, hint := validateSVGStyleCSS(css); reason != "" {
						return "", dims, reason, hint, nil
					}
					out.WriteString(scopeStyleBlock(css, diagramHash, prefix, unscoped))
				}
			}
			out.WriteString("</")
			out.WriteString(t.Name.Local)
			out.WriteByte('>')
		case xml.CharData:
			if styleDepth > 0 {
				// Accumulate the full <style> body so comments/CDATA cannot split forbidden sequences.
				styleBuf.Write(t)
			} else if err := xml.EscapeText(&out, t); err != nil {
				return "", svgDimensions{}, "", "", fmt.Errorf("escape svg text: %w", err)
			}
		case xml.Comment:
			// Strip XML comments from compiled SVG output.
		}
	}
}

// scanSVGMetadata reads D2's salted diagramHash class, root viewBox dimensions,
// and every element ID that does not already embed the diagramHash token.
func scanSVGMetadata(rawSVG []byte) (string, svgDimensions, map[string]struct{}, error) {
	dec := xml.NewDecoder(bytes.NewReader(rawSVG))
	var diagramHash string
	var dims svgDimensions
	var allIDs []string
	seenRootSVG := false

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", svgDimensions{}, nil, fmt.Errorf("parse svg xml: %w", err)
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		isSVG := strings.EqualFold(start.Name.Local, "svg")
		for _, attr := range start.Attr {
			switch attr.Name.Local {
			case "class":
				if diagramHash == "" && isSVG {
					diagramHash = extractDiagramHash(attr.Value)
				}
			case "viewBox":
				if !seenRootSVG && isSVG {
					dims = parseSVGViewBox(attr.Value)
				}
			case "id":
				if attr.Value != "" {
					allIDs = append(allIDs, attr.Value)
				}
			}
		}
		if isSVG {
			seenRootSVG = true
		}
	}

	hashToken := strings.TrimPrefix(diagramHash, "d2-")
	unscoped := make(map[string]struct{})
	for _, id := range allIDs {
		if hashToken != "" && strings.Contains(id, hashToken) {
			continue
		}
		unscoped[id] = struct{}{}
	}
	return diagramHash, dims, unscoped, nil
}

func parseSVGViewBox(raw string) svgDimensions {
	fields := strings.Fields(raw)
	if len(fields) != 4 {
		return svgDimensions{}
	}
	w, errW := strconv.ParseFloat(fields[2], 64)
	h, errH := strconv.ParseFloat(fields[3], 64)
	if errW != nil || errH != nil || w <= 0 || h <= 0 {
		return svgDimensions{}
	}
	return svgDimensions{width: w, height: h}
}

func extractDiagramHash(classAttr string) string {
	for field := range strings.FieldsSeq(classAttr) {
		if strings.HasPrefix(field, "d2-") && field != "d2-svg" {
			return field
		}
	}
	return ""
}

func isDisallowedSVGElement(local string) bool {
	switch local {
	case "script", "foreignobject", "image", "feimage", "iframe", "object", "embed", "link", "base":
		return true
	default:
		return false
	}
}

func formatXMLAttrName(name xml.Name) string {
	switch name.Space {
	case "":
		return name.Local
	case "xmlns":
		return "xmlns:" + name.Local
	case "http://www.w3.org/1999/xlink":
		return "xlink:" + name.Local
	case "http://www.w3.org/XML/1998/namespace":
		return "xml:" + name.Local
	default:
		return name.Local
	}
}

// validateSVGStyleCSS enforces HTML5 foreign-content safety and offline invariants
// on accumulated <svg><style> blocks. In HTML5, <svg><style> stays in foreign-content
// DATA state (not RAWTEXT), so any unescaped '<' can start a live <script> element.
func validateSVGStyleCSS(css string) (reason, hint string) {
	if strings.ContainsRune(css, '<') {
		return "contains disallowed '<' markup inside <style>", hintD2OfflineMarkup
	}
	if strings.ContainsRune(css, '\\') {
		return "contains disallowed CSS backslash escape inside <style>", hintD2OfflineMarkup
	}

	lower := strings.ToLower(css)
	if strings.Contains(lower, "@import") || strings.Contains(lower, "image-set(") {
		return "contains external CSS reference inside <style>", hintD2OfflineMarkup
	}

	for rest := lower; ; {
		idx := strings.Index(rest, "url(")
		if idx == -1 {
			return "", ""
		}
		after := strings.TrimLeft(rest[idx+4:], " \t\r\n")
		if strings.HasPrefix(after, "'") || strings.HasPrefix(after, `"`) {
			after = strings.TrimLeft(after[1:], " \t\r\n")
		}
		if !isAllowedStyleURLTarget(after) {
			return "contains external CSS url() inside <style>", hintD2OfflineMarkup
		}
		rest = rest[idx+4:]
	}
}

func isAllowedStyleURLTarget(lowerTarget string) bool {
	return strings.HasPrefix(lowerTarget, "#") ||
		strings.HasPrefix(lowerTarget, "data:application/font-woff;base64,") ||
		strings.HasPrefix(lowerTarget, "data:font/woff2;base64,")
}

// hasDisallowedCSSRef blocks external CSS fetches (url(...), image-set(...)) and
// backslash escape obfuscation inside style/paint attributes while permitting local
// fragment references like url(#shadow-filter).
func hasDisallowedCSSRef(val string, isStyle bool) bool {
	if isStyle && strings.ContainsRune(val, '\\') {
		return true
	}
	lower := strings.ToLower(val)
	if strings.Contains(lower, "image-set(") {
		return true
	}
	for rest := lower; ; {
		idx := strings.Index(rest, "url(")
		if idx == -1 {
			return false
		}
		after := strings.TrimLeft(rest[idx+4:], " \t\r\n")
		if strings.HasPrefix(after, "'") || strings.HasPrefix(after, `"`) {
			after = strings.TrimLeft(after[1:], " \t\r\n")
		}
		if !strings.HasPrefix(after, "#") {
			return true
		}
		rest = rest[idx+4:]
	}
}

func rewriteFragmentRef(val, prefix string, unscoped map[string]struct{}) string {
	if len(unscoped) == 0 || !strings.HasPrefix(val, "#") {
		return val
	}
	frag := val[1:]
	if _, ok := unscoped[frag]; ok {
		return "#" + prefix + "-" + frag
	}
	if unescaped, err := url.PathUnescape(frag); err == nil && unescaped != frag {
		if _, ok := unscoped[unescaped]; ok {
			return "#" + prefix + "-" + frag
		}
	}
	return val
}

func rewriteIDList(val, prefix string, unscoped map[string]struct{}) string {
	if len(unscoped) == 0 || strings.TrimSpace(val) == "" {
		return val
	}
	fields := strings.Fields(val)
	changed := false
	for i, id := range fields {
		if _, ok := unscoped[id]; ok {
			fields[i] = prefix + "-" + id
			changed = true
		}
	}
	if !changed {
		return val
	}
	return strings.Join(fields, " ")
}

// rewriteCSSURLRefs updates local fragment references inside CSS url(...) values
// (e.g. filter="url(#shadow-filter)" -> filter="url(#braid-d2-1-inline-shadow-filter)")
// when the referenced ID lacked D2's per-diagram salt hash.
func rewriteCSSURLRefs(val, prefix string, unscoped map[string]struct{}) string {
	if len(unscoped) == 0 || indexFoldURL(val) == -1 {
		return val
	}
	var out strings.Builder
	rest := val
	for {
		idx := indexFoldURL(rest)
		if idx == -1 {
			out.WriteString(rest)
			return out.String()
		}
		out.WriteString(rest[:idx+4])
		rest = rest[idx+4:]

		closeIdx := strings.IndexByte(rest, ')')
		if closeIdx == -1 {
			out.WriteString(rest)
			return out.String()
		}
		rawArg := rest[:closeIdx]
		trimmed := strings.TrimSpace(rawArg)
		quote := ""
		if len(trimmed) >= 2 && (trimmed[0] == '\'' || trimmed[0] == '"') && trimmed[len(trimmed)-1] == trimmed[0] {
			quote = trimmed[:1]
			trimmed = strings.TrimSpace(trimmed[1 : len(trimmed)-1])
		}
		if strings.HasPrefix(trimmed, "#") {
			if _, ok := unscoped[trimmed[1:]]; ok {
				out.WriteString(quote)
				out.WriteByte('#')
				out.WriteString(prefix)
				out.WriteByte('-')
				out.WriteString(trimmed[1:])
				out.WriteString(quote)
				out.WriteByte(')')
				rest = rest[closeIdx+1:]
				continue
			}
		}
		out.WriteString(rawArg)
		out.WriteByte(')')
		rest = rest[closeIdx+1:]
	}
}

func indexFoldURL(s string) int {
	for i := 0; i+4 <= len(s); i++ {
		if (s[i] == 'u' || s[i] == 'U') &&
			(s[i+1] == 'r' || s[i+1] == 'R') &&
			(s[i+2] == 'l' || s[i+2] == 'L') &&
			s[i+3] == '(' {
			return i
		}
	}
	return -1
}

// scopeStyleBlock prefixes D2's unscoped overlay/markdown/appendix CSS rules with
// .<diagramHash> so a hidden popover copy or later diagram cannot clobber inline SVGs.
func scopeStyleBlock(css, diagramHash, prefix string, unscoped map[string]struct{}) string {
	if diagramHash != "" {
		scope := "." + diagramHash + " "
		css = strings.NewReplacer(
			".dots-overlay{", scope+".dots-overlay{",
			".lines-overlay{", scope+".lines-overlay{",
			".paper-overlay{", scope+".paper-overlay{",
			".sketch-overlay-", scope+".sketch-overlay-",
			".md{", scope+".md{",
			".appendix ", scope+".appendix ",
		).Replace(css)
	}
	return rewriteCSSURLRefs(css, prefix, unscoped)
}
