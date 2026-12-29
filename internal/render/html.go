package render

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"slices"
	"strings"

	"golang.org/x/net/html"

	"github.com/vmarin93/braid/internal/assets"
	"github.com/vmarin93/braid/internal/spec"
)

const defaultDocumentTitle = "Walkthrough"

// Result holds the compiled standalone zero-JS HTML output and summary counts.
type Result struct {
	HTML         []byte
	ChapterCount int
	BlockCount   int
	DiagramCount int
	SnippetCount int
}

type metricView struct {
	Label string
	Value string
	Tone  spec.MetricTone
}

type calloutFilterOption struct {
	Severity spec.CalloutSeverity
	Label    string
	Count    int
}

type calloutFilterView struct {
	GroupName string
	Total     int
	Options   []calloutFilterOption
}

type chapterView struct {
	Number          string
	ID              string
	HeadingID       string
	Title           string
	HasCalloutScope bool
	Blocks          []template.HTML
}

type pageView struct {
	Title                string
	Subtitle             string
	Accent               spec.AccentColor
	StyleTag             template.HTML
	DiagramFontStyleTag  template.HTML
	Metrics              []metricView
	HasChapters          bool
	HasIntroCalloutScope bool
	IntroBlocks          []template.HTML
	Chapters             []chapterView
}

