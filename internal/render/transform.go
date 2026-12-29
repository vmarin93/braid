package render

import (
	"errors"
	"fmt"
	"html/template"
	"slices"
	"strings"

	"github.com/vmarin93/braid/internal/spec"
)

type transformRowView struct {
	Label  template.HTML
	Value  template.HTML
	Note   template.HTML
	Pruned bool
}

type transformStageView struct {
	Number    string
	Title     string
	AriaLabel string
	Badge     string
	Rows      []transformRowView
	Path      string
	LineBadge string
	Numbered  bool
	Code      template.HTML
	Note      template.HTML
}

type transformView struct {
	Title      string
	AriaLabel  string
	StageCount int
	Stages     []transformStageView
	Note       template.HTML
}

var transformTmpl = template.Must(template.New("transform").Parse(
	`<figure class="braid-transform" role="group" aria-label="{{ .AriaLabel }}">` +
		`{{- if .Title }}<figcaption class="braid-transform-title">{{ .Title }}</figcaption>{{ end -}}` +
		`<div class="braid-transform-stage-wrap">` +
		`<ol class="braid-transform-stages" data-stages="{{ .StageCount }}" role="list">` +
		`{{- range .Stages -}}` +
		`<li class="braid-transform-stage">` +
		`<article class="braid-transform-card" aria-label="{{ .AriaLabel }}">` +
		`<header class="braid-transform-stage-head">` +
		`<span class="braid-transform-stage-heading">` +
		`<span class="braid-transform-stage-num" aria-hidden="true">{{ .Number }}</span>` +
		`<span class="braid-transform-stage-title">{{ .Title }}</span>` +
		`</span>` +
		`{{- if .Badge }}<span class="braid-transform-badge">{{ .Badge }}</span>{{ end -}}` +
		`</header>` +
		`{{- if .Rows -}}` +
		`<ul class="braid-transform-rows" role="list">` +
		`{{- range .Rows -}}` +
		`<li class="braid-transform-row"{{ if .Pruned }} data-pruned{{ end }}>` +
		`<div class="braid-transform-row-main">` +
		`<span class="braid-transform-row-label">{{ if .Pruned }}<del class="braid-transform-del">{{ .Label }}</del><span class="visually-hidden"> (pruned)</span>{{ else }}{{ .Label }}{{ end }}</span>` +
		`{{- if .Value }}<span class="braid-transform-row-value">{{ if .Pruned }}<del class="braid-transform-del">{{ .Value }}</del>{{ else }}{{ .Value }}{{ end }}</span>{{ end -}}` +
		`</div>` +
		`{{- if .Note }}<div class="braid-transform-row-note">{{ .Note }}</div>{{ end -}}` +
		`</li>` +
		`{{- end -}}` +
		`</ul>` +
		`{{- else -}}` +
		`<div class="braid-transform-code-wrap">` +
		`{{- if .Path -}}` +
		`<div class="braid-transform-code-meta">` +
		`<code class="braid-transform-path">{{ .Path }}</code>` +
		`<span class="braid-transform-lines">{{ .LineBadge }}</span>` +
		`</div>` +
		`{{- end -}}` +
		`<div class="braid-transform-code braid-code-frame{{ if not .Numbered }} braid-code-inline{{ end }}">{{ .Code }}</div>` +
		`</div>` +
		`{{- end -}}` +
		`{{- if .Note }}<footer class="braid-transform-stage-note">{{ .Note }}</footer>{{ end -}}` +
		`</article>` +
		`</li>` +
		`{{- end -}}` +
		`</ol>` +
		`</div>` +
		`{{- if .Note }}<div class="braid-prose braid-transform-note">{{ .Note }}</div>{{ end -}}` +
		`</figure>`,
))

