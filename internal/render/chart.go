package render

import (
	"errors"
	"fmt"
	"html/template"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/vmarin93/braid/internal/spec"
)

type chartItemView struct {
	Label        string
	Note         string
	DisplayValue string
	DisplayShare string
	NonZero      bool
	CSSValue     template.CSS
	CSSPct       template.CSS
	CSSWeight    template.CSS
	ColorVar     template.CSS
}

type chartView struct {
	Type          spec.ChartType
	Title         string
	AriaLabel     string
	Empty         bool
	DisplayTotal  string
	DonutGradient template.CSS
	Items         []chartItemView
	Segments      []chartItemView
}

// seriesChartDashPatterns differentiate multi-series line curves in grayscale
// and print while keeping series #1 solid.
var seriesChartDashPatterns = [...]string{
	"",
	"6 3.5",
	"2.5 3",
	"8 3 2 3",
	"10 3.5",
	"4 2.5 1.5 2.5",
}

type svgGridTick struct {
	Y      string
	Label  string
	IsZero bool
}

type svgXTick struct {
	X         string
	Y         string
	Label     string
	Rotated   bool
	Transform string
}

type svgLinePoint struct {
	CX      string
	CY      string
	Tooltip string
}

type svgLineSeries struct {
	ColorVar  template.CSS
	DashArray string
	PathD     string
	AreaD     string
	Points    []svgLinePoint
}

type svgGroupedBar struct {
	X        string
	Y        string
	W        string
	H        string
	RX       string
	ColorVar template.CSS
	ValX     string
	ValY     string
	ValLabel string
	ShowVal  bool
	Tooltip  string
}

type svgLegendItem struct {
	Label     string
	ColorVar  template.CSS
	DashArray string
}

type svgTableRow struct {
	Category string
	Values   []string
}

type svgChartView struct {
	Type          spec.ChartType
	Title         string
	AriaLabel     string
	ShowLegend    bool
	Legend        []svgLegendItem
	ViewBox       string
	PlotLeft      string
	PlotRight     string
	PlotBottom    string
	YTickX        string
	YAxisHeader   string
	YAxisHeaderX  string
	YAxisHeaderY  string
	XLabel        string
	XLabelX       string
	XLabelY       string
	YGridTicks    []svgGridTick
	XTicks        []svgXTick
	Lines         []svgLineSeries
	Bars          []svgGroupedBar
	TableXHeader  string
	SeriesHeaders []string
	TableRows     []svgTableRow
}

var chartTmpl = template.Must(template.New("chart").Parse(
	`{{- define "chart-legend" -}}` +
		`<ul class="braid-chart-legend" role="list">` +
		`{{- range .Items -}}` +
		`<li class="braid-chart-legend-item" style="--series-color: {{ .ColorVar }};">` +
		`<span class="braid-chart-swatch" aria-hidden="true"></span>` +
		`<span class="braid-chart-label">{{ .Label }}</span>` +
		`<span class="braid-chart-value">{{ .DisplayValue }}</span>` +
		`<span class="braid-chart-share">{{ .DisplayShare }}</span>` +
		`{{- if .Note }}<span class="braid-chart-note">{{ .Note }}</span>{{ end -}}` +
		`</li>` +
		`{{- end -}}` +
		`</ul>` +
		`{{- end -}}` +
		`<figure class="braid-chart braid-chart-{{ .Type }}" role="group" aria-label="{{ .AriaLabel }}">` +
		`{{- if .Title }}<figcaption class="braid-chart-title">{{ .Title }}</figcaption>{{ end -}}` +
		`{{- if eq .Type "bar" -}}` +
		`<ul class="braid-chart-bars" role="list">` +
		`{{- range .Items -}}` +
		`<li class="braid-chart-row" style="--v: {{ .CSSValue }}; --pct: {{ .CSSPct }}; --series-color: {{ .ColorVar }};">` +
		`<div class="braid-chart-row-head">` +
		`<span class="braid-chart-label">{{ .Label }}</span>` +
		`<span class="braid-chart-value">{{ .DisplayValue }}</span>` +
		`</div>` +
		`<div class="braid-chart-track" aria-hidden="true"><div class="braid-chart-fill"{{ if .NonZero }} data-nonzero="true"{{ end }}></div></div>` +
		`{{- if .Note }}<p class="braid-chart-note">{{ .Note }}</p>{{ end -}}` +
		`</li>` +
		`{{- end -}}` +
		`</ul>` +
		`{{- else if eq .Type "stacked-bar" -}}` +
		`<div class="braid-chart-stack" aria-hidden="true"{{ if .Empty }} data-empty="true"{{ end }}>` +
		`{{- range .Segments -}}` +
		`<div class="braid-chart-segment" style="--v: {{ .CSSValue }}; --pct: {{ .CSSPct }}; --weight: {{ .CSSWeight }}; --series-color: {{ .ColorVar }};"></div>` +
		`{{- end -}}` +
		`</div>` +
		`{{ template "chart-legend" . }}` +
		`{{- else if eq .Type "donut" -}}` +
		`<div class="braid-chart-donut-layout">` +
		`<div class="braid-chart-ring"{{ if .Empty }} data-empty="true"{{ end }}>` +
		`<div class="braid-chart-ring-graphic" aria-hidden="true"{{ if not .Empty }} style="--donut-gradient: {{ .DonutGradient }};"{{ end }}></div>` +
		`<div class="braid-chart-ring-center">` +
		`<span class="braid-chart-total-label">Total</span>` +
		`<span class="braid-chart-total-value">{{ .DisplayTotal }}</span>` +
		`</div>` +
		`</div>` +
		`{{ template "chart-legend" . }}` +
		`</div>` +
		`{{- end -}}` +
		`</figure>`,
))