var (
	calloutSeverityOrder = [...]spec.CalloutSeverity{
		spec.CalloutSeverityInfo,
		spec.CalloutSeverityTip,
		spec.CalloutSeverityWarning,
		spec.CalloutSeverityDanger,
	}

	calloutFilterTmpl = template.Must(template.New("callout-filter").Parse(
		`<fieldset class="braid-callout-filter">` +
			`<legend class="visually-hidden">Filter callouts</legend>` +
			`<div class="braid-callout-filter-row">` +
			`<span class="braid-callout-filter-label" aria-hidden="true">Filter callouts</span>` +
			`<div class="braid-callout-filter-options">` +
			`<label class="braid-filter-pill" data-severity="all">` +
			`<input type="radio" name="{{ .GroupName }}" data-filter="all" class="visually-hidden" checked>` +
			`<span>All</span> <span class="braid-filter-count">{{ .Total }}</span>` +
			`</label>` +
			`{{- range .Options }}` +
			`<label class="braid-filter-pill" data-severity="{{ .Severity }}">` +
			`<input type="radio" name="{{ $.GroupName }}" data-filter="{{ .Severity }}" class="visually-hidden">` +
			`<span>{{ .Label }}</span> <span class="braid-filter-count">{{ .Count }}</span>` +
			`</label>` +
			`{{- end }}` +
			`</div>` +
			`</div>` +
			`</fieldset>`,
	))

	pageTmpl = template.Must(template.New("page").Parse(
		`<!DOCTYPE html>` +
			`<html lang="en" data-accent="{{ .Accent }}">` +
			`<head>` +
			`<meta charset="utf-8">` +
			`<meta name="viewport" content="width=device-width, initial-scale=1.0">` +
			`<meta name="color-scheme" content="light dark">` +
			`<title>{{ .Title }}</title>` +
			`{{ .StyleTag }}` +
			`{{- if .DiagramFontStyleTag }}{{ .DiagramFontStyleTag }}{{- end }}` +
			`</head>` +
			`<body>` +
			`<div class="braid-scroll-progress"></div>` +
			`<a class="braid-skip-link" href="#braid-main">Skip to content</a>` +
			`<header class="braid-hero">` +
			`<div class="braid-hero-inner">` +
			`<div class="braid-hero-top">` +
			`<h1 class="braid-hero-title">{{ .Title }}</h1>` +
			`<fieldset class="braid-theme-toggle">` +
			`<legend class="visually-hidden">Color scheme</legend>` +
			`<label class="braid-theme-opt"><input type="radio" name="braid-theme" data-theme-opt="system" class="visually-hidden" checked><span>System</span></label>` +
			`<label class="braid-theme-opt"><input type="radio" name="braid-theme" data-theme-opt="light" class="visually-hidden"><span>Light</span></label>` +
			`<label class="braid-theme-opt"><input type="radio" name="braid-theme" data-theme-opt="dark" class="visually-hidden"><span>Dark</span></label>` +
			`</fieldset>` +
			`</div>` +
			`{{- if .Subtitle }}<p class="braid-hero-subtitle">{{ .Subtitle }}</p>{{- end }}` +
			`{{- if .Metrics }}` +
			`<dl class="braid-metrics">` +
			`{{- range .Metrics }}` +
			`<div class="braid-metric" data-tone="{{ .Tone }}">` +
			`<dt class="braid-metric-label">{{ .Label }}</dt>` +
			`<dd class="braid-metric-value">{{ .Value }}</dd>` +
			`</div>` +
			`{{- end }}` +
			`</dl>` +
			`{{- end }}` +
			`</div>` +
			`</header>` +
			`{{- if .HasChapters }}` +
			`<div class="braid-chapter-bar-wrap">` +
			`<div class="braid-chapter-bar">` +
			`<nav class="braid-chapter-nav" aria-label="Chapters">` +
			`<ol class="braid-chapter-nav-list">` +
			`{{- range .Chapters }}` +
			`<li><a class="braid-chapter-link" href="#{{ .ID }}"><span class="braid-chapter-link-num" aria-hidden="true">{{ .Number }}</span><span class="braid-chapter-link-title">{{ .Title }}</span></a></li>` +
			`{{- end }}` +
			`</ol>` +
			`</nav>` +
			`</div>` +
			`</div>` +
			`{{- end }}` +
			`<div class="braid-shell">` +
			`<main id="braid-main" class="braid-main">` +
			`{{- if .IntroBlocks }}` +
			`<div class="braid-intro{{ if .HasIntroCalloutScope }} braid-callout-scope{{ end }}">` +
			`{{- range .IntroBlocks }}{{ . }}{{- end }}` +
			`</div>` +
			`{{- end }}` +
			`{{- range .Chapters }}` +
			`<section class="braid-chapter{{ if .HasCalloutScope }} braid-callout-scope{{ end }}" id="{{ .ID }}" aria-labelledby="{{ .HeadingID }}" tabindex="-1">` +
			`<header class="braid-chapter-header">` +
			`<span class="braid-chapter-eyebrow" aria-hidden="true">Chapter {{ .Number }}</span>` +
			`<h2 id="{{ .HeadingID }}" class="braid-chapter-title">{{ .Title }}</h2>` +
			`</header>` +
			`{{- if .Blocks }}` +
			`<div class="braid-chapter-body">{{- range .Blocks }}{{ . }}{{- end }}</div>` +
			`{{- end }}` +
			`</section>` +
			`{{- end }}` +
			`</main>` +
			`</div>` +
			`<footer class="braid-footer">Built with Braid &middot; Zero-JS static walkthrough</footer>` +
			`</body>` +
			`</html>`,
	))
)

func buildEmbeddedStyleTag(css string) template.HTML {
	// Guard against accidental </style> breakout in the embedded stylesheet; html/template
	// strips full CSS rulesets when given template.CSS inside <style>, so we wrap the
	// trusted static asset directly.
	if strings.Contains(strings.ToLower(css), "</style") {
		panic("render: embedded style.css contains disallowed </style sequence")
	}
	//nolint:gosec // G203: css is a compile-time //go:embed static asset checked for </style breakout.
	return template.HTML("<style>" + css + "</style>")
}

