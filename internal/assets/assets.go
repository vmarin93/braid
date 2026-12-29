package assets

import (
	_ "embed"
	"strings"
)

// StyleFeature identifies an optional embedded CSS partial under internal/assets/styles/.
type StyleFeature uint32

const (
	FeatureProse StyleFeature = 1 << iota
	FeatureCards
	FeatureSteps
	FeatureCallout
	FeatureChart
	FeatureSnippet
	FeatureCompare
	FeatureAccordion
	FeatureSchema
	FeatureTransform
	FeatureScenario
	FeatureDiagram
	FeatureSyntax

	// FeatureAll enables every built-in CSS partial.
	FeatureAll = FeatureProse | FeatureCards | FeatureSteps | FeatureCallout |
		FeatureChart | FeatureSnippet | FeatureCompare | FeatureAccordion | FeatureSchema | FeatureTransform | FeatureScenario | FeatureDiagram | FeatureSyntax
)

var (
	//go:embed styles/core.css
	coreCSS string
	//go:embed styles/prose.css
	proseCSS string
	//go:embed styles/cards.css
	cardsCSS string
	//go:embed styles/steps.css
	stepsCSS string
	//go:embed styles/callout.css
	calloutCSS string
	//go:embed styles/chart.css
	chartCSS string
	//go:embed styles/snippet.css
	snippetCSS string
	//go:embed styles/compare.css
	compareCSS string
	//go:embed styles/accordion.css
	accordionCSS string
	//go:embed styles/schema.css
	schemaCSS string
	//go:embed styles/transform.css
	transformCSS string
	//go:embed styles/scenario.css
	scenarioCSS string
	//go:embed styles/diagram.css
	diagramCSS string
	//go:embed styles/syntax.css
	syntaxCSS string
)

type cssPart struct {
	feature StyleFeature
	css     string
}

var (
	minCoreCSS       = minifyCSS(coreCSS)
	optionalCSSParts = [...]cssPart{
		{feature: FeatureProse, css: minifyCSS(proseCSS)},
		{feature: FeatureCards, css: minifyCSS(cardsCSS)},
		{feature: FeatureSteps, css: minifyCSS(stepsCSS)},
		{feature: FeatureCallout, css: minifyCSS(calloutCSS)},
		{feature: FeatureChart, css: minifyCSS(chartCSS)},
		{feature: FeatureSnippet, css: minifyCSS(snippetCSS)},
		{feature: FeatureCompare, css: minifyCSS(compareCSS)},
		{feature: FeatureAccordion, css: minifyCSS(accordionCSS)},
		{feature: FeatureSchema, css: minifyCSS(schemaCSS)},
		{feature: FeatureTransform, css: minifyCSS(transformCSS)},
		{feature: FeatureScenario, css: minifyCSS(scenarioCSS)},
		{feature: FeatureDiagram, css: minifyCSS(diagramCSS)},
		{feature: FeatureSyntax, css: minifyCSS(syntaxCSS)},
	}
)

// StyleCSS is the complete embedded zero-JS Guided Narrative stylesheet assembled
// from all built-in CSS partials.
var StyleCSS = AssembleCSS(FeatureAll)

// AssembleCSS builds a deterministic minified stylesheet containing the core
// layout/token foundation plus only the requested optional feature partials.
func AssembleCSS(features StyleFeature) string {
	totalLen := len(minCoreCSS)
	for _, part := range optionalCSSParts {
		if features&part.feature != 0 {
			totalLen += len(part.css)
		}
	}

	var b strings.Builder
	b.Grow(totalLen)
	b.WriteString(minCoreCSS)
	for _, part := range optionalCSSParts {
		if features&part.feature != 0 {
			b.WriteString(part.css)
		}
	}
	return b.String()
}