var svgChartTmpl = template.Must(template.New("svg-chart").Parse(
	`<figure class="braid-chart braid-chart-{{ .Type }}" role="group" aria-label="{{ .AriaLabel }}">` +
		`{{- if .Title }}<figcaption class="braid-chart-title">{{ .Title }}</figcaption>{{ end -}}` +
		`{{- if .ShowLegend -}}` +
		`<ul class="braid-chart-series-legend" role="list">` +
		`{{- range .Legend -}}` +
		`<li class="braid-chart-series-legend-item" style="--series-color: {{ .ColorVar }};">` +
		`{{- if eq $.Type "line" -}}` +
		`<svg class="braid-chart-line-swatch" viewBox="0 0 24 6" aria-hidden="true"><line x1="0" y1="3" x2="24" y2="3"{{ if .DashArray }} stroke-dasharray="{{ .DashArray }}"{{ end }}></line></svg>` +
		`{{- else -}}` +
		`<span class="braid-chart-swatch" aria-hidden="true"></span>` +
		`{{- end -}}` +
		`<span class="braid-chart-series-name">{{ .Label }}</span>` +
		`</li>` +
		`{{- end -}}` +
		`</ul>` +
		`{{- end -}}` +
		`<div class="braid-chart-svg-wrap" tabindex="0">` +
		`<svg class="braid-chart-svg" viewBox="{{ .ViewBox }}" aria-hidden="true">` +
		`{{- if .YAxisHeader }}<text class="braid-chart-axis-title" x="{{ .YAxisHeaderX }}" y="{{ .YAxisHeaderY }}" text-anchor="start">{{ .YAxisHeader }}</text>{{ end -}}` +
		`<g class="braid-chart-grid">` +
		`{{- range .YGridTicks -}}` +
		`<line class="braid-chart-gridline{{ if .IsZero }} braid-chart-zero-line{{ end }}" x1="{{ $.PlotLeft }}" y1="{{ .Y }}" x2="{{ $.PlotRight }}" y2="{{ .Y }}"></line>` +
		`<text class="braid-chart-tick-y" x="{{ $.YTickX }}" y="{{ .Y }}" text-anchor="end" dominant-baseline="central">{{ .Label }}</text>` +
		`{{- end -}}` +
		`</g>` +
		`<line class="braid-chart-axis" x1="{{ .PlotLeft }}" y1="{{ .PlotBottom }}" x2="{{ .PlotRight }}" y2="{{ .PlotBottom }}"></line>` +
		`{{- if eq .Type "line" -}}` +
		`{{- range .Lines -}}` +
		`<g class="braid-chart-line-series" style="--series-color: {{ .ColorVar }};">` +
		`{{- if .AreaD }}<path class="braid-chart-area" d="{{ .AreaD }}"></path>{{ end -}}` +
		`<path class="braid-chart-path" d="{{ .PathD }}"{{ if .DashArray }} stroke-dasharray="{{ .DashArray }}"{{ end }}></path>` +
		`{{- range .Points -}}` +
		`<circle class="braid-chart-point" cx="{{ .CX }}" cy="{{ .CY }}" r="3.6"><title>{{ .Tooltip }}</title></circle>` +
		`{{- end -}}` +
		`</g>` +
		`{{- end -}}` +
		`{{- else if eq .Type "grouped-bar" -}}` +
		`<g class="braid-chart-grouped-bars">` +
		`{{- range .Bars -}}` +
		`<rect class="braid-chart-bar-rect" x="{{ .X }}" y="{{ .Y }}" width="{{ .W }}" height="{{ .H }}"{{ if .RX }} rx="{{ .RX }}" ry="{{ .RX }}"{{ end }} style="--series-color: {{ .ColorVar }};"><title>{{ .Tooltip }}</title></rect>` +
		`{{- if .ShowVal }}<text class="braid-chart-bar-val" x="{{ .ValX }}" y="{{ .ValY }}" text-anchor="middle">{{ .ValLabel }}</text>{{ end -}}` +
		`{{- end -}}` +
		`</g>` +
		`{{- end -}}` +
		`<g class="braid-chart-x-ticks">` +
		`{{- range .XTicks -}}` +
		`{{- if .Rotated -}}` +
		`<text class="braid-chart-tick-x" x="{{ .X }}" y="{{ .Y }}" text-anchor="end" transform="{{ .Transform }}">{{ .Label }}</text>` +
		`{{- else -}}` +
		`<text class="braid-chart-tick-x" x="{{ .X }}" y="{{ .Y }}" text-anchor="middle">{{ .Label }}</text>` +
		`{{- end -}}` +
		`{{- end -}}` +
		`</g>` +
		`{{- if .XLabel }}<text class="braid-chart-axis-title" x="{{ .XLabelX }}" y="{{ .XLabelY }}" text-anchor="middle">{{ .XLabel }}</text>{{ end -}}` +
		`</svg>` +
		`</div>` +
		`<div class="visually-hidden">` +
		`<table>` +
		`<caption>{{ .AriaLabel }}</caption>` +
		`<thead><tr>` +
		`<th scope="col">{{ .TableXHeader }}</th>` +
		`{{- range .SeriesHeaders }}<th scope="col">{{ . }}</th>{{ end -}}` +
		`</tr></thead>` +
		`<tbody>` +
		`{{- range .TableRows -}}` +
		`<tr><th scope="row">{{ .Category }}</th>` +
		`{{- range .Values }}<td>{{ . }}</td>{{ end -}}` +
		`</tr>` +
		`{{- end -}}` +
		`</tbody>` +
		`</table>` +
		`</div>` +
		`</figure>`,
))

