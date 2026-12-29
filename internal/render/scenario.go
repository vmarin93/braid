package render

import (
	"errors"
	"fmt"
	"html/template"
	"math"
	"slices"
	"strings"

	"golang.org/x/net/html"

	"github.com/vmarin93/braid/internal/spec"
)

var scenarioChipHues = [...]string{
	"blue", "violet", "teal", "green", "amber", "rose", "orange", "cyan",
}

type scenarioGaugeView struct {
	Label         string
	AriaLabel     string
	DisplayValue  string
	DisplayMin    string
	DisplayMax    string
	AriaMin       string
	AriaMax       string
	AriaNow       string
	Note          template.HTML
	Tone          spec.MetricTone
	Signed        bool
	ShowZeroLabel bool
	Sign          string
	ZeroPct       template.CSS
	FillStart     template.CSS
	FillWidth     template.CSS
}

type scenarioReadoutView struct {
	Label  string
	Value  string
	Detail template.HTML
	Tone   spec.MetricTone
}

type scenarioColumnView struct {
	Label string
	Kind  spec.ScenarioColumnKind
}

type scenarioCellView struct {
	Kind    spec.ScenarioColumnKind
	HTML    template.HTML
	IsChip  bool
	ChipHue string
}

type scenarioRowView struct {
	HasRowHeader bool
	Header       scenarioCellView
	Cells        []scenarioCellView
}

type scenarioTableView struct {
	Title     string
	AriaLabel string
	Columns   []scenarioColumnView
	Rows      []scenarioRowView
}

type scenarioPanelView struct {
	Slot         int
	Number       string
	Label        string
	PrintHeading string
	AriaLabel    string
	Active       bool
	Badge        string
	Tone         spec.MetricTone
	Title        string
	Gauge        *scenarioGaugeView
	Readouts     []scenarioReadoutView
	Chart        template.HTML
	Body         template.HTML
	Table        *scenarioTableView
	Path         string
	LineBadge    string
	Numbered     bool
	Code         template.HTML
}

type scenarioView struct {
	Title          string
	AriaLabel      string
	ControlsLegend string
	GroupName      string
	Numbered       bool
	Scenarios      []scenarioPanelView
	Note           template.HTML
}

