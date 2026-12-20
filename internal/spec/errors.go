package spec

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// ValidationError describes one schema, syntax, or reference problem in a Braid document.
// It implements fmt.Stringer rather than error so callers always report errors via *ValidationErrors.
type ValidationError struct {
	BlockIndex int
	BlockType  string
	Line       int
	Message    string
	Hint       string
}

func (e ValidationError) String() string {
	var b strings.Builder

	if e.Line > 0 {
		b.WriteString("line ")
		b.WriteString(strconv.Itoa(e.Line))
		b.WriteString(": ")
	}

	switch {
	case e.BlockIndex > 0 && e.BlockType != "":
		b.WriteString("block #")
		b.WriteString(strconv.Itoa(e.BlockIndex))
		b.WriteString(" (")
		b.WriteString(e.BlockType)
		b.WriteString("): ")
	case e.BlockIndex > 0:
		b.WriteString("block #")
		b.WriteString(strconv.Itoa(e.BlockIndex))
		b.WriteString(": ")
	case e.BlockType != "":
		b.WriteString(e.BlockType)
		b.WriteString(": ")
	}

	b.WriteString(e.Message)

	if e.Hint != "" {
		b.WriteString(" (hint: ")
		b.WriteString(e.Hint)
		b.WriteString(")")
	}

	return b.String()
}

// ValidationErrors collects every validation problem in a single pass so callers
// can fix all issues at once instead of hitting them one by one.
type ValidationErrors []ValidationError

func (e *ValidationErrors) Add(err ValidationError) {
	*e = append(*e, err)
}

// Sort orders validation errors deterministically by source line, then block index,
// preserving discovery order when both are equal.
func (e *ValidationErrors) Sort() {
	if e == nil || len(*e) <= 1 {
		return
	}
	slices.SortStableFunc(*e, func(a, b ValidationError) int {
		if c := cmp.Compare(a.Line, b.Line); c != 0 {
			return c
		}
		return cmp.Compare(a.BlockIndex, b.BlockIndex)
	})
}

// Err returns nil when no errors were collected, avoiding Go's typed-nil error
// interface trap where a zero-length *ValidationErrors is non-nil as an error.
func (e *ValidationErrors) Err() error {
	if e == nil || len(*e) == 0 {
		return nil
	}
	return e
}

func (e *ValidationErrors) Error() string {
	if e == nil || len(*e) == 0 {
		return ""
	}

	var b strings.Builder
	if len(*e) == 1 {
		b.WriteString("validation failed (1 error):")
	} else {
		fmt.Fprintf(&b, "validation failed (%d errors):", len(*e))
	}

	for _, item := range *e {
		b.WriteString("\n  - ")
		b.WriteString(item.String())
	}

	return b.String()
}