// RenderChart compiles a validated ChartBlock into zero-JS semantic HTML.
// 1D types (bar, stacked-bar, donut) use pure CSS custom properties; 2D types
// (line, grouped-bar) emit responsive token-styled inline SVG paired with a
// semantic visually-hidden data table.
func RenderChart(block *spec.ChartBlock) (template.HTML, error) {
	if block == nil {
		return "", errors.New("render chart: block is nil")
	}

	switch block.Type {
	case spec.ChartTypeBar, spec.ChartTypeStackedBar, spec.ChartTypeDonut:
		return renderItemChart(block)
	case spec.ChartTypeLine, spec.ChartTypeGroupedBar:
		return renderSeriesChart(block)
	default:
		return "", fmt.Errorf("render chart: unsupported chart type %q", block.Type)
	}
}

func renderItemChart(block *spec.ChartBlock) (template.HTML, error) {
	values := make([]float64, len(block.Items))
	var total, maxVal float64
	for i, item := range block.Items {
		if item.Value == nil {
			return "", fmt.Errorf("render chart: item #%d: value is nil", i+1)
		}
		v := *item.Value
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return "", fmt.Errorf("render chart: item #%d: value is not finite", i+1)
		}
		if v < 0 {
			return "", fmt.Errorf("render chart: item #%d: value is negative", i+1)
		}
		values[i] = v
		total += v
		maxVal = max(maxVal, v)
	}
	if math.IsInf(total, 0) {
		return "", errors.New("render chart: item values overflow float64 total")
	}

	unit := strings.TrimSpace(block.Unit)
	title := strings.TrimSpace(block.Title)
	view := chartView{
		Type:         block.Type,
		Title:        title,
		AriaLabel:    chartAriaLabel(title, block.Type),
		Empty:        total == 0,
		DisplayTotal: formatChartValue(total, unit),
		Items:        make([]chartItemView, len(block.Items)),
	}

	for i, item := range block.Items {
		v := values[i]
		//nolint:gosec // G203: ColorVar is built strictly from integer slot indices.
		colorVar := template.CSS(seriesColorVar(i))
		var geomPct float64
		if block.Type == spec.ChartTypeBar {
			if maxVal > 0 {
				geomPct = (v / maxVal) * 100
			}
		} else if total > 0 {
			geomPct = (v / total) * 100
		}

		var sharePct float64
		if total > 0 {
			sharePct = (v / total) * 100
		}

		//nolint:gosec // G203: CSSValue, CSSPct, and CSSWeight contain only validated formatted numbers.
		itemView := chartItemView{
			Label:        strings.TrimSpace(item.Label),
			Note:         strings.TrimSpace(item.Note),
			DisplayValue: formatChartValue(v, unit),
			DisplayShare: formatDisplayShare(v, sharePct),
			NonZero:      v > 0,
			CSSValue:     template.CSS(formatChartNumber(v)),
			CSSPct:       template.CSS(formatPercent(geomPct, 2)),
			CSSWeight:    template.CSS(formatDecimal(geomPct, 2)),
			ColorVar:     colorVar,
		}
		view.Items[i] = itemView
		if block.Type == spec.ChartTypeStackedBar && v > 0 {
			view.Segments = append(view.Segments, itemView)
		}
	}

	if block.Type == spec.ChartTypeDonut && total > 0 {
		//nolint:gosec // G203: DonutGradient is composed solely of fixed palette var() names and formatted percentages.
		view.DonutGradient = template.CSS(buildDonutGradient(values, total))
	}

	return execHTML(chartTmpl, view, "chart template")
}

