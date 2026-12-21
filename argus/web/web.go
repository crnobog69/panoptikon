// Package web holds the page Argus serves.
package web

import "embed"

//go:embed index.html app.js pages.js argus.css logo.svg fonts
var Files embed.FS
