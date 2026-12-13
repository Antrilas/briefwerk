// Package render erzeugt aus einem Brief ein PDF, indem es die Typst-CLI
// als kurzlebigen Prozess startet. Im Leerlauf belegt das keinen Speicher.
package render

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"briefwerk/assets"
	"briefwerk/internal/letter"
)

// Mode bestimmt Art und PDF/A-Stufe der Ausgabe.
type Mode string

const (
	// ModeFlat: für den Versand. PDF/A-2u, keine eingebetteten Dateien,
	// minimale Metadaten.
	ModeFlat Mode = "flat"
	// ModeSource: für das Archiv. PDF/A-3u mit eingebetteten Quelldaten.
	ModeSource Mode = "source"
)

func ParseMode(s string) (Mode, error) {
	switch Mode(s) {
	case "", ModeFlat:
		return ModeFlat, nil
	case ModeSource:
		return ModeSource, nil
	}
	return "", fmt.Errorf("unbekannter Ausgabe-Modus %q (erlaubt: flat, source)", s)
}

func (m Mode) pdfStandard() string {
	if m == ModeSource {
		return "a-3u"
	}
	return "a-2u"
}

// DefaultLayout ist das eingebaute DIN-5008-Layout.
const DefaultLayout = "din5008"

var layoutName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,40}$`)

const maxLayoutBytes = 50 << 20

// LayoutInfo beschreibt ein verfügbares Layout.
type LayoutInfo struct {
	Name    string `json:"name"`
	Builtin bool   `json:"builtin"`
}

// Layouts listet das eingebaute und alle eigenen Layouts (Ordner mit main.typ).
func (r *Renderer) Layouts() []LayoutInfo {
	out := []LayoutInfo{{Name: DefaultLayout, Builtin: true}}
	if r.opt.LayoutsDir == "" {
		return out
	}
	entries, err := os.ReadDir(r.opt.LayoutsDir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if !e.IsDir() || e.Name() == DefaultLayout || !layoutName.MatchString(e.Name()) {
			continue
		}
		if st, err := os.Stat(filepath.Join(r.opt.LayoutsDir, e.Name(), "main.typ")); err == nil && st.Mode().IsRegular() {
			out = append(out, LayoutInfo{Name: e.Name()})
		}
	}
	return out
}

type Options struct {
	Typst       string        // Pfad zur Typst-CLI
	CacheDir    string        // beschreibbares Verzeichnis für Schriften, Pakete, Arbeitsordner
	Concurrency int           // gleichzeitige Render-Prozesse (begrenzt Spitzen-RAM)
	Jobs        int           // Threads je Typst-Prozess
	Timeout     time.Duration // Abbruch eines einzelnen Render-Vorgangs
	// LayoutsDir enthält eigene Layouts, je Ordner eine main.typ (optional).
	LayoutsDir string
}

type Renderer struct {
	opt       Options
	assetsDir string
	sem       chan struct{}
	verMu     sync.Mutex
	version   string
}

// New entpackt Schriften und Pakete in das Cache-Verzeichnis.
func New(opt Options) (*Renderer, error) {
	if opt.Typst == "" {
		opt.Typst = "typst"
	}
	if opt.Concurrency < 1 {
		opt.Concurrency = 1
	}
	if opt.Jobs < 1 {
		opt.Jobs = 1
	}
	if opt.Timeout <= 0 {
		opt.Timeout = 60 * time.Second
	}
	r := &Renderer{
		opt:       opt,
		assetsDir: filepath.Join(opt.CacheDir, "assets"),
		sem:       make(chan struct{}, opt.Concurrency),
	}
	if err := os.RemoveAll(r.assetsDir); err != nil {
		return nil, err
	}
	for _, dir := range []string{"fonts", "packages"} {
		if err := extract(assets.FS, dir, filepath.Join(r.assetsDir, dir)); err != nil {
			return nil, fmt.Errorf("assets entpacken: %w", err)
		}
	}
	if err := os.MkdirAll(filepath.Join(opt.CacheDir, "work"), 0o700); err != nil {
		return nil, err
	}
	return r, nil
}

// TypstVersion fragt die Version der Typst-CLI ab (einmal, dann zwischengespeichert).
func (r *Renderer) TypstVersion(ctx context.Context) (string, error) {
	r.verMu.Lock()
	defer r.verMu.Unlock()
	if r.version != "" {
		return r.version, nil
	}
	out, err := exec.CommandContext(ctx, r.opt.Typst, "--version").Output()
	if err == nil {
		r.version = strings.TrimSpace(string(out))
	}
	return r.version, err
}

// PDFA nennt die PDF/A-Stufe eines Modus.
func (m Mode) PDFA() string { return m.pdfStandard() }

// Error enthält die Typst-Diagnose für den Nutzer.
type Error struct{ Diagnostics string }

func (e *Error) Error() string { return "Typst-Fehler:\n" + e.Diagnostics }

// Render erzeugt das PDF.
func (r *Renderer) Render(ctx context.Context, l letter.Letter, mode Mode) ([]byte, error) {
	var pdf []byte
	err := r.withWorkdir(ctx, l, mode, func(ctx context.Context, work string) error {
		out := filepath.Join(work, "out.pdf")
		args := append([]string{"compile"}, r.worldArgs(work)...)
		args = append(args,
			"--pdf-standard", mode.pdfStandard(),
			"--jobs", strconv.Itoa(r.opt.Jobs),
			filepath.Join(work, "layout", "main.typ"), out,
		)
		if _, err := r.run(ctx, work, args...); err != nil {
			return err
		}
		var err error
		pdf, err = os.ReadFile(out)
		return err
	})
	return pdf, err
}

// Preview erzeugt die Seiten als SVG für die Vorschau im Browser. Das ist
// schneller als ein PDF/A und braucht keinen PDF-Betrachter.
func (r *Renderer) Preview(ctx context.Context, l letter.Letter) ([][]byte, error) {
	var pages [][]byte
	err := r.withWorkdir(ctx, l, ModeFlat, func(ctx context.Context, work string) error {
		outDir := filepath.Join(work, "out")
		if err := os.Mkdir(outDir, 0o700); err != nil {
			return err
		}
		args := append([]string{"compile"}, r.worldArgs(work)...)
		args = append(args,
			"--format", "svg",
			"--jobs", strconv.Itoa(r.opt.Jobs),
			filepath.Join(work, "layout", "main.typ"), filepath.Join(outDir, "{p}.svg"),
		)
		if _, err := r.run(ctx, work, args...); err != nil {
			return err
		}
		for i := 1; ; i++ {
			data, err := os.ReadFile(filepath.Join(outDir, strconv.Itoa(i)+".svg"))
			if errors.Is(err, fs.ErrNotExist) {
				break
			}
			if err != nil {
				return err
			}
			pages = append(pages, data)
		}
		if len(pages) == 0 {
			return errors.New("Typst hat keine Seiten erzeugt")
		}
		return nil
	})
	return pages, err
}

// Probe ist ein Messpunkt aus dem Layout (in mm vom linken/oberen Blattrand).
type Probe struct {
	Name string  `json:"name"`
	Page int     `json:"page"`
	XMM  float64 `json:"x_mm"`
	YMM  float64 `json:"y_mm"`
}

// Probes liefert die Positionen der Layout-Messpunkte, z. B. für Tests.
func (r *Renderer) Probes(ctx context.Context, l letter.Letter) ([]Probe, error) {
	var probes []Probe
	err := r.withWorkdir(ctx, l, ModeFlat, func(ctx context.Context, work string) error {
		args := append([]string{"eval"}, r.worldArgs(work)...)
		args = append(args,
			"--in", filepath.Join(work, "layout", "main.typ"),
			"query(<bw-probe>).map(it => it.value)",
		)
		out, err := r.run(ctx, work, args...)
		if err != nil {
			return err
		}
		var raw []struct {
			Name string `json:"name"`
			Page int    `json:"page"`
			X, Y string
		}
		if err := json.Unmarshal(out, &raw); err != nil {
			return fmt.Errorf("probes lesen: %w (%s)", err, out)
		}
		for _, p := range raw {
			x, err1 := ptToMM(p.X)
			y, err2 := ptToMM(p.Y)
			if err := errors.Join(err1, err2); err != nil {
				return err
			}
			probes = append(probes, Probe{Name: p.Name, Page: p.Page, XMM: x, YMM: y})
		}
		return nil
	})
	return probes, err
}

func (r *Renderer) worldArgs(work string) []string {
	return []string{
		"--root", work,
		"--font-path", filepath.Join(r.assetsDir, "fonts"),
		"--ignore-system-fonts",
		"--ignore-embedded-fonts",
		"--package-path", filepath.Join(r.assetsDir, "packages"),
		// leerer Cache: Pakete kommen ausschließlich aus --package-path
		"--package-cache-path", filepath.Join(work, ".pkgcache"),
		"--diagnostic-format", "short",
	}
}

func (r *Renderer) withWorkdir(ctx context.Context, l letter.Letter, mode Mode, fn func(context.Context, string) error) error {
	select {
	case r.sem <- struct{}{}:
		defer func() { <-r.sem }()
	case <-ctx.Done():
		return ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, r.opt.Timeout)
	defer cancel()

	work, err := os.MkdirTemp(filepath.Join(r.opt.CacheDir, "work"), "r-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)

	// Das eingebaute Layout liegt immer unter /din5008, damit eigene Layouts
	// es mit #import "/din5008/lib.typ" nutzen können. Das gewählte Layout
	// liegt unter /layout.
	if err := extract(assets.FS, path.Join("layouts", DefaultLayout), filepath.Join(work, DefaultLayout)); err != nil {
		return err
	}
	name := l.Layout.Name
	if name == "" {
		name = DefaultLayout
	}
	if name == DefaultLayout {
		err = extract(assets.FS, path.Join("layouts", DefaultLayout), filepath.Join(work, "layout"))
	} else {
		err = r.copyLayout(name, filepath.Join(work, "layout"))
	}
	if err != nil {
		return err
	}
	for name, data := range l.Files {
		clean := filepath.Clean(filepath.FromSlash(name))
		if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") || strings.HasPrefix(clean, "layout") ||
			strings.HasPrefix(clean, DefaultLayout) {
			return fmt.Errorf("unzulässiger Dateiname %q", name)
		}
		target := filepath.Join(work, clean)
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(target, data, 0o600); err != nil {
			return err
		}
	}
	l.Output = letter.Output{Flat: mode == ModeFlat, AttachSource: mode == ModeSource}
	data, err := json.Marshal(l)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(work, "letter.json"), data, 0o600); err != nil {
		return err
	}
	if mode == ModeSource {
		src, err := json.MarshalIndent(sourceDoc{Format: SourceFormat, Version: 1, Letter: l, Editor: l.Draft}, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(work, "source.json"), src, 0o600); err != nil {
			return err
		}
	}
	return fn(ctx, work)
}

// sourceDoc ist das Format der im PDF eingebetteten Quelldaten.
type sourceDoc struct {
	Format  string        `json:"format"`
	Version int           `json:"version"`
	Letter  letter.Letter `json:"letter"`
	// Editor: Entwurf der Oberfläche, damit der Brief vollständig
	// wiederhergestellt werden kann (nur Daten dieses Briefes).
	Editor json.RawMessage `json:"editor,omitempty"`
}

func (r *Renderer) run(ctx context.Context, work string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, r.opt.Typst, args...)
	cmd.Dir = work
	cmd.Env = []string{"LANG=C.UTF-8", "HOME=" + work}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("Typst abgebrochen: %w", ctx.Err())
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			// Interne Pfade aus der Meldung entfernen
			msg := strings.ReplaceAll(stderr.String(), work, "")
			return nil, &Error{Diagnostics: strings.TrimSpace(msg)}
		}
		return nil, fmt.Errorf("Typst starten (%s): %w", r.opt.Typst, err)
	}
	return stdout.Bytes(), nil
}

// copyLayout kopiert ein eigenes Layout (ohne symbolische Links).
func (r *Renderer) copyLayout(name, dst string) error {
	if !layoutName.MatchString(name) || r.opt.LayoutsDir == "" {
		return &Error{Diagnostics: fmt.Sprintf("Layout %q gibt es nicht", name)}
	}
	src := filepath.Join(r.opt.LayoutsDir, name)
	if _, err := os.Stat(filepath.Join(src, "main.typ")); err != nil {
		return &Error{Diagnostics: fmt.Sprintf("Layout %q gibt es nicht (erwartet: layouts/%s/main.typ)", name, name)}
	}
	var total int64
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(target, 0o755)
		case !d.Type().IsRegular():
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if total += info.Size(); total > maxLayoutBytes {
			return &Error{Diagnostics: fmt.Sprintf("Layout %q ist größer als %d MiB", name, maxLayoutBytes>>20)}
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

func extract(src fs.FS, root, dst string) error {
	return fs.WalkDir(src, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, root), "/")
		target := filepath.Join(dst, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := fs.ReadFile(src, p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

func ptToMM(s string) (float64, error) {
	v, err := strconv.ParseFloat(strings.TrimSuffix(s, "pt"), 64)
	if err != nil {
		return 0, fmt.Errorf("Länge %q: %w", s, err)
	}
	return v * 25.4 / 72, nil
}
