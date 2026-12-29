package spec

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ParseLineRange parses a 1-based single line ("42") or inclusive range ("54-72")
// and returns (start, end, nil).
func ParseLineRange(raw string) (int, int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, 0, fmt.Errorf("line range is empty")
	}

	left, right, hasDash := strings.Cut(trimmed, "-")
	if !hasDash {
		line, err := parsePositiveLine(left, raw)
		if err != nil {
			return 0, 0, err
		}
		return line, line, nil
	}

	start, err := parsePositiveLine(left, raw)
	if err != nil {
		return 0, 0, err
	}
	end, err := parsePositiveLine(right, raw)
	if err != nil {
		return 0, 0, err
	}
	if end < start {
		return 0, 0, fmt.Errorf("invalid line range %q: end line %d is before start line %d", raw, end, start)
	}

	return start, end, nil
}

func parsePositiveLine(part, raw string) (int, error) {
	// ParseUint rejects leading '+' and '-' so relative-looking syntax like "5-+10" fails loudly.
	n, err := strconv.ParseUint(strings.TrimSpace(part), 10, 0)
	if err != nil || n < 1 || n > math.MaxInt {
		return 0, fmt.Errorf("invalid line range %q", raw)
	}
	return int(n), nil
}

// MarkdownBlock holds standard Markdown prose, tables, lists, or normal fenced code.
type MarkdownBlock struct {
	BlockMeta `yaml:"-"`
	Source    string
}

func (*MarkdownBlock) node()             {}
func (*MarkdownBlock) BlockType() string { return "markdown" }

// DiagramBlock holds raw D2 diagram source compiled into an inline SVG.
type DiagramBlock struct {
	BlockMeta `yaml:"-"`
	Source    string
}

func (*DiagramBlock) node()             {}
func (*DiagramBlock) BlockType() string { return "d2" }

func (b *DiagramBlock) Validate() []ValidationError {
	if b == nil {
		return []ValidationError{{
			BlockType: b.BlockType(),
			Message:   "block is nil",
		}}
	}
	if strings.TrimSpace(b.Source) == "" {
		return []ValidationError{{
			BlockType: b.BlockType(),
			Message:   "d2 diagram source is empty",
			Hint:      "add at least one node or edge (e.g. a -> b)",
		}}
	}
	return nil
}

const (
	// MaxChartItems caps chart items/series to keep visual explainers scannable and map 1-to-1 to the 6-color palette.
	MaxChartItems       = 6
	MinLineChartPoints  = 2
	MaxLineChartPoints  = 12
	MinGroupedBarSeries = 2
	MaxGroupedBarPoints = 8
	MaxGroupedBarTotal  = 24
)

// ChartBlock renders a pure-CSS (bar, stacked-bar, donut) or inline-SVG
// (line, grouped-bar) chart.
type ChartBlock struct {
	BlockMeta `yaml:"-"`
	Type      ChartType     `yaml:"type"`
	Title     string        `yaml:"title"`
	Unit      string        `yaml:"unit"`
	XLabel    string        `yaml:"x_label"`
	YLabel    string        `yaml:"y_label"`
	Items     []ChartItem   `yaml:"items"`
	X         []string      `yaml:"x"`
	Series    []ChartSeries `yaml:"series"`
}

// ChartItem is a single labeled data point inside a 1D ChartBlock.
type ChartItem struct {
	Label string   `yaml:"label"`
	Value *float64 `yaml:"value"`
	Note  string   `yaml:"note"`
}

// ChartSeries is one named data series aligned positionally with ChartBlock.X.
type ChartSeries struct {
	Label  string     `yaml:"label"`
	Values []*float64 `yaml:"values"`
}

func (*ChartBlock) node()             {}
func (*ChartBlock) BlockType() string { return "chart" }

func (b *ChartBlock) Validate() []ValidationError {
	if b == nil {
		return []ValidationError{{
			BlockType: b.BlockType(),
			Message:   "block is nil",
		}}
	}

	return b.validate(b.BlockType(), "")
}

func (b *ChartBlock) validate(blockType, fieldPrefix string) []ValidationError {
	var errs []ValidationError

	parsed, err := ParseChartType(string(b.Type))
	if err != nil {
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fmt.Sprintf("%sinvalid chart type %q", fieldPrefix, b.Type),
			Hint:      "allowed: " + allowedChartTypes,
		})
		if (len(b.X) > 0 || len(b.Series) > 0) && len(b.Items) == 0 {
			return append(errs, validateSeriesChartData(blockType, fieldPrefix, "", b.X, b.Series)...)
		}
		return append(errs, validateItemChartData(blockType, fieldPrefix, b.Items)...)
	}

	b.Type = parsed
	if parsed.IsSeries() {
		if len(b.Items) > 0 {
			errs = append(errs, ValidationError{
				BlockType: blockType,
				Message:   fmt.Sprintf("%sitems is not supported for %s charts", fieldPrefix, parsed),
				Hint:      "use x and series for line and grouped-bar charts",
			})
		}
		return append(errs, validateSeriesChartData(blockType, fieldPrefix, parsed, b.X, b.Series)...)
	}

	if len(b.X) > 0 {
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fmt.Sprintf("%sx is only supported for line and grouped-bar charts", fieldPrefix),
			Hint:      "use items for bar, stacked-bar, and donut charts, or switch type to line or grouped-bar",
		})
	}
	if len(b.Series) > 0 {
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fmt.Sprintf("%sseries is only supported for line and grouped-bar charts", fieldPrefix),
			Hint:      "use items for bar, stacked-bar, and donut charts, or switch type to line or grouped-bar",
		})
	}
	if strings.TrimSpace(b.XLabel) != "" {
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fmt.Sprintf("%sx_label is only supported for line and grouped-bar charts", fieldPrefix),
			Hint:      "remove x_label or switch type to line or grouped-bar",
		})
	}
	if strings.TrimSpace(b.YLabel) != "" {
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fmt.Sprintf("%sy_label is only supported for line and grouped-bar charts", fieldPrefix),
			Hint:      "remove y_label or switch type to line or grouped-bar",
		})
	}

	return append(errs, validateItemChartData(blockType, fieldPrefix, b.Items)...)
}

func validateItemChartData(blockType, fieldPrefix string, items []ChartItem) []ValidationError {
	var errs []ValidationError

	if len(items) == 0 {
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fieldPrefix + "items is required",
			Hint:      "add at least one item with label and value",
		})
		return errs
	}

	if len(items) > MaxChartItems {
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fmt.Sprintf("%schart supports at most %d items (got %d)", fieldPrefix, MaxChartItems, len(items)),
			Hint:      fmt.Sprintf(`aggregate smaller entries into an "Other" item so the chart has at most %d items`, MaxChartItems),
		})
	}

	for i, item := range items {
		num := i + 1
		if strings.TrimSpace(item.Label) == "" {
			errs = append(errs, ValidationError{
				BlockType: blockType,
				Message:   fmt.Sprintf("%sitem #%d: label is required", fieldPrefix, num),
				Hint:      fmt.Sprintf("add a label to item #%d", num),
			})
		}
		if item.Value == nil {
			errs = append(errs, ValidationError{
				BlockType: blockType,
				Message:   fmt.Sprintf("%sitem #%d: value is required", fieldPrefix, num),
				Hint:      fmt.Sprintf("set a non-negative numeric value on item #%d", num),
			})
			continue
		}
		v := *item.Value
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || math.Signbit(v) {
			errs = append(errs, ValidationError{
				BlockType: blockType,
				Message:   fmt.Sprintf("%sitem #%d: value must be a finite number >= 0", fieldPrefix, num),
				Hint:      fmt.Sprintf("set a non-negative numeric value on item #%d", num),
			})
		}
	}

	return errs
}