var scenarioTmpl = template.Must(template.New("scenario").Parse(
	`{{- define "scenario-cell-content" -}}` +
		`{{- if .IsChip }}<span class="braid-scenario-chip" data-chip-hue="{{ .ChipHue }}">{{ .HTML }}</span>{{ else }}{{ .HTML }}{{ end -}}` +
		`{{- end -}}` +
		`<figure class="braid-scenario" role="group" aria-label="{{ .AriaLabel }}">` +
		`{{- if .Title }}<figcaption class="braid-scenario-title">{{ .Title }}</figcaption>{{ end -}}` +
		`<div class="braid-scenario-frame">` +
		`<fieldset class="braid-scenario-controls">` +
		`<legend class="visually-hidden">{{ .ControlsLegend }}</legend>` +
		`<div class="braid-scenario-tabs">` +
		`{{- range .Scenarios -}}` +
		`<label class="braid-scenario-tab"{{ if .Tone }} data-tone="{{ .Tone }}"{{ end }}>` +
		`<input type="radio" name="{{ $.GroupName }}" data-scen-opt="{{ .Slot }}" class="visually-hidden"{{ if .Active }} checked{{ end }}>` +
		`{{- if $.Numbered }}<span class="braid-scenario-tab-num" aria-hidden="true">{{ .Number }}</span>{{ end -}}` +
		`<span class="braid-scenario-tab-label">{{ .Label }}</span>` +
		`</label>` +
		`{{- end -}}` +
		`</div>` +
		`</fieldset>` +
		`<div class="braid-scenario-panels">` +
		`{{- range .Scenarios -}}` +
		`<section class="braid-scenario-panel" data-scen-panel="{{ .Slot }}" data-scen-heading="{{ .PrintHeading }}" aria-label="{{ .AriaLabel }}">` +
		`{{- if or .Badge .Title -}}` +
		`<header class="braid-scenario-panel-head">` +
		`{{- if .Badge }}<span class="braid-scenario-badge"{{ if .Tone }} data-tone="{{ .Tone }}"{{ end }}>{{ .Badge }}</span>{{ end -}}` +
		`{{- if .Title }}<p class="braid-scenario-panel-title">{{ .Title }}</p>{{ end -}}` +
		`</header>` +
		`{{- end -}}` +
		`{{- with .Gauge -}}` +
		`<div class="braid-scenario-gauge">` +
		`<div class="braid-scenario-gauge-head">` +
		`<span class="braid-scenario-gauge-label">{{ .Label }}</span>` +
		`<span class="braid-scenario-gauge-reading">` +
		`<span class="braid-scenario-gauge-value"{{ if .Tone }} data-tone="{{ .Tone }}"{{ end }}>{{ .DisplayValue }}</span>` +
		`{{- if .Note }}<span class="braid-scenario-gauge-note">{{ .Note }}</span>{{ end -}}` +
		`</span>` +
		`</div>` +
		`<div class="braid-scenario-gauge-track" role="meter" aria-valuemin="{{ .AriaMin }}" aria-valuemax="{{ .AriaMax }}" aria-valuenow="{{ .AriaNow }}" aria-valuetext="{{ .DisplayValue }}" aria-label="{{ .AriaLabel }}">` +
		`{{- if .Signed }}<span class="braid-scenario-gauge-zero" style="--zero-pct: {{ .ZeroPct }};" aria-hidden="true"></span>{{ end -}}` +
		`<span class="braid-scenario-gauge-fill"{{ if .Tone }} data-tone="{{ .Tone }}"{{ end }}{{ if .Sign }} data-sign="{{ .Sign }}"{{ end }} style="--fill-start: {{ .FillStart }}; --fill-width: {{ .FillWidth }};" aria-hidden="true"></span>` +
		`</div>` +
		`<div class="braid-scenario-gauge-scale" aria-hidden="true">` +
		`<span>{{ .DisplayMin }}</span>` +
		`{{- if .ShowZeroLabel }}<span class="braid-scenario-gauge-scale-zero" style="--zero-pct: {{ .ZeroPct }};">0</span>{{ end -}}` +
		`<span>{{ .DisplayMax }}</span>` +
		`</div>` +
		`</div>` +
		`{{- end -}}` +
		`{{- if .Readouts -}}` +
		`<dl class="braid-scenario-readouts">` +
		`{{- range .Readouts -}}` +
		`<div class="braid-scenario-readout"{{ if .Tone }} data-tone="{{ .Tone }}"{{ end }}>` +
		`<dt class="braid-scenario-readout-label">{{ .Label }}</dt>` +
		`<dd class="braid-scenario-readout-val">{{ .Value }}</dd>` +
		`{{- if .Detail }}<dd class="braid-scenario-readout-detail">{{ .Detail }}</dd>{{ end -}}` +
		`</div>` +
		`{{- end -}}` +
		`</dl>` +
		`{{- end -}}` +
		`{{- if .Chart }}<div class="braid-scenario-chart">{{ .Chart }}</div>{{ end -}}` +
		`{{- if .Body }}<div class="braid-prose braid-scenario-body">{{ .Body }}</div>{{ end -}}` +
		`{{- with .Table -}}` +
		`<div class="braid-scenario-table-wrap" role="region" aria-label="{{ .AriaLabel }}" tabindex="0">` +
		`<table class="braid-scenario-table">` +
		`{{- if .Title }}<caption>{{ .Title }}</caption>{{ end -}}` +
		`<thead><tr>` +
		`{{- range .Columns }}<th scope="col" data-kind="{{ .Kind }}">{{ .Label }}</th>{{ end -}}` +
		`</tr></thead>` +
		`<tbody>` +
		`{{- range .Rows -}}` +
		`<tr>` +
		`{{- if .HasRowHeader }}<th scope="row" data-kind="{{ .Header.Kind }}">{{ template "scenario-cell-content" .Header }}</th>{{ end -}}` +
		`{{- range .Cells }}<td data-kind="{{ .Kind }}">{{ template "scenario-cell-content" . }}</td>{{ end -}}` +
		`</tr>` +
		`{{- end -}}` +
		`</tbody>` +
		`</table>` +
		`</div>` +
		`{{- end -}}` +
		`{{- if .Code -}}` +
		`<div class="braid-scenario-code-wrap">` +
		`{{- if .Path -}}` +
		`<div class="braid-scenario-code-meta">` +
		`<code class="braid-scenario-path">{{ .Path }}</code>` +
		`<span class="braid-scenario-lines">{{ .LineBadge }}</span>` +
		`</div>` +
		`{{- end -}}` +
		`<div class="braid-scenario-code braid-code-frame{{ if not .Numbered }} braid-code-inline{{ end }}">{{ .Code }}</div>` +
		`</div>` +
		`{{- end -}}` +
		`</section>` +
		`{{- end -}}` +
		`</div>` +
		`</div>` +
		`{{- if .Note }}<div class="braid-prose braid-scenario-note">{{ .Note }}</div>{{ end -}}` +
		`</figure>`,
))

