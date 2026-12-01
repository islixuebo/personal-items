// Package web holds the production frontend build embedded into the server.
package web

import "embed"

// Files contains web/dist copied here by `make build`. `all:` keeps the
// placeholder .keep so the package still compiles before the first build.
//
//go:embed all:dist
var Files embed.FS

// HasIndex reports whether a real frontend build is embedded.
func HasIndex() bool {
	_, err := Files.Open("dist/index.html")
	return err == nil
}