func validateSeriesChartData(blockType, fieldPrefix string, chartType ChartType, x []string, series []ChartSeries) []ValidationError {
	var errs []ValidationError

	switch {
	case len(x) == 0:
		hint := fmt.Sprintf("add between %d and %d x-axis labels", MinLineChartPoints, MaxLineChartPoints)
		if chartType == ChartTypeGroupedBar {
			hint = fmt.Sprintf("add between 1 and %d x-axis category labels", MaxGroupedBarPoints)
		}
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fieldPrefix + "x is required",
			Hint:      hint,
		})
	case chartType == ChartTypeLine && (len(x) < MinLineChartPoints || len(x) > MaxLineChartPoints):
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fmt.Sprintf("%sline chart requires between %d and %d x labels (got %d)", fieldPrefix, MinLineChartPoints, MaxLineChartPoints, len(x)),
			Hint:      fmt.Sprintf("provide between %d and %d x-axis labels", MinLineChartPoints, MaxLineChartPoints),
		})
	case chartType == ChartTypeGroupedBar && len(x) > MaxGroupedBarPoints:
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fmt.Sprintf("%sgrouped-bar chart supports at most %d x categories (got %d)", fieldPrefix, MaxGroupedBarPoints, len(x)),
			Hint:      fmt.Sprintf("group or trim categories so x has at most %d labels", MaxGroupedBarPoints),
		})
	}

	for i, lbl := range x {
		if strings.TrimSpace(lbl) == "" {
			errs = append(errs, ValidationError{
				BlockType: blockType,
				Message:   fmt.Sprintf("%sx #%d: label is required", fieldPrefix, i+1),
				Hint:      fmt.Sprintf("add a non-empty label at x #%d", i+1),
			})
		}
	}

	switch {
	case len(series) == 0:
		hint := fmt.Sprintf("add between 1 and %d series with label and values", MaxChartItems)
		if chartType == ChartTypeGroupedBar {
			hint = fmt.Sprintf("add between %d and %d series with label and values", MinGroupedBarSeries, MaxChartItems)
		}
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fieldPrefix + "series is required",
			Hint:      hint,
		})
		return errs
	case chartType == ChartTypeGroupedBar && len(series) < MinGroupedBarSeries:
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fmt.Sprintf("%sgrouped-bar chart requires at least %d series (got %d)", fieldPrefix, MinGroupedBarSeries, len(series)),
			Hint:      "use type: bar for a single series, or add a second series to compare",
		})
	case len(series) > MaxChartItems:
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fmt.Sprintf("%schart supports at most %d series (got %d)", fieldPrefix, MaxChartItems, len(series)),
			Hint:      fmt.Sprintf("keep at most %d series so each maps to a distinct palette hue", MaxChartItems),
		})
	}

	if chartType == ChartTypeGroupedBar && len(x) > 0 && len(x) <= MaxGroupedBarPoints &&
		len(series) >= MinGroupedBarSeries && len(series) <= MaxChartItems &&
		len(x)*len(series) > MaxGroupedBarTotal {
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fmt.Sprintf("%sgrouped-bar chart has %d bars (%d categories × %d series; max %d)", fieldPrefix, len(x)*len(series), len(x), len(series), MaxGroupedBarTotal),
			Hint:      fmt.Sprintf("reduce categories or series so categories × series <= %d", MaxGroupedBarTotal),
		})
	}

	allowNegative := chartType == ChartTypeLine || chartType == ""
	var minVal, maxVal float64
	hasFinite := false

	for i, s := range series {
		num := i + 1
		sName := strings.TrimSpace(s.Label)
		sLabel := indexedLabel(num, sName)

		if sName == "" {
			errs = append(errs, ValidationError{
				BlockType: blockType,
				Message:   fmt.Sprintf("%sseries #%d: label is required", fieldPrefix, num),
				Hint:      fmt.Sprintf("add a label to series #%d", num),
			})
		}

		if len(s.Values) == 0 {
			errs = append(errs, ValidationError{
				BlockType: blockType,
				Message:   fmt.Sprintf("%sseries %s: values is required", fieldPrefix, sLabel),
				Hint:      "provide numeric values matching x",
			})
			continue
		}

		if len(x) > 0 && len(s.Values) != len(x) {
			errs = append(errs, ValidationError{
				BlockType: blockType,
				Message:   fmt.Sprintf("%sseries %s: has %d values (expected %d to match x)", fieldPrefix, sLabel, len(s.Values), len(x)),
				Hint:      fmt.Sprintf("provide exactly %d numeric values matching x", len(x)),
			})
		}

		for j, ptr := range s.Values {
			ptNum := j + 1
			if ptr == nil {
				errs = append(errs, ValidationError{
					BlockType: blockType,
					Message:   fmt.Sprintf("%sseries %s: value #%d is required", fieldPrefix, sLabel, ptNum),
					Hint:      "replace null with a finite numeric value",
				})
				continue
			}
			v := *ptr
			if math.IsNaN(v) || math.IsInf(v, 0) {
				if allowNegative {
					errs = append(errs, ValidationError{
						BlockType: blockType,
						Message:   fmt.Sprintf("%sseries %s: value #%d must be a finite number", fieldPrefix, sLabel, ptNum),
						Hint:      fmt.Sprintf("set a finite numeric value at series %s point #%d", sLabel, ptNum),
					})
				} else {
					errs = append(errs, ValidationError{
						BlockType: blockType,
						Message:   fmt.Sprintf("%sseries %s: value #%d must be a finite number >= 0", fieldPrefix, sLabel, ptNum),
						Hint:      fmt.Sprintf("set a non-negative numeric value at series %s point #%d", sLabel, ptNum),
					})
				}
				continue
			}
			if !allowNegative && (v < 0 || math.Signbit(v)) {
				errs = append(errs, ValidationError{
					BlockType: blockType,
					Message:   fmt.Sprintf("%sseries %s: value #%d must be a finite number >= 0", fieldPrefix, sLabel, ptNum),
					Hint:      fmt.Sprintf("set a non-negative numeric value at series %s point #%d (or use type: line for signed data)", sLabel, ptNum),
				})
				continue
			}
			if !hasFinite {
				minVal, maxVal = v, v
				hasFinite = true
			} else {
				minVal = min(minVal, v)
				maxVal = max(maxVal, v)
			}
		}
	}

	if hasFinite && math.IsInf(maxVal-minVal, 0) {
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fieldPrefix + "series values span overflows float64",
			Hint:      "use smaller finite values whose min-to-max span fits in float64",
		})
	}

	return errs
}

// CardsBlock renders a concept/component glossary grid.
type CardsBlock struct {
	BlockMeta `yaml:"-"`
	Title     string     `yaml:"title"`
	Items     []CardItem `yaml:"items"`
}

// CardItem describes one component, type, or concept in a CardsBlock.
type CardItem struct {
	Title   string   `yaml:"title"`
	File    string   `yaml:"file"`
	Summary string   `yaml:"summary"`
	Tags    []string `yaml:"tags"`
	Quirk   string   `yaml:"quirk"`
}

func (*CardsBlock) node()             {}
func (*CardsBlock) BlockType() string { return "cards" }

func (b *CardsBlock) Validate() []ValidationError {
	if b == nil {
		return []ValidationError{{
			BlockType: b.BlockType(),
			Message:   "block is nil",
		}}
	}

	var errs []ValidationError

	if len(b.Items) == 0 {
		errs = append(errs, ValidationError{
			BlockType: b.BlockType(),
			Message:   "items is required",
			Hint:      "add at least one card with title and summary",
		})
		return errs
	}

	for i, item := range b.Items {
		num := i + 1
		if strings.TrimSpace(item.Title) == "" {
			errs = append(errs, ValidationError{
				BlockType: b.BlockType(),
				Message:   fmt.Sprintf("item #%d: title is required", num),
				Hint:      fmt.Sprintf("add a title to item #%d", num),
			})
		}
		if strings.TrimSpace(item.Summary) == "" {
			errs = append(errs, ValidationError{
				BlockType: b.BlockType(),
				Message:   fmt.Sprintf("item #%d: summary is required", num),
				Hint:      fmt.Sprintf("add a summary to item #%d", num),
			})
		}
		for j, tag := range item.Tags {
			if strings.TrimSpace(tag) == "" {
				errs = append(errs, ValidationError{
					BlockType: b.BlockType(),
					Message:   fmt.Sprintf("item #%d: tag #%d is empty", num, j+1),
					Hint:      fmt.Sprintf("remove empty tags or provide a label on item #%d", num),
				})
			}
		}
	}

	return errs
}

// StepsBlock renders a numbered execution flow or lifecycle timeline.
type StepsBlock struct {
	BlockMeta `yaml:"-"`
	Title     string     `yaml:"title"`
	Items     []StepItem `yaml:"items"`
}

