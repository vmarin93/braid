package render

import (
	"bytes"
	"errors"
	"fmt"
	"html/template"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	gmparser "github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	gmhtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/vmarin93/braid/internal/spec"
)

type cardItemView struct {
	Title   string
	File    string
	Summary template.HTML
	Quirk   template.HTML
	Tags    []string
}

type cardsView struct {
	Title     string
	AriaLabel string
	Items     []cardItemView
}

type stepItemView struct {
	Number string
	Title  string
	File   string
	Detail template.HTML
}

type stepsView struct {
	Title     string
	AriaLabel string
	Items     []stepItemView
}

type calloutView struct {
	Severity      spec.CalloutSeverity
	SeverityLabel string
	Title         string
	AriaLabel     string
	Body          template.HTML
}

type accordionItemView struct {
	Title string
	Body  template.HTML
	Open  bool
}

type accordionView struct {
	Title     string
	AriaLabel string
	Items     []accordionItemView
}

type proseView struct {
	Content template.HTML
}

var (
	cardsTmpl = template.Must(template.New("cards").Parse(
		`<figure class="braid-cards" role="group" aria-label="{{ .AriaLabel }}">` +
			`{{- if .Title }}<figcaption class="braid-cards-title">{{ .Title }}</figcaption>{{ end -}}` +
			`<ul class="braid-cards-grid" role="list">` +
			`{{- range .Items -}}` +
			`<li class="braid-card">` +
			`<div class="braid-card-head">` +
			`<span class="braid-card-title">{{ .Title }}</span>` +
			`{{- if .File }}<code class="braid-file-pill">{{ .File }}</code>{{ end -}}` +
			`</div>` +
			`<p class="braid-card-summary">{{ .Summary }}</p>` +
			`{{- if .Quirk }}<p class="braid-card-quirk"><span class="braid-card-quirk-label">Quirk</span> {{ .Quirk }}</p>{{ end -}}` +
			`{{- if .Tags -}}` +
			`<ul class="braid-card-tags" role="list">` +
			`{{- range .Tags }}<li class="braid-tag">{{ . }}</li>{{ end -}}` +
			`</ul>` +
			`{{- end -}}` +
			`</li>` +
			`{{- end -}}` +
			`</ul>` +
			`</figure>`,
	))

	stepsTmpl = template.Must(template.New("steps").Parse(
		`<figure class="braid-steps" role="group" aria-label="{{ .AriaLabel }}">` +
			`{{- if .Title }}<figcaption class="braid-steps-title">{{ .Title }}</figcaption>{{ end -}}` +
			`<ol class="braid-steps-list" role="list">` +
			`{{- range .Items -}}` +
			`<li class="braid-step">` +
			`<span class="braid-step-num" aria-hidden="true">{{ .Number }}</span>` +
			`<div class="braid-step-content">` +
			`<div class="braid-step-head">` +
			`<span class="braid-step-title">{{ .Title }}</span>` +
			`{{- if .File }}<code class="braid-file-pill">{{ .File }}</code>{{ end -}}` +
			`</div>` +
			`<p class="braid-step-detail">{{ .Detail }}</p>` +
			`</div>` +
			`</li>` +
			`{{- end -}}` +
			`</ol>` +
			`</figure>`,
	))

	calloutTmpl = template.Must(template.New("callout").Parse(
		`<div class="braid-callout braid-callout-{{ .Severity }}" role="note" data-severity="{{ .Severity }}" aria-label="{{ .AriaLabel }}">` +
			`<div class="braid-callout-head">` +
			`<span class="braid-callout-badge">{{ .SeverityLabel }}</span>` +
			`{{- if .Title }}<span class="braid-callout-title">{{ .Title }}</span>{{ end -}}` +
			`</div>` +
			`<div class="braid-prose braid-callout-body">{{ .Body }}</div>` +
			`</div>`,
	))

	accordionTmpl = template.Must(template.New("accordion").Parse(
		`<figure class="braid-accordion" role="group" aria-label="{{ .AriaLabel }}">` +
			`{{- if .Title }}<figcaption class="braid-accordion-title">{{ .Title }}</figcaption>{{ end -}}` +
			`{{- range .Items -}}` +
			`<details class="braid-accordion-item"{{ if .Open }} open{{ end }}>` +
			`<summary class="braid-accordion-summary"><span class="braid-accordion-item-title">{{ .Title }}</span></summary>` +
			`<div class="braid-prose braid-accordion-body">{{ .Body }}</div>` +
			`</details>` +
			`{{- end -}}` +
			`</figure>`,
	))

	proseTmpl = template.Must(template.New("prose").Parse(
		`<div class="braid-prose">{{ .Content }}</div>`,
	))

	// proseMarkdown renders safe GFM Markdown (without html.WithUnsafe) with
	// Chroma-highlighted code blocks, accessible task markers, and keyboard-scrollable tables.
	proseMarkdown = goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithParserOptions(
			gmparser.WithASTTransformers(
				util.Prioritized(&tableHeaderScopeTransformer{}, 600),
				util.Prioritized(&safeURLTransformer{}, 700),
			),
		),
		goldmark.WithRendererOptions(
			renderer.WithNodeRenderers(
				util.Prioritized(&proseCodeBlockRenderer{}, 400),
				util.Prioritized(&accessibleTableRenderer{}, 400),
				util.Prioritized(&accessibleTaskCheckBoxRenderer{}, 400),
				util.Prioritized(&offlineImageRenderer{}, 400),
			),
		),
	)

	// inlineMarkdown renders strictly inline Markdown (code spans, emphasis, strikethrough,
	// safe links) without block structures, raw HTML parsing, or <img> tags so prose inside
	// <p> stays valid HTML and generic type syntax like Result<T> is escaped rather than omitted.
	inlineMarkdown = newInlineMarkdown()
)

