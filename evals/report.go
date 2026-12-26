package main

import (
	"context"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/vmarin93/braid/internal/parser"
	"github.com/vmarin93/braid/internal/render"
	"github.com/vmarin93/braid/internal/spec"
)

const (
	cellStatusOK    = "ok"
	cellStatusError = "error"

	defaultModelLabel = "default"
	mvpOutputTarget   = -50.0 // >= 50% output token reduction (braid vs baseline)
)

// FixtureSpec matches one entry in evals/fixtures/manifest.yaml.
type FixtureSpec struct {
	ID          string `yaml:"id" json:"id"`
	Name        string `yaml:"name" json:"name"`
	Tier        string `yaml:"tier" json:"tier"`
	Dir         string `yaml:"dir" json:"dir"`
	Scope       string `yaml:"scope" json:"scope"`
	Description string `yaml:"description" json:"description"`
}

// CellResult stores metrics, audit outcomes, and artifact paths for one
// (model, fixture, arm) execution.
type CellResult struct {
	Model        string      `json:"model,omitempty"`
	ModelLabel   string      `json:"model_label"`
	FixtureID    string      `json:"fixture_id"`
	FixtureName  string      `json:"fixture_name"`
	Arm          Arm         `json:"arm"`
	Status       string      `json:"status"`
	Error        string      `json:"error,omitempty"`
	Contaminated bool        `json:"contaminated,omitempty"`
	Metrics      RunMetrics  `json:"metrics"`
	Audit        AuditResult `json:"audit"`
	SavedHTML    string      `json:"saved_html,omitempty"`
	SavedMD      string      `json:"saved_md,omitempty"`
	StreamLog    string      `json:"stream_log,omitempty"`
}

// PairComparison holds side-by-side deltas for one (model, fixture) pair.
type PairComparison struct {
	ModelLabel            string  `json:"model_label"`
	FixtureID             string  `json:"fixture_id"`
	FixtureName           string  `json:"fixture_name"`
	Complete              bool    `json:"complete"`
	BaselineOutput        int     `json:"baseline_output_tokens"`
	BraidOutput           int     `json:"braid_output_tokens"`
	OutputDeltaPct        float64 `json:"output_delta_pct"`
	BaselineVisibleOutput int     `json:"baseline_visible_output_tokens"`
	BraidVisibleOutput    int     `json:"braid_visible_output_tokens"`
	VisibleOutputDeltaPct float64 `json:"visible_output_delta_pct"`
	BaselineTotal         int     `json:"baseline_total_tokens"`
	BraidTotal            int     `json:"braid_total_tokens"`
	TotalDeltaPct         float64 `json:"total_delta_pct"`
	BaselineDurationNs    int64   `json:"baseline_duration_ns"`
	BraidDurationNs       int64   `json:"braid_duration_ns"`
	DurationDeltaPct      float64 `json:"duration_delta_pct"`
}

// ReportSummary aggregates honest A/B numbers over complete baseline+braid pairs.
type ReportSummary struct {
	TotalCells                int              `json:"total_cells"`
	FailedCells               int              `json:"failed_cells"`
	TotalPairs                int              `json:"total_pairs"`
	CompletePairs             int              `json:"complete_pairs"`
	BaselineOutputTokens      int              `json:"baseline_output_tokens"`
	BraidOutputTokens         int              `json:"braid_output_tokens"`
	OutputDeltaPct            float64          `json:"output_delta_pct"`
	BaselineVisibleOutput     int              `json:"baseline_visible_output_tokens"`
	BraidVisibleOutput        int              `json:"braid_visible_output_tokens"`
	VisibleOutputDeltaPct     float64          `json:"visible_output_delta_pct"`
	BaselineTotalTokens       int              `json:"baseline_total_tokens"`
	BraidTotalTokens          int              `json:"braid_total_tokens"`
	TotalDeltaPct             float64          `json:"total_delta_pct"`
	BaselineZeroJSPass        int              `json:"baseline_zero_js_pass"`
	BaselineZeroJSTotal       int              `json:"baseline_zero_js_total"`
	BraidZeroJSPass           int              `json:"braid_zero_js_pass"`
	BraidZeroJSTotal          int              `json:"braid_zero_js_total"`
	BraidRetryBarPass         int              `json:"braid_retry_bar_pass"`
	MaxBraidRetries           int              `json:"max_braid_retries"`
	ContaminatedBaselineCount int              `json:"contaminated_baseline_count"`
	Pairs                     []PairComparison `json:"pairs,omitempty"`
}

