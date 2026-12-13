package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"briefwerk/internal/placeholder"
	"briefwerk/internal/store"
)

func (s *Server) routesTemplates(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/templates", s.listTemplates)
	mux.HandleFunc("POST /api/templates", s.saveTemplate)
	mux.HandleFunc("GET /api/templates/fields", s.templateFields)
	mux.HandleFunc("POST /api/templates/order", s.orderTemplates)
	mux.HandleFunc("GET /api/templates/export", s.exportTemplates)
	mux.HandleFunc("POST /api/templates/import", s.importTemplates)
	mux.HandleFunc("GET /api/templates/{id}", s.getTemplate)
	mux.HandleFunc("PUT /api/templates/{id}", s.saveTemplate)
	mux.HandleFunc("DELETE /api/templates/{id}", s.deleteTemplate)
	mux.HandleFunc("GET /api/layouts", s.listLayouts)
}

func (s *Server) listTemplates(w http.ResponseWriter, r *http.Request) {
	ts, err := s.Store.Templates(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ts)
}

func (s *Server) getTemplate(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	t, err := s.Store.Template(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) saveTemplate(w http.ResponseWriter, r *http.Request) {
	var t store.Template
	if !readJSON(w, r, &t) {
		return
	}
	t.ID = 0
	status := http.StatusCreated
	if r.PathValue("id") != "" {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		t.ID, status = id, http.StatusOK
	}
	if err := s.Store.SaveTemplate(r.Context(), &t); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, status, t)
}

func (s *Server) deleteTemplate(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.Store.DeleteTemplate(r.Context(), id); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) orderTemplates(w http.ResponseWriter, r *http.Request) {
	var ids []int64
	if !readJSON(w, r, &ids) {
		return
	}
	if err := s.Store.OrderTemplates(r.Context(), ids); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// templateFields beschreibt die konfigurierbaren Bausteine und die
// eingebauten Platzhalter (für Editor und Hilfe).
func (s *Server) templateFields(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"fields":       store.FieldSpecs,
		"placeholders": builtinPlaceholders,
		"namespaces":   placeholder.Namespaces,
	})
}

type placeholderDoc struct {
	Name  string `json:"name"`
	Label string `json:"label"`
}

var builtinPlaceholders = []placeholderDoc{
	{"heute", "Heutiges Datum"},
	{"datum", "Briefdatum"},
	{"jahr", "Aktuelles Jahr"},
	{"empfaenger.anrede", "Briefanrede, z. B. „Sehr geehrte Frau Dr. Beispiel,“"},
	{"empfaenger.name", "Name (ohne Anrede) bzw. Firma"},
	{"empfaenger.person", "Anrede, Titel und Name, z. B. „Frau Dr. Anna Beispiel“"},
	{"empfaenger.vorname", "Vorname"},
	{"empfaenger.nachname", "Nachname"},
	{"empfaenger.titel", "Titel"},
	{"empfaenger.firma", "Firma / Behörde"},
	{"empfaenger.abteilung", "Abteilung"},
	{"empfaenger.strasse", "Straße"},
	{"empfaenger.plz", "PLZ"},
	{"empfaenger.ort", "Ort"},
	{"empfaenger.land", "Land"},
	{"empfaenger.email", "E-Mail"},
	{"empfaenger.telefon", "Telefon"},
	{"empfaenger.<feld>", "Eigenes Kontaktfeld, z. B. {{empfaenger.kundennummer}}"},
	{"absender.name", "Name im Briefkopf"},
	{"absender.ansprechpartner", "Ansprechpartner"},
	{"absender.telefon", "Telefon"},
	{"absender.email", "E-Mail"},
	{"absender.web", "Website"},
	{"absender.unterzeichner", "Name unter der Unterschrift"},
}

func (s *Server) exportTemplates(w http.ResponseWriter, r *http.Request) {
	exp, err := s.Store.ExportTemplates(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	stamp := time.Now().In(s.Location).Format("2006-01-02")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="briefwerk-vorlagen-`+stamp+`.json"`)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.Encode(exp)
}

// importTemplates nimmt eine exportierte Vorlagen-Datei (JSON im Body oder
// multipart-Feld "file").
func (s *Server) importTemplates(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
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
	ts, err := s.Store.ImportTemplates(r.Context(), data)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ts)
}

func (s *Server) listLayouts(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Renderer.Layouts())
}