func newInlineMarkdown() goldmark.Markdown {
	p := gmparser.NewParser(
		gmparser.WithBlockParsers(
			util.Prioritized(inlineParagraphParser{BlockParser: gmparser.NewParagraphParser()}, 1000),
		),
		gmparser.WithInlineParsers(
			util.Prioritized(gmparser.NewCodeSpanParser(), 100),
			util.Prioritized(gmparser.NewLinkParser(), 200),
			util.Prioritized(gmparser.NewAutoLinkParser(), 300),
			util.Prioritized(gmparser.NewEmphasisParser(), 500),
			util.Prioritized(extension.NewStrikethroughParser(), 500),
			util.Prioritized(extension.NewLinkifyParser(), 999),
		),
		gmparser.WithASTTransformers(
			util.Prioritized(&safeURLTransformer{}, 700),
		),
	)

	r := renderer.NewRenderer(
		renderer.WithNodeRenderers(
			util.Prioritized(gmhtml.NewRenderer(), 1000),
			util.Prioritized(extension.NewStrikethroughHTMLRenderer(), 500),
			util.Prioritized(&inlineParagraphRenderer{}, 400),
			util.Prioritized(&offlineImageRenderer{}, 400),
		),
	)

	return goldmark.New(
		goldmark.WithParser(p),
		goldmark.WithRenderer(r),
	)
}

