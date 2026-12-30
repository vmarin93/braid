package main

import (
	"bytes"
	"context"
	"flag"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/vmarin93/braid/internal/skill"
)

func TestBuildAndValidateSampleExplainer(t *testing.T) {
	t.Parallel()

	samplePath := filepath.Join("..", "..", "testdata", "sample-explainer.md")
	outPath := filepath.Join(t.TempDir(), "nested", "dir", "sample.html")

	var stdout, stderr bytes.Buffer
	code := run(t.Context(), []string{"build", samplePath, "-o", outPath}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("build exit code = %d, want %d; stderr:\n%s", code, exitOK, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("build unexpected stderr:\n%s", stderr.String())
	}

	gotOut := stdout.String()
	if !strings.HasPrefix(gotOut, "built "+outPath+" (") {
		t.Errorf("build stdout = %q, want prefix %q", gotOut, "built "+outPath+" (")
	}
	for _, wantSub := range []string{"bytes,", "chapters,", "blocks,", "diagram,", "snippets)"} {
		if !strings.Contains(gotOut, wantSub) {
			t.Errorf("build stdout %q missing %q", gotOut, wantSub)
		}
	}

	htmlStr := readFixtureFile(t, outPath)
	if strings.Contains(strings.ToLower(htmlStr), "<script") {
		t.Error("compiled HTML must not contain <script")
	}
	if !strings.Contains(htmlStr, "<svg") {
		t.Error("compiled HTML missing inline D2 <svg>")
	}
	if !strings.Contains(htmlStr, "roundHalfUpBP") {
		t.Error("compiled HTML missing resolved snippet from testdata/sample-src/invoice.go")
	}

	stdout.Reset()
	stderr.Reset()
	code = run(t.Context(), []string{"validate", samplePath}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("validate exit code = %d, want %d; stderr:\n%s", code, exitOK, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("validate unexpected stderr:\n%s", stderr.String())
	}
	if !strings.HasPrefix(stdout.String(), "valid: "+samplePath+" (") {
		t.Errorf("validate stdout = %q, want prefix %q", stdout.String(), "valid: "+samplePath+" (")
	}
}

func TestBuildDefaultOutputSiblingAndFlagOrder(t *testing.T) {
	t.Parallel()

	repo := initSyntheticRepo(t)
	docPath := filepath.Join(repo, "docs", "guide.md")
	writeFixtureFile(t, docPath, minimalSnippetDoc)

	// Build with no -o flag: should write sibling docs/guide.html.
	var stdout, stderr bytes.Buffer
	code := run(t.Context(), []string{"build", docPath}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("build exit code = %d, want %d; stderr:\n%s", code, exitOK, stderr.String())
	}

	wantSibling := filepath.Join(repo, "docs", "guide.html")
	if _, err := os.Stat(wantSibling); err != nil {
		t.Fatalf("expected sibling HTML at %q: %v", wantSibling, err)
	}

	// Flags before positional arg should also work identically.
	altOut := filepath.Join(t.TempDir(), "before.html")
	stdout.Reset()
	stderr.Reset()
	code = run(t.Context(), []string{"build", "--root", repo, "-o", altOut, docPath}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("build (flags first) exit code = %d, want %d; stderr:\n%s", code, exitOK, stderr.String())
	}
	if _, err := os.Stat(altOut); err != nil {
		t.Fatalf("expected output HTML at %q: %v", altOut, err)
	}
}

func TestBuildAndValidateSlugResolution(t *testing.T) {
	repo := initSyntheticRepo(t)
	slugMD := filepath.Join(repo, ".braid", "invoice-gen.md")
	writeFixtureFile(t, slugMD, minimalSnippetDoc)

	subDir := filepath.Join(repo, "nested", "subdir")
	if err := os.MkdirAll(subDir, 0o750); err != nil {
		t.Fatalf("mkdir subdir: %v", err)
	}
	t.Chdir(subDir)

	var stdout, stderr bytes.Buffer
	code := run(t.Context(), []string{"validate", "invoice-gen"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("validate slug from subdir exit code = %d, want %d; stderr:\n%s", code, exitOK, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = run(t.Context(), []string{"build", "invoice-gen"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("build slug from subdir exit code = %d, want %d; stderr:\n%s", code, exitOK, stderr.String())
	}

	wantHTML := filepath.Join(repo, ".braid", "invoice-gen.html")
	if _, err := os.Stat(wantHTML); err != nil {
		t.Fatalf("expected compiled slug HTML at %q: %v", wantHTML, err)
	}
}

func TestSlugResolutionWithExplicitRoot(t *testing.T) {
	t.Parallel()

	repo := initSyntheticRepo(t)
	slugMD := filepath.Join(repo, ".braid", "overview.md")
	writeFixtureFile(t, slugMD, minimalSnippetDoc)

	var stdout, stderr bytes.Buffer
	code := run(t.Context(), []string{"build", "overview", "--root", repo}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("build slug with --root exit code = %d, want %d; stderr:\n%s", code, exitOK, stderr.String())
	}

	wantHTML := filepath.Join(repo, ".braid", "overview.html")
	if _, err := os.Stat(wantHTML); err != nil {
		t.Fatalf("expected compiled slug HTML at %q: %v", wantHTML, err)
	}
}

func TestSinglePassMultiErrorDoesNotClobberOutput(t *testing.T) {
	t.Parallel()

	repo := initSyntheticRepo(t)
	docPath := filepath.Join(repo, ".braid", "broken.md")
	writeFixtureFile(t, docPath, `---
title: Broken Walkthrough
---

## Overview

`+"```callout"+`
severity: info
titel: Typo Field
body: This unknown key fails in parser.
`+"```"+`

`+"```snippet"+`
file: src/hello.go
lines: 1-999
`+"```"+`

`+"```d2"+`
a ->
`+"```"+`
`)

	outPath := filepath.Join(repo, ".braid", "broken.html")
	const sentinel = "keep-previous-valid-output"
	writeFixtureFile(t, outPath, sentinel)

	for _, cmd := range []string{"build", "validate"} {
		var stdout, stderr bytes.Buffer
		args := []string{cmd, docPath}
		if cmd == "build" {
			args = append(args, "-o", outPath)
		}
		code := run(t.Context(), args, &stdout, &stderr)
		if code != exitErr {
			t.Errorf("%s exit code = %d, want %d", cmd, code, exitErr)
		}
		if stdout.Len() != 0 {
			t.Errorf("%s unexpected stdout on failure: %q", cmd, stdout.String())
		}

		errOut := stderr.String()
		for _, wantSub := range []string{
			"validation failed (3 errors):",
			"titel",
			"only has 3 lines",
			"d2",
		} {
			if !strings.Contains(errOut, wantSub) {
				t.Errorf("%s stderr missing %q;\ngot:\n%s", cmd, wantSub, errOut)
			}
		}
	}

	gotExisting := readFixtureFile(t, outPath)
	if gotExisting != sentinel {
		t.Errorf("failed build clobbered existing output: got %q, want %q", gotExisting, sentinel)
	}
}

func TestOutsideGitRepoBehavior(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFixtureFile(t, filepath.Join(dir, "src", "hello.go"), "package src\n\nfunc Hello() {}\n")

	// Snippet-free doc should succeed without git root.
	plainMD := filepath.Join(dir, "plain.md")
	writeFixtureFile(t, plainMD, "---\ntitle: Plain\n---\n\n## Intro\n\nJust prose.\n")

	var stdout, stderr bytes.Buffer
	code := run(t.Context(), []string{"build", plainMD}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("snippet-free doc outside git repo: code = %d, want %d; stderr:\n%s", code, exitOK, stderr.String())
	}

	// Doc with snippet fails cleanly with --root hint when outside git repo.
	snipMD := filepath.Join(dir, "with-snippet.md")
	writeFixtureFile(t, snipMD, minimalSnippetDoc)

	stdout.Reset()
	stderr.Reset()
	code = run(t.Context(), []string{"validate", snipMD}, &stdout, &stderr)
	if code != exitErr {
		t.Fatalf("snippet doc outside git repo without --root: code = %d, want %d", code, exitErr)
	}
	if !strings.Contains(stderr.String(), "--root") {
		t.Errorf("expected --root hint in stderr, got:\n%s", stderr.String())
	}

	// Passing --root explicitly succeeds.
	stdout.Reset()
	stderr.Reset()
	code = run(t.Context(), []string{"validate", snipMD, "--root", dir}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("snippet doc with explicit --root: code = %d, want %d; stderr:\n%s", code, exitOK, stderr.String())
	}
}

func TestOutputOverwriteGuards(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	docPath := filepath.Join(dir, "doc.md")
	const original = "---\ntitle: Safe\n---\n\n## Chapter\n\nHello.\n"
	writeFixtureFile(t, docPath, original)

	linkPath := filepath.Join(dir, "alias.md")
	if err := os.Symlink(docPath, linkPath); err != nil {
		t.Fatalf("create symlink: %v", err)
	}

	otherTarget := filepath.Join(dir, "other.html")
	writeFixtureFile(t, otherTarget, "keep-me")
	otherLink := filepath.Join(dir, "other-link.html")
	if err := os.Symlink(otherTarget, otherLink); err != nil {
		t.Fatalf("create other symlink: %v", err)
	}
	danglingLink := filepath.Join(dir, "dangling.html")
	if err := os.Symlink(filepath.Join(dir, "does-not-exist.html"), danglingLink); err != nil {
		t.Fatalf("create dangling symlink: %v", err)
	}

	existingDir := filepath.Join(dir, "out-dir")
	if err := os.MkdirAll(existingDir, 0o750); err != nil {
		t.Fatalf("mkdir out-dir: %v", err)
	}

	nonexistentParent := filepath.Join(dir, "never-create")

	cases := []struct {
		name    string
		outPath string
		wantSub string
	}{
		{name: "same path as input", outPath: docPath, wantSub: "would overwrite input"},
		{name: "symlink to input", outPath: linkPath, wantSub: "is a symlink"},
		{name: "symlink to regular file", outPath: otherLink, wantSub: "is a symlink"},
		{name: "dangling symlink", outPath: danglingLink, wantSub: "is a symlink"},
		{name: "existing directory", outPath: existingDir, wantSub: "is a directory"},
		{name: "trailing slash", outPath: filepath.Join(dir, "newdir") + "/", wantSub: "is a directory"},
		{name: "dot segment", outPath: nonexistentParent + "/.", wantSub: "is a directory"},
		{name: "dotdot segment", outPath: nonexistentParent + "/..", wantSub: "is a directory"},
		{name: "parent is regular file", outPath: filepath.Join(docPath, "out.html"), wantSub: "stat output path"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			code := run(t.Context(), []string{"build", docPath, "-o", tc.outPath}, &stdout, &stderr)
			if code != exitErr {
				t.Fatalf("code = %d, want %d; stderr:\n%s", code, exitErr, stderr.String())
			}
			if !strings.Contains(stderr.String(), tc.wantSub) {
				t.Errorf("stderr = %q, want substring %q", stderr.String(), tc.wantSub)
			}
		})
	}

	if gotOther := readFixtureFile(t, otherTarget); gotOther != "keep-me" {
		t.Errorf("symlink target was modified: content=%q", gotOther)
	}
	if _, err := os.Lstat(otherLink); err != nil {
		t.Errorf("symlink %q disappeared: %v", otherLink, err)
	}

	if _, err := os.Stat(nonexistentParent); !os.IsNotExist(err) {
		t.Errorf("stray directory %q was created for dot/dotdot output target", nonexistentParent)
	}

	got := readFixtureFile(t, docPath)
	if got != original {
		t.Errorf("input file was modified: got %q, want %q", got, original)
	}
}

func TestCLIUsageHelpAndErrors(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	docPath := filepath.Join(dir, "doc.md")
	writeFixtureFile(t, docPath, "---\ntitle: OK\n---\n\n## One\n\nText.\n")

	cases := []struct {
		name            string
		args            []string
		wantCode        int
		wantStdout      string
		wantStderr      string
		wantEmptyStderr bool
	}{
		{name: "no args", args: nil, wantCode: exitUsage, wantStderr: "Usage:"},
		{name: "unknown command", args: []string{"ship"}, wantCode: exitUsage, wantStderr: `unknown command "ship"`},
		{name: "root help", args: []string{"--help"}, wantCode: exitOK, wantStdout: "Commands:", wantEmptyStderr: true},
		{name: "help build", args: []string{"help", "build"}, wantCode: exitOK, wantStdout: "braid build", wantEmptyStderr: true},
		{name: "help validate", args: []string{"help", "validate"}, wantCode: exitOK, wantStdout: "braid validate", wantEmptyStderr: true},
		{name: "help skill", args: []string{"help", "skill"}, wantCode: exitOK, wantStdout: "braid skill install", wantEmptyStderr: true},
		{name: "help version", args: []string{"help", "version"}, wantCode: exitOK, wantStdout: "braid version", wantEmptyStderr: true},
		{name: "version help flag", args: []string{"version", "--help"}, wantCode: exitOK, wantStdout: "braid -v | --version", wantEmptyStderr: true},
		{name: "version extra arg", args: []string{"version", "extra"}, wantCode: exitUsage, wantStderr: `unexpected argument "extra"`},
		{name: "skill help flag", args: []string{"skill", "--help"}, wantCode: exitOK, wantStdout: "braid skill install", wantEmptyStderr: true},
		{name: "skill install help flag", args: []string{"skill", "install", "-h"}, wantCode: exitOK, wantStdout: "braid skill install", wantEmptyStderr: true},
		{name: "skill unknown subcommand", args: []string{"skill", "nope"}, wantCode: exitUsage, wantStderr: `unknown subcommand "nope"`},
		{name: "skill install extra arg", args: []string{"skill", "install", "extra"}, wantCode: exitUsage, wantStderr: `unexpected positional argument "extra"`},
		{name: "skill install invalid agent", args: []string{"skill", "install", "--agent", "cursor"}, wantCode: exitUsage, wantStderr: `invalid agent "cursor"`},
		{name: "skill install global and root", args: []string{"skill", "install", "--global", "--root", dir}, wantCode: exitUsage, wantStderr: "--global and --root cannot be combined"},
		{name: "skill install empty root", args: []string{"skill", "install", "--root", " "}, wantCode: exitUsage, wantStderr: "--root directory cannot be empty"},
		{name: "skill install missing root", args: []string{"skill", "install", "--root", filepath.Join(dir, "missing")}, wantCode: exitErr, wantStderr: "invalid --root"},
		{name: "skill install root is file", args: []string{"skill", "install", "--root", docPath}, wantCode: exitErr, wantStderr: "not a directory"},
		{name: "help unknown", args: []string{"help", "nope"}, wantCode: exitUsage, wantStderr: `unknown help topic "nope"`},
		{name: "build help flag", args: []string{"build", "-h"}, wantCode: exitOK, wantStdout: "braid build", wantEmptyStderr: true},
		{name: "validate help flag", args: []string{"validate", "--help"}, wantCode: exitOK, wantStdout: "braid validate", wantEmptyStderr: true},
		{name: "build missing input", args: []string{"build"}, wantCode: exitUsage, wantStderr: "expected exactly 1 input"},
		{name: "build extra input", args: []string{"build", "a.md", "b.md"}, wantCode: exitUsage, wantStderr: "got 2"},
		{name: "build unknown flag", args: []string{"build", docPath, "--bogus"}, wantCode: exitUsage, wantStderr: "braid build: flag provided but not defined"},
		{name: "validate unknown flag", args: []string{"validate", docPath, "--bogus"}, wantCode: exitUsage, wantStderr: "braid validate: flag provided but not defined"},
		{name: "build trailing -o without value", args: []string{"build", docPath, "-o"}, wantCode: exitUsage, wantStderr: "braid build: flag needs an argument: -o"},
		{name: "build empty -o", args: []string{"build", docPath, "-o", "  "}, wantCode: exitUsage, wantStderr: "-o output path cannot be empty"},
		{name: "build empty --root", args: []string{"build", docPath, "--root", ""}, wantCode: exitUsage, wantStderr: "--root directory cannot be empty"},
		{name: "validate empty --root", args: []string{"validate", docPath, "--root", " "}, wantCode: exitUsage, wantStderr: "--root directory cannot be empty"},
		{name: "missing input file", args: []string{"validate", filepath.Join(dir, "nope.md")}, wantCode: exitErr, wantStderr: "stat input"},
		{name: "input under regular file parent", args: []string{"validate", filepath.Join(docPath, "child.md")}, wantCode: exitErr, wantStderr: "stat input"},
		{name: "input is directory", args: []string{"validate", dir}, wantCode: exitErr, wantStderr: "is a directory"},
		{name: "invalid --root", args: []string{"validate", docPath, "--root", filepath.Join(dir, "missing-root")}, wantCode: exitErr, wantStderr: "invalid --root"},
		{name: "invalid slug with traversal", args: []string{"validate", "foo..bar"}, wantCode: exitErr, wantStderr: "invalid slug"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			code := run(t.Context(), tc.args, &stdout, &stderr)
			if code != tc.wantCode {
				t.Errorf("code = %d, want %d; stdout=%q stderr=%q", code, tc.wantCode, stdout.String(), stderr.String())
			}
			if tc.wantStdout != "" && !strings.Contains(stdout.String(), tc.wantStdout) {
				t.Errorf("stdout = %q, want substring %q", stdout.String(), tc.wantStdout)
			}
			if tc.wantStderr != "" && !strings.Contains(stderr.String(), tc.wantStderr) {
				t.Errorf("stderr = %q, want substring %q", stderr.String(), tc.wantStderr)
			}
			if tc.wantEmptyStderr && stderr.Len() != 0 {
				t.Errorf("expected empty stderr, got %q", stderr.String())
			}
		})
	}
}

func TestBuildCanceledContext(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	docPath := filepath.Join(dir, "doc.md")
	writeFixtureFile(t, docPath, "---\ntitle: Cancel\n---\n\n## One\n\nHello.\n")

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	var stdout, stderr bytes.Buffer
	code := run(ctx, []string{"build", docPath}, &stdout, &stderr)
	if code != exitErr {
		t.Fatalf("code = %d, want %d", code, exitErr)
	}
	if !strings.Contains(stderr.String(), "context canceled") {
		t.Errorf("stderr = %q, want context canceled", stderr.String())
	}
}

func TestReorderFlags(t *testing.T) {
	t.Parallel()

	newFlagSet := func() *flag.FlagSet {
		fs := flag.NewFlagSet("test", flag.ContinueOnError)
		fs.String("o", "", "")
		fs.String("root", "", "")
		fs.Bool("global", false, "")
		return fs
	}

	cases := []struct {
		name    string
		args    []string
		want    []string
		wantErr bool
	}{
		{
			name: "flags after positional",
			args: []string{"doc.md", "-o", "out.html", "--root", "/repo"},
			want: []string{"-o", "out.html", "--root", "/repo", "doc.md"},
		},
		{
			name: "boolean flag does not consume following positional",
			args: []string{"--global", "doc.md", "-o", "out.html"},
			want: []string{"--global", "-o", "out.html", "doc.md"},
		},
		{
			name: "equals syntax mixed",
			args: []string{"doc.md", "--root=/repo", "-o=out.html"},
			want: []string{"--root=/repo", "-o=out.html", "doc.md"},
		},
		{
			name: "double dash preserves dash-prefixed filename",
			args: []string{"-o", "out.html", "--", "-weird.md"},
			want: []string{"-o", "out.html", "--", "-weird.md"},
		},
		{
			name:    "trailing value flag missing value",
			args:    []string{"doc.md", "-o"},
			wantErr: true,
		},
		{
			name: "help flag after positional",
			args: []string{"doc.md", "--help"},
			want: []string{"--help", "doc.md"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := reorderFlags(newFlagSet(), tc.args)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil (result: %v)", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("reorderFlags mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func initSyntheticRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o750); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	writeFixtureFile(t, filepath.Join(repo, "src", "hello.go"), "package src\n\nfunc Hello() {}\n")
	return repo
}

func writeFixtureFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("mkdir %q: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %q: %v", path, err)
	}
}

func readFixtureFile(t *testing.T, path string) string {
	t.Helper()
	//nolint:gosec // G304: test helper reads files created inside t.TempDir().
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %q: %v", path, err)
	}
	return string(data)
}

const minimalSnippetDoc = "---\ntitle: Synthetic Walkthrough\n---\n\n## Overview\n\n```snippet\nfile: src/hello.go\nlines: 1-3\n```\n"

func TestSkillPrintAndInstallWorkspace(t *testing.T) {
	// Print embedded skill to stdout.
	var stdout, stderr bytes.Buffer
	code := run(t.Context(), []string{"skill"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("braid skill exit code = %d, want %d; stderr:\n%s", code, exitOK, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("braid skill unexpected stderr:\n%s", stderr.String())
	}
	if stdout.String() != skill.Content() {
		t.Errorf("braid skill stdout does not match skill.Content()")
	}

	// Default install from a nested subdirectory lands at git repo root .agents/skills/braid/SKILL.md.
	repo := initSyntheticRepo(t)
	subDir := filepath.Join(repo, "pkg", "nested")
	if err := os.MkdirAll(subDir, 0o750); err != nil {
		t.Fatalf("mkdir subdir: %v", err)
	}
	t.Chdir(subDir)

	stdout.Reset()
	stderr.Reset()
	code = run(t.Context(), []string{"skill", "install"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("braid skill install exit code = %d, want %d; stderr:\n%s", code, exitOK, stderr.String())
	}
	wantAgy := filepath.Join(repo, ".agents", "skills", "braid", "SKILL.md")
	if got := readFixtureFile(t, wantAgy); got != skill.Content() {
		t.Errorf("installed workspace skill mismatch")
	}
	if !strings.Contains(stdout.String(), "installed skill (created): "+wantAgy) {
		t.Errorf("stdout = %q, want created status for %q", stdout.String(), wantAgy)
	}

	// Install for all agents in workspace writes both .agents and .claude (unchanged + created).
	stdout.Reset()
	stderr.Reset()
	code = run(t.Context(), []string{"skill", "install", "--agent", "all"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("braid skill install --agent all exit code = %d, want %d; stderr:\n%s", code, exitOK, stderr.String())
	}
	wantClaude := filepath.Join(repo, ".claude", "skills", "braid", "SKILL.md")
	if got := readFixtureFile(t, wantClaude); got != skill.Content() {
		t.Errorf("installed claude workspace skill mismatch")
	}
	if !strings.Contains(stdout.String(), "installed skill (unchanged): "+wantAgy) {
		t.Errorf("stdout = %q, want unchanged status for %q", stdout.String(), wantAgy)
	}
	if !strings.Contains(stdout.String(), "installed skill (created): "+wantClaude) {
		t.Errorf("stdout = %q, want created status for %q", stdout.String(), wantClaude)
	}
}

func TestSkillInstallGlobal(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)

	var stdout, stderr bytes.Buffer
	code := run(t.Context(), []string{"skill", "install", "--global", "--agent", "all"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("braid skill install --global --agent all exit code = %d, want %d; stderr:\n%s", code, exitOK, stderr.String())
	}

	wantPaths := []string{
		filepath.Join(fakeHome, ".gemini", "config", "skills", "braid", "SKILL.md"),
		filepath.Join(fakeHome, ".claude", "skills", "braid", "SKILL.md"),
		filepath.Join(fakeHome, ".agents", "skills", "braid", "SKILL.md"),
	}
	for _, p := range wantPaths {
		if got := readFixtureFile(t, p); got != skill.Content() {
			t.Errorf("global skill at %q does not match skill.Content()", p)
		}
	}
}

func TestVersionCommand(t *testing.T) {
	t.Parallel()

	for _, arg := range []string{"version", "-v", "--version"} {
		t.Run(arg, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			code := run(t.Context(), []string{arg}, &stdout, &stderr)
			if code != exitOK {
				t.Fatalf("code = %d, want %d; stderr=%q", code, exitOK, stderr.String())
			}
			if stderr.Len() != 0 {
				t.Errorf("unexpected stderr: %q", stderr.String())
			}
			got := stdout.String()
			ver, ok := strings.CutPrefix(got, "braid ")
			if !ok || !strings.HasSuffix(got, "\n") || strings.TrimSpace(ver) == "" {
				t.Errorf("stdout = %q, want %q with non-empty version", got, "braid <version>\\n")
			}
		})
	}
}

func TestResolveVersion(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		override string
		info     *debug.BuildInfo
		want     string
	}{
		{
			name:     "explicit ldflags override wins",
			override: " v0.1.0 ",
			info:     &debug.BuildInfo{Main: debug.Module{Version: "v0.0.9"}},
			want:     "v0.1.0",
		},
		{
			name: "tagged module version from go install",
			info: &debug.BuildInfo{Main: debug.Module{Version: "v0.1.0"}},
			want: "v0.1.0",
		},
		{
			name: "dirty tagged version",
			info: &debug.BuildInfo{Main: debug.Module{Version: "v0.1.0+dirty"}},
			want: "v0.1.0+dirty",
		},
		{
			name: "local VCS pseudo-version from Go 1.24+",
			info: &debug.BuildInfo{Main: debug.Module{Version: "v0.0.0-20261230083315-1d480487c82c+dirty"}},
			want: "v0.0.0-20261230083315-1d480487c82c+dirty",
		},
		{
			name: "devel build without VCS stamping falls back to dev",
			info: &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}},
			want: "dev",
		},
		{
			name: "empty module version falls back to dev",
			info: &debug.BuildInfo{},
			want: "dev",
		},
		{
			name: "nil build info falls back to dev",
			info: nil,
			want: "dev",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := resolveVersion(tc.override, tc.info); got != tc.want {
				t.Errorf("resolveVersion() = %q, want %q", got, tc.want)
			}
		})
	}
}
