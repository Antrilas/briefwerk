package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"briefwerk/internal/contact"
	"briefwerk/internal/render"
	"briefwerk/internal/store"
)

func (s *Server) routesLetters(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/letters", s.listLetters)
	mux.HandleFunc("POST /api/letters", s.createLetterDraft)
	mux.HandleFunc("GET /api/letters/{id}", s.getLetter)
	mux.HandleFunc("PUT /api/letters/{id}", s.updateLetter)
	mux.HandleFunc("DELETE /api/letters/{id}", s.deleteLetter)
	mux.HandleFunc("POST /api/letters/{id}/pdf", s.letterPDF)
	mux.HandleFunc("POST /api/letters/{id}/sent", s.letterSent)
	mux.HandleFunc("PUT /api/letters/{id}/stamp", s.attachStamp)
	mux.HandleFunc("DELETE /api/letters/{id}/stamp", s.detachStamp)
	mux.HandleFunc("GET /api/archive/{id}/download", s.downloadArchive)
}

// letterSave: Entwurf speichern. Übersicht (Betreff, Anschrift) liefert die
// Oberfläche mit, damit die Liste ohne Rendern auskommt.
type letterSave struct {
	Draft     json.RawMessage `json:"draft"`
	Kind      string          `json:"kind"`
	Subject   string          `json:"subject"`
	Recipient []string        `json:"recipient"`
	ContactID *int64          `json:"contact_id"`
}

func (ls letterSave) apply(l *store.Letter) error {
	switch ls.Kind {
	case "", "sheet", "series":
	default:
		return fmt.Errorf("unbekannte Briefart %q", ls.Kind)
	}
	if len(ls.Draft) == 0 || string(ls.Draft) == "null" || ls.Draft[0] != '{' {
		return errors.New("Entwurf fehlt")
	}
	l.Draft, l.Kind = ls.Draft, ls.Kind
	l.Subject = strings.TrimSpace(ls.Subject)
	l.Recipient = strings.Join(nonEmpty(ls.Recipient...), "\n")
	l.ContactID = ls.ContactID
	if l.ContactID != nil && *l.ContactID <= 0 {
		l.ContactID = nil
	}
	return nil
}

func (s *Server) listLetters(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	contactID, _ := strconv.ParseInt(q.Get("contact"), 10, 64)
	status := q.Get("status")
	switch status {
	case "", "draft", "open", "sent":
	default:
		writeError(w, http.StatusBadRequest, fmt.Errorf("unbekannter Status %q (erlaubt: draft, open, sent)", status))
		return
	}
	list, total, err := s.Store.Letters(r.Context(), store.LetterQuery{
		Search: q.Get("q"), ContactID: contactID, SeriesID: q.Get("series"), Status: status, Limit: limit, Offset: offset,
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"letters": list, "total": total})
}

func (s *Server) createLetterDraft(w http.ResponseWriter, r *http.Request) {
	var req letterSave
	if !readJSON(w, r, &req) {
		return
	}
	var l store.Letter
	if err := req.apply(&l); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	if err := s.Store.AddLetter(r.Context(), &l); err != nil {
		s.fail(w, err)
		return
	}
	s.writeLetter(w, r, http.StatusCreated, l.ID)
}

func (s *Server) writeLetter(w http.ResponseWriter, r *http.Request, status int, id int64) {
	l, err := s.Store.Letter(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, status, l)
}

func (s *Server) getLetter(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if ok {
		s.writeLetter(w, r, http.StatusOK, id)
	}
}

