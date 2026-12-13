package render

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Ein eigenes Layout kann das eingebaute importieren und anpassen.
func TestCustomLayout(t *testing.T) {
	r := newTestRenderer(t)
	dir := t.TempDir()
	r.opt.LayoutsDir = dir
	own := filepath.Join(dir, "eigenes")
	os.MkdirAll(own, 0o755)
	os.WriteFile(filepath.Join(own, "main.typ"), []byte(`#import "/din5008/lib.typ": letter
#set text(fill: rgb("#123456"))
#letter(json("/letter.json"))
`), 0o644)
	os.MkdirAll(filepath.Join(dir, "kaputt"), 0o755) // ohne main.typ: wird nicht angeboten

	got := r.Layouts()
	if len(got) != 2 || got[0].Name != DefaultLayout || got[1].Name != "eigenes" {
		t.Fatalf("Layouts() = %+v", got)
	}

	l := sample("B")
	l.Layout.Name = "eigenes"
	pdf, err := r.Render(context.Background(), l, ModeFlat)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatal("kein PDF")
	}

	for _, name := range []string{"kaputt", "../etc", "gibtsnicht"} {
		l.Layout.Name = name
		_, err := r.Render(context.Background(), l, ModeFlat)
		var re *Error
		if !errors.As(err, &re) {
			t.Errorf("Layout %q: erwartet verständlichen Fehler, bekam %v", name, err)
		}
	}
}
