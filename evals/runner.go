package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/vmarin93/braid/internal/skill"
)

const (
	defaultAgyBinary     = "agy"
	timeoutGracePeriod   = 15 * time.Second
	processWaitDelay     = 5 * time.Second
	maxCapturedStderr    = 16 * 1024
	maxStreamLineBytes   = 16 << 20 // 16 MiB per NDJSON line: large enough for full HTML write_file events, bounded against OOM.
	maxBuildErrorSnippet = 240
	exitCodeLinePrefix   = "Command exited with code "

	allowedArms    = "baseline, braid"
	allowedEfforts = "none, low, medium, high, xhigh, max"
)

var (
	ErrNoValidEvents = errors.New("stream contained no valid JSON events")
	ErrMissingResult = errors.New("stream ended without result event")
	ErrRunFailed     = errors.New("agent run failed")
)

// Arm selects the experimental condition for an eval run.
type Arm string

const (
	ArmBaseline Arm = "baseline"
	ArmBraid    Arm = "braid"
)

func (a Arm) IsValid() bool {
	switch a {
	case ArmBaseline, ArmBraid:
		return true
	}
	return false
}

// ParseArm validates an untrusted arm selector string at the CLI boundary.
func ParseArm(raw string) (Arm, error) {
	a := Arm(strings.TrimSpace(strings.ToLower(raw)))
	if !a.IsValid() {
		return "", fmt.Errorf("invalid arm %q (allowed: %s)", raw, allowedArms)
	}
	return a, nil
}

// Effort controls the reasoning effort level passed to the agent CLI.
type Effort string

const (
	EffortNone   Effort = "none"
	EffortLow    Effort = "low"
	EffortMedium Effort = "medium"
	EffortHigh   Effort = "high"
	EffortXHigh  Effort = "xhigh"
	EffortMax    Effort = "max"
)

func (e Effort) IsValid() bool {
	switch e {
	case EffortNone, EffortLow, EffortMedium, EffortHigh, EffortXHigh, EffortMax:
		return true
	}
	return false
}

// ParseEffort validates an untrusted reasoning effort string at the CLI boundary.
func ParseEffort(raw string) (Effort, error) {
	e := Effort(strings.TrimSpace(strings.ToLower(raw)))
	if !e.IsValid() {
		return "", fmt.Errorf("invalid effort %q (allowed: %s)", raw, allowedEfforts)
	}
	return e, nil
}

// RunRequest describes one isolated agent evaluation invocation.
type RunRequest struct {
	Arm     Arm
	WorkDir string
	Prompt  string
	Model   string
	Effort  Effort
	Timeout time.Duration
	RawLog  io.Writer
}

// RunMetrics captures verified token usage, tool counts, and braid build retries
// extracted from a headless agent run.
type RunMetrics struct {
	ConversationID  string         `json:"conversation_id"`
	Status          string         `json:"status"`
	Response        string         `json:"response,omitempty"`
	NumTurns        int            `json:"num_turns"`
	Duration        time.Duration  `json:"duration_ns"`
	InputTokens     int            `json:"input_tokens"`
	CacheReadTokens int            `json:"cache_read_tokens"`
	ThinkingTokens  int            `json:"thinking_tokens"`
	OutputTokens    int            `json:"output_tokens"`
	TotalTokens     int            `json:"total_tokens"`
	ToolCalls       int            `json:"tool_calls"`
	ToolCounts      map[string]int `json:"tool_counts,omitempty"`
	BraidBuilds     int            `json:"braid_builds"`
	BuildFailures   int            `json:"build_failures"`
	BuildRetries    int            `json:"build_retries"`
	BuildErrors     []string       `json:"build_errors,omitempty"`
	SkillLoaded     bool           `json:"skill_loaded"`
	MalformedLines  int            `json:"malformed_lines,omitempty"`
}

func (m *RunMetrics) setUsage(u usageBody) {
	m.InputTokens = u.InputTokens
	m.CacheReadTokens = u.CacheReadTokens
	m.ThinkingTokens = u.ThinkingTokens
	m.OutputTokens = u.OutputTokens
	m.TotalTokens = u.TotalTokens
}

// VisibleOutputTokens returns non-thinking output tokens (visible text + tool arguments).
// Per verified agy telemetry, OutputTokens already includes ThinkingTokens.
func (m RunMetrics) VisibleOutputTokens() int {
	if m.OutputTokens <= m.ThinkingTokens {
		return 0
	}
	return m.OutputTokens - m.ThinkingTokens
}