func renderSeriesChart(block *spec.ChartBlock) (template.HTML, error) {
	if len(block.X) == 0 {
		return "", errors.New("render chart: x is empty")
	}
	if len(block.Series) == 0 {
		return "", errors.New("render chart: series is empty")
	}

	xLabels := make([]string, len(block.X))
	for i, lbl := range block.X {
		xLabels[i] = strings.TrimSpace(lbl)
	}

	seriesVals := make([][]float64, len(block.Series))
	seriesLabels := make([]string, len(block.Series))
	var minVal, maxVal float64
	hasVal := false

	for i, s := range block.Series {
		if len(s.Values) != len(xLabels) {
			return "", fmt.Errorf("render chart: series #%d has %d values (expected %d)", i+1, len(s.Values), len(xLabels))
		}
		seriesLabels[i] = strings.TrimSpace(s.Label)
		vals := make([]float64, len(s.Values))
		for j, ptr := range s.Values {
			if ptr == nil {
				return "", fmt.Errorf("render chart: series #%d value #%d is nil", i+1, j+1)
			}
			v := *ptr
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return "", fmt.Errorf("render chart: series #%d value #%d is not finite", i+1, j+1)
			}
			if block.Type == spec.ChartTypeGroupedBar && v < 0 {
				return "", fmt.Errorf("render chart: grouped-bar series #%d value #%d is negative", i+1, j+1)
			}
			vals[j] = v
			if !hasVal {
				minVal, maxVal = v, v
				hasVal = true
			} else {
				minVal = min(minVal, v)
				maxVal = max(maxVal, v)
			}
		}
		seriesVals[i] = vals
	}
	if math.IsInf(maxVal-minVal, 0) {
		return "", errors.New("render chart: series values overflow float64 span")
	}

	allowNegative := block.Type == spec.ChartTypeLine
	scale := computeNiceScale(minVal, maxVal, allowNegative)

	unit := strings.TrimSpace(block.Unit)
	title := strings.TrimSpace(block.Title)
	xAxisTitle := strings.TrimSpace(block.XLabel)
	yAxisTitle := strings.TrimSpace(block.YLabel)
	attachUnitToTick := isShortTickUnit(unit)
	yHeader := buildYAxisHeader(yAxisTitle, unit, attachUnitToTick)

	yTickLabels := make([]string, len(scale.ticks))
	maxTickRunes := 0
	for i, tv := range scale.ticks {
		lbl := formatAxisTick(tv, unit, attachUnitToTick)
		yTickLabels[i] = lbl
		maxTickRunes = max(maxTickRunes, utf8.RuneCountInString(lbl))
	}

	const (
		svgWidth  = 680.0
		plotH     = 220.0
		lineInset = 18.0
	)
	padLeft := clampFloat(float64(maxTickRunes)*7.2+18, 48, 104)
	padRight := 22.0
	if block.Type == spec.ChartTypeLine {
		padRight = 28.0
	}
	padTop := 20.0
	switch {
	case yHeader != "" && block.Type == spec.ChartTypeGroupedBar:
		padTop = 38.0
	case yHeader != "":
		padTop = 34.0
	case block.Type == spec.ChartTypeGroupedBar:
		padTop = 26.0
	}

	maxXRunes := 0
	for _, lbl := range xLabels {
		maxXRunes = max(maxXRunes, utf8.RuneCountInString(lbl))
	}
	firstXRunes := utf8.RuneCountInString(xLabels[0])
	lastXRunes := utf8.RuneCountInString(xLabels[len(xLabels)-1])

	shouldRotateX := func(pw float64) bool {
		slotW := pw / float64(len(xLabels))
		if block.Type == spec.ChartTypeLine && len(xLabels) > 1 {
			slotW = (pw - 2*lineInset) / float64(len(xLabels)-1)
		}
		return float64(maxXRunes)*6.6 > slotW-6
	}

	plotW := svgWidth - padLeft - padRight
	rotateX := shouldRotateX(plotW)

	// Widen horizontal margins when edge X-tick labels would otherwise clip outside viewBox.
	if rotateX {
		firstAnchorOffset := lineInset
		if block.Type == spec.ChartTypeGroupedBar {
			firstAnchorOffset = plotW / (2 * float64(len(xLabels)))
		}
		// -32° rotated end-anchored labels project leftward by ~5.6px per rune.
		firstNeedLeft := float64(firstXRunes)*5.6 + 8 - firstAnchorOffset
		padLeft = clampFloat(max(padLeft, firstNeedLeft), 48, 140)
	} else if block.Type == spec.ChartTypeLine {
		firstHalf := float64(firstXRunes)*3.3 + 6 - lineInset
		lastHalf := float64(lastXRunes)*3.3 + 6 - lineInset
		padLeft = clampFloat(max(padLeft, firstHalf), 48, 140)
		padRight = clampFloat(max(padRight, lastHalf), 28, 110)
	}

	plotLeft := padLeft
	plotRight := svgWidth - padRight
	plotW = plotRight - plotLeft
	if !rotateX && shouldRotateX(plotW) {
		rotateX = true
		firstAnchorOffset := lineInset
		if block.Type == spec.ChartTypeGroupedBar {
			firstAnchorOffset = plotW / (2 * float64(len(xLabels)))
		}
		firstNeedLeft := float64(firstXRunes)*5.6 + 8 - firstAnchorOffset
		padLeft = clampFloat(max(padLeft, firstNeedLeft), 48, 140)
		plotLeft = padLeft
		plotW = plotRight - plotLeft
	}

	padBottom := 30.0
	if rotateX {
		// Diagonal -32° projection height scales with label length (capped so viewBox stays compact).
		padBottom = clampFloat(26+float64(maxXRunes)*3.6, 52, 86)
	}
	if xAxisTitle != "" {
		padBottom += 22
	}

	plotTop := padTop
	plotBottom := plotTop + plotH
	svgHeight := plotBottom + padBottom

	mapY := func(v float64) float64 {
		span := scale.max - scale.min
		if math.IsInf(span, 0) {
			halfSpan := scale.max/2 - scale.min/2
			if halfSpan <= 0 {
				return plotBottom
			}
			return clampFloat(plotTop+((scale.max/2-v/2)/halfSpan)*plotH, plotTop, plotBottom)
		}
		if span <= 0 {
			return plotBottom
		}
		return clampFloat(plotTop+((scale.max-v)/span)*plotH, plotTop, plotBottom)
	}

	crossesZero := scale.min < 0 && scale.max > 0
	gridTicks := make([]svgGridTick, len(scale.ticks))
	for i, tv := range scale.ticks {
		gridTicks[i] = svgGridTick{
			Y:      formatCoord(mapY(tv)),
			Label:  yTickLabels[i],
			IsZero: crossesZero && tv == 0,
		}
	}

	xCenters := make([]float64, len(xLabels))
	if block.Type == spec.ChartTypeLine {
		usableW := plotW - 2*lineInset
		for i := range xLabels {
			if len(xLabels) == 1 {
				xCenters[i] = plotLeft + plotW/2
			} else {
				xCenters[i] = plotLeft + lineInset + (float64(i)/float64(len(xLabels)-1))*usableW
			}
		}
	} else {
		bandW := plotW / float64(len(xLabels))
		for i := range xLabels {
			xCenters[i] = plotLeft + (float64(i)+0.5)*bandW
		}
	}

	xTicks := make([]svgXTick, len(xLabels))
	for i, lbl := range xLabels {
		cx := xCenters[i]
		if rotateX {
			ty := plotBottom + 14
			xTicks[i] = svgXTick{
				X:         formatCoord(cx),
				Y:         formatCoord(ty),
				Label:     lbl,
				Rotated:   true,
				Transform: fmt.Sprintf("rotate(-32 %s %s)", formatCoord(cx), formatCoord(ty)),
			}
		} else {
			xTicks[i] = svgXTick{
				X:     formatCoord(cx),
				Y:     formatCoord(plotBottom + 18),
				Label: lbl,
			}
		}
	}

	legend := make([]svgLegendItem, len(block.Series))
	for i := range block.Series {
		//nolint:gosec // G203: ColorVar is built strictly from integer slot indices.
		colorVar := template.CSS(seriesColorVar(i))
		dash := ""
		if block.Type == spec.ChartTypeLine {
			dash = seriesChartDashPatterns[i%len(seriesChartDashPatterns)]
		}
		legend[i] = svgLegendItem{
			Label:     seriesLabels[i],
			ColorVar:  colorVar,
			DashArray: dash,
		}
	}

	showLegend := len(block.Series) > 1 || (len(block.Series) == 1 && !strings.EqualFold(seriesLabels[0], title))

	view := svgChartView{
		Type:          block.Type,
		Title:         title,
		AriaLabel:     chartAriaLabel(title, block.Type),
		ShowLegend:    showLegend,
		Legend:        legend,
		ViewBox:       fmt.Sprintf("0 0 %s %s", formatCoord(svgWidth), formatCoord(svgHeight)),
		PlotLeft:      formatCoord(plotLeft),
		PlotRight:     formatCoord(plotRight),
		PlotBottom:    formatCoord(plotBottom),
		YTickX:        formatCoord(plotLeft - 8),
		YAxisHeader:   yHeader,
		YAxisHeaderX:  formatCoord(plotLeft),
		YAxisHeaderY:  formatCoord(15),
		XLabel:        xAxisTitle,
		XLabelX:       formatCoord(plotLeft + plotW/2),
		XLabelY:       formatCoord(svgHeight - 6),
		YGridTicks:    gridTicks,
		XTicks:        xTicks,
		TableXHeader:  tableXHeader(xAxisTitle),
		SeriesHeaders: seriesLabels,
		TableRows:     buildSVGTableRows(xLabels, seriesVals, unit),
	}

	if block.Type == spec.ChartTypeLine {
		view.Lines = buildSVGLineSeries(xLabels, seriesLabels, seriesVals, xCenters, mapY, plotTop, plotBottom, unit)
	} else {
		view.Bars = buildSVGGroupedBars(xLabels, seriesLabels, seriesVals, plotLeft, plotW, plotBottom, mapY, unit)
	}

	return execHTML(svgChartTmpl, view, "svg chart template")
}

