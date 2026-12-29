package spec_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/vmarin93/braid/internal/spec"
)

func TestParseAccentColor(t *testing.T) {
	tests := []struct {
		name     string
		raw      string
		want     spec.AccentColor
		wantErr  bool
		wantHint string
	}{
		{name: "blue", raw: "blue", want: spec.AccentColorBlue},
		{name: "violet", raw: "violet", want: spec.AccentColorViolet},
		{name: "teal", raw: "teal", want: spec.AccentColorTeal},
		{name: "green", raw: "green", want: spec.AccentColorGreen},
		{name: "amber", raw: "amber", want: spec.AccentColorAmber},
		{name: "rose", raw: "rose", want: spec.AccentColorRose},
		{name: "orange", raw: "orange", want: spec.AccentColorOrange},
		{name: "cyan", raw: "cyan", want: spec.AccentColorCyan},
		{name: "trims whitespace and normalizes case", raw: "  Teal \t", want: spec.AccentColorTeal},
		{name: "empty is invalid", raw: "", wantErr: true, wantHint: "blue, violet, teal, green, amber, rose, orange, cyan"},
		{name: "unknown color is invalid", raw: "magenta", wantErr: true, wantHint: "blue, violet, teal, green, amber, rose, orange, cyan"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := spec.ParseAccentColor(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseAccentColor(%q) error = nil, want error", tc.raw)
				}
				if got != "" {
					t.Errorf("ParseAccentColor(%q) = %q, want empty on error", tc.raw, got)
				}
				if !strings.Contains(err.Error(), tc.wantHint) {
					t.Errorf("ParseAccentColor(%q) error = %q, want hint containing %q", tc.raw, err.Error(), tc.wantHint)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseAccentColor(%q) unexpected error: %v", tc.raw, err)
			}
			if got != tc.want {
				t.Errorf("ParseAccentColor(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestParseMetricTone(t *testing.T) {
	tests := []struct {
		name     string
		raw      string
		want     spec.MetricTone
		wantErr  bool
		wantHint string
	}{
		{name: "neutral", raw: "neutral", want: spec.MetricToneNeutral},
		{name: "positive", raw: "positive", want: spec.MetricTonePositive},
		{name: "warning", raw: "warning", want: spec.MetricToneWarning},
		{name: "danger", raw: "danger", want: spec.MetricToneDanger},
		{name: "trims whitespace and normalizes case", raw: "  WARNING \t", want: spec.MetricToneWarning},
		{name: "empty is invalid", raw: "", wantErr: true, wantHint: "neutral, positive, warning, danger"},
		{name: "unknown value is invalid", raw: "loud", wantErr: true, wantHint: "neutral, positive, warning, danger"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := spec.ParseMetricTone(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseMetricTone(%q) error = nil, want error", tc.raw)
				}
				if got != "" {
					t.Errorf("ParseMetricTone(%q) = %q, want empty on error", tc.raw, got)
				}
				if !strings.Contains(err.Error(), tc.wantHint) {
					t.Errorf("ParseMetricTone(%q) error = %q, want hint containing %q", tc.raw, err.Error(), tc.wantHint)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseMetricTone(%q) unexpected error: %v", tc.raw, err)
			}
			if got != tc.want {
				t.Errorf("ParseMetricTone(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestParseChartType(t *testing.T) {
	tests := []struct {
		name     string
		raw      string
		want     spec.ChartType
		wantErr  bool
		wantHint string
	}{
		{name: "bar", raw: "bar", want: spec.ChartTypeBar},
		{name: "stacked-bar", raw: "stacked-bar", want: spec.ChartTypeStackedBar},
		{name: "donut", raw: "donut", want: spec.ChartTypeDonut},
		{name: "line", raw: "line", want: spec.ChartTypeLine},
		{name: "grouped-bar", raw: "grouped-bar", want: spec.ChartTypeGroupedBar},
		{name: "trims whitespace and normalizes case", raw: " Grouped-Bar ", want: spec.ChartTypeGroupedBar},
		{name: "empty is invalid", raw: "", wantErr: true, wantHint: "bar, stacked-bar, donut, line, grouped-bar"},
		{name: "unknown chart type is invalid", raw: "pie", wantErr: true, wantHint: "bar, stacked-bar, donut, line, grouped-bar"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := spec.ParseChartType(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseChartType(%q) error = nil, want error", tc.raw)
				}
				if got != "" {
					t.Errorf("ParseChartType(%q) = %q, want empty on error", tc.raw, got)
				}
				if !strings.Contains(err.Error(), tc.wantHint) {
					t.Errorf("ParseChartType(%q) error = %q, want hint containing %q", tc.raw, err.Error(), tc.wantHint)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseChartType(%q) unexpected error: %v", tc.raw, err)
			}
			if got != tc.want {
				t.Errorf("ParseChartType(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestParseCalloutSeverity(t *testing.T) {
	tests := []struct {
		name     string
		raw      string
		want     spec.CalloutSeverity
		wantErr  bool
		wantHint string
	}{
		{name: "info", raw: "info", want: spec.CalloutSeverityInfo},
		{name: "tip", raw: "tip", want: spec.CalloutSeverityTip},
		{name: "warning", raw: "warning", want: spec.CalloutSeverityWarning},
		{name: "danger", raw: "danger", want: spec.CalloutSeverityDanger},
		{name: "trims whitespace and normalizes case", raw: "\nDanger ", want: spec.CalloutSeverityDanger},
		{name: "empty is invalid", raw: "", wantErr: true, wantHint: "info, tip, warning, danger"},
		{name: "unknown severity is invalid", raw: "critical", wantErr: true, wantHint: "info, tip, warning, danger"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := spec.ParseCalloutSeverity(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseCalloutSeverity(%q) error = nil, want error", tc.raw)
				}
				if got != "" {
					t.Errorf("ParseCalloutSeverity(%q) = %q, want empty on error", tc.raw, got)
				}
				if !strings.Contains(err.Error(), tc.wantHint) {
					t.Errorf("ParseCalloutSeverity(%q) error = %q, want hint containing %q", tc.raw, err.Error(), tc.wantHint)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseCalloutSeverity(%q) unexpected error: %v", tc.raw, err)
			}
			if got != tc.want {
				t.Errorf("ParseCalloutSeverity(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestParseSchemaTableRole(t *testing.T) {
	tests := []struct {
		name     string
		raw      string
		want     spec.SchemaTableRole
		wantErr  bool
		wantHint string
	}{
		{name: "domain", raw: "domain", want: spec.SchemaTableRoleDomain},
		{name: "join", raw: "join", want: spec.SchemaTableRoleJoin},
		{name: "lookup", raw: "lookup", want: spec.SchemaTableRoleLookup},
		{name: "auth", raw: "auth", want: spec.SchemaTableRoleAuth},
		{name: "log", raw: "log", want: spec.SchemaTableRoleLog},
		{name: "queue", raw: "queue", want: spec.SchemaTableRoleQueue},
		{name: "trims whitespace and normalizes case", raw: "  Lookup \t", want: spec.SchemaTableRoleLookup},
		{name: "empty is invalid", raw: "", wantErr: true, wantHint: "domain, join, lookup, auth, log, queue"},
		{name: "unknown role is invalid", raw: "fact", wantErr: true, wantHint: "domain, join, lookup, auth, log, queue"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := spec.ParseSchemaTableRole(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseSchemaTableRole(%q) error = nil, want error", tc.raw)
				}
				if got != "" {
					t.Errorf("ParseSchemaTableRole(%q) = %q, want empty on error", tc.raw, got)
				}
				if !strings.Contains(err.Error(), tc.wantHint) {
					t.Errorf("ParseSchemaTableRole(%q) error = %q, want hint containing %q", tc.raw, err.Error(), tc.wantHint)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseSchemaTableRole(%q) unexpected error: %v", tc.raw, err)
			}
			if got != tc.want {
				t.Errorf("ParseSchemaTableRole(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestParseScenarioColumnKind(t *testing.T) {
	tests := []struct {
		name     string
		raw      string
		want     spec.ScenarioColumnKind
		wantErr  bool
		wantHint string
	}{
		{name: "text", raw: "text", want: spec.ScenarioColumnKindText},
		{name: "mono", raw: "mono", want: spec.ScenarioColumnKindMono},
		{name: "chip", raw: "chip", want: spec.ScenarioColumnKindChip},
		{name: "trims whitespace and normalizes case", raw: "  Chip \t", want: spec.ScenarioColumnKindChip},
		{name: "empty is invalid", raw: "", wantErr: true, wantHint: "text, mono, chip"},
		{name: "unknown kind is invalid", raw: "badge", wantErr: true, wantHint: "text, mono, chip"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := spec.ParseScenarioColumnKind(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseScenarioColumnKind(%q) error = nil, want error", tc.raw)
				}
				if got != "" {
					t.Errorf("ParseScenarioColumnKind(%q) = %q, want empty on error", tc.raw, got)
				}
				if !strings.Contains(err.Error(), tc.wantHint) {
					t.Errorf("ParseScenarioColumnKind(%q) error = %q, want hint containing %q", tc.raw, err.Error(), tc.wantHint)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseScenarioColumnKind(%q) unexpected error: %v", tc.raw, err)
			}
			if got != tc.want {
				t.Errorf("ParseScenarioColumnKind(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestValidationErrorString(t *testing.T) {
	tests := []struct {
		name string
		err  spec.ValidationError
		want string
	}{
		{
			name: "all fields populated",
			err: spec.ValidationError{
				BlockIndex: 2,
				BlockType:  "chart",
				Line:       42,
				Message:    `invalid chart type "pie"`,
				Hint:       "allowed: bar, stacked-bar, donut",
			},
			want: `line 42: block #2 (chart): invalid chart type "pie" (hint: allowed: bar, stacked-bar, donut)`,
		},
		{
			name: "frontmatter level without block index or hint",
			err: spec.ValidationError{
				BlockType: "frontmatter",
				Line:      5,
				Message:   `unknown field "titel"`,
			},
			want: `line 5: frontmatter: unknown field "titel"`,
		},
		{
			name: "block index without line or block type",
			err: spec.ValidationError{
				BlockIndex: 3,
				Message:    "missing required items",
			},
			want: "block #3: missing required items",
		},
		{
			name: "message only",
			err: spec.ValidationError{
				Message: "empty document",
			},
			want: "empty document",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.err.String()
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("ValidationError.String() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestValidationErrors(t *testing.T) {
	t.Run("empty collector returns untyped nil error", func(t *testing.T) {
		var errs spec.ValidationErrors
		if err := errs.Err(); err != nil {
			t.Fatalf("empty ValidationErrors.Err() = %v, want nil", err)
		}
		if got := errs.Error(); got != "" {
			t.Errorf("empty ValidationErrors.Error() = %q, want empty string", got)
		}
	})

	t.Run("nil pointer collector is safe", func(t *testing.T) {
		var errs *spec.ValidationErrors
		if err := errs.Err(); err != nil {
			t.Fatalf("nil ValidationErrors.Err() = %v, want nil", err)
		}
		if got := errs.Error(); got != "" {
			t.Errorf("nil ValidationErrors.Error() = %q, want empty string", got)
		}
	})

	t.Run("single error uses singular header", func(t *testing.T) {
		var errs spec.ValidationErrors
		errs.Add(spec.ValidationError{
			BlockIndex: 1,
			BlockType:  "snippet",
			Line:       18,
			Message:    "file not found",
			Hint:       "check path relative to --root",
		})

		err := errs.Err()
		if err == nil {
			t.Fatal("ValidationErrors.Err() = nil, want non-nil error")
		}

		want := "validation failed (1 error):\n  - line 18: block #1 (snippet): file not found (hint: check path relative to --root)"
		if diff := cmp.Diff(want, err.Error()); diff != "" {
			t.Errorf("ValidationErrors.Error() mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("multiple errors format all items and unwrap via errors.As", func(t *testing.T) {
		first := spec.ValidationError{
			BlockIndex: 2,
			BlockType:  "chart",
			Line:       42,
			Message:    `invalid chart type "pie"`,
			Hint:       "allowed: bar, stacked-bar, donut",
		}
		second := spec.ValidationError{
			BlockIndex: 4,
			BlockType:  "snippet",
			Line:       68,
			Message:    "line range 50-120 exceeds file length",
			Hint:       "invoice.go has 81 lines",
		}

		var errs spec.ValidationErrors
		errs.Add(first)
		errs.Add(second)

		err := errs.Err()
		if err == nil {
			t.Fatal("ValidationErrors.Err() = nil, want non-nil error")
		}

		var gotTarget *spec.ValidationErrors
		if !errors.As(err, &gotTarget) {
			t.Fatalf("errors.As(err, &gotTarget) = false, want true")
		}

		wantSlice := spec.ValidationErrors{first, second}
		if diff := cmp.Diff(wantSlice, *gotTarget); diff != "" {
			t.Errorf("unwrapped ValidationErrors mismatch (-want +got):\n%s", diff)
		}

		wantText := strings.Join([]string{
			"validation failed (2 errors):",
			`  - line 42: block #2 (chart): invalid chart type "pie" (hint: allowed: bar, stacked-bar, donut)`,
			"  - line 68: block #4 (snippet): line range 50-120 exceeds file length (hint: invoice.go has 81 lines)",
		}, "\n")
		if diff := cmp.Diff(wantText, err.Error()); diff != "" {
			t.Errorf("ValidationErrors.Error() mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("Sort orders by line then block index stably", func(t *testing.T) {
		var nilErrs *spec.ValidationErrors
		nilErrs.Sort() // must not panic

		errs := spec.ValidationErrors{
			{Line: 86, BlockIndex: 4, BlockType: "snippet", Message: "line out of range"},
			{Line: 16, BlockIndex: 2, BlockType: "chart", Message: "second on line 16"},
			{Line: 16, BlockIndex: 1, BlockType: "d2", Message: "block 1 on line 16"},
			{Line: 16, BlockIndex: 2, BlockType: "chart", Message: "third on line 16"},
			{Line: 1, BlockType: "frontmatter", Message: "bad metric"},
			{Line: 0, Message: "document-level error"},
		}
		errs.Sort()

		want := spec.ValidationErrors{
			{Line: 0, Message: "document-level error"},
			{Line: 1, BlockType: "frontmatter", Message: "bad metric"},
			{Line: 16, BlockIndex: 1, BlockType: "d2", Message: "block 1 on line 16"},
			{Line: 16, BlockIndex: 2, BlockType: "chart", Message: "second on line 16"},
			{Line: 16, BlockIndex: 2, BlockType: "chart", Message: "third on line 16"},
			{Line: 86, BlockIndex: 4, BlockType: "snippet", Message: "line out of range"},
		}
		if diff := cmp.Diff(want, errs); diff != "" {
			t.Errorf("ValidationErrors.Sort() mismatch (-want +got):\n%s", diff)
		}
	})
}