// EvalReport is the top-level JSON artifact saved to results.json.
type EvalReport struct {
	RunID     string        `json:"run_id"`
	Timestamp time.Time     `json:"timestamp"`
	Effort    Effort        `json:"effort"`
	Models    []string      `json:"models"`
	Fixtures  []FixtureSpec `json:"fixtures"`
	Cells     []CellResult  `json:"cells"`
	Summary   ReportSummary `json:"summary"`
}

// ComputeSummary aggregates per-pair and overall A/B statistics.
// Only complete, uncontaminated pairs (both baseline and braid succeeded with
// generated HTML, and baseline did not touch braid) contribute to aggregate token deltas.
func ComputeSummary(cells []CellResult) ReportSummary {
	type pairKey struct {
		model   string
		fixture string
	}
	type pairSlot struct {
		fixtureName string
		baseline    *CellResult
		braid       *CellResult
	}

	var s ReportSummary
	s.TotalCells = len(cells)

	var order []pairKey
	slots := make(map[pairKey]*pairSlot)

	for i := range cells {
		c := &cells[i]
		if c.Status != cellStatusOK {
			s.FailedCells++
		}
		if c.Contaminated {
			s.ContaminatedBaselineCount++
		}

		switch c.Arm {
		case ArmBaseline:
			s.BaselineZeroJSTotal++
			if c.Status == cellStatusOK && c.Audit.HTMLFound && c.Audit.ZeroJS {
				s.BaselineZeroJSPass++
			}
		case ArmBraid:
			s.BraidZeroJSTotal++
			if c.Status == cellStatusOK && c.Audit.HTMLFound && c.Audit.ZeroJS {
				s.BraidZeroJSPass++
			}
			if c.Status == cellStatusOK && c.Audit.HTMLFound && c.Metrics.BuildRetries <= 1 {
				s.BraidRetryBarPass++
			}
			if c.Metrics.BuildRetries > s.MaxBraidRetries {
				s.MaxBraidRetries = c.Metrics.BuildRetries
			}
		}

		key := pairKey{model: c.ModelLabel, fixture: c.FixtureID}
		slot, exists := slots[key]
		if !exists {
			slot = &pairSlot{fixtureName: c.FixtureName}
			slots[key] = slot
			order = append(order, key)
		}
		switch c.Arm {
		case ArmBaseline:
			if slot.baseline == nil {
				slot.baseline = c
			}
		case ArmBraid:
			if slot.braid == nil {
				slot.braid = c
			}
		}
	}

	s.TotalPairs = len(order)
	for _, key := range order {
		slot := slots[key]
		pair := PairComparison{
			ModelLabel:  key.model,
			FixtureID:   key.fixture,
			FixtureName: slot.fixtureName,
		}
		if slot.baseline != nil {
			pair.BaselineOutput = slot.baseline.Metrics.OutputTokens
			pair.BaselineVisibleOutput = slot.baseline.Metrics.VisibleOutputTokens()
			pair.BaselineTotal = slot.baseline.Metrics.TotalTokens
			pair.BaselineDurationNs = int64(slot.baseline.Metrics.Duration)
		}
		if slot.braid != nil {
			pair.BraidOutput = slot.braid.Metrics.OutputTokens
			pair.BraidVisibleOutput = slot.braid.Metrics.VisibleOutputTokens()
			pair.BraidTotal = slot.braid.Metrics.TotalTokens
			pair.BraidDurationNs = int64(slot.braid.Metrics.Duration)
		}

		complete := slot.baseline != nil && slot.braid != nil &&
			slot.baseline.Status == cellStatusOK && slot.braid.Status == cellStatusOK &&
			slot.baseline.Audit.HTMLFound && slot.braid.Audit.HTMLFound &&
			!slot.baseline.Contaminated
		pair.Complete = complete

		if complete {
			pair.OutputDeltaPct = pctDelta(pair.BaselineOutput, pair.BraidOutput)
			pair.VisibleOutputDeltaPct = pctDelta(pair.BaselineVisibleOutput, pair.BraidVisibleOutput)
			pair.TotalDeltaPct = pctDelta(pair.BaselineTotal, pair.BraidTotal)
			pair.DurationDeltaPct = pctDeltaFloat(float64(pair.BaselineDurationNs), float64(pair.BraidDurationNs))

			s.CompletePairs++
			s.BaselineOutputTokens += pair.BaselineOutput
			s.BraidOutputTokens += pair.BraidOutput
			s.BaselineVisibleOutput += pair.BaselineVisibleOutput
			s.BraidVisibleOutput += pair.BraidVisibleOutput
			s.BaselineTotalTokens += pair.BaselineTotal
			s.BraidTotalTokens += pair.BraidTotal
		}

		s.Pairs = append(s.Pairs, pair)
	}

	if s.CompletePairs > 0 {
		s.OutputDeltaPct = pctDelta(s.BaselineOutputTokens, s.BraidOutputTokens)
		s.VisibleOutputDeltaPct = pctDelta(s.BaselineVisibleOutput, s.BraidVisibleOutput)
		s.TotalDeltaPct = pctDelta(s.BaselineTotalTokens, s.BraidTotalTokens)
	}

	return s
}

