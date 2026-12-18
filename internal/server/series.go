package server

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"briefwerk/internal/letter"
	"briefwerk/internal/store"
)

// MaxSeries begrenzt die Empfänger eines Serienbriefs.
const MaxSeries = 500

// seriesRecipient: Anschrift und Platzhalterwerte eines Empfängers.
type seriesRecipient struct {
	ContactID *int64            `json:"contact_id"`
	Lines     []string          `json:"lines"`
	Vars      map[string]string `json:"vars"`
}

type seriesRequest struct {
	Letter     json.RawMessage   `json:"letter"` // gemeinsamer Brief ohne Empfänger
	Draft      json.RawMessage   `json:"draft"`
	Mode       string            `json:"mode"`   // flat | source | both: Dateien je Empfänger (archiviert)
	Output     string            `json:"output"` // print | files | both
	Duplex     bool              `json:"duplex"` // Druck-PDF: jeder Brief beginnt auf einem neuen Blatt
	Recipients []seriesRecipient `json:"recipients"`
	Paperless  bool              `json:"paperless"` // jeden Brief an Paperless senden
	// LetterID: Entwurf des Serienbriefs; wird nach dem Erzeugen entfernt,
	// denn jeder Empfänger bekommt einen eigenen Brief.
	LetterID *int64 `json:"letter_id"`
}

