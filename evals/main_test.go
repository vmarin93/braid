package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/vmarin93/braid/internal/skill"
)

type fakeEvalRunner struct {
	mu      sync.Mutex
	calls   []fakeCallRecord
	handler func(ctx context.Context, req RunRequest) (RunMetrics, error)
}

type fakeCallRecord struct {
	Arm             Arm
	Model           string
	Effort          Effort
	Prompt          string
	HasGitDir       bool
	HasBraidSkillMD bool
}

func (f *fakeEvalRunner) SkillAgent() skill.Agent {
	return skill.AgentAntigravity
}

func (f *fakeEvalRunner) Run(ctx context.Context, req RunRequest) (RunMetrics, error) {
	_, gitErr := os.Stat(filepath.Join(req.WorkDir, ".git"))
	_, skillErr := os.Stat(filepath.Join(req.WorkDir, ".agents", "skills", "braid", "SKILL.md"))

	f.mu.Lock()
	f.calls = append(f.calls, fakeCallRecord{
		Arm:             req.Arm,
		Model:           req.Model,
		Effort:          req.Effort,
		Prompt:          req.Prompt,
		HasGitDir:       gitErr == nil,
		HasBraidSkillMD: skillErr == nil,
	})
	f.mu.Unlock()

	if req.RawLog != nil {
		_, _ = fmt.Fprintf(req.RawLog, "{\"event\":\"result\",\"arm\":%q}\n", req.Arm)
	}
	return f.handler(ctx, req)
}

func TestLoadManifestAndRenderPrompt(t *testing.T) {
	t.Parallel()

	fixtures, tmpl, err := LoadManifest("fixtures")
	if err != nil {
		t.Fatalf("LoadManifest() error: %v", err)
	}
	if len(fixtures) != 3 {
		t.Fatalf("len(fixtures) = %d, want 3", len(fixtures))
	}

	prompt, err := RenderPrompt(tmpl, fixtures[0])
	if err != nil {
		t.Fatalf("RenderPrompt() error: %v", err)
	}
	if !strings.Contains(prompt, fixtures[0].Scope) {
		t.Errorf("rendered prompt %q missing fixture scope %q", prompt, fixtures[0].Scope)
	}
	if strings.Contains(strings.ToLower(prompt), "braid") {
		t.Errorf("rendered prompt %q must remain arm-neutral (must not mention braid)", prompt)
	}
}

