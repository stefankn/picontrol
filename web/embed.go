// Package webui holds the built Svelte UI (D4). Build it with `just ui`
// (npm run build in this directory) before go build; without a build, dist
// holds only .gitkeep and the server shows its placeholder page.
package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// FS returns the built UI, or nil if it was not built.
func FS() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		return nil
	}
	if _, err := fs.Stat(sub, "index.html"); err != nil {
		return nil
	}
	return sub
}
