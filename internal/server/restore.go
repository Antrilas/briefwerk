package server

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"briefwerk/internal/store"
)

// Ein hochgeladenes Backup liegt bis zur Entscheidung unter uploadFile im
// Backup-Ordner (nicht in der Liste, nicht Teil der Rotation).
const (
	uploadName = "upload"
	uploadFile = ".hochgeladen.db"
	maxUpload  = 1 << 30 // 1 GiB
)

func (s *Server) routesRestore(mux *http.ServeMux) {
	mux.HandleFunc("PUT /api/backups/upload", s.uploadBackup)
	mux.HandleFunc("DELETE /api/backups/upload", s.discardUpload)
	mux.HandleFunc("GET /api/backups/{name}/check", s.checkBackup)
	mux.HandleFunc("POST /api/backups/{name}/restore", s.restoreBackup)
}

// backupPath: Datei zu einem Backup-Namen aus der Liste oder zum Upload.
func (s *Server) backupPath(name string) (string, bool) {
	if s.BackupDir == "" {
		return "", false
	}
	p := filepath.Join(s.BackupDir, uploadFile)
	if name != uploadName {
		if !backupName.MatchString(name) {
			return "", false
		}
		p = filepath.Join(s.BackupDir, name)
	}
	_, err := os.Stat(p)
	return p, err == nil
}

// uploadBackup nimmt die Datei als Rohdaten an. Der Content-Type ist Pflicht:
// fremde Webseiten können ihn nicht ohne Erlaubnis (CORS) senden.
func (s *Server) uploadBackup(w http.ResponseWriter, r *http.Request) {
	if s.BackupDir == "" {
		writeError(w, http.StatusServiceUnavailable, errors.New("kein Backup-Verzeichnis eingerichtet"))
		return
	}
	if r.Header.Get("Content-Type") != "application/vnd.sqlite3" {
		writeError(w, http.StatusUnsupportedMediaType, errors.New("Content-Type application/vnd.sqlite3 erwartet"))
		return
	}
	s.restoreMu.Lock()
	defer s.restoreMu.Unlock()
	// große Dateien über langsame Leitungen
	rc := http.NewResponseController(w)
	rc.SetReadDeadline(time.Now().Add(15 * time.Minute))
	rc.SetWriteDeadline(time.Now().Add(16 * time.Minute))
	if err := os.MkdirAll(s.BackupDir, 0o750); err != nil {
		s.fail(w, err)
		return
	}
	path := filepath.Join(s.BackupDir, uploadFile)
	store.RemoveDB(path)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		s.fail(w, err)
		return
	}
	_, err = io.Copy(f, http.MaxBytesReader(w, r.Body, maxUpload))
	if err := errors.Join(err, f.Close()); err != nil {
		store.RemoveDB(path)
		writeError(w, http.StatusBadRequest, fmt.Errorf("Hochladen abgebrochen: %w", err))
		return
	}
	if !s.writeCheck(w, r, uploadName, path) {
		store.RemoveDB(path)
	}
}

func (s *Server) discardUpload(w http.ResponseWriter, r *http.Request) {
	s.restoreMu.Lock()
	defer s.restoreMu.Unlock()
	if s.BackupDir != "" {
		store.RemoveDB(filepath.Join(s.BackupDir, uploadFile))
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) checkBackup(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	path, ok := s.backupPath(name)
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("Backup nicht gefunden"))
		return
	}
	s.writeCheck(w, r, name, path)
}

// writeCheck prüft das Backup und meldet Inhalt und was verloren ginge.
func (s *Server) writeCheck(w http.ResponseWriter, r *http.Request, name, path string) bool {
	st, err := store.CheckBackup(r.Context(), path, store.SchemaVersion())
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, fmt.Errorf("kein brauchbares Briefwerk-Backup: %w", err))
		return false
	}
	cur, err := s.Store.Stats(r.Context())
	if err != nil {
		s.fail(w, err)
		return false
	}
	missing, err := s.Store.StampsMissingIn(r.Context(), path)
	if err != nil {
		s.fail(w, err)
		return false
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "stats": st, "current": cur, "stamps_lost": missing})
	return true
}

// restoreBackup sichert den jetzigen Stand und ersetzt ihn durch das Backup.
func (s *Server) restoreBackup(w http.ResponseWriter, r *http.Request) {
	// erzwingt bei fremden Webseiten eine CORS-Vorabfrage (keine eigene Anmeldung)
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		writeError(w, http.StatusUnsupportedMediaType, errors.New("Content-Type application/json erwartet"))
		return
	}
	s.restoreMu.Lock()
	defer s.restoreMu.Unlock()
	if s.Postage != nil { // kein Markenkauf währenddessen
		s.Postage.mu.Lock()
		defer s.Postage.mu.Unlock()
	}
	name := r.PathValue("name")
	path, ok := s.backupPath(name)
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("Backup nicht gefunden"))
		return
	}
	ctx := r.Context()
	if _, err := store.CheckBackup(ctx, path, store.SchemaVersion()); err != nil {
		writeError(w, http.StatusUnprocessableEntity, fmt.Errorf("kein brauchbares Briefwerk-Backup: %w", err))
		return
	}
	// Sicherung ohne Rotation, damit kein Backup dafür gelöscht wird
	saved := ""
	for t := time.Now().In(s.Location); ; t = t.Add(time.Second) {
		saved = store.BackupPrefix + t.Format("2006-01-02_150405") + store.BackupSuffix
		if _, err := os.Stat(filepath.Join(s.BackupDir, saved)); errors.Is(err, os.ErrNotExist) {
			break
		}
	}
	if err := s.Store.Backup(ctx, filepath.Join(s.BackupDir, saved)); err != nil {
		s.fail(w, fmt.Errorf("Sicherung vor dem Wiederherstellen: %w", err))
		return
	}
	if err := s.Store.RestoreLive(ctx, path, s.BackupDir); err != nil {
		s.fail(w, fmt.Errorf("Wiederherstellen: %w", err))
		return
	}
	if _, err := s.Store.AbortPendingPaperless(ctx); err != nil {
		s.Log.Warn("Offene Paperless-Übergaben", "err", err)
	}
	if name == uploadName {
		store.RemoveDB(path)
	}
	s.Log.Info("Backup wiederhergestellt", "datei", name, "vorheriger_stand", saved)
	writeJSON(w, http.StatusOK, map[string]string{"saved": saved})
}
