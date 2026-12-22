package render

import (
	"bytes"
	"errors"
	"fmt"
	"html/template"
	"math"
	"strconv"
	"strings"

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

var chartTmpl = template.Must(template.New("chart").Parse(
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
		`{{- else if eq .Type "donut" -}}` +
		`<div class="braid-chart-donut-layout">` +
		`<div class="braid-chart-ring"{{ if .Empty }} data-empty="true"{{ end }}>` +
		`<div class="braid-chart-ring-graphic" aria-hidden="true"{{ if not .Empty }} style="--donut-gradient: {{ .DonutGradient }};"{{ end }}></div>` +
		`<div class="braid-chart-ring-center">` +
		`<span class="braid-chart-total-label">Total</span>` +
		`<span class="braid-chart-total-value">{{ .DisplayTotal }}</span>` +
		`</div>` +
		`</div>` +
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
		`</div>` +
		`{{- end -}}` +
		`</figure>`,
))

// RenderChart compiles a validated ChartBlock into zero-JS semantic HTML driven by
// CSS custom properties (--v, --pct, --weight, --series-color, --donut-gradient).
func RenderChart(block *spec.ChartBlock) (template.HTML, error) {
	if block == nil {
		return "", errors.New("render chart: block is nil")
	}

	switch block.Type {
	case spec.ChartTypeBar, spec.ChartTypeStackedBar, spec.ChartTypeDonut:
	default:
		return "", fmt.Errorf("render chart: unsupported chart type %q", block.Type)
	}

	values := make([]float64, len(block.Items))
	var total, maxVal float64
	for i, item := range block.Items {
		if item.Value == nil {
			return "", fmt.Errorf("render chart: item #%d: value is nil", i+1)
		}
		v := *item.Value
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
		switch block.Type {
		case spec.ChartTypeBar:
			if maxVal > 0 {
				geomPct = (v / maxVal) * 100
			}
		case spec.ChartTypeStackedBar, spec.ChartTypeDonut:
			if total > 0 {
				geomPct = (v / total) * 100
			}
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

	var out bytes.Buffer
	if err := chartTmpl.Execute(&out, view); err != nil {
		return "", fmt.Errorf("execute chart template: %w", err)
	}

	//nolint:gosec // G203: Output is rendered by html/template with auto-escaped text and numeric-only CSS properties.
	return template.HTML(out.String()), nil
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
	if v >= 1e15 || v < 1e-6 {
		return strconv.FormatFloat(v, 'g', -1, 64)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func formatChartValue(v float64, unit string) string {
	num := formatChartNumber(v)
	if unit == "" {
		return num
	}

	switch unit {
	case "$", "€", "£", "¥", "₹":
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
	s := strconv.FormatFloat(pct, 'f', decimals, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(s, "0")
		s = strings.TrimRight(s, ".")
	}
	return s
}

func formatPercent(pct float64, decimals int) string {
	return formatDecimal(pct, decimals) + "%"
}