func buildSVGLineSeries(
	xLabels, seriesLabels []string,
	seriesVals [][]float64,
	xCenters []float64,
	mapY func(float64) float64,
	plotTop, plotBottom float64,
	unit string,
) []svgLineSeries {
	singleSeries := len(seriesVals) == 1
	baselineY := clampFloat(mapY(0), plotTop, plotBottom)

	lines := make([]svgLineSeries, len(seriesVals))
	for i, vals := range seriesVals {
		var pathBuf strings.Builder
		pts := make([]svgLinePoint, len(vals))
		for j, v := range vals {
			px := formatCoord(xCenters[j])
			py := formatCoord(mapY(v))
			if j == 0 {
				fmt.Fprintf(&pathBuf, "M %s %s", px, py)
			} else {
				fmt.Fprintf(&pathBuf, " L %s %s", px, py)
			}
			pts[j] = svgLinePoint{
				CX:      px,
				CY:      py,
				Tooltip: fmt.Sprintf("%s · %s: %s", seriesLabels[i], xLabels[j], formatChartValue(v, unit)),
			}
		}

		var areaD string
		if singleSeries && len(vals) >= 2 {
			firstX := formatCoord(xCenters[0])
			lastX := formatCoord(xCenters[len(vals)-1])
			baseY := formatCoord(baselineY)
			areaD = fmt.Sprintf("%s L %s %s L %s %s Z", pathBuf.String(), lastX, baseY, firstX, baseY)
		}

		//nolint:gosec // G203: ColorVar is built strictly from integer slot indices.
		lines[i] = svgLineSeries{
			ColorVar:  template.CSS(seriesColorVar(i)),
			DashArray: seriesChartDashPatterns[i%len(seriesChartDashPatterns)],
			PathD:     pathBuf.String(),
			AreaD:     areaD,
			Points:    pts,
		}
	}
	return lines
}

