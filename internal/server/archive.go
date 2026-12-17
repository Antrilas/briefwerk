package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"briefwerk/internal/letter"
	"briefwerk/internal/render"
	"briefwerk/internal/store"
)

func (s *Server) routesArchive(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/letters", s.createLetter)
	mux.HandleFunc("GET /api/archive", s.listArchive)
	mux.HandleFunc("GET /api/archive/{id}", s.getArchive)
	mux.HandleFunc("DELETE /api/archive/{id}", s.deleteArchive)
	mux.HandleFunc("GET /api/archive/{id}/files/{fid}", s.archiveFile)
	mux.HandleFunc("POST /api/source", s.extractSource)
	mux.HandleFunc("POST /api/series", s.createSeries)
}

// letterRequest: Brief erzeugen und archivieren.
type letterRequest struct {
	Letter    json.RawMessage `json:"letter"`
	Draft     json.RawMessage `json:"draft"`
	Mode      string          `json:"mode"` // flat | source | both
	ContactID *int64          `json:"contact_id"`
	SeriesID  *string         `json:"series_id"`
	Paperless bool            `json:"paperless"` // nach dem Archivieren an Paperless senden
	// Postage: mit Internetmarke frankieren (kauft eine Marke)
	Postage *postageOrder `json:"postage"`
}

// Datei-Zusätze im Modus "beide"
var modeSuffix = map[render.Mode]string{render.ModeFlat: "-versand", render.ModeSource: "-archiv"}

// createLetter erzeugt das PDF (bzw. beide), legt einen Archiveintrag an und
// liefert die Datei(en) zum Herunterladen; bei "both" als ZIP.
func (s *Server) createLetter(w http.ResponseWriter, r *http.Request) {
	var req letterRequest
	if !readJSON(w, r, &req) {
		return
	}
	if req.Paperless && s.Paperless == nil {
		writeError(w, http.StatusConflict, errPaperlessOff)
		return
	}
	modes, err := parseModes(req.Mode)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	l, ok := s.prepareLetter(w, r, req.Letter)
	if !ok {
		return
	}
	if len(req.Draft) > 0 && string(req.Draft) != "null" {
		l.Draft = req.Draft
	}

	defer debug.FreeOSMemory()
	var stamp *store.Stamp
	if req.Postage != nil {
		if l.Layout.Name != "" && l.Layout.Name != render.DefaultLayout {
			writeError(w, http.StatusUnprocessableEntity, errors.New("Internetmarken gibt es nur mit dem eingebauten Layout"))
			return
		}
		// Probelauf mit Platzhalter: Fehler im Brief zeigen sich vor dem Kauf
		l.Postage = &letter.Postage{Placeholder: true}
		if _, err := s.Renderer.Render(r.Context(), l, render.ModeFlat); err != nil {
			s.renderFailed(w, err)
			return
		}
		st, err := s.obtainStamp(r.Context(), req.Postage)
		if err != nil {
			var pe *postageError
			if errors.As(err, &pe) {
				writeError(w, pe.status, pe.err)
			} else {
				s.Log.Error("Porto", "err", err)
				writeError(w, http.StatusInternalServerError, err)
			}
			return
		}
		if err := applyStamp(&l, st); err != nil {
			writeError(w, http.StatusBadGateway, err)
			return
		}
		stamp = st
		w.Header().Set("X-Briefwerk-Stamp-Id", strconv.FormatInt(st.ID, 10))
	}
	base := strings.TrimSuffix(FileName(l), ".pdf")
	files, err := s.renderModes(r, l, modes, base)
	if err != nil {
		if stamp != nil {
			err = fmt.Errorf("%w (die Marke %s ist gekauft und gespeichert; beim nächsten Versuch wird sie verwendet)", err, stamp.VoucherID)
		}
		s.renderFailed(w, err)
		return
	}
	typst, _ := s.Renderer.TypstVersion(r.Context())
	templateName := ""
	if l.TemplateID != nil {
		if t, err := s.Store.Template(r.Context(), *l.TemplateID); err == nil {
			templateName = t.Name
		}
	}
	e := s.archiveEntry(r, l, files, req.ContactID, typst, templateName)
	e.SeriesID = req.SeriesID
	if err := s.Store.AddArchive(r.Context(), &e); err != nil {
		s.fail(w, err)
		return
	}
	s.Log.Info("Brief archiviert", "id", e.ID, "dateien", len(files))
	if stamp != nil {
		if err := errors.Join(s.Store.LinkStamp(r.Context(), stamp.ID, e.ID), s.Store.AddStampPrint(r.Context(), stamp.ID, false)); err != nil {
			s.Log.Error("Marke dem Brief zuordnen", "marke", stamp.ID, "archiv", e.ID, "err", err)
		}
	}

	h := w.Header()
	if req.Paperless {
		if err := s.queuePaperless(r.Context(), e.ID); err != nil {
			s.Log.Warn("Paperless", "err", err)
		} else {
			h.Set("X-Briefwerk-Paperless", "1")
		}
	}
	h.Set("X-Briefwerk-Archive-Id", strconv.FormatInt(e.ID, 10))
	if len(l.Warnings) > 0 {
		warn, _ := json.Marshal(l.Warnings)
		h.Set("X-Briefwerk-Warnings", url.PathEscape(string(warn)))
	}
	h.Set("Cache-Control", "no-store")
	if len(files) == 1 {
		h.Set("Content-Type", "application/pdf")
		h.Set("Content-Disposition", `attachment; filename="`+files[0].Filename+`"`)
		w.Write(files[0].Data)
		return
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		fw, err := zw.CreateHeader(&zip.FileHeader{Name: f.Filename, Method: zip.Store, Modified: time.Now()})
		if err != nil {
			s.fail(w, err)
			return
		}
		fw.Write(f.Data)
	}
	if err := zw.Close(); err != nil {
		s.fail(w, err)
		return
	}
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", `attachment; filename="`+base+`.zip"`)
	w.Write(buf.Bytes())
}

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
	ok, stamped := s.stampPrintCheck(w, r, id)
	if !ok {
		return
	}
	disposition := "inline"
	if r.URL.Query().Get("download") == "1" {
		disposition = "attachment"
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