// RenderScenario compiles a validated ScenarioBlock into a zero-JS radio-driven
// switcher where selecting a tab or step updates all synchronized views at once.
//
// Snippet-backed scenarios are resolved via reader and accumulate all
// author-fixable ValidationErrors across every scenario in a single pass.
func RenderScenario(block *spec.ScenarioBlock, groupNum int, reader SnippetReader) (template.HTML, []spec.ValidationError, error) {
	if block == nil {
		return "", nil, errors.New("render scenario: block is nil")
	}

	if reader == nil && slices.ContainsFunc(block.Scenarios, spec.ScenarioItem.IsSnippetBacked) {
		return "", []spec.ValidationError{missingRootError(block.BlockMeta, block.BlockType())}, nil
	}

	if groupNum <= 0 {
		groupNum = 1
	}

	activeIdx := 0
	for i, sc := range block.Scenarios {
		if sc.Active {
			activeIdx = i
			break
		}
	}

	chipHues := make(map[string]string)
	panels := make([]scenarioPanelView, 0, len(block.Scenarios))
	var valErrs []spec.ValidationError

	for i, sc := range block.Scenarios {
		panel, scErrs, err := renderScenarioPanel(
			block,
			i+1,
			i == activeIdx,
			sc,
			chipHues,
			reader,
		)
		if err != nil {
			return "", nil, err
		}
		if len(scErrs) > 0 {
			valErrs = append(valErrs, scErrs...)
			continue
		}
		panels = append(panels, panel)
	}

	if len(valErrs) > 0 {
		return "", valErrs, nil
	}

	var noteHTML template.HTML
	if trimmedNote := strings.TrimSpace(block.Note); trimmedNote != "" {
		var err error
		noteHTML, err = renderMarkdownFragment(trimmedNote)
		if err != nil {
			return "", nil, fmt.Errorf("render scenario: note: %w", err)
		}
	}

	title := strings.TrimSpace(block.Title)
	ariaLabel := title
	if ariaLabel == "" {
		ariaLabel = "Interactive scenarios"
	}
	legend := "Select scenario"
	if title != "" {
		legend = "Select scenario for " + title
	}

	view := scenarioView{
		Title:          title,
		AriaLabel:      ariaLabel,
		ControlsLegend: legend,
		GroupName:      fmt.Sprintf("braid-scen-%d", groupNum),
		Numbered:       block.Numbered,
		Scenarios:      panels,
		Note:           noteHTML,
	}

	rendered, err := execHTML(scenarioTmpl, view, "scenario template")
	if err != nil {
		return "", nil, err
	}
	return rendered, nil, nil
}

