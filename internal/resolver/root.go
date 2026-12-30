package resolver

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var (
	// ErrRootNotFound indicates no .git marker was found while walking upward from startDir.
	ErrRootNotFound = errors.New("git repository root not found")
	// ErrAbsolutePath indicates a snippet path was absolute rather than relative to root.
	ErrAbsolutePath = errors.New("snippet path must be relative to repository root")
	// ErrPathEscapesRoot indicates a path points outside root or into .git metadata.
	ErrPathEscapesRoot = errors.New("path escapes repository root")
	// ErrSymlinkNotAllowed indicates a snippet path traverses or targets a symlink inside root.
	ErrSymlinkNotAllowed = errors.New("symlinks are not allowed in snippet paths")
	// ErrInvalidPath indicates an empty, malformed, or root-pointing path.
	ErrInvalidPath = errors.New("invalid path")
)

// AbsolutePathError reports an absolute snippet path along with an optional
// repository-relative path suggestion when the target lies inside root.
type AbsolutePathError struct {
	Path       string
	Suggestion string
}

func (e *AbsolutePathError) Error() string {
	if e.Suggestion != "" {
		return fmt.Sprintf("%s: %q (try %q)", ErrAbsolutePath, e.Path, e.Suggestion)
	}
	return fmt.Sprintf("%s: %q", ErrAbsolutePath, e.Path)
}

func (e *AbsolutePathError) Unwrap() error {
	return ErrAbsolutePath
}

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

	// Canonicalize symlinks first so a symlinked workspace inside an ancestor git repo
	// (such as a $HOME/.git dotfiles repo) resolves to the target repository instead of the ancestor.
	realStart, err := filepath.EvalSymlinks(absStart)
	if err != nil {
		return "", fmt.Errorf("resolve start directory symlinks %q: %w", absStart, err)
	}
	if root, found, walkErr := walkUpForGit(realStart); walkErr != nil {
		return "", walkErr
	} else if found {
		return root, nil
	}

	if realStart != absStart {
		if root, found, walkErr := walkUpForGit(absStart); walkErr != nil {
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

// SafeJoin resolves relPath inside root and guarantees the target stays strictly inside
// root (and outside .git), rejecting empty/root paths, absolute paths, ".." escapes,
// sibling-prefix tricks, non-directory traversal, and all symlinks inside root.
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
	if strings.Contains(relPath, `\`) {
		return "", fmt.Errorf("%w: %q contains backslash path separator", ErrInvalidPath, relPath)
	}
	if strings.HasSuffix(relPath, "/") {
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

	// Physical walk from realRoot: reject symlinks, non-directory traversal, and intermediate escapes.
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
		return "", fmt.Errorf("%w: %q", ErrPathEscapesRoot, relPath)
	}
	if isGitInternal(realRel) {
		return "", fmt.Errorf("%w: %q accesses .git metadata", ErrPathEscapesRoot, relPath)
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
			return &AbsolutePathError{
				Path:       absPath,
				Suggestion: filepath.ToSlash(rel),
			}
		}
	}
	return &AbsolutePathError{Path: absPath}
}

func isContainedRel(rel string) bool {
	if rel == "" || rel == "." || rel == ".." || filepath.IsAbs(rel) {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func isGitInternal(rel string) bool {
	for seg := range strings.SplitSeq(filepath.ToSlash(rel), "/") {
		if strings.EqualFold(seg, ".git") {
			return true
		}
	}
	return false
}

// walkConfinedTarget validates relPath component-by-component from canonical realRoot,
// rejecting any symlink (internal, external, or dangling), .git segment, root escape,
// or traversal through a non-directory or missing parent.
func walkConfinedTarget(realRoot, relPath string) (string, error) {
	cur := realRoot
	curIsDir := true
	missing := false

	for _, seg := range splitPathSegments(relPath) {
		if !missing && !curIsDir {
			return "", fmt.Errorf("%w: %q traverses through non-directory", ErrInvalidPath, relPath)
		}

		if seg == "." {
			continue
		}

		if seg == ".." {
			if missing {
				// In POSIX, "<nonexistent>/.." cannot legally traverse back into an existing parent.
				return "", fmt.Errorf("%w: %q traverses parent of missing path", ErrInvalidPath, relPath)
			}
			if cur == realRoot {
				return "", fmt.Errorf("%w: %q", ErrPathEscapesRoot, relPath)
			}
			cur = filepath.Dir(cur)
			curIsDir = true
			continue
		}

		if strings.EqualFold(seg, ".git") {
			return "", fmt.Errorf("%w: %q accesses .git metadata", ErrPathEscapesRoot, relPath)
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

		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("%w: %q", ErrSymlinkNotAllowed, relPath)
		}

		cur = next
		curIsDir = info.IsDir()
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