// EffectiveInputTokens returns total input tokens including prompt-cache hits.
func (m RunMetrics) EffectiveInputTokens() int {
	return m.InputTokens + m.CacheReadTokens
}

// AgentRunner abstracts a headless coding agent CLI so the eval orchestrator
// stays independent of any single vendor (e.g. agy today, claude later).
type AgentRunner interface {
	SkillAgent() skill.Agent
	Run(ctx context.Context, req RunRequest) (RunMetrics, error)
}

// AgyRunner executes headless print-mode runs via the local `agy` CLI.
type AgyRunner struct {
	Binary string
	Env    []string
}

func (r *AgyRunner) SkillAgent() skill.Agent {
	return skill.AgentAntigravity
}

func (r *AgyRunner) binary() string {
	if b := strings.TrimSpace(r.Binary); b != "" {
		return b
	}
	return defaultAgyBinary
}

func (r *AgyRunner) buildArgs(req RunRequest) ([]string, error) {
	if !req.Arm.IsValid() {
		return nil, fmt.Errorf("invalid arm %q (allowed: %s)", req.Arm, allowedArms)
	}
	if strings.TrimSpace(req.WorkDir) == "" {
		return nil, errors.New("work directory is empty")
	}
	if strings.TrimSpace(req.Prompt) == "" {
		return nil, errors.New("prompt is empty")
	}
	if req.Effort != "" && !req.Effort.IsValid() {
		return nil, fmt.Errorf("invalid effort %q (allowed: %s)", req.Effort, allowedEfforts)
	}
	if req.Timeout < 0 {
		return nil, fmt.Errorf("negative timeout %s", req.Timeout)
	}
	model := strings.TrimSpace(req.Model)
	if err := validateModel(model); err != nil {
		return nil, err
	}

	args := []string{
		"-p", req.Prompt,
		"--output-format", "stream-json",
		"--mode", "auto",
		"--dangerously-skip-permissions",
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	if req.Effort != "" {
		args = append(args, "--effort", string(req.Effort))
	}
	if req.Timeout > 0 {
		args = append(args, "--print-timeout", req.Timeout.String())
	}
	if req.Arm == ArmBaseline {
		args = append(args, "--disable-slash-commands")
	}
	return args, nil
}

func validateModel(model string) error {
	if model == "" {
		return nil
	}
	if strings.HasPrefix(model, "-") {
		return fmt.Errorf("invalid model %q: must not start with '-'", model)
	}
	if strings.ContainsRune(model, '\x00') || strings.IndexFunc(model, unicode.IsSpace) >= 0 {
		return fmt.Errorf("invalid model %q: must not contain whitespace or NUL bytes", model)
	}
	return nil
}

func (r *AgyRunner) Run(ctx context.Context, req RunRequest) (RunMetrics, error) {
	args, err := r.buildArgs(req)
	if err != nil {
		return RunMetrics{}, fmt.Errorf("validate run request: %w", err)
	}

	// Give agy's own --print-timeout a short grace window to emit a final result
	// event cleanly before Go's CommandContext terminates the process group.
	runCtx := ctx
	var cancel context.CancelFunc
	if req.Timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, req.Timeout+timeoutGracePeriod)
		defer cancel()
	}

	bin := r.binary()
	//nolint:gosec // G204: bin is the configured agy CLI binary, not untrusted user input.
	cmd := exec.CommandContext(runCtx, bin, args...)
	cmd.Dir = req.WorkDir
	if len(r.Env) > 0 {
		cmd.Env = append(os.Environ(), r.Env...)
	}
	cmd.WaitDelay = processWaitDelay
	configureProcessGroup(cmd)

	sw := newStreamWriter(req.RawLog, maxStreamLineBytes)
	stderr := &cappedBuffer{limit: maxCapturedStderr}
	cmd.Stdout = sw
	cmd.Stderr = stderr

	start := time.Now()
	waitErr := cmd.Run()
	metrics, parseErr := sw.finish()

	if metrics.Duration == 0 {
		metrics.Duration = time.Since(start)
	}

	var errs []error
	if waitErr != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			errs = append(errs, fmt.Errorf("run %s: %w (stderr: %s)", bin, waitErr, msg))
		} else {
			errs = append(errs, fmt.Errorf("run %s: %w", bin, waitErr))
		}
		if ctxErr := runCtx.Err(); ctxErr != nil {
			errs = append(errs, ctxErr)
		}
		// Preserve semantic agent failures (e.g. ErrRunFailed) even on non-zero exit,
		// without piling on ErrNoValidEvents/ErrMissingResult noise from hard crashes.
		if parseErr != nil && !errors.Is(parseErr, ErrMissingResult) && !errors.Is(parseErr, ErrNoValidEvents) {
			errs = append(errs, fmt.Errorf("parse %s stream: %w", bin, parseErr))
		}
	} else if parseErr != nil {
		errs = append(errs, fmt.Errorf("parse %s stream: %w", bin, parseErr))
	}
	if sw.logErr != nil {
		errs = append(errs, fmt.Errorf("write raw log: %w", sw.logErr))
	}

	if len(errs) > 0 {
		return metrics, errors.Join(errs...)
	}
	return metrics, nil
}