// RenderCards compiles a validated CardsBlock into a zero-JS concept glossary grid.
func RenderCards(block *spec.CardsBlock) (template.HTML, error) {
	if block == nil {
		return "", errors.New("render cards: block is nil")
	}

	title := strings.TrimSpace(block.Title)
	ariaLabel := title
	if ariaLabel == "" {
		ariaLabel = "Concept cards"
	}

	items := make([]cardItemView, 0, len(block.Items))
	for i, item := range block.Items {
		summaryHTML, err := renderInlineMarkdown(item.Summary)
		if err != nil {
			return "", fmt.Errorf("render cards: item #%d summary: %w", i+1, err)
		}

		var quirkHTML template.HTML
		if trimmedQuirk := strings.TrimSpace(item.Quirk); trimmedQuirk != "" {
			quirkHTML, err = renderInlineMarkdown(trimmedQuirk)
			if err != nil {
				return "", fmt.Errorf("render cards: item #%d quirk: %w", i+1, err)
			}
		}

		tags := make([]string, 0, len(item.Tags))
		for _, tag := range item.Tags {
			if trimmed := strings.TrimSpace(tag); trimmed != "" {
				tags = append(tags, trimmed)
			}
		}

		items = append(items, cardItemView{
			Title:   strings.TrimSpace(item.Title),
			File:    strings.TrimSpace(item.File),
			Summary: summaryHTML,
			Quirk:   quirkHTML,
			Tags:    tags,
		})
	}

	view := cardsView{
		Title:     title,
		AriaLabel: ariaLabel,
		Items:     items,
	}
	return execHTML(cardsTmpl, view, "cards template")
}

// RenderSteps compiles a validated StepsBlock into a zero-JS numbered execution timeline.
func RenderSteps(block *spec.StepsBlock) (template.HTML, error) {
	if block == nil {
		return "", errors.New("render steps: block is nil")
	}

	title := strings.TrimSpace(block.Title)
	ariaLabel := title
	if ariaLabel == "" {
		ariaLabel = "Execution steps"
	}

	items := make([]stepItemView, 0, len(block.Items))
	for i, item := range block.Items {
		detailHTML, err := renderInlineMarkdown(item.Detail)
		if err != nil {
			return "", fmt.Errorf("render steps: item #%d detail: %w", i+1, err)
		}

		items = append(items, stepItemView{
			Number: fmt.Sprintf("%02d", i+1),
			Title:  strings.TrimSpace(item.Title),
			File:   strings.TrimSpace(item.File),
			Detail: detailHTML,
		})
	}

	view := stepsView{
		Title:     title,
		AriaLabel: ariaLabel,
		Items:     items,
	}
	return execHTML(stepsTmpl, view, "steps template")
}

// RenderCallout compiles a validated CalloutBlock into a severity-badged note card
// with data-severity hooks for the pure-CSS :has() filter bar.
func RenderCallout(block *spec.CalloutBlock) (template.HTML, error) {
	if block == nil {
		return "", errors.New("render callout: block is nil")
	}
	if !block.Severity.IsValid() {
		return "", fmt.Errorf("render callout: unsupported callout severity %q", block.Severity)
	}

	bodyHTML, err := renderMarkdownFragment(block.Body)
	if err != nil {
		return "", fmt.Errorf("render callout: body: %w", err)
	}

	title := strings.TrimSpace(block.Title)
	sevLabel := calloutSeverityLabel(block.Severity)
	ariaLabel := sevLabel
	if title != "" {
		ariaLabel = sevLabel + ": " + title
	}

	view := calloutView{
		Severity:      block.Severity,
		SeverityLabel: sevLabel,
		Title:         title,
		AriaLabel:     ariaLabel,
		Body:          bodyHTML,
	}
	return execHTML(calloutTmpl, view, "callout template")
}

// RenderAccordion compiles a validated AccordionBlock into a zero-JS stack of
// native, non-exclusive <details> panels (all closed by default unless item.Open is true).
func RenderAccordion(block *spec.AccordionBlock) (template.HTML, error) {
	if block == nil {
		return "", errors.New("render accordion: block is nil")
	}

	title := strings.TrimSpace(block.Title)
	ariaLabel := title
	if ariaLabel == "" {
		ariaLabel = "Deep dives"
	}

	items := make([]accordionItemView, 0, len(block.Items))
	for i, item := range block.Items {
		bodyHTML, err := renderMarkdownFragment(item.Body)
		if err != nil {
			return "", fmt.Errorf("render accordion: item #%d body: %w", i+1, err)
		}

		items = append(items, accordionItemView{
			Title: strings.TrimSpace(item.Title),
			Body:  bodyHTML,
			Open:  item.Open,
		})
	}

	view := accordionView{
		Title:     title,
		AriaLabel: ariaLabel,
		Items:     items,
	}
	return execHTML(accordionTmpl, view, "accordion template")
}

