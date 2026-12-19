package resolver

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const maxSymlinkHops = 40

var (
	// ErrRootNotFound indicates no .git marker was found while walking upward from startDir.
	ErrRootNotFound = errors.New("git repository root not found")
	// ErrAbsolutePath indicates a snippet path was absolute rather than relative to root.
	ErrAbsolutePath = errors.New("snippet path must be relative to repository root")
	// ErrPathEscapesRoot indicates a path (lexically or via symlinks) points outside root or into .git.
	ErrPathEscapesRoot = errors.New("path escapes repository root")
	// ErrInvalidPath indicates an empty, malformed, or root-pointing path.
	ErrInvalidPath = errors.New("invalid path")
)

// FindRoot walks upward from startDir looking for a .git marker (directory or file,
// covering both standard clones and git worktrees/submodules).
func FindRoot(startDir string) (string, error) {
	if strings.ContainsRune(startDir, '\x00') {
		return "", fmt.Errorf("%w: start directory contains NUL byte", ErrInvalidPath)
	}
	if strings.TrimSpace(startDir) == "" {
		return "", fmt.Errorf("%w: start directory is empty", ErrInvalidPath)
	}

	absStart, err := filepath.Abs(startDir)
	if err != nil {
		return "", fmt.Errorf("resolve start directory %q: %w", startDir, err)
	}

	info, err := os.Stat(absStart)
	if err != nil {
		return "", fmt.Errorf("stat start directory %q: %w", absStart, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%w: start path %q is not a directory", ErrInvalidPath, absStart)
	}

	if root, found, walkErr := walkUpForGit(absStart); walkErr != nil {
		return "", walkErr
	} else if found {
		return root, nil
	}

	// If startDir was a symlink pointing into a git repository, retry from its physical location.
	realStart, err := filepath.EvalSymlinks(absStart)
	if err != nil {
		return "", fmt.Errorf("resolve start directory symlinks %q: %w", absStart, err)
	}
	if realStart != absStart {
		if root, found, walkErr := walkUpForGit(realStart); walkErr != nil {
			return "", walkErr
		} else if found {
			return root, nil
		}
	}

	return "", fmt.Errorf("%w above %q: run inside a git repository or pass --root", ErrRootNotFound, absStart)
}

func walkUpForGit(start string) (string, bool, error) {
	dir := start
	for {
		marker := filepath.Join(dir, ".git")
		_, statErr := os.Stat(marker)
		if statErr == nil {
			return dir, true, nil
		}
		if !errors.Is(statErr, os.ErrNotExist) {
			return "", false, fmt.Errorf("stat git marker %q: %w", marker, statErr)
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false, nil
		}
		dir = parent
	}
}

// SafeJoin resolves relPath inside root and guarantees the physical target stays strictly
// inside root (and outside .git), rejecting empty/root paths, all absolute paths, ".."
// escapes, sibling-prefix tricks, and symlink escapes.
func SafeJoin(root, relPath string) (string, error) {
	realRoot, absRoot, err := resolveRoot(root)
	if err != nil {
		return "", err
	}
	return safeJoinResolved(realRoot, absRoot, relPath)
}

func safeJoinResolved(realRoot, absRoot, relPath string) (string, error) {
	if strings.ContainsRune(relPath, '\x00') {
		return "", fmt.Errorf("%w: %q contains NUL byte", ErrInvalidPath, relPath)
	}
	if strings.TrimSpace(relPath) == "" {
		return "", fmt.Errorf("%w: snippet path is empty", ErrInvalidPath)
	}
	if isAbsoluteOrRooted(relPath) {
		return "", absolutePathError(relPath, absRoot, realRoot)
	}
	if strings.HasSuffix(relPath, "/") || strings.HasSuffix(relPath, "\\") {
		return "", fmt.Errorf("%w: %q has trailing separator, expected a file", ErrInvalidPath, relPath)
	}

	// Lexical containment check via filepath.Rel (immune to sibling-prefix bugs like /app vs /app-secrets).
	joined := filepath.Join(realRoot, relPath)
	lexRel, err := filepath.Rel(realRoot, joined)
	if err != nil {
		return "", fmt.Errorf("compute relative path for %q: %w", relPath, err)
	}
	if lexRel == "." {
		return "", fmt.Errorf("%w: %q points to repository root, expected a file", ErrInvalidPath, relPath)
	}
	if !isContainedRel(lexRel) {
		return "", fmt.Errorf("%w: %q", ErrPathEscapesRoot, relPath)
	}
	if isGitInternal(lexRel) {
		return "", fmt.Errorf("%w: %q accesses .git metadata", ErrPathEscapesRoot, relPath)
	}

	// Physical containment check: walk components left-to-right from realRoot so every symlink
	// (including chains and dangling symlinks) is expanded before any subsequent ".." or segment.
	realTarget, err := walkConfinedTarget(realRoot, relPath)
	if err != nil {
		return "", err
	}

	realRel, err := filepath.Rel(realRoot, realTarget)
	if err != nil {
		return "", fmt.Errorf("compute resolved relative path for %q: %w", relPath, err)
	}
	if realRel == "." {
		return "", fmt.Errorf("%w: %q resolves to repository root, expected a file", ErrInvalidPath, relPath)
	}
	if !isContainedRel(realRel) {
		return "", fmt.Errorf("%w: %q resolves outside root via symlink", ErrPathEscapesRoot, relPath)
	}
	if isGitInternal(realRel) {
		return "", fmt.Errorf("%w: %q resolves into .git metadata", ErrPathEscapesRoot, relPath)
	}

	return realTarget, nil
}

func resolveRoot(root string) (realRoot, absRoot string, err error) {
	if strings.ContainsRune(root, '\x00') {
		return "", "", fmt.Errorf("%w: root directory contains NUL byte", ErrInvalidPath)
	}
	if strings.TrimSpace(root) == "" {
		return "", "", fmt.Errorf("%w: root directory is empty", ErrInvalidPath)
	}

	absRoot, err = filepath.Abs(root)
	if err != nil {
		return "", "", fmt.Errorf("resolve root %q: %w", root, err)
	}

	info, err := os.Stat(absRoot)
	if err != nil {
		return "", "", fmt.Errorf("stat root %q: %w", absRoot, err)
	}
	if !info.IsDir() {
		return "", "", fmt.Errorf("%w: root %q is not a directory", ErrInvalidPath, absRoot)
	}

	realRoot, err = filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", "", fmt.Errorf("resolve root symlinks %q: %w", absRoot, err)
	}

	return realRoot, absRoot, nil
}

