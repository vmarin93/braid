package main

import (
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"text/tabwriter"
	"time"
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
	ModelLabel             string  `json:"model_label"`
	FixtureID              string  `json:"fixture_id"`
	FixtureName            string  `json:"fixture_name"`
	Complete               bool    `json:"complete"`
	BaselineOutput         int     `json:"baseline_output_tokens"`
	BraidOutput            int     `json:"braid_output_tokens"`
	OutputDeltaPct         float64 `json:"output_delta_pct"`
	BaselineVisibleOutput  int     `json:"baseline_visible_output_tokens"`
	BraidVisibleOutput     int     `json:"braid_visible_output_tokens"`
	VisibleOutputDeltaPct  float64 `json:"visible_output_delta_pct"`
	BaselineTotal          int     `json:"baseline_total_tokens"`
	BraidTotal             int     `json:"braid_total_tokens"`
	TotalDeltaPct          float64 `json:"total_delta_pct"`
	BaselineCacheRead      int     `json:"baseline_cache_read_tokens"`
	BraidCacheRead         int     `json:"braid_cache_read_tokens"`
	CacheReadDeltaPct      float64 `json:"cache_read_delta_pct"`
	BaselineEffectiveInput int     `json:"baseline_effective_input_tokens"`
	BraidEffectiveInput    int     `json:"braid_effective_input_tokens"`
	EffectiveInputDeltaPct float64 `json:"effective_input_delta_pct"`
	BaselineDurationNs     int64   `json:"baseline_duration_ns"`
	BraidDurationNs        int64   `json:"braid_duration_ns"`
	DurationDeltaPct       float64 `json:"duration_delta_pct"`
	BaselineToolCalls      int     `json:"baseline_tool_calls"`
	BraidToolCalls         int     `json:"braid_tool_calls"`
}

