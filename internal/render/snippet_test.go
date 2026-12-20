package render

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/vmarin93/braid/internal/resolver"
	"github.com/vmarin93/braid/internal/spec"
)

// Compile-time check that *resolver.FileResolver satisfies SnippetReader without an adapter.
var _ SnippetReader = (*resolver.FileResolver)(nil)

type fakeSnippetReader struct {
	slices map[string]resolver.SliceResult
	errs   map[string]error
	calls  []sliceCall
}

type sliceCall struct {
	relPath   string
	startLine int
	endLine   int
}

func (f *fakeSnippetReader) ReadSlice(relPath string, startLine, endLine int) (resolver.SliceResult, error) {
	f.calls = append(f.calls, sliceCall{
		relPath:   relPath,
		startLine: startLine,
		endLine:   endLine,
	})
	if err, ok := f.errs[relPath]; ok {
		return resolver.SliceResult{}, err
	}
	if res, ok := f.slices[relPath]; ok {
		return res, nil
	}
	return resolver.SliceResult{}, fmt.Errorf("snippet file %q not found: %w", relPath, os.ErrNotExist)
}

func TestRenderSnippetExpandedWithHighlights(t *testing.T) {
	t.Parallel()

	reader := &fakeSnippetReader{
		slices: map[string]resolver.SliceResult{
			"testdata/sample-src/invoice.go": {
				Path:       "testdata/sample-src/invoice.go",
				Filename:   "invoice.go",
				StartLine:  54,
				EndLine:    58,
				TotalLines: 81,
				Content: strings.Join([]string{
					"for _, item := range items {",
					"\tgross := item.UnitPriceCents * item.Qty",
					"\tdiscount := roundHalfUpBP(gross, discountBP)",
					"\tnet := gross - discount",
					"\ttax := roundHalfUpBP(net, item.TaxRateBP)",
				}, "\n"),
			},
		},
	}

	block := &spec.SnippetBlock{
		BlockIndex: 4,
		SourceLine: 86,
		Title:      "Per-line discount-before-tax loop",
		File:       "testdata/sample-src/invoice.go",
		Lines:      "54-58",
		StartLine:  54,
		EndLine:    58,
		Highlight:  []int{58, 55, 56},
	}

	gotHTML, valErrs, err := RenderSnippet(block, reader)
	if err != nil {
		t.Fatalf("RenderSnippet() unexpected error: %v", err)
	}
	if len(valErrs) > 0 {
		t.Fatalf("RenderSnippet() unexpected validation errors: %v", valErrs)
	}

	wantCalls := []sliceCall{{
		relPath:   "testdata/sample-src/invoice.go",
		startLine: 54,
		endLine:   58,
	}}
	if diff := cmp.Diff(wantCalls, reader.calls, cmp.AllowUnexported(sliceCall{})); diff != "" {
		t.Errorf("ReadSlice calls mismatch (-want +got):\n%s", diff)
	}

	out := string(gotHTML)

	for _, want := range []string{
		`<figure class="braid-snippet">`,
		`<figcaption class="braid-snippet-header">`,
		`<span class="braid-snippet-title">Per-line discount-before-tax loop</span>`,
		`<code class="braid-snippet-path">testdata/sample-src/invoice.go</code>`,
		`<span class="braid-snippet-lines">L54–58</span>`,
		`<pre class="chroma" role="region" aria-label="Per-line discount-before-tax loop (testdata/sample-src/invoice.go, lines 54-58)" tabindex="0"><code>`,
		`<span class="line"><span class="ln">54</span>`,
		`<span class="line hl"><span class="ln">55</span>`,
		`<span class="line hl"><span class="ln">56</span>`,
		`<span class="line"><span class="ln">57</span>`,
		`<span class="line hl"><span class="ln">58</span>`,
		`class="k">for</span>`,
		`</figure>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered HTML missing %q\nfull output:\n%s", want, out)
		}
	}

	for _, forbidden := range []string{
		"<details",
		"<script",
		"style=",
		"onclick=",
	} {
		if strings.Contains(strings.ToLower(out), forbidden) {
			t.Errorf("rendered HTML unexpectedly contains %q\nfull output:\n%s", forbidden, out)
		}
	}
}

func TestRenderSnippetCollapsedSingleLine(t *testing.T) {
	t.Parallel()

	reader := &fakeSnippetReader{
		slices: map[string]resolver.SliceResult{
			"src/math.go": {
				Path:       "src/math.go",
				Filename:   "math.go",
				StartLine:  80,
				EndLine:    80,
				TotalLines: 81,
				Content:    "return (amount*rateBP + 5000) / 10000",
			},
		},
	}

	block := &spec.SnippetBlock{
		BlockIndex: 8,
		SourceLine: 136,
		Title:      "Half-up rounding formula",
		File:       "src/math.go",
		Lines:      "80",
		StartLine:  80,
		EndLine:    80,
		Highlight:  []int{80},
		Collapsed:  true,
	}

	gotHTML, valErrs, err := RenderSnippet(block, reader)
	if err != nil {
		t.Fatalf("RenderSnippet() unexpected error: %v", err)
	}
	if len(valErrs) > 0 {
		t.Fatalf("RenderSnippet() unexpected validation errors: %v", valErrs)
	}

	out := string(gotHTML)
	for _, want := range []string{
		`<details class="braid-snippet braid-snippet-collapsible">`,
		`<summary class="braid-snippet-header">`,
		`<span class="braid-snippet-title">Half-up rounding formula</span>`,
		`<span class="braid-snippet-lines">L80</span>`,
		`aria-label="Half-up rounding formula (src/math.go, line 80)"`,
		`<span class="line hl"><span class="ln">80</span>`,
		`</details>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered HTML missing %q\nfull output:\n%s", want, out)
		}
	}

	if strings.Contains(out, "<figure") {
		t.Errorf("collapsed snippet should render <details>, not <figure>:\n%s", out)
	}
	if strings.Contains(strings.ToLower(out), "style=") {
		t.Errorf("collapsed snippet unexpectedly contains inline style:\n%s", out)
	}
}

