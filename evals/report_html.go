package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"
	"math"
	"path"
	"strings"
	"time"
)

//go:embed report_style.css
var evalReportCSS string

type reportPageView struct {
	RunID         string
	Timestamp     string
	Effort        string
	CompletePairs int
	TotalPairs    int
	ModelsLabel   string
	Contaminated  int
	FailedCells   int
	Style         template.CSS
	KPIs          []kpiCardView
	Alerts        []alertView
	Models        []modelSectionView
	Cells         []telemetryRowView
}

type kpiCardView struct {
	Label  string
	Value  string
	Detail string
	Tone   string // "positive" | "warning" | "danger" | "neutral"
}

type alertView struct {
	Severity string // "danger" | "warning"
	Title    string
	Items    []alertItemView
}

type alertItemView struct {
	Label  string
	Detail string
}

type modelSectionView struct {
	ModelLabel  string
	ChartPrefix string
	HasPairs    bool
	OutputChart stackedBarChartView
	TotalChart  groupedBarChartView
	EffInChart  groupedBarChartView
	TimeChart   groupedBarChartView
	Pairs       []pairCardView
}

type stackedBarChartView struct {
	Title       string
	Description string
	Height      int
	ChartX      int
	ChartW      int
	PatternBase string
	PatternBrd  string
	Rows        []stackedPairRowView
}

type stackedPairRowView struct {
	FixtureName string
	DeltaLabel  string
	DeltaPos    bool
	GroupY      int
	BaseY       int
	BraidY      int
	BaseVisW    int
	BaseThinkX  int
	BaseThinkW  int
	BaseLabel   string
	BaseTextX   int
	BraidVisW   int
	BraidThinkX int
	BraidThinkW int
	BraidLabel  string
	BraidTextX  int
}

type groupedBarChartView struct {
	Title       string
	Description string
	Height      int
	ChartX      int
	ChartW      int
	Rows        []groupedPairRowView
}

type groupedPairRowView struct {
	FixtureName string
	DeltaLabel  string
	DeltaPos    bool
	GroupY      int
	BaseY       int
	BraidY      int
	BaseW       int
	BaseLabel   string
	BaseTextX   int
	BraidW      int
	BraidLabel  string
	BraidTextX  int
}

type pairCardView struct {
	FixtureID     string
	FixtureName   string
	Complete      bool
	OutputDelta   string
	OutputPos     bool
	BaseOut       string
	BraidOut      string
	BaseVis       string
	BraidVis      string
	VisDelta      string
	VisPos        bool
	BaseTotal     string
	BraidTotal    string
	TotalDelta    string
	TotalPos      bool
	BaseEffIn     string
	BraidEffIn    string
	EffInDelta    string
	EffInPos      bool
	BaseTime      string
	BraidTime     string
	TimeDelta     string
	TimePos       bool
	BaseTools     int
	BraidTools    int
	BaseSVGs      int
	BraidSVGs     int
	BaseHTML      string
	BraidHTML     string
	BraidMD       string
	BlockTags     []string
	BaselineHref  string
	BraidHTMLHref string
	BraidMDHref   string
}

type telemetryRowView struct {
	Model       string
	FixtureID   string
	Arm         string
	Status      string
	StatusOK    bool
	Output      string
	VisibleOut  string
	Thinking    string
	Input       string
	CacheRead   string
	EffectiveIn string
	Total       string
	Time        string
	Tools       int
	Retries     int
	ZeroJS      string
	ZeroJSOK    bool
	Offline     string
	OfflineOK   bool
	SVGs        int
	BraidBlocks int
	HTML        string
	MD          string
}

const (
	svgCanvasWidth = 760
	svgChartX      = 126
	svgChartW      = 420
	svgRowStep     = 64
	svgTopPad      = 16
	svgBarHeight   = 18
)