func buildSVGGroupedBars(
	xLabels, seriesLabels []string,
	seriesVals [][]float64,
	plotLeft, plotW, plotBottom float64,
	mapY func(float64) float64,
	unit string,
) []svgGroupedBar {
	catCount := len(xLabels)
	serCount := len(seriesVals)
	bandW := plotW / float64(catCount)
	groupPad := min(20.0, bandW*0.18)
	innerW := max(bandW-2*groupPad, float64(serCount)*4)
	barGap := 0.0
	if serCount > 1 {
		barGap = min(6.0, innerW*0.08)
	}
	barW := min(36.0, (innerW-barGap*float64(serCount-1))/float64(serCount))
	groupW := barW*float64(serCount) + barGap*float64(serCount-1)

	totalBars := catCount * serCount
	valLabels := make([][]string, serCount)
	maxValRunes := 0
	for sIdx, vals := range seriesVals {
		valLabels[sIdx] = make([]string, catCount)
		for cIdx, v := range vals {
			lbl := formatCompactNumber(v)
			valLabels[sIdx][cIdx] = lbl
			maxValRunes = max(maxValRunes, utf8.RuneCountInString(lbl))
		}
	}
	showBarVals := totalBars <= 12 && barW >= 22 && float64(maxValRunes)*6.4 <= barW+barGap-4

	bars := make([]svgGroupedBar, 0, totalBars)
	for cIdx, cat := range xLabels {
		groupStart := plotLeft + float64(cIdx)*bandW + (bandW-groupW)/2
		for sIdx, vals := range seriesVals {
			v := vals[cIdx]
			bx := groupStart + float64(sIdx)*(barW+barGap)
			by := mapY(v)
			bh := max(0.0, plotBottom-by)
			if v > 0 && bh < 2 {
				bh = 2
				by = plotBottom - bh
			}

			var rx string
			if bh >= 2 {
				rx = formatCoord(min(3.0, bh/2))
			}

			//nolint:gosec // G203: ColorVar is built strictly from integer slot indices.
			bars = append(bars, svgGroupedBar{
				X:        formatCoord(bx),
				Y:        formatCoord(by),
				W:        formatCoord(barW),
				H:        formatCoord(bh),
				RX:       rx,
				ColorVar: template.CSS(seriesColorVar(sIdx)),
				ValX:     formatCoord(bx + barW/2),
				ValY:     formatCoord(by - 5),
				ValLabel: valLabels[sIdx][cIdx],
				ShowVal:  showBarVals,
				Tooltip:  fmt.Sprintf("%s · %s: %s", seriesLabels[sIdx], cat, formatChartValue(v, unit)),
			})
		}
	}

	return bars
}

func buildSVGTableRows(xLabels []string, seriesVals [][]float64, unit string) []svgTableRow {
	rows := make([]svgTableRow, len(xLabels))
	for cIdx, cat := range xLabels {
		vals := make([]string, len(seriesVals))
		for sIdx, sv := range seriesVals {
			vals[sIdx] = formatChartValue(sv[cIdx], unit)
		}
		rows[cIdx] = svgTableRow{
			Category: cat,
			Values:   vals,
		}
	}
	return rows
}

type niceScale struct {
	min   float64
	max   float64
	step  float64
	ticks []float64
}