func pctDelta(base, cur int) float64 {
	return pctDeltaFloat(float64(base), float64(cur))
}

func pctDeltaFloat(base, cur float64) float64 {
	if base <= 0 {
		return 0
	}
	return math.Round(((cur-base)/base)*1000) / 10
}

// FormatSummaryTable writes a clean aligned A/B comparison table to w.
func FormatSummaryTable(w io.Writer, report EvalReport) error {
	if _, err := fmt.Fprintf(w, "\n=== Braid A/B Eval Summary (run %s, effort=%s) ===\n\n", report.RunID, displayEffort(report.Effort)); err != nil {
		return err
	}

	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "MODEL\tFIXTURE\tARM\tSTATUS\tOUTPUT\tVISIBLE\tTHINK\tINPUT\tCACHE\tTOTAL\tTIME\tTOOLS\tRETRIES\tZERO-JS\tOFFLINE\tSVGS\tHTML\tMD"); err != nil {
		return err
	}
	for _, c := range report.Cells {
		status := c.Status
		if c.Contaminated {
			status += "!"
		}
		if _, err := fmt.Fprintf(
			tw,
			"%s\t%s\t%s\t%s\t%d\t%d\t%d\t%d\t%d\t%d\t%s\t%d\t%d\t%s\t%s\t%d\t%s\t%s\n",
			c.ModelLabel,
			c.FixtureID,
			c.Arm,
			status,
			c.Metrics.OutputTokens,
			c.Metrics.VisibleOutputTokens(),
			c.Metrics.ThinkingTokens,
			c.Metrics.InputTokens,
			c.Metrics.CacheReadTokens,
			c.Metrics.TotalTokens,
			formatDurationShort(c.Metrics.Duration),
			c.Metrics.ToolCalls,
			c.Metrics.BuildRetries,
			formatAuditPass(c.Audit.HTMLFound, c.Audit.ZeroJS),
			formatAuditPass(c.Audit.HTMLFound, c.Audit.SelfContained),
			c.Audit.SVGCount,
			formatBytesKB(c.Audit.HTMLBytes),
			formatBytesKB(c.Audit.MDBytes),
		); err != nil {
			return err
		}
	}
	if err := tw.Flush(); err != nil {
		return err
	}

	s := report.Summary
	if s.CompletePairs > 0 {
		if _, err := fmt.Fprintf(w, "\nAggregate across %d/%d complete pairs:\n", s.CompletePairs, s.TotalPairs); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "  Output tokens:   %d -> %d (%s)\n", s.BaselineOutputTokens, s.BraidOutputTokens, formatDelta(s.OutputDeltaPct)); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "  Visible output:  %d -> %d (%s)\n", s.BaselineVisibleOutput, s.BraidVisibleOutput, formatDelta(s.VisibleOutputDeltaPct)); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "  Total tokens:    %d -> %d (%s)\n", s.BaselineTotalTokens, s.BraidTotalTokens, formatDelta(s.TotalDeltaPct)); err != nil {
			return err
		}
	}
	if s.BraidZeroJSTotal > 0 {
		if _, err := fmt.Fprintf(w, "  Braid zero-JS:   %d/%d pass | <=1 retry: %d/%d (max retries: %d)\n", s.BraidZeroJSPass, s.BraidZeroJSTotal, s.BraidRetryBarPass, s.BraidZeroJSTotal, s.MaxBraidRetries); err != nil {
			return err
		}
	}
	if s.ContaminatedBaselineCount > 0 {
		if _, err := fmt.Fprintf(w, "  WARNING:         %d baseline run(s) showed braid skill/build contamination (excluded from complete pairs)\n", s.ContaminatedBaselineCount); err != nil {
			return err
		}
	}
	return nil
}

