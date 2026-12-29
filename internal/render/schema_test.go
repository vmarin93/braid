package render_test

import (
	"context"
	"strings"
	"testing"

	"github.com/vmarin93/braid/internal/render"
	"github.com/vmarin93/braid/internal/spec"
)

func TestRenderSchema_WithForeignKeys(t *testing.T) {
	t.Parallel()

	block := &spec.SchemaBlock{
		BlockIndex: 1,
		SourceLine: 10,
		Title:      "PostgreSQL Data Model",
		Tables: []spec.SchemaTable{
			{
				Name: "users",
				Role: spec.SchemaTableRoleAuth,
				Columns: []spec.SchemaColumn{
					{Name: "id", Type: "UUID", PK: true},
					{Name: "email", Type: "VARCHAR(255)", Note: "`UNIQUE`"},
				},
			},
			{
				Name: "purchases",
				Role: spec.SchemaTableRoleDomain,
				Note: "Deduplicated by `UNIQUE(date, store_id, user_id)`.",
				Columns: []spec.SchemaColumn{
					{Name: "id", Type: "SERIAL", PK: true},
					{Name: "user_id", Type: "UUID", FK: "users.id", Note: "ON DELETE CASCADE"},
					{Name: "store_id", Type: "INT", FK: "stores"},
				},
			},
			{
				Name: "stores",
				Role: spec.SchemaTableRoleLookup,
				Columns: []spec.SchemaColumn{
					{Name: "id", Type: "SERIAL", PK: true},
					{Name: "parent_id", Type: "INT", FK: "stores.id"},
				},
			},
			{
				Name: "ownership",
				Role: spec.SchemaTableRoleJoin,
				Columns: []spec.SchemaColumn{
					{Name: "purchase_id", Type: "INT", PK: true, FK: "purchases"},
					{Name: "owner_id", Type: "UUID", PK: true, FK: "users"},
				},
			},
			{
				Name: "audit_logs",
				Role: spec.SchemaTableRoleLog,
				Columns: []spec.SchemaColumn{
					{Name: "id", Type: "BIGSERIAL", PK: true},
				},
			},
			{
				Name: "jobs",
				Role: spec.SchemaTableRoleQueue,
				Columns: []spec.SchemaColumn{
					{Name: "id", Type: "BIGSERIAL", PK: true},
				},
			},
		},
		Note: "Every table carries `created_at` maintained by trigger.",
	}
	if errs := block.Validate(); len(errs) > 0 {
		t.Fatalf("block.Validate() unexpected errors: %v", errs)
	}

	got, valErrs, err := render.RenderSchema(context.Background(), block)
	if err != nil {
		t.Fatalf("RenderSchema() unexpected error: %v", err)
	}
	if len(valErrs) > 0 {
		t.Fatalf("RenderSchema() unexpected validation errors: %v", valErrs)
	}

	htmlStr := string(got)
	for _, want := range []string{
		`class="braid-schema"`,
		`<figcaption class="braid-schema-title">PostgreSQL Data Model</figcaption>`,
		`class="braid-schema-erd"`,
		`<svg`,
		`class="braid-diagram"`,
		`aria-label="PostgreSQL Data Model ERD"`,
		`aria-label="Expand PostgreSQL Data Model ERD"`,
		`data-role="auth" aria-label="users"`,
		`data-role="domain" aria-label="purchases"`,
		`data-role="lookup" aria-label="stores"`,
		`data-role="join" aria-label="ownership"`,
		`data-role="log" aria-label="audit_logs"`,
		`data-role="queue" aria-label="jobs"`,
		`<span class="braid-schema-role">Auth</span>`,
		`<span class="braid-schema-role">Domain</span>`,
		`<span class="braid-schema-col-name">id</span><span class="braid-schema-col-meta">UUID PK</span>`,
		`<span class="braid-schema-col-name">user_id</span><span class="braid-schema-col-meta">UUID FK → users.id &middot; ON DELETE CASCADE</span>`,
		`<span class="braid-schema-col-name">store_id</span><span class="braid-schema-col-meta">INT FK → stores</span>`,
		`<span class="braid-schema-col-name">parent_id</span><span class="braid-schema-col-meta">INT FK → stores.id</span>`,
		`<span class="braid-schema-col-name">purchase_id</span><span class="braid-schema-col-meta">INT PK FK → purchases</span>`,
		`<footer class="braid-schema-table-note">Deduplicated by <code>UNIQUE(date, store_id, user_id)</code>.</footer>`,
		`<div class="braid-prose braid-schema-note"><p>Every table carries <code>created_at</code> maintained by trigger.</p></div>`,
	} {
		if !strings.Contains(htmlStr, want) {
			t.Errorf("RenderSchema() missing %q", want)
		}
	}

	// Verify ERD SVG shows table names only (no role subtitle lines inside diagram boxes)
	// and preserves semantic log/queue classes matching the table cards.
	erdPart, _, hasGrid := strings.Cut(htmlStr, `<div class="braid-schema-grid">`)
	if !hasGrid {
		t.Fatalf("RenderSchema() missing schema grid")
	}
	for _, wantClass := range []string{` schema-log"`, ` schema-queue"`} {
		if !strings.Contains(erdPart, wantClass) {
			t.Errorf("RenderSchema() ERD missing role class %q", wantClass)
		}
	}
	for _, forbiddenRole := range []string{">Auth<", ">Domain<", ">Lookup<", ">Join<", ">Log<", ">Queue<"} {
		if strings.Contains(erdPart, forbiddenRole) {
			t.Errorf("RenderSchema() ERD unexpectedly included role label %q inside SVG box", forbiddenRole)
		}
	}

	if strings.Contains(strings.ToLower(htmlStr), "<script") {
		t.Errorf("RenderSchema() unexpectedly emitted <script>")
	}
}