// computeNiceScale derives clean 1/2/2.5/5×10^n Y-axis bounds and ticks.
// Non-negative datasets always anchor at 0 so slopes and bar heights stay
// visually honest; signed line datasets include an exact 0 tick when crossing 0.
func computeNiceScale(minVal, maxVal float64, allowNegative bool) niceScale {
	if minVal == 0 && maxVal == 0 {
		return niceScale{min: 0, max: 1, step: 0.5, ticks: []float64{0, 0.5, 1}}
	}

	const targetIntervals = 4.0
	var step float64
	var minIdx, maxIdx int

	switch {
	case !allowNegative || minVal >= 0:
		step = niceStep(maxVal / targetIntervals)
		minIdx = 0
		maxIdx = niceStepCeilIdx(maxVal, step)
	case maxVal <= 0:
		step = niceStep(-minVal / targetIntervals)
		minIdx = niceStepFloorIdx(minVal, step)
		maxIdx = 0
	default:
		step = niceStep(maxVal/targetIntervals - minVal/targetIntervals)
		minIdx = niceStepFloorIdx(minVal, step)
		maxIdx = niceStepCeilIdx(maxVal, step)
	}

	count := maxIdx - minIdx
	lo := float64(minIdx) * step
	hi := float64(maxIdx) * step
	if step <= 0 || math.IsNaN(step) || math.IsInf(step, 0) ||
		math.IsNaN(lo) || math.IsInf(lo, 0) || math.IsNaN(hi) || math.IsInf(hi, 0) ||
		count < 1 || count > 20 {
		return fallbackLinearScale(minVal, maxVal, allowNegative)
	}

	ticks := make([]float64, 0, count+1)
	for i := minIdx; i <= maxIdx; i++ {
		tv := cleanTickFloat(float64(i)*step, step)
		if math.IsNaN(tv) || math.IsInf(tv, 0) {
			return fallbackLinearScale(minVal, maxVal, allowNegative)
		}
		ticks = append(ticks, tv)
	}
	return niceScale{
		min:   ticks[0],
		max:   ticks[len(ticks)-1],
		step:  step,
		ticks: ticks,
	}
}

func fallbackLinearScale(minVal, maxVal float64, allowNegative bool) niceScale {
	lo, hi := minVal, maxVal
	if !allowNegative || minVal >= 0 {
		lo = 0
	} else if maxVal <= 0 {
		hi = 0
	}

	const intervals = 4
	rawTicks := make([]float64, 0, intervals+1)
	var step float64
	if math.IsInf(hi-lo, 0) {
		halfStep := (hi/2 - lo/2) / float64(intervals)
		step = halfStep * 2
		rawTicks = append(rawTicks, lo)
		for i := 1; i < intervals; i++ {
			rawTicks = append(rawTicks, (lo/2+float64(i)*halfStep)*2)
		}
		rawTicks = append(rawTicks, hi)
	} else {
		step = (hi - lo) / float64(intervals)
		if step == 0 {
			// Subnormal span where (hi-lo)/intervals underflows to 0: emit distinct endpoints only.
			rawTicks = append(rawTicks, lo)
			if lo < 0 && hi > 0 {
				rawTicks = append(rawTicks, 0)
			}
			rawTicks = append(rawTicks, hi)
		} else {
			rawTicks = append(rawTicks, lo)
			for i := 1; i < intervals; i++ {
				rawTicks = append(rawTicks, lo+float64(i)*step)
			}
			rawTicks = append(rawTicks, hi)
		}
	}

	ticks := make([]float64, 0, len(rawTicks))
	for _, tv := range rawTicks {
		if len(ticks) == 0 || ticks[len(ticks)-1] != tv {
			ticks = append(ticks, tv)
		}
	}
	return niceScale{min: lo, max: hi, step: step, ticks: ticks}
}

func niceStep(raw float64) float64 {
	if raw <= 0 || math.IsNaN(raw) || math.IsInf(raw, 0) {
		return 1
	}
	exp := math.Floor(math.Log10(raw))
	pow := math.Pow(10, exp)
	if pow == 0 || math.IsInf(raw/pow, 0) {
		// Subnormal inputs underflow 10^exp to 0; keep raw directly as a finite step.
		return raw
	}
	frac := raw / pow
	var nice float64
	switch {
	case frac <= 1:
		nice = 1
	case frac <= 2:
		nice = 2
	case frac <= 2.5:
		nice = 2.5
	case frac <= 5:
		nice = 5
	default:
		nice = 10
	}
	step := nice * pow
	if math.IsInf(step, 0) {
		return raw
	}
	return step
}

func niceStepCeilIdx(v, step float64) int {
	q := v / step
	if math.IsNaN(q) || math.IsInf(q, 0) || math.Abs(q) > 1e6 {
		return 0
	}
	r := math.Round(q)
	if r != 0 && math.Abs(q-r) <= 1e-9*max(1, math.Abs(r)) {
		return int(r)
	}
	return int(math.Ceil(q))
}

func niceStepFloorIdx(v, step float64) int {
	q := v / step
	if math.IsNaN(q) || math.IsInf(q, 0) || math.Abs(q) > 1e6 {
		return 0
	}
	r := math.Round(q)
	if r != 0 && math.Abs(q-r) <= 1e-9*max(1, math.Abs(r)) {
		return int(r)
	}
	return int(math.Floor(q))
}

func cleanTickFloat(v, step float64) float64 {
	if math.Abs(v) < step*1e-9 {
		return 0
	}
	// Strip binary float noise like 0.30000000000000004 using 12 significant digits.
	rounded, err := strconv.ParseFloat(strconv.FormatFloat(v, 'g', 12, 64), 64)
	if err != nil {
		return v
	}
	if rounded == 0 {
		return 0
	}
	return rounded
}

func isShortTickUnit(unit string) bool {
	switch unit {
	case "$", "€", "£", "¥", "₹", "%", "¢", "°", "°C", "°F":
		return true
	}
	return false
}

