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
