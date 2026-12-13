package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"briefwerk/internal/contact"
	"briefwerk/internal/letter"
	"briefwerk/internal/store"
)

// contactView ergänzt einen Kontakt um die berechnete Anschrift und Anrede.
type contactView struct {
	contact.Contact
	DisplayName      string   `json:"display_name"`
	AddressLines     []string `json:"address_lines"`
	LetterSalutation string   `json:"letter_salutation"`
	// Placeholders: Werte für {{empfaenger.…}}
	Placeholders map[string]string `json:"placeholders"`
}

func view(c contact.Contact) contactView {
	return contactView{c, c.DisplayName(), c.AddressLines(), c.LetterSalutation(), c.Placeholders()}
}

func views(cs []contact.Contact) []contactView {
	out := make([]contactView, len(cs))
	for i, c := range cs {
		out[i] = view(c)
	}
	return out
}

func (s *Server) routesContacts(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/contacts", s.listContacts)
	mux.HandleFunc("POST /api/contacts", s.createContact)
	mux.HandleFunc("POST /api/contacts/preview", s.previewContact)
	mux.HandleFunc("POST /api/contacts/duplicates", s.duplicateContacts)
	mux.HandleFunc("GET /api/contacts/tags", s.contactTags)
	mux.HandleFunc("GET /api/contacts/export", s.exportContacts)
	mux.HandleFunc("POST /api/contacts/import", s.importContacts)
	mux.HandleFunc("GET /api/contacts/{id}", s.getContact)
	mux.HandleFunc("PUT /api/contacts/{id}", s.updateContact)
	mux.HandleFunc("DELETE /api/contacts/{id}", s.deleteContact)
	mux.HandleFunc("POST /api/contacts/{id}/used", s.contactUsed)
}

func (s *Server) listContacts(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	cs, err := s.Store.Contacts(r.Context(), store.ContactQuery{
		Search: r.URL.Query().Get("q"), Tag: r.URL.Query().Get("tag"), Limit: limit,
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, views(cs))
}

func (s *Server) getContact(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	c, err := s.Store.Contact(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view(c))
}

func (s *Server) createContact(w http.ResponseWriter, r *http.Request) {
	var c contact.Contact
	if !readJSON(w, r, &c) {
		return
	}
	c.ID = 0
	if err := s.Store.SaveContact(r.Context(), &c); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, view(c))
}

func (s *Server) updateContact(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var c contact.Contact
	if !readJSON(w, r, &c) {
		return
	}
	c.ID = id
	if err := s.Store.SaveContact(r.Context(), &c); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view(c))
}

func (s *Server) deleteContact(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.Store.DeleteContact(r.Context(), id); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) contactUsed(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.Store.MarkContactUsed(r.Context(), id); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// previewContact berechnet Anschrift und Anrede für einen (noch) nicht
// gespeicherten Kontakt, z. B. bei der Eingabe eines neuen Empfängers.
func (s *Server) previewContact(w http.ResponseWriter, r *http.Request) {
	var c contact.Contact
	if !readJSON(w, r, &c) {
		return
	}
	c.Normalize()
	v := view(c)
	resp := map[string]any{"contact": v, "valid": true}
	if err := c.Validate(); err != nil {
		resp["valid"] = false
		resp["error"] = err.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) duplicateContacts(w http.ResponseWriter, r *http.Request) {
	var c contact.Contact
	if !readJSON(w, r, &c) {
		return
	}
	dups, err := s.Store.Duplicates(r.Context(), c)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, views(dups))
}

func (s *Server) contactTags(w http.ResponseWriter, r *http.Request) {
	tags, err := s.Store.Tags(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, tags)
}

func (s *Server) exportContacts(w http.ResponseWriter, r *http.Request) {
	cs, err := s.Store.Contacts(r.Context(), store.ContactQuery{Tag: r.URL.Query().Get("tag")})
	if err != nil {
		s.fail(w, err)
		return
	}
	stamp := time.Now().In(s.Location).Format("2006-01-02")
	switch r.URL.Query().Get("format") {
	case "csv":
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="briefwerk-adressbuch-`+stamp+`.csv"`)
		contact.WriteCSV(w, cs)
	default:
		w.Header().Set("Content-Type", "text/vcard; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="briefwerk-adressbuch-`+stamp+`.vcf"`)
		contact.WriteVCards(w, cs)
	}
}