func buildYAxisHeader(yLabel, unit string, attachUnitToTick bool) string {
	switch {
	case yLabel != "" && unit != "" && !attachUnitToTick && !labelMentionsUnit(yLabel, unit):
		return fmt.Sprintf("%s (%s)", yLabel, unit)
	case yLabel != "":
		return yLabel
	case unit != "" && !attachUnitToTick:
		return unit
	default:
		return ""
	}
}

func labelMentionsUnit(label, unit string) bool {
	lowerLabel := strings.ToLower(label)
	lowerUnit := strings.ToLower(unit)
	return strings.Contains(lowerLabel, "("+lowerUnit+")") ||
		strings.HasSuffix(lowerLabel, " "+lowerUnit) ||
		lowerLabel == lowerUnit
}

func tableXHeader(xLabel string) string {
	if xLabel != "" {
		return xLabel
	}
	return "Category"
}

func formatAxisTick(v float64, unit string, attachUnit bool) string {
	num := formatCompactNumber(v)
	if !attachUnit || unit == "" {
		return num
	}
	return formatNumberWithUnit(num, unit)
}

func formatCompactNumber(v float64) string {
	if v == 0 {
		return "0"
	}
	abs := math.Abs(v)
	sign := ""
	if v < 0 {
		sign = "-"
	}
	// Promote at 999.95 boundaries so 1-decimal rounding never emits "1000k", "1000M", or "1000B".
	switch {
	case abs >= 999950000000:
		return formatChartNumber(v)
	case abs >= 999950000:
		return sign + formatTrimmedDecimal(abs/1e9, 1) + "B"
	case abs >= 999950:
		return sign + formatTrimmedDecimal(abs/1e6, 1) + "M"
	case abs >= 1e4:
		return sign + formatTrimmedDecimal(abs/1e3, 1) + "k"
	default:
		return formatChartNumber(v)
	}
}

func formatTrimmedDecimal(v float64, decimals int) string {
	s := strconv.FormatFloat(v, 'f', decimals, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(s, "0")
		s = strings.TrimRight(s, ".")
	}
	return s
}

func formatCoord(v float64) string {
	if math.Abs(v) < 0.05 {
		return "0"
	}
	return formatTrimmedDecimal(v, 1)
}

func clampFloat(v, lo, hi float64) float64 {
	return min(max(v, lo), hi)
}

func seriesColorVar(index int) string {
	return fmt.Sprintf("var(--braid-chart-%d)", (index%spec.MaxChartItems)+1)
}

func chartAriaLabel(title string, chartType spec.ChartType) string {
	if title != "" {
		return title
	}
	switch chartType {
	case spec.ChartTypeBar:
		return "Bar chart"
	case spec.ChartTypeStackedBar:
		return "Stacked bar chart"
	case spec.ChartTypeDonut:
		return "Donut chart"
	case spec.ChartTypeLine:
		return "Line chart"
	case spec.ChartTypeGroupedBar:
		return "Grouped bar chart"
	default:
		return "Chart"
	}
}

func buildDonutGradient(values []float64, total float64) string {
	lastNonZero := -1
	for i, v := range values {
		if v > 0 {
			lastNonZero = i
		}
	}
	if lastNonZero < 0 || total <= 0 {
		return ""
	}

	var stops []string
	var cumulative float64
	for i, v := range values {
		if v <= 0 {
			continue
		}
		cumulative += v
		// Pin the final non-zero slice to 100% so rounding drift never leaves an open sliver.
		endPct := "100%"
		if i != lastNonZero {
			endPct = formatPercent((cumulative/total)*100, 2)
		}
		// Hard-stop start at 0% leverages CSS gradient position fixup to prevent seams between slices.
		stops = append(stops, fmt.Sprintf("%s 0%% %s", seriesColorVar(i), endPct))
	}

	return "conic-gradient(" + strings.Join(stops, ", ") + ")"
}

func formatChartNumber(v float64) string {
	if v == 0 {
		return "0"
	}
	abs := math.Abs(v)
	if abs >= 1e15 || abs < 1e-6 {
		return strconv.FormatFloat(v, 'g', -1, 64)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func formatChartValue(v float64, unit string) string {
	return formatNumberWithUnit(formatChartNumber(v), unit)
}

func formatNumberWithUnit(num, unit string) string {
	if unit == "" {
		return num
	}

	switch unit {
	case "$", "€", "£", "¥", "₹":
		if unsigned, ok := strings.CutPrefix(num, "-"); ok {
			return "-" + unit + unsigned
		}
		return unit + num
	case "%", "¢", "°", "°C", "°F":
		return num + unit
	default:
		return num + " " + unit
	}
}

func formatDisplayShare(v, pct float64) string {
	if v <= 0 || pct <= 0 {
		return "0%"
	}
	if pct < 0.05 {
		return "<0.1%"
	}
	return formatPercent(pct, 1)
}

func formatDecimal(pct float64, decimals int) string {
	if pct <= 0 {
		return "0"
	}
	return formatTrimmedDecimal(pct, decimals)
}

func formatPercent(pct float64, decimals int) string {
	return formatDecimal(pct, decimals) + "%"
}
