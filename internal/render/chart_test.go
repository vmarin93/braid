package render

import (
	"math"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/vmarin93/braid/internal/spec"
)

func assertNoScriptOrZgotmplZ(t *testing.T, html string) {
	t.Helper()

	lower := strings.ToLower(html)
	for _, forbidden := range []string{"<script", "onclick=", "onload=", "onerror=", "javascript:"} {
		if strings.Contains(lower, forbidden) {
			t.Errorf("rendered HTML contains forbidden JS token %q\noutput:\n%s", forbidden, html)
		}
	}
	if strings.Contains(html, "ZgotmplZ") {
		t.Errorf("rendered HTML contains html/template ZgotmplZ sentinel\noutput:\n%s", html)
	}
}

func TestRenderChartBarNormalization(t *testing.T) {
	t.Parallel()

	block := &spec.ChartBlock{
		Type:  spec.ChartTypeBar,
		Title: "Stage Latency",
		Unit:  "ms",
		Items: []spec.ChartItem{
			{Label: "Parse", Value: new(25.0), Note: "Goldmark + YAML"},
			{Label: "D2 Layout", Value: new(100.0)},
			{Label: "Cache Hit", Value: new(0.0)},
		},
	}

	gotHTML, err := RenderChart(block)
	if err != nil {
		t.Fatalf("RenderChart() unexpected error: %v", err)
	}

	out := string(gotHTML)
	assertNoScriptOrZgotmplZ(t, out)

	for _, want := range []string{
		`<figure class="braid-chart braid-chart-bar" role="group" aria-label="Stage Latency">`,
		`<figcaption class="braid-chart-title">Stage Latency</figcaption>`,
		`<ul class="braid-chart-bars" role="list">`,
		`<li class="braid-chart-row" style="--v: 25; --pct: 25%; --series-color: var(--braid-chart-1);">`,
		`<span class="braid-chart-label">Parse</span><span class="braid-chart-value">25 ms</span>`,
		`<div class="braid-chart-track" aria-hidden="true"><div class="braid-chart-fill" data-nonzero="true"></div></div>`,
		`<p class="braid-chart-note">Goldmark &#43; YAML</p>`,
		`<li class="braid-chart-row" style="--v: 100; --pct: 100%; --series-color: var(--braid-chart-2);">`,
		`<span class="braid-chart-label">D2 Layout</span><span class="braid-chart-value">100 ms</span>`,
		`<li class="braid-chart-row" style="--v: 0; --pct: 0%; --series-color: var(--braid-chart-3);">`,
		`<span class="braid-chart-label">Cache Hit</span><span class="braid-chart-value">0 ms</span>`,
		`<div class="braid-chart-track" aria-hidden="true"><div class="braid-chart-fill"></div></div>`,
		`</figure>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("bar chart HTML missing %q\nfull output:\n%s", want, out)
		}
	}
	if got := strings.Count(out, `data-nonzero="true"`); got != 2 {
		t.Errorf("data-nonzero count = %d, want 2 (zero bar must omit it)\noutput:\n%s", got, out)
	}
}

func TestRenderChartStackedBarInvoiceComposition(t *testing.T) {
	t.Parallel()

	block := &spec.ChartBlock{
		Type:  spec.ChartTypeStackedBar,
		Title: "Final Invoice Composition (10710¢ total)",
		Unit:  "¢",
		Items: []spec.ChartItem{
			{Label: "Net Revenue", Value: new(9000.0), Note: "Subtotal after 10% discount"},
			{Label: "VAT Tax", Value: new(1710.0), Note: "19% applied to net"},
		},
	}

	gotHTML, err := RenderChart(block)
	if err != nil {
		t.Fatalf("RenderChart() unexpected error: %v", err)
	}

	out := string(gotHTML)
	assertNoScriptOrZgotmplZ(t, out)

	for _, want := range []string{
		`<figure class="braid-chart braid-chart-stacked-bar" role="group" aria-label="Final Invoice Composition (10710¢ total)">`,
		`<figcaption class="braid-chart-title">Final Invoice Composition (10710¢ total)</figcaption>`,
		`<div class="braid-chart-stack" aria-hidden="true">`,
		`<div class="braid-chart-segment" style="--v: 9000; --pct: 84.03%; --weight: 84.03; --series-color: var(--braid-chart-1);"></div>`,
		`<div class="braid-chart-segment" style="--v: 1710; --pct: 15.97%; --weight: 15.97; --series-color: var(--braid-chart-2);"></div>`,
		`<ul class="braid-chart-legend" role="list">`,
		`<span class="braid-chart-label">Net Revenue</span><span class="braid-chart-value">9000¢</span><span class="braid-chart-share">84%</span><span class="braid-chart-note">Subtotal after 10% discount</span>`,
		`<span class="braid-chart-label">VAT Tax</span><span class="braid-chart-value">1710¢</span><span class="braid-chart-share">16%</span><span class="braid-chart-note">19% applied to net</span>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stacked-bar HTML missing %q\nfull output:\n%s", want, out)
		}
	}
	if strings.Contains(out, `data-empty="true"`) {
		t.Errorf("non-empty stacked-bar unexpectedly marked data-empty\noutput:\n%s", out)
	}
}