// ReportSummary aggregates honest A/B numbers over complete baseline+braid pairs.
type ReportSummary struct {
	TotalCells                   int              `json:"total_cells"`
	FailedCells                  int              `json:"failed_cells"`
	TotalPairs                   int              `json:"total_pairs"`
	CompletePairs                int              `json:"complete_pairs"`
	BaselineOutputTokens         int              `json:"baseline_output_tokens"`
	BraidOutputTokens            int              `json:"braid_output_tokens"`
	OutputDeltaPct               float64          `json:"output_delta_pct"`
	BaselineVisibleOutput        int              `json:"baseline_visible_output_tokens"`
	BraidVisibleOutput           int              `json:"braid_visible_output_tokens"`
	VisibleOutputDeltaPct        float64          `json:"visible_output_delta_pct"`
	BaselineTotalTokens          int              `json:"baseline_total_tokens"`
	BraidTotalTokens             int              `json:"braid_total_tokens"`
	TotalDeltaPct                float64          `json:"total_delta_pct"`
	BaselineCacheReadTokens      int              `json:"baseline_cache_read_tokens"`
	BraidCacheReadTokens         int              `json:"braid_cache_read_tokens"`
	CacheReadDeltaPct            float64          `json:"cache_read_delta_pct"`
	BaselineEffectiveInputTokens int              `json:"baseline_effective_input_tokens"`
	BraidEffectiveInputTokens    int              `json:"braid_effective_input_tokens"`
	EffectiveInputDeltaPct       float64          `json:"effective_input_delta_pct"`
	BaselineDurationNs           int64            `json:"baseline_duration_ns"`
	BraidDurationNs              int64            `json:"braid_duration_ns"`
	DurationDeltaPct             float64          `json:"duration_delta_pct"`
	BaselineToolCalls            int              `json:"baseline_tool_calls"`
	BraidToolCalls               int              `json:"braid_tool_calls"`
	ToolCallsDeltaPct            float64          `json:"tool_calls_delta_pct"`
	BaselineZeroJSPass           int              `json:"baseline_zero_js_pass"`
	BaselineZeroJSTotal          int              `json:"baseline_zero_js_total"`
	BraidZeroJSPass              int              `json:"braid_zero_js_pass"`
	BraidZeroJSTotal             int              `json:"braid_zero_js_total"`
	BraidRetryBarPass            int              `json:"braid_retry_bar_pass"`
	MaxBraidRetries              int              `json:"max_braid_retries"`
	ContaminatedBaselineCount    int              `json:"contaminated_baseline_count"`
	Pairs                        []PairComparison `json:"pairs,omitempty"`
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
			pair.BaselineCacheRead = slot.baseline.Metrics.CacheReadTokens
			pair.BaselineEffectiveInput = slot.baseline.Metrics.EffectiveInputTokens()
			pair.BaselineDurationNs = int64(slot.baseline.Metrics.Duration)
			pair.BaselineToolCalls = slot.baseline.Metrics.ToolCalls
		}
		if slot.braid != nil {
			pair.BraidOutput = slot.braid.Metrics.OutputTokens
			pair.BraidVisibleOutput = slot.braid.Metrics.VisibleOutputTokens()
			pair.BraidTotal = slot.braid.Metrics.TotalTokens
			pair.BraidCacheRead = slot.braid.Metrics.CacheReadTokens
			pair.BraidEffectiveInput = slot.braid.Metrics.EffectiveInputTokens()
			pair.BraidDurationNs = int64(slot.braid.Metrics.Duration)
			pair.BraidToolCalls = slot.braid.Metrics.ToolCalls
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
			pair.CacheReadDeltaPct = pctDelta(pair.BaselineCacheRead, pair.BraidCacheRead)
			pair.EffectiveInputDeltaPct = pctDelta(pair.BaselineEffectiveInput, pair.BraidEffectiveInput)
			pair.DurationDeltaPct = pctDeltaFloat(float64(pair.BaselineDurationNs), float64(pair.BraidDurationNs))

			s.CompletePairs++
			s.BaselineOutputTokens += pair.BaselineOutput
			s.BraidOutputTokens += pair.BraidOutput
			s.BaselineVisibleOutput += pair.BaselineVisibleOutput
			s.BraidVisibleOutput += pair.BraidVisibleOutput
			s.BaselineTotalTokens += pair.BaselineTotal
			s.BraidTotalTokens += pair.BraidTotal
			s.BaselineCacheReadTokens += pair.BaselineCacheRead
			s.BraidCacheReadTokens += pair.BraidCacheRead
			s.BaselineEffectiveInputTokens += pair.BaselineEffectiveInput
			s.BraidEffectiveInputTokens += pair.BraidEffectiveInput
			s.BaselineDurationNs += pair.BaselineDurationNs
			s.BraidDurationNs += pair.BraidDurationNs
			s.BaselineToolCalls += pair.BaselineToolCalls
			s.BraidToolCalls += pair.BraidToolCalls
		}

		s.Pairs = append(s.Pairs, pair)
	}

	if s.CompletePairs > 0 {
		s.OutputDeltaPct = pctDelta(s.BaselineOutputTokens, s.BraidOutputTokens)
		s.VisibleOutputDeltaPct = pctDelta(s.BaselineVisibleOutput, s.BraidVisibleOutput)
		s.TotalDeltaPct = pctDelta(s.BaselineTotalTokens, s.BraidTotalTokens)
		s.CacheReadDeltaPct = pctDelta(s.BaselineCacheReadTokens, s.BraidCacheReadTokens)
		s.EffectiveInputDeltaPct = pctDelta(s.BaselineEffectiveInputTokens, s.BraidEffectiveInputTokens)
		s.DurationDeltaPct = pctDeltaFloat(float64(s.BaselineDurationNs), float64(s.BraidDurationNs))
		s.ToolCallsDeltaPct = pctDelta(s.BaselineToolCalls, s.BraidToolCalls)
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
		if _, err := fmt.Fprintf(w, "  Effective input: %d -> %d (%s)\n", s.BaselineEffectiveInputTokens, s.BraidEffectiveInputTokens, formatDelta(s.EffectiveInputDeltaPct)); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "  Wall-clock time: %s -> %s (%s)\n", formatDurationShort(time.Duration(s.BaselineDurationNs)), formatDurationShort(time.Duration(s.BraidDurationNs)), formatDelta(s.DurationDeltaPct)); err != nil {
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

// GenerateReportMarkdown writes a clean plain-Markdown benchmark summary for
// terminal, GitHub, and agent consumption alongside the standalone report.html dashboard.
func GenerateReportMarkdown(report EvalReport) string {
	var b strings.Builder
	s := report.Summary
	effortLabel := displayEffort(report.Effort)

	fmt.Fprintf(&b, "# Braid Local A/B Eval Report — %s\n\n", oneLine(report.RunID))
	fmt.Fprintf(&b, "Automated A/B comparison of **Baseline raw HTML** vs. **Braid** generated on `%s` (effort: `%s`, complete pairs: `%d/%d`).\n\n", report.Timestamp.UTC().Format(time.RFC3339), effortLabel, s.CompletePairs, s.TotalPairs)

	b.WriteString("## Executive Summary\n\n")
	if s.CompletePairs > 0 {
		b.WriteString("| Metric | Baseline | Braid | Delta |\n")
		b.WriteString("| :--- | ---: | ---: | ---: |\n")
		fmt.Fprintf(&b, "| Output tokens (incl. thinking) | %d | %d | %s |\n", s.BaselineOutputTokens, s.BraidOutputTokens, formatDelta(s.OutputDeltaPct))
		fmt.Fprintf(&b, "| Visible output tokens | %d | %d | %s |\n", s.BaselineVisibleOutput, s.BraidVisibleOutput, formatDelta(s.VisibleOutputDeltaPct))
		fmt.Fprintf(&b, "| Total tokens (uncached input + output) | %d | %d | %s |\n", s.BaselineTotalTokens, s.BraidTotalTokens, formatDelta(s.TotalDeltaPct))
		fmt.Fprintf(&b, "| Effective input (input + cache read) | %d | %d | %s |\n", s.BaselineEffectiveInputTokens, s.BraidEffectiveInputTokens, formatDelta(s.EffectiveInputDeltaPct))
		fmt.Fprintf(&b, "| Combined wall-clock time | %s | %s | %s |\n", formatDurationShort(time.Duration(s.BaselineDurationNs)), formatDurationShort(time.Duration(s.BraidDurationNs)), formatDelta(s.DurationDeltaPct))
		fmt.Fprintf(&b, "| Tool calls | %d | %d | %s |\n", s.BaselineToolCalls, s.BraidToolCalls, formatDelta(s.ToolCallsDeltaPct))
		fmt.Fprintf(&b, "| Zero-JS HTML pass | %d/%d | %d/%d | - |\n", s.BaselineZeroJSPass, s.BaselineZeroJSTotal, s.BraidZeroJSPass, s.BraidZeroJSTotal)
		fmt.Fprintf(&b, "| Braid <=1 build retry | - | %d/%d (max %d) | - |\n\n", s.BraidRetryBarPass, s.BraidZeroJSTotal, s.MaxBraidRetries)
	} else {
		b.WriteString("No complete, uncontaminated Baseline + Braid pairs finished in this run.\n\n")
	}

	writeAnomalyNotesMD(&b, report)

	for _, modelLabel := range collectModelOrder(report) {
		fmt.Fprintf(&b, "## Model: %s\n\n", oneLine(modelLabel))
		b.WriteString("| Fixture | Arm | Status | Output | Visible | Think | Input | Cache | Eff. In | Total | Time | Tools | Retries | Zero-JS | Offline | SVGs | Blocks | HTML | MD |\n")
		b.WriteString("| :--- | :--- | :--- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | :--- | :--- | ---: | ---: | ---: | ---: |\n")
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
				"| %s | %s | %s | %d | %d | %d | %d | %d | %d | %d | %s | %d | %d | %s | %s | %d | %d | %s | %s |\n",
				escapeMDTableCell(mdCodeSpan(c.FixtureID)),
				c.Arm,
				status,
				c.Metrics.OutputTokens,
				c.Metrics.VisibleOutputTokens(),
				c.Metrics.ThinkingTokens,
				c.Metrics.InputTokens,
				c.Metrics.CacheReadTokens,
				c.Metrics.EffectiveInputTokens(),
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

	b.WriteString("## Accounting & Methodology Notes\n\n")
	b.WriteString("- `output_tokens` includes `thinking_tokens`; `Visible = output_tokens - thinking_tokens`.\n")
	b.WriteString("- `total_tokens = uncached input_tokens + output_tokens` and is sensitive to prompt-cache TTL evictions during long single-turn writes; compare alongside `Effective Input = input_tokens + cache_read_tokens` and `Wall Time`.\n")
	b.WriteString("- Baseline passes `--disable-slash-commands` without the Braid skill; globally installed host skills (e.g. `modern-web-guidance`) may still activate on Baseline.\n")
	return b.String()
}

func writeAnomalyNotesMD(b *strings.Builder, report EvalReport) {
	alerts := buildAlerts(report)
	if len(alerts) == 0 {
		return
	}
	b.WriteString("## Diagnostics & Anomalies\n\n")
	for _, a := range alerts {
		fmt.Fprintf(b, "### %s\n\n", a.Title)
		for _, item := range a.Items {
			fmt.Fprintf(b, "- %s: %s\n", mdCodeSpan(item.Label), mdCodeSpan(item.Detail))
		}
		b.WriteByte('\n')
	}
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

// mdCodeSpan wraps raw text in a CommonMark inline code span so literal HTML
// tags (like <script> or <link href=...>) stay escaped in Markdown output.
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