// GenerateReportMarkdown generates a dogfooded Braid Markdown document for report
// by marshaling spec structs with yaml.v3 so emitted YAML matches parser.Parse by construction.
func GenerateReportMarkdown(report EvalReport) string {
	var b strings.Builder
	s := report.Summary
	effortLabel := displayEffort(report.Effort)

	fm := spec.Frontmatter{
		Title:    "Braid Local A/B Eval Report",
		Subtitle: fmt.Sprintf("Run %s | Effort: %s | Complete Pairs: %d/%d", report.RunID, effortLabel, s.CompletePairs, s.TotalPairs),
	}
	if s.CompletePairs > 0 {
		fm.Metrics = append(fm.Metrics,
			spec.Metric{Label: "Output Tokens", Value: formatDelta(s.OutputDeltaPct), Tone: deltaTone(s.OutputDeltaPct, mvpOutputTarget)},
			spec.Metric{Label: "Visible Output", Value: formatDelta(s.VisibleOutputDeltaPct), Tone: deltaTone(s.VisibleOutputDeltaPct, mvpOutputTarget)},
			spec.Metric{Label: "Total Tokens", Value: formatDelta(s.TotalDeltaPct), Tone: deltaTone(s.TotalDeltaPct, 0)},
		)
	} else {
		fm.Metrics = append(fm.Metrics, spec.Metric{
			Label: "Complete Pairs",
			Value: fmt.Sprintf("%d/%d", s.CompletePairs, s.TotalPairs),
			Tone:  spec.MetricToneWarning,
		})
	}
	if s.BraidZeroJSTotal > 0 {
		zeroJSTone := spec.MetricTonePositive
		if s.BraidZeroJSPass < s.BraidZeroJSTotal {
			zeroJSTone = spec.MetricToneWarning
		}
		retryTone := spec.MetricTonePositive
		if s.BraidRetryBarPass < s.BraidZeroJSTotal {
			retryTone = spec.MetricToneWarning
		}
		fm.Metrics = append(fm.Metrics,
			spec.Metric{Label: "Braid Zero-JS", Value: fmt.Sprintf("%d/%d", s.BraidZeroJSPass, s.BraidZeroJSTotal), Tone: zeroJSTone},
			spec.Metric{Label: "Braid <=1 Retry", Value: fmt.Sprintf("%d/%d (max %d)", s.BraidRetryBarPass, s.BraidZeroJSTotal, s.MaxBraidRetries), Tone: retryTone},
		)
	}

	b.WriteString("---\n")
	b.WriteString(mustMarshalYAML(fm))
	b.WriteString("---\n\n")

	fmt.Fprintf(&b, "Automated A/B comparison of **Baseline raw HTML** vs. **Braid** generated on `%s` (effort: `%s`).\n\n", report.Timestamp.UTC().Format(time.RFC3339), effortLabel)

	b.WriteString("## Executive Summary\n\n")
	if s.CompletePairs > 0 {
		b.WriteString("| Metric | Baseline | Braid | Delta |\n")
		b.WriteString("| :--- | ---: | ---: | ---: |\n")
		fmt.Fprintf(&b, "| Output tokens (incl. thinking) | %d | %d | %s |\n", s.BaselineOutputTokens, s.BraidOutputTokens, formatDelta(s.OutputDeltaPct))
		fmt.Fprintf(&b, "| Visible output tokens | %d | %d | %s |\n", s.BaselineVisibleOutput, s.BraidVisibleOutput, formatDelta(s.VisibleOutputDeltaPct))
		fmt.Fprintf(&b, "| Total tokens (input + output) | %d | %d | %s |\n", s.BaselineTotalTokens, s.BraidTotalTokens, formatDelta(s.TotalDeltaPct))
		fmt.Fprintf(&b, "| Zero-JS HTML pass | %d/%d | %d/%d | - |\n", s.BaselineZeroJSPass, s.BaselineZeroJSTotal, s.BraidZeroJSPass, s.BraidZeroJSTotal)
		fmt.Fprintf(&b, "| Braid <=1 build retry | - | %d/%d (max %d) | - |\n\n", s.BraidRetryBarPass, s.BraidZeroJSTotal, s.MaxBraidRetries)
	} else {
		b.WriteString("No complete, uncontaminated Baseline + Braid pairs finished in this run.\n\n")
	}

	writeAnomalyCallouts(&b, report)

	// One chapter per model so every chart stays within spec.MaxChartItems (6).
	for _, modelLabel := range collectModelOrder(report) {
		fmt.Fprintf(&b, "## Model: %s\n\n", oneLine(modelLabel))
		completePairs := completePairsForModel(s.Pairs, modelLabel)

		writePairCharts(&b, "Output Tokens (Baseline vs. Braid)", completePairs, func(p PairComparison) (int, int) {
			return p.BaselineOutput, p.BraidOutput
		})
		writePairCharts(&b, "Total Tokens (Baseline vs. Braid)", completePairs, func(p PairComparison) (int, int) {
			return p.BaselineTotal, p.BraidTotal
		})

		b.WriteString("### Per-Cell Telemetry & Audit\n\n")
		b.WriteString("| Fixture | Arm | Status | Output | Visible Out | Thinking | Input | Cache Read | Total | Time | Tools | Retries | Zero-JS | Offline | SVGs | Braid Blocks | HTML | MD |\n")
		b.WriteString("| :--- | :--- | :--- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | :--- | :--- | ---: | ---: | ---: | ---: |\n")
		for _, c := range report.Cells {
			if c.ModelLabel != modelLabel {
				continue
			}
			status := c.Status
			if c.Contaminated {
				status += " (contaminated)"
			}
			fmt.Fprintf(
				&b,
				"| %s | %s | %s | %d | %d | %d | %d | %d | %d | %s | %d | %d | %s | %s | %d | %d | %s | %s |\n",
				escapeMDTableCell(mdCodeSpan(c.FixtureID)),
				c.Arm,
				status,
				c.Metrics.OutputTokens,
				c.Metrics.VisibleOutputTokens(),
				c.Metrics.ThinkingTokens,
				c.Metrics.InputTokens,
				c.Metrics.CacheReadTokens,
				c.Metrics.TotalTokens,
				formatDurationShort(c.Metrics.Duration),
				c.Metrics.ToolCalls,
				c.Metrics.BuildRetries,
				formatAuditPass(c.Audit.HTMLFound, c.Audit.ZeroJS),
				formatAuditPass(c.Audit.HTMLFound, c.Audit.SelfContained),
				c.Audit.SVGCount,
				c.Audit.BraidBlocks.Total(),
				formatBytesKB(c.Audit.HTMLBytes),
				formatBytesKB(c.Audit.MDBytes),
			)
		}
		b.WriteString("\n")
	}

	return b.String()
}