// RenderTransform compiles a validated TransformBlock into connected pipeline
// stage cards showing how data mutates through rows, inline code, or snippets.
//
// Snippet-backed stages are resolved via reader and accumulate all author-fixable
// ValidationErrors across every stage in a single pass. System/runtime failures
// return err != nil.
func RenderTransform(block *spec.TransformBlock, reader SnippetReader) (template.HTML, []spec.ValidationError, error) {
	if block == nil {
		return "", nil, errors.New("render transform: block is nil")
	}

	if reader == nil && slices.ContainsFunc(block.Stages, spec.TransformStage.IsSnippetBacked) {
		return "", []spec.ValidationError{missingRootError(block.BlockMeta, block.BlockType())}, nil
	}

	stages := make([]transformStageView, 0, len(block.Stages))
	var valErrs []spec.ValidationError

	for i, stage := range block.Stages {
		view, stageErrs, err := renderTransformStage(block.BlockMeta, block.BlockType(), i+1, stage, reader)
		if err != nil {
			return "", nil, err
		}
		if len(stageErrs) > 0 {
			valErrs = append(valErrs, stageErrs...)
			continue
		}
		stages = append(stages, view)
	}

	if len(valErrs) > 0 {
		return "", valErrs, nil
	}

	var noteHTML template.HTML
	if trimmedNote := strings.TrimSpace(block.Note); trimmedNote != "" {
		var err error
		noteHTML, err = renderMarkdownFragment(trimmedNote)
		if err != nil {
			return "", nil, fmt.Errorf("render transform: note: %w", err)
		}
	}

	title := strings.TrimSpace(block.Title)
	ariaLabel := title
	if ariaLabel == "" {
		ariaLabel = "Data transformation pipeline"
	}

	view := transformView{
		Title:      title,
		AriaLabel:  ariaLabel,
		StageCount: len(stages),
		Stages:     stages,
		Note:       noteHTML,
	}

	rendered, err := execHTML(transformTmpl, view, "transform template")
	if err != nil {
		return "", nil, err
	}
	return rendered, nil, nil
}

func renderTransformStage(
	meta spec.BlockMeta,
	blockType string,
	stageNum int,
	stage spec.TransformStage,
	reader SnippetReader,
) (transformStageView, []spec.ValidationError, error) {
	title := strings.TrimSpace(stage.Title)
	if title == "" {
		title = fmt.Sprintf("Stage %d", stageNum)
	}

	noteHTML, err := renderInlineMarkdown(stage.Note)
	if err != nil {
		return transformStageView{}, nil, fmt.Errorf("render transform: stage #%d note: %w", stageNum, err)
	}

	view := transformStageView{
		Number:    fmt.Sprintf("%02d", stageNum),
		Title:     title,
		AriaLabel: fmt.Sprintf("Stage %d: %s", stageNum, title),
		Badge:     strings.TrimSpace(stage.Badge),
		Note:      noteHTML,
	}

	switch {
	case len(stage.Rows) > 0:
		rows, err := renderTransformRows(stageNum, stage.Rows)
		if err != nil {
			return transformStageView{}, nil, err
		}
		view.Rows = rows
		return view, nil, nil

	case stage.IsSnippetBacked():
		prefix := fmt.Sprintf("stage #%d (%s): snippet: ", stageNum, title)
		resolved, valErr, err := resolveAndHighlightSnippet(
			meta,
			blockType,
			prefix,
			fmt.Sprintf("transform stage #%d snippet", stageNum),
			title,
			*stage.Snippet,
			reader,
		)
		if err != nil {
			return transformStageView{}, nil, err
		}
		if valErr != nil {
			return transformStageView{}, []spec.ValidationError{*valErr}, nil
		}

		view.Path = resolved.Path
		view.LineBadge = resolved.LineBadge
		view.Numbered = true
		view.Code = resolved.Code
		return view, nil, nil

	case stage.HasCode():
		highlighted, err := highlightInlineCode(stage.Code, stage.Lang, title+" code example")
		if err != nil {
			return transformStageView{}, nil, fmt.Errorf("highlight transform stage #%d code: %w", stageNum, err)
		}
		//nolint:gosec // G203: formatHighlightedCode escapes every source token and aria-label with html.EscapeString.
		view.Code = template.HTML(highlighted)
		return view, nil, nil

	default:
		return transformStageView{}, nil, fmt.Errorf("render transform: stage #%d: missing body", stageNum)
	}
}

func renderTransformRows(stageNum int, rows []spec.TransformRow) ([]transformRowView, error) {
	views := make([]transformRowView, 0, len(rows))
	for j, row := range rows {
		labelHTML, err := renderInlineMarkdown(row.Label)
		if err != nil {
			return nil, fmt.Errorf("render transform: stage #%d: row #%d label: %w", stageNum, j+1, err)
		}
		valueHTML, err := renderInlineMarkdown(row.Value)
		if err != nil {
			return nil, fmt.Errorf("render transform: stage #%d: row #%d value: %w", stageNum, j+1, err)
		}
		noteHTML, err := renderInlineMarkdown(row.Note)
		if err != nil {
			return nil, fmt.Errorf("render transform: stage #%d: row #%d note: %w", stageNum, j+1, err)
		}

		views = append(views, transformRowView{
			Label:  labelHTML,
			Value:  valueHTML,
			Note:   noteHTML,
			Pruned: row.Pruned,
		})
	}
	return views, nil
}
