package render

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// pageObj findet Seitenobjekte (/Type /Page, nicht /Pages) in von Typst
// erzeugten PDFs.
var pageObj = regexp.MustCompile(`/Type\s*/Page[^s]`)

// PageCount zählt die Seiten eines von Typst erzeugten PDFs.
func PageCount(pdf []byte) int {
	return len(pageObj.FindAllIndex(pdf, -1))
}

// Merge fügt fertige PDFs (z. B. die Briefe einer Serie) zu einem Druck-PDF
// zusammen. Die Seiten werden unverändert als Vektorgrafik übernommen; das
// funktioniert mit jedem Layout. Das Ergebnis ist kein PDF/A (Typst erlaubt
// eingebettete PDFs dort nicht) und ist nur zum Drucken gedacht.
//
// duplex: Briefe mit ungerader Seitenzahl bekommen eine leere Seite, damit
// beim beidseitigen Druck jeder Brief auf einem neuen Blatt beginnt.
func (r *Renderer) Merge(ctx context.Context, pdfs [][]byte, duplex bool) ([]byte, error) {
	if len(pdfs) == 0 {
		return nil, errors.New("keine PDFs zum Zusammenfügen")
	}
	select {
	case r.sem <- struct{}{}:
		defer func() { <-r.sem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	// mehr Zeit bei großen Serien
	ctx, cancel := context.WithTimeout(ctx, r.opt.Timeout+time.Duration(len(pdfs))*time.Second)
	defer cancel()

	work, err := os.MkdirTemp(filepath.Join(r.opt.CacheDir, "work"), "m-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)

	var src strings.Builder
	src.WriteString("#set document(title: \"Serienbrief\", author: ())\n")
	src.WriteString("#set page(width: auto, height: auto, margin: 0pt)\n")
	first := true
	for i, pdf := range pdfs {
		n := PageCount(pdf)
		if n == 0 {
			return nil, fmt.Errorf("Brief %d: keine Seiten gefunden", i+1)
		}
		name := strconv.Itoa(i) + ".pdf"
		if err := os.WriteFile(filepath.Join(work, name), pdf, 0o600); err != nil {
			return nil, err
		}
		for p := 1; p <= n; p++ {
			if !first {
				src.WriteString("#pagebreak()\n")
			}
			first = false
			fmt.Fprintf(&src, "#image(%q, page: %d)\n", name, p)
		}
		if duplex && n%2 == 1 && i < len(pdfs)-1 {
			// leere A4-Seite (die Briefe sind A4)
			src.WriteString("#pagebreak()\n#box(width: 210mm, height: 297mm)\n")
		}
	}
	if err := os.WriteFile(filepath.Join(work, "merge.typ"), []byte(src.String()), 0o600); err != nil {
		return nil, err
	}
	out := filepath.Join(work, "out.pdf")
	args := append([]string{"compile"}, r.worldArgs(work)...)
	args = append(args, "--jobs", strconv.Itoa(r.opt.Jobs), filepath.Join(work, "merge.typ"), out)
	if _, err := r.run(ctx, work, args...); err != nil {
		return nil, err
	}
	return os.ReadFile(out)
}
