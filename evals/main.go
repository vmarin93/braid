package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"text/template"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/vmarin93/braid/internal/resolver"
	"github.com/vmarin93/braid/internal/skill"
)

const (
	defaultEvalTimeout     = 10 * time.Minute
	defaultEvalConcurrency = 1
	maxEvalConcurrency     = 8
)

type fixtureManifest struct {
	Fixtures []FixtureSpec `yaml:"fixtures"`
}

// EvalConfig configures an A/B evaluation matrix run.
type EvalConfig struct {
	FixturesDir string
	OutDir      string
	Models      []string
	Effort      Effort
	Arms        []Arm
	FixtureIDs  []string
	Timeout     time.Duration
	Concurrency int
}

// Orchestrator executes an EvalConfig across isolated workspaces and writes
// raw streams, copied artifacts, results.json, report.md, and report.html.
type Orchestrator struct {
	// Runner is used for every arm when RunnerForArm is nil (handy for unit tests).
	Runner AgentRunner
	// RunnerForArm optionally returns an arm-specific runner (e.g. prepending a
	// freshly built braid binary to PATH on ArmBraid without altering ArmBaseline).
	RunnerForArm func(arm Arm) AgentRunner
	Stdout       io.Writer
	Now          func() time.Time
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), shutdownSignals()...)
	code := runCLI(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func runCLI(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("evals", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		fixturesDir string
		outDir      string
		modelsFlag  string
		effortFlag  string
		armsFlag    string
		fixtureFlag string
		timeout     time.Duration
		concurrency int
		braidBin    string
		agyBin      string
	)
	fs.StringVar(&fixturesDir, "fixtures-dir", "", "path to evals/fixtures directory (auto-detected from repo root if omitted)")
	fs.StringVar(&outDir, "out", "", "output directory for run artifacts (defaults to evals/runs/<timestamp>)")
	fs.StringVar(&modelsFlag, "models", "", "comma-separated agy model IDs (empty = user's default agy model)")
	fs.StringVar(&effortFlag, "effort", string(EffortHigh), "reasoning effort: none|low|medium|high|xhigh|max")
	fs.StringVar(&armsFlag, "arms", "baseline,braid", "comma-separated arms to run: baseline,braid")
	fs.StringVar(&fixtureFlag, "fixtures", "", "optional comma-separated fixture IDs or names to run")
	fs.DurationVar(&timeout, "timeout", defaultEvalTimeout, "per-cell agent timeout (e.g. 10m)")
	fs.IntVar(&concurrency, "concurrency", defaultEvalConcurrency, "number of cells to run concurrently (1 = serial)")
	fs.StringVar(&braidBin, "braid-bin", "", "optional prebuilt braid binary (defaults to building fresh ./cmd/braid into a temp dir)")
	fs.StringVar(&agyBin, "agy-bin", "", "optional agy binary path (defaults to agy on PATH)")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "evals: unexpected positional arguments: %s\n", strings.Join(fs.Args(), " "))
		return 2
	}

	effort, err := ParseEffort(effortFlag)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "evals: %v\n", err)
		return 2
	}
	arms, err := parseArmsFlag(armsFlag)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "evals: %v\n", err)
		return 2
	}
	models := parseModelsFlag(modelsFlag)
	for _, m := range models {
		if modelErr := validateModel(m); modelErr != nil {
			_, _ = fmt.Fprintf(stderr, "evals: %v\n", modelErr)
			return 2
		}
	}
	if timeout < 0 {
		_, _ = fmt.Fprintf(stderr, "evals: negative timeout %s\n", timeout)
		return 2
	}
	if concurrency < 0 || concurrency > maxEvalConcurrency {
		_, _ = fmt.Fprintf(stderr, "evals: concurrency must be between 1 and %d (got %d)\n", maxEvalConcurrency, concurrency)
		return 2
	}

	fixtureIDs := splitCSV(fixtureFlag)
	needsBraidBuild := slices.Contains(arms, ArmBraid) && strings.TrimSpace(braidBin) == ""
	needsRepoRoot := strings.TrimSpace(fixturesDir) == "" || strings.TrimSpace(outDir) == "" || needsBraidBuild

	var repoRoot string
	if needsRepoRoot {
		repoRoot, err = detectRepoRoot()
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "evals: %v\n", err)
			return 1
		}
	}
	if strings.TrimSpace(fixturesDir) == "" {
		fixturesDir = filepath.Join(repoRoot, "evals", "fixtures")
	}
	now := time.Now()
	if strings.TrimSpace(outDir) == "" {
		outDir = filepath.Join(repoRoot, "evals", "runs", now.UTC().Format("20060102-150405"))
	}

	// Validate manifest and --fixtures filter before compiling ./cmd/braid.
	allFixtures, _, err := LoadManifest(fixturesDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "evals: %v\n", err)
		return 1
	}
	selectedFixtures, err := filterFixtures(allFixtures, fixtureIDs)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "evals: %v\n", err)
		return 2
	}
	if err = validateUniqueCellDirs(models, selectedFixtures); err != nil {
		_, _ = fmt.Fprintf(stderr, "evals: %v\n", err)
		return 2
	}

	var braidBinDir string
	if slices.Contains(arms, ArmBraid) {
		var cleanup func()
		braidBinDir, cleanup, err = prepareBraidBinDir(ctx, repoRoot, braidBin)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "evals: %v\n", err)
			return 1
		}
		defer cleanup()
	}

	orch := &Orchestrator{
		RunnerForArm: func(arm Arm) AgentRunner {
			r := &AgyRunner{Binary: agyBin}
			if arm == ArmBraid && braidBinDir != "" {
				r.Env = []string{prependPathEnv(braidBinDir)}
			}
			return r
		},
		Stdout: stdout,
		Now:    func() time.Time { return now },
	}

	cfg := EvalConfig{
		FixturesDir: fixturesDir,
		OutDir:      outDir,
		Models:      models,
		Effort:      effort,
		Arms:        arms,
		FixtureIDs:  fixtureIDs,
		Timeout:     timeout,
		Concurrency: concurrency,
	}

	report, err := orch.Run(ctx, cfg)
	if err != nil {
		if len(report.Cells) > 0 {
			_ = FormatSummaryTable(stdout, report)
		}
		_, _ = fmt.Fprintf(stderr, "evals: %v\n", err)
		return 1
	}
	if err := FormatSummaryTable(stdout, report); err != nil {
		_, _ = fmt.Fprintf(stderr, "evals: format summary: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "\nArtifacts saved to %s\n", outDir)
	_, _ = fmt.Fprintf(stdout, "  JSON:   %s\n", filepath.Join(outDir, "results.json"))
	_, _ = fmt.Fprintf(stdout, "  Report: %s\n", filepath.Join(outDir, "report.html"))

	if report.Summary.FailedCells > 0 {
		return 1
	}
	return 0
}

// LoadManifest reads manifest.yaml (rejecting unknown YAML fields, duplicate
// fixture IDs, and directory paths escaping fixturesDir) and prompt.tmpl.
func LoadManifest(fixturesDir string) ([]FixtureSpec, string, error) {
	manifestPath := filepath.Join(fixturesDir, "manifest.yaml")
	//nolint:gosec // G304: manifestPath is constructed from the configured fixtures directory.
	manifestBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, "", fmt.Errorf("read manifest %q: %w", manifestPath, err)
	}

	dec := yaml.NewDecoder(bytes.NewReader(manifestBytes))
	dec.KnownFields(true)
	var m fixtureManifest
	if err = dec.Decode(&m); err != nil {
		return nil, "", fmt.Errorf("decode manifest %q: %w", manifestPath, err)
	}
	if len(m.Fixtures) == 0 {
		return nil, "", fmt.Errorf("manifest %q contains no fixtures", manifestPath)
	}

	seenIDs := make(map[string]bool, len(m.Fixtures))
	for i, f := range m.Fixtures {
		id := strings.TrimSpace(f.ID)
		dir := strings.TrimSpace(f.Dir)
		scope := strings.TrimSpace(f.Scope)
		if id == "" || dir == "" || scope == "" {
			return nil, "", fmt.Errorf("manifest %q fixture #%d missing required id, dir, or scope", manifestPath, i+1)
		}
		if seenIDs[id] {
			return nil, "", fmt.Errorf("manifest %q contains duplicate fixture id %q", manifestPath, id)
		}
		seenIDs[id] = true

		cleanDir := filepath.Clean(dir)
		if filepath.IsAbs(cleanDir) || !filepath.IsLocal(cleanDir) || cleanDir == "." {
			return nil, "", fmt.Errorf("manifest %q fixture %q dir %q must stay within fixtures directory", manifestPath, id, f.Dir)
		}

		m.Fixtures[i].ID = id
		m.Fixtures[i].Dir = cleanDir
		m.Fixtures[i].Scope = scope
		if strings.TrimSpace(f.Name) == "" {
			m.Fixtures[i].Name = id
		}
	}

	promptPath := filepath.Join(fixturesDir, "prompt.tmpl")
	//nolint:gosec // G304: promptPath is constructed from the configured fixtures directory.
	promptBytes, err := os.ReadFile(promptPath)
	if err != nil {
		return nil, "", fmt.Errorf("read prompt template %q: %w", promptPath, err)
	}
	promptTmpl := strings.TrimSpace(string(promptBytes))
	if promptTmpl == "" {
		return nil, "", fmt.Errorf("prompt template %q is empty", promptPath)
	}

	return m.Fixtures, promptTmpl, nil
}