func writeAnomalyCallouts(b *strings.Builder, report EvalReport) {
	var failures []string
	var auditIssues []string
	var contamination []string

	for _, c := range report.Cells {
		label := fmt.Sprintf("%s / %s / %s", oneLine(c.ModelLabel), oneLine(c.FixtureID), c.Arm)
		if c.Status != cellStatusOK {
			failures = append(failures, fmt.Sprintf("%s: %s", mdCodeSpan(label), mdCodeSpan(oneLine(c.Error))))
		} else if !c.Audit.HTMLFound {
			failures = append(failures, fmt.Sprintf("%s: no generated HTML artifact discovered", mdCodeSpan(label)))
		}
		if c.Audit.HTMLFound && !c.Audit.ZeroJS {
			auditIssues = append(auditIssues, fmt.Sprintf("%s failed zero-JS (%s)", mdCodeSpan(label), formatCodeSpanList(c.Audit.JSViolations)))
		}
		if c.Audit.HTMLFound && !c.Audit.SelfContained {
			auditIssues = append(auditIssues, fmt.Sprintf("%s external refs (%s)", mdCodeSpan(label), formatCodeSpanList(c.Audit.ExternalRefs)))
		}
		if c.Contaminated {
			contamination = append(contamination, mdCodeSpan(label))
		}
	}

	if len(failures) > 0 {
		writeFencedYAML(b, "callout", spec.CalloutBlock{
			Severity: spec.CalloutSeverityDanger,
			Title:    "Failed or Incomplete Cells",
			Body:     strings.Join(failures, "; "),
		})
	}
	if len(contamination) > 0 {
		writeFencedYAML(b, "callout", spec.CalloutBlock{
			Severity: spec.CalloutSeverityWarning,
			Title:    "Baseline Contamination Detected",
			Body:     "Baseline arm unexpectedly loaded the braid skill or ran braid build (excluded from complete pairs): " + strings.Join(contamination, ", "),
		})
	}
	if len(auditIssues) > 0 {
		writeFencedYAML(b, "callout", spec.CalloutBlock{
			Severity: spec.CalloutSeverityWarning,
			Title:    "HTML Audit Violations",
			Body:     strings.Join(auditIssues, "; "),
		})
	}
}

