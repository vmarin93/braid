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

// MaxChartItems caps chart series to keep visual explainers scannable and map 1-to-1 to the 6-color palette.
const MaxChartItems = 6

// ChartBlock renders a pure-CSS bar, stacked-bar, or donut chart.
type ChartBlock struct {
	BlockMeta `yaml:"-"`
	Type      ChartType   `yaml:"type"`
	Title     string      `yaml:"title"`
	Unit      string      `yaml:"unit"`
	Items     []ChartItem `yaml:"items"`
}

// ChartItem is a single labeled data point inside a ChartBlock.
type ChartItem struct {
	Label string   `yaml:"label"`
	Value *float64 `yaml:"value"`
	Note  string   `yaml:"note"`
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

	var errs []ValidationError

	parsed, err := ParseChartType(string(b.Type))
	if err != nil {
		errs = append(errs, ValidationError{
			BlockType: b.BlockType(),
			Message:   fmt.Sprintf("invalid chart type %q", b.Type),
			Hint:      "allowed: " + allowedChartTypes,
		})
	} else {
		b.Type = parsed
	}

	if len(b.Items) == 0 {
		errs = append(errs, ValidationError{
			BlockType: b.BlockType(),
			Message:   "items is required",
			Hint:      "add at least one item with label and value",
		})
		return errs
	}

	if len(b.Items) > MaxChartItems {
		errs = append(errs, ValidationError{
			BlockType: b.BlockType(),
			Message:   fmt.Sprintf("chart supports at most %d items (got %d)", MaxChartItems, len(b.Items)),
			Hint:      fmt.Sprintf(`aggregate smaller entries into an "Other" item so the chart has at most %d items`, MaxChartItems),
		})
	}

	for i, item := range b.Items {
		num := i + 1
		if strings.TrimSpace(item.Label) == "" {
			errs = append(errs, ValidationError{
				BlockType: b.BlockType(),
				Message:   fmt.Sprintf("item #%d: label is required", num),
				Hint:      fmt.Sprintf("add a label to item #%d", num),
			})
		}
		if item.Value == nil {
			errs = append(errs, ValidationError{
				BlockType: b.BlockType(),
				Message:   fmt.Sprintf("item #%d: value is required", num),
				Hint:      fmt.Sprintf("set a non-negative numeric value on item #%d", num),
			})
			continue
		}
		v := *item.Value
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || math.Signbit(v) {
			errs = append(errs, ValidationError{
				BlockType: b.BlockType(),
				Message:   fmt.Sprintf("item #%d: value must be a finite number >= 0", num),
				Hint:      fmt.Sprintf("set a non-negative numeric value on item #%d", num),
			})
		}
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

	var errs []ValidationError

	trimmedFile := strings.TrimSpace(b.File)
	switch {
	case trimmedFile == "":
		errs = append(errs, ValidationError{
			BlockType: b.BlockType(),
			Message:   "file is required",
			Hint:      "set file to a repository-relative path",
		})
	case strings.Contains(trimmedFile, `\`):
		errs = append(errs, ValidationError{
			BlockType: b.BlockType(),
			Message:   fmt.Sprintf("file %q contains backslash path separator", trimmedFile),
			Hint:      `use forward slashes "/" in repository-relative paths`,
		})
	default:
		b.File = trimmedFile
	}

	start, end, err := ParseLineRange(b.Lines)
	if err != nil {
		errs = append(errs, ValidationError{
			BlockType: b.BlockType(),
			Message:   err.Error(),
			Hint:      `use a 1-based line or ascending range like "42" or "42-78"`,
		})
	}

	seen := make(map[int]bool, len(b.Highlight))
	for _, line := range b.Highlight {
		if seen[line] {
			errs = append(errs, ValidationError{
				BlockType: b.BlockType(),
				Message:   fmt.Sprintf("highlight line %d is listed more than once", line),
				Hint:      fmt.Sprintf("remove duplicate line %d from highlight", line),
			})
			continue
		}
		seen[line] = true

		if err != nil {
			if line < 1 {
				errs = append(errs, ValidationError{
					BlockType: b.BlockType(),
					Message:   fmt.Sprintf("highlight line %d must be >= 1", line),
					Hint:      "use 1-based line numbers inside the snippet range",
				})
			}
			continue
		}

		if line < start || line > end {
			if start == end {
				errs = append(errs, ValidationError{
					BlockType: b.BlockType(),
					Message:   fmt.Sprintf("highlight line %d does not match snippet line %d", line, start),
					Hint:      fmt.Sprintf("use line %d or remove it from highlight", start),
				})
			} else {
				errs = append(errs, ValidationError{
					BlockType: b.BlockType(),
					Message:   fmt.Sprintf("highlight line %d is outside snippet range %d-%d", line, start, end),
					Hint:      fmt.Sprintf("use line numbers between %d and %d", start, end),
				})
			}
		}
	}

	if len(errs) == 0 {
		b.StartLine = start
		b.EndLine = end
	}

	return errs
}