// RenderMarkdown compiles a MarkdownBlock into safe, zero-JS HTML with GFM tables
// and Chroma-highlighted fenced code blocks.
func RenderMarkdown(block *spec.MarkdownBlock) (template.HTML, error) {
	if block == nil {
		return "", errors.New("render markdown: block is nil")
	}
	if strings.TrimSpace(block.Source) == "" {
		return "", nil
	}

	contentHTML, err := renderMarkdownFragment(block.Source)
	if err != nil {
		return "", fmt.Errorf("render markdown: %w", err)
	}
	if contentHTML == "" {
		return "", nil
	}

	return execHTML(proseTmpl, proseView{Content: contentHTML}, "prose template")
}

func renderMarkdownFragment(src string) (template.HTML, error) {
	if strings.TrimSpace(src) == "" {
		return "", nil
	}

	// Pass src unmodified so leading indentation on line 1 (e.g. an indented code block
	// or indented list) is preserved for Goldmark's block parser.
	var buf bytes.Buffer
	if err := proseMarkdown.Convert([]byte(src), &buf); err != nil {
		return "", fmt.Errorf("convert markdown: %w", err)
	}

	//nolint:gosec // G203: proseMarkdown runs Goldmark without html.WithUnsafe(), escaping raw HTML and blocking dangerous URLs.
	return template.HTML(strings.TrimSpace(buf.String())), nil
}

func renderInlineMarkdown(src string) (template.HTML, error) {
	if strings.TrimSpace(src) == "" {
		return "", nil
	}

	var buf bytes.Buffer
	if err := inlineMarkdown.Convert([]byte(src), &buf); err != nil {
		return "", fmt.Errorf("convert inline markdown: %w", err)
	}

	//nolint:gosec // G203: inlineMarkdown disables RawHTMLParser and html.WithUnsafe(), keeping output safe and inline-only.
	return template.HTML(strings.TrimSpace(buf.String())), nil
}

func calloutSeverityLabel(sev spec.CalloutSeverity) string {
	switch sev {
	case spec.CalloutSeverityInfo:
		return "Info"
	case spec.CalloutSeverityTip:
		return "Tip"
	case spec.CalloutSeverityWarning:
		return "Warning"
	case spec.CalloutSeverityDanger:
		return "Danger"
	default:
		return ""
	}
}

// safeURLTransformer enforces an explicit allowlist on Markdown link, image, and
// autolink destinations (relative URLs, fragments, http, https, mailto) so obfuscated
// or non-allowlisted schemes cannot slip past blacklist checks.
type safeURLTransformer struct{}

func (*safeURLTransformer) Transform(node *ast.Document, reader text.Reader, _ gmparser.Context) {
	src := reader.Source()
	var unsafeAutoLinks []*ast.AutoLink

	_ = ast.Walk(node, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch target := n.(type) {
		case *ast.Link:
			if !isSafeURL(target.Destination) {
				target.Destination = nil
			}
		case *ast.Image:
			if !isSafeURL(target.Destination) {
				target.Destination = nil
			}
		case *ast.AutoLink:
			if target.AutoLinkType == ast.AutoLinkURL && !isSafeURL(target.URL(src)) {
				unsafeAutoLinks = append(unsafeAutoLinks, target)
			}
		}
		return ast.WalkContinue, nil
	})

	// Replace unsafe autolinks after walking so sibling traversal is not disrupted.
	for _, al := range unsafeAutoLinks {
		if parent := al.Parent(); parent != nil {
			parent.ReplaceChild(parent, al, ast.NewString(al.Label(src)))
		}
	}
}