// RenderPrompt parses and executes prompt.tmpl with fixture metadata.
func RenderPrompt(tmplText string, fixture FixtureSpec) (string, error) {
	t, err := parsePromptTemplate(tmplText)
	if err != nil {
		return "", err
	}
	return executePromptTemplate(t, fixture)
}

func parsePromptTemplate(tmplText string) (*template.Template, error) {
	t, err := template.New("prompt").Option("missingkey=error").Parse(tmplText)
	if err != nil {
		return nil, fmt.Errorf("parse prompt template: %w", err)
	}
	return t, nil
}

func executePromptTemplate(t *template.Template, fixture FixtureSpec) (string, error) {
	var buf bytes.Buffer
	if err := t.Execute(&buf, fixture); err != nil {
		return "", fmt.Errorf("execute prompt template for %q: %w", fixture.ID, err)
	}
	return strings.TrimSpace(buf.String()), nil
}

type evalJob struct {
	index      int
	model      string
	modelLabel string
	fixture    FixtureSpec
	arm        Arm
	prompt     string
}

// Run executes all configured (model, fixture, arm) cells, saves per-cell logs
// and copied artifacts, and writes results.json, report.md, and report.html.
func (o *Orchestrator) Run(ctx context.Context, cfg EvalConfig) (EvalReport, error) {
	if o == nil {
		return EvalReport{}, errors.New("orchestrator is nil")
	}
	if o.Runner == nil && o.RunnerForArm == nil {
		return EvalReport{}, errors.New("orchestrator requires Runner or RunnerForArm")
	}
	if cfg.Timeout < 0 {
		return EvalReport{}, fmt.Errorf("negative timeout %s", cfg.Timeout)
	}
	if cfg.Effort != "" && !cfg.Effort.IsValid() {
		return EvalReport{}, fmt.Errorf("invalid effort %q (allowed: %s)", cfg.Effort, allowedEfforts)
	}

	arms := cfg.Arms
	if len(arms) == 0 {
		arms = []Arm{ArmBaseline, ArmBraid}
	}
	for _, a := range arms {
		if !a.IsValid() {
			return EvalReport{}, fmt.Errorf("invalid arm %q (allowed: %s)", a, allowedArms)
		}
	}

	models := cfg.Models
	if len(models) == 0 {
		models = []string{""}
	}
	for _, m := range models {
		if err := validateModel(m); err != nil {
			return EvalReport{}, err
		}
	}

	if cfg.Concurrency < 0 {
		return EvalReport{}, fmt.Errorf("negative concurrency %d", cfg.Concurrency)
	}
	concurrency := cfg.Concurrency
	if concurrency == 0 {
		concurrency = defaultEvalConcurrency
	}
	if concurrency > maxEvalConcurrency {
		return EvalReport{}, fmt.Errorf("concurrency %d exceeds maximum %d", concurrency, maxEvalConcurrency)
	}

	allFixtures, promptTmplText, err := LoadManifest(cfg.FixturesDir)
	if err != nil {
		return EvalReport{}, err
	}
	fixtures, err := filterFixtures(allFixtures, cfg.FixtureIDs)
	if err != nil {
		return EvalReport{}, err
	}
	if err = validateUniqueCellDirs(models, fixtures); err != nil {
		return EvalReport{}, err
	}

	// Parse and render each fixture's prompt once rather than repeating per model.
	parsedPrompt, err := parsePromptTemplate(promptTmplText)
	if err != nil {
		return EvalReport{}, err
	}
	promptsByFixture := make(map[string]string, len(fixtures))
	for _, f := range fixtures {
		var prompt string
		prompt, err = executePromptTemplate(parsedPrompt, f)
		if err != nil {
			return EvalReport{}, err
		}
		promptsByFixture[f.ID] = prompt
	}

	if strings.TrimSpace(cfg.OutDir) == "" {
		return EvalReport{}, errors.New("output directory is empty")
	}
	//nolint:gosec // G301: eval run directories are local developer outputs.
	if err := os.MkdirAll(cfg.OutDir, 0o755); err != nil {
		return EvalReport{}, fmt.Errorf("create output directory %q: %w", cfg.OutDir, err)
	}

	nowFn := o.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	ts := nowFn().UTC()

	var jobs []evalJob
	for _, m := range models {
		mLabel := modelDisplayLabel(m)
		for _, f := range fixtures {
			prompt := promptsByFixture[f.ID]
			for _, arm := range arms {
				jobs = append(jobs, evalJob{
					index:      len(jobs),
					model:      m,
					modelLabel: mLabel,
					fixture:    f,
					arm:        arm,
					prompt:     prompt,
				})
			}
		}
	}

	cells := make([]CellResult, len(jobs))
	var outMu sync.Mutex
	logProgress := func(format string, args ...any) {
		if o.Stdout == nil {
			return
		}
		outMu.Lock()
		defer outMu.Unlock()
		_, _ = fmt.Fprintf(o.Stdout, format, args...)
	}

	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	dispatched := 0
dispatchLoop:
	for _, job := range jobs {
		select {
		case <-ctx.Done():
			break dispatchLoop
		case sem <- struct{}{}:
		}
		// Re-check after acquiring sem in case both select branches were ready.
		if ctx.Err() != nil {
			<-sem
			break dispatchLoop
		}
		dispatched++
		wg.Add(1)
		go func(j evalJob) {
			defer wg.Done()
			defer func() { <-sem }()

			logProgress("[%d/%d] %s / %s / %s ...\n", j.index+1, len(jobs), j.modelLabel, j.fixture.ID, j.arm)
			cell := o.runCell(ctx, cfg, j)
			cells[j.index] = cell
			logProgress(
				"[%d/%d] %s / %s / %s -> %s (%s, out=%d, zero-js=%s)\n",
				j.index+1,
				len(jobs),
				j.modelLabel,
				j.fixture.ID,
				j.arm,
				cell.Status,
				formatDurationShort(cell.Metrics.Duration),
				cell.Metrics.OutputTokens,
				formatAuditPass(cell.Audit.HTMLFound, cell.Audit.ZeroJS),
			)
		}(job)
	}
	wg.Wait()

	cells = cells[:dispatched]

	modelLabels := make([]string, len(models))
	for i, m := range models {
		modelLabels[i] = modelDisplayLabel(m)
	}

	report := EvalReport{
		RunID:     filepath.Base(cfg.OutDir),
		Timestamp: ts,
		Effort:    cfg.Effort,
		Models:    modelLabels,
		Fixtures:  fixtures,
		Cells:     cells,
		Summary:   ComputeSummary(cells),
	}

	if ctxErr := ctx.Err(); ctxErr != nil {
		// Preserve any completed/dispatched cells to disk even on SIGINT/cancel.
		if dispatched > 0 {
			if writeErr := writeReportOutputs(context.WithoutCancel(ctx), cfg.OutDir, report); writeErr != nil {
				return report, errors.Join(ctxErr, writeErr)
			}
		}
		return report, ctxErr
	}

	if err := writeReportOutputs(ctx, cfg.OutDir, report); err != nil {
		return report, err
	}
	return report, nil
}

