package resolver_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/vmarin93/braid/internal/resolver"
)

func TestFindRoot(t *testing.T) {
	t.Parallel()

	t.Run("finds git directory at startDir", func(t *testing.T) {
		t.Parallel()
		repo := t.TempDir()
		mkdirAll(t, filepath.Join(repo, ".git"))

		got, err := resolver.FindRoot(repo)
		if err != nil {
			t.Fatalf("FindRoot(%q) unexpected error: %v", repo, err)
		}
		if diff := cmp.Diff(repo, got); diff != "" {
			t.Errorf("FindRoot mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("walks upward from nested subdirectory", func(t *testing.T) {
		t.Parallel()
		repo := t.TempDir()
		mkdirAll(t, filepath.Join(repo, ".git"))
		nested := filepath.Join(repo, "services", "billing", "internal")
		mkdirAll(t, nested)

		got, err := resolver.FindRoot(nested)
		if err != nil {
			t.Fatalf("FindRoot(%q) unexpected error: %v", nested, err)
		}
		if diff := cmp.Diff(repo, got); diff != "" {
			t.Errorf("FindRoot mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("resolves symlinked startDir pointing into a git repository", func(t *testing.T) {
		t.Parallel()
		base := t.TempDir()
		realBase, err := filepath.EvalSymlinks(base)
		if err != nil {
			t.Fatalf("EvalSymlinks(%q): %v", base, err)
		}
		repo := filepath.Join(realBase, "repo")
		nested := filepath.Join(repo, "pkg", "sub")
		mkdirAll(t, filepath.Join(repo, ".git"))
		mkdirAll(t, nested)

		linkDir := filepath.Join(base, "shortcut-to-sub")
		symlink(t, nested, linkDir)

		got, err := resolver.FindRoot(linkDir)
		if err != nil {
			t.Fatalf("FindRoot(%q) unexpected error: %v", linkDir, err)
		}
		if diff := cmp.Diff(repo, got); diff != "" {
			t.Errorf("FindRoot mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("recognizes git file for worktrees and submodules", func(t *testing.T) {
		t.Parallel()
		repo := t.TempDir()
		writeFile(t, filepath.Join(repo, ".git"), "gitdir: /some/other/path\n")
		nested := filepath.Join(repo, "pkg", "api")
		mkdirAll(t, nested)

		got, err := resolver.FindRoot(nested)
		if err != nil {
			t.Fatalf("FindRoot(%q) unexpected error: %v", nested, err)
		}
		if diff := cmp.Diff(repo, got); diff != "" {
			t.Errorf("FindRoot mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("ignores go.mod and keeps walking to git root in monorepo", func(t *testing.T) {
		t.Parallel()
		repo := t.TempDir()
		mkdirAll(t, filepath.Join(repo, ".git"))
		subMod := filepath.Join(repo, "services", "billing")
		mkdirAll(t, subMod)
		writeFile(t, filepath.Join(subMod, "go.mod"), "module example.com/billing\n")

		got, err := resolver.FindRoot(subMod)
		if err != nil {
			t.Fatalf("FindRoot(%q) unexpected error: %v", subMod, err)
		}
		if diff := cmp.Diff(repo, got); diff != "" {
			t.Errorf("FindRoot mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("returns ErrRootNotFound when no git marker exists", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		nested := filepath.Join(dir, "plain", "folder")
		mkdirAll(t, nested)

		_, err := resolver.FindRoot(nested)
		if !errors.Is(err, resolver.ErrRootNotFound) {
			t.Fatalf("FindRoot(%q) error = %v, want ErrRootNotFound", nested, err)
		}
	})

	t.Run("rejects empty, NUL, missing, and file startDir", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		filePath := filepath.Join(dir, "main.go")
		writeFile(t, filePath, "package main\n")

		tests := []struct {
			name    string
			start   string
			wantErr error
		}{
			{name: "empty", start: "", wantErr: resolver.ErrInvalidPath},
			{name: "whitespace", start: "   ", wantErr: resolver.ErrInvalidPath},
			{name: "NUL byte", start: dir + "\x00", wantErr: resolver.ErrInvalidPath},
			{name: "missing", start: filepath.Join(dir, "does-not-exist"), wantErr: os.ErrNotExist},
			{name: "file path", start: filePath, wantErr: resolver.ErrInvalidPath},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				_, err := resolver.FindRoot(tc.start)
				if !errors.Is(err, tc.wantErr) {
					t.Errorf("FindRoot(%q) error = %v, want %v", tc.start, err, tc.wantErr)
				}
			})
		}
	})
}

func TestSafeJoin(t *testing.T) {
	t.Parallel()

	// Build a sandbox layout exercising standard cases plus symlink escape chains:
	//   base/
	//     app/                 <-- root
	//       .git/config
	//       .gitignore
	//       .github/ci.yml
	//       internal/main.go
	//       real/other.go
	//       real/escape        -> <base>/outside
	//       top/dangling       -> ../../outside/future.txt
	//       a/b/c/shortcut     -> ../../../top
	//       docs/internal-link -> ../internal/main.go
	//       docs/root-link     -> ..
	//       docs/git-link      -> ../.git/config
	//       docs/escape-dir    -> <base>/outside
	//       docs/dangling-out  -> <base>/outside/never-created.txt
	//       docs/dangling-up   -> ../real/nonexistent/..
	//       docs/s1            -> ../../outside
	//       docs/s2            -> s1/../future.txt
	//       docs/loop-a        -> loop-b
	//       docs/loop-b        -> loop-a
	//     app-secrets/         <-- sibling sharing "/app" prefix (Trap A)
	//       token.txt
	//     outside/             <-- symlink target outside root (Trap B)
	//       secret.txt
	base := t.TempDir()
	root := filepath.Join(base, "app")
	realBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		t.Fatalf("EvalSymlinks(%q): %v", base, err)
	}
	realRoot := filepath.Join(realBase, "app")

	mkdirAll(t, filepath.Join(root, ".git"))
	mkdirAll(t, filepath.Join(root, ".github"))
	mkdirAll(t, filepath.Join(root, "internal"))
	mkdirAll(t, filepath.Join(root, "real"))
	mkdirAll(t, filepath.Join(root, "top"))
	mkdirAll(t, filepath.Join(root, "a", "b", "c"))
	mkdirAll(t, filepath.Join(root, "docs"))
	mkdirAll(t, filepath.Join(base, "app-secrets"))
	mkdirAll(t, filepath.Join(base, "outside"))

	writeFile(t, filepath.Join(root, ".git", "config"), "[core]\n")
	writeFile(t, filepath.Join(root, ".gitignore"), "bin/\n")
	writeFile(t, filepath.Join(root, ".github", "ci.yml"), "name: ci\n")
	writeFile(t, filepath.Join(root, "internal", "main.go"), "package internal\n")
	writeFile(t, filepath.Join(root, "real", "other.go"), "package real\n")
	writeFile(t, filepath.Join(base, "app-secrets", "token.txt"), "super-secret\n")
	writeFile(t, filepath.Join(base, "outside", "secret.txt"), "top-secret\n")

	symlink(t, filepath.Join("..", "internal", "main.go"), filepath.Join(root, "docs", "internal-link"))
	symlink(t, "..", filepath.Join(root, "docs", "root-link"))
	symlink(t, filepath.Join("..", ".git", "config"), filepath.Join(root, "docs", "git-link"))
	symlink(t, filepath.Join(base, "outside"), filepath.Join(root, "docs", "escape-dir"))
	symlink(t, filepath.Join(base, "outside", "never-created.txt"), filepath.Join(root, "docs", "dangling-out"))
	// Use raw "/" strings (not filepath.Join, which cleans away "x/..") so the symlinks actually keep "..".
	symlink(t, "../real/nonexistent/..", filepath.Join(root, "docs", "dangling-up"))
	symlink(t, filepath.Join(base, "outside"), filepath.Join(root, "real", "escape"))
	symlink(t, filepath.Join("..", "..", "..", "top"), filepath.Join(root, "a", "b", "c", "shortcut"))
	symlink(t, filepath.Join("..", "..", "outside", "future.txt"), filepath.Join(root, "top", "dangling"))
	symlink(t, filepath.Join("..", "..", "outside"), filepath.Join(root, "docs", "s1"))
	symlink(t, "s1/../future.txt", filepath.Join(root, "docs", "s2"))
	symlink(t, "loop-b", filepath.Join(root, "docs", "loop-a"))
	symlink(t, "loop-a", filepath.Join(root, "docs", "loop-b"))

	t.Run("accepts valid paths inside root", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name    string
			relPath string
			want    string
		}{
			{
				name:    "existing file",
				relPath: "internal/main.go",
				want:    filepath.Join(realRoot, "internal", "main.go"),
			},
			{
				name:    "redundant dot and internal parent segment",
				relPath: "./docs/../internal/main.go",
				want:    filepath.Join(realRoot, "internal", "main.go"),
			},
			{
				name:    "non-existent file inside root",
				relPath: "internal/not-created-yet.go",
				want:    filepath.Join(realRoot, "internal", "not-created-yet.go"),
			},
			{
				name:    "symlink staying inside root",
				relPath: "docs/internal-link",
				want:    filepath.Join(realRoot, "internal", "main.go"),
			},
			{
				name:    "gitignore file is allowed",
				relPath: ".gitignore",
				want:    filepath.Join(realRoot, ".gitignore"),
			},
			{
				name:    "github workflow file is allowed",
				relPath: ".github/ci.yml",
				want:    filepath.Join(realRoot, ".github", "ci.yml"),
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				got, joinErr := resolver.SafeJoin(root, tc.relPath)
				if joinErr != nil {
					t.Fatalf("SafeJoin(%q, %q) unexpected error: %v", root, tc.relPath, joinErr)
				}
				if diff := cmp.Diff(tc.want, got); diff != "" {
					t.Errorf("SafeJoin mismatch (-want +got):\n%s", diff)
				}
			})
		}
	})

	t.Run("rejects unsafe and invalid paths", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name        string
			relPath     string
			wantErr     error
			wantContain string
		}{
			{
				name:    "empty path",
				relPath: "",
				wantErr: resolver.ErrInvalidPath,
			},
			{
				name:    "whitespace only",
				relPath: "   ",
				wantErr: resolver.ErrInvalidPath,
			},
			{
				name:    "dot points to root itself",
				relPath: ".",
				wantErr: resolver.ErrInvalidPath,
			},
			{
				name:    "internal parent collapsing to root",
				relPath: "docs/..",
				wantErr: resolver.ErrInvalidPath,
			},
			{
				name:    "trailing slash rejected",
				relPath: "internal/main.go/",
				wantErr: resolver.ErrInvalidPath,
			},
			{
				name:    "NUL byte",
				relPath: "internal/main.go\x00.txt",
				wantErr: resolver.ErrInvalidPath,
			},
			{
				name:    "absolute path outside root",
				relPath: "/etc/passwd",
				wantErr: resolver.ErrAbsolutePath,
			},
			{
				name:    "leading backslash rejected as rooted path",
				relPath: `\etc\passwd`,
				wantErr: resolver.ErrAbsolutePath,
			},
			{
				name:        "absolute path inside root includes relative hint",
				relPath:     filepath.Join(root, "internal", "main.go"),
				wantErr:     resolver.ErrAbsolutePath,
				wantContain: `try "internal/main.go"`,
			},
			{
				name:    "parent traversal escaping root",
				relPath: "../../etc/passwd",
				wantErr: resolver.ErrPathEscapesRoot,
			},
			{
				name:    "nested traversal escaping root",
				relPath: "internal/../../outside/secret.txt",
				wantErr: resolver.ErrPathEscapesRoot,
			},
			{
				name:    "sibling prefix trap (/app vs /app-secrets)",
				relPath: "../app-secrets/token.txt",
				wantErr: resolver.ErrPathEscapesRoot,
			},
			{
				name:    "dot git directory rejected",
				relPath: ".git",
				wantErr: resolver.ErrPathEscapesRoot,
			},
			{
				name:    "dot git config rejected",
				relPath: ".git/config",
				wantErr: resolver.ErrPathEscapesRoot,
			},
			{
				name:    "symlink into dot git config rejected",
				relPath: "docs/git-link",
				wantErr: resolver.ErrPathEscapesRoot,
			},
			{
				name:    "symlink pointing to root itself rejected",
				relPath: "docs/root-link",
				wantErr: resolver.ErrInvalidPath,
			},
			{
				name:    "symlink escape to existing external file",
				relPath: "docs/escape-dir/secret.txt",
				wantErr: resolver.ErrPathEscapesRoot,
			},
			{
				name:    "symlink escape to non-existent external file",
				relPath: "docs/escape-dir/future.txt",
				wantErr: resolver.ErrPathEscapesRoot,
			},
			{
				name:    "dangling symlink pointing outside root",
				relPath: "docs/dangling-out",
				wantErr: resolver.ErrPathEscapesRoot,
			},
			{
				name:    "dangling symlink collapsing nonexistent/.. before external symlink",
				relPath: "docs/dangling-up/escape/secret.txt",
				wantErr: resolver.ErrInvalidPath,
			},
			{
				name:    "dangling symlink collapsing nonexistent/.. before internal file",
				relPath: "docs/dangling-up/other.go",
				wantErr: resolver.ErrInvalidPath,
			},
			{
				name:    "relative dangling symlink inside symlinked directory",
				relPath: "a/b/c/shortcut/dangling",
				wantErr: resolver.ErrPathEscapesRoot,
			},
			{
				name:    "chained symlink with parent traversal after escaping symlink",
				relPath: "docs/s2",
				wantErr: resolver.ErrPathEscapesRoot,
			},
			{
				name:    "symlink loop rejected",
				relPath: "docs/loop-a",
				wantErr: resolver.ErrInvalidPath,
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				got, joinErr := resolver.SafeJoin(root, tc.relPath)
				if !errors.Is(joinErr, tc.wantErr) {
					t.Fatalf("SafeJoin(%q, %q) = (%q, %v), want error %v", root, tc.relPath, got, joinErr, tc.wantErr)
				}
				if tc.wantContain != "" && !strings.Contains(joinErr.Error(), tc.wantContain) {
					t.Errorf("error %q does not contain %q", joinErr.Error(), tc.wantContain)
				}
			})
		}
	})

	t.Run("rejects invalid root", func(t *testing.T) {
		t.Parallel()

		fileAsRoot := filepath.Join(root, "internal", "main.go")
		tests := []struct {
			name    string
			root    string
			wantErr error
		}{
			{name: "empty root", root: "", wantErr: resolver.ErrInvalidPath},
			{name: "NUL root", root: root + "\x00", wantErr: resolver.ErrInvalidPath},
			{name: "missing root", root: filepath.Join(base, "no-such-dir"), wantErr: os.ErrNotExist},
			{name: "file as root", root: fileAsRoot, wantErr: resolver.ErrInvalidPath},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				_, joinErr := resolver.SafeJoin(tc.root, "internal/main.go")
				if !errors.Is(joinErr, tc.wantErr) {
					t.Errorf("SafeJoin(%q, ...) error = %v, want %v", tc.root, joinErr, tc.wantErr)
				}
			})
		}
	})
}

func mkdirAll(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("MkdirAll(%q): %v", dir, err)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile(%q): %v", path, err)
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("Symlink(%q -> %q): %v", link, target, err)
	}
}
