//go:build !js

// Package serve holds the embedded web app for `onism serve`.
package serve

import (
	"embed"
	"io/fs"
)

//go:embed web
var web embed.FS

// Web is the web app's file tree (index.html at the root).
func Web() fs.FS {
	sub, err := fs.Sub(web, "web")
	if err != nil {
		panic(err)
	}
	return sub
}
