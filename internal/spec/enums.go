package spec

import (
	"fmt"
	"strings"
)

const (
	allowedMetricTones       = "neutral, positive, warning, danger"
	allowedChartTypes        = "bar, stacked-bar, donut"
	allowedCalloutSeverities = "info, tip, warning, danger"
)

// MetricTone is the semantic visual accent for a frontmatter KPI badge.
type MetricTone string

const (
	MetricToneNeutral  MetricTone = "neutral"
	MetricTonePositive MetricTone = "positive"
	MetricToneWarning  MetricTone = "warning"
	MetricToneDanger   MetricTone = "danger"
)

func (t MetricTone) IsValid() bool {
	switch t {
	case MetricToneNeutral, MetricTonePositive, MetricToneWarning, MetricToneDanger:
		return true
	}
	return false
}

func ParseMetricTone(raw string) (MetricTone, error) {
	tone := MetricTone(strings.TrimSpace(strings.ToLower(raw)))
	if !tone.IsValid() {
		return "", fmt.Errorf("invalid metric tone %q (allowed: %s)", raw, allowedMetricTones)
	}
	return tone, nil
}

// ChartType selects which pure-CSS chart layout to render.
type ChartType string

const (
	ChartTypeBar        ChartType = "bar"
	ChartTypeStackedBar ChartType = "stacked-bar"
	ChartTypeDonut      ChartType = "donut"
)

func (t ChartType) IsValid() bool {
	switch t {
	case ChartTypeBar, ChartTypeStackedBar, ChartTypeDonut:
		return true
	}
	return false
}

func ParseChartType(raw string) (ChartType, error) {
	ct := ChartType(strings.TrimSpace(strings.ToLower(raw)))
	if !ct.IsValid() {
		return "", fmt.Errorf("invalid chart type %q (allowed: %s)", raw, allowedChartTypes)
	}
	return ct, nil
}

// CalloutSeverity classifies a callout card and drives the pure-CSS severity filter bar.
type CalloutSeverity string

const (
	CalloutSeverityInfo    CalloutSeverity = "info"
	CalloutSeverityTip     CalloutSeverity = "tip"
	CalloutSeverityWarning CalloutSeverity = "warning"
	CalloutSeverityDanger  CalloutSeverity = "danger"
)

func (s CalloutSeverity) IsValid() bool {
	switch s {
	case CalloutSeverityInfo, CalloutSeverityTip, CalloutSeverityWarning, CalloutSeverityDanger:
		return true
	}
	return false
}

func ParseCalloutSeverity(raw string) (CalloutSeverity, error) {
	sev := CalloutSeverity(strings.TrimSpace(strings.ToLower(raw)))
	if !sev.IsValid() {
		return "", fmt.Errorf("invalid callout severity %q (allowed: %s)", raw, allowedCalloutSeverities)
	}
	return sev, nil
}
