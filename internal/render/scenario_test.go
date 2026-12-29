package render

import (
	"errors"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/net/html"

	"github.com/vmarin93/braid/internal/resolver"
	"github.com/vmarin93/braid/internal/spec"
)

func TestRenderScenario_AllViewsAndConsistentChipHues(t *testing.T) {
	t.Parallel()

	reader := &fakeSnippetReader{
		slices: map[string]resolver.SliceResult{
			"internal/limiter.go": {
				Path:       "internal/limiter.go",
				Filename:   "limiter.go",
				StartLine:  12,
				EndLine:    14,
				TotalLines: 50,
				Content:    "func reserve(n int) int {\n\treturn -n\n}",
			},
		},
	}

	minV := -3.0
	maxV := 5.0
	v1 := 5.0
	v2 := -2.0
	c1 := 7.55
	c2 := 9.95

	block := &spec.ScenarioBlock{
		BlockIndex: 2,
		SourceLine: 18,
		Title:      "Token Bucket & Cost Split Lab",
		Numbered:   true,
		Gauge:      &spec.ScenarioGaugeSpec{Label: "Bucket", Min: &minV, Max: &maxV, Unit: "tokens"},
		Columns: []spec.ScenarioColumn{
			{Label: "Product"},
			{Label: "Owner", Kind: spec.ScenarioColumnKindChip},
			{Label: "Paid", Kind: spec.ScenarioColumnKindMono},
		},
		Scenarios: []spec.ScenarioItem{
			{
				Label: "Initial",
				Badge: "Full",
				Tone:  spec.MetricTonePositive,
				Title: "Starts at full burst",
				Gauge: &spec.ScenarioGauge{Value: &v1, Note: "`burst = 5`", Tone: spec.MetricTonePositive},
				Readouts: []spec.ScenarioReadout{
					{Label: "tokens", Value: "+5.0", Detail: "ready", Tone: spec.MetricTonePositive},
				},
				Body: "Bucket begins with `tokens = 5.0`.",
				Table: &spec.ScenarioTable{
					Title: "Receipt Rows",
					Rows: [][]string{
						{"Tofu", "Alex", "**£5.00**"},
						{"Oil", "Maya", "**£6.40**"},
					},
				},
				Lang: "go",
				Code: "lim := New(2, 5)\n",
			},
			{
				Label:  "Debt Split",
				Active: true,
				Badge:  "Debt (-2.0)",
				Tone:   spec.MetricToneDanger,
				Title:  "Reserving ahead creates debt",
				Gauge:  &spec.ScenarioGauge{Value: &v2, Note: "wait 1.0s"},
				Chart: &spec.ChartBlock{
					Type: spec.ChartTypeStackedBar,
					Unit: "£",
					Items: []spec.ChartItem{
						{Label: "Alex", Value: &c1},
						{Label: "Maya", Value: &c2},
					},
				},
				Table: &spec.ScenarioTable{
					Rows: [][]string{
						{"Tofu", "Maya", "£5.00"},
						{"Oil", "Shared", "£6.40"},
						{"Fee", "", "£3.50"},
					},
				},
				Snippet: &spec.SnippetRef{
					File:      "internal/limiter.go",
					Lines:     "12-14",
					Highlight: []int{13},
					StartLine: 12,
					EndLine:   14,
				},
			},
		},
		Note: "Based on `limiter_test.go`.",
	}

	gotHTML, valErrs, err := RenderScenario(block, 3, reader)
	if err != nil {
		t.Fatalf("RenderScenario() unexpected error: %v", err)
	}
	if len(valErrs) > 0 {
		t.Fatalf("RenderScenario() unexpected validation errors: %v", valErrs)
	}

	got := string(gotHTML)
	if _, parseErr := html.Parse(strings.NewReader(got)); parseErr != nil {
		t.Fatalf("RenderScenario() emitted malformed HTML: %v", parseErr)
	}

	mustContain := []string{
		`<figure class="braid-scenario" role="group" aria-label="Token Bucket &amp; Cost Split Lab">`,
		`name="braid-scen-3"`,
		`data-scen-opt="1"`,
		`data-scen-opt="2" class="visually-hidden" checked`,
		`<span class="braid-scenario-tab-num" aria-hidden="true">01</span>`,
		`<span class="braid-scenario-tab-num" aria-hidden="true">02</span>`,
		`data-scen-panel="1" data-scen-heading="01 · Initial"`,
		`data-scen-panel="2" data-scen-heading="02 · Debt Split"`,
		`<details class="braid-scenario-code-wrap braid-code-shell braid-code-disclosure">`,
		`<summary class="braid-scenario-code-meta braid-code-bar">`,
		`<span class="braid-scenario-code-label">Code</span>`,
		`class="braid-scenario-code braid-code-frame braid-code-inline"`,
		`class="braid-scenario-code braid-code-frame"`,
		`role="meter" aria-valuemin="-3" aria-valuemax="5" aria-valuenow="5"`,
		`role="meter" aria-valuemin="-3" aria-valuemax="5" aria-valuenow="-2"`,
		`--zero-pct: 37.5%`,
		`data-sign="negative"`,
		`--fill-start: 12.5%; --fill-width: 25%`,
		`class="braid-scenario-readouts"`,
		`class="braid-chart braid-chart-stacked-bar"`,
		`<div class="braid-scenario-table-wrap" role="region" aria-label="Receipt Rows" tabindex="0">`,
		`<th scope="row" data-kind="text">Tofu</th>`,
		`<span class="braid-scenario-chip" data-chip-hue="blue">Alex</span>`,
		`<span class="braid-scenario-chip" data-chip-hue="violet">Maya</span>`,
		`<span class="braid-scenario-chip" data-chip-hue="teal">Shared</span>`,
		`<code class="braid-scenario-path braid-code-path">internal/limiter.go</code>`,
		`<span class="braid-scenario-lines braid-code-lines">L12–14</span>`,
		`<div class="braid-prose braid-scenario-note"><p>Based on <code>limiter_test.go</code>.</p></div>`,
	}
	for _, want := range mustContain {
		if !strings.Contains(got, want) {
			t.Errorf("RenderScenario() missing %q\nHTML:\n%s", want, got)
		}
	}

	// Verify Maya received the exact same hue ("violet") across both scenarios.
	if count := strings.Count(got, `<span class="braid-scenario-chip" data-chip-hue="violet">Maya</span>`); count != 2 {
		t.Errorf("Maya chip hue count = %d, want 2 consistent violet chips", count)
	}
	// Empty chip cell should render plain empty <td> without an empty chip pill.
	if strings.Contains(got, `<span class="braid-scenario-chip" data-chip-hue="">`) {
		t.Errorf("empty chip cell should not render a chip span")
	}

	lower := strings.ToLower(got)
	if strings.Contains(lower, "<script") {
		t.Errorf("RenderScenario() unexpectedly emitted <script>")
	}
}

