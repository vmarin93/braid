package spec

import (
	"fmt"
	"strings"
)

const (
	allowedAccentColors        = "blue, violet, teal, green, amber, rose, orange, cyan"
	allowedMetricTones         = "neutral, positive, warning, danger"
	allowedChartTypes          = "bar, stacked-bar, donut, line, grouped-bar"
	allowedCalloutSeverities   = "info, tip, warning, danger"
	allowedSchemaTableRoles    = "domain, join, lookup, auth, log, queue"
	allowedScenarioColumnKinds = "text, mono, chip"
)

// AccentColor selects the per-document categorical hue accent in frontmatter.
type AccentColor string

const (
	AccentColorBlue   AccentColor = "blue"
	AccentColorViolet AccentColor = "violet"
	AccentColorTeal   AccentColor = "teal"
	AccentColorGreen  AccentColor = "green"
	AccentColorAmber  AccentColor = "amber"
	AccentColorRose   AccentColor = "rose"
	AccentColorOrange AccentColor = "orange"
	AccentColorCyan   AccentColor = "cyan"
)

func (a AccentColor) IsValid() bool {
	switch a {
	case AccentColorBlue, AccentColorViolet, AccentColorTeal, AccentColorGreen,
		AccentColorAmber, AccentColorRose, AccentColorOrange, AccentColorCyan:
		return true
	}
	return false
}

func ParseAccentColor(raw string) (AccentColor, error) {
	accent := AccentColor(strings.TrimSpace(strings.ToLower(raw)))
	if !accent.IsValid() {
		return "", fmt.Errorf("invalid accent color %q (allowed: %s)", raw, allowedAccentColors)
	}
	return accent, nil
}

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

// ChartType selects which chart layout to render.
type ChartType string

const (
	ChartTypeBar        ChartType = "bar"
	ChartTypeStackedBar ChartType = "stacked-bar"
	ChartTypeDonut      ChartType = "donut"
	ChartTypeLine       ChartType = "line"
	ChartTypeGroupedBar ChartType = "grouped-bar"
)

func (t ChartType) IsValid() bool {
	switch t {
	case ChartTypeBar, ChartTypeStackedBar, ChartTypeDonut, ChartTypeLine, ChartTypeGroupedBar:
		return true
	}
	return false
}

// IsSeries reports whether the chart type uses x + series data rather than 1D items.
func (t ChartType) IsSeries() bool {
	return t == ChartTypeLine || t == ChartTypeGroupedBar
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

// SchemaTableRole classifies the architectural role of a table inside a SchemaBlock.
type SchemaTableRole string

const (
	SchemaTableRoleDomain SchemaTableRole = "domain"
	SchemaTableRoleJoin   SchemaTableRole = "join"
	SchemaTableRoleLookup SchemaTableRole = "lookup"
	SchemaTableRoleAuth   SchemaTableRole = "auth"
	SchemaTableRoleLog    SchemaTableRole = "log"
	SchemaTableRoleQueue  SchemaTableRole = "queue"
)

func (r SchemaTableRole) IsValid() bool {
	switch r {
	case SchemaTableRoleDomain, SchemaTableRoleJoin, SchemaTableRoleLookup,
		SchemaTableRoleAuth, SchemaTableRoleLog, SchemaTableRoleQueue:
		return true
	}
	return false
}

func ParseSchemaTableRole(raw string) (SchemaTableRole, error) {
	role := SchemaTableRole(strings.TrimSpace(strings.ToLower(raw)))
	if !role.IsValid() {
		return "", fmt.Errorf("invalid schema table role %q (allowed: %s)", raw, allowedSchemaTableRoles)
	}
	return role, nil
}

// ScenarioColumnKind selects display formatting for a column inside a ScenarioTable.
type ScenarioColumnKind string

const (
	ScenarioColumnKindText ScenarioColumnKind = "text"
	ScenarioColumnKindMono ScenarioColumnKind = "mono"
	ScenarioColumnKindChip ScenarioColumnKind = "chip"
)

func (k ScenarioColumnKind) IsValid() bool {
	switch k {
	case ScenarioColumnKindText, ScenarioColumnKindMono, ScenarioColumnKindChip:
		return true
	}
	return false
}

func ParseScenarioColumnKind(raw string) (ScenarioColumnKind, error) {
	kind := ScenarioColumnKind(strings.TrimSpace(strings.ToLower(raw)))
	if !kind.IsValid() {
		return "", fmt.Errorf("invalid scenario column kind %q (allowed: %s)", raw, allowedScenarioColumnKinds)
	}
	return kind, nil
}