// StepItem is a single ordered step inside a StepsBlock.
type StepItem struct {
	Title  string `yaml:"title"`
	File   string `yaml:"file"`
	Detail string `yaml:"detail"`
}

func (*StepsBlock) node()             {}
func (*StepsBlock) BlockType() string { return "steps" }

func (b *StepsBlock) Validate() []ValidationError {
	if b == nil {
		return []ValidationError{{
			BlockType: b.BlockType(),
			Message:   "block is nil",
		}}
	}

	var errs []ValidationError

	if len(b.Items) == 0 {
		errs = append(errs, ValidationError{
			BlockType: b.BlockType(),
			Message:   "items is required",
			Hint:      "add at least one step with title and detail",
		})
		return errs
	}

	for i, item := range b.Items {
		num := i + 1
		if strings.TrimSpace(item.Title) == "" {
			errs = append(errs, ValidationError{
				BlockType: b.BlockType(),
				Message:   fmt.Sprintf("item #%d: title is required", num),
				Hint:      fmt.Sprintf("add a title to item #%d", num),
			})
		}
		if strings.TrimSpace(item.Detail) == "" {
			errs = append(errs, ValidationError{
				BlockType: b.BlockType(),
				Message:   fmt.Sprintf("item #%d: detail is required", num),
				Hint:      fmt.Sprintf("add a detail explanation to item #%d", num),
			})
		}
	}

	return errs
}

// CalloutBlock highlights a quirk, trade-off, tip, or risk wired to the CSS severity filter.
type CalloutBlock struct {
	BlockMeta `yaml:"-"`
	Severity  CalloutSeverity `yaml:"severity"`
	Title     string          `yaml:"title"`
	Body      string          `yaml:"body"`
}

func (*CalloutBlock) node()             {}
func (*CalloutBlock) BlockType() string { return "callout" }

func (b *CalloutBlock) Validate() []ValidationError {
	if b == nil {
		return []ValidationError{{
			BlockType: b.BlockType(),
			Message:   "block is nil",
		}}
	}

	var errs []ValidationError

	parsed, err := ParseCalloutSeverity(string(b.Severity))
	if err != nil {
		errs = append(errs, ValidationError{
			BlockType: b.BlockType(),
			Message:   fmt.Sprintf("invalid callout severity %q", b.Severity),
			Hint:      "allowed: " + allowedCalloutSeverities,
		})
	} else {
		b.Severity = parsed
	}

	if strings.TrimSpace(b.Title) == "" {
		errs = append(errs, ValidationError{
			BlockType: b.BlockType(),
			Message:   "title is required",
			Hint:      "add a concise callout title",
		})
	}
	if strings.TrimSpace(b.Body) == "" {
		errs = append(errs, ValidationError{
			BlockType: b.BlockType(),
			Message:   "body is required",
			Hint:      "add a body explaining the quirk or takeaway",
		})
	}

	return errs
}

// SnippetBlock references a line slice of a real source file resolved from disk during rendering.
type SnippetBlock struct {
	BlockMeta `yaml:"-"`
	Title     string `yaml:"title"`
	File      string `yaml:"file"`
	Lines     string `yaml:"lines"`
	Highlight []int  `yaml:"highlight"`
	Collapsed bool   `yaml:"collapsed"`

	// StartLine and EndLine are populated by Validate() from Lines; yaml:"-" keeps
	// them out of strict YAML decoding so agents cannot set them directly.
	StartLine int `yaml:"-"`
	EndLine   int `yaml:"-"`
}

func (*SnippetBlock) node()             {}
func (*SnippetBlock) BlockType() string { return "snippet" }

func (b *SnippetBlock) Validate() []ValidationError {
	if b == nil {
		return []ValidationError{{
			BlockType: b.BlockType(),
			Message:   "block is nil",
		}}
	}

	// Clear derived bounds up front so failed re-validation never leaves stale line numbers.
	b.StartLine = 0
	b.EndLine = 0

	start, end, errs := validateFileSlice(b.BlockType(), "", &b.File, b.Lines, b.Highlight)
	if len(errs) == 0 {
		b.StartLine = start
		b.EndLine = end
	}

	return errs
}

// CompareBlock renders two stacked before/after code panels with an optional
// bottom takeaway bar.
type CompareBlock struct {
	BlockMeta   `yaml:"-"`
	Title       string      `yaml:"title"`
	Description string      `yaml:"description"`
	Before      CompareSide `yaml:"before"`
	After       CompareSide `yaml:"after"`
	WhyTitle    string      `yaml:"why_title"`
	Why         string      `yaml:"why"`
}

// CompareSide configures either the before or after panel of a CompareBlock.
// Exactly one code source must be set: inline Code (+ optional Lang) or a
// repository file slice (File + Lines + optional Highlight).
type CompareSide struct {
	Title     string `yaml:"title"`
	Subtitle  string `yaml:"subtitle"`
	Lang      string `yaml:"lang"`
	Code      string `yaml:"code"`
	File      string `yaml:"file"`
	Lines     string `yaml:"lines"`
	Highlight []int  `yaml:"highlight"`

	// StartLine and EndLine are populated by Validate() from Lines in file-slice
	// mode; yaml:"-" keeps them out of strict YAML decoding.
	StartLine int `yaml:"-"`
	EndLine   int `yaml:"-"`
}

// IsFileBacked reports whether the side references a repository file slice.
func (s CompareSide) IsFileBacked() bool {
	return strings.TrimSpace(s.File) != ""
}

func (*CompareBlock) node()             {}
func (*CompareBlock) BlockType() string { return "compare" }

func (b *CompareBlock) Validate() []ValidationError {
	if b == nil {
		return []ValidationError{{
			BlockType: b.BlockType(),
			Message:   "block is nil",
		}}
	}

	var errs []ValidationError
	errs = append(errs, b.Before.validate(b.BlockType(), "before")...)
	errs = append(errs, b.After.validate(b.BlockType(), "after")...)

	if strings.TrimSpace(b.WhyTitle) != "" && strings.TrimSpace(b.Why) == "" {
		errs = append(errs, ValidationError{
			BlockType: b.BlockType(),
			Message:   "why is required when why_title is set",
			Hint:      "add a why takeaway explaining the contrast or remove why_title",
		})
	}

	return errs
}

func (s *CompareSide) validate(blockType, sideName string) []ValidationError {
	// Clear derived bounds up front so failed re-validation never leaves stale line numbers.
	s.StartLine = 0
	s.EndLine = 0

	prefix := sideName + ": "
	var errs []ValidationError

	if strings.TrimSpace(s.Title) == "" {
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   prefix + "title is required",
			Hint:      fmt.Sprintf(`add a concise title to %s (e.g. "Naive" or "Actual")`, sideName),
		})
	}

	hasCode := strings.TrimSpace(s.Code) != ""
	hasFile := strings.TrimSpace(s.File) != ""
	hasLines := strings.TrimSpace(s.Lines) != ""
	hasLang := strings.TrimSpace(s.Lang) != ""
	hasHighlight := len(s.Highlight) > 0

	switch {
	case hasCode && (hasFile || hasLines):
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   prefix + "cannot set both inline code and file/lines",
			Hint:      "use either code (+ optional lang) or file + lines (+ optional highlight)",
		})
	case !hasCode && !hasFile && !hasLines:
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   prefix + "code or file+lines is required",
			Hint:      "provide either inline code or repository-relative file and lines",
		})
	case hasCode:
		s.Lang = strings.TrimSpace(s.Lang)
		if hasHighlight {
			errs = append(errs, ValidationError{
				BlockType: blockType,
				Message:   prefix + "highlight is not supported with inline code",
				Hint:      "remove highlight or switch to file + lines snippet mode",
			})
		}
	default:
		start, end, sliceErrs := validateFileSlice(blockType, prefix, &s.File, s.Lines, s.Highlight)
		errs = append(errs, sliceErrs...)
		if hasLang {
			errs = append(errs, ValidationError{
				BlockType: blockType,
				Message:   prefix + "lang is not supported with file snippet mode",
				Hint:      "remove lang (syntax highlighting is inferred from the file path)",
			})
		}
		if len(errs) == 0 {
			s.StartLine = start
			s.EndLine = end
		}
	}

	return errs
}

