//go:build unix

package resolver_test

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/vmarin93/braid/internal/resolver"
)

func TestFileResolverRejectsSpecialUnixFiles(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	mkdirAll(t, filepath.Join(root, "special"))

	fifoPath := filepath.Join(root, "special", "pipe")
	if err := syscall.Mkfifo(fifoPath, 0o600); err != nil {
		t.Fatalf("Mkfifo(%q): %v", fifoPath, err)
	}

	sockPath := filepath.Join(root, "special", "sock")
	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "unix", sockPath)
	if err != nil {
		t.Fatalf("Listen(unix, %q): %v", sockPath, err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	r, err := resolver.NewFileResolver(root)
	if err != nil {
		t.Fatalf("NewFileResolver(%q): %v", root, err)
	}

	t.Run("FIFO returns ErrNotRegularFile without hanging", func(t *testing.T) {
		t.Parallel()
		_, readErr := r.ReadSlice("special/pipe", 1, 1)
		if !errors.Is(readErr, resolver.ErrNotRegularFile) {
			t.Fatalf("ReadSlice(FIFO) error = %v, want ErrNotRegularFile", readErr)
		}
	})

	t.Run("Unix socket returns ErrNotRegularFile", func(t *testing.T) {
		t.Parallel()
		_, readErr := r.ReadSlice("special/sock", 1, 1)
		if !errors.Is(readErr, resolver.ErrNotRegularFile) {
			t.Fatalf("ReadSlice(socket) error = %v, want ErrNotRegularFile", readErr)
		}
	})
}
