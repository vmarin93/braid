package fsutil

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// IsDirectoryPath reports whether path syntactically names a directory target
// (".", "..", or ending in a slash/dot/dotdot segment).
func IsDirectoryPath(path string) bool {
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

// WriteFileAtomic writes data to a temporary file in path's parent directory
// (creating parent directories if needed), sets mode 0644, and atomically renames
// it over path.
func WriteFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	//nolint:gosec // G301: output and skill directories mirror 0644 readable artifacts (masked by process umask).
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create directory %q: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, ".braid-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file in %q: %w", dir, err)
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
		return fmt.Errorf("write %q: %w", path, err)
	}
	// Make output artifacts readable by local browsers, static servers, and agent tools
	// (0644 instead of CreateTemp's 0600).
	//nolint:gosec // G302: compiled HTML walkthroughs and SKILL.md are intentionally world-readable.
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("set permissions on %q: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close %q: %w", path, err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("rename %q: %w", path, err)
	}

	cleanup = false
	return nil
}