func TestRenderChartStackedBarSkipsZeroSegmentsKeepsLegendSlot(t *testing.T) {
	t.Parallel()

	block := &spec.ChartBlock{
		Type: spec.ChartTypeStackedBar,
		Unit: "$",
		Items: []spec.ChartItem{
			{Label: "Compute", Value: new(75.0)},
			{Label: "Egress", Value: new(0.0)},
			{Label: "Storage", Value: new(25.0)},
		},
	}

	gotHTML, err := RenderChart(block)
	if err != nil {
		t.Fatalf("RenderChart() unexpected error: %v", err)
	}

	out := string(gotHTML)
	assertNoScriptOrZgotmplZ(t, out)

	if got := strings.Count(out, `class="braid-chart-segment"`); got != 2 {
		t.Errorf("segment count = %d, want 2\noutput:\n%s", got, out)
	}
	if strings.Contains(out, `<figcaption`) {
		t.Errorf("untitled chart should omit <figcaption>\noutput:\n%s", out)
	}

	for _, want := range []string{
		`<figure class="braid-chart braid-chart-stacked-bar" role="group" aria-label="Stacked bar chart">`,
		`<div class="braid-chart-segment" style="--v: 75; --pct: 75%; --weight: 75; --series-color: var(--braid-chart-1);"></div>`,
		`<div class="braid-chart-segment" style="--v: 25; --pct: 25%; --weight: 25; --series-color: var(--braid-chart-3);"></div>`,
		`<li class="braid-chart-legend-item" style="--series-color: var(--braid-chart-2);"><span class="braid-chart-swatch" aria-hidden="true"></span><span class="braid-chart-label">Egress</span><span class="braid-chart-value">$0</span><span class="braid-chart-share">0%</span></li>`,
		`<li class="braid-chart-legend-item" style="--series-color: var(--braid-chart-3);"><span class="braid-chart-swatch" aria-hidden="true"></span><span class="braid-chart-label">Storage</span><span class="braid-chart-value">$25</span><span class="braid-chart-share">25%</span></li>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stacked-bar HTML missing %q\nfull output:\n%s", want, out)
		}
	}
}

func TestRenderChartDonutGradientAndClosure(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		block        *spec.ChartBlock
		wantGradient string
		wantTotal    string
		wantSnippets []string
	}{
		{
			name: "three equal slices close cleanly at 100%",
			block: &spec.ChartBlock{
				Type:  spec.ChartTypeDonut,
				Title: "Equal Split",
				Items: []spec.ChartItem{
					{Label: "A", Value: new(1.0)},
					{Label: "B", Value: new(1.0)},
					{Label: "C", Value: new(1.0)},
				},
			},
			wantGradient: `conic-gradient(var(--braid-chart-1) 0% 33.33%, var(--braid-chart-2) 0% 66.67%, var(--braid-chart-3) 0% 100%)`,
			wantTotal:    "3",
			wantSnippets: []string{
				`<span class="braid-chart-share">33.3%</span>`,
			},
		},
		{
			name: "middle zero slice omitted from gradient while keeping color slot alignment",
			block: &spec.ChartBlock{
				Type: spec.ChartTypeDonut,
				Unit: "¢",
				Items: []spec.ChartItem{
					{Label: "Net", Value: new(9000.0)},
					{Label: "Discount", Value: new(0.0)},
					{Label: "Tax", Value: new(1710.0)},
				},
			},
			wantGradient: `conic-gradient(var(--braid-chart-1) 0% 84.03%, var(--braid-chart-3) 0% 100%)`,
			wantTotal:    "10710¢",
			wantSnippets: []string{
				`<li class="braid-chart-legend-item" style="--series-color: var(--braid-chart-2);">`,
				`<span class="braid-chart-label">Discount</span><span class="braid-chart-value">0¢</span><span class="braid-chart-share">0%</span>`,
				`<li class="braid-chart-legend-item" style="--series-color: var(--braid-chart-3);">`,
			},
		},
		{
			name: "tiny non-zero slice shows <0.1% share in legend",
			block: &spec.ChartBlock{
				Type: spec.ChartTypeDonut,
				Items: []spec.ChartItem{
					{Label: "Dominant", Value: new(9999.0)},
					{Label: "Tiny", Value: new(1.0)},
				},
			},
			wantGradient: `conic-gradient(var(--braid-chart-1) 0% 99.99%, var(--braid-chart-2) 0% 100%)`,
			wantTotal:    "10000",
			wantSnippets: []string{
				`<span class="braid-chart-share">&lt;0.1%</span>`,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			gotHTML, err := RenderChart(tc.block)
			if err != nil {
				t.Fatalf("RenderChart() unexpected error: %v", err)
			}

			out := string(gotHTML)
			assertNoScriptOrZgotmplZ(t, out)

			wantStyle := `style="--donut-gradient: ` + tc.wantGradient + `;"`
			if !strings.Contains(out, wantStyle) {
				t.Errorf("donut HTML missing gradient style %q\nfull output:\n%s", wantStyle, out)
			}
			wantTotalHTML := `<span class="braid-chart-total-value">` + tc.wantTotal + `</span>`
			if !strings.Contains(out, wantTotalHTML) {
				t.Errorf("donut HTML missing total %q\nfull output:\n%s", wantTotalHTML, out)
			}
			for _, want := range tc.wantSnippets {
				if !strings.Contains(out, want) {
					t.Errorf("donut HTML missing %q\nfull output:\n%s", want, out)
				}
			}
		})
	}
}

func TestRenderChartMaxSixDistinctColors(t *testing.T) {
	t.Parallel()

	items := make([]spec.ChartItem, spec.MaxChartItems)
	for i := range items {
		items[i] = spec.ChartItem{
			Label: "Item " + string(rune('A'+i)),
			Value: new(10.0),
		}
	}

	gotHTML, err := RenderChart(&spec.ChartBlock{
		Type:  spec.ChartTypeDonut,
		Items: items,
	})
	if err != nil {
		t.Fatalf("RenderChart() unexpected error: %v", err)
	}

	out := string(gotHTML)
	assertNoScriptOrZgotmplZ(t, out)

	if !strings.Contains(out, `<figure class="braid-chart braid-chart-donut" role="group" aria-label="Donut chart">`) {
		t.Errorf("untitled donut missing fallback aria-label\noutput:\n%s", out)
	}
	if strings.Contains(out, "--braid-chart-7") || strings.Contains(out, "--braid-chart-0") {
		t.Errorf("palette index escaped 1..%d bounds\noutput:\n%s", spec.MaxChartItems, out)
	}

	wantGradient := `conic-gradient(` +
		`var(--braid-chart-1) 0% 16.67%, ` +
		`var(--braid-chart-2) 0% 33.33%, ` +
		`var(--braid-chart-3) 0% 50%, ` +
		`var(--braid-chart-4) 0% 66.67%, ` +
		`var(--braid-chart-5) 0% 83.33%, ` +
		`var(--braid-chart-6) 0% 100%)`
	if !strings.Contains(out, wantGradient) {
		t.Errorf("6-item donut gradient mismatch\nwant substring: %s\nfull output:\n%s", wantGradient, out)
	}
}

func TestRenderChartSingleItemAndExtremeRatios(t *testing.T) {
	t.Parallel()

	t.Run("single item across all chart types", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			chartType spec.ChartType
			wantAria  string
			want      string
		}{
			{
				chartType: spec.ChartTypeBar,
				wantAria:  `aria-label="Bar chart"`,
				want:      `style="--v: 42; --pct: 100%; --series-color: var(--braid-chart-1);"`,
			},
			{
				chartType: spec.ChartTypeStackedBar,
				wantAria:  `aria-label="Stacked bar chart"`,
				want:      `style="--v: 42; --pct: 100%; --weight: 100; --series-color: var(--braid-chart-1);"`,
			},
			{
				chartType: spec.ChartTypeDonut,
				wantAria:  `aria-label="Donut chart"`,
				want:      `style="--donut-gradient: conic-gradient(var(--braid-chart-1) 0% 100%);"`,
			},
		} {
			gotHTML, err := RenderChart(&spec.ChartBlock{
				Type:  tc.chartType,
				Items: []spec.ChartItem{{Label: "Only", Value: new(42.0)}},
			})
			if err != nil {
				t.Fatalf("RenderChart(%q) unexpected error: %v", tc.chartType, err)
			}
			out := string(gotHTML)
			assertNoScriptOrZgotmplZ(t, out)
			for _, want := range []string{tc.wantAria, tc.want} {
				if !strings.Contains(out, want) {
					t.Errorf("single-item %q missing %q\noutput:\n%s", tc.chartType, want, out)
				}
			}
		}
	})

	t.Run("extreme ratio bar keeps data-nonzero hook on tiny positive sliver", func(t *testing.T) {
		t.Parallel()

		gotHTML, err := RenderChart(&spec.ChartBlock{
			Type: spec.ChartTypeBar,
			Items: []spec.ChartItem{
				{Label: "Dominant", Value: new(1000000.0)},
				{Label: "Sliver", Value: new(1.0)},
				{Label: "Zero", Value: new(0.0)},
			},
		})
		if err != nil {
			t.Fatalf("RenderChart() unexpected error: %v", err)
		}
		out := string(gotHTML)
		assertNoScriptOrZgotmplZ(t, out)

		if got := strings.Count(out, `data-nonzero="true"`); got != 2 {
			t.Errorf("data-nonzero count = %d, want 2\noutput:\n%s", got, out)
		}
		if !strings.Contains(out, `style="--v: 1; --pct: 0%; --series-color: var(--braid-chart-2);"`) {
			t.Errorf("tiny positive bar missing expected CSS vars\noutput:\n%s", out)
		}
	})
}

func TestRenderChartAllZeroGraceful(t *testing.T) {
	t.Parallel()

	for _, chartType := range []spec.ChartType{
		spec.ChartTypeBar,
		spec.ChartTypeStackedBar,
		spec.ChartTypeDonut,
	} {
		t.Run(string(chartType), func(t *testing.T) {
			t.Parallel()

			gotHTML, err := RenderChart(&spec.ChartBlock{
				Type:  chartType,
				Title: "Empty Counters",
				Unit:  "errors",
				Items: []spec.ChartItem{
					{Label: "Timeout", Value: new(0.0)},
					{Label: "Conflict", Value: new(0.0)},
				},
			})
			if err != nil {
				t.Fatalf("RenderChart(%q) unexpected error: %v", chartType, err)
			}

			out := string(gotHTML)
			assertNoScriptOrZgotmplZ(t, out)

			for _, forbidden := range []string{"NaN", "Inf", "conic-gradient("} {
				if strings.Contains(out, forbidden) {
					t.Errorf("all-zero %q HTML contains %q\noutput:\n%s", chartType, forbidden, out)
				}
			}

			switch chartType {
			case spec.ChartTypeBar:
				if !strings.Contains(out, `--pct: 0%;`) {
					t.Errorf("all-zero bar chart missing --pct: 0%%\noutput:\n%s", out)
				}
			case spec.ChartTypeStackedBar:
				if !strings.Contains(out, `<div class="braid-chart-stack" aria-hidden="true" data-empty="true"></div>`) {
					t.Errorf("all-zero stacked-bar missing empty track\noutput:\n%s", out)
				}
				if !strings.Contains(out, `<span class="braid-chart-share">0%</span>`) {
					t.Errorf("all-zero stacked-bar missing 0%% legend share\noutput:\n%s", out)
				}
			case spec.ChartTypeDonut:
				if !strings.Contains(out, `<div class="braid-chart-ring" data-empty="true">`) {
					t.Errorf("all-zero donut missing data-empty ring\noutput:\n%s", out)
				}
				if !strings.Contains(out, `<span class="braid-chart-total-value">0 errors</span>`) {
					t.Errorf("all-zero donut missing 0 total\noutput:\n%s", out)
				}
			case spec.ChartTypeLine, spec.ChartTypeGroupedBar:
			}
		})
	}
}

func TestRenderChartEscapesUntrustedText(t *testing.T) {
	t.Parallel()

	block := &spec.ChartBlock{
		Type:  spec.ChartTypeDonut,
		Title: `<script>alert("t")</script> & More`,
		Unit:  `"><img src=x onerror=alert(1)>`,
		Items: []spec.ChartItem{
			{
				Label: `<b>Unsafe</b>`,
				Value: new(10.0),
				Note:  `<svg onload="evil()">note`,
			},
		},
	}

	gotHTML, err := RenderChart(block)
	if err != nil {
		t.Fatalf("RenderChart() unexpected error: %v", err)
	}

	out := string(gotHTML)
	if strings.Contains(out, "ZgotmplZ") {
		t.Errorf("rendered HTML contains ZgotmplZ\noutput:\n%s", out)
	}
	for _, unescaped := range []string{"<script", "<img", "<svg", "<b>"} {
		if strings.Contains(strings.ToLower(out), unescaped) {
			t.Errorf("rendered HTML contains unescaped tag %q\noutput:\n%s", unescaped, out)
		}
	}

	for _, want := range []string{
		`&lt;script&gt;alert(&#34;t&#34;)&lt;/script&gt; &amp; More`,
		`&lt;b&gt;Unsafe&lt;/b&gt;`,
		`10 &#34;&gt;&lt;img src=x onerror=alert(1)&gt;`,
		`&lt;svg onload=&#34;evil()&#34;&gt;note`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("escaped chart HTML missing %q\nfull output:\n%s", want, out)
		}
	}
}