// ParseStreamJSON parses an NDJSON stream produced by `agy --output-format stream-json`.
// Non-JSON or oversized lines (>16 MiB) are skipped and counted in MalformedLines.
// If the stream ends without a "result" event (or omits usage), partial metrics
// aggregated from completed steps are returned alongside the error.
func ParseStreamJSON(r io.Reader) (RunMetrics, error) {
	return parseStreamJSONWithLimit(r, maxStreamLineBytes)
}

func parseStreamJSONWithLimit(r io.Reader, maxLine int) (RunMetrics, error) {
	sw := newStreamWriter(nil, maxLine)
	if _, err := io.Copy(sw, r); err != nil {
		metrics, _ := sw.finish()
		return metrics, fmt.Errorf("read stream: %w", err)
	}
	return sw.finish()
}

// streamWriter incrementally splits streamed bytes into bounded lines for streamParser
// and mirrors raw output to optional rawLog without letting log write errors stall stdout.
type streamWriter struct {
	parser   streamParser
	rawLog   io.Writer
	logErr   error
	maxLine  int
	lineBuf  []byte
	overflow bool
}

func newStreamWriter(rawLog io.Writer, maxLine int) *streamWriter {
	return &streamWriter{
		rawLog:  rawLog,
		maxLine: maxLine,
	}
}

func (w *streamWriter) Write(p []byte) (int, error) {
	if w.rawLog != nil && w.logErr == nil {
		if _, err := w.rawLog.Write(p); err != nil {
			w.logErr = err
		}
	}

	rem := p
	for len(rem) > 0 {
		nl := bytes.IndexByte(rem, '\n')
		hasNewline := nl >= 0
		var chunk []byte
		if hasNewline {
			chunk = rem[:nl]
			rem = rem[nl+1:]
		} else {
			chunk = rem
			rem = nil
		}

		if !w.overflow {
			if len(w.lineBuf)+len(chunk) > w.maxLine {
				w.overflow = true
				w.lineBuf = w.lineBuf[:0]
			} else {
				w.lineBuf = append(w.lineBuf, chunk...)
			}
		}

		if hasNewline {
			if w.overflow {
				w.parser.metrics.MalformedLines++
				w.overflow = false
			} else {
				w.parser.consumeLine(w.lineBuf)
			}
			w.lineBuf = w.lineBuf[:0]
		}
	}
	return len(p), nil
}

func (w *streamWriter) finish() (RunMetrics, error) {
	if w.overflow {
		w.parser.metrics.MalformedLines++
		w.overflow = false
	} else if len(w.lineBuf) > 0 {
		w.parser.consumeLine(w.lineBuf)
		w.lineBuf = w.lineBuf[:0]
	}
	return w.parser.finish()
}

type streamParser struct {
	metrics          RunMetrics
	fallbackUsage    usageBody
	fallbackDuration time.Duration
	validEvents      int
	hasResult        bool
	hasResultUsage   bool
	lastBuildFailed  bool
}

func (p *streamParser) consumeLine(line []byte) {
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 {
		return
	}
	var ev streamEvent
	if err := json.Unmarshal(trimmed, &ev); err != nil || ev.Event == "" {
		p.metrics.MalformedLines++
		return
	}
	p.validEvents++
	p.apply(ev)
}

