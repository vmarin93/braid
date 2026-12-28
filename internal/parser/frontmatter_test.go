package parser

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/vmarin93/braid/internal/spec"
)

func TestSplitFrontmatterValid(t *testing.T) {
	tests := []struct {
		name string
		src  []byte
		want FrontmatterResult
	}{
		{
			name: "empty input",
			src:  nil,
			want: FrontmatterResult{
				BodyStartLine: 1,
			},
		},
		{
			name: "no frontmatter plain markdown",
			src:  []byte("# Title\n\nBody text.\n"),
			want: FrontmatterResult{
				Body:          []byte("# Title\n\nBody text.\n"),
				BodyStartLine: 1,
			},
		},
		{
			name: "leading blank line before dashes is not frontmatter",
			src:  []byte("\n---\nnot frontmatter\n"),
			want: FrontmatterResult{
				Body:          []byte("\n---\nnot frontmatter\n"),
				BodyStartLine: 1,
			},
		},
		{
			name: "four dashes on line 1 is not frontmatter",
			src:  []byte("----\nbody\n"),
			want: FrontmatterResult{
				Body:          []byte("----\nbody\n"),
				BodyStartLine: 1,
			},
		},
		{
			name: "full frontmatter with normalized accent and metric tones",
			src: []byte(strings.Join([]string{
				"---",
				"title: Invoice Guide",
				"subtitle: Cent-exact billing",
				"accent: GREEN",
				"metrics:",
				"  - label: Size",
				"    value: 81 LOC",
				"  - label: Speed",
				"    value: Fast",
				"    tone: POSITIVE",
				"---",
				"",
				"## Overview",
			}, "\n")),
			want: FrontmatterResult{
				Frontmatter: spec.Frontmatter{
					Title:    "Invoice Guide",
					Subtitle: "Cent-exact billing",
					Accent:   spec.AccentColorGreen,
					Metrics: []spec.Metric{
						{Label: "Size", Value: "81 LOC", Tone: spec.MetricToneNeutral},
						{Label: "Speed", Value: "Fast", Tone: spec.MetricTonePositive},
					},
				},
				Body:          []byte("\n## Overview"),
				BodyStartLine: 12,
			},
		},
		{
			name: "empty frontmatter at EOF",
			src:  []byte("---\n---"),
			want: FrontmatterResult{
				BodyStartLine: 3,
			},
		},
		{
			name: "comment-only frontmatter with body",
			src:  []byte("---\n# optional metadata\n---\nBody\n"),
			want: FrontmatterResult{
				Body:          []byte("Body\n"),
				BodyStartLine: 4,
			},
		},
		{
			name: "UTF-8 BOM, CRLF, and trailing horizontal whitespace on delimiters",
			src:  append([]byte{0xEF, 0xBB, 0xBF}, []byte("---  \t\r\ntitle: CRLF Test\r\n--- \r\n## Start\r\n")...),
			want: FrontmatterResult{
				Frontmatter: spec.Frontmatter{
					Title: "CRLF Test",
				},
				Body:          []byte("## Start\r\n"),
				BodyStartLine: 4,
			},
		},
		{
			name: "indented dashes inside YAML block scalar do not close frontmatter",
			src: []byte(strings.Join([]string{
				"---",
				"title: Block Scalar",
				"subtitle: |",
				"  First line",
				"  ---",
				"  Second line",
				"---",
				"## Chapter 1",
			}, "\n")),
			want: FrontmatterResult{
				Frontmatter: spec.Frontmatter{
					Title:    "Block Scalar",
					Subtitle: "First line\n---\nSecond line\n",
				},
				Body:          []byte("## Chapter 1"),
				BodyStartLine: 8,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, errs := SplitFrontmatter(tc.src)
			if len(errs) != 0 {
				t.Fatalf("unexpected validation errors: %v", errs)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("SplitFrontmatter() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestSplitFrontmatterErrors(t *testing.T) {
	tests := []struct {
		name     string
		src      []byte
		wantRes  FrontmatterResult
		wantErrs []spec.ValidationError
	}{
		{
			name:    "NUL byte in document rejected",
			src:     []byte("# Hello\x00World\n"),
			wantRes: FrontmatterResult{},
			wantErrs: []spec.ValidationError{{
				Message: "document contains NUL bytes",
				Hint:    "provide a UTF-8 text Markdown file without binary NUL bytes",
			}},
		},
		{
			name:    "invalid UTF-8 in document rejected",
			src:     []byte{0xff, 0xfe, '#', ' ', 'H', 'i', '\n'},
			wantRes: FrontmatterResult{},
			wantErrs: []spec.ValidationError{{
				Message: "document is not valid UTF-8 text",
				Hint:    "save the Markdown source file as valid UTF-8",
			}},
		},
		{
			name:    "only opening delimiter without newline",
			src:     []byte("---"),
			wantRes: FrontmatterResult{},
			wantErrs: []spec.ValidationError{{
				BlockType: "frontmatter",
				Line:      1,
				Message:   "unterminated frontmatter",
				Hint:      "add a closing --- line after the YAML frontmatter",
			}},
		},
		{
			name:    "unterminated frontmatter returns early with nil body",
			src:     []byte("---\ntitle: Oops\n## Chapter 1\n"),
			wantRes: FrontmatterResult{},
			wantErrs: []spec.ValidationError{{
				BlockType: "frontmatter",
				Line:      1,
				Message:   "unterminated frontmatter",
				Hint:      "add a closing --- line after the YAML frontmatter",
			}},
		},
		{
			name:    "indented closing delimiter is rejected as unterminated",
			src:     []byte("---\ntitle: Indented Close\n  ---\nBody\n"),
			wantRes: FrontmatterResult{},
			wantErrs: []spec.ValidationError{{
				BlockType: "frontmatter",
				Line:      1,
				Message:   "unterminated frontmatter",
				Hint:      "add a closing --- line after the YAML frontmatter",
			}},
		},
		{
			name: "multiple unknown YAML fields report shifted file lines and preserve body",
			src: []byte(strings.Join([]string{
				"---",
				"titel: Typo",
				"subtitle: Valid",
				"author: Unknown",
				"---",
				"## Still Parsed",
			}, "\n")),
			wantRes: FrontmatterResult{
				Body:          []byte("## Still Parsed"),
				BodyStartLine: 6,
			},
			wantErrs: []spec.ValidationError{
				{
					BlockType: "frontmatter",
					Line:      2,
					Message:   "field titel not found in type spec.Frontmatter",
					Hint:      "allowed frontmatter fields: title, subtitle, accent, metrics (metric fields: label, value, tone)",
				},
				{
					BlockType: "frontmatter",
					Line:      4,
					Message:   "field author not found in type spec.Frontmatter",
					Hint:      "allowed frontmatter fields: title, subtitle, accent, metrics (metric fields: label, value, tone)",
				},
			},
		},
		{
			name: "non-mapping YAML root reports line 2 and preserves body",
			src:  []byte("---\n- one\n- two\n---\nBody\n"),
			wantRes: FrontmatterResult{
				Body:          []byte("Body\n"),
				BodyStartLine: 5,
			},
			wantErrs: []spec.ValidationError{{
				BlockType: "frontmatter",
				Line:      2,
				Message:   "cannot unmarshal !!seq into spec.Frontmatter",
				Hint:      "check YAML field types (frontmatter expects a YAML mapping matching its schema)",
			}},
		},
		{
			name: "YAML syntax error shifts line number and preserves body",
			src: []byte(strings.Join([]string{
				"---",
				"title: Ok",
				"  bad: indent",
				"---",
				"Body",
			}, "\n")),
			wantRes: FrontmatterResult{
				Body:          []byte("Body"),
				BodyStartLine: 5,
			},
			wantErrs: []spec.ValidationError{{
				BlockType: "frontmatter",
				Line:      3,
				Message:   "invalid YAML: mapping values are not allowed in this context",
				Hint:      "fix YAML syntax in frontmatter (check indentation, colons, and quotes)",
			}},
		},
		{
			name: "second YAML document inside frontmatter is rejected",
			src:  []byte("---\ntitle: First\n...\ntitle: Second\n---\nBody\n"),
			wantRes: FrontmatterResult{
				Body:          []byte("Body\n"),
				BodyStartLine: 6,
			},
			wantErrs: []spec.ValidationError{{
				BlockType: "frontmatter",
				Line:      1,
				Message:   "frontmatter must contain a single YAML mapping",
				Hint:      "remove extra YAML document separators (such as '...') inside frontmatter",
			}},
		},
		{
			name: "Frontmatter.Validate errors stamp line 1 and preserve body",
			src: []byte(strings.Join([]string{
				"---",
				"title: Metrics Check",
				"metrics:",
				"  - label: Size",
				"    value: 81 LOC",
				"    tone: purple",
				"  - label: \"\"",
				"    value: \"\"",
				"---",
				"## Next",
			}, "\n")),
			wantRes: FrontmatterResult{
				Frontmatter: spec.Frontmatter{
					Title: "Metrics Check",
					Metrics: []spec.Metric{
						{Label: "Size", Value: "81 LOC", Tone: "purple"},
						{Label: "", Value: "", Tone: spec.MetricToneNeutral},
					},
				},
				Body:          []byte("## Next"),
				BodyStartLine: 10,
			},
			wantErrs: []spec.ValidationError{
				{
					BlockType: "frontmatter",
					Line:      1,
					Message:   `metric #1: invalid metric tone "purple"`,
					Hint:      "allowed: neutral, positive, warning, danger (or omit for neutral)",
				},
				{
					BlockType: "frontmatter",
					Line:      1,
					Message:   "metric #2: label is required",
					Hint:      "add a short label to metric #2",
				},
				{
					BlockType: "frontmatter",
					Line:      1,
					Message:   "metric #2: value is required",
					Hint:      "add a display value to metric #2",
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotRes, gotErrs := SplitFrontmatter(tc.src)
			if diff := cmp.Diff(tc.wantRes, gotRes); diff != "" {
				t.Errorf("FrontmatterResult mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantErrs, gotErrs); diff != "" {
				t.Errorf("ValidationErrors mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestSplitFrontmatterGoldenSample(t *testing.T) {
	src, err := os.ReadFile("../../testdata/sample-explainer.md")
	if err != nil {
		t.Fatalf("read sample explainer: %v", err)
	}

	got, errs := SplitFrontmatter(src)
	if len(errs) != 0 {
		t.Fatalf("unexpected validation errors: %v", errs)
	}

	wantFM := spec.Frontmatter{
		Title:    "Invoice Calculator Walkthrough",
		Subtitle: "Cent-exact billing math, per-line VAT rounding, and retry idempotency in invoice.go",
		Metrics: []spec.Metric{
			{Label: "Source Size", Value: "81 LOC", Tone: spec.MetricToneNeutral},
			{Label: "Arithmetic", Value: "Integer Cents", Tone: spec.MetricTonePositive},
			{Label: "Rounding Drift", Value: "±1¢ / line", Tone: spec.MetricToneWarning},
			{Label: "Concurrency", Value: "Not Thread-Safe", Tone: spec.MetricToneDanger},
		},
	}

	if diff := cmp.Diff(wantFM, got.Frontmatter); diff != "" {
		t.Errorf("Frontmatter mismatch (-want +got):\n%s", diff)
	}
	if got.BodyStartLine != 18 {
		t.Errorf("BodyStartLine = %d, want 18", got.BodyStartLine)
	}
	if !bytes.HasPrefix(got.Body, []byte("\n`testdata/sample-src/invoice.go`")) {
		t.Errorf("Body prefix mismatch, got %q", got.Body[:min(len(got.Body), 40)])
	}
}
