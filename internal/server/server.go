// Package server stellt Weboberfläche und JSON-API bereit.
package server

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"briefwerk/internal/letter"
	"briefwerk/internal/paperless"
	"briefwerk/internal/render"
	"briefwerk/internal/store"
	"briefwerk/web"
)

const maxBody = 2 << 20 // 2 MiB

type Server struct {
	Store    *store.Store
	Renderer *render.Renderer
	Version  string
	Log      *slog.Logger
	Location *time.Location
	// DBPath, BackupDir, BackupKeep: für System-Seite und Backups (optional)
	DBPath     string
	BackupDir  string
	BackupKeep int
	// Paperless: Übergabe an Paperless-ngx; nil = ausgeschaltet
	Paperless *paperless.Client
	pq        chan paperlessJob
	// Postage: Porto per INTERNETMARKE; nil = ausgeschaltet
	Postage *Postage
	// restoreMu: nur ein Hochladen oder Wiederherstellen gleichzeitig
	restoreMu sync.Mutex
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /api/version", s.version)
	mux.HandleFunc("GET /api/sample", s.sample)
	mux.HandleFunc("POST /api/render", s.render)
	mux.HandleFunc("POST /api/preview", s.preview)
	s.routesContacts(mux)
	s.routesSenders(mux)
	s.routesTemplates(mux)
	s.routesArchive(mux)
	s.routesLetters(mux)
	s.routesSystem(mux)
	s.routesRestore(mux)
	s.routesPaperless(mux)
	s.routesPostage(mux)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, errors.New("unbekannter API-Pfad"))
	})
	mux.Handle("/", staticCache(http.FileServerFS(web.Static())))
	return s.securityHeaders(mux)
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; frame-src 'self' blob:; object-src 'self' blob:; img-src 'self' data: blob:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// staticCache: index.html immer neu laden (sonst sieht man nach einem Update
// die alte Oberfläche), gehashte Dateien unter /assets/ dauerhaft cachen.
func staticCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.Store.Ping(ctx); err != nil {
		http.Error(w, "db: "+err.Error(), http.StatusServiceUnavailable)
		return
	}
	io.WriteString(w, "ok\n")
}

func (s *Server) version(w http.ResponseWriter, r *http.Request) {
	typst, err := s.Renderer.TypstVersion(r.Context())
	if err != nil {
		typst = "nicht gefunden"
	}
	writeJSON(w, http.StatusOK, map[string]any{"briefwerk": s.Version, "typst": typst, "paperless": s.Paperless != nil, "postage": s.Postage != nil})
}

func (s *Server) sample(w http.ResponseWriter, r *http.Request) {
	l := letter.Sample()
	l.Date = ""
	writeJSON(w, http.StatusOK, l)
}

func (s *Server) render(w http.ResponseWriter, r *http.Request) {
	mode, err := render.ParseMode(r.URL.Query().Get("mode"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	l, ok := s.readLetter(w, r)
	if !ok {
		return
	}

	start := time.Now()
	pdf, err := s.Renderer.Render(r.Context(), l, mode)
	// Speicher des Render-Vorgangs sofort an das System zurückgeben
	defer debug.FreeOSMemory()
	if err != nil {
		var te *render.Error
		if errors.As(err, &te) {
			writeError(w, http.StatusUnprocessableEntity, err)
			return
		}
		s.Log.Error("render", "err", err)
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.Log.Info("render", "mode", mode, "bytes", len(pdf), "ms", time.Since(start).Milliseconds())

	disposition := "inline"
	if r.URL.Query().Get("download") == "1" {
		disposition = "attachment"
	}
	if len(l.Warnings) > 0 {
		// Hinweise (z. B. leere Platzhalter) für die Oberfläche, URL-kodiert
		warn, _ := json.Marshal(l.Warnings)
		w.Header().Set("X-Briefwerk-Warnings", url.PathEscape(string(warn)))
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", disposition+`; filename="`+FileName(l)+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(pdf)
}

// readLetter liest, normalisiert und prüft den Brief aus dem Request.
func (s *Server) readLetter(w http.ResponseWriter, r *http.Request) (letter.Letter, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, err)
		return letter.Letter{}, false
	}
	return s.prepareLetter(w, r, body)
}

// preview liefert die Seiten als SVG: {"pages": ["<svg…", …], "warnings": […]}.
func (s *Server) preview(w http.ResponseWriter, r *http.Request) {
	l, ok := s.readLetter(w, r)
	if !ok {
		return
	}
	start := time.Now()
	pages, err := s.Renderer.Preview(r.Context(), l)
	defer debug.FreeOSMemory()
	if err != nil {
		var te *render.Error
		if errors.As(err, &te) {
			writeError(w, http.StatusUnprocessableEntity, err)
			return
		}
		s.Log.Error("preview", "err", err)
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	svgs := make([]string, len(pages))
	for i, p := range pages {
		svgs[i] = string(p)
	}
	s.Log.Debug("preview", "pages", len(pages), "ms", time.Since(start).Milliseconds())
	resp := map[string]any{"pages": svgs, "warnings": nonNilStrings(l.Warnings), "filename": FileName(l)}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	var out io.Writer = w
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Vary", "Accept-Encoding")
		gz, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
		defer gz.Close()
		out = gz
	}
	json.NewEncoder(out).Encode(resp)
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9ÄÖÜäöüß._-]+`)

// FileName bildet einen Dateinamen aus Datum und Betreff.
func FileName(l letter.Letter) string {
	date := l.Date
	if t, err := time.Parse("02.01.2006", l.Date); err == nil {
		date = t.Format("2006-01-02")
	}
	title := l.Subject
	if strings.TrimSpace(title) == "" && l.Kind == letter.KindSheet && len(l.Recipient.Lines) > 0 {
		title = "Adressblatt " + l.Recipient.Lines[0]
	}
	name := unsafeName.ReplaceAllString(date+"_"+title, "-")
	name = strings.Trim(name, "-")
	if r := []rune(name); len(r) > 80 {
		name = string(r[:80])
	}
	// Nur ASCII im einfachen filename-Parameter
	ascii := strings.NewReplacer("Ä", "Ae", "Ö", "Oe", "Ü", "Ue", "ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss").Replace(name)
	return ascii + ".pdf"
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
