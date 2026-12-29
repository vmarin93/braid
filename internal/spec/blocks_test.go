package spec_test

import (
	"math"
	"slices"
	"strings"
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
		{node: &spec.DiagramBlock{BlockIndex: 1, SourceLine: 25}, want: "d2"},
		{node: &spec.ChartBlock{}, want: "chart"},
		{node: &spec.CardsBlock{}, want: "cards"},
		{node: &spec.StepsBlock{}, want: "steps"},
		{node: &spec.CalloutBlock{}, want: "callout"},
		{node: &spec.SnippetBlock{BlockIndex: 4, SourceLine: 68}, want: "snippet"},
		{node: &spec.CompareBlock{BlockIndex: 5, SourceLine: 80}, want: "compare"},
		{node: &spec.AccordionBlock{BlockIndex: 6, SourceLine: 92}, want: "accordion"},
		{node: &spec.SchemaBlock{BlockIndex: 7, SourceLine: 104}, want: "schema"},
		{node: &spec.TransformBlock{BlockIndex: 8, SourceLine: 116}, want: "transform"},
		{node: &spec.ScenarioBlock{BlockIndex: 9, SourceLine: 128}, want: "scenario"},
	}

	for _, tc := range tests {
		if got := tc.node.BlockType(); got != tc.want {
			t.Errorf("%T.BlockType() = %q, want %q", tc.node, got, tc.want)
		}
	}
}

func TestNilReceivers(t *testing.T) {
	if got := (*spec.Frontmatter)(nil).Validate(); got != nil {
		t.Errorf("(*Frontmatter)(nil).Validate() = %v, want nil", got)
	}

	tests := []struct {
		name      string
		validate  func() []spec.ValidationError
		blockType string
	}{
		{name: "DiagramBlock", validate: (*spec.DiagramBlock)(nil).Validate, blockType: "d2"},
		{name: "ChartBlock", validate: (*spec.ChartBlock)(nil).Validate, blockType: "chart"},
		{name: "CardsBlock", validate: (*spec.CardsBlock)(nil).Validate, blockType: "cards"},
		{name: "StepsBlock", validate: (*spec.StepsBlock)(nil).Validate, blockType: "steps"},
		{name: "CalloutBlock", validate: (*spec.CalloutBlock)(nil).Validate, blockType: "callout"},
		{name: "SnippetBlock", validate: (*spec.SnippetBlock)(nil).Validate, blockType: "snippet"},
		{name: "CompareBlock", validate: (*spec.CompareBlock)(nil).Validate, blockType: "compare"},
		{name: "AccordionBlock", validate: (*spec.AccordionBlock)(nil).Validate, blockType: "accordion"},
		{name: "SchemaBlock", validate: (*spec.SchemaBlock)(nil).Validate, blockType: "schema"},
		{name: "TransformBlock", validate: (*spec.TransformBlock)(nil).Validate, blockType: "transform"},
		{name: "ScenarioBlock", validate: (*spec.ScenarioBlock)(nil).Validate, blockType: "scenario"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			want := []spec.ValidationError{{
				BlockType: tc.blockType,
				Message:   "block is nil",
			}}
			if diff := cmp.Diff(want, tc.validate()); diff != "" {
				t.Errorf("nil %s.Validate() mismatch (-want +got):\n%s", tc.name, diff)
			}
		})
	}
}

