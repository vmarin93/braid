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
	if !strings.Contains(coreOnly, "--hue-blue:") {
		t.Errorf("core CSS missing OKLCH palette tokens")
	}
	if strings.Contains(coreOnly, ".braid-diagram-popover") {
		t.Errorf("core CSS unexpectedly included diagram styles")
	}
	if strings.Contains(coreOnly, ".braid-chart-ring") {
		t.Errorf("core CSS unexpectedly included chart styles")
	}

	diagramOnly := assets.AssembleCSS(assets.FeatureDiagram)
	if !strings.Contains(diagramOnly, ".braid-diagram-popover") {
		t.Errorf("AssembleCSS(FeatureDiagram) missing diagram styles")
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
	if !strings.Contains(schemaOnly, ".braid-schema-table") {
		t.Errorf("AssembleCSS(FeatureSchema) missing schema styles")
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

	all := assets.StyleCSS
	if len(all) <= len(coreOnly) {
		t.Fatalf("StyleCSS (%d bytes) should be larger than core-only (%d bytes)", len(all), len(coreOnly))
	}

	lower := strings.ToLower(all)
	for _, forbidden := range []string{"</style", "<script", "@import", "url(", "image-set("} {
		if strings.Contains(lower, forbidden) {
			t.Errorf("assembled StyleCSS contains disallowed sequence %q", forbidden)
		}
	}
}
