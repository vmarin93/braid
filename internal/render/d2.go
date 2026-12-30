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
	"time"

	"github.com/d2lang/d2/d2ast"
	"github.com/d2lang/d2/d2layouts/d2dagrelayout"
	"github.com/d2lang/d2/d2lib"
	"github.com/d2lang/d2/d2parser"
	"github.com/d2lang/d2/d2renderers/d2fonts"
	"github.com/d2lang/d2/d2renderers/d2svg"
	"github.com/d2lang/d2/d2target"
	"github.com/d2lang/d2/d2themes/d2themescatalog"

	"github.com/vmarin93/braid/internal/spec"
)

const (
	defaultDiagramPad     int64   = 24
	defaultDiagramLayout          = "dagre"
	defaultDiagramTimeout         = 30 * time.Second
	wideDiagramMinWidth   float64 = 1350
	wideDiagramMinAspect  float64 = 3.5

	hintD2BuiltInShapes = "remove icon or shape: image and use built-in D2 shapes (e.g. cylinder, queue, person, cloud)"
	hintD2SafeLinks     = "use http, https, mailto, #anchor, or a relative link"
	hintD2OfflineMarkup = "remove raw HTML, scripts, event handlers, or external image/CSS references from the diagram"
	hintD2BuiltInClass  = "use a built-in class (entry, core, related, aux, store, external, danger, async) or declare it under classes:"

	// Built-in semantic D2 class prelude prepended to every diagram. Structural and
	// font-weight properties live here so Dagre measures boxes accurately; color
	// hierarchy lives in diagram.css using Braid's OKLCH light-dark() and data-accent tokens.
	builtinD2Prelude = `classes: {
  entry: { style.bold: true; style.border-radius: 8 }
  core: { style.bold: true; style.border-radius: 8 }
  related: { style.border-radius: 8 }
  aux: { style.border-radius: 8 }
  store: { shape: cylinder }
  external: { style.stroke-dash: 4; style.border-radius: 8 }
  danger: { style.bold: true; style.border-radius: 8 }
  async: { style.stroke-dash: 5 }
}
`
)

var (
	builtinD2PreludeLines = strings.Count(builtinD2Prelude, "\n")

	builtinD2Classes = map[string]struct{}{
		"entry":    {},
		"core":     {},
		"related":  {},
		"aux":      {},
		"store":    {},
		"external": {},
		"danger":   {},
		"async":    {},
	}

	// Curated Warm Paper & Ink light/dark hex overrides for standalone SVGs and D2's
	// internal paint-visibility checks. Inside Braid HTML pages, @layer components in
	// diagram.css maps these same theme slots to OKLCH light-dark() + data-accent tokens.
	braidLightThemeOverrides = &d2target.ThemeOverrides{
		N1:  new("#1c1917"),
		N2:  new("#575049"),
		N3:  new("#9a8b78"),
		N4:  new("#fef3c7"),
		N5:  new("#efe8dc"),
		N6:  new("#f6f1e9"),
		N7:  new("#fffdf9"),
		B1:  new("#c2410c"),
		B2:  new("#0e7490"),
		B3:  new("#ffedd5"),
		B4:  new("#fff7ed"),
		B5:  new("#faf6f0"),
		B6:  new("#fffdf9"),
		AA2: new("#0f766e"),
		AA4: new("#f0fdfa"),
		AA5: new("#ccfbf1"),
		AB4: new("#fffbeb"),
		AB5: new("#fef3c7"),
	}

	braidDarkThemeOverrides = &d2target.ThemeOverrides{
		N1:  new("#f5f0e8"),
		N2:  new("#b2a79a"),
		N3:  new("#75695c"),
		N4:  new("#3b2f15"),
		N5:  new("#292521"),
		N6:  new("#151311"),
		N7:  new("#1e1b18"),
		B1:  new("#fb923c"),
		B2:  new("#22d3ee"),
		B3:  new("#432512"),
		B4:  new("#2d1c12"),
		B5:  new("#26211d"),
		B6:  new("#1e1b18"),
		AA2: new("#2dd4bf"),
		AA4: new("#112b2c"),
		AA5: new("#163b3c"),
		AB4: new("#2d2312"),
		AB5: new("#3b2e16"),
	}
)

