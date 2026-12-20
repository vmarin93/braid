//go:build unix

package resolver

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestOpenConfinedNonBlockingRejectsFIFOWithoutHanging(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	fifoPath := filepath.Join(root, "pipe")
	if err := syscall.Mkfifo(fifoPath, 0o600); err != nil {
		t.Fatalf("Mkfifo(%q): %v", fifoPath, err)
	}

	rootHandle, err := os.OpenRoot(root)
	if err != nil {
		t.Fatalf("OpenRoot(%q): %v", root, err)
	}
	t.Cleanup(func() { _ = rootHandle.Close() })

	// Directly exercise the post-Stat O_NONBLOCK open path used to close the FIFO TOCTOU window.
	f, err := openConfinedNonBlocking(rootHandle, "pipe")
	if err != nil {
		t.Fatalf("openConfinedNonBlocking(pipe) unexpected error: %v", err)
	}
	t.Cleanup(func() { _ = f.Close() })

	info, err := f.Stat()
	if err != nil {
		t.Fatalf("f.Stat(): %v", err)
	}
	if validErr := validateRegularFileInfo(info, "pipe"); !errors.Is(validErr, ErrNotRegularFile) {
		t.Errorf("validateRegularFileInfo(FIFO) = %v, want ErrNotRegularFile", validErr)
	}
}

func TestReadConfinedFileRejectsSymlinkDirectly(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	target := filepath.Join(root, "real.go")
	if err := os.WriteFile(target, []byte("package main\n"), 0o600); err != nil {
		t.Fatalf("WriteFile(%q): %v", target, err)
	}
	link := filepath.Join(root, "link.go")
	if err := os.Symlink("real.go", link); err != nil {
		t.Fatalf("Symlink(%q): %v", link, err)
	}

	// Directly exercise readConfinedFile's rootHandle.Lstat guard independent of SafeJoin.
	_, err := readConfinedFile(root, "link.go", "link.go")
	if !errors.Is(err, ErrSymlinkNotAllowed) {
		t.Fatalf("readConfinedFile(link.go) error = %v, want ErrSymlinkNotAllowed", err)
	}
}

func TestReadConfinedFileRejectsIntermediateDirSymlinkToGit(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	gitDir := filepath.Join(root, ".git")
	if err := os.MkdirAll(gitDir, 0o750); err != nil {
		t.Fatalf("MkdirAll(%q): %v", gitDir, err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "config"), []byte("[core]\n"), 0o600); err != nil {
		t.Fatalf("WriteFile(.git/config): %v", err)
	}
	if err := os.Symlink(".git", filepath.Join(root, "docs")); err != nil {
		t.Fatalf("Symlink(docs -> .git): %v", err)
	}

	// Simulate an intra-root TOCTOU swap after SafeJoin: readConfinedFile itself must
	// reject intermediate directory symlinks instead of following docs -> .git via os.Root.
	_, err := readConfinedFile(root, "docs/config", "docs/config")
	if !errors.Is(err, ErrSymlinkNotAllowed) {
		t.Fatalf("readConfinedFile(docs/config) error = %v, want ErrSymlinkNotAllowed", err)
	}
}
