//go:build unix

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestRejectsNonRegularInputAndOutputFiles(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	docPath := filepath.Join(dir, "doc.md")
	writeFixtureFile(t, docPath, "---\ntitle: Regular\n---\n\n## One\n\nHello.\n")

	fifoPath := filepath.Join(dir, "pipe.md")
	if err := syscall.Mkfifo(fifoPath, 0o600); err != nil {
		t.Fatalf("mkfifo %q: %v", fifoPath, err)
	}

	// Non-regular inputs must fail immediately without blocking on FIFOs or reading devices.
	for _, inPath := range []string{fifoPath, "/dev/null"} {
		var stdout, stderr bytes.Buffer
		code := run(t.Context(), []string{"validate", inPath}, &stdout, &stderr)
		if code != exitErr {
			t.Errorf("validate %q exit code = %d, want %d; stderr:\n%s", inPath, code, exitErr, stderr.String())
		}
		if !strings.Contains(stderr.String(), "not a regular file") {
			t.Errorf("validate %q stderr = %q, want substring %q", inPath, stderr.String(), "not a regular file")
		}
	}

	// Non-regular outputs must be rejected without replacing the special file.
	for _, outPath := range []string{fifoPath, "/dev/null"} {
		var stdout, stderr bytes.Buffer
		code := run(t.Context(), []string{"build", docPath, "-o", outPath}, &stdout, &stderr)
		if code != exitErr {
			t.Errorf("build -o %q exit code = %d, want %d; stderr:\n%s", outPath, code, exitErr, stderr.String())
		}
		if !strings.Contains(stderr.String(), "not a regular file") {
			t.Errorf("build -o %q stderr = %q, want substring %q", outPath, stderr.String(), "not a regular file")
		}
	}

	info, err := os.Lstat(fifoPath)
	if err != nil {
		t.Fatalf("lstat fifo after tests: %v", err)
	}
	if info.Mode()&os.ModeNamedPipe == 0 {
		t.Errorf("fifo %q was altered; mode = %s", fifoPath, info.Mode())
	}
}