// writePairCharts emits one or more bar charts chunked to at most spec.MaxChartItems
// bars (3 baseline+braid pairs per chart) so generated report.md always passes validation.
func writePairCharts(b *strings.Builder, baseTitle string, pairs []PairComparison, values func(PairComparison) (int, int)) {
	if len(pairs) == 0 {
		return
	}
	const maxPairsPerChart = spec.MaxChartItems / 2
	totalChunks := (len(pairs) + maxPairsPerChart - 1) / maxPairsPerChart

	for chunkIdx := range totalChunks {
		start := chunkIdx * maxPairsPerChart
		end := min(start+maxPairsPerChart, len(pairs))
		chunk := pairs[start:end]

		title := baseTitle
		if totalChunks > 1 {
			title = fmt.Sprintf("%s (%d/%d)", baseTitle, chunkIdx+1, totalChunks)
		}

		items := make([]spec.ChartItem, 0, len(chunk)*2)
		for _, p := range chunk {
			baseVal, braidVal := values(p)
			delta := pctDelta(baseVal, braidVal)
			baseF := float64(baseVal)
			braidF := float64(braidVal)
			items = append(items,
				spec.ChartItem{Label: p.FixtureName + " · baseline", Value: &baseF},
				spec.ChartItem{Label: p.FixtureName + " · braid", Value: &braidF, Note: formatDelta(delta)},
			)
		}

		writeFencedYAML(b, "chart", spec.ChartBlock{
			Type:  spec.ChartTypeBar,
			Title: title,
			Unit:  "tok",
			Items: items,
		})
	}
}

