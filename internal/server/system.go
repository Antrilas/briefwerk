package server

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	"briefwerk/internal/store"
)

func (s *Server) routesSystem(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/system", s.systemInfo)
	mux.HandleFunc("POST /api/backups", s.createBackup)
	mux.HandleFunc("GET /api/backups/{name}", s.downloadBackup)
	mux.HandleFunc("DELETE /api/contacts", s.deleteContactsByTag)
}

func (s *Server) systemInfo(w http.ResponseWriter, r *http.Request) {
	st, err := s.Store.Stats(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	typst, err := s.Renderer.TypstVersion(r.Context())
	if err != nil {
		typst = "nicht gefunden"
	}
	var dbSize int64
	if s.DBPath != "" {
		for _, ext := range []string{"", "-wal"} {
			if fi, err := os.Stat(s.DBPath + ext); err == nil {
				dbSize += fi.Size()
			}
		}
	}
	backups := []store.BackupInfo{}
	if s.BackupDir != "" {
		if backups, err = store.ListBackups(s.BackupDir); err != nil {
			s.fail(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version":     s.Version,
		"typst":       typst,
		"stats":       st,
		"db_size":     dbSize,
		"backups":     backups,
		"backup_keep": s.BackupKeep,
		"paperless":   s.paperlessInfo(),
	})
}

func (s *Server) createBackup(w http.ResponseWriter, r *http.Request) {
	if s.BackupDir == "" {
		writeError(w, http.StatusServiceUnavailable, errors.New("kein Backup-Verzeichnis eingerichtet"))
		return
	}
	// keep wie beim automatischen Backup; manuelle Backups zählen mit
	keep := max(s.BackupKeep, 1)
	name, err := s.Store.AutoBackup(r.Context(), s.BackupDir, time.Now().In(s.Location), 0, keep)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.Log.Info("Backup angelegt", "datei", name)
	writeJSON(w, http.StatusCreated, map[string]string{"name": name})
}

var backupName = regexp.MustCompile(`^` + regexp.QuoteMeta(store.BackupPrefix) + `[0-9_-]{10,20}` + regexp.QuoteMeta(store.BackupSuffix) + `$`)

func (s *Server) downloadBackup(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if s.BackupDir == "" || !backupName.MatchString(name) {
		writeError(w, http.StatusNotFound, errors.New("Backup nicht gefunden"))
		return
	}
	f, err := os.Open(filepath.Join(s.BackupDir, name))
	if err != nil {
		writeError(w, http.StatusNotFound, errors.New("Backup nicht gefunden"))
		return
	}
	defer f.Close()
	fi, _ := f.Stat()
	w.Header().Set("Content-Type", "application/vnd.sqlite3")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Length", strconv.FormatInt(fi.Size(), 10))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, name, fi.ModTime(), f)
}

// deleteContactsByTag: DELETE /api/contacts?tag=… löscht alle Kontakte mit
// diesem Tag (z. B. Testdaten). Ohne Tag wird nichts gelöscht.
func (s *Server) deleteContactsByTag(w http.ResponseWriter, r *http.Request) {
	tag := r.URL.Query().Get("tag")
	if tag == "" {
		writeError(w, http.StatusBadRequest, errors.New("Tag fehlt"))
		return
	}
	n, err := s.Store.DeleteContactsByTag(r.Context(), tag)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.Log.Info("Kontakte gelöscht", "tag", tag, "anzahl", n)
	writeJSON(w, http.StatusOK, map[string]int64{"deleted": n})
}