func isSafeURL(raw []byte) bool {
	if len(raw) == 0 {
		return true
	}

	resolved := util.UnescapePunctuations(raw)
	resolved = util.ResolveNumericReferences(resolved)
	resolved = util.ResolveEntityNames(resolved)

	for _, b := range resolved {
		if b < 0x20 || b == 0x7f {
			return false
		}
	}

	s := strings.TrimSpace(string(resolved))
	if s == "" || strings.HasPrefix(s, "#") || strings.HasPrefix(s, "/") {
		return true
	}

	// If a colon appears before any path/query/fragment delimiter, treat the prefix as a scheme
	// and allow only explicit safe schemes.
	end := strings.IndexAny(s, "/?#")
	prefix := s
	if end != -1 {
		prefix = s[:end]
	}
	scheme, _, hasColon := strings.Cut(prefix, ":")
	if !hasColon {
		return true
	}

	switch strings.ToLower(scheme) {
	case "http", "https", "mailto":
		return true
	default:
		return false
	}
}

type tableHeaderScopeTransformer struct{}

func (*tableHeaderScopeTransformer) Transform(node *ast.Document, _ text.Reader, _ gmparser.Context) {
	_ = ast.Walk(node, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		if n.Kind() != extast.KindTableHeader {
			return ast.WalkContinue, nil
		}
		for cell := n.FirstChild(); cell != nil; cell = cell.NextSibling() {
			if cell.Kind() == extast.KindTableCell {
				cell.SetAttributeString("scope", []byte("col"))
			}
		}
		return ast.WalkSkipChildren, nil
	})
}

type accessibleTableRenderer struct{}

func (r *accessibleTableRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(extast.KindTable, r.renderTable)
}

func (*accessibleTableRenderer) renderTable(
	w util.BufWriter, _ []byte, n ast.Node, entering bool,
) (ast.WalkStatus, error) {
	if entering {
		if _, err := w.WriteString(`<div class="braid-table-wrap" role="region" aria-label="Data table" tabindex="0"><table`); err != nil {
			return ast.WalkStop, err
		}
		if n.Attributes() != nil {
			gmhtml.RenderAttributes(w, n, extension.TableAttributeFilter)
		}
		if _, err := w.WriteString(">\n"); err != nil {
			return ast.WalkStop, err
		}
	} else {
		if _, err := w.WriteString("</table>\n</div>\n"); err != nil {
			return ast.WalkStop, err
		}
	}
	return ast.WalkContinue, nil
}

// accessibleTaskCheckBoxRenderer replaces unlabeled GFM <input type="checkbox"> elements
// with non-interactive status spans so checklists stay WCAG-compliant and cannot collide
// with pure-CSS :has(:checked) filters.
type accessibleTaskCheckBoxRenderer struct{}

func (r *accessibleTaskCheckBoxRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(extast.KindTaskCheckBox, r.renderTaskCheckBox)
}

func (*accessibleTaskCheckBoxRenderer) renderTaskCheckBox(
	w util.BufWriter, _ []byte, n ast.Node, entering bool,
) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	cb, ok := n.(*extast.TaskCheckBox)
	if !ok {
		return ast.WalkContinue, nil
	}

	markup := `<span class="braid-task-check" data-checked="false" aria-hidden="true">○</span><span class="visually-hidden">To do: </span>`
	if cb.IsChecked {
		markup = `<span class="braid-task-check" data-checked="true" aria-hidden="true">✓</span><span class="visually-hidden">Done: </span>`
	}
	if _, err := w.WriteString(markup); err != nil {
		return ast.WalkStop, err
	}
	return ast.WalkContinue, nil
}

type proseCodeBlockRenderer struct{}

