package spec_test

import (
	"math"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/vmarin93/braid/internal/spec"
)

func TestNodeBlockTypes(t *testing.T) {
	tests := []struct {
		node spec.Node
		want string
	}{
		{node: &spec.MarkdownBlock{}, want: "markdown"},
		{node: &spec.DiagramBlock{}, want: "d2"},
		{node: &spec.ChartBlock{}, want: "chart"},
		{node: &spec.CardsBlock{}, want: "cards"},
		{node: &spec.StepsBlock{}, want: "steps"},
		{node: &spec.CalloutBlock{}, want: "callout"},
		{node: &spec.SnippetBlock{}, want: "snippet"},
	}

	for _, tc := range tests {
		if got := tc.node.BlockType(); got != tc.want {
			t.Errorf("%T.BlockType() = %q, want %q", tc.node, got, tc.want)
		}
	}
}

func TestFrontmatterValidate(t *testing.T) {
	tests := []struct {
		name      string
		fm        spec.Frontmatter
		wantTones []spec.MetricTone
		wantErrs  []spec.ValidationError
	}{
		{
			name: "empty frontmatter is valid",
			fm:   spec.Frontmatter{},
		},
		{
			name: "defaults omitted tone to neutral and normalizes case",
			fm: spec.Frontmatter{
				Title: "Invoice Walkthrough",
				Metrics: []spec.Metric{
					{Label: "Size", Value: "81 LOC"},
					{Label: "Drift", Value: "±1¢", Tone: "  WARNING "},
				},
			},
			wantTones: []spec.MetricTone{spec.MetricToneNeutral, spec.MetricToneWarning},
		},
		{
			name: "collects all errors across metrics in one pass",
			fm: spec.Frontmatter{
				Metrics: []spec.Metric{
					{Label: " ", Value: "", Tone: "loud"},
					{Label: "Concurrency", Value: "Unsafe", Tone: spec.MetricToneDanger},
				},
			},
			wantTones: []spec.MetricTone{"loud", spec.MetricToneDanger},
			wantErrs: []spec.ValidationError{
				{
					BlockType: "frontmatter",
					Message:   "metric #1: label is required",
					Hint:      "add a short label to metric #1",
				},
				{
					BlockType: "frontmatter",
					Message:   "metric #1: value is required",
					Hint:      "add a display value to metric #1",
				},
				{
					BlockType: "frontmatter",
					Message:   `metric #1: invalid metric tone "loud" (allowed: neutral, positive, warning, danger)`,
					Hint:      "omit tone to default to neutral",
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fm := tc.fm
			gotErrs := fm.Validate()
			if diff := cmp.Diff(tc.wantErrs, gotErrs); diff != "" {
				t.Errorf("Frontmatter.Validate() mismatch (-want +got):\n%s", diff)
			}

			if len(tc.wantTones) > 0 {
				gotTones := make([]spec.MetricTone, len(fm.Metrics))
				for i, m := range fm.Metrics {
					gotTones[i] = m.Tone
				}
				if diff := cmp.Diff(tc.wantTones, gotTones); diff != "" {
					t.Errorf("normalized Metric.Tone mismatch (-want +got):\n%s", diff)
				}
			}
		})
	}
}

func TestParseLineRange(t *testing.T) {
	tests := []struct {
		name      string
		raw       string
		wantStart int
		wantEnd   int
		wantErr   bool
	}{
		{name: "single line", raw: "42", wantStart: 42, wantEnd: 42},
		{name: "inclusive range", raw: "54-72", wantStart: 54, wantEnd: 72},
		{name: "same start and end", raw: "10-10", wantStart: 10, wantEnd: 10},
		{name: "trims surrounding whitespace", raw: " 12 - 20 ", wantStart: 12, wantEnd: 20},
		{name: "empty string", raw: "", wantErr: true},
		{name: "whitespace only", raw: "   ", wantErr: true},
		{name: "zero line", raw: "0", wantErr: true},
		{name: "zero start in range", raw: "0-5", wantErr: true},
		{name: "negative line", raw: "-5", wantErr: true},
		{name: "missing end", raw: "5-", wantErr: true},
		{name: "extra dashes", raw: "1-2-3", wantErr: true},
		{name: "non-numeric", raw: "abc", wantErr: true},
		{name: "reversed range", raw: "72-54", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotStart, gotEnd, err := spec.ParseLineRange(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseLineRange(%q) error = nil, want error", tc.raw)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseLineRange(%q) unexpected error: %v", tc.raw, err)
			}
			if gotStart != tc.wantStart || gotEnd != tc.wantEnd {
				t.Errorf("ParseLineRange(%q) = (%d, %d), want (%d, %d)", tc.raw, gotStart, gotEnd, tc.wantStart, tc.wantEnd)
			}
		})
	}
}