func TestRenderScenario_DefaultsFirstScenarioActiveAndEscapesUntrustedContent(t *testing.T) {
	t.Parallel()

	block := &spec.ScenarioBlock{
		Title: `<script>alert(1)</script>`,
		Scenarios: []spec.ScenarioItem{
			{
				Label: `<img src=x onerror=alert(1)>`,
				Badge: `<b>Badge</b>`,
				Body:  `Click [bad](javascript:alert(1)) or <script>evil()</script>.`,
			},
			{
				Label: "Second",
				Code:  "<script>x()</script>",
			},
		},
	}

	gotHTML, valErrs, err := RenderScenario(block, 0, nil)
	if err != nil || len(valErrs) > 0 {
		t.Fatalf("RenderScenario() got err=%v valErrs=%v", err, valErrs)
	}

	got := string(gotHTML)
	if !strings.Contains(got, `name="braid-scen-1" data-scen-opt="1" class="visually-hidden" checked`) {
		t.Errorf("first scenario should default to checked with group name braid-scen-1:\n%s", got)
	}
	if strings.Contains(strings.ToLower(got), "<script") || strings.Contains(strings.ToLower(got), "javascript:") {
		t.Errorf("RenderScenario() leaked unescaped script or javascript URL:\n%s", got)
	}
}