// Render compiles a validated spec.Document into a single standalone, zero-JS HTML file.
//
// Author-fixable snippet and D2 diagram errors are accumulated across the entire document
// in one pass and returned via ValidationErrors (with an empty Result so partial HTML is
// never emitted). Context cancellation and unexpected runtime/I/O failures return err != nil.
func Render(ctx context.Context, doc spec.Document, reader SnippetReader) (Result, spec.ValidationErrors, error) {
	if ctx == nil {
		return Result{}, nil, errors.New("render document: context is nil")
	}
	if err := ctx.Err(); err != nil {
		return Result{}, nil, fmt.Errorf("render document: %w", err)
	}

	accent, err := resolveAccentColor(doc.Frontmatter.Accent)
	if err != nil {
		return Result{}, nil, err
	}

	metrics, err := buildMetricViews(doc.Frontmatter.Metrics)
	if err != nil {
		return Result{}, nil, err
	}

	state := &renderState{
		ctx:          ctx,
		reader:       reader,
		diagramFonts: newDiagramFontRegistry(),
		emittedIDs:   map[string]bool{"braid-main": true},
	}

	introSec, err := state.renderSection(doc.IntroNodes, "braid-callout-filter-intro")
	if err != nil {
		return Result{}, nil, err
	}

	chapterSecs := make([]renderedSection, len(doc.Chapters))
	for i, ch := range doc.Chapters {
		sec, chErr := state.renderSection(ch.Nodes, fmt.Sprintf("braid-callout-filter-ch-%d", i+1))
		if chErr != nil {
			return Result{}, nil, chErr
		}
		chapterSecs[i] = sec
	}

	if len(state.valErrs) > 0 {
		state.valErrs.Sort()
		return Result{}, state.valErrs, nil
	}

	chapters := make([]chapterView, 0, len(doc.Chapters))
	for i, ch := range doc.Chapters {
		num := ch.Number
		if num <= 0 {
			num = i + 1
		}
		id := uniqueChapterID(ch.ID, num, state.emittedIDs)
		headingID := uniqueElementID("braid-ch-heading-"+id, state.emittedIDs)
		title := strings.TrimSpace(ch.Title)
		if title == "" {
			title = fmt.Sprintf("Chapter %d", num)
		}

		chapters = append(chapters, chapterView{
			Number:          fmt.Sprintf("%02d", num),
			ID:              id,
			HeadingID:       headingID,
			Title:           title,
			HasCalloutScope: chapterSecs[i].hasCalloutScope,
			Blocks:          chapterSecs[i].blocks,
		})
	}

	view := pageView{
		Title:                resolveDocumentTitle(doc),
		Subtitle:             strings.TrimSpace(doc.Frontmatter.Subtitle),
		Accent:               accent,
		StyleTag:             buildEmbeddedStyleTag(assets.AssembleCSS(state.usedFeatures)),
		DiagramFontStyleTag:  state.diagramFonts.StyleTag(),
		Metrics:              metrics,
		HasChapters:          len(chapters) > 0,
		HasIntroCalloutScope: introSec.hasCalloutScope,
		IntroBlocks:          introSec.blocks,
		Chapters:             chapters,
	}

	var out bytes.Buffer
	if err := pageTmpl.Execute(&out, view); err != nil {
		return Result{}, nil, fmt.Errorf("execute page template: %w", err)
	}

	return Result{
		HTML:         out.Bytes(),
		ChapterCount: len(chapters),
		BlockCount:   state.blockCount,
		DiagramCount: state.diagramCount,
		SnippetCount: state.snippetCount,
	}, nil, nil
}

type renderedSection struct {
	blocks          []template.HTML
	hasCalloutScope bool
}

type renderState struct {
	ctx          context.Context
	reader       SnippetReader
	usedFeatures assets.StyleFeature
	diagramNum   int
	scenarioNum  int
	diagramFonts *diagramFontRegistry
	blockCount   int
	diagramCount int
	snippetCount int
	emittedIDs   map[string]bool
	valErrs      spec.ValidationErrors
}

