package render

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"strings"

	"github.com/vmarin93/braid/internal/spec"
)

type schemaColumnView struct {
	Name string
	Meta string
	Note template.HTML
}

type schemaTableView struct {
	Name      string
	Role      spec.SchemaTableRole
	RoleLabel string
	Note      template.HTML
	Columns   []schemaColumnView
}

type schemaView struct {
	Title     string
	AriaLabel string
	ERD       template.HTML
	Tables    []schemaTableView
	Note      template.HTML
}

var schemaTmpl = template.Must(template.New("schema").Parse(
	`<figure class="braid-schema" role="group" aria-label="{{ .AriaLabel }}">` +
		`{{- if .Title }}<figcaption class="braid-schema-title">{{ .Title }}</figcaption>{{ end -}}` +
		`{{- if .ERD }}<div class="braid-schema-erd">{{ .ERD }}</div>{{ end -}}` +
		`<div class="braid-schema-grid">` +
		`{{- range .Tables -}}` +
		`<article class="braid-schema-table"{{ if .Role }} data-role="{{ .Role }}"{{ end }} aria-label="{{ .Name }}">` +
		`<header class="braid-schema-table-head">` +
		`<span class="braid-schema-table-name">{{ .Name }}</span>` +
		`{{- if .RoleLabel }}<span class="braid-schema-role">{{ .RoleLabel }}</span>{{ end -}}` +
		`</header>` +
		`<ul class="braid-schema-cols" role="list">` +
		`{{- range .Columns -}}` +
		`<li class="braid-schema-col">` +
		`<span class="braid-schema-col-name">{{ .Name }}</span>` +
		`<span class="braid-schema-col-meta">{{ .Meta }}{{ if .Note }} &middot; {{ .Note }}{{ end }}</span>` +
		`</li>` +
		`{{- end -}}` +
		`</ul>` +
		`{{- if .Note }}<footer class="braid-schema-table-note">{{ .Note }}</footer>{{ end -}}` +
		`</article>` +
		`{{- end -}}` +
		`</div>` +
		`{{- if .Note }}<div class="braid-prose braid-schema-note">{{ .Note }}</div>{{ end -}}` +
		`</figure>`,
))

// RenderSchema compiles a validated SchemaBlock into a zero-JS table-card grid
// preceded by a generated D2 ERD whenever at least one foreign key exists.
func RenderSchema(ctx context.Context, block *spec.SchemaBlock) (template.HTML, []spec.ValidationError, error) {
	diagramNum := 0
	localFonts := newDiagramFontRegistry()
	htmlOut, _, valErrs, err := renderSchema(ctx, block, &diagramNum, localFonts, true)
	return htmlOut, valErrs, err
}