func TestFormatChartValue(t *testing.T) {
	t.Parallel()

	tests := []struct {
		value float64
		unit  string
		want  string
	}{
		{value: 0, unit: "", want: "0"},
		{value: 9000, unit: "¢", want: "9000¢"},
		{value: 84.5, unit: "%", want: "84.5%"},
		{value: 90, unit: "°", want: "90°"},
		{value: 21.5, unit: "°C", want: "21.5°C"},
		{value: 72, unit: "°F", want: "72°F"},
		{value: 100, unit: "$", want: "$100"},
		{value: 49.99, unit: "€", want: "€49.99"},
		{value: 12, unit: "£", want: "£12"},
		{value: 500, unit: "¥", want: "¥500"},
		{value: 250, unit: "₹", want: "₹250"},
		{value: 120, unit: "ms", want: "120 ms"},
		{value: 1000000, unit: "tokens", want: "1000000 tokens"},
	}

	got := make([]string, len(tests))
	want := make([]string, len(tests))
	for i, tc := range tests {
		got[i] = formatChartValue(tc.value, tc.unit)
		want[i] = tc.want
	}

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("formatChartValue() mismatch (-want +got):\n%s", diff)
	}
}

func TestRenderChartErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		block   *spec.ChartBlock
		wantErr string
	}{
		{
			name:    "nil block",
			block:   nil,
			wantErr: "block is nil",
		},
		{
			name: "unsupported chart type",
			block: &spec.ChartBlock{
				Type:  spec.ChartType("pie"),
				Items: []spec.ChartItem{{Label: "A", Value: new(1.0)}},
			},
			wantErr: "unsupported chart type",
		},
		{
			name: "nil value",
			block: &spec.ChartBlock{
				Type:  spec.ChartTypeBar,
				Items: []spec.ChartItem{{Label: "A", Value: nil}},
			},
			wantErr: "value is nil",
		},
		{
			name: "total float64 overflow",
			block: &spec.ChartBlock{
				Type: spec.ChartTypeDonut,
				Items: []spec.ChartItem{
					{Label: "A", Value: new(math.MaxFloat64)},
					{Label: "B", Value: new(math.MaxFloat64)},
				},
			},
			wantErr: "overflow",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := RenderChart(tc.block)
			if err == nil {
				t.Fatalf("RenderChart() succeeded with %q, want error containing %q", got, tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.wantErr)
			}
		})
	}
}