func (s *renderState) renderSection(nodes []spec.Node, filterGroup string) (renderedSection, error) {
	if len(nodes) == 0 {
		return renderedSection{}, nil
	}

	blocks := make([]template.HTML, 0, len(nodes)+1)
	calloutCounts := make(map[spec.CalloutSeverity]int)
	firstCalloutIdx := -1

	for _, node := range nodes {
		if err := s.ctx.Err(); err != nil {
			return renderedSection{}, fmt.Errorf("render document: %w", err)
		}
		frag, calloutSev, err := s.renderNode(node)
		if err != nil {
			return renderedSection{}, err
		}
		if frag == "" {
			continue
		}
		if calloutSev != "" {
			if firstCalloutIdx == -1 {
				firstCalloutIdx = len(blocks)
			}
			calloutCounts[calloutSev]++
		}
		blocks = append(blocks, frag)
	}

	filterView := buildCalloutFilter(filterGroup, calloutCounts)
	if filterView == nil || firstCalloutIdx < 0 {
		return renderedSection{blocks: blocks}, nil
	}

	filterHTML, err := renderCalloutFilter(filterView)
	if err != nil {
		return renderedSection{}, err
	}

	// Insert the contextual filter bar directly before the section's first callout so
	// toggling pills produces immediate visible feedback in the viewport.
	blocks = slices.Insert(blocks, firstCalloutIdx, filterHTML)

	return renderedSection{
		blocks:          blocks,
		hasCalloutScope: true,
	}, nil
}

