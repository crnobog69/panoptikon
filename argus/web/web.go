// Package web holds the page Argus serves.
package web

import "embed"

//go:embed index.html app.js pages.js argus.css logo.svg crnobog69.jpg fonts
var Files embed.FS