func TestRenderChartLineSingleAndMultiSeries(t *testing.T) {
	t.Parallel()

	t.Run("single-series line renders area wash, points, tooltips, and accessible table", func(t *testing.T) {
		t.Parallel()

		block := &spec.ChartBlock{
			Type:   spec.ChartTypeLine,
			Title:  "Exponential Backoff",
			Unit:   "s",
			XLabel: "Attempt",
			YLabel: "Delay",
			X:      []string{"1", "2", "3", "4"},
			Series: []spec.ChartSeries{
				{Label: "Backoff", Values: []*float64{new(1.0), new(2.0), new(4.0), new(8.0)}},
			},
		}

		gotHTML, err := RenderChart(block)
		if err != nil {
			t.Fatalf("RenderChart() unexpected error: %v", err)
		}

		out := string(gotHTML)
		assertNoScriptOrZgotmplZ(t, out)

		for _, want := range []string{
			`<figure class="braid-chart braid-chart-line" role="group" aria-label="Exponential Backoff">`,
			`<figcaption class="braid-chart-title">Exponential Backoff</figcaption>`,
			`<div class="braid-chart-svg-wrap" tabindex="0">`,
			`<svg class="braid-chart-svg" viewBox="0 0 680 `,
			`aria-hidden="true"`,
			`>Delay (s)</text>`,
			`>Attempt</text>`,
			`<path class="braid-chart-area" d="`,
			`<path class="braid-chart-path" d="`,
			`<title>Backoff · 4: 8 s</title>`,
			`<div class="visually-hidden"><table><caption>Exponential Backoff</caption>`,
			`<th scope="col">Attempt</th><th scope="col">Backoff</th>`,
			`<th scope="row">4</th><td>8 s</td>`,
		} {
			if !strings.Contains(out, want) {
				t.Errorf("line chart HTML missing %q\nfull output:\n%s", want, out)
			}
		}
		if got := strings.Count(out, `class="braid-chart-svg"`); got != 1 {
			t.Errorf("braid-chart-svg count = %d, want 1", got)
		}
		if strings.Contains(out, "braid-chart-zero-line") {
			t.Errorf("non-negative line chart should not emit zero-crossing emphasis line")
		}
	})

	t.Run("multi-series signed line omits area fill, highlights zero line, and differentiates strokes", func(t *testing.T) {
		t.Parallel()

		block := &spec.ChartBlock{
			Type:  spec.ChartTypeLine,
			Title: "Bucket Balance",
			Unit:  "tok",
			X:     []string{"t0", "t1", "t2", "t3"},
			Series: []spec.ChartSeries{
				{Label: "Tokens", Values: []*float64{new(5.0), new(1.0), new(-2.0), new(3.0)}},
				{Label: "Reserve", Values: []*float64{new(0.0), new(0.0), new(0.0), new(0.0)}},
				{Label: "Target", Values: []*float64{new(2.0), new(2.0), new(2.0), new(2.0)}},
			},
		}

		gotHTML, err := RenderChart(block)
		if err != nil {
			t.Fatalf("RenderChart() unexpected error: %v", err)
		}

		out := string(gotHTML)
		assertNoScriptOrZgotmplZ(t, out)

		if strings.Contains(out, `class="braid-chart-area"`) {
			t.Errorf("multi-series line chart should omit area wash")
		}
		for _, want := range []string{
			`braid-chart-zero-line`,
			`stroke-dasharray="6 3.5"`,
			`stroke-dasharray="2.5 3"`,
			`<svg class="braid-chart-line-swatch" viewBox="0 0 24 6" aria-hidden="true"><line x1="0" y1="3" x2="24" y2="3" stroke-dasharray="6 3.5"></line></svg>`,
			`<svg class="braid-chart-line-swatch" viewBox="0 0 24 6" aria-hidden="true"><line x1="0" y1="3" x2="24" y2="3" stroke-dasharray="2.5 3"></line></svg>`,
			`--series-color: var(--braid-chart-1);`,
			`--series-color: var(--braid-chart-2);`,
			`--series-color: var(--braid-chart-3);`,
			`<th scope="row">t2</th><td>-2 tok</td><td>0 tok</td><td>2 tok</td>`,
		} {
			if !strings.Contains(out, want) {
				t.Errorf("signed multi-series line HTML missing %q\nfull output:\n%s", want, out)
			}
		}
	})
}

