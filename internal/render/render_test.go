package render

import (
	"bytes"
	"context"
	"math"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"briefwerk/internal/letter"
)

func newTestRenderer(t *testing.T) *Renderer {
	t.Helper()
	typst := os.Getenv("BRIEFWERK_TYPST")
	if typst == "" {
		var err error
		if typst, err = exec.LookPath("typst"); err != nil {
			t.Skip("typst nicht gefunden – Render-Tests übersprungen")
		}
	}
	r, err := New(Options{Typst: typst, CacheDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func sample(form string) letter.Letter {
	l := letter.Sample()
	l.Layout.Form = form
	if f, ok := strings.CutSuffix(form, "-line"); ok {
		l.Layout.Form, l.Layout.RefStyle = f, "line"
	}
	l.Normalize(time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC))
	return l
}

// Sollpositionen nach DIN 5008:2020 in mm vom linken/oberen Blattrand.
func TestLayoutGeometry(t *testing.T) {
	r := newTestRenderer(t)
	type pos struct{ x, y float64 }
	cases := map[string]map[string]pos{
		"B": {
			"address-field": {20, 45},
			"address-zone":  {25, 62.7 + 0.6},
			"info-block":    {125, 50},
			"fold-mark-1":   {4, 105},
			"fold-mark-2":   {4, 210},
			"punch-mark":    {4, 148.5},
			"subject":       {25, 90 + 2*12*25.4/72}, // zwei Leerzeilen unter dem Anschriftfeld
		},
		"A": {
			"address-field": {20, 27},
			"address-zone":  {25, 27 + 17.7 + 0.6},
			"info-block":    {125, 32},
			"fold-mark-1":   {4, 87},
			"fold-mark-2":   {4, 192},
			"punch-mark":    {4, 148.5},
		},
		// Bezugszeichenzeile: 98,46 bzw. 80,46 mm, Betreff zwei Leerzeilen
		// unter der Zeile mit den Angaben
		"B-line": {
			"ref-line": {25, 98.46},
			"subject":  {25, 98.46 + 4*12*25.4/72},
		},
		"A-line": {
			"ref-line": {25, 80.46},
			"subject":  {25, 80.46 + 4*12*25.4/72},
		},
	}
	for form, want := range cases {
		t.Run("Form"+form, func(t *testing.T) {
			probes, err := r.Probes(context.Background(), sample(form))
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]Probe{}
			for _, p := range probes {
				got[p.Name] = p
			}
			for name, w := range want {
				p, ok := got[name]
				if !ok {
					t.Errorf("%s: Messpunkt fehlt", name)
					continue
				}
				if p.Page != 1 || math.Abs(p.XMM-w.x) > 0.05 || math.Abs(p.YMM-w.y) > 0.05 {
					t.Errorf("%s: Seite %d (%.2f mm, %.2f mm), erwartet Seite 1 (%.2f mm, %.2f mm)",
						name, p.Page, p.XMM, p.YMM, w.x, w.y)
				}
			}
		})
	}
}

func TestRenderModes(t *testing.T) {
	r := newTestRenderer(t)
	for _, mode := range []Mode{ModeFlat, ModeSource} {
		t.Run(string(mode), func(t *testing.T) {
			pdf, err := r.Render(context.Background(), sample("B"), mode)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
				t.Fatalf("kein PDF: %q", pdf[:min(len(pdf), 20)])
			}
		})
	}
}

func TestRenderErrorIsReadable(t *testing.T) {
	r := newTestRenderer(t)
	l := sample("B")
	l.Layout.Form = "X" // vom Layout nicht unterstützt
	_, err := r.Render(context.Background(), l, ModeFlat)
	if err == nil {
		t.Fatal("Fehler erwartet")
	}
	if _, ok := err.(*Error); !ok {
		t.Fatalf("render.Error erwartet, bekommen %T: %v", err, err)
	}
}