func TestOrchestrator_EndToEndWithFakeRunner(t *testing.T) {
	t.Parallel()

	outDir := filepath.Join(t.TempDir(), "run-001")
	fixedTime := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

	runner := &fakeEvalRunner{
		handler: func(_ context.Context, req RunRequest) (RunMetrics, error) {
			if req.Arm == ArmBaseline {
				html := `<!DOCTYPE html><html><head><style>body{}</style></head><body><h1>Baseline</h1><svg></svg></body></html>`
				if err := os.WriteFile(filepath.Join(req.WorkDir, "explainer.html"), []byte(html), 0o600); err != nil {
					return RunMetrics{}, err
				}
				return RunMetrics{
					Status:          "SUCCESS",
					Duration:        20 * time.Second,
					InputTokens:     12000,
					CacheReadTokens: 8000,
					ThinkingTokens:  1500,
					OutputTokens:    8000,
					TotalTokens:     20000,
					ToolCalls:       6,
				}, nil
			}

			// Braid arm writes .braid/explainer.md + .braid/explainer.html.
			braidDir := filepath.Join(req.WorkDir, ".braid")
			if err := os.MkdirAll(braidDir, 0o750); err != nil {
				return RunMetrics{}, err
			}
			md := "---\ntitle: Walkthrough\n---\n\n## Overview\n\nCompact source.\n"
			html := `<!DOCTYPE html><html><head><style>body{}</style></head><body><h1>Walkthrough</h1><figure class="braid-diagram"><div class="braid-diagram-canvas"><svg></svg></div><dialog class="braid-diagram-popover"><svg></svg></dialog></figure><figure class="braid-snippet"><pre>code</pre></figure></body></html>`
			if err := os.WriteFile(filepath.Join(braidDir, "explainer.md"), []byte(md), 0o600); err != nil {
				return RunMetrics{}, err
			}
			if err := os.WriteFile(filepath.Join(braidDir, "explainer.html"), []byte(html), 0o600); err != nil {
				return RunMetrics{}, err
			}
			return RunMetrics{
				Status:          "SUCCESS",
				Duration:        12 * time.Second,
				InputTokens:     10000,
				CacheReadTokens: 6000,
				ThinkingTokens:  1000,
				OutputTokens:    2000,
				TotalTokens:     12000,
				ToolCalls:       5,
				BraidBuilds:     1,
				BuildRetries:    0,
				SkillLoaded:     true,
			}, nil
		},
	}

	var stdout bytes.Buffer
	orch := &Orchestrator{
		Runner: runner,
		Stdout: &stdout,
		Now:    func() time.Time { return fixedTime },
	}

	report, err := orch.Run(t.Context(), EvalConfig{
		FixturesDir: "fixtures",
		OutDir:      outDir,
		Effort:      EffortHigh,
		FixtureIDs:  []string{"01-small-module", "02-medium-service"},
		Concurrency: 2,
	})
	if err != nil {
		t.Fatalf("Orchestrator.Run() error: %v", err)
	}

	// Verify workspace isolation: .git in every workspace, SKILL.md ONLY on braid arm.
	if len(runner.calls) != 4 {
		t.Fatalf("len(runner.calls) = %d, want 4", len(runner.calls))
	}
	for _, call := range runner.calls {
		if !call.HasGitDir {
			t.Errorf("arm=%s workspace missing .git directory", call.Arm)
		}
		wantSkill := call.Arm == ArmBraid
		if call.HasBraidSkillMD != wantSkill {
			t.Errorf("arm=%s HasBraidSkillMD = %v, want %v", call.Arm, call.HasBraidSkillMD, wantSkill)
		}
		if call.Model != "" {
			t.Errorf("arm=%s Model = %q, want empty (default model)", call.Arm, call.Model)
		}
	}

	// Verify aggregate summary math.
	wantSummary := ReportSummary{
		TotalCells:                   4,
		FailedCells:                  0,
		TotalPairs:                   2,
		CompletePairs:                2,
		BaselineOutputTokens:         16000,
		BraidOutputTokens:            4000,
		OutputDeltaPct:               -75.0,
		BaselineVisibleOutput:        13000,
		BraidVisibleOutput:           2000,
		VisibleOutputDeltaPct:        -84.6,
		BaselineTotalTokens:          40000,
		BraidTotalTokens:             24000,
		TotalDeltaPct:                -40.0,
		BaselineCacheReadTokens:      16000,
		BraidCacheReadTokens:         12000,
		CacheReadDeltaPct:            -25.0,
		BaselineEffectiveInputTokens: 40000,
		BraidEffectiveInputTokens:    32000,
		EffectiveInputDeltaPct:       -20.0,
		BaselineDurationNs:           int64(40 * time.Second),
		BraidDurationNs:              int64(24 * time.Second),
		DurationDeltaPct:             -40.0,
		BaselineToolCalls:            12,
		BraidToolCalls:               10,
		ToolCallsDeltaPct:            -16.7,
		BaselineZeroJSPass:           2,
		BaselineZeroJSTotal:          2,
		BraidZeroJSPass:              2,
		BraidZeroJSTotal:             2,
		BraidRetryBarPass:            2,
		MaxBraidRetries:              0,
	}
	gotSummary := report.Summary
	gotSummary.Pairs = nil // checked separately below
	if diff := cmp.Diff(wantSummary, gotSummary); diff != "" {
		t.Errorf("ReportSummary mismatch (-want +got):\n%s", diff)
	}

	// Verify saved files: results.json, report.md, report.html, and copied cell artifacts.
	outRoot, err := os.OpenRoot(outDir)
	if err != nil {
		t.Fatalf("open outDir root: %v", err)
	}
	defer func() { _ = outRoot.Close() }()

	for _, rel := range []string{
		"results.json",
		"report.md",
		"report.html",
		"default/01-small-module/baseline.html",
		"default/01-small-module/baseline.stream.jsonl",
		"default/01-small-module/braid.html",
		"default/01-small-module/braid.md",
		"default/01-small-module/braid.stream.jsonl",
	} {
		if _, statErr := outRoot.Stat(rel); statErr != nil {
			t.Errorf("expected output file %q missing: %v", rel, statErr)
		}
	}

	// Standalone report.html dashboard must pass zero-JS and self-contained audits,
	// render 4 inline SVG charts (output split, total, effective input, wall time),
	// and link directly to copied artifacts.
	reportHTML, err := outRoot.ReadFile("report.html")
	if err != nil {
		t.Fatalf("read report.html: %v", err)
	}
	reportAudit := AuditHTML(reportHTML)
	if !reportAudit.ZeroJS {
		t.Errorf("report.html failed ZeroJS: %v", reportAudit.JSViolations)
	}
	if !reportAudit.SelfContained {
		t.Errorf("report.html failed SelfContained: %v", reportAudit.ExternalRefs)
	}
	if reportAudit.SVGCount != 4 {
		t.Errorf("report.html SVGCount = %d, want 4", reportAudit.SVGCount)
	}
	reportHTMLStr := string(reportHTML)
	for _, wantHref := range []string{
		`href="./default/01-small-module/baseline.html"`,
		`href="./default/01-small-module/braid.html"`,
		`href="./default/01-small-module/braid.md"`,
	} {
		if !strings.Contains(reportHTMLStr, wantHref) {
			t.Errorf("report.html missing artifact link %q", wantHref)
		}
	}

	// Verify results.json round-trips cleanly.
	rawJSON, err := outRoot.ReadFile("results.json")
	if err != nil {
		t.Fatalf("read results.json: %v", err)
	}
	var decoded EvalReport
	if err := json.Unmarshal(rawJSON, &decoded); err != nil {
		t.Fatalf("unmarshal results.json: %v", err)
	}
	if len(decoded.Cells) != 4 {
		t.Errorf("decoded results.json len(Cells) = %d, want 4", len(decoded.Cells))
	}

	var tableBuf bytes.Buffer
	if err := FormatSummaryTable(&tableBuf, report); err != nil {
		t.Fatalf("FormatSummaryTable() error: %v", err)
	}
	tableOut := tableBuf.String()
	for _, want := range []string{"01-small-module", "02-medium-service", "-75.0%", "-40.0%", "Effective input:", "Wall-clock time:", "2/2 pass"} {
		if !strings.Contains(tableOut, want) {
			t.Errorf("summary table missing %q:\n%s", want, tableOut)
		}
	}
}