func TestRenderChartGroupedBar(t *testing.T) {
	t.Parallel()

	t.Run("compact grouped-bar shows bars, value labels, legend, and accessible table", func(t *testing.T) {
		t.Parallel()

		block := &spec.ChartBlock{
			Type:   spec.ChartTypeGroupedBar,
			Title:  "Output Tokens by Fixture",
			Unit:   "tokens",
			XLabel: "Fixture",
			X:      []string{"ratelimit", "webhookd", "splitpot"},
			Series: []spec.ChartSeries{
				{Label: "Baseline", Values: []*float64{new(4200.0), new(5100.0), new(6800.0)}},
				{Label: "Braid", Values: []*float64{new(900.0), new(1150.0), new(1.0)}},
			},
		}

		gotHTML, err := RenderChart(block)
		if err != nil {
			t.Fatalf("RenderChart() unexpected error: %v", err)
		}

		out := string(gotHTML)
		assertNoScriptOrZgotmplZ(t, out)

		for _, want := range []string{
			`<figure class="braid-chart braid-chart-grouped-bar" role="group" aria-label="Output Tokens by Fixture">`,
			`<ul class="braid-chart-series-legend" role="list">`,
			`<span class="braid-chart-series-name">Baseline</span>`,
			`<span class="braid-chart-series-name">Braid</span>`,
			`class="braid-chart-bar-rect"`,
			`class="braid-chart-bar-val"`,
			`<title>Baseline · splitpot: 6800 tokens</title>`,
			`<title>Braid · splitpot: 1 tokens</title>`,
			`height="2"`, // tiny positive bar (1 vs 6800) clamped to 2px visibility floor
			`<th scope="col">Fixture</th><th scope="col">Baseline</th><th scope="col">Braid</th>`,
			`<th scope="row">webhookd</th><td>5100 tokens</td><td>1150 tokens</td>`,
		} {
			if !strings.Contains(out, want) {
				t.Errorf("grouped-bar HTML missing %q\nfull output:\n%s", want, out)
			}
		}
		if got := strings.Count(out, `class="braid-chart-bar-rect"`); got != 6 {
			t.Errorf("bar rect count = %d, want 6", got)
		}
	})

	t.Run("crowded grouped-bar (>12 bars) omits direct bar value labels and handles long rotated labels", func(t *testing.T) {
		t.Parallel()

		block := &spec.ChartBlock{
			Type: spec.ChartTypeGroupedBar,
			X:    []string{"AuthenticationSvc", "AuthorizationSvc", "RateLimiterCore", "WebhookDispatch", "SettlementBatch", "AuditLedgerSync"},
			Series: []spec.ChartSeries{
				{Label: "v1", Values: []*float64{new(10.0), new(20.0), new(30.0), new(40.0), new(50.0), new(60.0)}},
				{Label: "v2", Values: []*float64{new(8.0), new(16.0), new(24.0), new(32.0), new(40.0), new(48.0)}},
				{Label: "v3", Values: []*float64{new(5.0), new(10.0), new(15.0), new(20.0), new(25.0), new(30.0)}},
			},
		}

		gotHTML, err := RenderChart(block)
		if err != nil {
			t.Fatalf("RenderChart() unexpected error: %v", err)
		}

		out := string(gotHTML)
		assertNoScriptOrZgotmplZ(t, out)

		if strings.Contains(out, `class="braid-chart-bar-val"`) {
			t.Errorf("18-bar grouped-bar should omit cluttered bar value labels")
		}
		if !strings.Contains(out, `transform="rotate(-32 `) {
			t.Errorf("dense long X labels should rotate -32 deg\noutput:\n%s", out)
		}
	})

	t.Run("all-zero line and grouped-bar render cleanly without NaN or Inf", func(t *testing.T) {
		t.Parallel()

		for _, ct := range []spec.ChartType{spec.ChartTypeLine, spec.ChartTypeGroupedBar} {
			gotHTML, err := RenderChart(&spec.ChartBlock{
				Type: ct,
				X:    []string{"A", "B"},
				Series: []spec.ChartSeries{
					{Label: "S1", Values: []*float64{new(0.0), new(0.0)}},
					{Label: "S2", Values: []*float64{new(0.0), new(0.0)}},
				},
			})
			if err != nil {
				t.Fatalf("RenderChart(%q all-zero) error: %v", ct, err)
			}
			out := string(gotHTML)
			assertNoScriptOrZgotmplZ(t, out)
			for _, bad := range []string{"NaN", "Inf"} {
				if strings.Contains(out, bad) {
					t.Errorf("all-zero %q HTML contains %q\noutput:\n%s", ct, bad, out)
				}
			}
		}
	})
}