func TestRenderScenario_AccumulatesSnippetErrorsAndSurfacesRuntimeErrors(t *testing.T) {
	t.Parallel()

	t.Run("nil block returns error", func(t *testing.T) {
		t.Parallel()
		_, _, err := RenderScenario(nil, 1, nil)
		if err == nil {
			t.Fatal("RenderScenario(nil) error = nil, want error")
		}
	})

	t.Run("nil reader with snippet returns missing root validation error", func(t *testing.T) {
		t.Parallel()
		block := &spec.ScenarioBlock{
			BlockIndex: 4,
			SourceLine: 30,
			Scenarios: []spec.ScenarioItem{
				{Label: "A", Body: "ok"},
				{Label: "B", Snippet: &spec.SnippetRef{File: "a.go", Lines: "1-2", StartLine: 1, EndLine: 2}},
			},
		}
		_, valErrs, err := RenderScenario(block, 1, nil)
		if err != nil {
			t.Fatalf("unexpected runtime error: %v", err)
		}
		want := []spec.ValidationError{{
			BlockIndex: 4,
			BlockType:  "scenario",
			Line:       30,
			Message:    "cannot resolve snippet without a repository root",
			Hint:       "run inside a git repository or pass --root to point at the repository root",
		}}
		if diff := cmp.Diff(want, valErrs); diff != "" {
			t.Errorf("ValidationErrors mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("collects snippet errors across multiple scenarios in one pass", func(t *testing.T) {
		t.Parallel()
		reader := &fakeSnippetReader{
			errs: map[string]error{
				"missing1.go": os.ErrNotExist,
				"missing2.go": resolver.ErrLineOutOfRange,
			},
		}
		block := &spec.ScenarioBlock{
			BlockIndex: 5,
			SourceLine: 44,
			Scenarios: []spec.ScenarioItem{
				{Label: "First", Snippet: &spec.SnippetRef{File: "missing1.go", Lines: "1-2", StartLine: 1, EndLine: 2}},
				{Label: "Second", Snippet: &spec.SnippetRef{File: "missing2.go", Lines: "1-99", StartLine: 1, EndLine: 99}},
			},
		}

		htmlOut, valErrs, err := RenderScenario(block, 1, reader)
		if err != nil {
			t.Fatalf("unexpected runtime error: %v", err)
		}
		if htmlOut != "" {
			t.Errorf("expected empty HTML when snippet validation fails, got %q", htmlOut)
		}
		want := []spec.ValidationError{
			{
				BlockIndex: 5,
				BlockType:  "scenario",
				Line:       44,
				Message:    `scenario #1 (First): snippet: snippet file "missing1.go" not found`,
				Hint:       "verify the repository-relative path in file",
			},
			{
				BlockIndex: 5,
				BlockType:  "scenario",
				Line:       44,
				Message:    "scenario #2 (Second): snippet: " + resolver.ErrLineOutOfRange.Error(),
				Hint:       "adjust lines to fit within the file's actual line count",
			},
		}
		if diff := cmp.Diff(want, valErrs); diff != "" {
			t.Errorf("ValidationErrors mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("unexpected I/O error returned as runtime error", func(t *testing.T) {
		t.Parallel()
		boom := errors.New("disk I/O failure")
		reader := &fakeSnippetReader{
			errs: map[string]error{"io.go": boom},
		}
		block := &spec.ScenarioBlock{
			Scenarios: []spec.ScenarioItem{
				{Label: "First", Snippet: &spec.SnippetRef{File: "io.go", Lines: "1", StartLine: 1, EndLine: 1}},
				{Label: "Second", Body: "ok"},
			},
		}
		_, valErrs, err := RenderScenario(block, 1, reader)
		if !errors.Is(err, boom) {
			t.Fatalf("error = %v, want wrapped %v", err, boom)
		}
		if len(valErrs) > 0 {
			t.Errorf("valErrs = %v, want none on runtime error", valErrs)
		}
	})
}

func TestRenderScenario_GaugeAndTableBoundaryEdgeCases(t *testing.T) {
	t.Parallel()

	t.Run("unsigned gauge, negative zero normalization, 1-col table override, and markdown chip normalization", func(t *testing.T) {
		t.Parallel()

		negZero := math.Copysign(0, -1)
		block := &spec.ScenarioBlock{
			Gauge: &spec.ScenarioGaugeSpec{Label: "Progress", Min: new(0.0), Max: new(100.0), Unit: "%"},
			Scenarios: []spec.ScenarioItem{
				{
					Label: "Zero",
					Gauge: &spec.ScenarioGauge{Value: &negZero},
					Table: &spec.ScenarioTable{
						Columns: []spec.ScenarioColumn{{Label: "Owner", Kind: spec.ScenarioColumnKindChip}},
						Rows: [][]string{
							{"Maya"},
							{"![](stripped.png)"},
						},
					},
				},
				{
					Label: "Half",
					Gauge: &spec.ScenarioGauge{Value: new(50.0)},
					Table: &spec.ScenarioTable{
						Columns: []spec.ScenarioColumn{{Label: "Owner", Kind: spec.ScenarioColumnKindChip}},
						Rows: [][]string{
							{"**Maya**"},
						},
					},
				},
			},
		}

		gotHTML, valErrs, err := RenderScenario(block, 1, nil)
		if err != nil || len(valErrs) > 0 {
			t.Fatalf("RenderScenario() err=%v valErrs=%v", err, valErrs)
		}
		got := string(gotHTML)
		if strings.Contains(got, "braid-scenario-gauge-zero") || strings.Contains(got, "data-sign=") {
			t.Errorf("unsigned gauge should not emit zero line or sign attribute:\n%s", got)
		}
		if strings.Contains(got, `aria-valuenow="-0"`) {
			t.Errorf("negative zero should normalize to 0:\n%s", got)
		}
		// 1-column table must use <td> rather than <th scope="row">.
		if strings.Contains(got, `<th scope="row"`) {
			t.Errorf("1-column table should not render row headers:\n%s", got)
		}
		// Stripped image in chip column must not render an empty chip span.
		if strings.Contains(got, `<span class="braid-scenario-chip" data-chip-hue="violet"></span>`) ||
			strings.Contains(got, `data-chip-hue="">`) {
			t.Errorf("empty rendered chip should not emit chip pill:\n%s", got)
		}
		// "Maya" and "**Maya**" must share the first-seen hue ("blue").
		if !strings.Contains(got, `<span class="braid-scenario-chip" data-chip-hue="blue">Maya</span>`) ||
			!strings.Contains(got, `<span class="braid-scenario-chip" data-chip-hue="blue"><strong>Maya</strong></span>`) {
			t.Errorf("markdown-formatted chip should share hue with plain text chip:\n%s", got)
		}
	})

	t.Run("asymmetric signed gauge hides colliding 0 label while keeping tick, and clamps aria-valuenow", func(t *testing.T) {
		t.Parallel()

		block := &spec.ScenarioBlock{
			Gauge: &spec.ScenarioGaugeSpec{Min: new(-1.0), Max: new(100.0)},
			Scenarios: []spec.ScenarioItem{
				{Label: "Clamped", Gauge: &spec.ScenarioGauge{Value: new(150.0)}},
				{Label: "Normal", Gauge: &spec.ScenarioGauge{Value: new(20.0)}},
			},
		}

		gotHTML, valErrs, err := RenderScenario(block, 1, nil)
		if err != nil || len(valErrs) > 0 {
			t.Fatalf("RenderScenario() err=%v valErrs=%v", err, valErrs)
		}
		got := string(gotHTML)
		if !strings.Contains(got, "braid-scenario-gauge-zero") {
			t.Errorf("asymmetric signed gauge should keep zero tick line:\n%s", got)
		}
		if strings.Contains(got, "braid-scenario-gauge-scale-zero") {
			t.Errorf("asymmetric signed gauge should hide colliding 0 scale label:\n%s", got)
		}
		if !strings.Contains(got, `aria-valuenow="100"`) {
			t.Errorf("aria-valuenow should be clamped to max 100:\n%s", got)
		}
	})

	t.Run("non-finite gauge value returns defensive runtime error", func(t *testing.T) {
		t.Parallel()

		block := &spec.ScenarioBlock{
			Gauge: &spec.ScenarioGaugeSpec{Min: new(0.0), Max: new(10.0)},
			Scenarios: []spec.ScenarioItem{
				{Label: "Bad", Gauge: &spec.ScenarioGauge{Value: new(math.NaN())}},
				{Label: "OK", Body: "ok"},
			},
		}
		if _, _, err := RenderScenario(block, 1, nil); err == nil {
			t.Fatal("RenderScenario(NaN gauge) error = nil, want error")
		}
	})

	t.Run("scenario panel renders embedded line chart", func(t *testing.T) {
		t.Parallel()

		block := &spec.ScenarioBlock{
			Scenarios: []spec.ScenarioItem{
				{
					Label: "Linear",
					Chart: &spec.ChartBlock{
						Type:   spec.ChartTypeLine,
						Title:  "Retry Curve",
						Unit:   "s",
						XLabel: "Attempt",
						X:      []string{"1", "2", "3"},
						Series: []spec.ChartSeries{
							{Label: "Delay", Values: []*float64{new(1.0), new(2.0), new(3.0)}},
						},
					},
				},
				{
					Label: "Exponential",
					Chart: &spec.ChartBlock{
						Type: spec.ChartTypeLine,
						Unit: "s",
						X:    []string{"1", "2", "3"},
						Series: []spec.ChartSeries{
							{Label: "Delay", Values: []*float64{new(1.0), new(2.0), new(4.0)}},
						},
					},
				},
			},
		}

		gotHTML, valErrs, err := RenderScenario(block, 1, nil)
		if err != nil || len(valErrs) > 0 {
			t.Fatalf("RenderScenario() err=%v valErrs=%v", err, valErrs)
		}
		got := string(gotHTML)
		for _, want := range []string{
			`class="braid-chart braid-chart-line"`,
			`class="braid-chart-svg"`,
			`<th scope="row">3</th><td>4 s</td>`,
		} {
			if !strings.Contains(got, want) {
				t.Errorf("scenario embedded line chart missing %q\nHTML:\n%s", want, got)
			}
		}
	})
}