func (o *Orchestrator) runnerFor(arm Arm) AgentRunner {
	if o.RunnerForArm != nil {
		return o.RunnerForArm(arm)
	}
	return o.Runner
}

func (o *Orchestrator) runCell(ctx context.Context, cfg EvalConfig, job evalJob) CellResult {
	cell := CellResult{
		Model:       job.model,
		ModelLabel:  job.modelLabel,
		FixtureID:   job.fixture.ID,
		FixtureName: job.fixture.Name,
		Arm:         job.arm,
		Status:      cellStatusError,
	}

	runner := o.runnerFor(job.arm)
	if runner == nil {
		cell.Error = fmt.Sprintf("no agent runner configured for arm %q", job.arm)
		return cell
	}

	safeFixture := sanitizeDirSegment(job.fixture.ID)
	cellDir := filepath.Join(cfg.OutDir, sanitizeDirSegment(job.modelLabel), safeFixture)
	//nolint:gosec // G301: local eval run directory.
	if err := os.MkdirAll(cellDir, 0o755); err != nil {
		cell.Error = fmt.Sprintf("create cell output dir: %v", err)
		return cell
	}

	workDir, err := os.MkdirTemp("", fmt.Sprintf("braid-eval-%s-%s-*", safeFixture, job.arm))
	if err != nil {
		cell.Error = fmt.Sprintf("create temp workspace: %v", err)
		return cell
	}
	defer func() { _ = os.RemoveAll(workDir) }()

	srcDir := filepath.Join(cfg.FixturesDir, job.fixture.Dir)
	if err = copyDir(srcDir, workDir); err != nil {
		cell.Error = fmt.Sprintf("copy fixture %q: %v", job.fixture.ID, err)
		return cell
	}

	if err = initTempGitRepo(ctx, workDir); err != nil {
		cell.Error = fmt.Sprintf("init temp git repo: %v", err)
		return cell
	}

	if job.arm == ArmBraid {
		var paths []string
		paths, err = skill.TargetPaths(runner.SkillAgent(), skill.ScopeWorkspace, workDir)
		if err != nil {
			cell.Error = fmt.Sprintf("resolve skill paths: %v", err)
			return cell
		}
		for _, p := range paths {
			if _, installErr := skill.Install(p); installErr != nil {
				cell.Error = fmt.Sprintf("install skill %q: %v", p, installErr)
				return cell
			}
		}
	}

	// Snapshot after .git and SKILL.md installation so only agent-created files are discovered.
	preRun, err := SnapshotFiles(workDir)
	if err != nil {
		cell.Error = fmt.Sprintf("snapshot workspace: %v", err)
		return cell
	}

	logPath := filepath.Join(cellDir, string(job.arm)+".stream.jsonl")
	//nolint:gosec // G304: logPath is inside cfg.OutDir with sanitized segments.
	logFile, err := os.Create(logPath)
	if err != nil {
		cell.Error = fmt.Sprintf("create stream log: %v", err)
		return cell
	}
	if relLog, relErr := filepath.Rel(cfg.OutDir, logPath); relErr == nil {
		cell.StreamLog = filepath.ToSlash(relLog)
	}

	metrics, runErr := runner.Run(ctx, RunRequest{
		Arm:     job.arm,
		WorkDir: workDir,
		Prompt:  job.prompt,
		Model:   job.model,
		Effort:  cfg.Effort,
		Timeout: cfg.Timeout,
		RawLog:  logFile,
	})
	closeErr := logFile.Close()

	cell.Metrics = metrics
	if job.arm == ArmBaseline && (metrics.SkillLoaded || metrics.BraidBuilds > 0) {
		cell.Contaminated = true
	}

	audit, auditErr := DiscoverAndAudit(workDir, preRun, job.arm)
	cell.Audit = audit

	var copyErrs []error
	// Copy any discovered artifacts even on partial failures to aid debugging.
	if auditErr == nil && audit.HTMLFound {
		dstHTML := filepath.Join(cellDir, string(job.arm)+".html")
		if copyErr := copyFile(filepath.Join(workDir, filepath.FromSlash(audit.HTMLPath)), dstHTML); copyErr != nil {
			copyErrs = append(copyErrs, fmt.Errorf("copy generated html: %w", copyErr))
		} else if relHTML, relErr := filepath.Rel(cfg.OutDir, dstHTML); relErr == nil {
			cell.SavedHTML = filepath.ToSlash(relHTML)
		}
	}
	if auditErr == nil && audit.MDPath != "" {
		dstMD := filepath.Join(cellDir, string(job.arm)+".md")
		if copyErr := copyFile(filepath.Join(workDir, filepath.FromSlash(audit.MDPath)), dstMD); copyErr != nil {
			copyErrs = append(copyErrs, fmt.Errorf("copy generated md: %w", copyErr))
		} else if relMD, relErr := filepath.Rel(cfg.OutDir, dstMD); relErr == nil {
			cell.SavedMD = filepath.ToSlash(relMD)
		}
	}

	var errs []error
	if runErr != nil {
		errs = append(errs, runErr)
	}
	if closeErr != nil {
		errs = append(errs, fmt.Errorf("close stream log: %w", closeErr))
	}
	if auditErr != nil {
		errs = append(errs, fmt.Errorf("audit workspace: %w", auditErr))
	}
	errs = append(errs, copyErrs...)
	if len(errs) > 0 {
		cell.Error = errors.Join(errs...).Error()
		return cell
	}

	cell.Status = cellStatusOK
	return cell
}

