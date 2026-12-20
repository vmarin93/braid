package resolver_test

import (
	"bytes"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/vmarin93/braid/internal/resolver"
)

func TestNewFileResolver(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("EvalSymlinks(%q): %v", dir, err)
	}

	r, err := resolver.NewFileResolver(dir)
	if err != nil {
		t.Fatalf("NewFileResolver(%q) unexpected error: %v", dir, err)
	}
	if diff := cmp.Diff(realDir, r.Root()); diff != "" {
		t.Errorf("Root() mismatch (-want +got):\n%s", diff)
	}

	if _, err := resolver.NewFileResolver(filepath.Join(dir, "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("NewFileResolver(missing) error = %v, want os.ErrNotExist", err)
	}
}

func TestFileResolverReadSlice(t *testing.T) {
	t.Parallel()

	base := t.TempDir()
	root := filepath.Join(base, "repo")
	outside := filepath.Join(base, "outside")
	mkdirAll(t, filepath.Join(root, ".git"))
	mkdirAll(t, filepath.Join(root, "src"))
	mkdirAll(t, filepath.Join(root, "docs"))
	mkdirAll(t, outside)

	writeFile(t, filepath.Join(root, ".git", "config"), "[core]\n")
	writeFile(t, filepath.Join(root, "src", "unix.go"), "line1\nline2\nline3\nline4\n")
	writeFile(t, filepath.Join(root, "src", "no-trailing-nl.txt"), "alpha\nbeta")
	writeFile(t, filepath.Join(root, "src", "windows.go"), "first\r\nsecond\r\nthird\r\n")
	writeFile(t, filepath.Join(root, "src", "single.txt"), "only one\n")
	writeFile(t, filepath.Join(root, "src", "blank-lf.txt"), "\n")
	writeFile(t, filepath.Join(root, "src", "blank-crlf.txt"), "\r\n")
	writeFile(t, filepath.Join(root, "src", "bom.go"), "\xef\xbb\xbfpackage main\nfunc main() {}\n")
	writeFile(t, filepath.Join(root, "src", "bom-only.txt"), "\xef\xbb\xbf")
	writeFile(t, filepath.Join(root, "src", "empty.txt"), "")
	writeFile(t, filepath.Join(root, "src", "binary.bin"), "PNG\x00\x01\x02data")
	writeFile(t, filepath.Join(outside, "secret.txt"), "top-secret\n")

	// Binary NUL byte placed past the traditional 8 KiB sniff prefix.
	lateNul := append(bytes.Repeat([]byte("a"), 9000), 0x00, 'b')
	if err := os.WriteFile(filepath.Join(root, "src", "late-nul.txt"), lateNul, 0o600); err != nil {
		t.Fatalf("write late-nul.txt: %v", err)
	}

	// Invalid UTF-8 bytes with no NUL byte.
	if err := os.WriteFile(filepath.Join(root, "src", "bad-utf8.txt"), []byte{0xff, 0xfe, 'a', '\n'}, 0o600); err != nil {
		t.Fatalf("write bad-utf8.txt: %v", err)
	}

	// Oversized file (5 MiB + 1 byte).
	oversized := bytes.Repeat([]byte("a"), (5<<20)+1)
	if err := os.WriteFile(filepath.Join(root, "src", "huge.txt"), oversized, 0o600); err != nil {
		t.Fatalf("write huge.txt: %v", err)
	}

	// Symlinks inside root (both internal and external) must be rejected.
	symlink(t, filepath.Join("..", "src", "unix.go"), filepath.Join(root, "docs", "unix-link"))
	symlink(t, outside, filepath.Join(root, "docs", "escape"))

	r, err := resolver.NewFileResolver(root)
	if err != nil {
		t.Fatalf("NewFileResolver(%q): %v", root, err)
	}

	t.Run("extracts valid slices accurately", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name      string
			relPath   string
			startLine int
			endLine   int
			want      resolver.SliceResult
		}{
			{
				name:      "middle range from unix file with trailing newline",
				relPath:   "src/unix.go",
				startLine: 2,
				endLine:   3,
				want: resolver.SliceResult{
					Path:       "src/unix.go",
					Filename:   "unix.go",
					StartLine:  2,
					EndLine:    3,
					TotalLines: 4,
					Content:    "line2\nline3",
				},
			},
			{
				name:      "full file without trailing newline",
				relPath:   "./src/no-trailing-nl.txt",
				startLine: 1,
				endLine:   2,
				want: resolver.SliceResult{
					Path:       "src/no-trailing-nl.txt",
					Filename:   "no-trailing-nl.txt",
					StartLine:  1,
					EndLine:    2,
					TotalLines: 2,
					Content:    "alpha\nbeta",
				},
			},
			{
				name:      "normalizes CRLF line endings",
				relPath:   "src/windows.go",
				startLine: 1,
				endLine:   3,
				want: resolver.SliceResult{
					Path:       "src/windows.go",
					Filename:   "windows.go",
					StartLine:  1,
					EndLine:    3,
					TotalLines: 3,
					Content:    "first\nsecond\nthird",
				},
			},
			{
				name:      "single line extraction",
				relPath:   "src/single.txt",
				startLine: 1,
				endLine:   1,
				want: resolver.SliceResult{
					Path:       "src/single.txt",
					Filename:   "single.txt",
					StartLine:  1,
					EndLine:    1,
					TotalLines: 1,
					Content:    "only one",
				},
			},
			{
				name:      "single blank LF line",
				relPath:   "src/blank-lf.txt",
				startLine: 1,
				endLine:   1,
				want: resolver.SliceResult{
					Path:       "src/blank-lf.txt",
					Filename:   "blank-lf.txt",
					StartLine:  1,
					EndLine:    1,
					TotalLines: 1,
					Content:    "",
				},
			},
			{
				name:      "single blank CRLF line",
				relPath:   "src/blank-crlf.txt",
				startLine: 1,
				endLine:   1,
				want: resolver.SliceResult{
					Path:       "src/blank-crlf.txt",
					Filename:   "blank-crlf.txt",
					StartLine:  1,
					EndLine:    1,
					TotalLines: 1,
					Content:    "",
				},
			},
			{
				name:      "strips leading UTF-8 BOM on line 1",
				relPath:   "src/bom.go",
				startLine: 1,
				endLine:   2,
				want: resolver.SliceResult{
					Path:       "src/bom.go",
					Filename:   "bom.go",
					StartLine:  1,
					EndLine:    2,
					TotalLines: 2,
					Content:    "package main\nfunc main() {}",
				},
			},
			{
				name:      "redundant parent traversal normalizes to canonical path",
				relPath:   "docs/../src/unix.go",
				startLine: 1,
				endLine:   2,
				want: resolver.SliceResult{
					Path:       "src/unix.go",
					Filename:   "unix.go",
					StartLine:  1,
					EndLine:    2,
					TotalLines: 4,
					Content:    "line1\nline2",
				},
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				got, readErr := r.ReadSlice(tc.relPath, tc.startLine, tc.endLine)
				if readErr != nil {
					t.Fatalf("ReadSlice(%q, %d, %d) unexpected error: %v", tc.relPath, tc.startLine, tc.endLine, readErr)
				}
				if diff := cmp.Diff(tc.want, got); diff != "" {
					t.Errorf("ReadSlice mismatch (-want +got):\n%s", diff)
				}
			})
		}
	})

	t.Run("rejects invalid ranges, missing files, and unsafe targets", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name        string
			relPath     string
			startLine   int
			endLine     int
			wantErr     error
			wantContain string
		}{
			{
				name:      "zero start line",
				relPath:   "src/unix.go",
				startLine: 0,
				endLine:   2,
				wantErr:   resolver.ErrInvalidLineRange,
			},
			{
				name:      "negative start line",
				relPath:   "src/unix.go",
				startLine: -1,
				endLine:   2,
				wantErr:   resolver.ErrInvalidLineRange,
			},
			{
				name:      "end before start",
				relPath:   "src/unix.go",
				startLine: 3,
				endLine:   2,
				wantErr:   resolver.ErrInvalidLineRange,
			},
			{
				name:        "end line exceeds total lines reports actual line count",
				relPath:     "src/unix.go",
				startLine:   2,
				endLine:     10,
				wantErr:     resolver.ErrLineOutOfRange,
				wantContain: "4 lines",
			},
			{
				name:        "max int end line handled cleanly",
				relPath:     "src/unix.go",
				startLine:   1,
				endLine:     math.MaxInt,
				wantErr:     resolver.ErrLineOutOfRange,
				wantContain: "4 lines",
			},
			{
				name:        "single-line request exceeding single-line file uses singular wording",
				relPath:     "src/single.txt",
				startLine:   2,
				endLine:     2,
				wantErr:     resolver.ErrLineOutOfRange,
				wantContain: "only has 1 line",
			},
			{
				name:        "empty file rejected with 0 lines message",
				relPath:     "src/empty.txt",
				startLine:   1,
				endLine:     1,
				wantErr:     resolver.ErrLineOutOfRange,
				wantContain: "0 lines",
			},
			{
				name:        "BOM-only file rejected as empty",
				relPath:     "src/bom-only.txt",
				startLine:   1,
				endLine:     1,
				wantErr:     resolver.ErrLineOutOfRange,
				wantContain: "0 lines",
			},
			{
				name:      "missing file returns os.ErrNotExist",
				relPath:   "src/missing.go",
				startLine: 1,
				endLine:   5,
				wantErr:   os.ErrNotExist,
			},
			{
				name:        "directory rejected",
				relPath:     "src",
				startLine:   1,
				endLine:     1,
				wantErr:     resolver.ErrNotRegularFile,
				wantContain: "directory",
			},
			{
				name:      "binary file with leading NUL rejected",
				relPath:   "src/binary.bin",
				startLine: 1,
				endLine:   1,
				wantErr:   resolver.ErrBinaryFile,
			},
			{
				name:      "binary file with NUL past 8 KiB rejected",
				relPath:   "src/late-nul.txt",
				startLine: 1,
				endLine:   1,
				wantErr:   resolver.ErrBinaryFile,
			},
			{
				name:      "invalid UTF-8 without NUL rejected",
				relPath:   "src/bad-utf8.txt",
				startLine: 1,
				endLine:   1,
				wantErr:   resolver.ErrBinaryFile,
			},
			{
				name:      "oversized file rejected",
				relPath:   "src/huge.txt",
				startLine: 1,
				endLine:   1,
				wantErr:   resolver.ErrFileTooLarge,
			},
			{
				name:      "path traversal rejected",
				relPath:   "../../etc/passwd",
				startLine: 1,
				endLine:   1,
				wantErr:   resolver.ErrPathEscapesRoot,
			},
			{
				name:      "internal symlink rejected",
				relPath:   "docs/unix-link",
				startLine: 1,
				endLine:   1,
				wantErr:   resolver.ErrSymlinkNotAllowed,
			},
			{
				name:      "escaping symlink rejected",
				relPath:   "docs/escape/secret.txt",
				startLine: 1,
				endLine:   1,
				wantErr:   resolver.ErrSymlinkNotAllowed,
			},
			{
				name:      "dot git config rejected",
				relPath:   ".git/config",
				startLine: 1,
				endLine:   1,
				wantErr:   resolver.ErrPathEscapesRoot,
			},
			{
				name:      "absolute path rejected",
				relPath:   "/etc/passwd",
				startLine: 1,
				endLine:   1,
				wantErr:   resolver.ErrAbsolutePath,
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				_, readErr := r.ReadSlice(tc.relPath, tc.startLine, tc.endLine)
				if !errors.Is(readErr, tc.wantErr) {
					t.Fatalf("ReadSlice(%q, %d, %d) error = %v, want %v", tc.relPath, tc.startLine, tc.endLine, readErr, tc.wantErr)
				}
				if tc.wantContain != "" && !strings.Contains(readErr.Error(), tc.wantContain) {
					t.Errorf("error %q does not contain %q", readErr.Error(), tc.wantContain)
				}
			})
		}
	})

	t.Run("preserves relative-path hint when resolver root is a symlink", func(t *testing.T) {
		t.Parallel()

		symlinkRoot := filepath.Join(base, "repo-link")
		symlink(t, root, symlinkRoot)

		sr, err := resolver.NewFileResolver(symlinkRoot)
		if err != nil {
			t.Fatalf("NewFileResolver(%q): %v", symlinkRoot, err)
		}

		absThroughSymlink := filepath.Join(symlinkRoot, "src", "unix.go")
		_, readErr := sr.ReadSlice(absThroughSymlink, 1, 2)
		if !errors.Is(readErr, resolver.ErrAbsolutePath) {
			t.Fatalf("ReadSlice(%q) error = %v, want ErrAbsolutePath", absThroughSymlink, readErr)
		}
		if !strings.Contains(readErr.Error(), `try "src/unix.go"`) {
			t.Errorf("error %q missing relative-path hint", readErr.Error())
		}
	})

	t.Run("nil and zero-value FileResolver are rejected safely", func(t *testing.T) {
		t.Parallel()

		var nilResolver *resolver.FileResolver
		if nilResolver.Root() != "" {
			t.Errorf("nil FileResolver.Root() = %q, want empty", nilResolver.Root())
		}
		if _, err := nilResolver.ReadSlice("src/unix.go", 1, 1); !errors.Is(err, resolver.ErrResolverNotInitialized) {
			t.Errorf("nil ReadSlice error = %v, want ErrResolverNotInitialized", err)
		}

		var zeroResolver resolver.FileResolver
		if _, err := zeroResolver.ReadSlice("src/unix.go", 1, 1); !errors.Is(err, resolver.ErrResolverNotInitialized) {
			t.Errorf("zero ReadSlice error = %v, want ErrResolverNotInitialized", err)
		}
	})
}

func TestFileResolverAgainstSampleInvoiceFixture(t *testing.T) {
	t.Parallel()

	repoRoot, err := resolver.FindRoot(".")
	if err != nil {
		t.Fatalf("FindRoot(.): %v", err)
	}
	r, err := resolver.NewFileResolver(repoRoot)
	if err != nil {
		t.Fatalf("NewFileResolver(%q): %v", repoRoot, err)
	}

	got, err := r.ReadSlice("testdata/sample-src/invoice.go", 76, 81)
	if err != nil {
		t.Fatalf("ReadSlice(invoice.go, 76, 81): %v", err)
	}

	want := resolver.SliceResult{
		Path:       "testdata/sample-src/invoice.go",
		Filename:   "invoice.go",
		StartLine:  76,
		EndLine:    81,
		TotalLines: 81,
		Content: strings.Join([]string{
			"func roundHalfUpBP(amount, rateBP int64) int64 {",
			"\tif amount <= 0 || rateBP <= 0 {",
			"\t\treturn 0",
			"\t}",
			"\treturn (amount*rateBP + 5000) / 10000",
			"}",
		}, "\n"),
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("invoice.go slice mismatch (-want +got):\n%s", diff)
	}
}