func renderScenarioPanel(
	block *spec.ScenarioBlock,
	slot int,
	active bool,
	sc spec.ScenarioItem,
	chipHues map[string]string,
	reader SnippetReader,
) (scenarioPanelView, []spec.ValidationError, error) {
	label := strings.TrimSpace(sc.Label)
	if label == "" {
		label = fmt.Sprintf("Scenario %d", slot)
	}

	num := fmt.Sprintf("%02d", slot)
	printHeading := label
	if block.Numbered {
		printHeading = num + " · " + label
	}

	view := scenarioPanelView{
		Slot:         slot,
		Number:       num,
		Label:        label,
		PrintHeading: printHeading,
		AriaLabel:    label,
		Active:       active,
		Badge:        strings.TrimSpace(sc.Badge),
		Tone:         sc.Tone,
		Title:        strings.TrimSpace(sc.Title),
	}

	if sc.Gauge != nil {
		gaugeView, err := buildScenarioGaugeView(slot, block.Gauge, sc.Gauge)
		if err != nil {
			return scenarioPanelView{}, nil, err
		}
		view.Gauge = gaugeView
	}

	if len(sc.Readouts) > 0 {
		readouts, err := buildScenarioReadouts(slot, sc.Readouts)
		if err != nil {
			return scenarioPanelView{}, nil, err
		}
		view.Readouts = readouts
	}

	if sc.Chart != nil {
		chartHTML, err := RenderChart(&spec.ChartBlock{
			Type:  sc.Chart.Type,
			Title: sc.Chart.Title,
			Unit:  sc.Chart.Unit,
			Items: sc.Chart.Items,
		})
		if err != nil {
			return scenarioPanelView{}, nil, fmt.Errorf("render scenario #%d chart: %w", slot, err)
		}
		view.Chart = chartHTML
	}

	if trimmedBody := strings.TrimSpace(sc.Body); trimmedBody != "" {
		bodyHTML, err := renderMarkdownFragment(trimmedBody)
		if err != nil {
			return scenarioPanelView{}, nil, fmt.Errorf("render scenario #%d body: %w", slot, err)
		}
		view.Body = bodyHTML
	}

	if sc.Table != nil {
		tblView, err := buildScenarioTableView(slot, block.Columns, sc.Table, chipHues)
		if err != nil {
			return scenarioPanelView{}, nil, err
		}
		view.Table = tblView
	}

	switch {
	case sc.IsSnippetBacked():
		prefix := fmt.Sprintf("scenario #%d (%s): snippet: ", slot, label)
		resolved, valErr, err := resolveAndHighlightSnippet(
			block.BlockMeta,
			block.BlockType(),
			prefix,
			fmt.Sprintf("scenario #%d snippet", slot),
			label,
			*sc.Snippet,
			reader,
		)
		if err != nil {
			return scenarioPanelView{}, nil, err
		}
		if valErr != nil {
			return scenarioPanelView{}, []spec.ValidationError{*valErr}, nil
		}
		view.Path = resolved.Path
		view.LineBadge = resolved.LineBadge
		view.Numbered = true
		view.Code = resolved.Code

	case sc.HasCode():
		highlighted, err := highlightInlineCode(sc.Code, sc.Lang, label+" code example")
		if err != nil {
			return scenarioPanelView{}, nil, fmt.Errorf("highlight scenario #%d code: %w", slot, err)
		}
		//nolint:gosec // G203: formatHighlightedCode escapes every source token and aria-label with html.EscapeString.
		view.Code = template.HTML(highlighted)
	}

	return view, nil, nil
}

func buildScenarioGaugeView(slot int, bounds *spec.ScenarioGaugeSpec, g *spec.ScenarioGauge) (*scenarioGaugeView, error) {
	if bounds == nil || bounds.Min == nil || bounds.Max == nil || g.Value == nil {
		return nil, fmt.Errorf("render scenario #%d gauge: missing gauge bounds or value", slot)
	}

	minV := *bounds.Min
	maxV := *bounds.Max
	val := *g.Value
	if math.IsNaN(val) || math.IsInf(val, 0) {
		return nil, fmt.Errorf("render scenario #%d gauge: non-finite gauge value %v", slot, val)
	}
	span := maxV - minV
	if span <= 0 || math.IsNaN(span) || math.IsInf(span, 0) {
		return nil, fmt.Errorf("render scenario #%d gauge: invalid gauge span [%g, %g]", slot, minV, maxV)
	}

	clamped := min(max(val, minV), maxV)
	unit := strings.TrimSpace(bounds.Unit)
	label := strings.TrimSpace(bounds.Label)
	if label == "" {
		label = "Level"
	}

	noteHTML, err := renderInlineMarkdown(g.Note)
	if err != nil {
		return nil, fmt.Errorf("render scenario #%d gauge note: %w", slot, err)
	}

	signed := minV < 0 && maxV > 0
	var zeroPct, fillStart, fillWidth float64
	var sign string
	if signed {
		zeroPct = (-minV / span) * 100
		if clamped < 0 {
			sign = "negative"
			fillStart = ((clamped - minV) / span) * 100
			fillWidth = (-clamped / span) * 100
		} else {
			sign = "positive"
			fillStart = zeroPct
			fillWidth = (clamped / span) * 100
		}
	} else {
		fillStart = 0
		fillWidth = ((clamped - minV) / span) * 100
	}

	//nolint:gosec // G203: ZeroPct, FillStart, and FillWidth are formatted finite percentages.
	return &scenarioGaugeView{
		Label:         label,
		AriaLabel:     label,
		DisplayValue:  formatChartValue(val, unit),
		DisplayMin:    formatChartValue(minV, unit),
		DisplayMax:    formatChartValue(maxV, unit),
		AriaMin:       formatChartNumber(minV),
		AriaMax:       formatChartNumber(maxV),
		AriaNow:       formatChartNumber(clamped),
		Note:          noteHTML,
		Tone:          g.Tone,
		Signed:        signed,
		ShowZeroLabel: signed && zeroPct >= 10 && zeroPct <= 90,
		Sign:          sign,
		ZeroPct:       template.CSS(formatPercent(zeroPct, 2)),
		FillStart:     template.CSS(formatPercent(fillStart, 2)),
		FillWidth:     template.CSS(formatPercent(fillWidth, 2)),
	}, nil
}