func (p *streamParser) apply(ev streamEvent) {
	if ev.ConversationID != "" && p.metrics.ConversationID == "" {
		p.metrics.ConversationID = ev.ConversationID
	}

	switch ev.Event {
	case "step_update":
		if ev.StepUpdate == nil {
			return
		}
		step := ev.StepUpdate
		if step.ConversationID != "" && p.metrics.ConversationID == "" {
			p.metrics.ConversationID = step.ConversationID
		}
		// Each tool and response step emits ACTIVE and DONE updates; count DONE only.
		if step.State != "DONE" {
			return
		}
		switch step.StepType {
		case "agent_response":
			if step.Usage != nil {
				p.fallbackUsage.add(*step.Usage)
			}
			p.fallbackDuration += secondsToDuration(step.DurationSeconds)
		case "tool":
			p.recordTool(step)
		}
	case "result":
		if ev.Result == nil {
			return
		}
		res := ev.Result
		p.hasResult = true
		if res.ConversationID != "" {
			p.metrics.ConversationID = res.ConversationID
		}
		p.metrics.Status = res.Status
		p.metrics.Response = res.Response
		p.metrics.NumTurns = res.NumTurns
		p.metrics.Duration = secondsToDuration(res.DurationSeconds)
		// result.usage is already aggregated across all steps; assign rather than sum.
		if res.Usage != nil {
			p.hasResultUsage = true
			p.metrics.setUsage(*res.Usage)
		}
	}
}

func (p *streamParser) recordTool(step *stepUpdateBody) {
	toolName := step.ToolName
	if toolName == "" && step.ToolInfo != nil {
		toolName = step.ToolInfo.Name
	}
	p.metrics.ToolCalls++
	if toolName != "" {
		if p.metrics.ToolCounts == nil {
			p.metrics.ToolCounts = make(map[string]int)
		}
		p.metrics.ToolCounts[toolName]++
	}

	if step.ToolInfo == nil {
		return
	}

	if toolLoadedBraidSkill(toolName, step.ToolInfo.Parameters) {
		p.metrics.SkillLoaded = true
	}

	if toolName != "run_command" {
		return
	}
	cmdLine := paramString(step.ToolInfo.Parameters, "CommandLine", "command", "cmd")
	if !isBraidBuildOrValidate(cmdLine) {
		return
	}

	p.metrics.BraidBuilds++
	if p.lastBuildFailed {
		p.metrics.BuildRetries++
	}

	if failed, snippet := detectCommandFailure(step.ToolInfo.Output, step.ToolInfo.Error); failed {
		p.metrics.BuildFailures++
		if snippet != "" {
			p.metrics.BuildErrors = append(p.metrics.BuildErrors, snippet)
		}
		p.lastBuildFailed = true
		return
	}
	p.lastBuildFailed = false
}

func (p *streamParser) finish() (RunMetrics, error) {
	if !p.hasResultUsage {
		p.metrics.setUsage(p.fallbackUsage)
	}
	if p.metrics.Duration == 0 && p.fallbackDuration > 0 {
		p.metrics.Duration = p.fallbackDuration
	}
	if p.validEvents == 0 {
		return p.metrics, ErrNoValidEvents
	}
	if !p.hasResult {
		return p.metrics, ErrMissingResult
	}
	if p.metrics.Status != "SUCCESS" {
		return p.metrics, fmt.Errorf("%w: status %q", ErrRunFailed, p.metrics.Status)
	}
	return p.metrics, nil
}