func TestOrchestrator_PartialFailureAndContaminationResilience(t *testing.T) {
	t.Parallel()

	outDir := filepath.Join(t.TempDir(), "run-partial")
	runner := &fakeEvalRunner{
		handler: func(_ context.Context, req RunRequest) (RunMetrics, error) {
			if req.Arm == ArmBaseline {
				// Baseline succeeds but unexpectedly touched braid -> flagged contaminated.
				html := `<!DOCTYPE html><html><head><style>body{}</style></head><body><h1>Base</h1></body></html>`
				if err := os.WriteFile(filepath.Join(req.WorkDir, "out.html"), []byte(html), 0o600); err != nil {
					return RunMetrics{}, err
				}
				return RunMetrics{
					Status:       "SUCCESS",
					OutputTokens: 5000,
					TotalTokens:  15000,
					SkillLoaded:  true,
				}, nil
			}
			// Braid cell fails with timeout; orchestrator must continue and still write report.html.
			return RunMetrics{
				Status:       "TIMEOUT",
				OutputTokens: 900,
				TotalTokens:  4000,
			}, errors.New("agent timed out")
		},
	}

	orch := &Orchestrator{Runner: runner}
	report, err := orch.Run(t.Context(), EvalConfig{
		FixturesDir: "fixtures",
		OutDir:      outDir,
		Effort:      EffortHigh,
		FixtureIDs:  []string{"01-small-module"},
	})
	if err != nil {
		t.Fatalf("Orchestrator.Run() returned fatal error on single-cell failure: %v", err)
	}

	if report.Summary.FailedCells != 1 {
		t.Errorf("FailedCells = %d, want 1", report.Summary.FailedCells)
	}
	if report.Summary.CompletePairs != 0 {
		t.Errorf("CompletePairs = %d, want 0 (incomplete pair must not skew aggregate deltas)", report.Summary.CompletePairs)
	}
	if report.Summary.ContaminatedBaselineCount != 1 {
		t.Errorf("ContaminatedBaselineCount = %d, want 1", report.Summary.ContaminatedBaselineCount)
	}

	// Report still compiles cleanly and includes callouts for both failure and contamination.
	outRoot, err := os.OpenRoot(outDir)
	if err != nil {
		t.Fatalf("open outDir root: %v", err)
	}
	defer func() { _ = outRoot.Close() }()

	reportHTML, err := outRoot.ReadFile("report.html")
	if err != nil {
		t.Fatalf("read report.html: %v", err)
	}
	audit := AuditHTML(reportHTML)
	if !audit.ZeroJS {
		t.Errorf("report.html failed ZeroJS: %v", audit.JSViolations)
	}
	reportHTMLStr := string(reportHTML)
	for _, want := range []string{"Failed or Incomplete Cells", "Baseline Contamination Detected"} {
		if !strings.Contains(reportHTMLStr, want) {
			t.Errorf("report.html missing anomaly alert %q", want)
		}
	}
}