var evalReportTmpl = template.Must(template.New("eval-report").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <meta name="color-scheme" content="light dark">
  <title>Braid A/B Eval Dashboard — {{ .RunID }}</title>
  <style>{{ .Style }}</style>
</head>
<body>
  <a class="skip-link" href="#main-title">Skip to benchmark results</a>
  <main class="page">
    <header class="hero">
      <div class="hero-top">
        <div>
          <h1 id="main-title" tabindex="-1">Braid A/B Benchmark Report</h1>
          <p class="hero-lead">Head-to-head comparison of Baseline raw zero-JS HTML vs. Braid compiled explainers on identical arm-neutral prompts.</p>
        </div>
        <div class="meta-pills">
          <span class="pill">Run {{ .RunID }}</span>
          <span class="pill">{{ .Timestamp }}</span>
          <span class="pill">Effort: {{ .Effort }}</span>
          <span class="pill">Models: {{ .ModelsLabel }}</span>
          <span class="pill {{ if eq .CompletePairs .TotalPairs }}pill-pos{{ else }}pill-warn{{ end }}">Pairs: {{ .CompletePairs }}/{{ .TotalPairs }}</span>
          {{ if gt .Contaminated 0 }}<span class="pill pill-danger">Contaminated: {{ .Contaminated }}</span>{{ else }}<span class="pill pill-pos">0 Contamination</span>{{ end }}
        </div>
      </div>

      <div class="kpi-grid">
        {{ range .KPIs }}
        <article class="kpi-card" data-tone="{{ .Tone }}">
          <span class="kpi-label">{{ .Label }}</span>
          <span class="kpi-value">{{ .Value }}</span>
          <span class="kpi-detail">{{ .Detail }}</span>
        </article>
        {{ end }}
      </div>
    </header>

    {{ if .Alerts }}
    <section class="section" aria-labelledby="alerts-heading">
      <div class="section-head">
        <h2 id="alerts-heading">Run Diagnostics &amp; Anomalies</h2>
      </div>
      <div class="alerts">
        {{ range .Alerts }}
        <div class="alert" data-severity="{{ .Severity }}" role="status">
          <h3>{{ .Title }}</h3>
          <ul class="alert-list">
            {{ range .Items }}
            <li><code>{{ .Label }}</code> — <code>{{ .Detail }}</code></li>
            {{ end }}
          </ul>
        </div>
        {{ end }}
      </div>
    </section>
    {{ end }}

    {{ range .Models }}
    <section class="section" aria-labelledby="model-{{ .ChartPrefix }}">
      <div class="section-head">
        <h2 id="model-{{ .ChartPrefix }}">Model: {{ .ModelLabel }}</h2>
        <span class="section-sub">Baseline (slate) vs. Braid (blue)</span>
      </div>

      {{ if .HasPairs }}
      <article class="chart-card">
        <div class="chart-head">
          <h3>{{ .OutputChart.Title }}</h3>
          <div class="chart-legend" aria-hidden="true">
            <span class="legend-item"><span class="swatch swatch-baseline"></span>Baseline visible</span>
            <span class="legend-item"><span class="swatch swatch-braid"></span>Braid visible</span>
            <span class="legend-item"><span class="swatch swatch-think"></span>Thinking tokens</span>
          </div>
        </div>
        <svg class="chart-svg" viewBox="0 0 760 {{ .OutputChart.Height }}" role="img" aria-label="{{ .OutputChart.Title }}">
          <title>{{ .OutputChart.Title }}</title>
          <desc>{{ .OutputChart.Description }}</desc>
          <defs>
            <pattern id="{{ .OutputChart.PatternBase }}" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
              <line x1="0" y1="0" x2="0" y2="6" class="svg-hatch-stroke-base"></line>
            </pattern>
            <pattern id="{{ .OutputChart.PatternBrd }}" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
              <line x1="0" y1="0" x2="0" y2="6" class="svg-hatch-stroke-braid"></line>
            </pattern>
          </defs>
          {{ $chart := .OutputChart }}
          {{ range $chart.Rows }}
          <g>
            <text x="8" y="{{ .BaseY }}" dy="13" class="svg-label">{{ .FixtureName }}</text>
            <text x="8" y="{{ .BraidY }}" dy="13" class="{{ if .DeltaPos }}svg-delta-pos{{ else }}svg-delta-warn{{ end }}">{{ .DeltaLabel }}</text>
            <rect x="{{ $chart.ChartX }}" y="{{ .BaseY }}" width="{{ $chart.ChartW }}" height="18" rx="4" class="svg-track"></rect>
            {{ if gt .BaseVisW 0 }}<rect x="{{ $chart.ChartX }}" y="{{ .BaseY }}" width="{{ .BaseVisW }}" height="18" rx="4" class="svg-bar-baseline"></rect>{{ end }}
            {{ if gt .BaseThinkW 0 }}<rect x="{{ .BaseThinkX }}" y="{{ .BaseY }}" width="{{ .BaseThinkW }}" height="18" rx="3" fill="url(#{{ $chart.PatternBase }})" class="svg-hatch-stroke-base"></rect>{{ end }}
            <text x="{{ .BaseTextX }}" y="{{ .BaseY }}" dy="13" class="svg-val">{{ .BaseLabel }}</text>

            <rect x="{{ $chart.ChartX }}" y="{{ .BraidY }}" width="{{ $chart.ChartW }}" height="18" rx="4" class="svg-track"></rect>
            {{ if gt .BraidVisW 0 }}<rect x="{{ $chart.ChartX }}" y="{{ .BraidY }}" width="{{ .BraidVisW }}" height="18" rx="4" class="svg-bar-braid"></rect>{{ end }}
            {{ if gt .BraidThinkW 0 }}<rect x="{{ .BraidThinkX }}" y="{{ .BraidY }}" width="{{ .BraidThinkW }}" height="18" rx="3" fill="url(#{{ $chart.PatternBrd }})" class="svg-hatch-stroke-braid"></rect>{{ end }}
            <text x="{{ .BraidTextX }}" y="{{ .BraidY }}" dy="13" class="svg-val">{{ .BraidLabel }}</text>
          </g>
          {{ end }}
        </svg>
      </article>

      <div class="chart-grid">
        <article class="chart-card">
          <div class="chart-head">
            <h3>{{ .TotalChart.Title }}</h3>
          </div>
          <svg class="chart-svg" viewBox="0 0 760 {{ .TotalChart.Height }}" role="img" aria-label="{{ .TotalChart.Title }}">
            <title>{{ .TotalChart.Title }}</title>
            <desc>{{ .TotalChart.Description }}</desc>
            {{ $chart := .TotalChart }}
            {{ range $chart.Rows }}
            <g>
              <text x="8" y="{{ .BaseY }}" dy="13" class="svg-label">{{ .FixtureName }}</text>
              <text x="8" y="{{ .BraidY }}" dy="13" class="{{ if .DeltaPos }}svg-delta-pos{{ else }}svg-delta-warn{{ end }}">{{ .DeltaLabel }}</text>
              <rect x="{{ $chart.ChartX }}" y="{{ .BaseY }}" width="{{ $chart.ChartW }}" height="18" rx="4" class="svg-track"></rect>
              {{ if gt .BaseW 0 }}<rect x="{{ $chart.ChartX }}" y="{{ .BaseY }}" width="{{ .BaseW }}" height="18" rx="4" class="svg-bar-baseline"></rect>{{ end }}
              <text x="{{ .BaseTextX }}" y="{{ .BaseY }}" dy="13" class="svg-val">{{ .BaseLabel }}</text>
              <rect x="{{ $chart.ChartX }}" y="{{ .BraidY }}" width="{{ $chart.ChartW }}" height="18" rx="4" class="svg-track"></rect>
              {{ if gt .BraidW 0 }}<rect x="{{ $chart.ChartX }}" y="{{ .BraidY }}" width="{{ .BraidW }}" height="18" rx="4" class="svg-bar-braid"></rect>{{ end }}
              <text x="{{ .BraidTextX }}" y="{{ .BraidY }}" dy="13" class="svg-val">{{ .BraidLabel }}</text>
            </g>
            {{ end }}
          </svg>
        </article>

        <article class="chart-card">
          <div class="chart-head">
            <h3>{{ .EffInChart.Title }}</h3>
          </div>
          <svg class="chart-svg" viewBox="0 0 760 {{ .EffInChart.Height }}" role="img" aria-label="{{ .EffInChart.Title }}">
            <title>{{ .EffInChart.Title }}</title>
            <desc>{{ .EffInChart.Description }}</desc>
            {{ $chart := .EffInChart }}
            {{ range $chart.Rows }}
            <g>
              <text x="8" y="{{ .BaseY }}" dy="13" class="svg-label">{{ .FixtureName }}</text>
              <text x="8" y="{{ .BraidY }}" dy="13" class="{{ if .DeltaPos }}svg-delta-pos{{ else }}svg-delta-warn{{ end }}">{{ .DeltaLabel }}</text>
              <rect x="{{ $chart.ChartX }}" y="{{ .BaseY }}" width="{{ $chart.ChartW }}" height="18" rx="4" class="svg-track"></rect>
              {{ if gt .BaseW 0 }}<rect x="{{ $chart.ChartX }}" y="{{ .BaseY }}" width="{{ .BaseW }}" height="18" rx="4" class="svg-bar-baseline"></rect>{{ end }}
              <text x="{{ .BaseTextX }}" y="{{ .BaseY }}" dy="13" class="svg-val">{{ .BaseLabel }}</text>
              <rect x="{{ $chart.ChartX }}" y="{{ .BraidY }}" width="{{ $chart.ChartW }}" height="18" rx="4" class="svg-track"></rect>
              {{ if gt .BraidW 0 }}<rect x="{{ $chart.ChartX }}" y="{{ .BraidY }}" width="{{ .BraidW }}" height="18" rx="4" class="svg-bar-braid"></rect>{{ end }}
              <text x="{{ .BraidTextX }}" y="{{ .BraidY }}" dy="13" class="svg-val">{{ .BraidLabel }}</text>
            </g>
            {{ end }}
          </svg>
        </article>

        <article class="chart-card">
          <div class="chart-head">
            <h3>{{ .TimeChart.Title }}</h3>
          </div>
          <svg class="chart-svg" viewBox="0 0 760 {{ .TimeChart.Height }}" role="img" aria-label="{{ .TimeChart.Title }}">
            <title>{{ .TimeChart.Title }}</title>
            <desc>{{ .TimeChart.Description }}</desc>
            {{ $chart := .TimeChart }}
            {{ range $chart.Rows }}
            <g>
              <text x="8" y="{{ .BaseY }}" dy="13" class="svg-label">{{ .FixtureName }}</text>
              <text x="8" y="{{ .BraidY }}" dy="13" class="{{ if .DeltaPos }}svg-delta-pos{{ else }}svg-delta-warn{{ end }}">{{ .DeltaLabel }}</text>
              <rect x="{{ $chart.ChartX }}" y="{{ .BaseY }}" width="{{ $chart.ChartW }}" height="18" rx="4" class="svg-track"></rect>
              {{ if gt .BaseW 0 }}<rect x="{{ $chart.ChartX }}" y="{{ .BaseY }}" width="{{ .BaseW }}" height="18" rx="4" class="svg-bar-baseline"></rect>{{ end }}
              <text x="{{ .BaseTextX }}" y="{{ .BaseY }}" dy="13" class="svg-val">{{ .BaseLabel }}</text>
              <rect x="{{ $chart.ChartX }}" y="{{ .BraidY }}" width="{{ $chart.ChartW }}" height="18" rx="4" class="svg-track"></rect>
              {{ if gt .BraidW 0 }}<rect x="{{ $chart.ChartX }}" y="{{ .BraidY }}" width="{{ .BraidW }}" height="18" rx="4" class="svg-bar-braid"></rect>{{ end }}
              <text x="{{ .BraidTextX }}" y="{{ .BraidY }}" dy="13" class="svg-val">{{ .BraidLabel }}</text>
            </g>
            {{ end }}
          </svg>
        </article>
      </div>
      {{ end }}

      <div class="pair-grid">
        {{ range .Pairs }}
        <article class="pair-card">
          <div class="pair-head">
            <div>
              <h3>{{ .FixtureName }}</h3>
              <span class="pair-id">{{ .FixtureID }}</span>
            </div>
            {{ if .Complete }}
            <span class="pill {{ if .OutputPos }}pill-pos{{ else }}pill-warn{{ end }}">Out {{ .OutputDelta }}</span>
            {{ else }}
            <span class="pill pill-warn">Incomplete</span>
            {{ end }}
          </div>

          <div class="pair-metrics">
            <span class="pair-metrics-head">Metric</span>
            <span class="pair-metrics-head num">Baseline</span>
            <span class="pair-metrics-head num">Braid</span>
            <span class="pair-metrics-head num">Delta</span>

            <span>Output tok</span>
            <span class="num">{{ .BaseOut }}</span>
            <span class="num">{{ .BraidOut }}</span>
            <span class="num {{ if .OutputPos }}delta-pos{{ else }}delta-warn{{ end }}">{{ .OutputDelta }}</span>

            <span>Visible out</span>
            <span class="num">{{ .BaseVis }}</span>
            <span class="num">{{ .BraidVis }}</span>
            <span class="num {{ if .VisPos }}delta-pos{{ else }}delta-warn{{ end }}">{{ .VisDelta }}</span>

            <span>Total (in+out)</span>
            <span class="num">{{ .BaseTotal }}</span>
            <span class="num">{{ .BraidTotal }}</span>
            <span class="num {{ if .TotalPos }}delta-pos{{ else }}delta-warn{{ end }}">{{ .TotalDelta }}</span>

            <span>Effective in</span>
            <span class="num">{{ .BaseEffIn }}</span>
            <span class="num">{{ .BraidEffIn }}</span>
            <span class="num {{ if .EffInPos }}delta-pos{{ else }}delta-warn{{ end }}">{{ .EffInDelta }}</span>

            <span>Wall time</span>
            <span class="num">{{ .BaseTime }}</span>
            <span class="num">{{ .BraidTime }}</span>
            <span class="num {{ if .TimePos }}delta-pos{{ else }}delta-warn{{ end }}">{{ .TimeDelta }}</span>

            <span>Tools / SVGs</span>
            <span class="num">{{ .BaseTools }} / {{ .BaseSVGs }}</span>
            <span class="num">{{ .BraidTools }} / {{ .BraidSVGs }}</span>
            <span class="num">—</span>

            <span>Artifact size</span>
            <span class="num">{{ .BaseHTML }}</span>
            <span class="num">{{ .BraidHTML }}</span>
            <span class="num">{{ .BraidMD }} md</span>
          </div>

          {{ if .BlockTags }}
          <div class="block-tags" aria-label="Braid block inventory">
            {{ range .BlockTags }}<span class="block-tag">{{ . }}</span>{{ end }}
          </div>
          {{ end }}

          {{ if or .BaselineHref .BraidHTMLHref .BraidMDHref }}
          <div class="artifact-links">
            {{ if .BaselineHref }}<a class="artifact-link" href="{{ .BaselineHref }}">Baseline HTML</a>{{ end }}
            {{ if .BraidHTMLHref }}<a class="artifact-link" href="{{ .BraidHTMLHref }}">Braid HTML</a>{{ end }}
            {{ if .BraidMDHref }}<a class="artifact-link" href="{{ .BraidMDHref }}">Braid MD</a>{{ end }}
          </div>
          {{ end }}
        </article>
        {{ end }}
      </div>
    </section>
    {{ end }}

    <section class="section" aria-labelledby="telemetry-heading">
      <div class="section-head">
        <h2 id="telemetry-heading">Full Per-Cell Telemetry</h2>
        <span class="section-sub">Scroll horizontally on narrow screens; keyboard focusable</span>
      </div>
      <div class="table-wrapper" tabindex="0" role="region" aria-labelledby="telemetry-caption">
        <table class="telemetry-table">
          <caption id="telemetry-caption">Per-cell token usage, duration, tool calls, and HTML audit results</caption>
          <thead>
            <tr>
              <th scope="col">Fixture</th>
              <th scope="col">Model</th>
              <th scope="col">Arm</th>
              <th scope="col">Status</th>
              <th scope="col">Output</th>
              <th scope="col">Visible</th>
              <th scope="col">Think</th>
              <th scope="col">Input</th>
              <th scope="col">Cache</th>
              <th scope="col">Eff. In</th>
              <th scope="col">Total</th>
              <th scope="col">Time</th>
              <th scope="col">Tools</th>
              <th scope="col">Retries</th>
              <th scope="col">Zero-JS</th>
              <th scope="col">Offline</th>
              <th scope="col">SVGs</th>
              <th scope="col">Blocks</th>
              <th scope="col">HTML</th>
              <th scope="col">MD</th>
            </tr>
          </thead>
          <tbody>
            {{ range .Cells }}
            <tr data-arm="{{ .Arm }}">
              <th scope="row">{{ .FixtureID }}</th>
              <td data-label="Model">{{ .Model }}</td>
              <td data-label="Arm"><span class="arm-badge" data-arm="{{ .Arm }}">{{ .Arm }}</span></td>
              <td data-label="Status"><span class="{{ if .StatusOK }}status-pass{{ else }}status-fail{{ end }}">{{ .Status }}</span></td>
              <td data-label="Output">{{ .Output }}</td>
              <td data-label="Visible">{{ .VisibleOut }}</td>
              <td data-label="Think">{{ .Thinking }}</td>
              <td data-label="Input">{{ .Input }}</td>
              <td data-label="Cache">{{ .CacheRead }}</td>
              <td data-label="Eff. In">{{ .EffectiveIn }}</td>
              <td data-label="Total">{{ .Total }}</td>
              <td data-label="Time">{{ .Time }}</td>
              <td data-label="Tools">{{ .Tools }}</td>
              <td data-label="Retries">{{ .Retries }}</td>
              <td data-label="Zero-JS"><span class="{{ if .ZeroJSOK }}status-pass{{ else }}status-fail{{ end }}">{{ .ZeroJS }}</span></td>
              <td data-label="Offline"><span class="{{ if .OfflineOK }}status-pass{{ else }}status-fail{{ end }}">{{ .Offline }}</span></td>
              <td data-label="SVGs">{{ .SVGs }}</td>
              <td data-label="Blocks">{{ .BraidBlocks }}</td>
              <td data-label="HTML">{{ .HTML }}</td>
              <td data-label="MD">{{ .MD }}</td>
            </tr>
            {{ end }}
          </tbody>
        </table>
      </div>
    </section>

    <section class="section" aria-labelledby="methodology-heading">
      <div class="section-head">
        <h2 id="methodology-heading">Accounting &amp; Methodology Notes</h2>
      </div>
      <div class="methodology">
        <ul>
          <li><strong>Output vs. Visible Output:</strong> Verified <code>agy</code> telemetry includes <code>thinking_tokens</code> inside <code>output_tokens</code>; <code>Visible = output_tokens - thinking_tokens</code> isolates emitted text and tool arguments.</li>
          <li><strong>Total Tokens vs. Effective Input:</strong> <code>total_tokens = uncached input_tokens + output_tokens</code>. Long single-turn HTML writes (&gt;3.5 min) can cross prompt-cache TTL and cause uncached input spikes; compare alongside <code>Effective Input = input_tokens + cache_read_tokens</code> and <code>Wall Time</code> for cache-invariant cost comparisons.</li>
          <li><strong>Isolation &amp; Global Skills:</strong> Baseline runs pass <code>--disable-slash-commands</code> without installing the Braid skill, and any Baseline run touching Braid is flagged contaminated and excluded from aggregates. Globally installed third-party skills (e.g. <code>modern-web-guidance</code>) remain available to Baseline if configured on the host.</li>
        </ul>
      </div>
    </section>
  </main>
</body>
</html>
`))

// RenderReportHTML builds a standalone, zero-JavaScript HTML+CSS benchmark
// dashboard directly from report via html/template (without invoking Braid).
func RenderReportHTML(report EvalReport) ([]byte, error) {
	view := buildReportPageView(report)
	var buf bytes.Buffer
	if err := evalReportTmpl.Execute(&buf, view); err != nil {
		return nil, fmt.Errorf("execute eval report html template: %w", err)
	}
	return buf.Bytes(), nil
}

func buildReportPageView(report EvalReport) reportPageView {
	s := report.Summary
	models := collectModelOrder(report)
	modelsLabel := strings.Join(models, ", ")
	if modelsLabel == "" {
		modelsLabel = defaultModelLabel
	}

	view := reportPageView{
		RunID:         report.RunID,
		Timestamp:     report.Timestamp.UTC().Format(time.RFC3339),
		Effort:        displayEffort(report.Effort),
		CompletePairs: s.CompletePairs,
		TotalPairs:    s.TotalPairs,
		ModelsLabel:   modelsLabel,
		Contaminated:  s.ContaminatedBaselineCount,
		FailedCells:   s.FailedCells,
		//nolint:gosec // G203: evalReportCSS is static CSS embedded at compile time.
		Style:  template.CSS(evalReportCSS),
		KPIs:   buildKPICards(s),
		Alerts: buildAlerts(report),
		Cells:  buildTelemetryRows(report.Cells),
	}

	// Index cells by (model, fixture, arm) for fast side-by-side card construction.
	type cellKey struct {
		model   string
		fixture string
		arm     Arm
	}
	cellMap := make(map[cellKey]CellResult, len(report.Cells))
	for _, c := range report.Cells {
		cellMap[cellKey{model: c.ModelLabel, fixture: c.FixtureID, arm: c.Arm}] = c
	}

	for idx, modelLabel := range models {
		prefix := fmt.Sprintf("m%d", idx+1)
		var modelPairs []PairComparison
		for _, p := range s.Pairs {
			if p.ModelLabel == modelLabel {
				modelPairs = append(modelPairs, p)
			}
		}
		completePairs := completePairsForModel(s.Pairs, modelLabel)

		sec := modelSectionView{
			ModelLabel:  modelLabel,
			ChartPrefix: prefix,
			HasPairs:    len(completePairs) > 0,
		}
		if len(completePairs) > 0 {
			sec.OutputChart = buildOutputStackedChart(prefix, completePairs, func(fixtureID string, arm Arm) CellResult {
				return cellMap[cellKey{model: modelLabel, fixture: fixtureID, arm: arm}]
			})
			sec.TotalChart = buildGroupedBarChart(
				"Total Tokens (Uncached Input + Output)",
				"Side-by-side uncached input plus output tokens for Baseline vs. Braid.",
				completePairs,
				func(p PairComparison) (float64, float64, string, string, string) {
					return float64(p.BaselineTotal), float64(p.BraidTotal),
						formatIntCommas(p.BaselineTotal), formatIntCommas(p.BraidTotal),
						formatDelta(p.TotalDeltaPct)
				},
			)
			sec.EffInChart = buildGroupedBarChart(
				"Effective Input (Input + Cache Read)",
				"Total context tokens processed including prompt-cache hits.",
				completePairs,
				func(p PairComparison) (float64, float64, string, string, string) {
					return float64(p.BaselineEffectiveInput), float64(p.BraidEffectiveInput),
						formatCompactTokens(p.BaselineEffectiveInput), formatCompactTokens(p.BraidEffectiveInput),
						formatDelta(p.EffectiveInputDeltaPct)
				},
			)
			sec.TimeChart = buildGroupedBarChart(
				"Wall-Clock Duration",
				"End-to-end wall-clock duration per cell comparing Baseline vs. Braid.",
				completePairs,
				func(p PairComparison) (float64, float64, string, string, string) {
					baseD := time.Duration(p.BaselineDurationNs)
					braidD := time.Duration(p.BraidDurationNs)
					delta := formatDelta(p.DurationDeltaPct)
					if braidD > 0 && baseD > 0 {
						delta = fmt.Sprintf("%.1fx faster", float64(baseD)/float64(braidD))
						if braidD > baseD {
							delta = formatDelta(p.DurationDeltaPct)
						}
					}
					return baseD.Seconds(), braidD.Seconds(),
						formatDurationShort(baseD), formatDurationShort(braidD),
						delta
				},
			)
		}

		for _, p := range modelPairs {
			baseCell := cellMap[cellKey{model: modelLabel, fixture: p.FixtureID, arm: ArmBaseline}]
			braidCell := cellMap[cellKey{model: modelLabel, fixture: p.FixtureID, arm: ArmBraid}]
			sec.Pairs = append(sec.Pairs, buildPairCard(p, baseCell, braidCell))
		}
		view.Models = append(view.Models, sec)
	}

	return view
}

func buildKPICards(s ReportSummary) []kpiCardView {
	var cards []kpiCardView
	if s.CompletePairs > 0 {
		cards = append(cards,
			kpiCardView{
				Label:  "Output Tokens",
				Value:  formatDelta(s.OutputDeltaPct),
				Detail: fmt.Sprintf("%s → %s", formatIntCommas(s.BaselineOutputTokens), formatIntCommas(s.BraidOutputTokens)),
				Tone:   kpiTone(s.OutputDeltaPct, mvpOutputTarget),
			},
			kpiCardView{
				Label:  "Visible Output",
				Value:  formatDelta(s.VisibleOutputDeltaPct),
				Detail: fmt.Sprintf("%s → %s", formatIntCommas(s.BaselineVisibleOutput), formatIntCommas(s.BraidVisibleOutput)),
				Tone:   kpiTone(s.VisibleOutputDeltaPct, mvpOutputTarget),
			},
			kpiCardView{
				Label:  "Total (In + Out)",
				Value:  formatDelta(s.TotalDeltaPct),
				Detail: fmt.Sprintf("%s → %s", formatIntCommas(s.BaselineTotalTokens), formatIntCommas(s.BraidTotalTokens)),
				Tone:   kpiTone(s.TotalDeltaPct, 0),
			},
			kpiCardView{
				Label:  "Effective Input",
				Value:  formatDelta(s.EffectiveInputDeltaPct),
				Detail: fmt.Sprintf("%s → %s", formatCompactTokens(s.BaselineEffectiveInputTokens), formatCompactTokens(s.BraidEffectiveInputTokens)),
				Tone:   kpiTone(s.EffectiveInputDeltaPct, 0),
			},
			kpiCardView{
				Label:  "Combined Time",
				Value:  formatSpeedupValue(time.Duration(s.BaselineDurationNs), time.Duration(s.BraidDurationNs), s.DurationDeltaPct),
				Detail: fmt.Sprintf("%s → %s (%s)", formatDurationClock(time.Duration(s.BaselineDurationNs)), formatDurationClock(time.Duration(s.BraidDurationNs)), formatDelta(s.DurationDeltaPct)),
				Tone:   kpiTone(s.DurationDeltaPct, 0),
			},
		)
	} else {
		cards = append(cards, kpiCardView{
			Label:  "Complete Pairs",
			Value:  fmt.Sprintf("%d/%d", s.CompletePairs, s.TotalPairs),
			Detail: "No complete uncontaminated pairs",
			Tone:   "warning",
		})
	}

	if s.BraidZeroJSTotal > 0 {
		tone := "positive"
		if s.BraidZeroJSPass < s.BraidZeroJSTotal || s.BraidRetryBarPass < s.BraidZeroJSTotal {
			tone = "warning"
		}
		cards = append(cards, kpiCardView{
			Label:  "Braid Reliability",
			Value:  fmt.Sprintf("%d/%d zero-JS", s.BraidZeroJSPass, s.BraidZeroJSTotal),
			Detail: fmt.Sprintf("<=1 retry: %d/%d (max %d)", s.BraidRetryBarPass, s.BraidZeroJSTotal, s.MaxBraidRetries),
			Tone:   tone,
		})
	}
	return cards
}

func buildAlerts(report EvalReport) []alertView {
	var failures []alertItemView
	var contamination []alertItemView
	var auditIssues []alertItemView

	for _, c := range report.Cells {
		label := fmt.Sprintf("%s / %s / %s", oneLine(c.ModelLabel), oneLine(c.FixtureID), c.Arm)
		if c.Status != cellStatusOK {
			failures = append(failures, alertItemView{Label: label, Detail: oneLine(c.Error)})
		} else if !c.Audit.HTMLFound {
			failures = append(failures, alertItemView{Label: label, Detail: "no generated HTML artifact discovered"})
		}
		if c.Contaminated {
			contamination = append(contamination, alertItemView{Label: label, Detail: "baseline arm loaded braid skill or invoked braid build (excluded from complete pairs)"})
		}
		if c.Audit.HTMLFound && !c.Audit.ZeroJS {
			auditIssues = append(auditIssues, alertItemView{Label: label, Detail: "zero-JS violations: " + strings.Join(c.Audit.JSViolations, "; ")})
		}
		if c.Audit.HTMLFound && !c.Audit.SelfContained {
			auditIssues = append(auditIssues, alertItemView{Label: label, Detail: "external refs: " + strings.Join(c.Audit.ExternalRefs, "; ")})
		}
	}

	var alerts []alertView
	if len(failures) > 0 {
		alerts = append(alerts, alertView{Severity: "danger", Title: "Failed or Incomplete Cells", Items: failures})
	}
	if len(contamination) > 0 {
		alerts = append(alerts, alertView{Severity: "warning", Title: "Baseline Contamination Detected", Items: contamination})
	}
	if len(auditIssues) > 0 {
		alerts = append(alerts, alertView{Severity: "warning", Title: "HTML Audit Violations", Items: auditIssues})
	}
	return alerts
}

func buildOutputStackedChart(prefix string, pairs []PairComparison, lookup func(fixtureID string, arm Arm) CellResult) stackedBarChartView {
	maxVal := 1.0
	for _, p := range pairs {
		maxVal = max(maxVal, float64(p.BaselineOutput), float64(p.BraidOutput))
	}

	chart := stackedBarChartView{
		Title:       "Output Tokens Split (Visible vs. Thinking)",
		Description: "Stacked horizontal bar chart comparing Baseline and Braid output tokens split into visible output and thinking tokens.",
		Height:      svgTopPad*2 + len(pairs)*svgRowStep,
		ChartX:      svgChartX,
		ChartW:      svgChartW,
		PatternBase: prefix + "-hatch-base",
		PatternBrd:  prefix + "-hatch-braid",
	}

	for i, p := range pairs {
		baseCell := lookup(p.FixtureID, ArmBaseline)
		braidCell := lookup(p.FixtureID, ArmBraid)
		groupY := svgTopPad + i*svgRowStep
		baseY := groupY
		braidY := groupY + svgBarHeight + 6

		baseVis := baseCell.Metrics.VisibleOutputTokens()
		baseThink := baseCell.Metrics.ThinkingTokens
		baseVisW := scaleBarWidth(float64(baseVis), maxVal)
		baseTotalW := scaleBarWidth(float64(p.BaselineOutput), maxVal)
		baseThinkW := max(0, baseTotalW-baseVisW)

		braidVis := braidCell.Metrics.VisibleOutputTokens()
		braidThink := braidCell.Metrics.ThinkingTokens
		braidVisW := scaleBarWidth(float64(braidVis), maxVal)
		braidTotalW := scaleBarWidth(float64(p.BraidOutput), maxVal)
		braidThinkW := max(0, braidTotalW-braidVisW)

		chart.Rows = append(chart.Rows, stackedPairRowView{
			FixtureName: truncateSVGLabel(p.FixtureName, 14),
			DeltaLabel:  formatDelta(p.OutputDeltaPct),
			DeltaPos:    p.OutputDeltaPct < 0,
			GroupY:      groupY,
			BaseY:       baseY,
			BraidY:      braidY,
			BaseVisW:    baseVisW,
			BaseThinkX:  svgChartX + baseVisW,
			BaseThinkW:  baseThinkW,
			BaseLabel:   fmt.Sprintf("%s (%s vis + %s thk)", formatIntCommas(p.BaselineOutput), formatCompactTokens(baseVis), formatCompactTokens(baseThink)),
			BaseTextX:   svgChartX + svgChartW + 10,
			BraidVisW:   braidVisW,
			BraidThinkX: svgChartX + braidVisW,
			BraidThinkW: braidThinkW,
			BraidLabel:  fmt.Sprintf("%s (%s vis + %s thk)", formatIntCommas(p.BraidOutput), formatCompactTokens(braidVis), formatCompactTokens(braidThink)),
			BraidTextX:  svgChartX + svgChartW + 10,
		})
	}
	return chart
}

func buildGroupedBarChart(
	title, desc string,
	pairs []PairComparison,
	extract func(PairComparison) (baseVal, braidVal float64, baseLbl, braidLbl, deltaLbl string),
) groupedBarChartView {
	type rawRow struct {
		name     string
		baseVal  float64
		braidVal float64
		baseLbl  string
		braidLbl string
		deltaLbl string
	}
	rows := make([]rawRow, 0, len(pairs))
	maxVal := 1.0
	for _, p := range pairs {
		bv, rv, bl, rl, dl := extract(p)
		maxVal = max(maxVal, bv, rv)
		rows = append(rows, rawRow{
			name:     p.FixtureName,
			baseVal:  bv,
			braidVal: rv,
			baseLbl:  bl,
			braidLbl: rl,
			deltaLbl: dl,
		})
	}

	chart := groupedBarChartView{
		Title:       title,
		Description: desc,
		Height:      svgTopPad*2 + len(rows)*svgRowStep,
		ChartX:      svgChartX,
		ChartW:      svgChartW,
	}
	for i, r := range rows {
		groupY := svgTopPad + i*svgRowStep
		baseY := groupY
		braidY := groupY + svgBarHeight + 6
		chart.Rows = append(chart.Rows, groupedPairRowView{
			FixtureName: truncateSVGLabel(r.name, 14),
			DeltaLabel:  r.deltaLbl,
			DeltaPos:    r.braidVal <= r.baseVal,
			GroupY:      groupY,
			BaseY:       baseY,
			BraidY:      braidY,
			BaseW:       scaleBarWidth(r.baseVal, maxVal),
			BaseLabel:   r.baseLbl,
			BaseTextX:   svgChartX + svgChartW + 10,
			BraidW:      scaleBarWidth(r.braidVal, maxVal),
			BraidLabel:  r.braidLbl,
			BraidTextX:  svgChartX + svgChartW + 10,
		})
	}
	return chart
}

func buildPairCard(p PairComparison, baseCell, braidCell CellResult) pairCardView {
	card := pairCardView{
		FixtureID:     p.FixtureID,
		FixtureName:   p.FixtureName,
		Complete:      p.Complete,
		OutputDelta:   formatDeltaIfComplete(p.Complete, p.OutputDeltaPct),
		OutputPos:     p.OutputDeltaPct < 0,
		BaseOut:       formatIntCommas(p.BaselineOutput),
		BraidOut:      formatIntCommas(p.BraidOutput),
		BaseVis:       formatIntCommas(p.BaselineVisibleOutput),
		BraidVis:      formatIntCommas(p.BraidVisibleOutput),
		VisDelta:      formatDeltaIfComplete(p.Complete, p.VisibleOutputDeltaPct),
		VisPos:        p.VisibleOutputDeltaPct < 0,
		BaseTotal:     formatIntCommas(p.BaselineTotal),
		BraidTotal:    formatIntCommas(p.BraidTotal),
		TotalDelta:    formatDeltaIfComplete(p.Complete, p.TotalDeltaPct),
		TotalPos:      p.TotalDeltaPct < 0,
		BaseEffIn:     formatCompactTokens(p.BaselineEffectiveInput),
		BraidEffIn:    formatCompactTokens(p.BraidEffectiveInput),
		EffInDelta:    formatDeltaIfComplete(p.Complete, p.EffectiveInputDeltaPct),
		EffInPos:      p.EffectiveInputDeltaPct < 0,
		BaseTime:      formatDurationShort(time.Duration(p.BaselineDurationNs)),
		BraidTime:     formatDurationShort(time.Duration(p.BraidDurationNs)),
		TimeDelta:     formatDeltaIfComplete(p.Complete, p.DurationDeltaPct),
		TimePos:       p.DurationDeltaPct < 0,
		BaseTools:     baseCell.Metrics.ToolCalls,
		BraidTools:    braidCell.Metrics.ToolCalls,
		BaseSVGs:      baseCell.Audit.SVGCount,
		BraidSVGs:     braidCell.Audit.SVGCount,
		BaseHTML:      formatBytesKB(baseCell.Audit.HTMLBytes),
		BraidHTML:     formatBytesKB(braidCell.Audit.HTMLBytes),
		BraidMD:       formatBytesKB(braidCell.Audit.MDBytes),
		BlockTags:     formatBlockTags(braidCell.Audit.BraidBlocks),
		BaselineHref:  safeRelativeHref(baseCell.SavedHTML),
		BraidHTMLHref: safeRelativeHref(braidCell.SavedHTML),
		BraidMDHref:   safeRelativeHref(braidCell.SavedMD),
	}
	return card
}

func buildTelemetryRows(cells []CellResult) []telemetryRowView {
	rows := make([]telemetryRowView, 0, len(cells))
	for _, c := range cells {
		status := c.Status
		if c.Contaminated {
			status += " (contaminated)"
		}
		rows = append(rows, telemetryRowView{
			Model:       c.ModelLabel,
			FixtureID:   c.FixtureID,
			Arm:         string(c.Arm),
			Status:      status,
			StatusOK:    c.Status == cellStatusOK && !c.Contaminated,
			Output:      formatIntCommas(c.Metrics.OutputTokens),
			VisibleOut:  formatIntCommas(c.Metrics.VisibleOutputTokens()),
			Thinking:    formatIntCommas(c.Metrics.ThinkingTokens),
			Input:       formatIntCommas(c.Metrics.InputTokens),
			CacheRead:   formatIntCommas(c.Metrics.CacheReadTokens),
			EffectiveIn: formatIntCommas(c.Metrics.EffectiveInputTokens()),
			Total:       formatIntCommas(c.Metrics.TotalTokens),
			Time:        formatDurationShort(c.Metrics.Duration),
			Tools:       c.Metrics.ToolCalls,
			Retries:     c.Metrics.BuildRetries,
			ZeroJS:      formatAuditPass(c.Audit.HTMLFound, c.Audit.ZeroJS),
			ZeroJSOK:    c.Audit.HTMLFound && c.Audit.ZeroJS,
			Offline:     formatAuditPass(c.Audit.HTMLFound, c.Audit.SelfContained),
			OfflineOK:   c.Audit.HTMLFound && c.Audit.SelfContained,
			SVGs:        c.Audit.SVGCount,
			BraidBlocks: c.Audit.BraidBlocks.Total(),
			HTML:        formatBytesKB(c.Audit.HTMLBytes),
			MD:          formatBytesKB(c.Audit.MDBytes),
		})
	}
	return rows
}

func formatBlockTags(b BraidBlockCounts) []string {
	type pair struct {
		name  string
		count int
	}
	all := []pair{
		{"d2", b.Diagrams},
		{"snippet", b.Snippets},
		{"compare", b.Compares},
		{"cards", b.Cards},
		{"steps", b.Steps},
		{"chart", b.Charts},
		{"callout", b.Callouts},
		{"accordion", b.Accordions},
		{"schema", b.Schemas},
		{"transform", b.Transforms},
		{"scenario", b.Scenarios},
	}
	var tags []string
	for _, p := range all {
		if p.count > 0 {
			tags = append(tags, fmt.Sprintf("%d %s", p.count, p.name))
		}
	}
	return tags
}

func safeRelativeHref(rel string) string {
	cleaned := strings.TrimSpace(strings.ReplaceAll(rel, `\`, "/"))
	if cleaned == "" || strings.HasPrefix(cleaned, "/") || strings.Contains(cleaned, ":") {
		return ""
	}
	cleaned = path.Clean(cleaned)
	if cleaned == "." || strings.HasPrefix(cleaned, "../") {
		return ""
	}
	return "./" + cleaned
}

func scaleBarWidth(val, maxVal float64) int {
	if val <= 0 || maxVal <= 0 {
		return 0
	}
	w := int(math.Round((val / maxVal) * float64(svgChartW)))
	if w < 2 {
		return 2
	}
	if w > svgChartW {
		return svgChartW
	}
	return w
}

func kpiTone(deltaPct, positiveThreshold float64) string {
	switch {
	case deltaPct <= positiveThreshold:
		return "positive"
	case deltaPct < 0:
		return "neutral"
	default:
		return "warning"
	}
}

func formatDeltaIfComplete(complete bool, delta float64) string {
	if !complete {
		return "-"
	}
	return formatDelta(delta)
}

func formatSpeedupValue(base, cur time.Duration, deltaPct float64) string {
	if base > 0 && cur > 0 && cur < base {
		return fmt.Sprintf("%.2fx faster", float64(base)/float64(cur))
	}
	return formatDelta(deltaPct)
}

func formatDurationClock(d time.Duration) string {
	if d <= 0 {
		return "-"
	}
	totalSec := int(math.Round(d.Seconds()))
	if totalSec < 60 {
		return fmt.Sprintf("%ds", totalSec)
	}
	return fmt.Sprintf("%dm %02ds", totalSec/60, totalSec%60)
}

func formatIntCommas(n int) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		if neg {
			return "-" + s
		}
		return s
	}
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	rem := len(s) % 3
	if rem > 0 {
		b.WriteString(s[:rem])
		if len(s) > rem {
			b.WriteByte(',')
		}
	}
	for i := rem; i < len(s); i += 3 {
		if i > rem {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

func formatCompactTokens(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.2fM", float64(n)/1_000_000.0)
	case n >= 10_000:
		return fmt.Sprintf("%.1fk", float64(n)/1_000.0)
	default:
		return formatIntCommas(n)
	}
}

func truncateSVGLabel(s string, maxRunes int) string {
	count := 0
	for i := range s {
		if count == maxRunes {
			return s[:i] + "…"
		}
		count++
	}
	return s
}