func buildScenarioReadouts(slot int, readouts []spec.ScenarioReadout) ([]scenarioReadoutView, error) {
	views := make([]scenarioReadoutView, 0, len(readouts))
	for i, r := range readouts {
		detailHTML, err := renderInlineMarkdown(r.Detail)
		if err != nil {
			return nil, fmt.Errorf("render scenario #%d readout #%d detail: %w", slot, i+1, err)
		}
		views = append(views, scenarioReadoutView{
			Label:  strings.TrimSpace(r.Label),
			Value:  strings.TrimSpace(r.Value),
			Detail: detailHTML,
			Tone:   r.Tone,
		})
	}
	return views, nil
}

func buildScenarioTableView(
	slot int,
	blockCols []spec.ScenarioColumn,
	tbl *spec.ScenarioTable,
	chipHues map[string]string,
) (*scenarioTableView, error) {
	rawCols := tbl.Columns
	if len(rawCols) == 0 {
		rawCols = blockCols
	}
	if len(rawCols) == 0 {
		return nil, fmt.Errorf("render scenario #%d table: missing columns", slot)
	}

	cols := make([]scenarioColumnView, len(rawCols))
	for i, col := range rawCols {
		kind := col.Kind
		if kind == "" {
			kind = spec.ScenarioColumnKindText
		}
		cols[i] = scenarioColumnView{
			Label: strings.TrimSpace(col.Label),
			Kind:  kind,
		}
	}

	rows := make([]scenarioRowView, 0, len(tbl.Rows))
	useRowHeader := len(cols) >= 2

	for rIdx, rawRow := range tbl.Rows {
		if len(rawRow) != len(cols) {
			return nil, fmt.Errorf("render scenario #%d table: row #%d cell count %d != %d", slot, rIdx+1, len(rawRow), len(cols))
		}

		cells := make([]scenarioCellView, len(rawRow))
		for cIdx, rawCell := range rawRow {
			cellHTML, err := renderInlineMarkdown(rawCell)
			if err != nil {
				return nil, fmt.Errorf("render scenario #%d table row #%d col #%d: %w", slot, rIdx+1, cIdx+1, err)
			}
			kind := cols[cIdx].Kind
			plainText := strings.TrimSpace(plainTextFromHTML(string(cellHTML)))
			isChip := kind == spec.ScenarioColumnKindChip && plainText != ""
			var hue string
			if isChip {
				key := strings.ToLower(plainText)
				var ok bool
				hue, ok = chipHues[key]
				if !ok {
					hue = scenarioChipHues[len(chipHues)%len(scenarioChipHues)]
					chipHues[key] = hue
				}
			}
			cells[cIdx] = scenarioCellView{
				Kind:    kind,
				HTML:    cellHTML,
				IsChip:  isChip,
				ChipHue: hue,
			}
		}

		if useRowHeader {
			rows = append(rows, scenarioRowView{
				HasRowHeader: true,
				Header:       cells[0],
				Cells:        cells[1:],
			})
		} else {
			rows = append(rows, scenarioRowView{
				Cells: cells,
			})
		}
	}

	title := strings.TrimSpace(tbl.Title)
	ariaLabel := title
	if ariaLabel == "" {
		ariaLabel = "Scenario data table"
	}

	return &scenarioTableView{
		Title:     title,
		AriaLabel: ariaLabel,
		Columns:   cols,
		Rows:      rows,
	}, nil
}

func plainTextFromHTML(fragment string) string {
	if fragment == "" {
		return ""
	}
	var b strings.Builder
	tok := html.NewTokenizer(strings.NewReader(fragment))
	for {
		switch tok.Next() {
		case html.ErrorToken:
			return b.String()
		case html.TextToken:
			b.Write(tok.Text())
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken, html.CommentToken, html.DoctypeToken:
		}
	}
}
