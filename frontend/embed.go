// Package frontend embeds the built UI (dist/, produced by `npm run build`)
// into the app binary. It lives here because go:embed cannot reach outside
// the package directory.
package frontend

import "embed"

//go:embed all:dist
var Dist embed.FS