func TestFrontmatterValidate(t *testing.T) {
	tests := []struct {
		name       string
		fm         spec.Frontmatter
		wantAccent spec.AccentColor
		wantTones  []spec.MetricTone
		wantErrs   []spec.ValidationError
	}{
		{
			name: "empty frontmatter is valid",
			fm:   spec.Frontmatter{},
		},
		{
			name: "normalizes valid accent and defaults whitespace accent to empty",
			fm: spec.Frontmatter{
				Title:  "Forest Guide",
				Accent: "  GREEN \t",
			},
			wantAccent: spec.AccentColorGreen,
		},
		{
			name: "whitespace accent clears to empty",
			fm: spec.Frontmatter{
				Title:  "Default Accent",
				Accent: "   ",
			},
			wantAccent: "",
		},
		{
			name: "defaults empty or whitespace tone to neutral and normalizes case",
			fm: spec.Frontmatter{
				Title: "Invoice Walkthrough",
				Metrics: []spec.Metric{
					{Label: "Size", Value: "81 LOC"},
					{Label: "Scope", Value: "1 file", Tone: "   "},
					{Label: "Drift", Value: "±1¢", Tone: "  WARNING "},
				},
			},
			wantTones: []spec.MetricTone{spec.MetricToneNeutral, spec.MetricToneNeutral, spec.MetricToneWarning},
		},
		{
			name: "collects all errors across invalid accent and multiple metrics in one pass",
			fm: spec.Frontmatter{
				Accent: "magenta",
				Metrics: []spec.Metric{
					{Label: "Concurrency", Value: "Unsafe", Tone: spec.MetricToneDanger},
					{Label: " ", Value: "", Tone: "loud"},
				},
			},
			wantAccent: "magenta",
			wantTones:  []spec.MetricTone{spec.MetricToneDanger, "loud"},
			wantErrs: []spec.ValidationError{
				{
					BlockType: "frontmatter",
					Message:   `invalid accent color "magenta"`,
					Hint:      "allowed: blue, violet, teal, green, amber, rose, orange, cyan (or omit for orange)",
				},
				{
					BlockType: "frontmatter",
					Message:   "metric #2: label is required",
					Hint:      "add a short label to metric #2",
				},
				{
					BlockType: "frontmatter",
					Message:   "metric #2: value is required",
					Hint:      "add a display value to metric #2",
				},
				{
					BlockType: "frontmatter",
					Message:   `metric #2: invalid metric tone "loud"`,
					Hint:      "allowed: neutral, positive, warning, danger (or omit for neutral)",
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fm := tc.fm
			fm.Metrics = slices.Clone(tc.fm.Metrics)

			gotErrs := fm.Validate()
			if diff := cmp.Diff(tc.wantErrs, gotErrs); diff != "" {
				t.Errorf("Frontmatter.Validate() mismatch (-want +got):\n%s", diff)
			}
			if fm.Accent != tc.wantAccent {
				t.Errorf("normalized Accent = %q, want %q", fm.Accent, tc.wantAccent)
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
		name          string
		raw           string
		wantStart     int
		wantEnd       int
		wantErrSubstr string
	}{
		{name: "single line", raw: "42", wantStart: 42, wantEnd: 42},
		{name: "inclusive range", raw: "54-72", wantStart: 54, wantEnd: 72},
		{name: "same start and end", raw: "10-10", wantStart: 10, wantEnd: 10},
		{name: "trims surrounding whitespace", raw: " 12 - 20 ", wantStart: 12, wantEnd: 20},
		{name: "empty string", raw: "", wantErrSubstr: "line range is empty"},
		{name: "whitespace only", raw: "   ", wantErrSubstr: "line range is empty"},
		{name: "zero line", raw: "0", wantErrSubstr: `invalid line range "0"`},
		{name: "zero range", raw: "0-0", wantErrSubstr: `invalid line range "0-0"`},
		{name: "zero start in range", raw: "0-5", wantErrSubstr: `invalid line range "0-5"`},
		{name: "negative line", raw: "-5", wantErrSubstr: `invalid line range "-5"`},
		{name: "leading plus sign", raw: "+42", wantErrSubstr: `invalid line range "+42"`},
		{name: "plus sign on end", raw: "5-+10", wantErrSubstr: `invalid line range "5-+10"`},
		{name: "plus signs on both sides", raw: "+1-+5", wantErrSubstr: `invalid line range "+1-+5"`},
		{name: "double dash", raw: "5--10", wantErrSubstr: `invalid line range "5--10"`},
		{name: "missing end", raw: "5-", wantErrSubstr: `invalid line range "5-"`},
		{name: "extra dashes", raw: "1-2-3", wantErrSubstr: `invalid line range "1-2-3"`},
		{name: "non-numeric", raw: "abc", wantErrSubstr: `invalid line range "abc"`},
		{name: "integer overflow", raw: "99999999999999999999999", wantErrSubstr: `invalid line range "99999999999999999999999"`},
		{name: "reversed range", raw: "72-54", wantErrSubstr: "end line 54 is before start line 72"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotStart, gotEnd, err := spec.ParseLineRange(tc.raw)
			if tc.wantErrSubstr != "" {
				if err == nil {
					t.Fatalf("ParseLineRange(%q) error = nil, want error containing %q", tc.raw, tc.wantErrSubstr)
				}
				if !strings.Contains(err.Error(), tc.wantErrSubstr) {
					t.Errorf("ParseLineRange(%q) error = %q, want substring %q", tc.raw, err.Error(), tc.wantErrSubstr)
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
			name: "valid with explicit zero and normalized chart type",
			block: spec.ChartBlock{
				Type:  " Stacked-Bar ",
				Title: "Invoice Composition",
				Items: []spec.ChartItem{
					{Label: "Net", Value: new(9000.0)},
					{Label: "Tax", Value: new(0.0)},
				},
			},
			wantType: spec.ChartTypeStackedBar,
		},
		{
			name: "omitted type and empty items reported together",
			block: spec.ChartBlock{
				Type: "",
			},
			wantType: "",
			wantErrs: []spec.ValidationError{
				{
					BlockType: "chart",
					Message:   `invalid chart type ""`,
					Hint:      "allowed: bar, stacked-bar, donut, line, grouped-bar",
				},
				{
					BlockType: "chart",
					Message:   "items is required",
					Hint:      "add at least one item with label and value",
				},
			},
		},
		{
			name: "invalid type plus invalid items collected together",
			block: spec.ChartBlock{
				Type: "pie",
				Items: []spec.ChartItem{
					{Label: "  ", Value: nil},
					{Label: "Neg", Value: new(-1.0)},
					{Label: "NegZero", Value: new(math.Copysign(0, -1))},
					{Label: "BadNaN", Value: new(math.NaN())},
					{Label: "BadPosInf", Value: new(math.Inf(1))},
					{Label: "BadNegInf", Value: new(math.Inf(-1))},
				},
			},
			wantType: "pie",
			wantErrs: []spec.ValidationError{
				{
					BlockType: "chart",
					Message:   `invalid chart type "pie"`,
					Hint:      "allowed: bar, stacked-bar, donut, line, grouped-bar",
				},
				{
					BlockType: "chart",
					Message:   "item #1: label is required",
					Hint:      "add a label to item #1",
				},
				{
					BlockType: "chart",
					Message:   "item #1: value is required",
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
				{
					BlockType: "chart",
					Message:   "item #4: value must be a finite number >= 0",
					Hint:      "set a non-negative numeric value on item #4",
				},
				{
					BlockType: "chart",
					Message:   "item #5: value must be a finite number >= 0",
					Hint:      "set a non-negative numeric value on item #5",
				},
				{
					BlockType: "chart",
					Message:   "item #6: value must be a finite number >= 0",
					Hint:      "set a non-negative numeric value on item #6",
				},
			},
		},
		{
			name: "exactly six items is allowed",
			block: spec.ChartBlock{
				Type: spec.ChartTypeDonut,
				Items: []spec.ChartItem{
					{Label: "A", Value: new(1.0)},
					{Label: "B", Value: new(2.0)},
					{Label: "C", Value: new(3.0)},
					{Label: "D", Value: new(4.0)},
					{Label: "E", Value: new(5.0)},
					{Label: "F", Value: new(6.0)},
				},
			},
			wantType: spec.ChartTypeDonut,
		},
		{
			name: "more than six items rejected while still validating item fields",
			block: spec.ChartBlock{
				Type: spec.ChartTypeBar,
				Items: []spec.ChartItem{
					{Label: "A", Value: new(1.0)},
					{Label: "B", Value: new(2.0)},
					{Label: "C", Value: new(3.0)},
					{Label: "D", Value: new(4.0)},
					{Label: "E", Value: new(5.0)},
					{Label: "F", Value: new(6.0)},
					{Label: " ", Value: new(7.0)},
				},
			},
			wantType: spec.ChartTypeBar,
			wantErrs: []spec.ValidationError{
				{
					BlockType: "chart",
					Message:   "chart supports at most 6 items (got 7)",
					Hint:      `aggregate smaller entries into an "Other" item so the chart has at most 6 items`,
				},
				{
					BlockType: "chart",
					Message:   "item #7: label is required",
					Hint:      "add a label to item #7",
				},
			},
		},
		{
			name: "valid signed multi-series line chart",
			block: spec.ChartBlock{
				Type:   " Line ",
				Title:  "Token Bucket Debt",
				Unit:   "tok",
				XLabel: "Step",
				YLabel: "Balance",
				X:      []string{"t0", "t1", "t2", "t3"},
				Series: []spec.ChartSeries{
					{Label: "Tokens", Values: []*float64{new(5.0), new(1.0), new(-2.5), new(3.0)}},
					{Label: "Burst Cap", Values: []*float64{new(5.0), new(5.0), new(5.0), new(5.0)}},
				},
			},
			wantType: spec.ChartTypeLine,
		},
		{
			name: "valid grouped-bar chart",
			block: spec.ChartBlock{
				Type:  " Grouped-Bar ",
				Title: "Output Tokens",
				Unit:  "tokens",
				X:     []string{"small", "medium", "splitpot"},
				Series: []spec.ChartSeries{
					{Label: "Baseline", Values: []*float64{new(4200.0), new(5100.0), new(6800.0)}},
					{Label: "Braid", Values: []*float64{new(900.0), new(1150.0), new(1600.0)}},
				},
			},
			wantType: spec.ChartTypeGroupedBar,
		},
		{
			name: "1D bar rejects 2D fields alongside empty items",
			block: spec.ChartBlock{
				Type:   spec.ChartTypeBar,
				XLabel: "Attempt",
				YLabel: "Delay",
				X:      []string{"1", "2"},
				Series: []spec.ChartSeries{{Label: "S", Values: []*float64{new(1.0), new(2.0)}}},
			},
			wantType: spec.ChartTypeBar,
			wantErrs: []spec.ValidationError{
				{
					BlockType: "chart",
					Message:   "x is only supported for line and grouped-bar charts",
					Hint:      "use items for bar, stacked-bar, and donut charts, or switch type to line or grouped-bar",
				},
				{
					BlockType: "chart",
					Message:   "series is only supported for line and grouped-bar charts",
					Hint:      "use items for bar, stacked-bar, and donut charts, or switch type to line or grouped-bar",
				},
				{
					BlockType: "chart",
					Message:   "x_label is only supported for line and grouped-bar charts",
					Hint:      "remove x_label or switch type to line or grouped-bar",
				},
				{
					BlockType: "chart",
					Message:   "y_label is only supported for line and grouped-bar charts",
					Hint:      "remove y_label or switch type to line or grouped-bar",
				},
				{
					BlockType: "chart",
					Message:   "items is required",
					Hint:      "add at least one item with label and value",
				},
			},
		},
		{
			name: "line chart rejects items, single x point, null/NaN values, and length mismatch",
			block: spec.ChartBlock{
				Type:  spec.ChartTypeLine,
				Items: []spec.ChartItem{{Label: "Old", Value: new(1.0)}},
				X:     []string{"only-one"},
				Series: []spec.ChartSeries{
					{Label: " ", Values: []*float64{nil, new(math.NaN())}},
				},
			},
			wantType: spec.ChartTypeLine,
			wantErrs: []spec.ValidationError{
				{
					BlockType: "chart",
					Message:   "items is not supported for line charts",
					Hint:      "use x and series for line and grouped-bar charts",
				},
				{
					BlockType: "chart",
					Message:   "line chart requires between 2 and 12 x labels (got 1)",
					Hint:      "provide between 2 and 12 x-axis labels",
				},
				{
					BlockType: "chart",
					Message:   "series #1: label is required",
					Hint:      "add a label to series #1",
				},
				{
					BlockType: "chart",
					Message:   "series #1: has 2 values (expected 1 to match x)",
					Hint:      "provide exactly 1 numeric values matching x",
				},
				{
					BlockType: "chart",
					Message:   "series #1: value #1 is required",
					Hint:      "replace null with a finite numeric value",
				},
				{
					BlockType: "chart",
					Message:   "series #1: value #2 must be a finite number",
					Hint:      "set a finite numeric value at series #1 point #2",
				},
			},
		},
		{
			name: "grouped-bar rejects single series and negative values",
			block: spec.ChartBlock{
				Type: spec.ChartTypeGroupedBar,
				X:    []string{"A", " "},
				Series: []spec.ChartSeries{
					{Label: "Only", Values: []*float64{new(10.0), new(-2.0)}},
				},
			},
			wantType: spec.ChartTypeGroupedBar,
			wantErrs: []spec.ValidationError{
				{
					BlockType: "chart",
					Message:   "x #2: label is required",
					Hint:      "add a non-empty label at x #2",
				},
				{
					BlockType: "chart",
					Message:   "grouped-bar chart requires at least 2 series (got 1)",
					Hint:      "use type: bar for a single series, or add a second series to compare",
				},
				{
					BlockType: "chart",
					Message:   "series #1 (Only): value #2 must be a finite number >= 0",
					Hint:      "set a non-negative numeric value at series #1 (Only) point #2 (or use type: line for signed data)",
				},
			},
		},
		{
			name: "grouped-bar rejects more than 24 total bars",
			block: spec.ChartBlock{
				Type: spec.ChartTypeGroupedBar,
				X:    []string{"C1", "C2", "C3", "C4", "C5"},
				Series: []spec.ChartSeries{
					{Label: "S1", Values: []*float64{new(1.0), new(2.0), new(3.0), new(4.0), new(5.0)}},
					{Label: "S2", Values: []*float64{new(1.0), new(2.0), new(3.0), new(4.0), new(5.0)}},
					{Label: "S3", Values: []*float64{new(1.0), new(2.0), new(3.0), new(4.0), new(5.0)}},
					{Label: "S4", Values: []*float64{new(1.0), new(2.0), new(3.0), new(4.0), new(5.0)}},
					{Label: "S5", Values: []*float64{new(1.0), new(2.0), new(3.0), new(4.0), new(5.0)}},
				},
			},
			wantType: spec.ChartTypeGroupedBar,
			wantErrs: []spec.ValidationError{
				{
					BlockType: "chart",
					Message:   "grouped-bar chart has 25 bars (5 categories × 5 series; max 24)",
					Hint:      "reduce categories or series so categories × series <= 24",
				},
			},
		},
		{
			name: "line chart rejects float64 span overflow",
			block: spec.ChartBlock{
				Type: spec.ChartTypeLine,
				X:    []string{"lo", "hi"},
				Series: []spec.ChartSeries{
					{Label: "Extreme", Values: []*float64{new(-math.MaxFloat64), new(math.MaxFloat64)}},
				},
			},
			wantType: spec.ChartTypeLine,
			wantErrs: []spec.ValidationError{
				{
					BlockType: "chart",
					Message:   "series values span overflows float64",
					Hint:      "use smaller finite values whose min-to-max span fits in float64",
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
			name: "valid cards with tags",
			block: spec.CardsBlock{
				Title: "Core Types",
				Items: []spec.CardItem{
					{Title: "LineItem", Summary: "Single billable SKU", Tags: []string{"input", "money"}},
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
			name: "multi-item errors including blank tags",
			block: spec.CardsBlock{
				Items: []spec.CardItem{
					{Title: "LineItem", Summary: "Valid", Tags: []string{"input", "  "}},
					{Title: "", Summary: " "},
				},
			},
			wantErrs: []spec.ValidationError{
				{
					BlockType: "cards",
					Message:   "item #1: tag #2 is empty",
					Hint:      "remove empty tags or provide a label on item #1",
				},
				{
					BlockType: "cards",
					Message:   "item #2: title is required",
					Hint:      "add a title to item #2",
				},
				{
					BlockType: "cards",
					Message:   "item #2: summary is required",
					Hint:      "add a summary to item #2",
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
			name: "missing fields on second step",
			block: spec.StepsBlock{
				Items: []spec.StepItem{
					{Title: "Check cache", Detail: "Look up key"},
					{Title: " ", Detail: ""},
				},
			},
			wantErrs: []spec.ValidationError{
				{
					BlockType: "steps",
					Message:   "item #2: title is required",
					Hint:      "add a title to item #2",
				},
				{
					BlockType: "steps",
					Message:   "item #2: detail is required",
					Hint:      "add a detail explanation to item #2",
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
					Message:   `invalid callout severity "critical"`,
					Hint:      "allowed: info, tip, warning, danger",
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
		wantFile  string
		wantStart int
		wantEnd   int
		wantErrs  []spec.ValidationError
	}{
		{
			name: "valid range trims file and populates StartLine and EndLine",
			block: spec.SnippetBlock{
				Title:     "Per-line loop",
				File:      "  testdata/sample-src/invoice.go  ",
				Lines:     "54-72",
				Highlight: []int{54, 61, 72},
			},
			wantFile:  "testdata/sample-src/invoice.go",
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
			wantFile:  "testdata/sample-src/invoice.go",
			wantStart: 80,
			wantEnd:   80,
		},
		{
			name: "empty lines and non-positive highlight caught together",
			block: spec.SnippetBlock{
				File:      " ",
				Lines:     "",
				Highlight: []int{0, -1, 0},
				StartLine: 10,
				EndLine:   20,
			},
			wantFile:  " ",
			wantStart: 0,
			wantEnd:   0,
			wantErrs: []spec.ValidationError{
				{
					BlockType: "snippet",
					Message:   "file is required",
					Hint:      "set file to a repository-relative path",
				},
				{
					BlockType: "snippet",
					Message:   "line range is empty",
					Hint:      `use a 1-based line or ascending range like "42" or "42-78"`,
				},
				{
					BlockType: "snippet",
					Message:   "highlight line 0 must be >= 1",
					Hint:      "use 1-based line numbers inside the snippet range",
				},
				{
					BlockType: "snippet",
					Message:   "highlight line -1 must be >= 1",
					Hint:      "use 1-based line numbers inside the snippet range",
				},
				{
					BlockType: "snippet",
					Message:   "highlight line 0 is listed more than once",
					Hint:      "remove duplicate line 0 from highlight",
				},
			},
		},
		{
			name: "missing file plus out-of-range and duplicate highlights leave bounds cleared",
			block: spec.SnippetBlock{
				File:      "",
				Lines:     "54-72",
				Highlight: []int{53, 60, 60, 73},
			},
			wantFile:  "",
			wantStart: 0,
			wantEnd:   0,
			wantErrs: []spec.ValidationError{
				{
					BlockType: "snippet",
					Message:   "file is required",
					Hint:      "set file to a repository-relative path",
				},
				{
					BlockType: "snippet",
					Message:   "highlight line 53 is outside snippet range 54-72",
					Hint:      "use line numbers between 54 and 72",
				},
				{
					BlockType: "snippet",
					Message:   "highlight line 60 is listed more than once",
					Hint:      "remove duplicate line 60 from highlight",
				},
				{
					BlockType: "snippet",
					Message:   "highlight line 73 is outside snippet range 54-72",
					Hint:      "use line numbers between 54 and 72",
				},
			},
		},
		{
			name: "single-line snippet highlight mismatch uses singular wording",
			block: spec.SnippetBlock{
				File:      "testdata/sample-src/invoice.go",
				Lines:     "80",
				Highlight: []int{79},
			},
			wantFile:  "testdata/sample-src/invoice.go",
			wantStart: 0,
			wantEnd:   0,
			wantErrs: []spec.ValidationError{
				{
					BlockType: "snippet",
					Message:   "highlight line 79 does not match snippet line 80",
					Hint:      "use line 80 or remove it from highlight",
				},
			},
		},
		{
			name: "backslash separator in file path rejected with forward-slash hint",
			block: spec.SnippetBlock{
				File:  `internal\spec\blocks.go`,
				Lines: "1-5",
			},
			wantFile:  `internal\spec\blocks.go`,
			wantStart: 0,
			wantEnd:   0,
			wantErrs: []spec.ValidationError{
				{
					BlockType: "snippet",
					Message:   `file "internal\\spec\\blocks.go" contains backslash path separator`,
					Hint:      `use forward slashes "/" in repository-relative paths`,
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
			if b.File != tc.wantFile {
				t.Errorf("SnippetBlock.File = %q, want %q", b.File, tc.wantFile)
			}
			if b.StartLine != tc.wantStart || b.EndLine != tc.wantEnd {
				t.Errorf("SnippetBlock lines = (%d, %d), want (%d, %d)", b.StartLine, b.EndLine, tc.wantStart, tc.wantEnd)
			}
		})
	}
}

func TestSnippetBlockRevalidationClearsStaleBounds(t *testing.T) {
	b := &spec.SnippetBlock{
		File:  "testdata/sample-src/invoice.go",
		Lines: "10-20",
	}
	if errs := b.Validate(); len(errs) != 0 {
		t.Fatalf("first Validate() unexpected errors: %v", errs)
	}
	if b.StartLine != 10 || b.EndLine != 20 {
		t.Fatalf("first Validate() bounds = (%d, %d), want (10, 20)", b.StartLine, b.EndLine)
	}

	b.Lines = "bad"
	if errs := b.Validate(); len(errs) == 0 {
		t.Fatal("second Validate() expected error, got nil")
	}
	if b.StartLine != 0 || b.EndLine != 0 {
		t.Errorf("second Validate() left stale bounds (%d, %d), want (0, 0)", b.StartLine, b.EndLine)
	}
}

func TestCompareBlockValidate(t *testing.T) {
	tests := []struct {
		name            string
		block           spec.CompareBlock
		wantBeforeStart int
		wantBeforeEnd   int
		wantAfterStart  int
		wantAfterEnd    int
		wantBeforeLang  string
		wantAfterFile   string
		wantErrs        []spec.ValidationError
	}{
		{
			name: "valid inline before and file-backed after",
			block: spec.CompareBlock{
				Title:       "Separating main() from run()",
				Description: "Keep process exit out of subcommand handlers.",
				Before: spec.CompareSide{
					Title:    "Anti-Pattern",
					Subtitle: "Untestable & skips defers",
					Lang:     " go ",
					Code:     "func main() { os.Exit(2) }\n",
				},
				After: spec.CompareSide{
					Title:     "Actual Implementation",
					Subtitle:  "Pure, injectable, signal-aware",
					File:      "  cmd/braid/main.go  ",
					Lines:     "30-35",
					Highlight: []int{31, 32},
				},
				WhyTitle: "Why This Matters",
				Why:      "Keeps tests in-process and preserves defer cleanup.",
			},
			wantAfterStart: 30,
			wantAfterEnd:   35,
			wantBeforeLang: "go",
			wantAfterFile:  "cmd/braid/main.go",
		},
		{
			name: "valid both sides file-backed without optional fields",
			block: spec.CompareBlock{
				Before: spec.CompareSide{
					Title: "Before",
					File:  "a.go",
					Lines: "10",
				},
				After: spec.CompareSide{
					Title: "After",
					File:  "b.go",
					Lines: "20-25",
				},
			},
			wantBeforeStart: 10,
			wantBeforeEnd:   10,
			wantAfterStart:  20,
			wantAfterEnd:    25,
			wantAfterFile:   "b.go",
		},
		{
			name: "rejects missing sources, conflicting modes, highlight on inline, lang on file, and orphan why_title",
			block: spec.CompareBlock{
				Before: spec.CompareSide{
					Title:     "Naive",
					Lang:      "go",
					Code:      "x := 1",
					Highlight: []int{1},
				},
				After: spec.CompareSide{
					Title:     "Actual",
					Lang:      "go",
					File:      `cmd\braid\main.go`,
					Lines:     "35-30",
					Highlight: []int{0},
				},
				WhyTitle: "Why This Matters",
			},
			wantBeforeLang: "go",
			wantAfterFile:  `cmd\braid\main.go`,
			wantErrs: []spec.ValidationError{
				{
					BlockType: "compare",
					Message:   "before: highlight is not supported with inline code",
					Hint:      "remove highlight or switch to file + lines snippet mode",
				},
				{
					BlockType: "compare",
					Message:   `after: file "cmd\\braid\\main.go" contains backslash path separator`,
					Hint:      `use forward slashes "/" in repository-relative paths`,
				},
				{
					BlockType: "compare",
					Message:   `after: invalid line range "35-30": end line 30 is before start line 35`,
					Hint:      `use a 1-based line or ascending range like "42" or "42-78"`,
				},
				{
					BlockType: "compare",
					Message:   "after: highlight line 0 must be >= 1",
					Hint:      "use 1-based line numbers inside the snippet range",
				},
				{
					BlockType: "compare",
					Message:   "after: lang is not supported with file snippet mode",
					Hint:      "remove lang (syntax highlighting is inferred from the file path)",
				},
				{
					BlockType: "compare",
					Message:   "why is required when why_title is set",
					Hint:      "add a why takeaway explaining the contrast or remove why_title",
				},
			},
		},
		{
			name: "rejects both code and file/lines or neither on sides",
			block: spec.CompareBlock{
				Before: spec.CompareSide{
					Code: "x := 1",
					File: "a.go",
				},
				After: spec.CompareSide{},
			},
			wantErrs: []spec.ValidationError{
				{
					BlockType: "compare",
					Message:   "before: title is required",
					Hint:      `add a concise title to before (e.g. "Naive" or "Actual")`,
				},
				{
					BlockType: "compare",
					Message:   "before: cannot set both inline code and file/lines",
					Hint:      "use either code (+ optional lang) or file + lines (+ optional highlight)",
				},
				{
					BlockType: "compare",
					Message:   "after: title is required",
					Hint:      `add a concise title to after (e.g. "Naive" or "Actual")`,
				},
				{
					BlockType: "compare",
					Message:   "after: code or file+lines is required",
					Hint:      "provide either inline code or repository-relative file and lines",
				},
			},
		},
		{
			name: "rejects file-slice missing lines or missing file",
			block: spec.CompareBlock{
				Before: spec.CompareSide{
					Title: "Missing lines",
					File:  "a.go",
				},
				After: spec.CompareSide{
					Title: "Missing file",
					Lines: "1-5",
				},
			},
			wantErrs: []spec.ValidationError{
				{
					BlockType: "compare",
					Message:   "before: line range is empty",
					Hint:      `use a 1-based line or ascending range like "42" or "42-78"`,
				},
				{
					BlockType: "compare",
					Message:   "after: file is required",
					Hint:      "set file to a repository-relative path",
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := tc.block
			if diff := cmp.Diff(tc.wantErrs, b.Validate()); diff != "" {
				t.Errorf("CompareBlock.Validate() mismatch (-want +got):\n%s", diff)
			}
			if b.Before.StartLine != tc.wantBeforeStart || b.Before.EndLine != tc.wantBeforeEnd {
				t.Errorf("Before bounds = (%d, %d), want (%d, %d)", b.Before.StartLine, b.Before.EndLine, tc.wantBeforeStart, tc.wantBeforeEnd)
			}
			if b.After.StartLine != tc.wantAfterStart || b.After.EndLine != tc.wantAfterEnd {
				t.Errorf("After bounds = (%d, %d), want (%d, %d)", b.After.StartLine, b.After.EndLine, tc.wantAfterStart, tc.wantAfterEnd)
			}
			if b.Before.Lang != tc.wantBeforeLang {
				t.Errorf("Before.Lang = %q, want %q", b.Before.Lang, tc.wantBeforeLang)
			}
			if b.After.File != tc.wantAfterFile {
				t.Errorf("After.File = %q, want %q", b.After.File, tc.wantAfterFile)
			}
		})
	}
}

func TestCompareBlockRevalidationClearsStaleBounds(t *testing.T) {
	b := &spec.CompareBlock{
		Before: spec.CompareSide{Title: "Naive", Code: "x := 1"},
		After:  spec.CompareSide{Title: "Actual", File: "a.go", Lines: "10-20"},
	}
	if errs := b.Validate(); len(errs) != 0 {
		t.Fatalf("first Validate() unexpected errors: %v", errs)
	}
	if b.After.StartLine != 10 || b.After.EndLine != 20 {
		t.Fatalf("first Validate() bounds = (%d, %d), want (10, 20)", b.After.StartLine, b.After.EndLine)
	}

	b.After.Lines = "bad"
	if errs := b.Validate(); len(errs) == 0 {
		t.Fatal("second Validate() expected error, got nil")
	}
	if b.After.StartLine != 0 || b.After.EndLine != 0 {
		t.Errorf("second Validate() left stale bounds (%d, %d), want (0, 0)", b.After.StartLine, b.After.EndLine)
	}
}

func TestAccordionBlockValidate(t *testing.T) {
	tests := []struct {
		name     string
		block    spec.AccordionBlock
		wantErrs []spec.ValidationError
	}{
		{
			name: "valid accordion with default closed and explicit open items",
			block: spec.AccordionBlock{
				Title: "Deep Dives & Trade-offs",
				Items: []spec.AccordionItem{
					{
						Title: "Why FormatMoney uses uint64 arithmetic",
						Body:  "Negating `math.MinInt64` overflows signed `int64`.",
					},
					{
						Title: "What the test suite covers",
						Body:  "- Unit tests\n- Race detector",
						Open:  true,
					},
				},
			},
		},
		{
			name:  "empty items",
			block: spec.AccordionBlock{Title: "Empty"},
			wantErrs: []spec.ValidationError{{
				BlockType: "accordion",
				Message:   "items is required",
				Hint:      "add at least one item with title and body",
			}},
		},
		{
			name: "collects all missing titles and bodies in one pass",
			block: spec.AccordionBlock{
				Items: []spec.AccordionItem{
					{Title: "   ", Body: "Has body"},
					{Title: "Has title", Body: "\n\t"},
					{Title: "", Body: ""},
				},
			},
			wantErrs: []spec.ValidationError{
				{
					BlockType: "accordion",
					Message:   "item #1: title is required",
					Hint:      "add a scannable title or question to item #1",
				},
				{
					BlockType: "accordion",
					Message:   "item #2: body is required",
					Hint:      "add a Markdown body to item #2",
				},
				{
					BlockType: "accordion",
					Message:   "item #3: title is required",
					Hint:      "add a scannable title or question to item #3",
				},
				{
					BlockType: "accordion",
					Message:   "item #3: body is required",
					Hint:      "add a Markdown body to item #3",
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := tc.block
			if diff := cmp.Diff(tc.wantErrs, b.Validate()); diff != "" {
				t.Errorf("AccordionBlock.Validate() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestSchemaBlockValidate(t *testing.T) {
	tests := []struct {
		name      string
		block     spec.SchemaBlock
		wantErrs  []spec.ValidationError
		checkPost func(t *testing.T, b *spec.SchemaBlock)
	}{
		{
			name: "valid schema with forward references, table and column FKs, self-FK, optional role and notes",
			block: spec.SchemaBlock{
				Title: "PostgreSQL Data Model",
				Tables: []spec.SchemaTable{
					{
						Name: "purchases",
						Role: "  Domain ",
						Note: "UNIQUE(date, store_id, product_id)",
						Columns: []spec.SchemaColumn{
							{Name: "id", Type: "SERIAL", PK: true},
							{Name: "store_id", Type: "INT", FK: "stores"},
							{Name: "user_id", Type: "UUID", FK: "Users.id", Note: "ON DELETE CASCADE"},
						},
					},
					{
						Name: "stores",
						Role: spec.SchemaTableRoleLookup,
						Columns: []spec.SchemaColumn{
							{Name: "id", Type: "SERIAL", PK: true},
							{Name: "parent_id", Type: "INT", FK: "stores.id"},
						},
					},
					{
						Name: "Users",
						Columns: []spec.SchemaColumn{
							{Name: "id", Type: "UUID", PK: true},
							{Name: "email", Type: "VARCHAR(255)", Note: "UNIQUE"},
						},
					},
				},
				Note: "All tables include `created_at` via trigger.",
			},
			checkPost: func(t *testing.T, b *spec.SchemaBlock) {
				t.Helper()
				if b.Tables[0].Role != spec.SchemaTableRoleDomain {
					t.Errorf("Tables[0].Role = %q, want %q", b.Tables[0].Role, spec.SchemaTableRoleDomain)
				}
				if b.Tables[2].Role != "" {
					t.Errorf("Tables[2].Role = %q, want empty", b.Tables[2].Role)
				}
				wantFKs := []spec.SchemaForeignKey{
					{ChildTableIndex: 0, ColumnIndex: 1, ParentTableIndex: 1, TargetTable: "stores"},
					{ChildTableIndex: 0, ColumnIndex: 2, ParentTableIndex: 2, TargetTable: "Users", TargetColumn: "id"},
					{ChildTableIndex: 1, ColumnIndex: 1, ParentTableIndex: 1, TargetTable: "stores", TargetColumn: "id"},
				}
				if diff := cmp.Diff(wantFKs, b.ResolveForeignKeys()); diff != "" {
					t.Errorf("ResolveForeignKeys() mismatch (-want +got):\n%s", diff)
				}
			},
		},
		{
			name: "valid dotted schema-qualified table names resolve exact table and table.column FKs",
			block: spec.SchemaBlock{
				Tables: []spec.SchemaTable{
					{
						Name: "auth.users",
						Role: spec.SchemaTableRoleAuth,
						Columns: []spec.SchemaColumn{
							{Name: "id", Type: "UUID", PK: true},
						},
					},
					{
						Name: "billing.orders",
						Role: spec.SchemaTableRoleDomain,
						Columns: []spec.SchemaColumn{
							{Name: "id", Type: "SERIAL", PK: true},
							{Name: "owner_id", Type: "UUID", FK: "auth.users"},
							{Name: "created_by", Type: "UUID", FK: "AUTH.USERS.ID"},
						},
					},
				},
			},
			checkPost: func(t *testing.T, b *spec.SchemaBlock) {
				t.Helper()
				wantFKs := []spec.SchemaForeignKey{
					{ChildTableIndex: 1, ColumnIndex: 1, ParentTableIndex: 0, TargetTable: "auth.users"},
					{ChildTableIndex: 1, ColumnIndex: 2, ParentTableIndex: 0, TargetTable: "auth.users", TargetColumn: "id"},
				}
				if diff := cmp.Diff(wantFKs, b.ResolveForeignKeys()); diff != "" {
					t.Errorf("ResolveForeignKeys(dotted) mismatch (-want +got):\n%s", diff)
				}
			},
		},
		{
			name:  "empty tables",
			block: spec.SchemaBlock{Title: "Empty"},
			wantErrs: []spec.ValidationError{{
				BlockType: "schema",
				Message:   "tables is required",
				Hint:      "add at least one table with name and columns",
			}},
		},
		{
			name: "empty table name reported cleanly",
			block: spec.SchemaBlock{
				Tables: []spec.SchemaTable{
					{
						Name:    "   ",
						Columns: []spec.SchemaColumn{{Name: "id", Type: "INT"}},
					},
				},
			},
			wantErrs: []spec.ValidationError{{
				BlockType: "schema",
				Message:   "table #1: name is required",
				Hint:      "add a name to table #1",
			}},
		},
		{
			name: "collects duplicate tables, invalid role, empty columns, missing col name/type, dup col, bad FKs, and self-column FK in one pass",
			block: spec.SchemaBlock{
				Tables: []spec.SchemaTable{
					{
						Name: "users",
						Role: "fact",
						Columns: []spec.SchemaColumn{
							{Name: "id", Type: "UUID", PK: true, FK: "users.id"},
							{Name: "ID", Type: "UUID"},
							{Name: "", Type: "TEXT"},
							{Name: "email", Type: "  "},
						},
					},
					{
						Name: "USERS",
						Columns: []spec.SchemaColumn{
							{Name: "id", Type: "UUID"},
						},
					},
					{
						Name: "orders",
						Role: spec.SchemaTableRoleDomain,
						Columns: []spec.SchemaColumn{
							{Name: "id", Type: "SERIAL", PK: true},
							{Name: "ghost_id", Type: "INT", FK: "ghosts"},
							{Name: "bad_col_id", Type: "INT", FK: "users.missing_col"},
							{Name: "bad_fmt_id", Type: "INT", FK: "users."},
							{Name: "bad_tbl_col", Type: "INT", FK: "missing.id"},
						},
					},
					{
						Name: "empty_cols",
					},
				},
			},
			wantErrs: []spec.ValidationError{
				{
					BlockType: "schema",
					Message:   `table #1 (users): invalid role "fact"`,
					Hint:      "allowed: domain, join, lookup, auth, log, queue",
				},
				{
					BlockType: "schema",
					Message:   "table #1 (users): column #2 (ID): duplicate column name",
					Hint:      "use unique column names inside table #1 (users)",
				},
				{
					BlockType: "schema",
					Message:   "table #1 (users): column #3: name is required",
					Hint:      "add a name to column #3 in table #1 (users)",
				},
				{
					BlockType: "schema",
					Message:   "table #1 (users): column #4 (email): type is required",
					Hint:      "add a column type (e.g. UUID, INT, TEXT) to column #4 (email) in table #1 (users)",
				},
				{
					BlockType: "schema",
					Message:   "table #2 (USERS): duplicate table name",
					Hint:      "use unique table names within a schema block",
				},
				{
					BlockType: "schema",
					Message:   "table #4 (empty_cols): columns is required",
					Hint:      "add at least one column with name and type to table #4 (empty_cols)",
				},
				{
					BlockType: "schema",
					Message:   "table #1 (users): column #1 (id): fk cannot reference itself",
					Hint:      "point fk to a primary or unique key column (e.g. id)",
				},
				{
					BlockType: "schema",
					Message:   `table #3 (orders): column #2 (ghost_id): unknown fk target table "ghosts"`,
					Hint:      "defined tables: users, orders, empty_cols",
				},
				{
					BlockType: "schema",
					Message:   `table #3 (orders): column #3 (bad_col_id): unknown fk target column "missing_col" on table "users"`,
					Hint:      "columns on users: id, email (or use fk: users)",
				},
				{
					BlockType: "schema",
					Message:   `table #3 (orders): column #4 (bad_fmt_id): invalid fk target "users."`,
					Hint:      "use <table> or <table.column> (defined tables: users, orders, empty_cols)",
				},
				{
					BlockType: "schema",
					Message:   `table #3 (orders): column #5 (bad_tbl_col): unknown fk target table "missing"`,
					Hint:      "defined tables: users, orders, empty_cols",
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := tc.block
			if diff := cmp.Diff(tc.wantErrs, b.Validate()); diff != "" {
				t.Errorf("SchemaBlock.Validate() mismatch (-want +got):\n%s", diff)
			}
			if tc.checkPost != nil {
				tc.checkPost(t, &b)
			}
		})
	}
}

func TestSchemaBlockResolveForeignKeys_IgnoresInvalidTargets(t *testing.T) {
	if got := (*spec.SchemaBlock)(nil).ResolveForeignKeys(); got != nil {
		t.Fatalf("nil ResolveForeignKeys() = %v, want nil", got)
	}

	b := &spec.SchemaBlock{
		Tables: []spec.SchemaTable{
			{
				Name:    "users",
				Columns: []spec.SchemaColumn{{Name: "id", Type: "UUID", PK: true, FK: "users.id"}},
			},
			{
				Name: "orders",
				Columns: []spec.SchemaColumn{
					{Name: "user_id", Type: "UUID", FK: "users.missing"},
					{Name: "ok_user_id", Type: "UUID", FK: "USERS.ID"},
				},
			},
		},
	}

	want := []spec.SchemaForeignKey{
		{ChildTableIndex: 1, ColumnIndex: 1, ParentTableIndex: 0, TargetTable: "users", TargetColumn: "id"},
	}
	if diff := cmp.Diff(want, b.ResolveForeignKeys()); diff != "" {
		t.Errorf("ResolveForeignKeys() mismatch (-want +got):\n%s", diff)
	}
}

func TestTransformBlockValidate(t *testing.T) {
	t.Run("nil receiver", func(t *testing.T) {
		var b *spec.TransformBlock
		want := []spec.ValidationError{{BlockType: "transform", Message: "block is nil"}}
		if diff := cmp.Diff(want, b.Validate()); diff != "" {
			t.Errorf("(*TransformBlock)(nil).Validate() mismatch (-want +got):\n%s", diff)
		}
	})

	tests := []struct {
		name      string
		block     spec.TransformBlock
		wantErrs  []spec.ValidationError
		checkPost func(t *testing.T, b *spec.TransformBlock)
	}{
		{
			name: "valid 3-stage pipeline exercising rows, inline code, and nested snippet",
			block: spec.TransformBlock{
				Title: "Receipt Transformation",
				Stages: []spec.TransformStage{
					{
						Title: "Inbound Email",
						Badge: ".eml",
						Rows: []spec.TransformRow{
							{Label: "Tofu", Value: "£5.00", Note: "Clubcard Save £0.80"},
							{Label: "Oat Milk", Value: "Unavailable", Pruned: true},
						},
					},
					{
						Title: "Validated JSON",
						Badge: "Decimal",
						Lang:  " json ",
						Code:  `{"unit_price": "2.90"}`,
					},
					{
						Title: "Normalized Handler",
						Badge: "Go",
						Snippet: &spec.SnippetRef{
							File:      " internal/invoice.go ",
							Lines:     "10-20",
							Highlight: []int{12, 18},
						},
						Note: "Inserts into `ownership`.",
					},
				},
				Note: "Based on `tests/unit/test_receipt_data.py`.",
			},
			checkPost: func(t *testing.T, b *spec.TransformBlock) {
				t.Helper()
				if !b.Stages[0].Rows[1].Pruned {
					t.Errorf("row pruned = false, want true")
				}
				if b.Stages[1].Lang != "json" {
					t.Errorf("stage 2 lang = %q, want %q", b.Stages[1].Lang, "json")
				}
				snip := b.Stages[2].Snippet
				if snip.File != "internal/invoice.go" || snip.StartLine != 10 || snip.EndLine != 20 {
					t.Errorf("snippet = %+v, want file internal/invoice.go lines 10-20", snip)
				}
			},
		},
		{
			name: "valid 6 stages at maximum cap",
			block: spec.TransformBlock{
				Stages: []spec.TransformStage{
					{Title: "S1", Rows: []spec.TransformRow{{Label: "a"}}},
					{Title: "S2", Rows: []spec.TransformRow{{Label: "b", Pruned: true}}},
					{Title: "S3", Rows: []spec.TransformRow{{Label: "c"}}},
					{Title: "S4", Code: "x := 1"},
					{Title: "S5", Snippet: &spec.SnippetRef{File: "a.go", Lines: "1"}},
					{Title: "S6", Rows: []spec.TransformRow{{Label: "d"}}},
				},
			},
		},
		{
			name:  "empty stages",
			block: spec.TransformBlock{},
			wantErrs: []spec.ValidationError{{
				BlockType: "transform",
				Message:   "stages is required",
				Hint:      "add between 2 and 6 stages showing how data mutates across the pipeline",
			}},
		},
		{
			name: "too few stages still validates present stage",
			block: spec.TransformBlock{
				Stages: []spec.TransformStage{
					{Title: "Only One"},
				},
			},
			wantErrs: []spec.ValidationError{
				{
					BlockType: "transform",
					Message:   "transform requires between 2 and 6 stages (got 1)",
					Hint:      "provide between 2 and 6 stages",
				},
				{
					BlockType: "transform",
					Message:   "stage #1 (Only One): body is required",
					Hint:      "set exactly one of rows, code (+ optional lang), or snippet (file + lines)",
				},
			},
		},
		{
			name: "too many stages rejected",
			block: spec.TransformBlock{
				Stages: []spec.TransformStage{
					{Title: "S1", Rows: []spec.TransformRow{{Label: "a"}}},
					{Title: "S2", Rows: []spec.TransformRow{{Label: "b"}}},
					{Title: "S3", Rows: []spec.TransformRow{{Label: "c"}}},
					{Title: "S4", Rows: []spec.TransformRow{{Label: "d"}}},
					{Title: "S5", Rows: []spec.TransformRow{{Label: "e"}}},
					{Title: "S6", Rows: []spec.TransformRow{{Label: "f"}}},
					{Title: "S7", Rows: []spec.TransformRow{{Label: "g"}}},
				},
			},
			wantErrs: []spec.ValidationError{{
				BlockType: "transform",
				Message:   "transform requires between 2 and 6 stages (got 7)",
				Hint:      "provide between 2 and 6 stages",
			}},
		},
		{
			name: "multi-error collection across mixed invalid stages",
			block: spec.TransformBlock{
				Stages: []spec.TransformStage{
					{
						Title: "",
						Lang:  "go",
						Rows:  []spec.TransformRow{},
					},
					{
						Title: "Both",
						Rows:  []spec.TransformRow{{Label: "x"}},
						Code:  "x = 1",
						Snippet: &spec.SnippetRef{
							File:      "a.go",
							Lines:     "1-2",
							StartLine: 1,
							EndLine:   2,
						},
					},
					{
						Title: "Bad Rows",
						Rows: []spec.TransformRow{
							{Label: "  ", Value: "1"},
							{Label: "ok", Pruned: true},
						},
					},
					{
						Title: "Bad Snippet",
						Lang:  "go",
						Snippet: &spec.SnippetRef{
							File:      `dir\file.go`,
							Lines:     "10-5",
							Highlight: []int{0},
							StartLine: 99,
							EndLine:   100,
						},
					},
				},
			},
			wantErrs: []spec.ValidationError{
				{
					BlockType: "transform",
					Message:   "stage #1: title is required",
					Hint:      "add a concise title to stage #1",
				},
				{
					BlockType: "transform",
					Message:   "stage #1: lang is only supported with inline code",
					Hint:      "remove lang or set inline code on this stage",
				},
				{
					BlockType: "transform",
					Message:   "stage #1: rows must contain at least one item",
					Hint:      "add at least one row with a label (and optional value, note, pruned)",
				},
				{
					BlockType: "transform",
					Message:   "stage #2 (Both): cannot combine rows and code and snippet in one stage",
					Hint:      "use exactly one body kind per stage: rows, code, or snippet",
				},
				{
					BlockType: "transform",
					Message:   "stage #3 (Bad Rows): row #1: label is required",
					Hint:      "add a label to row #1",
				},
				{
					BlockType: "transform",
					Message:   "stage #4 (Bad Snippet): lang is only supported with inline code",
					Hint:      "remove lang or set inline code on this stage",
				},
				{
					BlockType: "transform",
					Message:   `stage #4 (Bad Snippet): snippet: file "dir\\file.go" contains backslash path separator`,
					Hint:      `use forward slashes "/" in repository-relative paths`,
				},
				{
					BlockType: "transform",
					Message:   `stage #4 (Bad Snippet): snippet: invalid line range "10-5": end line 5 is before start line 10`,
					Hint:      `use a 1-based line or ascending range like "42" or "42-78"`,
				},
				{
					BlockType: "transform",
					Message:   "stage #4 (Bad Snippet): snippet: highlight line 0 must be >= 1",
					Hint:      "use 1-based line numbers inside the snippet range",
				},
			},
			checkPost: func(t *testing.T, b *spec.TransformBlock) {
				t.Helper()
				if b.Stages[1].Snippet.StartLine != 0 || b.Stages[1].Snippet.EndLine != 0 {
					t.Errorf("stage 2 stale snippet bounds not cleared: %+v", b.Stages[1].Snippet)
				}
				if b.Stages[3].Snippet.StartLine != 0 || b.Stages[3].Snippet.EndLine != 0 {
					t.Errorf("stage 4 stale snippet bounds not cleared: %+v", b.Stages[3].Snippet)
				}
			},
		},
		{
			name: "valid snippet clears derived bounds when title, lang, or block stage count fails",
			block: spec.TransformBlock{
				Stages: []spec.TransformStage{
					{
						Title: "",
						Lang:  "go",
						Snippet: &spec.SnippetRef{
							File:  "internal/invoice.go",
							Lines: "10-20",
						},
					},
				},
			},
			wantErrs: []spec.ValidationError{
				{
					BlockType: "transform",
					Message:   "transform requires between 2 and 6 stages (got 1)",
					Hint:      "provide between 2 and 6 stages",
				},
				{
					BlockType: "transform",
					Message:   "stage #1: title is required",
					Hint:      "add a concise title to stage #1",
				},
				{
					BlockType: "transform",
					Message:   "stage #1: lang is only supported with inline code",
					Hint:      "remove lang or set inline code on this stage",
				},
			},
			checkPost: func(t *testing.T, b *spec.TransformBlock) {
				t.Helper()
				if b.Stages[0].Snippet.StartLine != 0 || b.Stages[0].Snippet.EndLine != 0 {
					t.Errorf("snippet bounds populated despite stage/block error: %+v", b.Stages[0].Snippet)
				}
			},
		},
		{
			name: "whitespace-only code rejected alone and as body conflict with rows",
			block: spec.TransformBlock{
				Stages: []spec.TransformStage{
					{
						Title: "Blank Code",
						Lang:  "json",
						Code:  "   \n\t",
					},
					{
						Title: "Conflict",
						Rows:  []spec.TransformRow{{Label: "a"}},
						Code:  "   ",
					},
				},
			},
			wantErrs: []spec.ValidationError{
				{
					BlockType: "transform",
					Message:   "stage #1 (Blank Code): code must not be empty",
					Hint:      "provide non-empty inline code or switch to rows / snippet",
				},
				{
					BlockType: "transform",
					Message:   "stage #2 (Conflict): cannot combine rows and code in one stage",
					Hint:      "use exactly one body kind per stage: rows, code, or snippet",
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := tc.block
			if diff := cmp.Diff(tc.wantErrs, b.Validate()); diff != "" {
				t.Errorf("TransformBlock.Validate() mismatch (-want +got):\n%s", diff)
			}
			if tc.checkPost != nil {
				tc.checkPost(t, &b)
			}
		})
	}
}

func TestScenarioBlockValidate(t *testing.T) {
	t.Run("nil receiver", func(t *testing.T) {
		var b *spec.ScenarioBlock
		want := []spec.ValidationError{{BlockType: "scenario", Message: "block is nil"}}
		if diff := cmp.Diff(want, b.Validate()); diff != "" {
			t.Errorf("(*ScenarioBlock)(nil).Validate() mismatch (-want +got):\n%s", diff)
		}
	})

	tests := []struct {
		name      string
		block     spec.ScenarioBlock
		wantErrs  []spec.ValidationError
		checkPost func(t *testing.T, b *spec.ScenarioBlock)
	}{
		{
			name: "valid multi-view simulator exercising gauge, readouts, chart, shared columns, snippet, and inline code",
			block: spec.ScenarioBlock{
				Title:    "Token Bucket & Split Lab",
				Numbered: true,
				Gauge:    &spec.ScenarioGaugeSpec{Label: "Bucket", Min: new(-3.0), Max: new(5.0), Unit: "tokens"},
				Columns: []spec.ScenarioColumn{
					{Label: "Item"},
					{Label: "Owner", Kind: " CHIP "},
					{Label: "Paid", Kind: "mono"},
				},
				Scenarios: []spec.ScenarioItem{
					{
						Label: "Initial",
						Badge: "Full",
						Tone:  " POSITIVE ",
						Title: "Starts at full burst",
						Gauge: &spec.ScenarioGauge{Value: new(5.0), Note: "burst", Tone: "positive"},
						Body:  "Starts with `tokens = 5.0`.",
						Code:  "lim := New(2, 5)",
						Lang:  " go ",
					},
					{
						Label:  "Debt Split",
						Active: true,
						Badge:  "Debt (-2.0)",
						Tone:   spec.MetricToneDanger,
						Gauge:  &spec.ScenarioGauge{Value: new(-2.0), Tone: spec.MetricToneDanger},
						Readouts: []spec.ScenarioReadout{
							{Label: "tokens", Value: "-2.0", Tone: " DANGER "},
							{Label: "delay", Value: "1.0s", Detail: "`ceil(2/2s)`"},
						},
						Chart: &spec.ChartBlock{
							Type: " stacked-bar ",
							Unit: "£",
							Items: []spec.ChartItem{
								{Label: "Alex", Value: new(7.55)},
								{Label: "Maya", Value: new(9.95)},
							},
						},
						Table: &spec.ScenarioTable{
							Rows: [][]string{
								{"Tofu", "Maya", "£5.00"},
								{"Oil", "Shared", ""},
							},
						},
						Snippet: &spec.SnippetRef{
							File:      " internal/limiter.go ",
							Lines:     "12-24",
							Highlight: []int{18},
						},
					},
				},
				Note: "Derived from `limiter_test.go`.",
			},
			checkPost: func(t *testing.T, b *spec.ScenarioBlock) {
				t.Helper()
				if b.Columns[1].Kind != spec.ScenarioColumnKindChip {
					t.Errorf("columns[1].Kind = %q, want %q", b.Columns[1].Kind, spec.ScenarioColumnKindChip)
				}
				if b.Scenarios[0].Tone != spec.MetricTonePositive {
					t.Errorf("scenario 1 Tone = %q, want %q", b.Scenarios[0].Tone, spec.MetricTonePositive)
				}
				if b.Scenarios[0].Lang != "go" {
					t.Errorf("scenario 1 Lang = %q, want %q", b.Scenarios[0].Lang, "go")
				}
				if b.Scenarios[1].Readouts[0].Tone != spec.MetricToneDanger {
					t.Errorf("scenario 2 readout Tone = %q, want %q", b.Scenarios[1].Readouts[0].Tone, spec.MetricToneDanger)
				}
				if b.Scenarios[1].Chart.Type != spec.ChartTypeStackedBar {
					t.Errorf("scenario 2 chart Type = %q, want %q", b.Scenarios[1].Chart.Type, spec.ChartTypeStackedBar)
				}
				snip := b.Scenarios[1].Snippet
				if snip.File != "internal/limiter.go" || snip.StartLine != 12 || snip.EndLine != 24 {
					t.Errorf("scenario 2 snippet = %+v, want file internal/limiter.go lines 12-24", snip)
				}
			},
		},
		{
			name: "valid 6 lightweight tabs at maximum cap",
			block: spec.ScenarioBlock{
				Scenarios: []spec.ScenarioItem{
					{Label: "S1", Body: "one"},
					{Label: "S2", Body: "two"},
					{Label: "S3", Code: "echo 3"},
					{Label: "S4", Readouts: []spec.ScenarioReadout{{Label: "k", Value: "v"}}},
					{Label: "S5", Table: &spec.ScenarioTable{
						Columns: []spec.ScenarioColumn{{Label: "Col"}},
						Rows:    [][]string{{"val"}},
					}},
					{Label: "S6", Snippet: &spec.SnippetRef{File: "a.go", Lines: "1"}},
				},
			},
		},
		{
			name:  "empty scenarios",
			block: spec.ScenarioBlock{},
			wantErrs: []spec.ValidationError{{
				BlockType: "scenario",
				Message:   "scenarios is required",
				Hint:      "add between 2 and 6 scenarios to switch between",
			}},
		},
		{
			name: "too many scenarios rejected",
			block: spec.ScenarioBlock{
				Scenarios: []spec.ScenarioItem{
					{Label: "S1", Body: "1"},
					{Label: "S2", Body: "2"},
					{Label: "S3", Body: "3"},
					{Label: "S4", Body: "4"},
					{Label: "S5", Body: "5"},
					{Label: "S6", Body: "6"},
					{Label: "S7", Body: "7"},
				},
			},
			wantErrs: []spec.ValidationError{{
				BlockType: "scenario",
				Message:   "scenario requires between 2 and 6 scenarios (got 7)",
				Hint:      "provide between 2 and 6 scenarios",
			}},
		},
		{
			name: "unused block-level gauge and columns plus duplicate active",
			block: spec.ScenarioBlock{
				Gauge:   &spec.ScenarioGaugeSpec{Min: new(0.0), Max: new(10.0)},
				Columns: []spec.ScenarioColumn{{Label: "Name"}},
				Scenarios: []spec.ScenarioItem{
					{Label: "First", Active: true, Body: "one"},
					{Label: "Second", Active: true, Body: "two"},
				},
			},
			wantErrs: []spec.ValidationError{
				{
					BlockType: "scenario",
					Message:   "scenario #2 (Second): only one scenario can set active: true",
					Hint:      "mark at most one scenario as active: true (or omit active to default to scenario #1)",
				},
				{
					BlockType: "scenario",
					Message:   "gauge is configured at block level but no scenario provides a gauge value",
					Hint:      "add gauge: {value: ...} to at least one scenario or remove top-level gauge",
				},
				{
					BlockType: "scenario",
					Message:   "columns is configured at block level but no scenario table inherits it",
					Hint:      "add a scenario table omitting columns or remove top-level columns",
				},
			},
		},
		{
			name: "multi-error collection across bounds, readouts, chart, table, and code/snippet",
			block: spec.ScenarioBlock{
				Gauge:   &spec.ScenarioGaugeSpec{Min: new(10.0), Max: new(5.0)},
				Columns: []spec.ScenarioColumn{{Label: "", Kind: "pill"}},
				Scenarios: []spec.ScenarioItem{
					{
						Label:    "",
						Tone:     "loud",
						Gauge:    &spec.ScenarioGauge{Value: nil, Tone: "bad"},
						Readouts: []spec.ScenarioReadout{},
						Chart:    &spec.ChartBlock{Type: "pie"},
						Table:    &spec.ScenarioTable{Rows: [][]string{{"a", "b"}}},
						Code:     "x := 1",
						Snippet:  &spec.SnippetRef{File: "a.go", Lines: "1-2", StartLine: 1, EndLine: 2},
					},
					{
						Label: "Empty Content",
						Lang:  "go",
					},
				},
			},
			wantErrs: []spec.ValidationError{
				{
					BlockType: "scenario",
					Message:   "gauge: min (10) must be less than max (5)",
					Hint:      "set min strictly smaller than max",
				},
				{
					BlockType: "scenario",
					Message:   "columns: column #1: label is required",
					Hint:      "add a label to column #1",
				},
				{
					BlockType: "scenario",
					Message:   `columns: column #1: invalid kind "pill"`,
					Hint:      "allowed: text, mono, chip",
				},
				{
					BlockType: "scenario",
					Message:   "scenario #1: label is required",
					Hint:      "add a short tab/step label to scenario #1",
				},
				{
					BlockType: "scenario",
					Message:   `scenario #1: invalid tone "loud"`,
					Hint:      "allowed: neutral, positive, warning, danger",
				},
				{
					BlockType: "scenario",
					Message:   "scenario #1: gauge: value is required",
					Hint:      "set a finite numeric value within the top-level gauge min..max range",
				},
				{
					BlockType: "scenario",
					Message:   `scenario #1: gauge: invalid tone "bad"`,
					Hint:      "allowed: neutral, positive, warning, danger",
				},
				{
					BlockType: "scenario",
					Message:   "scenario #1: readouts: must contain at least one item",
					Hint:      "add at least one readout with label and value or remove readouts",
				},
				{
					BlockType: "scenario",
					Message:   `scenario #1: chart: invalid chart type "pie"`,
					Hint:      "allowed: bar, stacked-bar, donut, line, grouped-bar",
				},
				{
					BlockType: "scenario",
					Message:   "scenario #1: chart: items is required",
					Hint:      "add at least one item with label and value",
				},
				{
					BlockType: "scenario",
					Message:   "scenario #1: table: row #1 has 2 cells (expected 1 to match columns)",
					Hint:      "provide exactly 1 cell values per row",
				},
				{
					BlockType: "scenario",
					Message:   "scenario #1: cannot combine code and snippet in one scenario",
					Hint:      "use either inline code (+ optional lang) or snippet (file + lines)",
				},
				{
					BlockType: "scenario",
					Message:   "scenario #2 (Empty Content): lang is only supported with inline code",
					Hint:      "remove lang or set inline code on this scenario",
				},
				{
					BlockType: "scenario",
					Message:   "scenario #2 (Empty Content): must include at least one content view",
					Hint:      "add at least one of body, gauge, readouts, chart, table, code, or snippet",
				},
			},
			checkPost: func(t *testing.T, b *spec.ScenarioBlock) {
				t.Helper()
				if b.Scenarios[0].Snippet.StartLine != 0 || b.Scenarios[0].Snippet.EndLine != 0 {
					t.Errorf("stale snippet bounds not cleared: %+v", b.Scenarios[0].Snippet)
				}
			},
		},
		{
			name: "gauge out of bounds and missing top-level bounds plus table missing columns",
			block: spec.ScenarioBlock{
				Gauge: &spec.ScenarioGaugeSpec{Min: new(-3.0), Max: new(5.0)},
				Scenarios: []spec.ScenarioItem{
					{
						Label: "Over Max",
						Gauge: &spec.ScenarioGauge{Value: new(6.0)},
					},
					{
						Label: "No Cols",
						Table: &spec.ScenarioTable{Rows: [][]string{{"a"}}},
					},
				},
			},
			wantErrs: []spec.ValidationError{
				{
					BlockType: "scenario",
					Message:   "scenario #1 (Over Max): gauge: value 6 is outside gauge range [-3, 5]",
					Hint:      "use a value between -3 and 5 or widen top-level gauge min/max",
				},
				{
					BlockType: "scenario",
					Message:   "scenario #2 (No Cols): table: columns is required",
					Hint:      "set columns on this table or define shared top-level columns on the scenario block",
				},
			},
		},
		{
			name: "scenario gauge without block-level bounds and non-finite numbers",
			block: spec.ScenarioBlock{
				Scenarios: []spec.ScenarioItem{
					{
						Label: "No Bounds",
						Gauge: &spec.ScenarioGauge{Value: new(math.NaN())},
					},
					{
						Label:   "Snippet + Lang",
						Lang:    "go",
						Snippet: &spec.SnippetRef{File: "a.go", Lines: "1-2"},
					},
				},
			},
			wantErrs: []spec.ValidationError{
				{
					BlockType: "scenario",
					Message:   "scenario #1 (No Bounds): gauge: requires top-level gauge bounds",
					Hint:      "add a top-level gauge: {min, max, label, unit} definition to the scenario block",
				},
				{
					BlockType: "scenario",
					Message:   "scenario #1 (No Bounds): gauge: value must be a finite number",
					Hint:      "set a finite numeric value within the top-level gauge min..max range",
				},
				{
					BlockType: "scenario",
					Message:   "scenario #2 (Snippet + Lang): lang is only supported with inline code",
					Hint:      "remove lang (syntax highlighting is inferred from the snippet file path)",
				},
			},
			checkPost: func(t *testing.T, b *spec.ScenarioBlock) {
				t.Helper()
				if b.Scenarios[1].Snippet.StartLine != 0 || b.Scenarios[1].Snippet.EndLine != 0 {
					t.Errorf("snippet bounds populated despite error: %+v", b.Scenarios[1].Snippet)
				}
			},
		},
		{
			name: "gauge span overflow and unused block columns when all tables override columns",
			block: spec.ScenarioBlock{
				Gauge:   &spec.ScenarioGaugeSpec{Min: new(-1e308), Max: new(1e308)},
				Columns: []spec.ScenarioColumn{{Label: "Unused"}},
				Scenarios: []spec.ScenarioItem{
					{
						Label: "One",
						Gauge: &spec.ScenarioGauge{Value: new(0.0)},
						Table: &spec.ScenarioTable{
							Columns: []spec.ScenarioColumn{{Label: "Custom"}},
							Rows:    [][]string{{"val"}},
						},
					},
					{
						Label: "Two",
						Body:  "second",
					},
				},
			},
			wantErrs: []spec.ValidationError{
				{
					BlockType: "scenario",
					Message:   "gauge: range [-1e+308, 1e+308] overflows float64 span",
					Hint:      "choose smaller finite min and max bounds whose difference fits in float64",
				},
				{
					BlockType: "scenario",
					Message:   "columns is configured at block level but no scenario table inherits it",
					Hint:      "add a scenario table omitting columns or remove top-level columns",
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := tc.block
			if diff := cmp.Diff(tc.wantErrs, b.Validate()); diff != "" {
				t.Errorf("ScenarioBlock.Validate() mismatch (-want +got):\n%s", diff)
			}
			if tc.checkPost != nil {
				tc.checkPost(t, &b)
			}
		})
	}
}

func TestSchemaBlockRejectsControlCharOnlyNames(t *testing.T) {
	t.Parallel()

	block := &spec.SchemaBlock{
		Tables: []spec.SchemaTable{
			{
				Name: "\x07\x1f",
				Columns: []spec.SchemaColumn{
					{Name: "\x00\x0b", Type: "UUID"},
				},
			},
		},
	}

	wantErrs := []spec.ValidationError{
		{
			BlockType: "schema",
			Message:   "table #1: name must contain visible characters",
			Hint:      "use a printable table name for table #1",
		},
		{
			BlockType: "schema",
			Message:   "table #1 (\x07\x1f): column #1: name must contain visible characters",
			Hint:      "use a printable column name for column #1 in table #1 (\x07\x1f)",
		},
	}
	if diff := cmp.Diff(wantErrs, block.Validate()); diff != "" {
		t.Errorf("SchemaBlock.Validate() mismatch (-want +got):\n%s", diff)
	}
}
