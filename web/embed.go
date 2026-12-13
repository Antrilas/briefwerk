// Package web enthält die gebaute Weboberfläche (web/ui → web/static/app).
package web

import (
	"embed"
	"io/fs"
	"testing/fstest"
)

//go:embed all:static
var static embed.FS

// Static liefert die gebaute Oberfläche. Fehlt der Frontend-Build (z. B. bei
// `go test` ohne vorheriges `npm run build`), erscheint ein Hinweis.
func Static() fs.FS {
	if _, err := fs.Stat(static, "static/app/index.html"); err == nil {
		sub, _ := fs.Sub(static, "static/app")
		return sub
	}
	return fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte(
		"<!DOCTYPE html><meta charset=utf-8><title>Briefwerk</title>" +
			"<p>Die Weboberfläche wurde nicht mitgebaut. Bitte <code>npm ci &amp;&amp; npm run build</code> in <code>web/ui</code> ausführen.</p>")}}
}