func renderSchema(
	ctx context.Context,
	block *spec.SchemaBlock,
	diagramNum *int,
	fonts *diagramFontRegistry,
	embedFontStyle bool,
) (template.HTML, bool, []spec.ValidationError, error) {
	if ctx == nil {
		return "", false, nil, errors.New("render schema: context is nil")
	}
	if err := ctx.Err(); err != nil {
		return "", false, nil, fmt.Errorf("render schema: %w", err)
	}
	if block == nil {
		return "", false, nil, errors.New("render schema: block is nil")
	}
	if diagramNum == nil {
		return "", false, nil, errors.New("render schema: diagramNum is nil")
	}

	fks := block.ResolveForeignKeys()
	type colCoord struct {
		tableIdx int
		colIdx   int
	}
	fkByCol := make(map[colCoord]spec.SchemaForeignKey, len(fks))
	for _, fk := range fks {
		fkByCol[colCoord{tableIdx: fk.ChildTableIndex, colIdx: fk.ColumnIndex}] = fk
	}

	tableViews := make([]schemaTableView, 0, len(block.Tables))
	for i, tbl := range block.Tables {
		if tbl.Role != "" && !tbl.Role.IsValid() {
			return "", false, nil, fmt.Errorf("render schema: table #%d: unsupported role %q", i+1, tbl.Role)
		}

		var tblNoteHTML template.HTML
		if trimmed := strings.TrimSpace(tbl.Note); trimmed != "" {
			var err error
			tblNoteHTML, err = renderInlineMarkdown(trimmed)
			if err != nil {
				return "", false, nil, fmt.Errorf("render schema: table #%d note: %w", i+1, err)
			}
		}

		colViews := make([]schemaColumnView, 0, len(tbl.Columns))
		for j, col := range tbl.Columns {
			colName := strings.TrimSpace(col.Name)
			colType := strings.TrimSpace(col.Type)

			var colNoteHTML template.HTML
			if trimmed := strings.TrimSpace(col.Note); trimmed != "" {
				var err error
				colNoteHTML, err = renderInlineMarkdown(trimmed)
				if err != nil {
					return "", false, nil, fmt.Errorf("render schema: table #%d column #%d note: %w", i+1, j+1, err)
				}
			}

			var fkTarget string
			if fk, ok := fkByCol[colCoord{tableIdx: i, colIdx: j}]; ok {
				fkTarget = fk.TargetTable
				if fk.TargetColumn != "" {
					fkTarget = fk.TargetTable + "." + fk.TargetColumn
				}
			}

			colViews = append(colViews, schemaColumnView{
				Name: colName,
				Meta: formatSchemaColumnMeta(colType, col.PK, fkTarget),
				Note: colNoteHTML,
			})
		}

		tableViews = append(tableViews, schemaTableView{
			Name:      strings.TrimSpace(tbl.Name),
			Role:      tbl.Role,
			RoleLabel: schemaRoleLabel(tbl.Role),
			Note:      tblNoteHTML,
			Columns:   colViews,
		})
	}

	title := strings.TrimSpace(block.Title)
	ariaLabel := title
	if ariaLabel == "" {
		ariaLabel = "Database schema"
	}

	var erdHTML template.HTML
	hasERD := len(fks) > 0
	if hasERD {
		var d2Buf strings.Builder
		d2Buf.WriteString("direction: right\n")
		var needsLogClass, needsQueueClass bool
		for _, tv := range tableViews {
			switch tv.Role {
			case spec.SchemaTableRoleLog:
				needsLogClass = true
			case spec.SchemaTableRoleQueue:
				needsQueueClass = true
			case spec.SchemaTableRoleDomain, spec.SchemaTableRoleJoin, spec.SchemaTableRoleLookup, spec.SchemaTableRoleAuth:
				// Handled by built-in D2 classes in builtinD2Prelude.
			}
		}
		if needsLogClass || needsQueueClass {
			d2Buf.WriteString("classes: {\n")
			if needsLogClass {
				d2Buf.WriteString("  schema-log: { style.border-radius: 8 }\n")
			}
			if needsQueueClass {
				d2Buf.WriteString("  schema-queue: { style.border-radius: 8 }\n")
			}
			d2Buf.WriteString("}\n")
		}
		for i, tv := range tableViews {
			label := quoteD2Lines(tv.Name)
			// Synthetic IDs (t0, t1, ...) ensure table names can never collide with
			// D2 keywords or inject D2 syntax.
			fmt.Fprintf(&d2Buf, "t%d: %s", i, label)
			if cls := schemaRoleD2Class(tv.Role); cls != "" {
				fmt.Fprintf(&d2Buf, " { class: %s }", cls)
			}
			d2Buf.WriteByte('\n')
		}
		for _, fk := range fks {
			fkCol := tableViews[fk.ChildTableIndex].Columns[fk.ColumnIndex].Name
			fmt.Fprintf(
				&d2Buf,
				"t%d -> t%d: %s {\n  source-arrowhead.shape: cf-one\n  target-arrowhead.shape: cf-many\n}\n",
				fk.ParentTableIndex,
				fk.ChildTableIndex,
				quoteD2Lines(fkCol),
			)
		}

		*diagramNum++
		synth := &spec.DiagramBlock{
			BlockMeta: block.BlockMeta,
			Source:    d2Buf.String(),
		}
		var valErrs []spec.ValidationError
		var err error
		erdHTML, valErrs, err = renderDiagram(ctx, synth, *diagramNum, fonts, embedFontStyle, ariaLabel+" ERD")
		if err != nil {
			return "", false, nil, fmt.Errorf("render schema erd: %w", err)
		}
		if len(valErrs) > 0 {
			for i := range valErrs {
				valErrs[i].BlockType = block.BlockType()
				// Clamp line to the schema block opening fence rather than leaking
				// synthetic D2 buffer line offsets.
				valErrs[i].Line = block.SourceLine
			}
			return "", false, valErrs, nil
		}
	}

	var blockNoteHTML template.HTML
	if trimmed := strings.TrimSpace(block.Note); trimmed != "" {
		var err error
		blockNoteHTML, err = renderMarkdownFragment(trimmed)
		if err != nil {
			return "", false, nil, fmt.Errorf("render schema: note: %w", err)
		}
	}

	view := schemaView{
		Title:     title,
		AriaLabel: ariaLabel,
		ERD:       erdHTML,
		Tables:    tableViews,
		Note:      blockNoteHTML,
	}
	rendered, err := execHTML(schemaTmpl, view, "schema template")
	if err != nil {
		return "", false, nil, err
	}

	return rendered, hasERD, nil, nil
}

