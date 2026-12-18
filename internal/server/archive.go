package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"briefwerk/internal/letter"
	"briefwerk/internal/render"
	"briefwerk/internal/store"
)

func (s *Server) routesArchive(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/archive", s.listArchive)
	mux.HandleFunc("GET /api/archive/{id}", s.getArchive)
	mux.HandleFunc("DELETE /api/archive/{id}", s.deleteArchive)
	mux.HandleFunc("GET /api/archive/{id}/files/{fid}", s.archiveFile)
	mux.HandleFunc("POST /api/source", s.extractSource)
	mux.HandleFunc("POST /api/series", s.createSeries)
}

// Datei-Zusätze im Modus "beide"
var modeSuffix = map[render.Mode]string{render.ModeFlat: "-versand", render.ModeSource: "-archiv"}

func parseModes(mode string) ([]render.Mode, error) {
	switch mode {
	case "", "flat":
		return []render.Mode{render.ModeFlat}, nil
	case "source":
		return []render.Mode{render.ModeSource}, nil
	case "both":
		return []render.Mode{render.ModeFlat, render.ModeSource}, nil
	}
	return nil, fmt.Errorf("unbekannter Ausgabe-Modus %q (erlaubt: flat, source, both)", mode)
}

// renderModes erzeugt die PDFs eines Briefes; bei mehreren Modi bekommen die
// Dateinamen die Zusätze -versand und -archiv.
func (s *Server) renderModes(r *http.Request, l letter.Letter, modes []render.Mode, base string) ([]store.ArchiveFile, error) {
	var files []store.ArchiveFile
	for _, m := range modes {
		pdf, err := s.Renderer.Render(r.Context(), l, m)
		if err != nil {
			return nil, err
		}
		name := base + ".pdf"
		if len(modes) > 1 {
			name = base + modeSuffix[m] + ".pdf"
		}
		files = append(files, store.NewArchiveFile(string(m), m.PDFA(), name, pdf))
	}
	return files, nil
}

func (s *Server) archiveEntry(r *http.Request, l letter.Letter, files []store.ArchiveFile, contactID *int64, typst, templateName string) store.ArchiveEntry {
	snapshot, _ := json.Marshal(l)
	return store.ArchiveEntry{
		Kind:             l.Kind,
		LetterDate:       l.Date,
		Subject:          l.Subject,
		Recipient:        strings.Join(l.Recipient.Lines, "\n"),
		ContactID:        contactID,
		TemplateID:       l.TemplateID,
		TemplateName:     templateName,
		SenderName:       l.Sender.Name,
		TypstVersion:     typst,
		AppVersion:       s.Version,
		LogoImageID:      l.Sender.LogoImage,
		SignatureImageID: l.Signature.ImageID,
		Letter:           snapshot,
		Draft:            l.Draft,
		Files:            files,
	}
}

// prepareLetter liest, normalisiert und prüft Briefdaten.
func (s *Server) prepareLetter(w http.ResponseWriter, r *http.Request, raw []byte) (letter.Letter, bool) {
	l, err := letter.Parse(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return l, false
	}
	l.Normalize(time.Now().In(s.Location))
	if l.Postage != nil {
		// Bild und Maße setzt nur der Server beim Kauf
		l.Postage = &letter.Postage{Placeholder: true}
	}
	if err := l.Validate(); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return l, false
	}
	if err := s.resolveImages(r, &l); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return l, false
	}
	return l, true
}

func (s *Server) renderFailed(w http.ResponseWriter, err error) {
	var te *render.Error
	if errors.As(err, &te) {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	s.Log.Error("render", "err", err)
	writeError(w, http.StatusInternalServerError, err)
}

func (s *Server) listArchive(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	contactID, _ := strconv.ParseInt(q.Get("contact"), 10, 64)
	entries, total, err := s.Store.Archive(r.Context(), store.ArchiveQuery{
		Search: q.Get("q"), ContactID: contactID, SeriesID: q.Get("series"), Limit: limit, Offset: offset,
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries, "total": total})
}

func (s *Server) getArchive(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	e, err := s.Store.ArchiveEntry(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (s *Server) deleteArchive(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.Store.DeleteArchive(r.Context(), id); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) archiveFile(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	fid, err := strconv.ParseInt(r.PathValue("fid"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, errors.New("ungültige Datei-ID"))
		return
	}
	f, err := s.Store.ArchiveFileData(r.Context(), id, fid)
	if err != nil {
		s.fail(w, err)
		return
	}
	e, err := s.Store.ArchiveEntry(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	ok, stamped, reprint := s.stampPrintCheck(w, r, e)
	if !ok {
		return
	}
	disposition := "inline"
	if r.URL.Query().Get("download") == "1" {
		disposition = "attachment"
		if err := s.Store.AddDownload(r.Context(), id, reprint); err != nil {
			s.fail(w, err)
			return
		}
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", disposition+`; filename="`+f.Filename+`"`)
	w.Header().Set("X-Briefwerk-SHA256", f.SHA256)
	if stamped {
		// jede Ausgabe zählt als Druck: nicht im Browser zwischenspeichern
		w.Header().Set("Cache-Control", "no-store")
	} else {
		w.Header().Set("Cache-Control", "private, max-age=86400, immutable")
	}
	w.Write(f.Data)
}

// extractSource liest die Quelldaten aus einem hochgeladenen PDF
// (multipart-Feld "file" oder das PDF direkt im Body).
func (s *Server) extractSource(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 20<<20)
	var data []byte
	var err error
	if file, _, ferr := r.FormFile("file"); ferr == nil {
		defer file.Close()
		data, err = io.ReadAll(file)
	} else if errors.Is(ferr, http.ErrNotMultipart) {
		data, err = io.ReadAll(r.Body)
	} else {
		err = ferr
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	src, err := render.ExtractSource(data)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	if _, err := src.ParseLetter(); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, src)
}