func TestDiagramBlockValidate(t *testing.T) {
	tests := []struct {
		name     string
		block    spec.DiagramBlock
		wantErrs []spec.ValidationError
	}{
		{
			name:  "valid d2 source",
			block: spec.DiagramBlock{Source: "a -> b"},
		},
		{
			name:  "whitespace source is invalid",
			block: spec.DiagramBlock{Source: " \n\t "},
			wantErrs: []spec.ValidationError{{
				BlockType: "d2",
				Message:   "d2 diagram source is empty",
				Hint:      "add at least one node or edge (e.g. a -> b)",
			}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := tc.block
			if diff := cmp.Diff(tc.wantErrs, b.Validate()); diff != "" {
				t.Errorf("DiagramBlock.Validate() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestChartBlockValidate(t *testing.T) {
	tests := []struct {
		name     string
		block    spec.ChartBlock
		wantType spec.ChartType
		wantErrs []spec.ValidationError
	}{
		{
			name: "valid and normalizes chart type",
			block: spec.ChartBlock{
				Type:  " Stacked-Bar ",
				Title: "Invoice Composition",
				Items: []spec.ChartItem{
					{Label: "Net", Value: 9000},
					{Label: "Tax", Value: 0},
				},
			},
			wantType: spec.ChartTypeStackedBar,
		},
		{
			name: "invalid type and empty items reported together",
			block: spec.ChartBlock{
				Type: "pie",
			},
			wantType: "pie",
			wantErrs: []spec.ValidationError{
				{
					BlockType: "chart",
					Message:   `invalid chart type "pie" (allowed: bar, stacked-bar, donut)`,
				},
				{
					BlockType: "chart",
					Message:   "items is required",
					Hint:      "add at least one item with label and value",
				},
			},
		},
		{
			name: "rejects empty label and invalid numbers",
			block: spec.ChartBlock{
				Type: spec.ChartTypeBar,
				Items: []spec.ChartItem{
					{Label: "", Value: -1},
					{Label: "BadNaN", Value: math.NaN()},
					{Label: "BadInf", Value: math.Inf(1)},
				},
			},
			wantType: spec.ChartTypeBar,
			wantErrs: []spec.ValidationError{
				{
					BlockType: "chart",
					Message:   "item #1: label is required",
					Hint:      "add a label to item #1",
				},
				{
					BlockType: "chart",
					Message:   "item #1: value must be a finite number >= 0",
					Hint:      "set a non-negative numeric value on item #1",
				},
				{
					BlockType: "chart",
					Message:   "item #2: value must be a finite number >= 0",
					Hint:      "set a non-negative numeric value on item #2",
				},
				{
					BlockType: "chart",
					Message:   "item #3: value must be a finite number >= 0",
					Hint:      "set a non-negative numeric value on item #3",
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := tc.block
			if diff := cmp.Diff(tc.wantErrs, b.Validate()); diff != "" {
				t.Errorf("ChartBlock.Validate() mismatch (-want +got):\n%s", diff)
			}
			if b.Type != tc.wantType {
				t.Errorf("ChartBlock.Type = %q, want %q", b.Type, tc.wantType)
			}
		})
	}
}

func TestCardsBlockValidate(t *testing.T) {
	tests := []struct {
		name     string
		block    spec.CardsBlock
		wantErrs []spec.ValidationError
	}{
		{
			name: "valid cards",
			block: spec.CardsBlock{
				Title: "Core Types",
				Items: []spec.CardItem{
					{Title: "LineItem", Summary: "Single billable SKU"},
				},
			},
		},
		{
			name:  "empty items",
			block: spec.CardsBlock{Title: "Empty"},
			wantErrs: []spec.ValidationError{{
				BlockType: "cards",
				Message:   "items is required",
				Hint:      "add at least one card with title and summary",
			}},
		},
		{
			name: "missing item title and summary",
			block: spec.CardsBlock{
				Items: []spec.CardItem{{Title: "", Summary: " "}},
			},
			wantErrs: []spec.ValidationError{
				{
					BlockType: "cards",
					Message:   "item #1: title is required",
					Hint:      "add a title to item #1",
				},
				{
					BlockType: "cards",
					Message:   "item #1: summary is required",
					Hint:      "add a summary to item #1",
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := tc.block
			if diff := cmp.Diff(tc.wantErrs, b.Validate()); diff != "" {
				t.Errorf("CardsBlock.Validate() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestStepsBlockValidate(t *testing.T) {
	tests := []struct {
		name     string
		block    spec.StepsBlock
		wantErrs []spec.ValidationError
	}{
		{
			name: "valid steps",
			block: spec.StepsBlock{
				Title: "Lifecycle",
				Items: []spec.StepItem{
					{Title: "Check cache", Detail: "Look up key in map"},
				},
			},
		},
		{
			name:  "empty items",
			block: spec.StepsBlock{Title: "Empty"},
			wantErrs: []spec.ValidationError{{
				BlockType: "steps",
				Message:   "items is required",
				Hint:      "add at least one step with title and detail",
			}},
		},
		{
			name: "missing item title and detail",
			block: spec.StepsBlock{
				Items: []spec.StepItem{{Title: " ", Detail: ""}},
			},
			wantErrs: []spec.ValidationError{
				{
					BlockType: "steps",
					Message:   "item #1: title is required",
					Hint:      "add a title to item #1",
				},
				{
					BlockType: "steps",
					Message:   "item #1: detail is required",
					Hint:      "add a detail explanation to item #1",
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := tc.block
			if diff := cmp.Diff(tc.wantErrs, b.Validate()); diff != "" {
				t.Errorf("StepsBlock.Validate() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestCalloutBlockValidate(t *testing.T) {
	tests := []struct {
		name         string
		block        spec.CalloutBlock
		wantSeverity spec.CalloutSeverity
		wantErrs     []spec.ValidationError
	}{
		{
			name: "valid and normalizes severity",
			block: spec.CalloutBlock{
				Severity: " WARNING ",
				Title:    "Rounding drift",
				Body:     "Per-line rounding can drift by 1 cent.",
			},
			wantSeverity: spec.CalloutSeverityWarning,
		},
		{
			name: "collects invalid severity and missing title/body",
			block: spec.CalloutBlock{
				Severity: "critical",
			},
			wantSeverity: "critical",
			wantErrs: []spec.ValidationError{
				{
					BlockType: "callout",
					Message:   `invalid callout severity "critical" (allowed: info, tip, warning, danger)`,
				},
				{
					BlockType: "callout",
					Message:   "title is required",
					Hint:      "add a concise callout title",
				},
				{
					BlockType: "callout",
					Message:   "body is required",
					Hint:      "add a body explaining the quirk or takeaway",
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := tc.block
			if diff := cmp.Diff(tc.wantErrs, b.Validate()); diff != "" {
				t.Errorf("CalloutBlock.Validate() mismatch (-want +got):\n%s", diff)
			}
			if b.Severity != tc.wantSeverity {
				t.Errorf("CalloutBlock.Severity = %q, want %q", b.Severity, tc.wantSeverity)
			}
		})
	}
}

func TestSnippetBlockValidate(t *testing.T) {
	tests := []struct {
		name      string
		block     spec.SnippetBlock
		wantStart int
		wantEnd   int
		wantErrs  []spec.ValidationError
	}{
		{
			name: "valid range populates StartLine and EndLine",
			block: spec.SnippetBlock{
				Title:     "Per-line loop",
				File:      "testdata/sample-src/invoice.go",
				Lines:     "54-72",
				Highlight: []int{54, 61, 72},
			},
			wantStart: 54,
			wantEnd:   72,
		},
		{
			name: "single line range",
			block: spec.SnippetBlock{
				File:      "testdata/sample-src/invoice.go",
				Lines:     "80",
				Highlight: []int{80},
			},
			wantStart: 80,
			wantEnd:   80,
		},
		{
			name: "missing file and invalid lines reported together",
			block: spec.SnippetBlock{
				File:  " ",
				Lines: "72-54",
			},
			wantErrs: []spec.ValidationError{
				{
					BlockType: "snippet",
					Message:   "file is required",
					Hint:      "set file to a repository-relative path",
				},
				{
					BlockType: "snippet",
					Message:   `invalid line range "72-54": end line 54 is before start line 72`,
				},
			},
		},
		{
			name: "highlight lines outside range",
			block: spec.SnippetBlock{
				File:      "testdata/sample-src/invoice.go",
				Lines:     "54-72",
				Highlight: []int{53, 60, 73},
			},
			wantStart: 54,
			wantEnd:   72,
			wantErrs: []spec.ValidationError{
				{
					BlockType: "snippet",
					Message:   "highlight line 53 is outside snippet range 54-72",
					Hint:      "use line numbers between 54 and 72",
				},
				{
					BlockType: "snippet",
					Message:   "highlight line 73 is outside snippet range 54-72",
					Hint:      "use line numbers between 54 and 72",
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := tc.block
			if diff := cmp.Diff(tc.wantErrs, b.Validate()); diff != "" {
				t.Errorf("SnippetBlock.Validate() mismatch (-want +got):\n%s", diff)
			}
			if b.StartLine != tc.wantStart || b.EndLine != tc.wantEnd {
				t.Errorf("SnippetBlock lines = (%d, %d), want (%d, %d)", b.StartLine, b.EndLine, tc.wantStart, tc.wantEnd)
			}
		})
	}
}
