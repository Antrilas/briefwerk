package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"briefwerk/internal/letter"
	"briefwerk/internal/paperless"
	"briefwerk/internal/store"
)

// paperlessJob ist eine Übergabe in der Warteschlange.
type paperlessJob struct{ archiveID, uploadID int64 }

// paperlessQueue: Übergaben laufen nacheinander im Hintergrund, damit das
// Erzeugen eines Briefs nie auf Paperless wartet oder an ihm scheitert.
const paperlessQueue = 2000

var errPaperlessOff = errors.New("die Paperless-Anbindung ist nicht eingeschaltet (BRIEFWERK_PAPERLESS)")

func (s *Server) routesPaperless(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/archive/{id}/paperless", s.sendToPaperless)
	if s.Paperless != nil {
		s.pq = make(chan paperlessJob, paperlessQueue)
		go s.paperlessWorker()
	}
}

// queuePaperless vermerkt die Übergabe und stellt sie in die Warteschlange.
func (s *Server) queuePaperless(ctx context.Context, archiveID int64) error {
	if s.Paperless == nil {
		return errPaperlessOff
	}
	id, err := s.Store.StartPaperless(ctx, archiveID)
	if err != nil {
		return err
	}
	select {
	case s.pq <- paperlessJob{archiveID, id}:
		return nil
	default:
		err := errors.New("Warteschlange für Paperless ist voll – bitte später erneut senden")
		s.Store.FinishPaperless(ctx, id, "", err)
		return err
	}
}

func (s *Server) paperlessWorker() {
	for job := range s.pq {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		task, err := s.uploadToPaperless(ctx, job.archiveID)
		if ferr := s.Store.FinishPaperless(ctx, job.uploadID, task, err); ferr != nil {
			s.Log.Error("Paperless-Status speichern", "err", ferr)
		}
		if err != nil {
			s.Log.Warn("Übergabe an Paperless fehlgeschlagen", "archiv", job.archiveID, "err", err)
		} else {
			s.Log.Info("An Paperless übergeben", "archiv", job.archiveID, "task", task)
		}
		cancel()
	}
}

// uploadToPaperless schickt das PDF eines Archiveintrags. Bevorzugt wird die
// Fassung mit Quelldaten: Sie lässt sich aus Paperless heraus wieder in
// Briefwerk öffnen.
func (s *Server) uploadToPaperless(ctx context.Context, archiveID int64) (string, error) {
	e, err := s.Store.ArchiveEntry(ctx, archiveID)
	if err != nil {
		return "", err
	}
	if len(e.Files) == 0 {
		return "", errors.New("Archiveintrag hat keine Datei")
	}
	pick := e.Files[0]
	for _, f := range e.Files {
		if f.Mode == "source" {
			pick = f
		}
	}
	f, err := s.Store.ArchiveFileData(ctx, archiveID, pick.ID)
	if err != nil {
		return "", err
	}
	return s.Paperless.Upload(ctx, paperless.Document{
		Filename: f.Filename,
		Data:     f.Data,
		Title:    paperlessTitle(e),
		Created:  paperless.CreatedDate(e.LetterDate),
	})
}

// paperlessTitle: Betreff, bei Briefen ohne Betreff der Empfänger.
func paperlessTitle(e store.ArchiveEntry) string {
	if t := strings.TrimSpace(e.Subject); t != "" {
		return t
	}
	what := "Brief an "
	if e.Kind == letter.KindSheet {
		what = "Adressblatt an "
	}
	return what + strings.Split(e.Recipient, "\n")[0]
}

// sendToPaperless: Archiveintrag (erneut) an Paperless senden.
func (s *Server) sendToPaperless(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if s.Paperless == nil {
		writeError(w, http.StatusConflict, errPaperlessOff)
		return
	}
	if _, err := s.Store.ArchiveEntry(r.Context(), id); err != nil {
		s.fail(w, err)
		return
	}
	if err := s.queuePaperless(r.Context(), id); err != nil {
		writeError(w, http.StatusServiceUnavailable, err)
		return
	}
	e, err := s.Store.ArchiveEntry(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, e.Paperless)
}

// paperlessInfo für /api/version und /api/system (ohne Token).
func (s *Server) paperlessInfo() map[string]any {
	if s.Paperless == nil {
		return map[string]any{"enabled": false}
	}
	return map[string]any{
		"enabled":       true,
		"url":           s.Paperless.BaseURL,
		"tags":          s.Paperless.Tags,
		"document_type": s.Paperless.DocumentType,
	}
}