func TestRenderReportHTML_MultiModelDashboard(t *testing.T) {
	t.Parallel()

	// 2 models x 4 fixtures -> renders 4 SVG charts per model (8 total) with zero JS.
	var cells []CellResult
	for _, model := range []string{"gemini-4-neon-high", "gemini-4-hydrogen-high"} {
		for i := 1; i <= 4; i++ {
			id := fmt.Sprintf("0%d-fix", i)
			name := fmt.Sprintf("fix%d", i)
			cells = append(cells,
				CellResult{
					Model:       model,
					ModelLabel:  model,
					FixtureID:   id,
					FixtureName: name,
					Arm:         ArmBaseline,
					Status:      cellStatusOK,
					Metrics:     RunMetrics{InputTokens: 12000, CacheReadTokens: 30000, OutputTokens: 6000, ThinkingTokens: 1200, TotalTokens: 18000, Duration: 10 * time.Second},
					Audit:       AuditResult{HTMLFound: true, ZeroJS: true, SelfContained: true, HTMLBytes: 24000},
				},
				CellResult{
					Model:       model,
					ModelLabel:  model,
					FixtureID:   id,
					FixtureName: name,
					Arm:         ArmBraid,
					Status:      cellStatusOK,
					Metrics:     RunMetrics{InputTokens: 9000, CacheReadTokens: 18000, OutputTokens: 2000, ThinkingTokens: 800, TotalTokens: 11000, Duration: 6 * time.Second},
					Audit:       AuditResult{HTMLFound: true, ZeroJS: true, SelfContained: true, HTMLBytes: 42000, MDBytes: 3500},
				},
			)
		}
	}

	report := EvalReport{
		RunID:     "multi-model-test",
		Timestamp: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC),
		Effort:    EffortHigh,
		Models:    []string{"gemini-4-neon-high", "gemini-4-hydrogen-high"},
		Cells:     cells,
		Summary:   ComputeSummary(cells),
	}

	md := GenerateReportMarkdown(report)
	for _, want := range []string{"Effective input", "gemini-4-neon-high", "gemini-4-hydrogen-high", "Accounting & Methodology Notes"} {
		if !strings.Contains(md, want) {
			t.Errorf("GenerateReportMarkdown() missing %q", want)
		}
	}

	htmlBytes, err := RenderReportHTML(report)
	if err != nil {
		t.Fatalf("RenderReportHTML() error: %v", err)
	}

	audit := AuditHTML(htmlBytes)
	if !audit.ZeroJS || !audit.SelfContained {
		t.Errorf("rendered multi-model report failed audit: zeroJS=%v selfContained=%v (js=%v ext=%v)", audit.ZeroJS, audit.SelfContained, audit.JSViolations, audit.ExternalRefs)
	}
	// 2 models * 4 charts (output split, total, effective input, wall time) = 8 SVGs.
	if audit.SVGCount != 8 {
		t.Errorf("rendered multi-model report SVGCount = %d, want 8", audit.SVGCount)
	}
}