func writeReportOutputs(ctx context.Context, outDir string, report EvalReport) error {
	jsonBytes, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal results.json: %w", err)
	}
	jsonBytes = append(jsonBytes, '\n')
	if err = os.WriteFile(filepath.Join(outDir, "results.json"), jsonBytes, 0o600); err != nil {
		return fmt.Errorf("write results.json: %w", err)
	}

	reportMD := GenerateReportMarkdown(report)
	if err = os.WriteFile(filepath.Join(outDir, "report.md"), []byte(reportMD), 0o600); err != nil {
		return fmt.Errorf("write report.md: %w", err)
	}

	reportHTML, err := CompileReportHTML(ctx, []byte(reportMD))
	if err != nil {
		return fmt.Errorf("compile report.html: %w", err)
	}
	//nolint:gosec // G306: generated HTML report is opened in a local browser.
	if err := os.WriteFile(filepath.Join(outDir, "report.html"), reportHTML, 0o644); err != nil {
		return fmt.Errorf("write report.html: %w", err)
	}
	return nil
}

// prepareBraidBinDir returns an isolated temp directory containing only a
// `braid` executable (either freshly built from ./cmd/braid or symlinked to
// braidBin) so prepending it to PATH never shadows unrelated tools.
func prepareBraidBinDir(ctx context.Context, repoRoot, braidBin string) (string, func(), error) {
	if strings.TrimSpace(braidBin) != "" {
		absBin, err := filepath.Abs(braidBin)
		if err != nil {
			return "", nil, fmt.Errorf("resolve braid binary %q: %w", braidBin, err)
		}
		info, err := os.Stat(absBin)
		if err != nil {
			return "", nil, fmt.Errorf("stat braid binary %q: %w", absBin, err)
		}
		if !info.Mode().IsRegular() {
			return "", nil, fmt.Errorf("braid binary %q is not a regular file", absBin)
		}
		if info.Mode().Perm()&0o111 == 0 {
			return "", nil, fmt.Errorf("braid binary %q is not executable", absBin)
		}

		tmpDir, err := os.MkdirTemp("", "braid-eval-bin-*")
		if err != nil {
			return "", nil, fmt.Errorf("create temp bin dir: %w", err)
		}
		if err := os.Symlink(absBin, filepath.Join(tmpDir, "braid")); err != nil {
			_ = os.RemoveAll(tmpDir)
			return "", nil, fmt.Errorf("symlink braid binary %q: %w", absBin, err)
		}
		return tmpDir, func() { _ = os.RemoveAll(tmpDir) }, nil
	}

	tmpDir, err := os.MkdirTemp("", "braid-eval-bin-*")
	if err != nil {
		return "", nil, fmt.Errorf("create temp bin dir: %w", err)
	}
	binPath := filepath.Join(tmpDir, "braid")
	//nolint:gosec // G204: compiles the local ./cmd/braid package using fixed arguments.
	cmd := exec.CommandContext(ctx, "go", "build", "-o", binPath, "./cmd/braid")
	cmd.Dir = repoRoot
	out, err := cmd.CombinedOutput()
	if err != nil {
		_ = os.RemoveAll(tmpDir)
		return "", nil, fmt.Errorf("build fresh braid binary: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return tmpDir, func() { _ = os.RemoveAll(tmpDir) }, nil
}

func initTempGitRepo(ctx context.Context, dir string) error {
	cmd := exec.CommandContext(ctx, "git", "init", "-q")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git init in %q: %w (%s)", dir, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func copyDir(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return fmt.Errorf("stat source directory %q: %w", src, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("source path %q is not a directory", src)
	}

	return filepath.WalkDir(src, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == src {
			return nil
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			//nolint:gosec // G301: temp workspace copy of fixture directory.
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		return copyFile(path, target)
	})
}

func copyFile(src, dst string) error {
	//nolint:gosec // G301: ensure parent directory exists for copied fixture/artifact files.
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	//nolint:gosec // G304: caller provides validated fixture/workspace file paths.
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	//nolint:gosec // G304: dst is inside the temp workspace or eval output directory.
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func detectRepoRoot() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("get working directory: %w", err)
	}
	root, err := resolver.FindRoot(wd)
	if err != nil {
		return "", fmt.Errorf("find repo root from %q: %w", wd, err)
	}
	return root, nil
}