func formatSchemaColumnMeta(colType string, pk bool, fkTarget string) string {
	var parts []string
	if colType != "" {
		parts = append(parts, colType)
	}
	if pk {
		parts = append(parts, "PK")
	}
	if fkTarget != "" {
		parts = append(parts, "FK → "+fkTarget)
	}
	return strings.Join(parts, " ")
}

func schemaRoleLabel(role spec.SchemaTableRole) string {
	switch role {
	case spec.SchemaTableRoleDomain:
		return "Domain"
	case spec.SchemaTableRoleJoin:
		return "Join"
	case spec.SchemaTableRoleLookup:
		return "Lookup"
	case spec.SchemaTableRoleAuth:
		return "Auth"
	case spec.SchemaTableRoleLog:
		return "Log"
	case spec.SchemaTableRoleQueue:
		return "Queue"
	default:
		return ""
	}
}

func schemaRoleD2Class(role spec.SchemaTableRole) string {
	switch role {
	case spec.SchemaTableRoleDomain:
		return "core"
	case spec.SchemaTableRoleJoin:
		return "related"
	case spec.SchemaTableRoleAuth:
		return "entry"
	case spec.SchemaTableRoleLookup:
		return "aux"
	case spec.SchemaTableRoleLog:
		return "schema-log"
	case spec.SchemaTableRoleQueue:
		return "schema-queue"
	default:
		return ""
	}
}

// quoteD2Lines returns a D2 double-quoted string literal joining non-empty lines
// with `\n`, neutralizing backslashes, quotes, control characters, and '$' so
// `${...}` never triggers D2 variable substitution and XML 1.0 stays valid.
func quoteD2Lines(lines ...string) string {
	var parts []string
	for _, line := range lines {
		if clean := escapeD2Line(line); clean != "" {
			parts = append(parts, clean)
		}
	}
	return `"` + strings.Join(parts, `\n`) + `"`
}

func escapeD2Line(s string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return ""
	}

	var b strings.Builder
	b.Grow(len(trimmed))
	prevSpace := false
	for _, r := range trimmed {
		switch {
		case r == '\r' || r == '\n' || r == '\t':
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
		case r < 0x20 || r == 0x7f:
			// Strip XML 1.0–illegal ASCII control bytes.
		case r == '\\' || r == '"' || r == '$':
			b.WriteByte('\\')
			b.WriteRune(r)
			prevSpace = false
		default:
			b.WriteRune(r)
			prevSpace = false
		}
	}
	return strings.TrimSpace(b.String())
}