func TestRenderReportHTML_PreservesEscapedAuditDiagnostics(t *testing.T) {
	t.Parallel()

	cells := []CellResult{
		{
			ModelLabel:  "default",
			FixtureID:   "01-small-module",
			FixtureName: "ratelimit",
			Arm:         ArmBaseline,
			Status:      cellStatusOK,
			Metrics:     RunMetrics{OutputTokens: 5000, TotalTokens: 12000},
			Audit: AuditResult{
				HTMLFound:     true,
				ZeroJS:        false,
				JSViolations:  []string{"<script> element", "inline event handler onclick on <button>"},
				SelfContained: false,
				ExternalRefs:  []string{`<link href="https://fonts.googleapis.com/css2">`, `<img src="diagram.png">`},
			},
		},
		{
			ModelLabel:  "default",
			FixtureID:   "01-small-module",
			FixtureName: "ratelimit",
			Arm:         ArmBraid,
			Status:      cellStatusError,
			Error:       "parse failed near ```fence``` and <raw> tag",
		},
	}

	report := EvalReport{
		RunID:     "callout-escape-test",
		Timestamp: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC),
		Effort:    EffortHigh,
		Models:    []string{"default"},
		Cells:     cells,
		Summary:   ComputeSummary(cells),
	}

	htmlBytes, err := RenderReportHTML(report)
	if err != nil {
		t.Fatalf("RenderReportHTML() error: %v", err)
	}
	audit := AuditHTML(htmlBytes)
	if !audit.ZeroJS || !audit.SelfContained {
		t.Errorf("report with escaped diagnostics failed audit: zeroJS=%v selfContained=%v", audit.ZeroJS, audit.SelfContained)
	}

	htmlStr := string(htmlBytes)
	for _, want := range []string{
		"&lt;script&gt; element",
		"onclick on &lt;button&gt;",
		"&lt;link href=",
		"&lt;img src=",
		"&lt;raw&gt; tag",
	} {
		if !strings.Contains(htmlStr, want) {
			t.Errorf("rendered report.html missing escaped diagnostic %q", want)
		}
	}
}