func isAbsoluteOrRooted(p string) bool {
	if filepath.IsAbs(p) || filepath.VolumeName(p) != "" {
		return true
	}
	return strings.HasPrefix(p, "/") || strings.HasPrefix(p, "\\")
}

func absolutePathError(absPath, absRoot, realRoot string) error {
	cleaned := filepath.Clean(absPath)
	for _, base := range []string{absRoot, realRoot} {
		if base == "" {
			continue
		}
		rel, err := filepath.Rel(base, cleaned)
		if err == nil && isContainedRel(rel) && !isGitInternal(rel) {
			return fmt.Errorf("%w: %q (try %q)", ErrAbsolutePath, absPath, filepath.ToSlash(rel))
		}
	}
	return fmt.Errorf("%w: %q", ErrAbsolutePath, absPath)
}

func isContainedRel(rel string) bool {
	if rel == "" || rel == "." || rel == ".." || filepath.IsAbs(rel) {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func isGitInternal(rel string) bool {
	slash := filepath.ToSlash(rel)
	return slash == ".git" || strings.HasPrefix(slash, ".git/")
}

// walkConfinedTarget resolves relPath component-by-component starting from canonical realRoot.
// Walking forward (instead of peeling from the right) prevents dangling-symlink ".." tricks,
// unexpanded parent directory depth errors, and parked-tail symlink skips.
func walkConfinedTarget(realRoot, relPath string) (string, error) {
	cur := realRoot
	queue := splitPathSegments(relPath)
	missing := false
	hops := 0

	for len(queue) > 0 {
		seg := queue[0]
		queue = queue[1:]

		if seg == "" || seg == "." {
			continue
		}

		if seg == ".." {
			if missing {
				// In POSIX, "<nonexistent>/.." cannot legally traverse back into an existing parent.
				// If we already stepped outside realRoot before hitting the missing component, report escape.
				if rel, err := filepath.Rel(realRoot, cur); err != nil || !isContainedRel(rel) {
					return "", fmt.Errorf("%w: %q resolves outside root via symlink", ErrPathEscapesRoot, relPath)
				}
				return "", fmt.Errorf("%w: %q traverses parent of missing path", ErrInvalidPath, relPath)
			}
			cur = filepath.Dir(cur)
			continue
		}

		next := filepath.Join(cur, seg)
		if missing {
			cur = next
			continue
		}

		info, err := os.Lstat(next)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				missing = true
				cur = next
				continue
			}
			return "", fmt.Errorf("stat path component for %q: %w", relPath, err)
		}

		if info.Mode()&os.ModeSymlink == 0 {
			cur = next
			continue
		}

		hops++
		if hops > maxSymlinkHops {
			return "", fmt.Errorf("%w: too many symlink hops resolving %q", ErrInvalidPath, relPath)
		}

		linkTarget, err := os.Readlink(next)
		if err != nil {
			return "", fmt.Errorf("read symlink for %q: %w", relPath, err)
		}

		targetSegs := splitPathSegments(linkTarget)
		if filepath.IsAbs(linkTarget) {
			cur = pathRootPrefix(linkTarget)
		}
		queue = append(targetSegs, queue...)
	}

	return cur, nil
}

func splitPathSegments(p string) []string {
	slash := filepath.ToSlash(p)
	if vol := filepath.VolumeName(p); vol != "" {
		slash = strings.TrimPrefix(slash, filepath.ToSlash(vol))
	}
	parts := strings.Split(slash, "/")
	segs := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			segs = append(segs, part)
		}
	}
	return segs
}

func pathRootPrefix(absPath string) string {
	vol := filepath.VolumeName(absPath)
	return vol + string(filepath.Separator)
}