func TestRenderSeriesChartEscapesUntrustedText(t *testing.T) {
	t.Parallel()

	block := &spec.ChartBlock{
		Type:   spec.ChartTypeLine,
		Title:  `<script>alert(1)</script>`,
		Unit:   `"><img src=x>`,
		XLabel: `<b>X</b>`,
		YLabel: `<i>Y</i>`,
		X:      []string{`<svg onload=x>`, `<b>2</b>`},
		Series: []spec.ChartSeries{
			{Label: `<script>s()</script>`, Values: []*float64{new(1.0), new(2.0)}},
		},
	}

	gotHTML, err := RenderChart(block)
	if err != nil {
		t.Fatalf("RenderChart() unexpected error: %v", err)
	}

	out := string(gotHTML)
	if strings.Contains(out, "ZgotmplZ") {
		t.Errorf("rendered HTML contains ZgotmplZ")
	}
	for _, unescaped := range []string{"<script", "<img", "<svg onload", "<b>", "<i>"} {
		if strings.Contains(strings.ToLower(out), unescaped) {
			t.Errorf("rendered SVG chart contains unescaped %q\noutput:\n%s", unescaped, out)
		}
	}
	for _, want := range []string{
		`&lt;script&gt;alert(1)&lt;/script&gt;`,
		`&lt;svg onload=x&gt;`,
		`&lt;b&gt;X&lt;/b&gt;`,
		`&lt;i&gt;Y&lt;/i&gt;`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("escaped SVG chart missing %q\noutput:\n%s", want, out)
		}
	}
}