func TestComputeSummary_ExcludesContaminatedBaseline(t *testing.T) {
	t.Parallel()

	cells := []CellResult{
		{
			ModelLabel:   "default",
			FixtureID:    "01-small-module",
			FixtureName:  "ratelimit",
			Arm:          ArmBaseline,
			Status:       cellStatusOK,
			Contaminated: true,
			Metrics:      RunMetrics{OutputTokens: 2000, TotalTokens: 10000},
			Audit:        AuditResult{HTMLFound: true, ZeroJS: true, SelfContained: true},
		},
		{
			ModelLabel:  "default",
			FixtureID:   "01-small-module",
			FixtureName: "ratelimit",
			Arm:         ArmBraid,
			Status:      cellStatusOK,
			Metrics:     RunMetrics{OutputTokens: 1800, TotalTokens: 9000},
			Audit:       AuditResult{HTMLFound: true, ZeroJS: true, SelfContained: true},
		},
	}

	got := ComputeSummary(cells)
	if got.CompletePairs != 0 {
		t.Errorf("CompletePairs = %d, want 0 (contaminated baseline must be excluded)", got.CompletePairs)
	}
	if got.BaselineOutputTokens != 0 || got.BraidOutputTokens != 0 {
		t.Errorf("contaminated pair polluted aggregate output tokens: base=%d braid=%d", got.BaselineOutputTokens, got.BraidOutputTokens)
	}
	if got.ContaminatedBaselineCount != 1 {
		t.Errorf("ContaminatedBaselineCount = %d, want 1", got.ContaminatedBaselineCount)
	}
}

