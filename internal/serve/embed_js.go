// Package serve holds the embedded web app for `onism serve`.
package serve

import (
	"io/fs"
	"testing/fstest"
)

// Web is empty in the browser demo: the page's files are beside it already.
func Web() fs.FS { return fstest.MapFS{} }