func TestRenderSnippetUntitledAndFallbackLexerEscaping(t *testing.T) {
	t.Parallel()

	reader := &fakeSnippetReader{
		slices: map[string]resolver.SliceResult{
			`notes/quirk"<b>.unknownext`: {
				Path:       `notes/quirk"<b>.unknownext`,
				Filename:   `quirk"<b>.unknownext`,
				StartLine:  10,
				EndLine:    11,
				TotalLines: 20,
				Content:    "<script>alert(1)</script>\nplain line",
			},
		},
	}

	block := &spec.SnippetBlock{
		BlockIndex: 1,
		SourceLine: 5,
		File:       `notes/quirk"<b>.unknownext`,
		Lines:      "10-11",
		StartLine:  10,
		EndLine:    11,
		Highlight:  []int{10},
	}

	gotHTML, valErrs, err := RenderSnippet(block, reader)
	if err != nil {
		t.Fatalf("RenderSnippet() unexpected error: %v", err)
	}
	if len(valErrs) > 0 {
		t.Fatalf("RenderSnippet() unexpected validation errors: %v", valErrs)
	}

	out := string(gotHTML)
	if strings.Contains(out, "braid-snippet-title") {
		t.Errorf("untitled snippet should omit title span:\n%s", out)
	}
	if strings.Contains(strings.ToLower(out), "<script") {
		t.Errorf("rendered HTML contains unescaped <script>:\n%s", out)
	}
	if strings.Contains(out, `<b>`) {
		t.Errorf("rendered HTML contains unescaped path HTML:\n%s", out)
	}

	for _, want := range []string{
		`aria-label="Code snippet: notes/quirk&#34;&lt;b&gt;.unknownext, lines 10-11"`,
		`<code class="braid-snippet-path">notes/quirk&#34;&lt;b&gt;.unknownext</code>`,
		`<span class="line hl"><span class="ln">10</span>`,
		`&lt;script&gt;alert(1)&lt;/script&gt;`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered HTML missing %q\nfull output:\n%s", want, out)
		}
	}
}

func TestRenderSnippetEscapesTitle(t *testing.T) {
	t.Parallel()

	reader := &fakeSnippetReader{
		slices: map[string]resolver.SliceResult{
			"main.go": {
				Path:       "main.go",
				Filename:   "main.go",
				StartLine:  1,
				EndLine:    1,
				TotalLines: 1,
				Content:    "package main",
			},
		},
	}

	block := &spec.SnippetBlock{
		Title:     `<img src=x onerror="alert(1)">`,
		File:      "main.go",
		Lines:     "1",
		StartLine: 1,
		EndLine:   1,
	}

	gotHTML, valErrs, err := RenderSnippet(block, reader)
	if err != nil {
		t.Fatalf("RenderSnippet() unexpected error: %v", err)
	}
	if len(valErrs) > 0 {
		t.Fatalf("RenderSnippet() unexpected validation errors: %v", valErrs)
	}

	out := string(gotHTML)
	if strings.Contains(out, "<img") {
		t.Errorf("rendered HTML contains unescaped title markup:\n%s", out)
	}
	if !strings.Contains(out, `&lt;img src=x onerror=&#34;alert(1)&#34;&gt;`) {
		t.Errorf("rendered HTML missing escaped title:\n%s", out)
	}
}

