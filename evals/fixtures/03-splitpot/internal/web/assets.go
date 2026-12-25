package web

import "embed"

//go:embed templates/*.html static/app.css
var embeddedAssets embed.FS