// recipientDraft: Entwurf für den Brief eines Empfängers (Einzelbrief).
func (s *Server) recipientDraft(r *http.Request, draft json.RawMessage, contactID *int64) json.RawMessage {
	m := map[string]any{}
	if len(draft) == 0 || json.Unmarshal(draft, &m) != nil {
		return nil
	}
	m["series"] = false
	m["seriesContacts"] = []any{}
	delete(m, "recipient")
	if contactID != nil {
		if c, err := s.Store.Contact(r.Context(), *contactID); err == nil {
			m["recipient"] = map[string]any{"contact": view(c), "fromBook": true}
		}
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	return raw
}

// seriesLetter baut den Brief für einen Empfänger: gemeinsamer Brief,
// Anschrift des Empfängers, Platzhalter empfaenger.* nur von ihm.
func seriesLetter(raw json.RawMessage, rc seriesRecipient) (letter.Letter, error) {
	l, err := letter.Parse(raw)
	if err != nil {
		return l, err
	}
	l.Recipient.Lines = rc.Lines
	vars := map[string]string{}
	for k, v := range l.Vars {
		if !strings.HasPrefix(k, "empfaenger.") {
			vars[k] = v
		}
	}
	for k, v := range rc.Vars {
		if strings.HasPrefix(k, "empfaenger.") {
			vars[k] = v
		}
	}
	l.Vars = vars
	return l, nil
}

func recipientName(rc seriesRecipient, i int) string {
	if len(rc.Lines) > 0 {
		return rc.Lines[0]
	}
	return "Empfänger " + strconv.Itoa(i+1)
}

// createSeries erzeugt einen Serienbrief: je Empfänger ein archivierter Brief
// (gemeinsame Serien-ID), dazu wahlweise ein Druck-PDF mit allen Briefen.
func (s *Server) createSeries(w http.ResponseWriter, r *http.Request) {
	var req seriesRequest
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
	if req.Output == "" {
		req.Output = "print"
	}
	if req.Output != "print" && req.Output != "files" && req.Output != "both" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("unbekannte Ausgabe %q (erlaubt: print, files, both)", req.Output))
		return
	}
	if len(req.Recipients) == 0 {
		writeError(w, http.StatusUnprocessableEntity, errors.New("keine Empfänger ausgewählt"))
		return
	}
	if len(req.Recipients) > MaxSeries {
		writeError(w, http.StatusUnprocessableEntity, fmt.Errorf("höchstens %d Empfänger je Serienbrief", MaxSeries))
		return
	}

	// Erst alle Briefe prüfen, dann rendern: Fehler kommen, bevor etwas archiviert ist.
	now := time.Now().In(s.Location)
	letters := make([]letter.Letter, len(req.Recipients))
	var warnings []string
	for i, rc := range req.Recipients {
		l, err := seriesLetter(req.Letter, rc)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		l.Normalize(now)
		if err := l.Validate(); err != nil {
			writeError(w, http.StatusUnprocessableEntity, fmt.Errorf("%s: %w", recipientName(rc, i), err))
			return
		}
		if err := s.resolveImages(r, &l); err != nil {
			writeError(w, http.StatusUnprocessableEntity, err)
			return
		}
		for _, warn := range l.Warnings {
			warnings = append(warnings, recipientName(rc, i)+": "+warn)
		}
		if len(req.Draft) > 0 && string(req.Draft) != "null" {
			l.Draft = req.Draft
		}
		letters[i] = l
	}

	defer debug.FreeOSMemory()
	seriesID := newSeriesID()
	typst, _ := s.Renderer.TypstVersion(r.Context())
	templateName := ""
	if id := letters[0].TemplateID; id != nil {
		if t, err := s.Store.Template(r.Context(), *id); err == nil {
			templateName = t.Name
		}
	}
	base := strings.TrimSuffix(FileName(letters[0]), ".pdf")
	var all []store.ArchiveFile
	var archived []int64
	var printPDFs [][]byte
	for i, l := range letters {
		name := fmt.Sprintf("%s_%03d-%s", base, i+1, safeName(recipientName(req.Recipients[i], i), 40))
		files, err := s.renderModes(r, l, modes, name)
		if err != nil {
			s.renderFailed(w, fmt.Errorf("%s: %w", recipientName(req.Recipients[i], i), err))
			return
		}
		printPDFs = append(printPDFs, files[0].Data)
		rc := req.Recipients[i]
		rec := store.Letter{Kind: l.Kind, SeriesID: &seriesID, Subject: l.Subject,
			Recipient: strings.Join(l.Recipient.Lines, "\n"), ContactID: rc.ContactID,
			Draft: s.recipientDraft(r, req.Draft, rc.ContactID)}
		if err := s.Store.AddLetter(r.Context(), &rec); err != nil {
			s.fail(w, err)
			return
		}
		e := s.archiveEntry(r, l, files, rc.ContactID, typst, templateName)
		e.SeriesID, e.LetterID = &seriesID, &rec.ID
		if rec.Draft != nil {
			e.Draft = rec.Draft
		}
		if err := s.Store.AddArchive(r.Context(), &e); err != nil {
			s.fail(w, err)
			return
		}
		// heruntergeladen wird gleich (Druck-PDF bzw. ZIP)
		if err := s.Store.AddDownload(r.Context(), e.ID, false); err != nil {
			s.fail(w, err)
			return
		}
		all = append(all, files...)
		archived = append(archived, e.ID)
	}
	s.Log.Info("Serienbrief archiviert", "serie", seriesID, "briefe", len(letters))
	if req.LetterID != nil {
		if d, err := s.Store.Letter(r.Context(), *req.LetterID); err == nil && d.Kind == "series" && d.Versions == 0 {
			if err := s.Store.DeleteLetter(r.Context(), d.ID); err != nil {
				s.Log.Warn("Serienbrief-Entwurf löschen", "brief", d.ID, "err", err)
			}
		}
	}

	h := w.Header()
	if req.Paperless {
		queued := 0
		for _, id := range archived {
			if err := s.queuePaperless(r.Context(), id); err != nil {
				s.Log.Warn("Paperless", "err", err)
				continue
			}
			queued++
		}
		h.Set("X-Briefwerk-Paperless", strconv.Itoa(queued))
	}
	h.Set("X-Briefwerk-Series-Id", seriesID)
	h.Set("X-Briefwerk-Count", strconv.Itoa(len(letters)))
	if len(warnings) > 0 {
		warn, _ := json.Marshal(warnings)
		h.Set("X-Briefwerk-Warnings", url.PathEscape(string(warn)))
	}
	h.Set("Cache-Control", "no-store")

	var printPDF []byte
	if req.Output != "files" {
		if printPDF, err = s.Renderer.Merge(r.Context(), printPDFs, req.Duplex); err != nil {
			s.renderFailed(w, err)
			return
		}
	}
	printName := base + "_Serienbrief-drucken.pdf"
	if req.Output == "print" {
		h.Set("Content-Type", "application/pdf")
		h.Set("Content-Disposition", `attachment; filename="`+printName+`"`)
		w.Write(printPDF)
		return
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name string, data []byte) error {
		fw, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store, Modified: time.Now()})
		if err == nil {
			_, err = fw.Write(data)
		}
		return err
	}
	if printPDF != nil {
		if err := add(printName, printPDF); err != nil {
			s.fail(w, err)
			return
		}
	}
	for _, f := range all {
		if err := add(f.Filename, f.Data); err != nil {
			s.fail(w, err)
			return
		}
	}
	if err := zw.Close(); err != nil {
		s.fail(w, err)
		return
	}
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", `attachment; filename="`+base+`_Serienbrief.zip"`)
	w.Write(buf.Bytes())
}

func newSeriesID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// safeName macht aus einem Namen einen kurzen ASCII-Dateinamensteil.
func safeName(s string, max int) string {
	s = strings.NewReplacer("Ä", "Ae", "Ö", "Oe", "Ü", "Ue", "ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss").Replace(s)
	s = strings.Trim(unsafeName.ReplaceAllString(s, "-"), "-")
	if len(s) > max {
		s = strings.TrimRight(s[:max], "-")
	}
	return s
}