func validateUniqueCellDirs(models []string, fixtures []FixtureSpec) error {
	type dirKey struct {
		modelSeg   string
		fixtureSeg string
	}
	seen := make(map[dirKey]string, len(models)*len(fixtures))
	for _, m := range models {
		mLabel := modelDisplayLabel(m)
		mSeg := sanitizeDirSegment(mLabel)
		for _, f := range fixtures {
			fSeg := sanitizeDirSegment(f.ID)
			key := dirKey{modelSeg: mSeg, fixtureSeg: fSeg}
			desc := fmt.Sprintf("(%s, %s)", mLabel, f.ID)
			if prev, exists := seen[key]; exists {
				return fmt.Errorf("output directory collision between %s and %s (both map to %s/%s)", prev, desc, mSeg, fSeg)
			}
			seen[key] = desc
		}
	}
	return nil
}

func filterFixtures(all []FixtureSpec, want []string) ([]FixtureSpec, error) {
	if len(want) == 0 {
		return all, nil
	}
	var selected []FixtureSpec
	for _, w := range want {
		found := false
		for _, f := range all {
			if strings.EqualFold(w, f.ID) || strings.EqualFold(w, f.Name) {
				if !slices.ContainsFunc(selected, func(existing FixtureSpec) bool { return existing.ID == f.ID }) {
					selected = append(selected, f)
				}
				found = true
				break
			}
		}
		if !found {
			ids := make([]string, len(all))
			for i, f := range all {
				ids[i] = f.ID
			}
			return nil, fmt.Errorf("unknown fixture %q (available: %s)", w, strings.Join(ids, ", "))
		}
	}
	return selected, nil
}