func toolLoadedBraidSkill(toolName string, params map[string]any) bool {
	switch toolName {
	case "read_file", "view_file":
		raw := strings.TrimSpace(paramString(params, "Path", "AbsolutePath", "TargetFile", "path"))
		if raw == "" {
			return false
		}
		cleaned := filepath.Clean(strings.ReplaceAll(raw, `\`, "/"))
		return filepath.Base(cleaned) == "SKILL.md" && filepath.Base(filepath.Dir(cleaned)) == "braid"
	case "run_command":
		cmd := paramString(params, "CommandLine", "command", "cmd")
		return strings.Contains(cmd, "braid/SKILL.md") ||
			strings.Contains(cmd, `braid\SKILL.md`) ||
			hasBraidSubcommand(cmd, "skill")
	}
	return false
}

func isBraidBuildOrValidate(cmdLine string) bool {
	return hasBraidSubcommand(cmdLine, "build") || hasBraidSubcommand(cmdLine, "validate")
}

// hasBraidSubcommand checks whether any shell command segment invokes `braid <subcmd>`
// (excluding help-only invocations such as `-h`, `--help`, or `-help`), respecting
// quotes, heredoc bodies, env assignments, and leading `env` wrappers.
func hasBraidSubcommand(cmdLine, subcmd string) bool {
	for _, seg := range scanShellSegments(cmdLine) {
		idx := skipEnvPrefix(seg)
		if idx+1 < len(seg) && filepath.Base(seg[idx]) == "braid" && seg[idx+1] == subcmd {
			if isHelpInvocation(seg[idx+2:]) {
				continue
			}
			return true
		}
	}
	return false
}

func isHelpInvocation(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			return false
		}
		if arg == "-h" || arg == "--help" || arg == "-help" {
			return true
		}
	}
	return false
}

func skipEnvPrefix(seg []string) int {
	idx := 0
	for idx < len(seg) {
		if isEnvAssignment(seg[idx]) {
			idx++
			continue
		}
		if filepath.Base(seg[idx]) == "env" {
			idx++
			for idx < len(seg) && strings.HasPrefix(seg[idx], "-") {
				flag := seg[idx]
				idx++
				if flag == "--" {
					break
				}
				if (flag == "-u" || flag == "--unset" || flag == "-C" || flag == "--chdir") && idx < len(seg) {
					idx++
				}
			}
			continue
		}
		break
	}
	return idx
}

type heredocSpec struct {
	delim     string
	stripTabs bool
}

// scanShellSegments splits a shell command line into quote-aware command segments
// and skips heredoc bodies so embedded prose never mimics real command invocations.
func scanShellSegments(input string) [][]string {
	var (
		segments [][]string
		curSeg   []string
		tok      strings.Builder
		hasTok   bool
		heredocs []heredocSpec
	)

	flushTok := func() {
		if hasTok {
			curSeg = append(curSeg, tok.String())
			tok.Reset()
			hasTok = false
		}
	}
	flushSeg := func() {
		flushTok()
		if len(curSeg) > 0 {
			segments = append(segments, curSeg)
			curSeg = nil
		}
	}

	i := 0
	n := len(input)
	for i < n {
		c := input[i]
		switch {
		case c == '\n':
			flushSeg()
			i++
			for len(heredocs) > 0 && i < n {
				i = skipHeredocBody(input, i, heredocs[0])
				heredocs = heredocs[1:]
			}
		case c == ' ' || c == '\t' || c == '\r':
			flushTok()
			i++
		case c == '#' && !hasTok:
			for i < n && input[i] != '\n' {
				i++
			}
		case c == '\'' || c == '"':
			hasTok = true
			i = readQuoted(input, i, &tok)
		case c == '\\':
			hasTok = true
			if i+1 < n {
				tok.WriteByte(input[i+1])
				i += 2
			} else {
				i++
			}
		case c == ';' || c == '|' || c == '&':
			flushSeg()
			if i+1 < n && (c == '|' || c == '&') && input[i+1] == c {
				i += 2
			} else {
				i++
			}
		case c == '<' && i+1 < n && input[i+1] == '<':
			flushTok()
			if i+2 < n && input[i+2] == '<' {
				// Here-string (<<<), not a multiline heredoc.
				i += 3
				continue
			}
			i += 2
			stripTabs := false
			if i < n && input[i] == '-' {
				stripTabs = true
				i++
			}
			for i < n && (input[i] == ' ' || input[i] == '\t') {
				i++
			}
			var delim string
			delim, i = readHeredocDelim(input, i)
			if delim != "" {
				heredocs = append(heredocs, heredocSpec{delim: delim, stripTabs: stripTabs})
			}
		default:
			hasTok = true
			tok.WriteByte(c)
			i++
		}
	}
	flushSeg()
	return segments
}

func readQuoted(input string, start int, dst *strings.Builder) int {
	quote := input[start]
	i := start + 1
	for i < len(input) {
		c := input[i]
		if c == quote {
			return i + 1
		}
		if quote == '"' && c == '\\' && i+1 < len(input) {
			next := input[i+1]
			if next == '"' || next == '\\' || next == '$' || next == '`' {
				dst.WriteByte(next)
				i += 2
				continue
			}
		}
		dst.WriteByte(c)
		i++
	}
	return i
}