func validateFileSlice(blockType, fieldPrefix string, file *string, lines string, highlight []int) (int, int, []ValidationError) {
	var errs []ValidationError

	trimmedFile := strings.TrimSpace(*file)
	switch {
	case trimmedFile == "":
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fieldPrefix + "file is required",
			Hint:      "set file to a repository-relative path",
		})
	case strings.Contains(trimmedFile, `\`):
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fmt.Sprintf("%sfile %q contains backslash path separator", fieldPrefix, trimmedFile),
			Hint:      `use forward slashes "/" in repository-relative paths`,
		})
	default:
		*file = trimmedFile
	}

	start, end, err := ParseLineRange(lines)
	if err != nil {
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fieldPrefix + err.Error(),
			Hint:      `use a 1-based line or ascending range like "42" or "42-78"`,
		})
	}

	seen := make(map[int]bool, len(highlight))
	for _, line := range highlight {
		if seen[line] {
			errs = append(errs, ValidationError{
				BlockType: blockType,
				Message:   fmt.Sprintf("%shighlight line %d is listed more than once", fieldPrefix, line),
				Hint:      fmt.Sprintf("remove duplicate line %d from highlight", line),
			})
			continue
		}
		seen[line] = true

		if err != nil {
			if line < 1 {
				errs = append(errs, ValidationError{
					BlockType: blockType,
					Message:   fmt.Sprintf("%shighlight line %d must be >= 1", fieldPrefix, line),
					Hint:      "use 1-based line numbers inside the snippet range",
				})
			}
			continue
		}

		if line < start || line > end {
			if start == end {
				errs = append(errs, ValidationError{
					BlockType: blockType,
					Message:   fmt.Sprintf("%shighlight line %d does not match snippet line %d", fieldPrefix, line, start),
					Hint:      fmt.Sprintf("use line %d or remove it from highlight", start),
				})
			} else {
				errs = append(errs, ValidationError{
					BlockType: blockType,
					Message:   fmt.Sprintf("%shighlight line %d is outside snippet range %d-%d", fieldPrefix, line, start, end),
					Hint:      fmt.Sprintf("use line numbers between %d and %d", start, end),
				})
			}
		}
	}

	return start, end, errs
}

// AccordionBlock renders a stack of native <details> deep-dive panels.
type AccordionBlock struct {
	BlockMeta `yaml:"-"`
	Title     string          `yaml:"title"`
	Items     []AccordionItem `yaml:"items"`
}

// AccordionItem is a single collapsible topic inside an AccordionBlock.
type AccordionItem struct {
	Title string `yaml:"title"`
	Body  string `yaml:"body"`
	Open  bool   `yaml:"open"`
}

func (*AccordionBlock) node()             {}
func (*AccordionBlock) BlockType() string { return "accordion" }

func (b *AccordionBlock) Validate() []ValidationError {
	if b == nil {
		return []ValidationError{{
			BlockType: b.BlockType(),
			Message:   "block is nil",
		}}
	}

	var errs []ValidationError

	if len(b.Items) == 0 {
		errs = append(errs, ValidationError{
			BlockType: b.BlockType(),
			Message:   "items is required",
			Hint:      "add at least one item with title and body",
		})
		return errs
	}

	for i, item := range b.Items {
		num := i + 1
		if strings.TrimSpace(item.Title) == "" {
			errs = append(errs, ValidationError{
				BlockType: b.BlockType(),
				Message:   fmt.Sprintf("item #%d: title is required", num),
				Hint:      fmt.Sprintf("add a scannable title or question to item #%d", num),
			})
		}
		if strings.TrimSpace(item.Body) == "" {
			errs = append(errs, ValidationError{
				BlockType: b.BlockType(),
				Message:   fmt.Sprintf("item #%d: body is required", num),
				Hint:      fmt.Sprintf("add a Markdown body to item #%d", num),
			})
		}
	}

	return errs
}

// SchemaBlock renders a data-driven ERD (when foreign keys exist) paired with
// per-table schema cards and an optional trailing Markdown note.
type SchemaBlock struct {
	BlockMeta `yaml:"-"`
	Title     string        `yaml:"title"`
	Tables    []SchemaTable `yaml:"tables"`
	Note      string        `yaml:"note"`
}

// SchemaTable describes one database table or collection inside a SchemaBlock.
type SchemaTable struct {
	Name    string          `yaml:"name"`
	Role    SchemaTableRole `yaml:"role"`
	Note    string          `yaml:"note"`
	Columns []SchemaColumn  `yaml:"columns"`
}

// SchemaColumn describes one column or field inside a SchemaTable.
type SchemaColumn struct {
	Name string `yaml:"name"`
	Type string `yaml:"type"`
	PK   bool   `yaml:"pk"`
	FK   string `yaml:"fk"`
	Note string `yaml:"note"`
}

// SchemaForeignKey describes a resolved foreign-key edge within a SchemaBlock.
type SchemaForeignKey struct {
	ChildTableIndex  int
	ColumnIndex      int
	ParentTableIndex int
	TargetTable      string
	TargetColumn     string
}

func (*SchemaBlock) node()             {}
func (*SchemaBlock) BlockType() string { return "schema" }

type schemaTableIndex struct {
	tableIndex    int
	canonicalName string
	colsByLower   map[string]string
	colNames      []string
}

// ResolveForeignKeys resolves all valid foreign-key references across b.Tables
// in one pure pass, sharing the exact matching rules enforced by Validate().
func (b *SchemaBlock) ResolveForeignKeys() []SchemaForeignKey {
	if b == nil || len(b.Tables) == 0 {
		return nil
	}
	tablesByLower, tableNames := b.indexTables()
	fks, _ := b.resolveFKs(tablesByLower, tableNames)
	return fks
}

func (b *SchemaBlock) Validate() []ValidationError {
	if b == nil {
		return []ValidationError{{
			BlockType: b.BlockType(),
			Message:   "block is nil",
		}}
	}

	if len(b.Tables) == 0 {
		return []ValidationError{{
			BlockType: b.BlockType(),
			Message:   "tables is required",
			Hint:      "add at least one table with name and columns",
		}}
	}

	var errs []ValidationError
	tablesByLower := make(map[string]*schemaTableIndex, len(b.Tables))
	tableNames := make([]string, 0, len(b.Tables))

	// Pass 1: validate tables, roles, and columns while building the lookup index for Pass 2.
	for i := range b.Tables {
		tbl := &b.Tables[i]
		tblNum := i + 1
		name := strings.TrimSpace(tbl.Name)
		tblLabel := indexedLabel(tblNum, name)

		var idx *schemaTableIndex
		if name == "" {
			errs = append(errs, ValidationError{
				BlockType: b.BlockType(),
				Message:   fmt.Sprintf("table #%d: name is required", tblNum),
				Hint:      fmt.Sprintf("add a name to table #%d", tblNum),
			})
		} else {
			lowerName := strings.ToLower(name)
			if _, exists := tablesByLower[lowerName]; exists {
				errs = append(errs, ValidationError{
					BlockType: b.BlockType(),
					Message:   fmt.Sprintf("table %s: duplicate table name", tblLabel),
					Hint:      "use unique table names within a schema block",
				})
			} else {
				idx = &schemaTableIndex{
					tableIndex:    i,
					canonicalName: name,
					colsByLower:   make(map[string]string, len(tbl.Columns)),
					colNames:      make([]string, 0, len(tbl.Columns)),
				}
				tablesByLower[lowerName] = idx
				tableNames = append(tableNames, name)
			}
		}

		roleRaw := strings.TrimSpace(string(tbl.Role))
		if roleRaw == "" {
			tbl.Role = ""
		} else {
			parsedRole, err := ParseSchemaTableRole(roleRaw)
			if err != nil {
				errs = append(errs, ValidationError{
					BlockType: b.BlockType(),
					Message:   fmt.Sprintf("table %s: invalid role %q", tblLabel, tbl.Role),
					Hint:      "allowed: " + allowedSchemaTableRoles,
				})
			} else {
				tbl.Role = parsedRole
			}
		}

		if len(tbl.Columns) == 0 {
			errs = append(errs, ValidationError{
				BlockType: b.BlockType(),
				Message:   fmt.Sprintf("table %s: columns is required", tblLabel),
				Hint:      fmt.Sprintf("add at least one column with name and type to table %s", tblLabel),
			})
			continue
		}

		seenCols := make(map[string]bool, len(tbl.Columns))
		for j := range tbl.Columns {
			col := &tbl.Columns[j]
			colNum := j + 1
			colName := strings.TrimSpace(col.Name)
			colLabel := indexedLabel(colNum, colName)

			if colName == "" {
				errs = append(errs, ValidationError{
					BlockType: b.BlockType(),
					Message:   fmt.Sprintf("table %s: column #%d: name is required", tblLabel, colNum),
					Hint:      fmt.Sprintf("add a name to column #%d in table %s", colNum, tblLabel),
				})
			} else {
				lowerCol := strings.ToLower(colName)
				if seenCols[lowerCol] {
					errs = append(errs, ValidationError{
						BlockType: b.BlockType(),
						Message:   fmt.Sprintf("table %s: column %s: duplicate column name", tblLabel, colLabel),
						Hint:      fmt.Sprintf("use unique column names inside table %s", tblLabel),
					})
				} else {
					seenCols[lowerCol] = true
					if idx != nil {
						idx.colsByLower[lowerCol] = colName
						idx.colNames = append(idx.colNames, colName)
					}
				}
			}

			if strings.TrimSpace(col.Type) == "" {
				errs = append(errs, ValidationError{
					BlockType: b.BlockType(),
					Message:   fmt.Sprintf("table %s: column %s: type is required", tblLabel, colLabel),
					Hint:      fmt.Sprintf("add a column type (e.g. UUID, INT, TEXT) to column %s in table %s", colLabel, tblLabel),
				})
			}
		}
	}

	// Pass 2: resolve all foreign keys against the full table/column index so forward references work.
	_, fkErrs := b.resolveFKs(tablesByLower, tableNames)
	errs = append(errs, fkErrs...)

	return errs
}

func (b *SchemaBlock) indexTables() (map[string]*schemaTableIndex, []string) {
	tablesByLower := make(map[string]*schemaTableIndex, len(b.Tables))
	tableNames := make([]string, 0, len(b.Tables))

	for i := range b.Tables {
		tbl := &b.Tables[i]
		name := strings.TrimSpace(tbl.Name)
		if name == "" {
			continue
		}
		lowerName := strings.ToLower(name)
		if _, exists := tablesByLower[lowerName]; exists {
			continue
		}

		idx := &schemaTableIndex{
			tableIndex:    i,
			canonicalName: name,
			colsByLower:   make(map[string]string, len(tbl.Columns)),
			colNames:      make([]string, 0, len(tbl.Columns)),
		}
		for _, col := range tbl.Columns {
			colName := strings.TrimSpace(col.Name)
			if colName == "" {
				continue
			}
			lowerCol := strings.ToLower(colName)
			if _, exists := idx.colsByLower[lowerCol]; !exists {
				idx.colsByLower[lowerCol] = colName
				idx.colNames = append(idx.colNames, colName)
			}
		}
		tablesByLower[lowerName] = idx
		tableNames = append(tableNames, name)
	}

	return tablesByLower, tableNames
}

func (b *SchemaBlock) resolveFKs(
	tablesByLower map[string]*schemaTableIndex,
	tableNames []string,
) ([]SchemaForeignKey, []ValidationError) {
	definedTablesHint := "add the referenced table to tables"
	if len(tableNames) > 0 {
		definedTablesHint = "defined tables: " + strings.Join(tableNames, ", ")
	}

	var fks []SchemaForeignKey
	var errs []ValidationError

	for i := range b.Tables {
		tbl := &b.Tables[i]
		tblName := strings.TrimSpace(tbl.Name)
		tblLabel := indexedLabel(i+1, tblName)

		for j := range tbl.Columns {
			col := &tbl.Columns[j]
			rawFK := strings.TrimSpace(col.FK)
			if rawFK == "" {
				continue
			}

			colName := strings.TrimSpace(col.Name)
			colLabel := indexedLabel(j+1, colName)

			// Exact table match first (supports table names containing dots such as "auth.users").
			if target, ok := tablesByLower[strings.ToLower(rawFK)]; ok {
				fks = append(fks, SchemaForeignKey{
					ChildTableIndex:  i,
					ColumnIndex:      j,
					ParentTableIndex: target.tableIndex,
					TargetTable:      target.canonicalName,
				})
				continue
			}

			targetTableRaw, targetColRaw, hasDot := strings.CutLast(rawFK, ".")
			if !hasDot {
				errs = append(errs, ValidationError{
					BlockType: b.BlockType(),
					Message:   fmt.Sprintf("table %s: column %s: unknown fk target table %q", tblLabel, colLabel, rawFK),
					Hint:      definedTablesHint,
				})
				continue
			}

			targetTableRaw = strings.TrimSpace(targetTableRaw)
			targetColRaw = strings.TrimSpace(targetColRaw)
			if targetTableRaw == "" || targetColRaw == "" {
				errs = append(errs, ValidationError{
					BlockType: b.BlockType(),
					Message:   fmt.Sprintf("table %s: column %s: invalid fk target %q", tblLabel, colLabel, rawFK),
					Hint:      "use <table> or <table.column> (" + definedTablesHint + ")",
				})
				continue
			}

			target, ok := tablesByLower[strings.ToLower(targetTableRaw)]
			if !ok {
				errs = append(errs, ValidationError{
					BlockType: b.BlockType(),
					Message:   fmt.Sprintf("table %s: column %s: unknown fk target table %q", tblLabel, colLabel, targetTableRaw),
					Hint:      definedTablesHint,
				})
				continue
			}

			canonicalCol, colOK := target.colsByLower[strings.ToLower(targetColRaw)]
			if !colOK {
				hint := fmt.Sprintf("use fk: %s or a column defined on %s", target.canonicalName, target.canonicalName)
				if len(target.colNames) > 0 {
					hint = fmt.Sprintf("columns on %s: %s (or use fk: %s)", target.canonicalName, strings.Join(target.colNames, ", "), target.canonicalName)
				}
				errs = append(errs, ValidationError{
					BlockType: b.BlockType(),
					Message:   fmt.Sprintf("table %s: column %s: unknown fk target column %q on table %q", tblLabel, colLabel, targetColRaw, target.canonicalName),
					Hint:      hint,
				})
				continue
			}

			if tblName != "" && colName != "" &&
				strings.EqualFold(target.canonicalName, tblName) &&
				strings.EqualFold(canonicalCol, colName) {
				errs = append(errs, ValidationError{
					BlockType: b.BlockType(),
					Message:   fmt.Sprintf("table %s: column %s: fk cannot reference itself", tblLabel, colLabel),
					Hint:      "point fk to a primary or unique key column (e.g. id)",
				})
				continue
			}

			fks = append(fks, SchemaForeignKey{
				ChildTableIndex:  i,
				ColumnIndex:      j,
				ParentTableIndex: target.tableIndex,
				TargetTable:      target.canonicalName,
				TargetColumn:     canonicalCol,
			})
		}
	}

	return fks, errs
}

func indexedLabel(num int, name string) string {
	if name == "" {
		return fmt.Sprintf("#%d", num)
	}
	return fmt.Sprintf("#%d (%s)", num, name)
}

// SnippetRef is a reusable repository file-slice reference embedded inside
// compound blocks (such as TransformStage).
type SnippetRef struct {
	File      string `yaml:"file"`
	Lines     string `yaml:"lines"`
	Highlight []int  `yaml:"highlight"`

	// StartLine and EndLine are populated by Validate() from Lines; yaml:"-" keeps
	// them out of strict YAML decoding so agents cannot set them directly.
	StartLine int `yaml:"-"`
	EndLine   int `yaml:"-"`
}

// Validate checks the file path, line range, and highlight bounds, populating
// StartLine and EndLine on success.
func (r *SnippetRef) Validate(blockType, fieldPrefix string) []ValidationError {
	if r == nil {
		return nil
	}
	// Clear derived bounds up front so failed re-validation never leaves stale line numbers.
	r.StartLine = 0
	r.EndLine = 0

	start, end, errs := validateFileSlice(blockType, fieldPrefix, &r.File, r.Lines, r.Highlight)
	if len(errs) == 0 {
		r.StartLine = start
		r.EndLine = end
	}
	return errs
}

const (
	// MinTransformStages and MaxTransformStages bound pipeline length so stages
	// stay scannable across horizontal and wrapped multi-row layouts.
	MinTransformStages = 2
	MaxTransformStages = 6
)

// TransformBlock renders 2–6 connected pipeline stages showing how data mutates
// across transformations via structured rows, inline code, or zero-echo snippets.
type TransformBlock struct {
	BlockMeta `yaml:"-"`
	Title     string           `yaml:"title"`
	Stages    []TransformStage `yaml:"stages"`
	Note      string           `yaml:"note"`
}

// TransformStage describes one transformation step inside a TransformBlock.
// Exactly one body kind must be set: Rows, Code (+ optional Lang), or Snippet.
type TransformStage struct {
	Title   string         `yaml:"title"`
	Badge   string         `yaml:"badge"`
	Rows    []TransformRow `yaml:"rows"`
	Code    string         `yaml:"code"`
	Lang    string         `yaml:"lang"`
	Snippet *SnippetRef    `yaml:"snippet"`
	Note    string         `yaml:"note"`
}

// IsSnippetBacked reports whether the stage references a repository file slice.
func (s TransformStage) IsSnippetBacked() bool {
	return s.Snippet != nil
}

// HasCode reports whether the stage contains an inline code body.
func (s TransformStage) HasCode() bool {
	return strings.TrimSpace(s.Code) != ""
}

// TransformRow describes one labeled data entry inside a row-based TransformStage.
type TransformRow struct {
	Label  string `yaml:"label"`
	Value  string `yaml:"value"`
	Note   string `yaml:"note"`
	Pruned bool   `yaml:"pruned"`
}

func (*TransformBlock) node()             {}
func (*TransformBlock) BlockType() string { return "transform" }

func (b *TransformBlock) Validate() []ValidationError {
	if b == nil {
		return []ValidationError{{
			BlockType: b.BlockType(),
			Message:   "block is nil",
		}}
	}

	if len(b.Stages) == 0 {
		return []ValidationError{{
			BlockType: b.BlockType(),
			Message:   "stages is required",
			Hint:      fmt.Sprintf("add between %d and %d stages showing how data mutates across the pipeline", MinTransformStages, MaxTransformStages),
		}}
	}

	var errs []ValidationError
	if len(b.Stages) < MinTransformStages || len(b.Stages) > MaxTransformStages {
		errs = append(errs, ValidationError{
			BlockType: b.BlockType(),
			Message:   fmt.Sprintf("transform requires between %d and %d stages (got %d)", MinTransformStages, MaxTransformStages, len(b.Stages)),
			Hint:      fmt.Sprintf("provide between %d and %d stages", MinTransformStages, MaxTransformStages),
		})
	}

	for i := range b.Stages {
		errs = append(errs, b.Stages[i].validate(b.BlockType(), i+1)...)
	}

	if len(errs) > 0 {
		for i := range b.Stages {
			if b.Stages[i].Snippet != nil {
				b.Stages[i].Snippet.StartLine = 0
				b.Stages[i].Snippet.EndLine = 0
			}
		}
	}

	return errs
}

func (s *TransformStage) validate(blockType string, stageNum int) []ValidationError {
	// Clear derived snippet bounds up front even if validation fails on another field.
	if s.Snippet != nil {
		s.Snippet.StartLine = 0
		s.Snippet.EndLine = 0
	}

	title := strings.TrimSpace(s.Title)
	stageLabel := indexedLabel(stageNum, title)
	prefix := fmt.Sprintf("stage %s: ", stageLabel)

	var errs []ValidationError
	if title == "" {
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fmt.Sprintf("stage #%d: title is required", stageNum),
			Hint:      fmt.Sprintf("add a concise title to stage #%d", stageNum),
		})
	}

	hasRows := s.Rows != nil
	hasCode := s.Code != ""
	hasSnippet := s.Snippet != nil
	hasLang := strings.TrimSpace(s.Lang) != ""

	var kinds []string
	if hasRows {
		kinds = append(kinds, "rows")
	}
	if hasCode {
		kinds = append(kinds, "code")
	}
	if hasSnippet {
		kinds = append(kinds, "snippet")
	}

	if hasCode {
		s.Lang = strings.TrimSpace(s.Lang)
	} else if hasLang {
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   prefix + "lang is only supported with inline code",
			Hint:      "remove lang or set inline code on this stage",
		})
	}

	switch len(kinds) {
	case 0:
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   prefix + "body is required",
			Hint:      "set exactly one of rows, code (+ optional lang), or snippet (file + lines)",
		})
	case 1:
		switch {
		case hasRows:
			errs = append(errs, validateTransformRows(blockType, prefix, s.Rows)...)
		case hasCode:
			if strings.TrimSpace(s.Code) == "" {
				errs = append(errs, ValidationError{
					BlockType: blockType,
					Message:   prefix + "code must not be empty",
					Hint:      "provide non-empty inline code or switch to rows / snippet",
				})
			}
		case hasSnippet:
			errs = append(errs, s.Snippet.Validate(blockType, prefix+"snippet: ")...)
		}
	default:
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fmt.Sprintf("%scannot combine %s in one stage", prefix, strings.Join(kinds, " and ")),
			Hint:      "use exactly one body kind per stage: rows, code, or snippet",
		})
	}

	if len(errs) > 0 && s.Snippet != nil {
		s.Snippet.StartLine = 0
		s.Snippet.EndLine = 0
	}

	return errs
}

func validateTransformRows(blockType, stagePrefix string, rows []TransformRow) []ValidationError {
	if len(rows) == 0 {
		return []ValidationError{{
			BlockType: blockType,
			Message:   stagePrefix + "rows must contain at least one item",
			Hint:      "add at least one row with a label (and optional value, note, pruned)",
		}}
	}

	var errs []ValidationError
	for i, row := range rows {
		rowNum := i + 1
		if strings.TrimSpace(row.Label) == "" {
			errs = append(errs, ValidationError{
				BlockType: blockType,
				Message:   fmt.Sprintf("%srow #%d: label is required", stagePrefix, rowNum),
				Hint:      fmt.Sprintf("add a label to row #%d", rowNum),
			})
		}
	}

	return errs
}

const (
	// MinScenarioItems and MaxScenarioItems bound selectable scenarios so the
	// pure-CSS :has(:checked) switcher stays compact and scannable on one row.
	MinScenarioItems = 2
	MaxScenarioItems = 6
)

// ScenarioBlock renders a zero-JS switcher (tabs or numbered steps) where each
// scenario displays a synchronized combination of gauge, readouts, chart, table,
// prose, and code or zero-echo snippet.
type ScenarioBlock struct {
	BlockMeta `yaml:"-"`
	Title     string             `yaml:"title"`
	Numbered  bool               `yaml:"numbered"`
	Gauge     *ScenarioGaugeSpec `yaml:"gauge"`
	Columns   []ScenarioColumn   `yaml:"columns"`
	Scenarios []ScenarioItem     `yaml:"scenarios"`
	Note      string             `yaml:"note"`
}

// ScenarioGaugeSpec defines shared min/max scale bounds for per-scenario gauges.
type ScenarioGaugeSpec struct {
	Label string   `yaml:"label"`
	Min   *float64 `yaml:"min"`
	Max   *float64 `yaml:"max"`
	Unit  string   `yaml:"unit"`
}

// ScenarioItem describes one selectable scenario, step, or tab inside a ScenarioBlock.
type ScenarioItem struct {
	Label    string            `yaml:"label"`
	Active   bool              `yaml:"active"`
	Badge    string            `yaml:"badge"`
	Tone     MetricTone        `yaml:"tone"`
	Title    string            `yaml:"title"`
	Gauge    *ScenarioGauge    `yaml:"gauge"`
	Readouts []ScenarioReadout `yaml:"readouts"`
	Body     string            `yaml:"body"`
	Chart    *ScenarioChart    `yaml:"chart"`
	Table    *ScenarioTable    `yaml:"table"`
	Code     string            `yaml:"code"`
	Lang     string            `yaml:"lang"`
	Snippet  *SnippetRef       `yaml:"snippet"`
}

// IsSnippetBacked reports whether the scenario references a repository file slice.
func (s ScenarioItem) IsSnippetBacked() bool {
	return s.Snippet != nil
}

// HasCode reports whether the scenario contains an inline code block.
func (s ScenarioItem) HasCode() bool {
	return strings.TrimSpace(s.Code) != ""
}

// ScenarioGauge holds a single scenario's reading against the block's shared gauge bounds.
type ScenarioGauge struct {
	Value *float64   `yaml:"value"`
	Note  string     `yaml:"note"`
	Tone  MetricTone `yaml:"tone"`
}

// ScenarioReadout describes one compact metric/state card inside a scenario panel.
type ScenarioReadout struct {
	Label  string     `yaml:"label"`
	Value  string     `yaml:"value"`
	Detail string     `yaml:"detail"`
	Tone   MetricTone `yaml:"tone"`
}

// ScenarioChart embeds a chart inside a scenario panel.
type ScenarioChart struct {
	Type   ChartType     `yaml:"type"`
	Title  string        `yaml:"title"`
	Unit   string        `yaml:"unit"`
	XLabel string        `yaml:"x_label"`
	YLabel string        `yaml:"y_label"`
	Items  []ChartItem   `yaml:"items"`
	X      []string      `yaml:"x"`
	Series []ChartSeries `yaml:"series"`
}

// ToChartBlock converts the embedded scenario chart into a standalone ChartBlock
// so validation and rendering share a single source of truth without field drift.
func (c *ScenarioChart) ToChartBlock() *ChartBlock {
	if c == nil {
		return nil
	}
	return &ChartBlock{
		Type:   c.Type,
		Title:  c.Title,
		Unit:   c.Unit,
		XLabel: c.XLabel,
		YLabel: c.YLabel,
		Items:  c.Items,
		X:      c.X,
		Series: c.Series,
	}
}

// ScenarioColumn defines one column header and display kind for a ScenarioTable.
type ScenarioColumn struct {
	Label string             `yaml:"label"`
	Kind  ScenarioColumnKind `yaml:"kind"`
}

// ScenarioTable renders a data-driven table with optional mono and chip columns.
type ScenarioTable struct {
	Title   string           `yaml:"title"`
	Columns []ScenarioColumn `yaml:"columns"`
	Rows    [][]string       `yaml:"rows"`
}

func (*ScenarioBlock) node()             {}
func (*ScenarioBlock) BlockType() string { return "scenario" }

func (b *ScenarioBlock) Validate() []ValidationError {
	if b == nil {
		return []ValidationError{{
			BlockType: b.BlockType(),
			Message:   "block is nil",
		}}
	}

	// Clear derived snippet bounds up front so failed re-validation never leaves stale line numbers.
	for i := range b.Scenarios {
		if b.Scenarios[i].Snippet != nil {
			b.Scenarios[i].Snippet.StartLine = 0
			b.Scenarios[i].Snippet.EndLine = 0
		}
	}

	var errs []ValidationError

	gaugeBoundsValid := false
	if b.Gauge != nil {
		gaugeErrs := validateScenarioGaugeSpec(b.BlockType(), b.Gauge)
		errs = append(errs, gaugeErrs...)
		gaugeBoundsValid = len(gaugeErrs) == 0
	}

	if b.Columns != nil {
		errs = append(errs, validateScenarioColumns(b.BlockType(), "columns: ", b.Columns)...)
	}

	if len(b.Scenarios) == 0 {
		errs = append(errs, ValidationError{
			BlockType: b.BlockType(),
			Message:   "scenarios is required",
			Hint:      fmt.Sprintf("add between %d and %d scenarios to switch between", MinScenarioItems, MaxScenarioItems),
		})
		return errs
	}

	if len(b.Scenarios) < MinScenarioItems || len(b.Scenarios) > MaxScenarioItems {
		errs = append(errs, ValidationError{
			BlockType: b.BlockType(),
			Message:   fmt.Sprintf("scenario requires between %d and %d scenarios (got %d)", MinScenarioItems, MaxScenarioItems, len(b.Scenarios)),
			Hint:      fmt.Sprintf("provide between %d and %d scenarios", MinScenarioItems, MaxScenarioItems),
		})
	}

	activeCount := 0
	anyGauge := false
	anyInheritedTable := false
	for i := range b.Scenarios {
		sc := &b.Scenarios[i]
		if sc.Active {
			activeCount++
			if activeCount > 1 {
				scLabel := indexedLabel(i+1, strings.TrimSpace(sc.Label))
				errs = append(errs, ValidationError{
					BlockType: b.BlockType(),
					Message:   fmt.Sprintf("scenario %s: only one scenario can set active: true", scLabel),
					Hint:      "mark at most one scenario as active: true (or omit active to default to scenario #1)",
				})
			}
		}
		if sc.Gauge != nil {
			anyGauge = true
		}
		if sc.Table != nil && sc.Table.Columns == nil {
			anyInheritedTable = true
		}
		errs = append(errs, sc.validate(b.BlockType(), i+1, b.Gauge, gaugeBoundsValid, b.Columns)...)
	}

	if b.Gauge != nil && !anyGauge {
		errs = append(errs, ValidationError{
			BlockType: b.BlockType(),
			Message:   "gauge is configured at block level but no scenario provides a gauge value",
			Hint:      "add gauge: {value: ...} to at least one scenario or remove top-level gauge",
		})
	}
	if len(b.Columns) > 0 && !anyInheritedTable {
		errs = append(errs, ValidationError{
			BlockType: b.BlockType(),
			Message:   "columns is configured at block level but no scenario table inherits it",
			Hint:      "add a scenario table omitting columns or remove top-level columns",
		})
	}

	if len(errs) > 0 {
		for i := range b.Scenarios {
			if b.Scenarios[i].Snippet != nil {
				b.Scenarios[i].Snippet.StartLine = 0
				b.Scenarios[i].Snippet.EndLine = 0
			}
		}
	}

	return errs
}

func validateScenarioGaugeSpec(blockType string, g *ScenarioGaugeSpec) []ValidationError {
	var errs []ValidationError

	validateBound := func(name string, ptr *float64) bool {
		switch {
		case ptr == nil:
			errs = append(errs, ValidationError{
				BlockType: blockType,
				Message:   fmt.Sprintf("gauge: %s is required", name),
				Hint:      "set finite numeric min and max bounds on gauge (e.g. min: 0, max: 100)",
			})
			return false
		case math.IsNaN(*ptr) || math.IsInf(*ptr, 0):
			errs = append(errs, ValidationError{
				BlockType: blockType,
				Message:   fmt.Sprintf("gauge: %s must be a finite number", name),
				Hint:      "set finite numeric min and max bounds on gauge",
			})
			return false
		default:
			return true
		}
	}

	minValid := validateBound("min", g.Min)
	maxValid := validateBound("max", g.Max)

	if minValid && maxValid {
		switch {
		case *g.Min >= *g.Max:
			errs = append(errs, ValidationError{
				BlockType: blockType,
				Message:   fmt.Sprintf("gauge: min (%g) must be less than max (%g)", *g.Min, *g.Max),
				Hint:      "set min strictly smaller than max",
			})
		case math.IsInf(*g.Max-*g.Min, 0):
			errs = append(errs, ValidationError{
				BlockType: blockType,
				Message:   fmt.Sprintf("gauge: range [%g, %g] overflows float64 span", *g.Min, *g.Max),
				Hint:      "choose smaller finite min and max bounds whose difference fits in float64",
			})
		}
	}

	return errs
}

func validateScenarioColumns(blockType, fieldPrefix string, cols []ScenarioColumn) []ValidationError {
	if len(cols) == 0 {
		return []ValidationError{{
			BlockType: blockType,
			Message:   fieldPrefix + "must contain at least one column",
			Hint:      "add at least one column with a label (and optional kind: text, mono, or chip)",
		}}
	}

	var errs []ValidationError
	for i := range cols {
		col := &cols[i]
		colNum := i + 1
		if strings.TrimSpace(col.Label) == "" {
			errs = append(errs, ValidationError{
				BlockType: blockType,
				Message:   fmt.Sprintf("%scolumn #%d: label is required", fieldPrefix, colNum),
				Hint:      fmt.Sprintf("add a label to column #%d", colNum),
			})
		}
		if rawKind := strings.TrimSpace(string(col.Kind)); rawKind == "" {
			col.Kind = ""
		} else {
			parsed, err := ParseScenarioColumnKind(rawKind)
			if err != nil {
				errs = append(errs, ValidationError{
					BlockType: blockType,
					Message:   fmt.Sprintf("%scolumn #%d: invalid kind %q", fieldPrefix, colNum, col.Kind),
					Hint:      "allowed: " + allowedScenarioColumnKinds,
				})
			} else {
				col.Kind = parsed
			}
		}
	}
	return errs
}

func (s *ScenarioItem) validate(
	blockType string,
	num int,
	blockGauge *ScenarioGaugeSpec,
	gaugeBoundsValid bool,
	blockColumns []ScenarioColumn,
) []ValidationError {
	label := strings.TrimSpace(s.Label)
	scLabel := indexedLabel(num, label)
	prefix := fmt.Sprintf("scenario %s: ", scLabel)

	var errs []ValidationError
	if label == "" {
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fmt.Sprintf("scenario #%d: label is required", num),
			Hint:      fmt.Sprintf("add a short tab/step label to scenario #%d", num),
		})
	}

	errs = append(errs, validateOptionalMetricTone(blockType, prefix, &s.Tone)...)

	if s.Gauge != nil {
		errs = append(errs, validateScenarioGaugeValue(blockType, prefix+"gauge: ", s.Gauge, blockGauge, gaugeBoundsValid)...)
	}

	if s.Readouts != nil {
		errs = append(errs, validateScenarioReadouts(blockType, prefix+"readouts: ", s.Readouts)...)
	}

	if s.Chart != nil {
		cb := s.Chart.ToChartBlock()
		errs = append(errs, cb.validate(blockType, prefix+"chart: ")...)
		s.Chart.Type = cb.Type
	}

	if s.Table != nil {
		errs = append(errs, validateScenarioTable(blockType, prefix+"table: ", s.Table, blockColumns)...)
	}

	hasCode := s.Code != ""
	hasSnippet := s.Snippet != nil
	hasLang := strings.TrimSpace(s.Lang) != ""

	switch {
	case hasCode && hasSnippet:
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   prefix + "cannot combine code and snippet in one scenario",
			Hint:      "use either inline code (+ optional lang) or snippet (file + lines)",
		})
	case hasCode:
		s.Lang = strings.TrimSpace(s.Lang)
		if strings.TrimSpace(s.Code) == "" {
			errs = append(errs, ValidationError{
				BlockType: blockType,
				Message:   prefix + "code must not be empty",
				Hint:      "provide non-empty inline code or remove code",
			})
		}
	case hasSnippet:
		if hasLang {
			errs = append(errs, ValidationError{
				BlockType: blockType,
				Message:   prefix + "lang is only supported with inline code",
				Hint:      "remove lang (syntax highlighting is inferred from the snippet file path)",
			})
		}
		errs = append(errs, s.Snippet.Validate(blockType, prefix+"snippet: ")...)
	default:
		if hasLang {
			errs = append(errs, ValidationError{
				BlockType: blockType,
				Message:   prefix + "lang is only supported with inline code",
				Hint:      "remove lang or set inline code on this scenario",
			})
		}
	}

	hasContent := strings.TrimSpace(s.Body) != "" ||
		s.Gauge != nil ||
		len(s.Readouts) > 0 ||
		s.Chart != nil ||
		s.Table != nil ||
		hasCode ||
		hasSnippet
	if !hasContent {
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   prefix + "must include at least one content view",
			Hint:      "add at least one of body, gauge, readouts, chart, table, code, or snippet",
		})
	}

	return errs
}

func validateOptionalMetricTone(blockType, fieldPrefix string, tone *MetricTone) []ValidationError {
	raw := strings.TrimSpace(string(*tone))
	if raw == "" {
		*tone = ""
		return nil
	}
	parsed, err := ParseMetricTone(raw)
	if err != nil {
		return []ValidationError{{
			BlockType: blockType,
			Message:   fmt.Sprintf("%sinvalid tone %q", fieldPrefix, *tone),
			Hint:      "allowed: " + allowedMetricTones,
		}}
	}
	*tone = parsed
	return nil
}

func validateScenarioGaugeValue(
	blockType, fieldPrefix string,
	g *ScenarioGauge,
	bounds *ScenarioGaugeSpec,
	boundsValid bool,
) []ValidationError {
	var errs []ValidationError

	if bounds == nil {
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fieldPrefix + "requires top-level gauge bounds",
			Hint:      "add a top-level gauge: {min, max, label, unit} definition to the scenario block",
		})
	}

	switch {
	case g.Value == nil:
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fieldPrefix + "value is required",
			Hint:      "set a finite numeric value within the top-level gauge min..max range",
		})
	case math.IsNaN(*g.Value) || math.IsInf(*g.Value, 0):
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fieldPrefix + "value must be a finite number",
			Hint:      "set a finite numeric value within the top-level gauge min..max range",
		})
	case boundsValid && (*g.Value < *bounds.Min || *g.Value > *bounds.Max):
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fmt.Sprintf("%svalue %g is outside gauge range [%g, %g]", fieldPrefix, *g.Value, *bounds.Min, *bounds.Max),
			Hint:      fmt.Sprintf("use a value between %g and %g or widen top-level gauge min/max", *bounds.Min, *bounds.Max),
		})
	}

	errs = append(errs, validateOptionalMetricTone(blockType, fieldPrefix, &g.Tone)...)
	return errs
}

func validateScenarioReadouts(blockType, fieldPrefix string, readouts []ScenarioReadout) []ValidationError {
	if len(readouts) == 0 {
		return []ValidationError{{
			BlockType: blockType,
			Message:   fieldPrefix + "must contain at least one item",
			Hint:      "add at least one readout with label and value or remove readouts",
		}}
	}

	var errs []ValidationError
	for i := range readouts {
		r := &readouts[i]
		num := i + 1
		if strings.TrimSpace(r.Label) == "" {
			errs = append(errs, ValidationError{
				BlockType: blockType,
				Message:   fmt.Sprintf("%sitem #%d: label is required", fieldPrefix, num),
				Hint:      fmt.Sprintf("add a label to readout #%d", num),
			})
		}
		if strings.TrimSpace(r.Value) == "" {
			errs = append(errs, ValidationError{
				BlockType: blockType,
				Message:   fmt.Sprintf("%sitem #%d: value is required", fieldPrefix, num),
				Hint:      fmt.Sprintf("add a value to readout #%d", num),
			})
		}
		errs = append(errs, validateOptionalMetricTone(blockType, fmt.Sprintf("%sitem #%d: ", fieldPrefix, num), &r.Tone)...)
	}
	return errs
}

func validateScenarioTable(
	blockType, fieldPrefix string,
	tbl *ScenarioTable,
	blockColumns []ScenarioColumn,
) []ValidationError {
	var errs []ValidationError

	effectiveCols := blockColumns
	if tbl.Columns != nil {
		errs = append(errs, validateScenarioColumns(blockType, fieldPrefix+"columns: ", tbl.Columns)...)
		effectiveCols = tbl.Columns
	} else if len(blockColumns) == 0 {
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fieldPrefix + "columns is required",
			Hint:      "set columns on this table or define shared top-level columns on the scenario block",
		})
	}

	if len(tbl.Rows) == 0 {
		errs = append(errs, ValidationError{
			BlockType: blockType,
			Message:   fieldPrefix + "rows is required",
			Hint:      "add at least one row matching the table columns",
		})
		return errs
	}

	colCount := len(effectiveCols)
	if colCount > 0 {
		for i, row := range tbl.Rows {
			if len(row) != colCount {
				errs = append(errs, ValidationError{
					BlockType: blockType,
					Message:   fmt.Sprintf("%srow #%d has %d cells (expected %d to match columns)", fieldPrefix, i+1, len(row), colCount),
					Hint:      fmt.Sprintf("provide exactly %d cell values per row", colCount),
				})
			}
		}
	}

	return errs
}
