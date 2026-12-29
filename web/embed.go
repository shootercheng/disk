package web

import (
	"embed"
	"io/fs"
)

//go:embed index.html style.css app.js
var assets embed.FS

// FS returns the embedded static frontend filesystem.
func FS() fs.FS {
	return assets
}
