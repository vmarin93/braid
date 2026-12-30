package fsutil_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vmarin93/braid/internal/fsutil"
)

func TestIsDirectoryPath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		path string
		want bool
	}{
		{path: ".", want: true},
		{path: "..", want: true},
		{path: "out/", want: true},
		{path: `out\`, want: true},
		{path: "out/.", want: true},
		{path: "out/..", want: true},
		{path: `out\.`, want: true},
		{path: `out\..`, want: true},
		{path: "out.html", want: false},
		{path: "dir/file.md", want: false},
		{path: "dir/.hidden", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			t.Parallel()
			if got := fsutil.IsDirectoryPath(tc.path); got != tc.want {
				t.Errorf("IsDirectoryPath(%q) = %v, want %v", tc.path, got, tc.want)
			}
		})
	}
}

func TestWriteFileAtomic(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	target := filepath.Join(dir, "nested", "out.html")

	if err := fsutil.WriteFileAtomic(target, []byte("first")); err != nil {
		t.Fatalf("WriteFileAtomic(first) failed: %v", err)
	}
	//nolint:gosec // G304: reading test file inside t.TempDir().
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("ReadFile() failed: %v", err)
	}
	if string(got) != "first" {
		t.Errorf("content = %q, want %q", got, "first")
	}

	if writeErr := fsutil.WriteFileAtomic(target, []byte("second")); writeErr != nil {
		t.Fatalf("WriteFileAtomic(second) failed: %v", writeErr)
	}
	//nolint:gosec // G304: reading test file inside t.TempDir().
	got, err = os.ReadFile(target)
	if err != nil {
		t.Fatalf("ReadFile() failed: %v", err)
	}
	if string(got) != "second" {
		t.Errorf("content = %q, want %q", got, "second")
	}

	entries, err := os.ReadDir(filepath.Dir(target))
	if err != nil {
		t.Fatalf("ReadDir() failed: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "out.html" {
		t.Errorf("unexpected leftover files in output dir: %v", entries)
	}
}
