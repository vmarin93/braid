package assets

import _ "embed"

// StyleCSS is the embedded zero-JS Guided Narrative stylesheet inlined into
// compiled Braid HTML documents.
//
//go:embed style.css
var StyleCSS string