func TestRenderSnippetNilReaderReturnsValidationError(t *testing.T) {
	t.Parallel()

	block := &spec.SnippetBlock{
		BlockIndex: 2,
		SourceLine: 30,
		File:       "main.go",
		Lines:      "1-5",
		StartLine:  1,
		EndLine:    5,
	}

	gotHTML, valErrs, err := RenderSnippet(block, nil)
	if err != nil {
		t.Fatalf("RenderSnippet(nil reader) unexpected error: %v", err)
	}
	if gotHTML != "" {
		t.Errorf("RenderSnippet(nil reader) HTML = %q, want empty", gotHTML)
	}

	want := []spec.ValidationError{{
		BlockIndex: 2,
		BlockType:  "snippet",
		Line:       30,
		Message:    "cannot resolve snippet without a repository root",
		Hint:       "run inside a git repository or pass --root to point at the repository root",
	}}
	if diff := cmp.Diff(want, valErrs); diff != "" {
		t.Errorf("validation errors mismatch (-want +got):\n%s", diff)
	}

	// Typed-nil and zero-value *resolver.FileResolver must report the same root error
	// instead of falling through to ErrInvalidPath.
	for _, tc := range []struct {
		name   string
		reader SnippetReader
	}{
		{name: "typed nil FileResolver", reader: (*resolver.FileResolver)(nil)},
		{name: "zero-value FileResolver", reader: &resolver.FileResolver{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			gotHTML, gotErrs, gotErr := RenderSnippet(block, tc.reader)
			if gotErr != nil {
				t.Fatalf("RenderSnippet(%s) unexpected error: %v", tc.name, gotErr)
			}
			if gotHTML != "" {
				t.Errorf("RenderSnippet(%s) HTML = %q, want empty", tc.name, gotHTML)
			}
			if diff := cmp.Diff(want, gotErrs); diff != "" {
				t.Errorf("RenderSnippet(%s) validation errors mismatch (-want +got):\n%s", tc.name, diff)
			}
		})
	}
}

func TestRenderSnippetPreservesBlankLinesAndBareCR(t *testing.T) {
	t.Parallel()

	t.Run("single blank line renders one highlighted row", func(t *testing.T) {
		t.Parallel()

		reader := &fakeSnippetReader{
			slices: map[string]resolver.SliceResult{
				"blank.txt": {
					Path:       "blank.txt",
					Filename:   "blank.txt",
					StartLine:  1,
					EndLine:    1,
					TotalLines: 1,
					Content:    "",
				},
			},
		}
		block := &spec.SnippetBlock{
			File:      "blank.txt",
			Lines:     "1",
			StartLine: 1,
			EndLine:   1,
			Highlight: []int{1},
		}

		gotHTML, valErrs, err := RenderSnippet(block, reader)
		if err != nil || len(valErrs) > 0 {
			t.Fatalf("RenderSnippet() unexpected error=%v valErrs=%v", err, valErrs)
		}
		out := string(gotHTML)
		if gotCount := strings.Count(out, `<span class="ln">`); gotCount != 1 {
			t.Errorf("line count = %d, want 1\noutput:\n%s", gotCount, out)
		}
		if !strings.Contains(out, `<span class="line hl"><span class="ln">1</span>`) {
			t.Errorf("missing highlighted line 1\noutput:\n%s", out)
		}
	})

	t.Run("trailing blank line preserves line count and highlight", func(t *testing.T) {
		t.Parallel()

		reader := &fakeSnippetReader{
			slices: map[string]resolver.SliceResult{
				"trailing.go": {
					Path:       "trailing.go",
					Filename:   "trailing.go",
					StartLine:  10,
					EndLine:    12,
					TotalLines: 20,
					Content:    "line10\nline11\n",
				},
			},
		}
		block := &spec.SnippetBlock{
			File:      "trailing.go",
			Lines:     "10-12",
			StartLine: 10,
			EndLine:   12,
			Highlight: []int{12},
		}

		gotHTML, valErrs, err := RenderSnippet(block, reader)
		if err != nil || len(valErrs) > 0 {
			t.Fatalf("RenderSnippet() unexpected error=%v valErrs=%v", err, valErrs)
		}
		out := string(gotHTML)
		if gotCount := strings.Count(out, `<span class="ln">`); gotCount != 3 {
			t.Errorf("line count = %d, want 3\noutput:\n%s", gotCount, out)
		}
		for _, want := range []string{
			`<span class="line"><span class="ln">10</span>`,
			`<span class="line"><span class="ln">11</span>`,
			`<span class="line hl"><span class="ln">12</span>`,
		} {
			if !strings.Contains(out, want) {
				t.Errorf("rendered HTML missing %q\noutput:\n%s", want, out)
			}
		}
	})

	t.Run("bare CR does not fabricate extra line numbers or shift highlights", func(t *testing.T) {
		t.Parallel()

		reader := &fakeSnippetReader{
			slices: map[string]resolver.SliceResult{
				"cr.go": {
					Path:       "cr.go",
					Filename:   "cr.go",
					StartLine:  1,
					EndLine:    2,
					TotalLines: 2,
					Content:    "a\rb\nc",
				},
			},
		}
		block := &spec.SnippetBlock{
			File:      "cr.go",
			Lines:     "1-2",
			StartLine: 1,
			EndLine:   2,
			Highlight: []int{2},
		}

		gotHTML, valErrs, err := RenderSnippet(block, reader)
		if err != nil || len(valErrs) > 0 {
			t.Fatalf("RenderSnippet() unexpected error=%v valErrs=%v", err, valErrs)
		}
		out := string(gotHTML)
		if gotCount := strings.Count(out, `<span class="ln">`); gotCount != 2 {
			t.Errorf("line count = %d, want 2\noutput:\n%s", gotCount, out)
		}
		if !strings.Contains(out, `<span class="line hl"><span class="ln">2</span>`) {
			t.Errorf("missing highlighted line 2\noutput:\n%s", out)
		}
	})
}

