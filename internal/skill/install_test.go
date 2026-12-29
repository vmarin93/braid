package skill_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"gopkg.in/yaml.v3"

	"github.com/vmarin93/braid/internal/parser"
	"github.com/vmarin93/braid/internal/skill"
	"github.com/vmarin93/braid/internal/spec"
)

func TestParseAgent(t *testing.T) {
	tests := []struct {
		raw     string
		want    skill.Agent
		wantErr bool
	}{
		{raw: "agy", want: skill.AgentAntigravity},
		{raw: "antigravity", want: skill.AgentAntigravity},
		{raw: "  AGY  ", want: skill.AgentAntigravity},
		{raw: "claude", want: skill.AgentClaude},
		{raw: "codex", want: skill.AgentCodex},
		{raw: "all", want: skill.AgentAll},
		{raw: "", wantErr: true},
		{raw: "cursor", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			got, err := skill.ParseAgent(tt.raw)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ParseAgent(%q) = %q, want error", tt.raw, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseAgent(%q) unexpected error: %v", tt.raw, err)
			}
			if got != tt.want {
				t.Errorf("ParseAgent(%q) = %q, want %q", tt.raw, got, tt.want)
			}
		})
	}
}

func TestTargetPaths(t *testing.T) {
	base := filepath.Join("/tmp", "repo")

	tests := []struct {
		name    string
		agent   skill.Agent
		scope   skill.Scope
		baseDir string
		want    []string
		wantErr bool
	}{
		{
			name:    "workspace agy",
			agent:   skill.AgentAntigravity,
			scope:   skill.ScopeWorkspace,
			baseDir: base,
			want:    []string{filepath.Join(base, ".agents", "skills", "braid", "SKILL.md")},
		},
		{
			name:    "workspace codex shares .agents path",
			agent:   skill.AgentCodex,
			scope:   skill.ScopeWorkspace,
			baseDir: base,
			want:    []string{filepath.Join(base, ".agents", "skills", "braid", "SKILL.md")},
		},
		{
			name:    "workspace claude",
			agent:   skill.AgentClaude,
			scope:   skill.ScopeWorkspace,
			baseDir: base,
			want:    []string{filepath.Join(base, ".claude", "skills", "braid", "SKILL.md")},
		},
		{
			name:    "workspace all deduplicates .agents",
			agent:   skill.AgentAll,
			scope:   skill.ScopeWorkspace,
			baseDir: base,
			want: []string{
				filepath.Join(base, ".agents", "skills", "braid", "SKILL.md"),
				filepath.Join(base, ".claude", "skills", "braid", "SKILL.md"),
			},
		},
		{
			name:    "global agy",
			agent:   skill.AgentAntigravity,
			scope:   skill.ScopeGlobal,
			baseDir: base,
			want:    []string{filepath.Join(base, ".gemini", "config", "skills", "braid", "SKILL.md")},
		},
		{
			name:    "global claude",
			agent:   skill.AgentClaude,
			scope:   skill.ScopeGlobal,
			baseDir: base,
			want:    []string{filepath.Join(base, ".claude", "skills", "braid", "SKILL.md")},
		},
		{
			name:    "global codex",
			agent:   skill.AgentCodex,
			scope:   skill.ScopeGlobal,
			baseDir: base,
			want:    []string{filepath.Join(base, ".agents", "skills", "braid", "SKILL.md")},
		},
		{
			name:    "global all returns all three paths",
			agent:   skill.AgentAll,
			scope:   skill.ScopeGlobal,
			baseDir: base,
			want: []string{
				filepath.Join(base, ".gemini", "config", "skills", "braid", "SKILL.md"),
				filepath.Join(base, ".claude", "skills", "braid", "SKILL.md"),
				filepath.Join(base, ".agents", "skills", "braid", "SKILL.md"),
			},
		},
		{
			name:    "invalid agent",
			agent:   skill.Agent("unknown"),
			scope:   skill.ScopeWorkspace,
			baseDir: base,
			wantErr: true,
		},
		{
			name:    "invalid scope",
			agent:   skill.AgentAntigravity,
			scope:   skill.Scope("bogus"),
			baseDir: base,
			wantErr: true,
		},
		{
			name:    "empty base dir",
			agent:   skill.AgentAntigravity,
			scope:   skill.ScopeWorkspace,
			baseDir: "   ",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := skill.TargetPaths(tt.agent, tt.scope, tt.baseDir)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("TargetPaths() = %v, want error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("TargetPaths() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("TargetPaths() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestInstallLifecycle(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, ".agents", "skills", "braid", "SKILL.md")

	// First install creates the file and parent directories.
	res, err := skill.Install(dest)
	if err != nil {
		t.Fatalf("first Install() error: %v", err)
	}
	wantCreated := skill.InstallResult{
		Path:   dest,
		Bytes:  len(skill.Content()),
		Status: skill.InstallCreated,
	}
	if diff := cmp.Diff(wantCreated, res); diff != "" {
		t.Errorf("first Install() result mismatch (-want +got):\n%s", diff)
	}

	if got := readTestFile(t, dest); got != skill.Content() {
		t.Errorf("installed file content does not match skill.Content()")
	}

	// Second identical install reports unchanged.
	res2, err := skill.Install(dest)
	if err != nil {
		t.Fatalf("second Install() error: %v", err)
	}
	if res2.Status != skill.InstallUnchanged {
		t.Errorf("second Install() status = %q, want %q", res2.Status, skill.InstallUnchanged)
	}

	// Overwriting stale content reports updated and restores canonical content.
	if writeErr := os.WriteFile(dest, []byte("outdated skill"), 0o600); writeErr != nil {
		t.Fatalf("write stale skill: %v", writeErr)
	}
	res3, err := skill.Install(dest)
	if err != nil {
		t.Fatalf("third Install() error: %v", err)
	}
	if res3.Status != skill.InstallUpdated {
		t.Errorf("third Install() status = %q, want %q", res3.Status, skill.InstallUpdated)
	}
	if got := readTestFile(t, dest); got != skill.Content() {
		t.Errorf("updated file content does not match skill.Content()")
	}
}

func TestInstallRejectsUnsafeTargets(t *testing.T) {
	dir := t.TempDir()

	// Directory target.
	dirTarget := filepath.Join(dir, "existing-dir")
	if err := os.MkdirAll(dirTarget, 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if _, err := skill.Install(dirTarget); err == nil {
		t.Errorf("Install(directory) succeeded, want error")
	}

	// Symlink target must not be clobbered or followed.
	realFile := filepath.Join(dir, "custom.md")
	if err := os.WriteFile(realFile, []byte("user custom"), 0o600); err != nil {
		t.Fatalf("write custom file: %v", err)
	}
	linkPath := filepath.Join(dir, "SKILL.md")
	if err := os.Symlink(realFile, linkPath); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if _, err := skill.Install(linkPath); err == nil {
		t.Errorf("Install(symlink) succeeded, want error")
	}
	if after := readTestFile(t, realFile); after != "user custom" {
		t.Errorf("symlink target was modified: got %q", after)
	}

	// Empty path, trailing slash, NUL byte.
	for _, bad := range []string{"", "   ", dir + "/", "bad\x00path"} {
		if _, err := skill.Install(bad); err == nil {
			t.Errorf("Install(%q) succeeded, want error", bad)
		}
	}
}

// TestEmbeddedSkillContract ensures SKILL.md stays concise, has valid Antigravity
// frontmatter, and that every example block parses cleanly against internal/parser
// so schema changes in internal/spec cannot silently drift from the skill.
func TestEmbeddedSkillContract(t *testing.T) {
	raw := skill.Content()

	// Progressive-disclosure token budget guard (~650-850 tokens).
	if words := len(strings.Fields(raw)); words > 700 {
		t.Errorf("SKILL.md word count = %d, exceeds concise budget (700 words)", words)
	}

	// Validate SKILL.md YAML frontmatter.
	fmRaw, body, ok := splitSkillFrontmatter(raw)
	if !ok {
		t.Fatalf("SKILL.md is missing leading --- YAML frontmatter")
	}
	var fm struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
	}
	dec := yaml.NewDecoder(bytes.NewReader([]byte(fmRaw)))
	dec.KnownFields(true)
	if err := dec.Decode(&fm); err != nil {
		t.Fatalf("decode SKILL.md frontmatter: %v", err)
	}
	if fm.Name != "braid" {
		t.Errorf("frontmatter name = %q, want %q", fm.Name, "braid")
	}
	if strings.TrimSpace(fm.Description) == "" {
		t.Errorf("frontmatter description is empty")
	}

	// Parse the body with Braid's real parser to guarantee every fenced block example is valid.
	doc, parseErrs := parser.Parse([]byte(body))
	if len(parseErrs) > 0 {
		t.Fatalf("SKILL.md example blocks failed parser.Parse:\n%s", parseErrs.Error())
	}

	seenBlocks := map[string]bool{}
	collectNodes := func(nodes []spec.Node) {
		for _, n := range nodes {
			seenBlocks[n.BlockType()] = true
		}
	}
	collectNodes(doc.IntroNodes)
	for _, ch := range doc.Chapters {
		collectNodes(ch.Nodes)
	}

	wantBlocks := []string{"d2", "snippet", "compare", "cards", "steps", "chart", "callout", "accordion", "schema", "transform", "scenario"}
	for _, bt := range wantBlocks {
		if !seenBlocks[bt] {
			t.Errorf("SKILL.md is missing a valid %q example block", bt)
		}
	}

	// Also verify the frontmatter YAML example block parses via parser.SplitFrontmatter.
	yamlExample, ok := extractFirstFencedBlock(body, "yaml")
	if !ok {
		t.Fatalf("SKILL.md is missing a ```yaml frontmatter example")
	}
	wrapped := "---\n" + yamlExample + "\n---\n"
	fmRes, fmErrs := parser.SplitFrontmatter([]byte(wrapped))
	if len(fmErrs) > 0 {
		errs := spec.ValidationErrors(fmErrs)
		t.Errorf("SKILL.md frontmatter example failed SplitFrontmatter:\n%s", errs.Error())
	}
	if fmRes.Frontmatter.Title == "" || len(fmRes.Frontmatter.Metrics) == 0 {
		t.Errorf("SKILL.md frontmatter example decoded empty title or metrics: %+v", fmRes.Frontmatter)
	}
}

func splitSkillFrontmatter(raw string) (string, string, bool) {
	if !strings.HasPrefix(raw, "---\n") {
		return "", "", false
	}
	rest := raw[len("---\n"):]
	fm, body, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		return "", "", false
	}
	return fm, body, true
}

func extractFirstFencedBlock(body, lang string) (string, bool) {
	marker := "```" + lang + "\n"
	_, after, ok := strings.Cut(body, marker)
	if !ok {
		return "", false
	}
	block, _, ok := strings.Cut(after, "\n```")
	if !ok {
		return "", false
	}
	return block, true
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	//nolint:gosec // G304: test helper reads files created inside t.TempDir().
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %q: %v", path, err)
	}
	return string(data)
}