func readHeredocDelim(input string, start int) (string, int) {
	var b strings.Builder
	i := start
	for i < len(input) {
		c := input[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == ';' || c == '|' || c == '&' || c == '>' || c == '<' {
			break
		}
		if c == '\'' || c == '"' {
			i = readQuoted(input, i, &b)
			continue
		}
		if c == '\\' && i+1 < len(input) {
			b.WriteByte(input[i+1])
			i += 2
			continue
		}
		b.WriteByte(c)
		i++
	}
	return b.String(), i
}

func skipHeredocBody(input string, start int, spec heredocSpec) int {
	i := start
	for i < len(input) {
		end := strings.IndexByte(input[i:], '\n')
		var line string
		var next int
		if end < 0 {
			line = input[i:]
			next = len(input)
		} else {
			line = input[i : i+end]
			next = i + end + 1
		}
		line = strings.TrimSuffix(line, "\r")
		if spec.stripTabs {
			line = strings.TrimLeft(line, "\t")
		}
		if line == spec.delim {
			return next
		}
		i = next
	}
	return len(input)
}

func isEnvAssignment(token string) bool {
	name, _, ok := strings.Cut(token, "=")
	if !ok || name == "" {
		return false
	}
	for i := range len(name) {
		c := name[i]
		isLetter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
		isDigit := c >= '0' && c <= '9'
		if !isLetter && (i == 0 || !isDigit) {
			return false
		}
	}
	return true
}

func detectCommandFailure(output, toolErr string) (bool, string) {
	if msg := strings.TrimSpace(toolErr); msg != "" {
		return true, truncateSnippet(msg, maxBuildErrorSnippet)
	}
	code, ok := parseExitCode(output)
	if !ok || code == 0 {
		return false, ""
	}

	// Strip the boilerplate "Command exited with code N." prefix when stderr/stdout details follow.
	body := strings.TrimSpace(output)
	if _, rest, found := strings.Cut(body, "\n"); found {
		if detail := strings.TrimSpace(rest); detail != "" {
			body = detail
		}
	}
	return true, truncateSnippet(body, maxBuildErrorSnippet)
}

func parseExitCode(output string) (int, bool) {
	trimmed := strings.TrimSpace(output)
	rest, ok := strings.CutPrefix(trimmed, exitCodeLinePrefix)
	if !ok {
		return 0, false
	}
	numStr, _, found := strings.Cut(rest, ".")
	if !found {
		return 0, false
	}
	code, err := strconv.Atoi(strings.TrimSpace(numStr))
	if err != nil {
		return 0, false
	}
	return code, true
}

func truncateSnippet(s string, maxLen int) string {
	s = strings.Join(strings.Fields(s), " ")
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen-1]) + "…"
}

func paramString(params map[string]any, keys ...string) string {
	for _, k := range keys {
		if raw, ok := params[k]; ok {
			if s, ok := raw.(string); ok {
				return s
			}
		}
	}
	return ""
}

func secondsToDuration(sec float64) time.Duration {
	if sec <= 0 {
		return 0
	}
	return time.Duration(sec * float64(time.Second))
}

type streamEvent struct {
	Event          string          `json:"event"`
	ConversationID string          `json:"conversation_id"`
	StepUpdate     *stepUpdateBody `json:"step_update"`
	Result         *resultBody     `json:"result"`
}

type stepUpdateBody struct {
	ConversationID  string        `json:"conversation_id"`
	State           string        `json:"state"`
	StepType        string        `json:"step_type"`
	DurationSeconds float64       `json:"duration_seconds"`
	Usage           *usageBody    `json:"usage"`
	ToolName        string        `json:"tool_name"`
	ToolInfo        *toolInfoBody `json:"tool_info"`
}

type toolInfoBody struct {
	Name       string         `json:"name"`
	Parameters map[string]any `json:"parameters"`
	Output     string         `json:"output"`
	Error      string         `json:"error"`
}

type resultBody struct {
	ConversationID  string     `json:"conversation_id"`
	Status          string     `json:"status"`
	Response        string     `json:"response"`
	DurationSeconds float64    `json:"duration_seconds"`
	NumTurns        int        `json:"num_turns"`
	Usage           *usageBody `json:"usage"`
}

type usageBody struct {
	InputTokens     int `json:"input_tokens"`
	OutputTokens    int `json:"output_tokens"`
	ThinkingTokens  int `json:"thinking_tokens"`
	CacheReadTokens int `json:"cache_read_tokens"`
	TotalTokens     int `json:"total_tokens"`
}

func (u *usageBody) add(other usageBody) {
	u.InputTokens += other.InputTokens
	u.OutputTokens += other.OutputTokens
	u.ThinkingTokens += other.ThinkingTokens
	u.CacheReadTokens += other.CacheReadTokens
	u.TotalTokens += other.TotalTokens
}

// cappedBuffer stores up to limit bytes so runaway stderr never causes unbounded memory growth.
type cappedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if c.limit <= 0 {
		return len(p), nil
	}
	rem := c.limit - c.buf.Len()
	if rem > 0 {
		if len(p) > rem {
			_, _ = c.buf.Write(p[:rem])
		} else {
			_, _ = c.buf.Write(p)
		}
	}
	return len(p), nil
}

func (c *cappedBuffer) String() string {
	return c.buf.String()
}
