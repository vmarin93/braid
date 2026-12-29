package spec

import (
	"fmt"
	"strings"
	"unicode"
)

// Node is a single element inside a document's intro or a chapter.
// The unexported node() marker method keeps the set of implementations closed to this package.
// Implementations must use pointer receivers so []Node only holds pointers and type switches never miss.
type Node interface {
	node()
	BlockType() string
}

// BlockMeta tracks a block's position in the source Markdown file so downstream
// renderers (D2 compilation, snippet file resolution) can report exact locations.
type BlockMeta struct {
	BlockIndex int `yaml:"-"`
	SourceLine int `yaml:"-"`
}

// Document is the validated, structured representation of a Braid Markdown file.
type Document struct {
	Frontmatter Frontmatter
	IntroNodes  []Node
	Chapters    []Chapter
}

// Frontmatter holds optional hero metadata, accent hue, and KPI badges parsed from leading YAML.
type Frontmatter struct {
	Title    string      `yaml:"title"`
	Subtitle string      `yaml:"subtitle"`
	Accent   AccentColor `yaml:"accent"`
	Metrics  []Metric    `yaml:"metrics"`
}

// Metric is one KPI badge shown in the document hero strip.
type Metric struct {
	Label string     `yaml:"label"`
	Value string     `yaml:"value"`
	Tone  MetricTone `yaml:"tone"`
}

// Chapter groups nodes under a top-level ## heading into a numbered section.
type Chapter struct {
	Number int
	ID     string
	Title  string
	Nodes  []Node
}

// Slugify normalizes a title or identifier into a lowercase hyphen-separated,
// HTML5/URL-fragment-safe slug shared by parser and renderer.
func Slugify(raw string) string {
	var b strings.Builder
	prevDash := false

	for _, r := range strings.ToLower(raw) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}

	return strings.TrimRight(b.String(), "-")
}

// Validate checks the optional accent color and every frontmatter metric, normalizing
// accent and metric tones (defaulting empty metric tone to neutral).
// It returns relative errors without Line or BlockIndex so the parser can attach file locations.
func (f *Frontmatter) Validate() []ValidationError {
	if f == nil {
		return nil
	}

	var errs []ValidationError

	if strings.TrimSpace(string(f.Accent)) == "" {
		f.Accent = ""
	} else {
		parsed, err := ParseAccentColor(string(f.Accent))
		if err != nil {
			errs = append(errs, ValidationError{
				BlockType: "frontmatter",
				Message:   fmt.Sprintf("invalid accent color %q", f.Accent),
				Hint:      fmt.Sprintf("allowed: %s (or omit for %s)", allowedAccentColors, AccentColorOrange),
			})
		} else {
			f.Accent = parsed
		}
	}

	for i := range f.Metrics {
		m := &f.Metrics[i]
		num := i + 1
		if strings.TrimSpace(m.Label) == "" {
			errs = append(errs, ValidationError{
				BlockType: "frontmatter",
				Message:   fmt.Sprintf("metric #%d: label is required", num),
				Hint:      fmt.Sprintf("add a short label to metric #%d", num),
			})
		}
		if strings.TrimSpace(m.Value) == "" {
			errs = append(errs, ValidationError{
				BlockType: "frontmatter",
				Message:   fmt.Sprintf("metric #%d: value is required", num),
				Hint:      fmt.Sprintf("add a display value to metric #%d", num),
			})
		}
		if strings.TrimSpace(string(m.Tone)) == "" {
			m.Tone = MetricToneNeutral
		} else {
			parsed, err := ParseMetricTone(string(m.Tone))
			if err != nil {
				errs = append(errs, ValidationError{
					BlockType: "frontmatter",
					Message:   fmt.Sprintf("metric #%d: invalid metric tone %q", num, m.Tone),
					Hint:      fmt.Sprintf("allowed: %s (or omit for %s)", allowedMetricTones, MetricToneNeutral),
				})
			} else {
				m.Tone = parsed
			}
		}
	}

	return errs
}
