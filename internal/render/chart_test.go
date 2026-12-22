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