func (r *proseCodeBlockRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindFencedCodeBlock, r.renderFencedCodeBlock)
	reg.Register(ast.KindCodeBlock, r.renderIndentedCodeBlock)
}

func (r *proseCodeBlockRenderer) renderFencedCodeBlock(
	w util.BufWriter, source []byte, n ast.Node, entering bool,
) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	fcb, ok := n.(*ast.FencedCodeBlock)
	if !ok {
		return ast.WalkContinue, nil
	}

	return r.writeHighlighted(w, collectNodeLines(fcb, source), fencedCodeLanguage(fcb, source))
}

func fencedCodeLanguage(fcb *ast.FencedCodeBlock, source []byte) string {
	if fcb.Info == nil {
		return ""
	}
	info := bytes.TrimSpace(fcb.Info.Segment.Value(source))
	if i := bytes.IndexAny(info, " \t"); i != -1 {
		info = info[:i]
	}
	return string(info)
}

func (r *proseCodeBlockRenderer) renderIndentedCodeBlock(
	w util.BufWriter, source []byte, n ast.Node, entering bool,
) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	cb, ok := n.(*ast.CodeBlock)
	if !ok {
		return ast.WalkContinue, nil
	}

	return r.writeHighlighted(w, collectNodeLines(cb, source), "")
}

func (*proseCodeBlockRenderer) writeHighlighted(w util.BufWriter, content, lang string) (ast.WalkStatus, error) {
	var lexer chroma.Lexer
	if lang != "" {
		lexer = lexers.Get(lang)
	}
	ariaLabel := "Code block"
	if lexer != nil {
		if cfg := lexer.Config(); cfg != nil && strings.TrimSpace(cfg.Name) != "" {
			ariaLabel = cfg.Name + " code block"
		}
	}

	highlighted, err := highlightWithLexer(content, lexer, codeFormatOptions{
		ariaLabel: ariaLabel,
		ensureLF:  true,
	})
	if err != nil {
		return ast.WalkStop, fmt.Errorf("highlight prose code block: %w", err)
	}
	if _, err := w.WriteString(highlighted); err != nil {
		return ast.WalkStop, err
	}
	if _, err := w.WriteString("\n"); err != nil {
		return ast.WalkStop, err
	}
	return ast.WalkSkipChildren, nil
}

func collectNodeLines(n ast.Node, source []byte) string {
	var b strings.Builder
	lines := n.Lines()
	for i := range lines.Len() {
		seg := lines.At(i)
		for range seg.Padding {
			b.WriteByte(' ')
		}
		b.Write(seg.Value(source))
	}
	return b.String()
}

// inlineParagraphParser wraps Goldmark's paragraph parser so 4-space/tab-indented
// lines after a blank line are still consumed as paragraph text instead of hitting
// noBlocksOpened and silently truncating the rest of the inline field.
type inlineParagraphParser struct {
	gmparser.BlockParser
}

func (inlineParagraphParser) CanAcceptIndentedLine() bool {
	return true
}

type inlineParagraphRenderer struct{}

func (r *inlineParagraphRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindParagraph, r.renderParagraph)
}

func (*inlineParagraphRenderer) renderParagraph(
	w util.BufWriter, _ []byte, n ast.Node, entering bool,
) (ast.WalkStatus, error) {
	if entering && n.PreviousSibling() != nil {
		if err := w.WriteByte(' '); err != nil {
			return ast.WalkStop, err
		}
	}
	return ast.WalkContinue, nil
}

// offlineImageRenderer omits <img> tags across prose and inline Markdown while
// still walking child alt-text nodes so compiled HTML stays offline-safe with no
// external image fetches or broken-image icons.
type offlineImageRenderer struct{}

func (r *offlineImageRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindImage, r.renderImage)
}

func (*offlineImageRenderer) renderImage(
	_ util.BufWriter, _ []byte, _ ast.Node, _ bool,
) (ast.WalkStatus, error) {
	return ast.WalkContinue, nil
}
