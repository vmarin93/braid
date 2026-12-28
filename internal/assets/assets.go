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
	FeatureDiagram
	FeatureSyntax

	// FeatureAll enables every built-in CSS partial.
	FeatureAll = FeatureProse | FeatureCards | FeatureSteps | FeatureCallout |
		FeatureChart | FeatureSnippet | FeatureCompare | FeatureDiagram | FeatureSyntax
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
	//go:embed styles/diagram.css
	diagramCSS string
	//go:embed styles/syntax.css
	syntaxCSS string
)

type cssPart struct {
	feature StyleFeature
	css     string
}

var optionalCSSParts = [...]cssPart{
	{feature: FeatureProse, css: proseCSS},
	{feature: FeatureCards, css: cardsCSS},
	{feature: FeatureSteps, css: stepsCSS},
	{feature: FeatureCallout, css: calloutCSS},
	{feature: FeatureChart, css: chartCSS},
	{feature: FeatureSnippet, css: snippetCSS},
	{feature: FeatureCompare, css: compareCSS},
	{feature: FeatureDiagram, css: diagramCSS},
	{feature: FeatureSyntax, css: syntaxCSS},
}

// StyleCSS is the complete embedded zero-JS Guided Narrative stylesheet assembled
// from all built-in CSS partials.
var StyleCSS = AssembleCSS(FeatureAll)

// AssembleCSS builds a deterministic stylesheet containing the core layout/token
// foundation plus only the requested optional feature partials.
func AssembleCSS(features StyleFeature) string {
	var b strings.Builder
	b.Grow(len(coreCSS))
	b.WriteString(strings.TrimRight(coreCSS, "\n"))

	for _, part := range optionalCSSParts {
		if features&part.feature == 0 {
			continue
		}
		b.WriteString("\n\n")
		b.WriteString(strings.TrimRight(part.css, "\n"))
	}

	b.WriteByte('\n')
	return b.String()
}