func TestComputeNiceScale(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		minVal        float64
		maxVal        float64
		allowNegative bool
		wantTicks     []float64
	}{
		{
			name:      "all zeros",
			minVal:    0,
			maxVal:    0,
			wantTicks: []float64{0, 0.5, 1},
		},
		{
			name:      "exact multiple anchored at zero",
			minVal:    1,
			maxVal:    16,
			wantTicks: []float64{0, 5, 10, 15, 20},
		},
		{
			name:          "signed crossing zero includes exact zero tick",
			minVal:        -2,
			maxVal:        5,
			allowNegative: true,
			wantTicks:     []float64{-2, 0, 2, 4, 6},
		},
		{
			name:          "negative only anchors top at zero",
			minVal:        -9,
			maxVal:        -1,
			allowNegative: true,
			wantTicks:     []float64{-10, -7.5, -5, -2.5, 0},
		},
		{
			name:      "small decimals stay free of binary float noise",
			minVal:    0,
			maxVal:    0.3,
			wantTicks: []float64{0, 0.1, 0.2, 0.3},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := computeNiceScale(tc.minVal, tc.maxVal, tc.allowNegative)
			if diff := cmp.Diff(tc.wantTicks, got.ticks); diff != "" {
				t.Errorf("computeNiceScale(%g, %g, %v).ticks mismatch (-want +got):\n%s", tc.minVal, tc.maxVal, tc.allowNegative, diff)
			}
		})
	}
}

func TestRenderSeriesChartExtremeFloatsAndLayoutEdges(t *testing.T) {
	t.Parallel()

	t.Run("extreme large and subnormal finite values never emit NaN or Inf", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name   string
			ct     spec.ChartType
			values []*float64
		}{
			{
				name:   "high-end unsigned overflow",
				ct:     spec.ChartTypeLine,
				values: []*float64{new(0.0), new(1.7e308)},
			},
			{
				name:   "signed span whose rounded scale exceeds MaxFloat64",
				ct:     spec.ChartTypeLine,
				values: []*float64{new(-8.5e307), new(8.5e307)},
			},
			{
				name:   "subnormal signed underflow",
				ct:     spec.ChartTypeLine,
				values: []*float64{new(-2e-323), new(2e-323)},
			},
			{
				name:   "smallest nonzero float64",
				ct:     spec.ChartTypeLine,
				values: []*float64{new(0.0), new(math.SmallestNonzeroFloat64)},
			},
			{
				name:   "tiny negative with large positive line stays within scale bounds",
				ct:     spec.ChartTypeLine,
				values: []*float64{new(-1e-10), new(100.0)},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				gotHTML, err := RenderChart(&spec.ChartBlock{
					Type: tc.ct,
					X:    []string{"lo", "hi"},
					Series: []spec.ChartSeries{
						{Label: "S", Values: tc.values},
					},
				})
				if err != nil {
					t.Fatalf("RenderChart() unexpected error: %v", err)
				}
				out := string(gotHTML)
				assertNoScriptOrZgotmplZ(t, out)
				for _, bad := range []string{"NaN", "Inf", "+Inf", "-Inf"} {
					if strings.Contains(out, bad) {
						t.Errorf("extreme float HTML contains %q\noutput:\n%s", bad, out)
					}
				}
				// Y-axis tick labels must never contain duplicates (e.g. stacked 0s on subnormals).
				seenYTicks := map[string]bool{}
				rest := out
				for {
					idx := strings.Index(rest, `class="braid-chart-tick-y"`)
					if idx == -1 {
						break
					}
					rest = rest[idx:]
					gt := strings.IndexByte(rest, '>')
					end := strings.Index(rest, "</text>")
					if gt == -1 || end == -1 || end < gt {
						break
					}
					lbl := rest[gt+1 : end]
					if seenYTicks[lbl] {
						t.Errorf("duplicate Y-axis tick label %q in HTML:\n%s", lbl, out)
					}
					seenYTicks[lbl] = true
					rest = rest[end+len("</text>"):]
				}
			})
		}
	})

	t.Run("unrotated line chart widens right margin for long final X label", func(t *testing.T) {
		t.Parallel()

		gotHTML, err := RenderChart(&spec.ChartBlock{
			Type: spec.ChartTypeLine,
			X:    []string{"Baseline", "After Caching Enabled"},
			Series: []spec.ChartSeries{
				{Label: "Latency", Values: []*float64{new(80.0), new(12.0)}},
			},
		})
		if err != nil {
			t.Fatalf("RenderChart() error: %v", err)
		}
		out := string(gotHTML)
		assertNoScriptOrZgotmplZ(t, out)
		// Default padRight is 28 (plotRight=652); long final label must push plotRight inward.
		if strings.Contains(out, `x2="652"`) {
			t.Errorf("expected widened right margin for long final X label, still got x2=652\noutput:\n%s", out)
		}
	})

	t.Run("rotated line chart widens left margin for long first X label", func(t *testing.T) {
		t.Parallel()

		gotHTML, err := RenderChart(&spec.ChartBlock{
			Type: spec.ChartTypeLine,
			X:    []string{"AuthenticationService", "Billing", "Orders", "Search", "Ship", "Notify", "Audit"},
			Series: []spec.ChartSeries{
				{Label: "P95", Values: []*float64{new(10.0), new(12.0), new(14.0), new(11.0), new(16.0), new(13.0), new(15.0)}},
			},
		})
		if err != nil {
			t.Fatalf("RenderChart() error: %v", err)
		}
		out := string(gotHTML)
		assertNoScriptOrZgotmplZ(t, out)
		if !strings.Contains(out, `transform="rotate(-32 `) {
			t.Errorf("expected rotated X ticks\noutput:\n%s", out)
		}
		// Default padLeft is 48 (x1=48); long rotated first label must widen left margin.
		if strings.Contains(out, `x1="48"`) {
			t.Errorf("expected widened left margin for long rotated first X label, still got x1=48\noutput:\n%s", out)
		}
	})

	t.Run("grouped-bar hides overlapping value labels when formatted numbers exceed bar pitch", func(t *testing.T) {
		t.Parallel()

		gotHTML, err := RenderChart(&spec.ChartBlock{
			Type: spec.ChartTypeGroupedBar,
			X:    []string{"C1", "C2", "C3", "C4"},
			Series: []spec.ChartSeries{
				{Label: "S1", Values: []*float64{new(125500.0), new(225500.0), new(325500.0), new(425500.0)}},
				{Label: "S2", Values: []*float64{new(115500.0), new(215500.0), new(315500.0), new(415500.0)}},
				{Label: "S3", Values: []*float64{new(105500.0), new(205500.0), new(305500.0), new(405500.0)}},
			},
		})
		if err != nil {
			t.Fatalf("RenderChart() error: %v", err)
		}
		out := string(gotHTML)
		assertNoScriptOrZgotmplZ(t, out)
		if strings.Contains(out, `class="braid-chart-bar-val"`) {
			t.Errorf("6-char value labels on tight grouped bars should be omitted to prevent overlap\noutput:\n%s", out)
		}
	})
}

