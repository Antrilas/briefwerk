// Package assets bündelt alles, was Typst zum Rendern braucht: Layouts,
// Schriften und lokal mitgelieferte Typst-Pakete. Die Dateien stecken im
// Programm selbst, damit der Container ohne Internetzugang rendern kann.
package assets

import "embed"

//go:embed all:layouts all:fonts all:packages
var FS embed.FS
