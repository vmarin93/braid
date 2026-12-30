package assets_test

import (
	"strings"
	"testing"

	"github.com/vmarin93/braid/internal/assets"
)

func TestAssembleCSS_SafeOfflineAndModular(t *testing.T) {
	t.Parallel()

	coreOnly := assets.AssembleCSS(0)
	if strings.TrimSpace(coreOnly) == "" {
		t.Fatal("AssembleCSS(0) returned empty CSS")
	}
	for _, want := range []string{
		"@layer reset,tokens,base,layout,d2,syntax,components,utilities;",
		"--in-oklab: ;",
		"--in-oklch: ;",
		"180deg var(--in-oklab),",
		"--hue-orange:",
		"--color-bg:light-dark(#f6f1e9,#151311)",
		"--color-surface-code:light-dark(#ffffff,#1a1715)",
		`:root:has([data-theme-opt="light"]:checked){color-scheme:light}`,
		`:root:has([data-theme-opt="dark"]:checked){color-scheme:dark;`,
		`.braid-theme-toggle{`,
		`@supports not ((selector(:has(*))) and (color:light-dark(white,black))){.braid-theme-toggle{display:none}}`,
		`@media print{:root{color-scheme:only light;--shadow-card:none;--shadow-stuck:none}`,
	} {
		if !strings.Contains(coreOnly, want) {
			t.Errorf("core CSS missing %q", want)
		}
	}
	if strings.Contains(coreOnly, ".braid-diagram-popover") {
		t.Errorf("core CSS unexpectedly included diagram styles")
	}
	if strings.Contains(coreOnly, ".braid-chart-ring") {
		t.Errorf("core CSS unexpectedly included chart styles")
	}

	diagramOnly := assets.AssembleCSS(assets.FeatureDiagram)
	for _, want := range []string{
		".braid-diagram-popover",
		".color-N3{color:var(--d2-n3)}",
		".color-B2{color:var(--d2-b2)}",
		".background-color-N6{background-color:var(--d2-n6)}",
		".background-color-AB5{background-color:var(--d2-ab5)}",
		".appendix text.text{fill:var(--d2-n1)}",
		".light-code{display:none}.dark-code{display:block}",
	} {
		if !strings.Contains(diagramOnly, want) {
			t.Errorf("AssembleCSS(FeatureDiagram) missing %q", want)
		}
	}
	if strings.Contains(diagramOnly, ".braid-chart-ring") {
		t.Errorf("AssembleCSS(FeatureDiagram) unexpectedly included chart styles")
	}
	if strings.Contains(diagramOnly, ".braid-accordion-item") {
		t.Errorf("AssembleCSS(FeatureDiagram) unexpectedly included accordion styles")
	}

	accordionOnly := assets.AssembleCSS(assets.FeatureAccordion)
	if !strings.Contains(accordionOnly, ".braid-accordion-item") {
		t.Errorf("AssembleCSS(FeatureAccordion) missing accordion styles")
	}
	if strings.Contains(accordionOnly, ".braid-diagram-popover") {
		t.Errorf("AssembleCSS(FeatureAccordion) unexpectedly included diagram styles")
	}
	if strings.Contains(accordionOnly, ".braid-schema-table") {
		t.Errorf("AssembleCSS(FeatureAccordion) unexpectedly included schema styles")
	}

	schemaOnly := assets.AssembleCSS(assets.FeatureSchema)
	for _, want := range []string{
		".braid-schema-table",
		"g.schema-log>g.shape>[class*=\"fill-\"]{fill:var(--hue-teal-soft)}",
		"g.schema-queue>g.shape>[class*=\"fill-\"]{fill:var(--hue-violet-soft)}",
	} {
		if !strings.Contains(schemaOnly, want) {
			t.Errorf("AssembleCSS(FeatureSchema) missing %q", want)
		}
	}
	if strings.Contains(schemaOnly, ".braid-diagram-popover") {
		t.Errorf("AssembleCSS(FeatureSchema) unexpectedly included diagram styles")
	}
	if strings.Contains(schemaOnly, ".braid-transform-stage") {
		t.Errorf("AssembleCSS(FeatureSchema) unexpectedly included transform styles")
	}

	transformOnly := assets.AssembleCSS(assets.FeatureTransform)
	if !strings.Contains(transformOnly, ".braid-transform-stage") {
		t.Errorf("AssembleCSS(FeatureTransform) missing transform styles")
	}
	if !strings.Contains(transformOnly, `content:"→" / ""`) {
		t.Errorf("AssembleCSS(FeatureTransform) did not preserve accessible generated-content alt text syntax")
	}
	if strings.Contains(transformOnly, ".braid-schema-table") {
		t.Errorf("AssembleCSS(FeatureTransform) unexpectedly included schema styles")
	}
	if strings.Contains(transformOnly, ".braid-scenario-frame") {
		t.Errorf("AssembleCSS(FeatureTransform) unexpectedly included scenario styles")
	}

	scenarioOnly := assets.AssembleCSS(assets.FeatureScenario)
	if !strings.Contains(scenarioOnly, ".braid-scenario-frame") {
		t.Errorf("AssembleCSS(FeatureScenario) missing scenario styles")
	}
	for _, want := range []string{
		`[data-scen-opt="6"]:checked`,
		`.braid-scenario-table thead th:first-child{inset-inline-start:0;z-index:3}`,
		`max-block-size:min(32rem,70vh)`,
		`.braid-scenario-table-wrap{max-block-size:none;overflow:visible}`,
		`forced-color-adjust:none`,
		`content:attr(data-scen-heading)`,
	} {
		if !strings.Contains(scenarioOnly, want) {
			t.Errorf("AssembleCSS(FeatureScenario) missing %q", want)
		}
	}
	if strings.Contains(scenarioOnly, ".braid-transform-stage") {
		t.Errorf("AssembleCSS(FeatureScenario) unexpectedly included transform styles")
	}

	scenarioSyntax := assets.AssembleCSS(assets.FeatureScenario | assets.FeatureSyntax)
	for _, want := range []string{
		`.braid-code-shell{color-scheme:only dark;`,
		`pre.chroma{color-scheme:only dark;`,
		`.braid-code-frame pre.chroma{`,
		`.braid-code-inline pre.chroma{padding-inline:var(--code-inline-pad,var(--space-4))}`,
	} {
		if !strings.Contains(scenarioSyntax, want) {
			t.Errorf("AssembleCSS(FeatureScenario|FeatureSyntax) missing %q", want)
		}
	}

	proseOnly := assets.AssembleCSS(assets.FeatureProse)
	if !strings.Contains(proseOnly, `.braid-table-wrap{max-block-size:none;overflow:visible}`) {
		t.Errorf("AssembleCSS(FeatureProse) missing @media print table unclipping")
	}

	syntaxOnly := assets.AssembleCSS(assets.FeatureSyntax)
	for _, want := range []string{
		`details.braid-code-disclosure>summary{`,
		`:dir(rtl)::before{rotate:135deg}`,
	} {
		if !strings.Contains(syntaxOnly, want) {
			t.Errorf("AssembleCSS(FeatureSyntax) missing %q", want)
		}
	}

	all := assets.AssembleCSS(assets.FeatureAll)
	if len(all) <= len(coreOnly) {
		t.Fatalf("AssembleCSS(FeatureAll) (%d bytes) should be larger than core-only (%d bytes)", len(all), len(coreOnly))
	}

	lower := strings.ToLower(all)
	for _, forbidden := range []string{"</style", "<script", "@import", "url(", "image-set("} {
		if strings.Contains(lower, forbidden) {
			t.Errorf("assembled full CSS contains disallowed sequence %q", forbidden)
		}
	}
}