func TestFormatCompactNumber(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in   float64
		want string
	}{
		{in: 0, want: "0"},
		{in: 9999, want: "9999"},
		{in: 10000, want: "10k"},
		{in: 999949, want: "999.9k"},
		{in: 999950, want: "1M"},
		{in: -999950, want: "-1M"},
		{in: 999949999, want: "999.9M"},
		{in: 999950000, want: "1B"},
		{in: 999950000000, want: "999950000000"},
	}

	got := make([]string, len(tests))
	want := make([]string, len(tests))
	for i, tc := range tests {
		got[i] = formatCompactNumber(tc.in)
		want[i] = tc.want
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("formatCompactNumber() mismatch (-want +got):\n%s", diff)
	}
}

func TestRenderSeriesChartErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		block   *spec.ChartBlock
		wantErr string
	}{
		{
			name: "empty x",
			block: &spec.ChartBlock{
				Type:   spec.ChartTypeLine,
				Series: []spec.ChartSeries{{Label: "S", Values: []*float64{new(1.0)}}},
			},
			wantErr: "x is empty",
		},
		{
			name: "empty series",
			block: &spec.ChartBlock{
				Type: spec.ChartTypeLine,
				X:    []string{"a", "b"},
			},
			wantErr: "series is empty",
		},
		{
			name: "length mismatch",
			block: &spec.ChartBlock{
				Type:   spec.ChartTypeLine,
				X:      []string{"a", "b"},
				Series: []spec.ChartSeries{{Label: "S", Values: []*float64{new(1.0)}}},
			},
			wantErr: "expected 2",
		},
		{
			name: "nil value",
			block: &spec.ChartBlock{
				Type:   spec.ChartTypeLine,
				X:      []string{"a", "b"},
				Series: []spec.ChartSeries{{Label: "S", Values: []*float64{new(1.0), nil}}},
			},
			wantErr: "is nil",
		},
		{
			name: "negative grouped-bar value",
			block: &spec.ChartBlock{
				Type: spec.ChartTypeGroupedBar,
				X:    []string{"a"},
				Series: []spec.ChartSeries{
					{Label: "S1", Values: []*float64{new(-1.0)}},
					{Label: "S2", Values: []*float64{new(2.0)}},
				},
			},
			wantErr: "is negative",
		},
		{
			name: "1D bar chart rejects NaN value",
			block: &spec.ChartBlock{
				Type:  spec.ChartTypeBar,
				Items: []spec.ChartItem{{Label: "Bad", Value: new(math.NaN())}},
			},
			wantErr: "not finite",
		},
		{
			name: "1D donut chart rejects negative value",
			block: &spec.ChartBlock{
				Type:  spec.ChartTypeDonut,
				Items: []spec.ChartItem{{Label: "Neg", Value: new(-5.0)}},
			},
			wantErr: "is negative",
		},
		{
			name: "span overflow",
			block: &spec.ChartBlock{
				Type:   spec.ChartTypeLine,
				X:      []string{"a", "b"},
				Series: []spec.ChartSeries{{Label: "S", Values: []*float64{new(-math.MaxFloat64), new(math.MaxFloat64)}}},
			},
			wantErr: "overflow",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := RenderChart(tc.block)
			if err == nil {
				t.Fatalf("RenderChart() succeeded with %q, want error containing %q", got, tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.wantErr)
			}
		})
	}
}
