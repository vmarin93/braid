package skill

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

//go:embed SKILL.md
var content string

const allowedAgents = "agy, claude, codex, all"

// Agent identifies which coding-agent skill layout to install into.
type Agent string

const (
	AgentAntigravity Agent = "agy"
	AgentClaude      Agent = "claude"
	AgentCodex       Agent = "codex"
	AgentAll         Agent = "all"
)

func (a Agent) IsValid() bool {
	switch a {
	case AgentAntigravity, AgentClaude, AgentCodex, AgentAll:
		return true
	}
	return false
}

// ParseAgent validates an untrusted agent selector string at the CLI boundary.
func ParseAgent(raw string) (Agent, error) {
	norm := strings.TrimSpace(strings.ToLower(raw))
	if norm == "antigravity" {
		return AgentAntigravity, nil
	}
	a := Agent(norm)
	if !a.IsValid() {
		return "", fmt.Errorf("invalid agent %q (allowed: %s)", raw, allowedAgents)
	}
	return a, nil
}

// Scope selects workspace-local vs user-global skill installation.
type Scope string

const (
	ScopeWorkspace Scope = "workspace"
	ScopeGlobal    Scope = "global"
)

func (s Scope) IsValid() bool {
	switch s {
	case ScopeWorkspace, ScopeGlobal:
		return true
	}
	return false
}

// InstallStatus describes the outcome of writing a skill file.
type InstallStatus string

const (
	InstallCreated   InstallStatus = "created"
	InstallUpdated   InstallStatus = "updated"
	InstallUnchanged InstallStatus = "unchanged"
)

// InstallResult summarizes a single skill installation write.
type InstallResult struct {
	Path   string
	Bytes  int
	Status InstallStatus
}

// Content returns the embedded progressive-disclosure SKILL.md template.
func Content() string {
	return content
}

// TargetPaths returns the deduplicated SKILL.md destination paths for agent and scope.
// For ScopeWorkspace, baseDir is the repository root (or working directory);
// for ScopeGlobal, baseDir is the user's home directory.
func TargetPaths(agent Agent, scope Scope, baseDir string) ([]string, error) {
	if !agent.IsValid() {
		return nil, fmt.Errorf("invalid agent %q (allowed: %s)", agent, allowedAgents)
	}
	if !scope.IsValid() {
		return nil, fmt.Errorf("invalid scope %q (allowed: workspace, global)", scope)
	}
	if strings.TrimSpace(baseDir) == "" {
		return nil, errors.New("base directory is empty")
	}

	var agents []Agent
	if agent == AgentAll {
		agents = []Agent{AgentAntigravity, AgentClaude, AgentCodex}
	} else {
		agents = []Agent{agent}
	}

	seen := make(map[string]bool, len(agents))
	paths := make([]string, 0, len(agents))
	for _, a := range agents {
		p := skillPath(a, scope, baseDir)
		if !seen[p] {
			seen[p] = true
			paths = append(paths, p)
		}
	}
	return paths, nil
}

func skillPath(agent Agent, scope Scope, baseDir string) string {
	switch scope {
	case ScopeWorkspace:
		switch agent {
		case AgentClaude:
			return filepath.Join(baseDir, ".claude", "skills", "braid", "SKILL.md")
		case AgentAntigravity, AgentCodex, AgentAll:
			return filepath.Join(baseDir, ".agents", "skills", "braid", "SKILL.md")
		}
	case ScopeGlobal:
		switch agent {
		case AgentClaude:
			return filepath.Join(baseDir, ".claude", "skills", "braid", "SKILL.md")
		case AgentCodex:
			return filepath.Join(baseDir, ".agents", "skills", "braid", "SKILL.md")
		case AgentAntigravity, AgentAll:
			return filepath.Join(baseDir, ".gemini", "config", "skills", "braid", "SKILL.md")
		}
	}
	return filepath.Join(baseDir, ".agents", "skills", "braid", "SKILL.md")
}

// Install atomically writes the embedded SKILL.md to destPath, creating parent
// directories as needed. Existing regular files are overwritten idempotently;
// directories and symlinks are rejected to avoid clobbering unexpected targets.
func Install(destPath string) (InstallResult, error) {
	if strings.TrimSpace(destPath) == "" {
		return InstallResult{}, errors.New("destination path is empty")
	}
	if strings.ContainsRune(destPath, '\x00') {
		return InstallResult{}, fmt.Errorf("destination path %q contains NUL byte", destPath)
	}
	if isDirectoryPath(destPath) {
		return InstallResult{}, fmt.Errorf("destination %q is a directory, expected a file path", destPath)
	}

	status := InstallCreated
	info, err := os.Lstat(destPath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return InstallResult{}, fmt.Errorf("stat destination %q: %w", destPath, err)
		}
	} else {
		if info.Mode()&os.ModeSymlink != 0 {
			return InstallResult{}, fmt.Errorf("destination %q is a symlink; remove it first to install managed skill", destPath)
		}
		if info.IsDir() {
			return InstallResult{}, fmt.Errorf("destination %q is a directory, expected a file path", destPath)
		}
		if !info.Mode().IsRegular() {
			return InstallResult{}, fmt.Errorf("destination %q is not a regular file (mode %s)", destPath, info.Mode())
		}

		same, cmpErr := fileMatchesContent(destPath, []byte(content))
		if cmpErr != nil {
			return InstallResult{}, cmpErr
		}
		if same {
			return InstallResult{
				Path:   destPath,
				Bytes:  len(content),
				Status: InstallUnchanged,
			}, nil
		}
		status = InstallUpdated
	}

	if err := writeFileAtomic(destPath, []byte(content)); err != nil {
		return InstallResult{}, err
	}

	return InstallResult{
		Path:   destPath,
		Bytes:  len(content),
		Status: status,
	}, nil
}

func fileMatchesContent(path string, want []byte) (bool, error) {
	//nolint:gosec // G304: destPath was already checked with Lstat to be a non-symlink regular file.
	f, err := os.Open(path)
	if err != nil {
		return false, fmt.Errorf("open existing %q: %w", path, err)
	}
	defer func() { _ = f.Close() }()

	// Read at most len(want)+1 bytes so oversized existing files never cause unbounded allocation.
	got, err := io.ReadAll(io.LimitReader(f, int64(len(want))+1))
	if err != nil {
		return false, fmt.Errorf("read existing %q: %w", path, err)
	}
	return bytes.Equal(got, want), nil
}

func isDirectoryPath(path string) bool {
	if path == "." || path == ".." {
		return true
	}
	for _, suffix := range []string{"/", `\`, "/.", "/..", `\.`, `\..`} {
		if strings.HasSuffix(path, suffix) {
			return true
		}
	}
	return false
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	//nolint:gosec // G301: skill directories are intentionally readable by local agent tools.
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create skill directory %q: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, ".braid-skill-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp skill file in %q: %w", dir, err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write skill %q: %w", path, err)
	}
	//nolint:gosec // G302: SKILL.md is a readable documentation file (0644 instead of CreateTemp's 0600).
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("set permissions on skill %q: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close skill %q: %w", path, err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("rename skill %q: %w", path, err)
	}

	cleanup = false
	return nil
}