func writeFencedYAML(b *strings.Builder, blockType string, v any) {
	b.WriteString("```")
	b.WriteString(blockType)
	b.WriteByte('\n')
	b.WriteString(mustMarshalYAML(v))
	b.WriteString("```\n\n")
}

func mustMarshalYAML(v any) string {
	data, err := yaml.Marshal(v)
	if err != nil {
		// Marshaling static spec structs cannot fail; panic loudly in tests if broken.
		panic(fmt.Sprintf("marshal eval report %T: %v", v, err))
	}
	return string(data)
}

// CompileReportHTML compiles generated report.md into a standalone zero-JS HTML
// report using Braid's own parser and renderer in-process.
func CompileReportHTML(ctx context.Context, reportMD []byte) ([]byte, error) {
	doc, parseErrs := parser.Parse(reportMD)
	if len(parseErrs) > 0 {
		return nil, fmt.Errorf("parse eval report markdown: %w", &parseErrs)
	}

	res, valErrs, err := render.Render(ctx, doc, nil)
	if err != nil {
		return nil, fmt.Errorf("render eval report html: %w", err)
	}
	if len(valErrs) > 0 {
		return nil, fmt.Errorf("validate eval report html: %w", &valErrs)
	}
	return res.HTML, nil
}

func collectModelOrder(report EvalReport) []string {
	var models []string
	for _, c := range report.Cells {
		if !slices.Contains(models, c.ModelLabel) {
			models = append(models, c.ModelLabel)
		}
	}
	return models
}

func completePairsForModel(pairs []PairComparison, modelLabel string) []PairComparison {
	var out []PairComparison
	for _, p := range pairs {
		if p.ModelLabel == modelLabel && p.Complete {
			out = append(out, p)
		}
	}
	return out
}

func deltaTone(deltaPct, positiveThreshold float64) spec.MetricTone {
	switch {
	case deltaPct <= positiveThreshold:
		return spec.MetricTonePositive
	case deltaPct < 0:
		return spec.MetricToneNeutral
	default:
		return spec.MetricToneWarning
	}
}

func displayEffort(e Effort) string {
	if strings.TrimSpace(string(e)) == "" {
		return "default"
	}
	return string(e)
}

func formatDelta(deltaPct float64) string {
	if deltaPct > 0 {
		return fmt.Sprintf("+%.1f%%", deltaPct)
	}
	return fmt.Sprintf("%.1f%%", deltaPct)
}

func formatDurationShort(d time.Duration) string {
	if d <= 0 {
		return "-"
	}
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1fs", d.Seconds())
}

func formatAuditPass(found, ok bool) string {
	if !found {
		return "missing"
	}
	if ok {
		return "pass"
	}
	return "FAIL"
}

func formatBytesKB(n int) string {
	if n <= 0 {
		return "-"
	}
	return fmt.Sprintf("%.1fKB", float64(n)/1024.0)
}

func formatCodeSpanList(items []string) string {
	spans := make([]string, len(items))
	for i, item := range items {
		spans[i] = mdCodeSpan(oneLine(item))
	}
	return strings.Join(spans, "; ")
}

// mdCodeSpan wraps raw text in a CommonMark inline code span so literal HTML
// tags (like <script> or <link href=...>) render visibly instead of being
// stripped by Goldmark. Triple backticks are neutralized so marshaled YAML
// never emits a closing Markdown code fence inside a callout block.
func mdCodeSpan(raw string) string {
	safe := strings.ReplaceAll(oneLine(raw), "```", "` ` `")
	if safe == "" {
		return "`(empty)`"
	}
	maxRun := 0
	curRun := 0
	for i := range len(safe) {
		if safe[i] == '`' {
			curRun++
			if curRun > maxRun {
				maxRun = curRun
			}
		} else {
			curRun = 0
		}
	}
	fence := strings.Repeat("`", maxRun+1)
	if safe[0] == '`' || safe[len(safe)-1] == '`' {
		return fence + " " + safe + " " + fence
	}
	return fence + safe + fence
}

func escapeMDTableCell(s string) string {
	return strings.ReplaceAll(oneLine(s), "|", `\|`)
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