func TestRenderSchema_OmitsERDWhenNoForeignKeys(t *testing.T) {
	t.Parallel()

	block := &spec.SchemaBlock{
		Tables: []spec.SchemaTable{
			{
				Name: "settings",
				Columns: []spec.SchemaColumn{
					{Name: "key", Type: "TEXT", PK: true},
					{Name: "value", Type: "JSONB"},
				},
			},
		},
	}
	if errs := block.Validate(); len(errs) > 0 {
		t.Fatalf("block.Validate() unexpected errors: %v", errs)
	}

	got, valErrs, err := render.RenderSchema(context.Background(), block)
	if err != nil {
		t.Fatalf("RenderSchema() unexpected error: %v", err)
	}
	if len(valErrs) > 0 {
		t.Fatalf("RenderSchema() unexpected validation errors: %v", valErrs)
	}

	htmlStr := string(got)
	if strings.Contains(htmlStr, "braid-schema-erd") || strings.Contains(htmlStr, "<svg") {
		t.Errorf("RenderSchema() without FKs unexpectedly rendered ERD")
	}
	if !strings.Contains(htmlStr, `<article class="braid-schema-table" aria-label="settings">`) {
		t.Errorf("RenderSchema() missing named table card without data-role")
	}
	if strings.Contains(htmlStr, `data-role=`) {
		t.Errorf("RenderSchema() unexpectedly emitted data-role when role is empty")
	}
}

func TestRenderSchema_EscapesAdversarialNamesAndHTML(t *testing.T) {
	t.Parallel()

	block := &spec.SchemaBlock{
		Title: `<script>alert(1)</script>`,
		Tables: []spec.SchemaTable{
			{
				Name: "classes; a -> b \"quoted\" \\path\nline2 ${var}\x00\x07\x1f\x7f",
				Role: spec.SchemaTableRoleDomain,
				Columns: []spec.SchemaColumn{
					{Name: "id", Type: "UUID", PK: true},
				},
			},
			{
				Name: `style <img src=x onerror=alert(1)>`,
				Columns: []spec.SchemaColumn{
					{Name: "ref_${x}\\\n\"a\"\x0b\x0c", Type: "UUID", FK: "classes; a -> b \"quoted\" \\path\nline2 ${var}\x00\x07\x1f\x7f"},
				},
			},
		},
	}
	if errs := block.Validate(); len(errs) > 0 {
		t.Fatalf("block.Validate() unexpected errors: %v", errs)
	}

	got, valErrs, err := render.RenderSchema(context.Background(), block)
	if err != nil {
		t.Fatalf("RenderSchema() unexpected error: %v", err)
	}
	if len(valErrs) > 0 {
		t.Fatalf("RenderSchema() unexpected validation errors: %v", valErrs)
	}

	htmlStr := string(got)
	assertValidZeroJSHTML(t, []byte("<!DOCTYPE html><html><body>"+htmlStr+"</body></html>"))
	if !strings.Contains(htmlStr, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Errorf("RenderSchema() did not HTML-escape script tag in title")
	}
	if !strings.Contains(htmlStr, "&lt;img src=x onerror=alert(1)&gt;") {
		t.Errorf("RenderSchema() did not HTML-escape adversarial table name")
	}
	if !strings.Contains(htmlStr, "<svg") {
		t.Errorf("RenderSchema() failed to compile D2 ERD for adversarial table/column names")
	}
}

func TestRenderSchema_RuntimeErrors(t *testing.T) {
	t.Parallel()

	valid := &spec.SchemaBlock{
		Tables: []spec.SchemaTable{
			{
				Name:    "users",
				Columns: []spec.SchemaColumn{{Name: "id", Type: "UUID", PK: true}},
			},
		},
	}

	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()

	tests := []struct {
		name  string
		ctx   context.Context
		block *spec.SchemaBlock
	}{
		{name: "nil context", ctx: nil, block: valid},
		{name: "canceled context", ctx: canceledCtx, block: valid},
		{name: "nil block", ctx: t.Context(), block: nil},
		{
			name: "unsupported table role",
			ctx:  t.Context(),
			block: &spec.SchemaBlock{
				Tables: []spec.SchemaTable{
					{
						Name:    "users",
						Role:    spec.SchemaTableRole("fact"),
						Columns: []spec.SchemaColumn{{Name: "id", Type: "UUID"}},
					},
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, _, err := render.RenderSchema(tc.ctx, tc.block); err == nil {
				t.Errorf("RenderSchema(%s) error = nil, want runtime error", tc.name)
			}
		})
	}
}