type diagramView struct {
	AriaLabel string
	PopoverID string
	IsWide    bool
	FontStyle template.HTML
	InlineSVG template.HTML
	ZoomSVG   template.HTML
}

var diagramTmpl = template.Must(template.New("diagram").Parse(
	`<figure class="braid-diagram{{ if .IsWide }} braid-diagram-wide{{ end }}" role="group" aria-label="{{ .AriaLabel }}">` +
		`{{ .FontStyle }}` +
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
// multi-board directives, unsafe links, unknown classes, or external CSS/image refs)
// are returned as ValidationErrors so callers can collect all document issues in one
// pass. Context cancellation and unexpected runtime failures are returned as the final error.
func RenderDiagram(ctx context.Context, block *spec.DiagramBlock, diagramNum int) (template.HTML, []spec.ValidationError, error) {
	localFonts := newDiagramFontRegistry()
	return renderDiagram(ctx, block, diagramNum, localFonts, true, "")
}

func renderDiagram(
	ctx context.Context,
	block *spec.DiagramBlock,
	diagramNum int,
	fonts *diagramFontRegistry,
	embedFontStyle bool,
	ariaLabelOverride string,
) (template.HTML, []spec.ValidationError, error) {
	return renderDiagramWithTimeout(ctx, block, diagramNum, fonts, embedFontStyle, ariaLabelOverride, defaultDiagramTimeout)
}

func renderDiagramWithTimeout(
	ctx context.Context,
	block *spec.DiagramBlock,
	diagramNum int,
	fonts *diagramFontRegistry,
	embedFontStyle bool,
	ariaLabelOverride string,
	timeout time.Duration,
) (template.HTML, []spec.ValidationError, error) {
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

	diagCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Pin styling, layout, scale, and non-animated compilation here so d2svg inherits
	// them from diagram.Config and vars.d2-config cannot override them.
	compileOpts := &d2lib.CompileOptions{
		Layout:             new(defaultDiagramLayout),
		LayoutFunc:         d2dagrelayout.DefaultLayout,
		ThemeID:            new(d2themescatalog.NeutralDefault.ID),
		DarkThemeID:        new(d2themescatalog.DarkMauve.ID),
		Sketch:             new(false),
		ThemeOverrides:     braidLightThemeOverrides,
		DarkThemeOverrides: braidDarkThemeOverrides,
		Pad:                new(defaultDiagramPad),
		Scale:              new(1.0),
		AnimateTweens:      new(false),
		// Leave FS nil to disable @imports outside internal/resolver, and leave Ruler nil
		// so each compile allocates a goroutine-safe ruler while sharing font atlases.
	}

	diagram, _, err := d2lib.Compile(diagCtx, builtinD2Prelude+block.Source, compileOpts)
	if err != nil {
		if ctx.Err() != nil {
			return "", nil, fmt.Errorf("compile d2 diagram: %w", err)
		}
		if errors.Is(diagCtx.Err(), context.DeadlineExceeded) {
			return "", []spec.ValidationError{diagramTimeoutError(block, timeout)}, nil
		}
		if isContextError(diagCtx, err) {
			return "", nil, fmt.Errorf("compile d2 diagram: %w", err)
		}
		return "", mapD2CompileErrors(block, err), nil
	}

	declaredClasses := extractDeclaredD2Classes(block.Source)
	if valErrs := validateDiagramTarget(block, diagram, declaredClasses); len(valErrs) > 0 {
		return "", valErrs, nil
	}

	// Compile once, serialize SVG twice with distinct salts so inline and popover copies
	// never share DOM IDs or unscoped CSS overlay rules under zero-JS rendering.
	// Compact diagrams shrink inline via max-inline-size: 100% and fit the zoom lightbox
	// with Scale -1.0 + Center; ultra-wide ribbons keep 1:1 Scale in both views so text
	// stays legible with horizontal scroll instead of crushing labels below readable size.
	inlineSVG, dims, valErrs, err := renderSVGVariant(ctx, diagCtx, timeout, block, diagram, diagramNum, "inline", 1.0, false, fonts)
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

	zoomSVG, _, valErrs, err := renderSVGVariant(ctx, diagCtx, timeout, block, diagram, diagramNum, "zoom", zoomScale, zoomCenter, fonts)
	if err != nil || len(valErrs) > 0 {
		return "", valErrs, err
	}

	var fontStyle template.HTML
	if embedFontStyle && fonts != nil {
		fontStyle = fonts.StyleTag()
	}

	ariaLabel := strings.TrimSpace(ariaLabelOverride)
	if ariaLabel == "" {
		ariaLabel = diagramAriaLabel(diagram, diagramNum)
	}

	view := diagramView{
		AriaLabel: ariaLabel,
		PopoverID: fmt.Sprintf("d2-zoom-%d", diagramNum),
		IsWide:    isWide,
		FontStyle: fontStyle,
		//nolint:gosec // G203: D2 SVG output is structurally verified zero-JS and offline-safe via sanitizeAndScopeSVGWithFonts.
		InlineSVG: template.HTML(inlineSVG),
		//nolint:gosec // G203: D2 SVG output is structurally verified zero-JS and offline-safe via sanitizeAndScopeSVGWithFonts.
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
	parentCtx context.Context,
	diagCtx context.Context,
	timeout time.Duration,
	block *spec.DiagramBlock,
	diagram *d2target.Diagram,
	diagramNum int,
	variant string,
	scale float64,
	center bool,
	fonts *diagramFontRegistry,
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

	rawSVG, err := d2svg.RenderContext(diagCtx, diagram, renderOpts)
	if err != nil {
		if parentCtx.Err() != nil {
			return "", svgDimensions{}, nil, fmt.Errorf("render d2 svg (%s): %w", variant, err)
		}
		if errors.Is(diagCtx.Err(), context.DeadlineExceeded) {
			return "", svgDimensions{}, []spec.ValidationError{diagramTimeoutError(block, timeout)}, nil
		}
		if isContextError(diagCtx, err) {
			return "", svgDimensions{}, nil, fmt.Errorf("render d2 svg (%s): %w", variant, err)
		}
		return "", svgDimensions{}, []spec.ValidationError{
			diagramValidationError(block, 0, err.Error(), d2ErrorHint(err.Error())),
		}, nil
	}

	scoped, dims, reason, hint, err := sanitizeAndScopeSVGWithFonts(rawSVG, salt, fonts, diagram.GetCorpus())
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

func diagramTimeoutError(block *spec.DiagramBlock, timeout time.Duration) spec.ValidationError {
	return diagramValidationError(
		block,
		0,
		fmt.Sprintf("d2 diagram compilation timed out after %s", timeout),
		"simplify the diagram by reducing node or edge count",
	)
}

func isContextError(ctx context.Context, err error) bool {
	return ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

func mapD2CompileErrors(block *spec.DiagramBlock, err error) []spec.ValidationError {
	mapOne := func(d2Err d2ast.Error) spec.ValidationError {
		line := block.SourceLine
		msg := strings.TrimSpace(strings.TrimPrefix(d2Err.Message, d2Err.Range.String()+": "))
		if block.SourceLine > 0 {
			// d2ast.Position.Line is 0-based inside the compiled input (prelude + body);
			// subtract builtinD2PreludeLines so line maps accurately relative to ```d2.
			userLine0 := max(0, d2Err.Range.Start.Line-builtinD2PreludeLines)
			line = block.SourceLine + userLine0 + 1
		}
		return diagramValidationError(block, line, msg, d2ErrorHint(msg))
	}

	var parseErr *d2parser.ParseError
	if errors.As(err, &parseErr) && len(parseErr.Errors) > 0 {
		out := make([]spec.ValidationError, 0, len(parseErr.Errors))
		for _, d2Err := range parseErr.Errors {
			out = append(out, mapOne(d2Err))
		}
		return out
	}

	if astErr, ok := errors.AsType[d2ast.Error](err); ok {
		return []spec.ValidationError{mapOne(astErr)}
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
	case strings.Contains(lower, "class ") && strings.Contains(lower, "not found"):
		return hintD2BuiltInClass
	default:
		return "check D2 syntax for unclosed quotes/braces, arrow operators (->), and valid shape properties"
	}
}

// extractDeclaredD2Classes scans top-level `classes: { ... }` and `classes.<name>`
// declarations in the author's D2 source so user-defined classes pass validation
// alongside Braid's built-in semantic vocabulary.
func extractDeclaredD2Classes(source string) map[string]struct{} {
	astMap, err := d2parser.Parse("", strings.NewReader(source), nil)
	if err != nil || astMap == nil {
		return nil
	}

	declared := make(map[string]struct{})
	for _, node := range astMap.Nodes {
		mk := node.MapKey
		if mk == nil || mk.Key == nil || len(mk.Key.Path) == 0 {
			continue
		}
		first := mk.Key.Path[0].Unbox()
		if first == nil || !strings.EqualFold(first.ScalarString(), "classes") {
			continue
		}
		if len(mk.Key.Path) >= 2 {
			if name := mk.Key.Path[1].Unbox(); name != nil {
				declared[strings.ToLower(name.ScalarString())] = struct{}{}
			}
			continue
		}
		if mk.Value.Map == nil {
			continue
		}
		for _, child := range mk.Value.Map.Nodes {
			if child.MapKey == nil || child.MapKey.Key == nil || len(child.MapKey.Key.Path) == 0 {
				continue
			}
			if name := child.MapKey.Key.Path[0].Unbox(); name != nil {
				declared[strings.ToLower(name.ScalarString())] = struct{}{}
			}
		}
	}
	return declared
}

func validateDiagramTarget(block *spec.DiagramBlock, diagram *d2target.Diagram, declaredClasses map[string]struct{}) []spec.ValidationError {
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

	checkClasses := func(classes []string, label string, isEdge bool) {
		for _, cls := range classes {
			if _, isBuiltin := builtinD2Classes[cls]; isBuiltin {
				if isEdge && cls == "store" {
					errs = append(errs, diagramValidationError(
						block, 0,
						fmt.Sprintf("%s uses shape-only class %q on a connection", label, cls),
						"use async or danger on connections, and reserve store for database/storage nodes",
					))
				}
				continue
			}
			if _, isDeclared := declaredClasses[strings.ToLower(cls)]; isDeclared {
				continue
			}
			errs = append(errs, diagramValidationError(
				block, 0,
				fmt.Sprintf("%s uses unknown class %q", label, cls),
				hintD2BuiltInClass,
			))
		}
	}

	checkShape := func(s d2target.Shape, label string) {
		checkClasses(s.Classes, label, false)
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
		checkClasses(c.Classes, label, true)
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

func sanitizeAndScopeSVG(rawSVG []byte, prefix string) (scoped string, dims svgDimensions, reason, hint string, err error) {
	return sanitizeAndScopeSVGWithFonts(rawSVG, prefix, nil, "")
}

// sanitizeAndScopeSVGWithFonts validates every SVG XML token against Braid's zero-JS
// and offline invariants, scopes D2's unscoped <style> overlay selectors to the SVG's
// diagramHash, prefixes un-salted element IDs structurally without mutating visible
// text nodes, hoists @font-face rules when fonts != nil, and wraps D2's <style> block
// in @layer d2 so diagram.css (@layer components) can cleanly theme it.
func sanitizeAndScopeSVGWithFonts(rawSVG []byte, prefix string, fonts *diagramFontRegistry, extraCorpus string) (scoped string, dims svgDimensions, reason, hint string, err error) {
	diagramHash, dims, unscoped, renderedText, err := scanSVGMetadata(rawSVG)
	if err != nil {
		return "", svgDimensions{}, "", "", err
	}
	fullCorpus := extraCorpus + renderedText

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
					scopedCSS := scopeStyleBlock(css, diagramHash, prefix, unscoped)
					if fonts != nil {
						scopedCSS = hoistStyleFonts(scopedCSS, fonts, fullCorpus)
					}
					if strings.TrimSpace(scopedCSS) != "" {
						out.WriteString("@layer d2{")
						out.WriteString(scopedCSS)
						out.WriteByte('}')
					}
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
// every element ID that does not already embed the diagramHash token, and all
// rendered text content (for page-wide font subsetting).
func scanSVGMetadata(rawSVG []byte) (string, svgDimensions, map[string]struct{}, string, error) {
	dec := xml.NewDecoder(bytes.NewReader(rawSVG))
	var diagramHash string
	var dims svgDimensions
	var allIDs []string
	var textBuf strings.Builder
	seenRootSVG := false
	styleDepth := 0

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", svgDimensions{}, nil, "", fmt.Errorf("parse svg xml: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			local := strings.ToLower(t.Name.Local)
			if local == "style" {
				styleDepth++
				continue
			}
			isSVG := local == "svg"
			for _, attr := range t.Attr {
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
		case xml.EndElement:
			if strings.EqualFold(t.Name.Local, "style") && styleDepth > 0 {
				styleDepth--
			}
		case xml.CharData:
			if styleDepth == 0 {
				textBuf.Write(t)
			}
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
	return diagramHash, dims, unscoped, textBuf.String(), nil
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
	case "script", "foreignobject", "image", "feimage", "iframe", "object", "embed", "link", "base",
		"set", "animate", "animatemotion", "animatetransform":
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

type standardD2FontSpec struct {
	role   string
	family d2fonts.FontFamily
	style  d2fonts.FontStyle
}

var standardD2Fonts = [...]standardD2FontSpec{
	{role: "regular", family: d2fonts.SourceSansPro, style: d2fonts.FONT_STYLE_REGULAR},
	{role: "semibold", family: d2fonts.SourceSansPro, style: d2fonts.FONT_STYLE_SEMIBOLD},
	{role: "bold", family: d2fonts.SourceSansPro, style: d2fonts.FONT_STYLE_BOLD},
	{role: "italic", family: d2fonts.SourceSansPro, style: d2fonts.FONT_STYLE_ITALIC},
	{role: "mono", family: d2fonts.SourceCodePro, style: d2fonts.FONT_STYLE_REGULAR},
	{role: "mono-semibold", family: d2fonts.SourceCodePro, style: d2fonts.FONT_STYLE_SEMIBOLD},
	{role: "mono-bold", family: d2fonts.SourceCodePro, style: d2fonts.FONT_STYLE_BOLD},
	{role: "mono-italic", family: d2fonts.SourceCodePro, style: d2fonts.FONT_STYLE_ITALIC},
}

type standardFaceState struct {
	firstURI string
	multiple bool
	corpus   strings.Builder
}

type customFaceEntry struct {
	family string
	uri    string
}

// diagramFontRegistry hoists and deduplicates D2 @font-face declarations across
// inline+zoom copies and multiple diagrams on the same page.
//
// For standard D2 faces (SourceSansPro / SourceCodePro):
//   - If every occurrence shares one identical subset URI (e.g., inline + zoom of 1 diagram),
//     that minimal subset URI is emitted once verbatim.
//   - If multiple diagrams require different glyph subsets of the same face, a single
//     page-wide WOFF2 subset is generated from their union corpus via d2fonts so each
//     face is still emitted at most once per page.
//
// Any non-standard/fallback face is deduplicated by exact data URI.
type diagramFontRegistry struct {
	standard   map[string]*standardFaceState
	customByID map[string]string
	customList []customFaceEntry
}

func newDiagramFontRegistry() *diagramFontRegistry {
	return &diagramFontRegistry{
		standard:   make(map[string]*standardFaceState),
		customByID: make(map[string]string),
	}
}

func (r *diagramFontRegistry) register(origFamily, uri, corpus string) string {
	if role, ok := parseStandardD2FontRole(origFamily); ok {
		st, exists := r.standard[role]
		if !exists {
			st = &standardFaceState{firstURI: uri}
			r.standard[role] = st
		} else if st.firstURI != uri {
			st.multiple = true
		}
		st.corpus.WriteString(corpus)
		return "braid-d2-font-" + role
	}

	if existing, ok := r.customByID[uri]; ok {
		return existing
	}
	family := fmt.Sprintf("braid-d2-font-custom-%d", len(r.customList)+1)
	r.customByID[uri] = family
	r.customList = append(r.customList, customFaceEntry{family: family, uri: uri})
	return family
}

func (r *diagramFontRegistry) StyleTag() template.HTML {
	if r == nil || (len(r.standard) == 0 && len(r.customList) == 0) {
		return ""
	}

	var b strings.Builder
	for _, spec := range standardD2Fonts {
		st, ok := r.standard[spec.role]
		if !ok {
			continue
		}
		uri := st.firstURI
		if st.multiple {
			uri = spec.family.Font(0, spec.style).GetSVGEncodedSubset(st.corpus.String())
		}
		writeHoistedFontFace(&b, "braid-d2-font-"+spec.role, uri)
	}
	for _, entry := range r.customList {
		writeHoistedFontFace(&b, entry.family, entry.uri)
	}
	if b.Len() == 0 {
		return ""
	}
	css := b.String()
	if strings.Contains(strings.ToLower(css), "</style") {
		return ""
	}
	//nolint:gosec // G203: css contains only validated/generated @font-face rules with base64 font data URIs.
	return template.HTML("<style>" + css + "</style>")
}

func writeHoistedFontFace(b *strings.Builder, family, uri string) {
	b.WriteString("@font-face{font-family:")
	b.WriteString(family)
	b.WriteString(";src:url(")
	if strings.ContainsAny(uri, " \t\r\n\f()'\"\\") {
		b.WriteByte('"')
		b.WriteString(uri)
		b.WriteByte('"')
	} else {
		b.WriteString(uri)
	}
	b.WriteString(")}")
}

func parseStandardD2FontRole(origFamily string) (string, bool) {
	_, role, ok := strings.Cut(origFamily, "-font-")
	if !ok {
		return "", false
	}
	for _, spec := range standardD2Fonts {
		if spec.role == role {
			return role, true
		}
	}
	return "", false
}

// hoistStyleFonts strips @font-face declarations from an SVG <style> block, registers
// them with fonts, and rewrites matching font-family references to the shared names.
func hoistStyleFonts(css string, fonts *diagramFontRegistry, corpus string) string {
	const marker = "@font-face"
	if fonts == nil || !strings.Contains(css, marker) {
		return css
	}

	var out strings.Builder
	out.Grow(len(css))
	var rename map[string]string

	rest := css
	for {
		idx := strings.Index(rest, marker)
		if idx == -1 {
			out.WriteString(rest)
			break
		}
		out.WriteString(rest[:idx])

		afterMarker := rest[idx+len(marker):]
		openIdx := strings.IndexByte(afterMarker, '{')
		if openIdx == -1 {
			out.WriteString(rest[idx:])
			break
		}
		closeIdx := strings.IndexByte(afterMarker[openIdx+1:], '}')
		if closeIdx == -1 {
			out.WriteString(rest[idx:])
			break
		}

		body := afterMarker[openIdx+1 : openIdx+1+closeIdx]
		origFamily, uri, ok := parseFontFaceRule(body)
		if !ok {
			// Preserve unexpected @font-face shapes intact.
			out.WriteString(rest[idx : idx+len(marker)+openIdx+1+closeIdx+1])
		} else {
			sharedFamily := fonts.register(origFamily, uri, corpus)
			if origFamily != sharedFamily {
				if rename == nil {
					rename = make(map[string]string)
				}
				rename[origFamily] = sharedFamily
			}
		}

		rest = afterMarker[openIdx+1+closeIdx+1:]
	}

	result := out.String()
	if len(rename) > 0 {
		result = rewriteFontFamilyDecls(result, rename)
	}
	return result
}

// rewriteFontFamilyDecls replaces exact font-family tokens matching keys in rename
// while respecting CSS quotes, optional colon whitespace, comma-separated fallback
// lists, and identifier boundaries (preventing prefix-overlap corruption).
func rewriteFontFamilyDecls(css string, rename map[string]string) string {
	const prop = "font-family"
	var out strings.Builder
	out.Grow(len(css))

	n := len(css)
	i := 0
	var quote byte

	for i < n {
		c := css[i]
		if quote != 0 {
			out.WriteByte(c)
			if c == '\\' && i+1 < n {
				i++
				out.WriteByte(css[i])
			} else if c == quote {
				quote = 0
			}
			i++
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			out.WriteByte(c)
			i++
			continue
		}

		if i+len(prop) <= n &&
			(i == 0 || !isCSSIdentByte(css[i-1])) &&
			strings.EqualFold(css[i:i+len(prop)], prop) {
			j := i + len(prop)
			for j < n && isCSSSpaceByte(css[j]) {
				j++
			}
			if j < n && css[j] == ':' {
				// Copy "font-family<ws>:" verbatim.
				out.WriteString(css[i : j+1])
				valStart := j + 1
				valEnd := scanCSSDeclValueEnd(css, valStart)
				out.WriteString(rewriteFontFamilyValue(css[valStart:valEnd], rename))
				i = valEnd
				continue
			}
		}

		out.WriteByte(c)
		i++
	}
	return out.String()
}

func scanCSSDeclValueEnd(css string, start int) int {
	var quote byte
	for i := start; i < len(css); i++ {
		c := css[i]
		if quote != 0 {
			if c == '\\' && i+1 < len(css) {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case ';', '}':
			return i
		}
	}
	return len(css)
}

func rewriteFontFamilyValue(val string, rename map[string]string) string {
	var out strings.Builder
	out.Grow(len(val))

	start := 0
	var quote byte
	flush := func(seg string) {
		lead := 0
		for lead < len(seg) && isCSSSpaceByte(seg[lead]) {
			lead++
		}
		trail := len(seg)
		for trail > lead && isCSSSpaceByte(seg[trail-1]) {
			trail--
		}
		token := seg[lead:trail]
		unquoted := unquoteCSSFontToken(token)
		if shared, ok := rename[unquoted]; ok {
			out.WriteString(seg[:lead])
			out.WriteString(shared)
			out.WriteString(seg[trail:])
			return
		}
		out.WriteString(seg)
	}

	for i := 0; i < len(val); i++ {
		c := val[i]
		if quote != 0 {
			if c == '\\' && i+1 < len(val) {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case ',':
			flush(val[start:i])
			out.WriteByte(',')
			start = i + 1
		}
	}
	flush(val[start:])
	return out.String()
}

func unquoteCSSFontToken(token string) string {
	if len(token) >= 2 && ((token[0] == '"' && token[len(token)-1] == '"') || (token[0] == '\'' && token[len(token)-1] == '\'')) {
		return token[1 : len(token)-1]
	}
	return token
}

func isCSSIdentByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '-' || b == '_'
}

func isCSSSpaceByte(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}

func parseFontFaceRule(body string) (family, uri string, ok bool) {
	for _, decl := range splitTopLevelCSSDeclarations(body) {
		prop, val, found := strings.Cut(decl, ":")
		if !found {
			continue
		}
		prop = strings.ToLower(strings.TrimSpace(prop))
		val = strings.TrimSpace(val)
		switch prop {
		case "font-family":
			family = strings.Trim(val, `"'`)
		case "src":
			if u, hasURL := extractSingleCSSURL(val); hasURL {
				uri = u
			}
		}
	}
	if family == "" || uri == "" {
		return "", "", false
	}
	return family, uri, true
}

// splitTopLevelCSSDeclarations splits a CSS declaration block on ';' while ignoring
// semicolons inside parentheses or quotes (such as `url(data:font/woff2;base64,...)`).
func splitTopLevelCSSDeclarations(body string) []string {
	var decls []string
	parenDepth := 0
	var quote byte
	start := 0
	for i := range len(body) {
		c := body[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '(':
			parenDepth++
		case ')':
			if parenDepth > 0 {
				parenDepth--
			}
		case ';':
			if parenDepth == 0 {
				decls = append(decls, body[start:i])
				start = i + 1
			}
		}
	}
	if start < len(body) {
		decls = append(decls, body[start:])
	}
	return decls
}

func extractSingleCSSURL(val string) (string, bool) {
	idx := indexFoldURL(val)
	if idx == -1 {
		return "", false
	}
	rawTarget, _, ok := strings.Cut(val[idx+4:], ")")
	if !ok {
		return "", false
	}
	target := strings.TrimSpace(rawTarget)
	target = strings.Trim(target, `"'`)
	if target == "" {
		return "", false
	}
	return target, true
}