func parseArmsFlag(raw string) ([]Arm, error) {
	parts := splitCSV(raw)
	if len(parts) == 0 {
		return nil, fmt.Errorf("arms list is empty (allowed: %s)", allowedArms)
	}
	var arms []Arm
	for _, p := range parts {
		a, err := ParseArm(p)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(arms, a) {
			arms = append(arms, a)
		}
	}
	return arms, nil
}

func parseModelsFlag(raw string) []string {
	parts := splitCSV(raw)
	if len(parts) == 0 {
		return []string{""}
	}
	var models []string
	for _, p := range parts {
		if !slices.Contains(models, p) {
			models = append(models, p)
		}
	}
	return models
}

func splitCSV(raw string) []string {
	var out []string
	for part := range strings.SplitSeq(raw, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func modelDisplayLabel(model string) string {
	if m := strings.TrimSpace(model); m != "" {
		return m
	}
	return defaultModelLabel
}

func sanitizeDirSegment(raw string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	s := strings.Trim(b.String(), ".")
	if s == "" {
		return "item"
	}
	return s
}

func prependPathEnv(dir string) string {
	cur := os.Getenv("PATH")
	if cur == "" {
		return "PATH=" + dir
	}
	return "PATH=" + dir + string(os.PathListSeparator) + cur
}