func (s *renderState) renderNode(node spec.Node) (template.HTML, spec.CalloutSeverity, error) {
	switch b := node.(type) {
	case nil:
		return "", "", errors.New("render document: node is nil")
	case *spec.MarkdownBlock:
		frag, err := RenderMarkdown(b)
		if err != nil {
			return "", "", err
		}
		if frag != "" {
			s.usedFeatures |= assets.FeatureProse
			if strings.Contains(string(frag), chromaPrePrefix) {
				s.usedFeatures |= assets.FeatureSyntax
			}
		}
		return frag, "", nil
	case *spec.DiagramBlock:
		s.diagramNum++
		frag, blockErrs, err := renderDiagram(s.ctx, b, s.diagramNum, s.diagramFonts, false, "")
		if err != nil {
			return "", "", err
		}
		for _, e := range blockErrs {
			s.valErrs.Add(e)
		}
		if len(blockErrs) == 0 {
			s.blockCount++
			s.diagramCount++
			s.usedFeatures |= assets.FeatureDiagram
			collectElementIDs(string(frag), s.emittedIDs)
		}
		return frag, "", nil
	case *spec.ChartBlock:
		frag, err := RenderChart(b)
		if err != nil {
			return "", "", err
		}
		s.blockCount++
		s.usedFeatures |= assets.FeatureChart
		return frag, "", nil
	case *spec.CardsBlock:
		frag, err := RenderCards(b)
		if err != nil {
			return "", "", err
		}
		s.blockCount++
		s.usedFeatures |= assets.FeatureCards
		return frag, "", nil
	case *spec.StepsBlock:
		frag, err := RenderSteps(b)
		if err != nil {
			return "", "", err
		}
		s.blockCount++
		s.usedFeatures |= assets.FeatureSteps
		return frag, "", nil
	case *spec.CalloutBlock:
		frag, err := RenderCallout(b)
		if err != nil {
			return "", "", err
		}
		s.blockCount++
		s.usedFeatures |= assets.FeatureCallout | assets.FeatureProse
		if strings.Contains(string(frag), chromaPrePrefix) {
			s.usedFeatures |= assets.FeatureSyntax
		}
		return frag, b.Severity, nil
	case *spec.SnippetBlock:
		frag, blockErrs, err := RenderSnippet(b, s.reader)
		if err != nil {
			return "", "", err
		}
		for _, e := range blockErrs {
			s.valErrs.Add(e)
		}
		if len(blockErrs) == 0 {
			s.blockCount++
			s.snippetCount++
			s.usedFeatures |= assets.FeatureSnippet | assets.FeatureSyntax
		}
		return frag, "", nil
	case *spec.CompareBlock:
		frag, blockErrs, err := RenderCompare(b, s.reader)
		if err != nil {
			return "", "", err
		}
		for _, e := range blockErrs {
			s.valErrs.Add(e)
		}
		if len(blockErrs) == 0 {
			s.blockCount++
			s.usedFeatures |= assets.FeatureCompare | assets.FeatureSyntax
			if b.Before.IsFileBacked() {
				s.snippetCount++
			}
			if b.After.IsFileBacked() {
				s.snippetCount++
			}
		}
		return frag, "", nil
	case *spec.AccordionBlock:
		frag, err := RenderAccordion(b)
		if err != nil {
			return "", "", err
		}
		s.blockCount++
		s.usedFeatures |= assets.FeatureAccordion | assets.FeatureProse
		if strings.Contains(string(frag), chromaPrePrefix) {
			s.usedFeatures |= assets.FeatureSyntax
		}
		return frag, "", nil
	case *spec.SchemaBlock:
		frag, hasERD, blockErrs, err := renderSchema(s.ctx, b, &s.diagramNum, s.diagramFonts, false)
		if err != nil {
			return "", "", err
		}
		for _, e := range blockErrs {
			s.valErrs.Add(e)
		}
		if len(blockErrs) == 0 {
			s.blockCount++
			s.usedFeatures |= assets.FeatureSchema
			if hasERD {
				s.diagramCount++
				s.usedFeatures |= assets.FeatureDiagram
				collectElementIDs(string(frag), s.emittedIDs)
			}
			if strings.TrimSpace(b.Note) != "" {
				s.usedFeatures |= assets.FeatureProse
				if strings.Contains(string(frag), chromaPrePrefix) {
					s.usedFeatures |= assets.FeatureSyntax
				}
			}
		}
		return frag, "", nil
	case *spec.TransformBlock:
		frag, blockErrs, err := RenderTransform(b, s.reader)
		if err != nil {
			return "", "", err
		}
		for _, e := range blockErrs {
			s.valErrs.Add(e)
		}
		if len(blockErrs) == 0 {
			s.blockCount++
			s.usedFeatures |= assets.FeatureTransform
			for _, st := range b.Stages {
				if st.IsSnippetBacked() {
					s.snippetCount++
				}
			}
			if strings.TrimSpace(b.Note) != "" {
				s.usedFeatures |= assets.FeatureProse
			}
			if strings.Contains(string(frag), chromaPrePrefix) {
				s.usedFeatures |= assets.FeatureSyntax
			}
		}
		return frag, "", nil
	case *spec.ScenarioBlock:
		s.scenarioNum++
		frag, blockErrs, err := RenderScenario(b, s.scenarioNum, s.reader)
		if err != nil {
			return "", "", err
		}
		for _, e := range blockErrs {
			s.valErrs.Add(e)
		}
		if len(blockErrs) == 0 {
			s.blockCount++
			s.usedFeatures |= assets.FeatureScenario
			hasProse := strings.TrimSpace(b.Note) != ""
			for _, sc := range b.Scenarios {
				if sc.IsSnippetBacked() {
					s.snippetCount++
				}
				if sc.Chart != nil {
					s.usedFeatures |= assets.FeatureChart
				}
				if strings.TrimSpace(sc.Body) != "" {
					hasProse = true
				}
			}
			if hasProse {
				s.usedFeatures |= assets.FeatureProse
			}
			if strings.Contains(string(frag), chromaPrePrefix) {
				s.usedFeatures |= assets.FeatureSyntax
			}
		}
		return frag, "", nil
	default:
		return "", "", fmt.Errorf("render document: unsupported node type %T", node)
	}
}

func resolveAccentColor(raw spec.AccentColor) (spec.AccentColor, error) {
	if strings.TrimSpace(string(raw)) == "" {
		return spec.AccentColorOrange, nil
	}
	if !raw.IsValid() {
		return "", fmt.Errorf("render document: unsupported accent color %q", raw)
	}
	return raw, nil
}