func (s *Server) updateLetter(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var req letterSave
	if !readJSON(w, r, &req) {
		return
	}
	l, err := s.Store.Letter(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := req.apply(&l); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	if l.Stamp != nil && l.Kind == "series" {
		writeError(w, http.StatusConflict, errors.New("ein Brief mit Internetmarke kann kein Serienbrief werden – erst die Marke lösen"))
		return
	}
	if err := s.Store.UpdateLetter(r.Context(), &l); err != nil {
		s.fail(w, err)
		return
	}
	// knappe Antwort: der Editor speichert laufend
	writeJSON(w, http.StatusOK, map[string]any{"id": l.ID, "updated_at": l.UpdatedAt})
}

func (s *Server) deleteLetter(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.Store.DeleteLetter(r.Context(), id); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) letterSent(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var req struct {
		Sent bool `json:"sent"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.Store.SetLetterSent(r.Context(), id, req.Sent); err != nil {
		s.fail(w, err)
		return
	}
	s.writeLetter(w, r, http.StatusOK, id)
}

// pdfRequest: aus dem Entwurf eine neue Fassung erzeugen.
type pdfRequest struct {
	Letter    json.RawMessage `json:"letter"`
	Draft     json.RawMessage `json:"draft"`
	Mode      string          `json:"mode"`      // flat | source | both
	Paperless bool            `json:"paperless"` // danach an Paperless senden
}

// letterPDF erzeugt eine Fassung (PDF bzw. beide) und legt sie unveränderlich
// ab. Heruntergeladen wird getrennt (GET /api/archive/{id}/download). Ist eine
// Marke zugeordnet, wird sie in Originalgröße eingesetzt.
func (s *Server) letterPDF(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var req pdfRequest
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
	rec, err := s.Store.Letter(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	if rec.Kind == "series" {
		writeError(w, http.StatusUnprocessableEntity, errors.New("einen Serienbrief über „Serienbrief erzeugen“ erstellen"))
		return
	}
	l, ok := s.prepareLetter(w, r, req.Letter)
	if !ok {
		return
	}
	l.Postage = nil
	if len(req.Draft) > 0 && string(req.Draft) != "null" {
		l.Draft = req.Draft
	}
	defer debug.FreeOSMemory()
	var stampID *int64
	if rec.Stamp != nil {
		if l.Layout.Name != "" && l.Layout.Name != render.DefaultLayout {
			writeError(w, http.StatusUnprocessableEntity, errors.New("Internetmarken gibt es nur mit dem eingebauten Layout"))
			return
		}
		st, err := s.Store.Stamp(r.Context(), rec.Stamp.ID)
		if err != nil {
			s.fail(w, err)
			return
		}
		if err := usableStamp(st, id); err != nil {
			writeError(w, http.StatusConflict, err)
			return
		}
		if err := applyStamp(&l, &st); err != nil {
			writeError(w, http.StatusBadGateway, err)
			return
		}
		stampID = &st.ID
	}
	base := strings.TrimSuffix(FileName(l), ".pdf")
	files, err := s.renderModes(r, l, modes, base)
	if err != nil {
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
	e := s.archiveEntry(r, l, files, rec.ContactID, typst, templateName)
	e.LetterID, e.StampID, e.SeriesID = &id, stampID, rec.SeriesID
	if err := s.Store.AddArchive(r.Context(), &e); err != nil {
		s.fail(w, err)
		return
	}
	s.Log.Info("Brief erzeugt", "brief", id, "fassung", e.ID, "dateien", len(files))
	if stampID != nil {
		if err := s.Store.LinkStamp(r.Context(), *stampID, e.ID); err != nil {
			s.Log.Error("Marke der Fassung zuordnen", "marke", *stampID, "archiv", e.ID, "err", err)
		}
	}
	// Übersicht aus dem erzeugten Brief übernehmen
	rec.Subject, rec.Recipient = l.Subject, strings.Join(l.Recipient.Lines, "\n")
	rec.Draft = l.Draft
	if err := s.Store.UpdateLetter(r.Context(), &rec); err != nil {
		s.fail(w, err)
		return
	}
	paperless := false
	if req.Paperless {
		if err := s.queuePaperless(r.Context(), e.ID); err != nil {
			s.Log.Warn("Paperless", "err", err)
		} else {
			paperless = true
		}
	}
	out, err := s.Store.Letter(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"archive_id": e.ID, "warnings": nonNil(l.Warnings), "paperless": paperless, "letter": out,
	})
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// usableStamp: darf die Marke (noch) in einen Brief gedruckt werden?
func usableStamp(st store.Stamp, letterID int64) error {
	switch {
	case st.LetterID != nil && *st.LetterID != letterID:
		return fmt.Errorf("die Marke gehört zu Brief Nr. %d", *st.LetterID)
	case st.RefundStatus != "":
		return errors.New("für diese Marke wurde eine Erstattung beantragt")
	case len(st.PNG) == 0:
		return errors.New("von dieser Marke fehlt das Bild; bitte erstatten lassen")
	}
	return nil
}

// downloadArchive liefert eine Fassung zum Herunterladen (ein PDF oder ZIP
// mit beiden) und vermerkt das. Mit Marke gilt die weiche Nachdrucksperre.
func (s *Server) downloadArchive(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	e, err := s.Store.ArchiveEntry(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	files := make([]store.ArchiveFile, 0, len(e.Files))
	for _, f := range e.Files {
		full, err := s.Store.ArchiveFileData(r.Context(), id, f.ID)
		if err != nil {
			s.fail(w, err)
			return
		}
		files = append(files, full)
	}
	ok, _, reprint := s.stampPrintCheck(w, r, e)
	if !ok {
		return
	}
	if err := s.Store.AddDownload(r.Context(), id, reprint); err != nil {
		s.fail(w, err)
		return
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	if len(files) == 1 {
		h.Set("Content-Type", "application/pdf")
		h.Set("Content-Disposition", `attachment; filename="`+files[0].Filename+`"`)
		h.Set("X-Briefwerk-SHA256", files[0].SHA256)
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
	name := strings.TrimSuffix(strings.TrimSuffix(files[0].Filename, ".pdf"), modeSuffix[render.Mode(files[0].Mode)])
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", `attachment; filename="`+name+`.zip"`)
	w.Write(buf.Bytes())
}

// attachStamp ordnet einem Brief eine gekaufte, freie Marke zu. Der Brief
// übernimmt den Empfänger der Marke.
func (s *Server) attachStamp(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var req struct {
		StampID int64 `json:"stamp_id"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	l, err := s.Store.Letter(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	if l.Kind == "series" {
		writeError(w, http.StatusUnprocessableEntity, errors.New("Serienbriefe können keine Internetmarke bekommen"))
		return
	}
	if l.Stamp != nil && l.Stamp.ID != req.StampID {
		writeError(w, http.StatusConflict, errors.New("dieser Brief hat schon eine Marke – erst lösen"))
		return
	}
	st, err := s.Store.Stamp(r.Context(), req.StampID)
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := usableStamp(st, id); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	if len(st.Prints) > 0 && (st.LetterID == nil || *st.LetterID != id) {
		writeError(w, http.StatusConflict, errors.New("diese Marke wurde schon auf einem Brief ausgegeben"))
		return
	}
	if err := s.Store.AttachStamp(r.Context(), st.ID, &id); err != nil {
		s.fail(w, err)
		return
	}
	if err := s.recipientFromStamp(r, &l, st); err != nil {
		s.fail(w, err)
		return
	}
	s.writeLetter(w, r, http.StatusOK, id)
}

func (s *Server) detachStamp(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	l, err := s.Store.Letter(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	if l.Stamp != nil {
		if err := s.Store.AttachStamp(r.Context(), l.Stamp.ID, nil); err != nil {
			s.fail(w, err)
			return
		}
	}
	s.writeLetter(w, r, http.StatusOK, id)
}

// stampContact: Empfänger der Marke als Kontakt. Alte Marken (vor der
// Zuordnung zu Briefen) haben nur die Felder der Post.
func stampContact(st store.Stamp) contact.Contact {
	var c contact.Contact
	if len(st.Contact) > 0 && string(st.Contact) != "null" && json.Unmarshal(st.Contact, &c) == nil {
		return c
	}
	a := st.Receiver
	c = contact.Contact{LastName: a.Name, Company: a.AdditionalName, Street: a.Street, AddressExtra: a.Extra,
		Postcode: a.Postcode, City: a.City}
	if a.Country != "" && a.Country != "DEU" {
		c.Country = a.Country
	}
	return c
}

// recipientFromStamp setzt den Empfänger eines Briefes auf den der Marke
// (Übersicht und Entwurf).
func (s *Server) recipientFromStamp(r *http.Request, l *store.Letter, st store.Stamp) error {
	c := stampContact(st)
	if c.ID > 0 {
		if fresh, err := s.Store.Contact(r.Context(), c.ID); err == nil {
			c = fresh // aktuelle Fassung aus dem Adressbuch für die Anzeige
		}
	}
	c.Normalize()
	v := view(c)
	draft := map[string]any{}
	if len(l.Draft) > 0 {
		if err := json.Unmarshal(l.Draft, &draft); err != nil {
			draft = map[string]any{}
		}
	}
	draft["recipient"] = map[string]any{"contact": v, "fromBook": c.ID > 0}
	draft["series"] = false
	raw, err := json.Marshal(draft)
	if err != nil {
		return err
	}
	l.Draft = raw
	l.Recipient = strings.Join(v.AddressLines, "\n")
	l.ContactID = nil
	if c.ID > 0 {
		l.ContactID = &c.ID
	}
	return s.Store.UpdateLetter(r.Context(), l)
}