func TestRenderSnippetMapsAuthorFixableErrorsToValidationErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		readErr     error
		wantMessage string
		wantHint    string
	}{
		{
			name:        "file not found",
			readErr:     fmt.Errorf("snippet file %q not found: %w", "missing.go", os.ErrNotExist),
			wantMessage: `snippet file "missing.go" not found`,
			wantHint:    "verify the repository-relative path in file",
		},
		{
			name:        "absolute path",
			readErr:     fmt.Errorf("%w: %q", resolver.ErrAbsolutePath, "/etc/passwd"),
			wantMessage: `snippet path must be relative to repository root: "/etc/passwd"`,
			wantHint:    "use a path relative to the repository root instead of an absolute path",
		},
		{
			name:        "absolute path inside root surfaces relative try hint without duplication",
			readErr:     fmt.Errorf("%w: %q (try %q)", resolver.ErrAbsolutePath, "/repo/src/unix.go", "src/unix.go"),
			wantMessage: `snippet path must be relative to repository root: "/repo/src/unix.go"`,
			wantHint:    `try "src/unix.go"`,
		},
		{
			name:        "path escapes root",
			readErr:     fmt.Errorf("%w: %q", resolver.ErrPathEscapesRoot, "../secret.txt"),
			wantMessage: `path escapes repository root: "../secret.txt"`,
			wantHint:    "reference a regular file inside the repository root (outside .git)",
		},
		{
			name:        "symlink not allowed",
			readErr:     fmt.Errorf("%w: %q", resolver.ErrSymlinkNotAllowed, "link.go"),
			wantMessage: `symlinks are not allowed in snippet paths: "link.go"`,
			wantHint:    "reference the target file directly instead of a symlink",
		},
		{
			name:        "invalid path",
			readErr:     fmt.Errorf("%w: snippet path is empty", resolver.ErrInvalidPath),
			wantMessage: "invalid path: snippet path is empty",
			wantHint:    "set file to a valid repository-relative file path",
		},
		{
			name:        "invalid line range",
			readErr:     fmt.Errorf("%w: start line 0 must be >= 1", resolver.ErrInvalidLineRange),
			wantMessage: "invalid line range: start line 0 must be >= 1",
			wantHint:    `use a 1-based line or ascending range like "42" or "42-78"`,
		},
		{
			name:        "line out of range",
			readErr:     fmt.Errorf("%w: requested lines 54-99 of %q, but file only has 81 lines", resolver.ErrLineOutOfRange, "invoice.go"),
			wantMessage: `line range exceeds file length: requested lines 54-99 of "invoice.go", but file only has 81 lines`,
			wantHint:    "adjust lines to fit within the file's actual line count",
		},
		{
			name:        "not regular file",
			readErr:     fmt.Errorf("%w: %q is a directory", resolver.ErrNotRegularFile, "internal"),
			wantMessage: `snippet path is not a regular file: "internal" is a directory`,
			wantHint:    "set file to a regular source file, not a directory or special file",
		},
		{
			name:        "binary file",
			readErr:     fmt.Errorf("%w: %q contains NUL bytes", resolver.ErrBinaryFile, "logo.png"),
			wantMessage: `snippet file appears to be binary: "logo.png" contains NUL bytes`,
			wantHint:    "reference a UTF-8 text source file instead of a binary file",
		},
		{
			name:        "file too large",
			readErr:     fmt.Errorf("%w: %q exceeds 5242880 bytes", resolver.ErrFileTooLarge, "dump.sql"),
			wantMessage: `snippet file exceeds maximum allowed size: "dump.sql" exceeds 5242880 bytes`,
			wantHint:    "reference a smaller text source file",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			file := "missing.go"
			reader := &fakeSnippetReader{
				errs: map[string]error{file: tc.readErr},
			}
			block := &spec.SnippetBlock{
				BlockIndex: 3,
				SourceLine: 42,
				File:       file,
				Lines:      "1-10",
				StartLine:  1,
				EndLine:    10,
			}

			gotHTML, valErrs, err := RenderSnippet(block, reader)
			if err != nil {
				t.Fatalf("RenderSnippet() unexpected runtime error: %v", err)
			}
			if gotHTML != "" {
				t.Errorf("RenderSnippet() HTML = %q, want empty", gotHTML)
			}

			want := []spec.ValidationError{{
				BlockIndex: 3,
				BlockType:  "snippet",
				Line:       42,
				Message:    tc.wantMessage,
				Hint:       tc.wantHint,
			}}
			if diff := cmp.Diff(want, valErrs); diff != "" {
				t.Errorf("validation errors mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestRenderSnippetRuntimeErrors(t *testing.T) {
	t.Parallel()

	t.Run("nil block", func(t *testing.T) {
		t.Parallel()

		gotHTML, valErrs, err := RenderSnippet(nil, &fakeSnippetReader{})
		if err == nil {
			t.Fatal("RenderSnippet(nil) expected runtime error, got nil")
		}
		if gotHTML != "" || len(valErrs) > 0 {
			t.Errorf("RenderSnippet(nil) got html=%q valErrs=%v, want empty", gotHTML, valErrs)
		}
	})

	t.Run("permission denied is runtime error", func(t *testing.T) {
		t.Parallel()

		permErr := fmt.Errorf("open snippet file %q: %w", "secret.go", os.ErrPermission)
		reader := &fakeSnippetReader{
			errs: map[string]error{"secret.go": permErr},
		}
		block := &spec.SnippetBlock{
			BlockIndex: 1,
			SourceLine: 10,
			File:       "secret.go",
			Lines:      "1-5",
			StartLine:  1,
			EndLine:    5,
		}

		gotHTML, valErrs, err := RenderSnippet(block, reader)
		if !errors.Is(err, os.ErrPermission) {
			t.Fatalf("RenderSnippet() error = %v, want os.ErrPermission", err)
		}
		if gotHTML != "" {
			t.Errorf("RenderSnippet() HTML = %q, want empty", gotHTML)
		}
		if len(valErrs) > 0 {
			t.Errorf("RenderSnippet() valErrs = %v, want empty", valErrs)
		}
	})
}

func TestBuildHighlightRanges(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input []int
		want  [][2]int
	}{
		{
			name:  "empty",
			input: nil,
			want:  nil,
		},
		{
			name:  "single",
			input: []int{42},
			want:  [][2]int{{42, 42}},
		},
		{
			name:  "unsorted with contiguous runs and duplicates",
			input: []int{69, 59, 61, 60, 59, 71},
			want:  [][2]int{{59, 61}, {69, 69}, {71, 71}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			orig := append([]int(nil), tc.input...)
			got := buildHighlightRanges(tc.input)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("buildHighlightRanges(%v) mismatch (-want +got):\n%s", tc.input, diff)
			}
			if diff := cmp.Diff(orig, tc.input); diff != "" {
				t.Errorf("buildHighlightRanges mutated input (-want +got):\n%s", diff)
			}
		})
	}
}