func resolveDocumentTitle(doc spec.Document) string {
	if title := strings.TrimSpace(doc.Frontmatter.Title); title != "" {
		return title
	}
	for _, ch := range doc.Chapters {
		if title := strings.TrimSpace(ch.Title); title != "" {
			return title
		}
	}
	return defaultDocumentTitle
}

func buildMetricViews(metrics []spec.Metric) ([]metricView, error) {
	if len(metrics) == 0 {
		return nil, nil
	}

	views := make([]metricView, 0, len(metrics))
	for i, m := range metrics {
		tone := m.Tone
		if strings.TrimSpace(string(tone)) == "" {
			tone = spec.MetricToneNeutral
		} else if !tone.IsValid() {
			return nil, fmt.Errorf("render document: metric #%d: unsupported tone %q", i+1, tone)
		}
		views = append(views, metricView{
			Label: strings.TrimSpace(m.Label),
			Value: strings.TrimSpace(m.Value),
			Tone:  tone,
		})
	}
	return views, nil
}

func buildCalloutFilter(groupName string, counts map[spec.CalloutSeverity]int) *calloutFilterView {
	var options []calloutFilterOption
	total := 0
	for _, sev := range calloutSeverityOrder {
		n := counts[sev]
		if n <= 0 {
			continue
		}
		total += n
		options = append(options, calloutFilterOption{
			Severity: sev,
			Label:    calloutSeverityLabel(sev),
			Count:    n,
		})
	}
	// Only show the filter bar when at least two distinct severities exist in this section;
	// filtering a single severity changes nothing on screen.
	if len(options) < 2 {
		return nil
	}
	return &calloutFilterView{
		GroupName: groupName,
		Total:     total,
		Options:   options,
	}
}

// execHTML executes a compiled html/template and wraps its already-escaped output
// as template.HTML for composition into pageTmpl.
func execHTML(tmpl *template.Template, data any, label string) (template.HTML, error) {
	var out bytes.Buffer
	if err := tmpl.Execute(&out, data); err != nil {
		return "", fmt.Errorf("execute %s: %w", label, err)
	}
	//nolint:gosec // G203: Output was just produced by html/template with auto-escaped fields.
	return template.HTML(out.String()), nil
}

func renderCalloutFilter(view *calloutFilterView) (template.HTML, error) {
	return execHTML(calloutFilterTmpl, view, "callout filter template")
}

// collectElementIDs records every id attribute emitted inside a rendered HTML/SVG
// fragment (such as D2 popover dialogs and internal SVG filters/markers) so chapter
// anchors can never collide with them.
func collectElementIDs(fragment string, dst map[string]bool) {
	tok := html.NewTokenizer(strings.NewReader(fragment))
	for {
		tt := tok.Next()
		switch tt {
		case html.ErrorToken:
			return
		case html.StartTagToken, html.SelfClosingTagToken:
			_, hasAttr := tok.TagName()
			for hasAttr {
				var key, val []byte
				key, val, hasAttr = tok.TagAttr()
				if bytes.EqualFold(key, []byte("id")) && len(val) > 0 {
					dst[string(val)] = true
				}
			}
		case html.TextToken, html.EndTagToken, html.CommentToken, html.DoctypeToken:
		}
	}
}

func uniqueChapterID(rawID string, num int, used map[string]bool) string {
	base := spec.Slugify(rawID)
	if base == "" {
		base = fmt.Sprintf("chapter-%d", num)
	}
	return uniqueElementID(base, used)
}

func uniqueElementID(base string, used map[string]bool) string {
	if !used[base] {
		used[base] = true
		return base
	}
	for suffix := 2; ; suffix++ {
		candidate := fmt.Sprintf("%s-%d", base, suffix)
		if !used[candidate] {
			used[candidate] = true
			return candidate
		}
	}
}
