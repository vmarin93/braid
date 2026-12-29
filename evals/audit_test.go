package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/go-cmp/cmp"
)

func TestAuditHTML_CleanBaselineAndBraid(t *testing.T) {
	t.Parallel()

	t.Run("clean self-contained baseline HTML", func(t *testing.T) {
		t.Parallel()

		doc := []byte(`<!DOCTYPE html>
<html>
<head>
  <style>
    body { background: white; }
    .icon { background-image: url("data:image/svg+xml,<svg></svg>"); }
    .grad { fill: url(#grad1); }
  </style>
</head>
<body>
  <h1>Overview</h1>
  <h2>Architecture</h2>
  <a href="https://example.com/docs">Docs</a>
  <svg viewBox="0 0 10 10"><defs><linearGradient id="grad1"></linearGradient></defs><rect width="10" height="10"/><svg></svg></svg>
  <details><summary>Deep dive</summary><pre><code>fmt.Println("hi")</code></pre></details>
  <table><tr><th>A</th></tr><tr><td>1</td></tr></table>
</body>
</html>`)

		got := AuditHTML(doc)
		want := AuditResult{
			HTMLBytes:      len(doc),
			ZeroJS:         true,
			SelfContained:  true,
			SVGCount:       1, // nested <svg> does not double-count
			HasStyle:       true,
			HeadingCount:   2,
			DetailsCount:   1,
			TableCount:     1,
			CodeBlockCount: 1,
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("AuditHTML() mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("braid HTML excludes popover zoom duplicate SVGs and counts all 11 block types", func(t *testing.T) {
		t.Parallel()

		doc := []byte(`<!DOCTYPE html>
<html>
<head><style>.braid-chart { display: block; }</style></head>
<body>
  <h1>Walkthrough</h1>
  <figure class="braid-diagram">
    <div class="braid-diagram-canvas"><svg viewBox="0 0 10 10"></svg></div>
    <dialog class="braid-diagram-popover" popover="auto">
      <div class="braid-diagram-popover-canvas"><svg viewBox="0 0 10 10"></svg></div>
    </dialog>
  </figure>
  <figure class="braid-chart braid-chart-bar"></figure>
  <figure class="braid-cards"></figure>
  <figure class="braid-steps"></figure>
  <div class="braid-callout braid-callout-info"></div>
  <figure class="braid-snippet"><pre class="chroma">code</pre></figure>
  <details class="braid-snippet braid-snippet-collapsible"><pre class="chroma">more</pre></details>
  <figure class="braid-compare"><pre class="chroma">before</pre><pre class="chroma">after</pre></figure>
  <figure class="braid-accordion"><details class="braid-accordion-item"><summary>Deep dive</summary><p>Details</p></details></figure>
  <figure class="braid-schema">
    <div class="braid-schema-erd">
      <figure class="braid-diagram">
        <div class="braid-diagram-canvas"><svg viewBox="0 0 10 10"></svg></div>
        <dialog class="braid-diagram-popover" popover="auto">
          <div class="braid-diagram-popover-canvas"><svg viewBox="0 0 10 10"></svg></div>
        </dialog>
      </figure>
    </div>
  </figure>
  <figure class="braid-transform"><ol class="braid-transform-stages"><li><pre class="chroma">stage</pre></li></ol></figure>
  <figure class="braid-scenario"><section class="braid-scenario-panel"><figure class="braid-chart braid-chart-donut"></figure></section></figure>
</body>
</html>`)

		got := AuditHTML(doc)
		want := AuditResult{
			HTMLBytes:      len(doc),
			ZeroJS:         true,
			SelfContained:  true,
			SVGCount:       2, // standalone diagram + schema ERD (both popover copies excluded)
			HasStyle:       true,
			HeadingCount:   1,
			DetailsCount:   2,
			CodeBlockCount: 5,
			BraidBlocks: BraidBlockCounts{
				Diagrams:   1, // nested schema ERD does not double-count as a separate diagram block
				Charts:     1,
				Cards:      1,
				Steps:      1,
				Callouts:   1,
				Snippets:   2,
				Compares:   1,
				Accordions: 1,
				Schemas:    1,
				Transforms: 1,
				Scenarios:  1,
			},
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("AuditHTML() mismatch (-want +got):\n%s", diff)
		}
		if got.BraidBlocks.Total() != 12 {
			t.Errorf("BraidBlocks.Total() = %d, want 12", got.BraidBlocks.Total())
		}
	})
}

func TestAuditHTML_Violations(t *testing.T) {
	t.Parallel()

	t.Run("detects JS violations", func(t *testing.T) {
		t.Parallel()

		doc := []byte(`<!DOCTYPE html>
<html>
<body>
  <script>alert(1)</script>
  <button onclick="doThing()">Click</button>
  <a href="javascript:void(0)">Link</a>
  <form action="vbscript:msgbox(1)"></form>
</body>
</html>`)

		got := AuditHTML(doc)
		if got.ZeroJS {
			t.Fatalf("ZeroJS = true, want false")
		}
		if !got.SelfContained {
			t.Errorf("SelfContained = false, want true (script URLs belong under ZeroJS, not ExternalRefs): %v", got.ExternalRefs)
		}
		wantViolations := []string{
			"<script> element",
			"inline event handler onclick on <button>",
			`script URL "javascript:void(0)" in href on <a>`,
			`script URL "vbscript:msgbox(1)" in action on <form>`,
		}
		if diff := cmp.Diff(wantViolations, got.JSViolations); diff != "" {
			t.Errorf("JSViolations mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("detects external asset refs while keeping ZeroJS true", func(t *testing.T) {
		t.Parallel()

		doc := []byte(`<!DOCTYPE html>
<html>
<head>
  <link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=Inter">
  <style>
    @import url("https://cdn.example.com/reset.css");
    body { background: url(https://cdn.example.com/bg.png); }
  </style>
</head>
<body>
  <img src="diagram.png" srcset="https://cdn.example.com/a.png 1x, data:image/png;base64,AA== 2x">
  <div style="background: url('/local.png')"></div>
  <a href="https://example.com">Normal hyperlink is allowed</a>
</body>
</html>`)

		got := AuditHTML(doc)
		if !got.ZeroJS {
			t.Errorf("ZeroJS = false, want true: %v", got.JSViolations)
		}
		if got.SelfContained {
			t.Fatalf("SelfContained = true, want false")
		}
		wantRefs := []string{
			`<link href="https://fonts.googleapis.com/css2?family=Inter">`,
			"CSS @import in <style>",
			`CSS url("https://cdn.example.com/reset.css") in <style>`,
			`CSS url("https://cdn.example.com/bg.png") in <style>`,
			`<img src="diagram.png">`,
			`<img srcset="https://cdn.example.com/a.png">`,
			`CSS url("/local.png") in <div style>`,
		}
		if diff := cmp.Diff(wantRefs, got.ExternalRefs); diff != "" {
			t.Errorf("ExternalRefs mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestDiscoverAndAudit_WorkspaceDiffAndSelection(t *testing.T) {
	t.Parallel()

	t.Run("braid arm ignores pre-existing files and SKILL.md, prefers .braid/*.html and pairs sibling .md", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "main.go"), "package main\n")
		writeTestFile(t, filepath.Join(dir, "existing.html"), "<html><body>pre-existing</body></html>")
		writeTestFile(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main\n")
		writeTestFile(t, filepath.Join(dir, ".agents", "skills", "braid", "SKILL.md"), "# Skill\n")

		preRun, err := SnapshotFiles(dir)
		if err != nil {
			t.Fatalf("SnapshotFiles() error: %v", err)
		}
		if _, ok := preRun[".agents/skills/braid/SKILL.md"]; ok {
			t.Errorf("SnapshotFiles() should skip .agents directory")
		}
		if _, ok := preRun["existing.html"]; !ok {
			t.Errorf("SnapshotFiles() missed pre-existing file")
		}

		// Agent creates a scratch html outside .braid AND the canonical .braid/walkthrough.{md,html}.
		scratchPath := filepath.Join(dir, "scratch.html")
		writeTestFile(t, scratchPath, "<html><body>scratch</body></html>")
		now := time.Now()
		_ = os.Chtimes(scratchPath, now.Add(time.Minute), now.Add(time.Minute))

		braidHTML := `<!DOCTYPE html><html><head><style>body{}</style></head><body><figure class="braid-snippet"><pre>x</pre></figure></body></html>`
		braidMD := "---\ntitle: Demo\n---\n"
		writeTestFile(t, filepath.Join(dir, ".braid", "walkthrough.html"), braidHTML)
		writeTestFile(t, filepath.Join(dir, ".braid", "walkthrough.md"), braidMD)

		got, err := DiscoverAndAudit(dir, preRun, ArmBraid)
		if err != nil {
			t.Fatalf("DiscoverAndAudit() error: %v", err)
		}
		want := AuditResult{
			HTMLFound:      true,
			HTMLPath:       ".braid/walkthrough.html",
			HTMLBytes:      len(braidHTML),
			MDPath:         ".braid/walkthrough.md",
			MDBytes:        len(braidMD),
			ExtraHTMLFiles: []string{"scratch.html"},
			ZeroJS:         true,
			SelfContained:  true,
			HasStyle:       true,
			CodeBlockCount: 1,
			BraidBlocks:    BraidBlockCounts{Snippets: 1},
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("DiscoverAndAudit() mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("missing HTML returns HTMLFound false without error", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "main.go"), "package main\n")
		preRun, err := SnapshotFiles(dir)
		if err != nil {
			t.Fatalf("SnapshotFiles() error: %v", err)
		}

		writeTestFile(t, filepath.Join(dir, ".braid", "draft.md"), "# Draft\n")

		got, err := DiscoverAndAudit(dir, preRun, ArmBraid)
		if err != nil {
			t.Fatalf("DiscoverAndAudit() error: %v", err)
		}
		if got.HTMLFound {
			t.Errorf("HTMLFound = true, want false")
		}
		if got.MDPath != ".braid/draft.md" {
			t.Errorf("MDPath = %q, want %q", got.MDPath, ".braid/draft.md")
		}
	})
}

func TestAuditHTML_CSSScannerAndSrcsetEdgeCases(t *testing.T) {
	t.Parallel()

	t.Run("UTF-8 length-changing chars, comments, strings, and quoted data URIs with parens", func(t *testing.T) {
		t.Parallel()

		// 'İ' (U+0130) expands on strings.ToLower and 'K' (U+212A) shrinks; neither may panic or drift offsets.
		doc := []byte(`<!DOCTYPE html>
<html>
<head>
  <style>
    /* İ K @import url("https://commented.example.com/a.css"); */
    .note::after { content: "url(https://string-literal.example.com/b.png) @import"; }
    .custom { --x: my-url(https://not-css-url.example.com/c.png); }
    .svg-ok { background: url("data:image/svg+xml,<svg><g transform='rotate(45)'/></svg>"); }
    .İK-real { background-image: URL("https://cdn.example.com/real.png"); }
  </style>
</head>
<body>
  <figure class="braid-diagram">
    <div class="braid-diagram-canvas"><svg></svg></div>
    <dialog class="braid-diagram-popover">
      <h2>Zoomed</h2>
      <details><summary>Zoom details</summary><table><tr><td>1</td></tr></table></details>
      <svg></svg>
      <pre>zoomed</pre>
    </dialog>
  </figure>
</body>
</html>`)

		got := AuditHTML(doc)
		if !got.ZeroJS {
			t.Errorf("ZeroJS = false, want true: %v", got.JSViolations)
		}
		if got.SelfContained {
			t.Fatalf("SelfContained = true, want false")
		}
		wantRefs := []string{`CSS url("https://cdn.example.com/real.png") in <style>`}
		if diff := cmp.Diff(wantRefs, got.ExternalRefs); diff != "" {
			t.Errorf("ExternalRefs mismatch (-want +got):\n%s", diff)
		}
		// Popover elements must not inflate any structural counts.
		if got.SVGCount != 1 || got.HeadingCount != 0 || got.DetailsCount != 0 || got.TableCount != 0 || got.CodeBlockCount != 0 {
			t.Errorf("popover double-counted elements: svg=%d h=%d details=%d table=%d pre=%d",
				got.SVGCount, got.HeadingCount, got.DetailsCount, got.TableCount, got.CodeBlockCount)
		}
	})

	t.Run("srcset catches external URL after descriptor-less data URI", func(t *testing.T) {
		t.Parallel()

		doc := []byte(`<!DOCTYPE html><html><body>
  <img srcset="data:image/png;base64,AA==, https://evil.example.com/tracker.png">
  <img srcset="data:image/png;base64,AA== 1x, data:image/png;base64,BB== 2x">
</body></html>`)

		got := AuditHTML(doc)
		if got.SelfContained {
			t.Fatalf("SelfContained = true, want false")
		}
		wantRefs := []string{`<img srcset="https://evil.example.com/tracker.png">`}
		if diff := cmp.Diff(wantRefs, got.ExternalRefs); diff != "" {
			t.Errorf("ExternalRefs mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("visually-hidden chart fallback table does not inflate TableCount but still checks ZeroJS", func(t *testing.T) {
		t.Parallel()

		doc := []byte(`<!DOCTYPE html><html><body>
  <figure class="braid-chart braid-chart-line">
    <ul class="braid-chart-series-legend">
      <li><svg class="braid-chart-line-swatch" viewBox="0 0 24 6" aria-hidden="true"><line x1="0" y1="3" x2="24" y2="3"></line></svg><span>S1</span></li>
      <li><svg class="braid-chart-line-swatch" viewBox="0 0 24 6" aria-hidden="true"><line x1="0" y1="3" x2="24" y2="3" stroke-dasharray="6 3.5"></line></svg><span>S2</span></li>
    </ul>
    <svg viewBox="0 0 100 50"></svg>
    <div class="visually-hidden"><table><caption>Hidden data</caption><tr><td>1</td></tr></table></div>
  </figure>
  <table><tr><td>Visible</td></tr></table>
</body></html>`)

		got := AuditHTML(doc)
		if !got.ZeroJS || !got.SelfContained {
			t.Errorf("ZeroJS=%v SelfContained=%v, want true/true", got.ZeroJS, got.SelfContained)
		}
		if got.TableCount != 1 {
			t.Errorf("TableCount = %d, want 1 (visually-hidden fallback table excluded)", got.TableCount)
		}
		if got.SVGCount != 1 || got.BraidBlocks.Charts != 1 {
			t.Errorf("SVGCount=%d Charts=%d, want 1/1", got.SVGCount, got.BraidBlocks.Charts)
		}

		// Security checks must still run inside .visually-hidden subtrees.
		badDoc := []byte(`<!DOCTYPE html><html><body>
  <div class="visually-hidden"><table><tr><td onclick="evil()">x</td></tr></table></div>
</body></html>`)
		badGot := AuditHTML(badDoc)
		if badGot.ZeroJS {
			t.Errorf("ZeroJS = true for inline handler inside .visually-hidden, want false")
		}
	})
}

func TestTruncateRef_UTF8Safe(t *testing.T) {
	t.Parallel()

	// 95 ASCII bytes + multi-byte emoji spanning byte 96 + more text.
	in := strings.Repeat("a", 95) + "🚀🔥" + "tail"
	got := truncateRef(in)
	if !utf8.ValidString(got) {
		t.Fatalf("truncateRef() produced invalid UTF-8: %q", got)
	}
	want := strings.Repeat("a", 95) + "🚀..."
	if got != want {
		t.Errorf("truncateRef() = %q, want %q", got, want)
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("mkdir %q: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %q: %v", path, err)
	}
}