func TestOrchestrator_ContextCancelStopsQueuedCells(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	outDir := filepath.Join(t.TempDir(), "run-canceled")
	runner := &fakeEvalRunner{
		handler: func(_ context.Context, req RunRequest) (RunMetrics, error) {
			html := `<!DOCTYPE html><html><head><style>body{}</style></head><body><h1>First</h1></body></html>`
			if err := os.WriteFile(filepath.Join(req.WorkDir, "out.html"), []byte(html), 0o600); err != nil {
				return RunMetrics{}, err
			}
			// Cancel after the first cell finishes so remaining cells must not be dispatched.
			cancel()
			return RunMetrics{Status: "SUCCESS", OutputTokens: 1000, TotalTokens: 5000}, nil
		},
	}

	orch := &Orchestrator{Runner: runner}
	report, err := orch.Run(ctx, EvalConfig{
		FixturesDir: "fixtures",
		OutDir:      outDir,
		Effort:      EffortHigh,
		Concurrency: 1,
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Orchestrator.Run() err = %v, want context.Canceled", err)
	}
	if len(runner.calls) != 1 {
		t.Errorf("len(runner.calls) = %d, want 1 (queued cells should not launch after cancel)", len(runner.calls))
	}
	if len(report.Cells) != 1 {
		t.Errorf("len(report.Cells) = %d, want 1", len(report.Cells))
	}

	// Partial results and report.html must still be written cleanly.
	outRoot, openErr := os.OpenRoot(outDir)
	if openErr != nil {
		t.Fatalf("open outDir: %v", openErr)
	}
	defer func() { _ = outRoot.Close() }()
	for _, rel := range []string{"results.json", "report.md", "report.html"} {
		if _, statErr := outRoot.Stat(rel); statErr != nil {
			t.Errorf("expected partial artifact %q missing after cancel: %v", rel, statErr)
		}
	}
}

func TestPrepareBraidBinDir_ValidationAndSymlink(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()

	if _, _, err := prepareBraidBinDir(t.Context(), "", filepath.Join(tmp, "missing")); err == nil {
		t.Errorf("expected error for nonexistent --braid-bin")
	}
	if _, _, err := prepareBraidBinDir(t.Context(), "", tmp); err == nil {
		t.Errorf("expected error when --braid-bin is a directory")
	}

	nonExec := filepath.Join(tmp, "not-exec")
	if err := os.WriteFile(nonExec, []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatalf("write non-exec: %v", err)
	}
	if _, _, err := prepareBraidBinDir(t.Context(), "", nonExec); err == nil {
		t.Errorf("expected error for non-executable --braid-bin")
	}

	customBin := filepath.Join(tmp, "braid-v2")
	//nolint:gosec // G306: test executable file needs 0700.
	if err := os.WriteFile(customBin, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatalf("write custom binary: %v", err)
	}
	binDir, cleanup, err := prepareBraidBinDir(t.Context(), "", customBin)
	if err != nil {
		t.Fatalf("prepareBraidBinDir() unexpected error: %v", err)
	}
	defer cleanup()

	linkTarget, err := os.Readlink(filepath.Join(binDir, "braid"))
	if err != nil {
		t.Fatalf("readlink braid symlink: %v", err)
	}
	if linkTarget != customBin {
		t.Errorf("braid symlink target = %q, want %q", linkTarget, customBin)
	}
}

func TestLoadManifest_ValidationErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		manifest string
		wantErr  string
	}{
		{
			name: "duplicate fixture id",
			manifest: `fixtures:
  - id: dup
    dir: a
    scope: scope a
  - id: dup
    dir: b
    scope: scope b
`,
			wantErr: "duplicate fixture id",
		},
		{
			name: "escaping fixture dir",
			manifest: `fixtures:
  - id: escape
    dir: ../outside
    scope: scope
`,
			wantErr: "must stay within fixtures directory",
		},
		{
			name: "unknown yaml field",
			manifest: `fixtures:
  - id: bad
    dir: a
    scope: scope
    bogus: true
`,
			wantErr: "not found",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "manifest.yaml"), []byte(tc.manifest), 0o600); err != nil {
				t.Fatalf("write manifest: %v", err)
			}
			if err := os.WriteFile(filepath.Join(dir, "prompt.tmpl"), []byte("Explain {{.Scope}}"), 0o600); err != nil {
				t.Fatalf("write prompt: %v", err)
			}
			_, _, err := LoadManifest(dir)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("LoadManifest() err = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

func TestRunCLI_FlagValidationAndCollisions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		args     []string
		wantCode int
	}{
		{name: "invalid effort", args: []string{"--effort", "ultra"}, wantCode: 2},
		{name: "negative concurrency", args: []string{"--concurrency", "-1"}, wantCode: 2},
		{name: "invalid model starting with dash", args: []string{"--models", "-bad"}, wantCode: 2},
		{name: "unknown fixture", args: []string{"--fixtures-dir", "fixtures", "--out", filepath.Join(t.TempDir(), "out"), "--fixtures", "does-not-exist"}, wantCode: 2},
		{name: "sanitized model dir collision", args: []string{"--fixtures-dir", "fixtures", "--out", filepath.Join(t.TempDir(), "out"), "--models", "org/model,org_model"}, wantCode: 2},
		{name: "missing braid-bin", args: []string{"--fixtures-dir", "fixtures", "--out", filepath.Join(t.TempDir(), "out"), "--braid-bin", filepath.Join(t.TempDir(), "nope")}, wantCode: 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			got := runCLI(t.Context(), tc.args, &stdout, &stderr)
			if got != tc.wantCode {
				t.Errorf("runCLI(%v) = %d, want %d (stderr: %s)", tc.args, got, tc.wantCode, stderr.String())
			}
		})
	}
}

func TestFormatBlockTags_IncludesAllBlockTypes(t *testing.T) {
	t.Parallel()

	counts := BraidBlockCounts{
		Diagrams:   1,
		Snippets:   2,
		Compares:   1,
		Cards:      1,
		Steps:      1,
		Charts:     1,
		Callouts:   1,
		Accordions: 1,
		Schemas:    2,
		Transforms: 1,
		Scenarios:  3,
	}
	want := []string{
		"1 d2",
		"2 snippet",
		"1 compare",
		"1 cards",
		"1 steps",
		"1 chart",
		"1 callout",
		"1 accordion",
		"2 schema",
		"1 transform",
		"3 scenario",
	}
	if diff := cmp.Diff(want, formatBlockTags(counts)); diff != "" {
		t.Errorf("formatBlockTags() mismatch (-want +got):\n%s", diff)
	}
}