// importContacts nimmt eine vCard- oder CSV-Datei (multipart, Feld "file").
func (s *Server) importContacts(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("Datei fehlt: %w", err))
		return
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var cs []contact.Contact
	name := strings.ToLower(hdr.Filename)
	if strings.HasSuffix(name, ".vcf") || bytes.Contains(data[:min(len(data), 200)], []byte("BEGIN:VCARD")) {
		cs, err = contact.ReadVCards(bytes.NewReader(data))
	} else {
		cs, err = contact.ReadCSV(bytes.NewReader(data))
	}
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	res, err := s.Store.ImportContacts(r.Context(), cs)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.Log.Info("Adressbuch-Import", "datei", hdr.Filename, "neu", res.Imported, "dubletten", res.Duplicates, "ungültig", len(res.Invalid))
	writeJSON(w, http.StatusOK, res)
}

// --- Absender --------------------------------------------------------------

func (s *Server) routesSenders(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/senders", s.listSenders)
	mux.HandleFunc("POST /api/senders", s.saveSender)
	mux.HandleFunc("GET /api/senders/{id}", s.getSender)
	mux.HandleFunc("PUT /api/senders/{id}", s.saveSender)
	mux.HandleFunc("DELETE /api/senders/{id}", s.deleteSender)
	mux.HandleFunc("POST /api/senders/{id}/default", s.defaultSender)
	mux.HandleFunc("POST /api/images", s.uploadImage)
	mux.HandleFunc("GET /api/images/{id}", s.getImage)
}

func (s *Server) listSenders(w http.ResponseWriter, r *http.Request) {
	ps, err := s.Store.Senders(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ps)
}

func (s *Server) getSender(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	p, err := s.Store.Sender(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) saveSender(w http.ResponseWriter, r *http.Request) {
	var p store.SenderProfile
	if !readJSON(w, r, &p) {
		return
	}
	p.ID = 0
	status := http.StatusCreated
	if r.PathValue("id") != "" {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		p.ID, status = id, http.StatusOK
	}
	if err := s.Store.SaveSender(r.Context(), &p); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, status, p)
}

func (s *Server) deleteSender(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.Store.DeleteSender(r.Context(), id); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) defaultSender(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.Store.SetDefaultSender(r.Context(), id); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) uploadImage(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, store.MaxImageBytes+64<<10)
	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("Bild fehlt oder ist zu groß: %w", err))
		return
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	id, err := s.Store.SaveImage(r.Context(), data)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (s *Server) getImage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	mime, data, err := s.Store.Image(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "private, max-age=86400, immutable")
	if mime == "image/svg+xml" {
		// SVGs nie als aktives Dokument ausführen
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	}
	w.Write(data)
}

// resolveImages lädt Logo und Unterschrift aus der Datenbank in das
// Render-Verzeichnis und setzt die Pfade für Typst.
func (s *Server) resolveImages(r *http.Request, l *letter.Letter) error {
	l.Sender.Logo, l.Signature.Image = "", ""
	l.Files = map[string][]byte{}
	load := func(id *int64, name string) (string, error) {
		if id == nil {
			return "", nil
		}
		mime, data, err := s.Store.Image(r.Context(), *id)
		if err != nil {
			return "", fmt.Errorf("Bild %d: %w", *id, err)
		}
		file := "assets/" + name + store.ImageExt(mime)
		l.Files[file] = data
		return "/" + file, nil
	}
	var err1, err2 error
	l.Sender.Logo, err1 = load(l.Sender.LogoImage, "logo")
	l.Signature.Image, err2 = load(l.Signature.ImageID, "signature")
	return errors.Join(err1, err2)
}

// --- Hilfsfunktionen -------------------------------------------------------

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, errors.New("ungültige ID"))
		return 0, false
	}
	return id, true
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	// Unbekannte Felder (z. B. berechnete Felder aus der Anzeige) werden ignoriert.
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("ungültiges JSON: %w", err))
		return false
	}
	return true
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	var ve *store.ValidationError
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, err)
	case errors.As(err, &ve):
		writeError(w, http.StatusUnprocessableEntity, err)
	default:
		s.Log.Error("interner Fehler", "err", err)
		writeError(w, http.StatusInternalServerError, errors.New("interner Fehler"))
	}
}
