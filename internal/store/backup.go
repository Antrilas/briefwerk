package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Backup schreibt eine konsistente Kopie der Datenbank nach dst (VACUUM INTO).
// Das geht im laufenden Betrieb; dst darf noch nicht existieren.
func (s *Store) Backup(ctx context.Context, dst string) error {
	if _, err := os.Stat(dst); err == nil {
		return fmt.Errorf("%s existiert bereits", dst)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return err
	}
	tmp := dst + ".tmp"
	os.Remove(tmp)
	if _, err := s.DB.ExecContext(ctx, `VACUUM INTO ?`, tmp); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("Backup: %w", err)
	}
	return os.Rename(tmp, dst)
}

// Stats sind Kennzahlen für die System-Seite.
type Stats struct {
	Contacts     int   `json:"contacts"`
	Senders      int   `json:"senders"`
	Templates    int   `json:"templates"`
	Letters      int   `json:"letters"`
	ArchiveBytes int64 `json:"archive_bytes"`
	SchemaVer    int   `json:"schema_version"`
}

func (s *Store) Stats(ctx context.Context) (Stats, error) {
	var st Stats
	err := s.DB.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM contacts),
		(SELECT count(*) FROM sender_profiles),
		(SELECT count(*) FROM templates),
		(SELECT count(*) FROM archive),
		(SELECT COALESCE(sum(size),0) FROM archive_files),
		(SELECT COALESCE(max(version),0) FROM schema_migrations)`).
		Scan(&st.Contacts, &st.Senders, &st.Templates, &st.Letters, &st.ArchiveBytes, &st.SchemaVer)
	return st, err
}

// BackupInfo beschreibt eine Backup-Datei.
type BackupInfo struct {
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	Created time.Time `json:"created"`
}

// BackupPrefix und BackupSuffix kennzeichnen automatische Backups.
const (
	BackupPrefix = "briefwerk-"
	BackupSuffix = ".db"
)

// ListBackups liefert die Backups in dir, neueste zuerst.
func ListBackups(dir string) ([]BackupInfo, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []BackupInfo{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []BackupInfo{}
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasPrefix(n, BackupPrefix) || !strings.HasSuffix(n, BackupSuffix) {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, BackupInfo{Name: n, Size: fi.Size(), Created: fi.ModTime()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out, nil
}

// AutoBackup legt ein Backup an, wenn das neueste älter als interval ist, und
// behält die keep neuesten. Liefert den Namen des neuen Backups ("" = keins nötig).
func (s *Store) AutoBackup(ctx context.Context, dir string, now time.Time, interval time.Duration, keep int) (string, error) {
	list, err := ListBackups(dir)
	if err != nil {
		return "", err
	}
	created := ""
	if len(list) == 0 || interval <= 0 || now.Sub(list[0].Created) >= interval {
		name := BackupPrefix + now.Format("2006-01-02_150405") + BackupSuffix
		if err := s.Backup(ctx, filepath.Join(dir, name)); err != nil {
			return "", err
		}
		created = name
		if list, err = ListBackups(dir); err != nil {
			return created, err
		}
	}
	for _, b := range list[min(keep, len(list)):] {
		if err := os.Remove(filepath.Join(dir, b.Name)); err != nil {
			return created, err
		}
	}
	return created, nil
}

// CheckBackup prüft, ob path eine Briefwerk-Datenbank ist, die diese Version
// lesen kann. Liefert die Kennzahlen des Backups.
func CheckBackup(ctx context.Context, path string, maxSchema int) (Stats, error) {
	if _, err := os.Stat(path); err != nil {
		return Stats{}, err
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=query_only(1)")
	if err != nil {
		return Stats{}, err
	}
	defer db.Close()
	var ok string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&ok); err != nil {
		return Stats{}, fmt.Errorf("keine SQLite-Datenbank: %w", err)
	}
	if ok != "ok" {
		return Stats{}, fmt.Errorf("Datenbank beschädigt: %s", ok)
	}
	st, err := (&Store{DB: db}).Stats(ctx)
	if err != nil {
		return st, fmt.Errorf("keine (vollständige) Briefwerk-Datenbank: %w", err)
	}
	if st.SchemaVer > maxSchema {
		return st, fmt.Errorf("Backup stammt von einer neueren Briefwerk-Version (Schema %d, unterstützt bis %d)", st.SchemaVer, maxSchema)
	}
	return st, nil
}

// SchemaVersion ist die höchste Migration dieser Version.
func SchemaVersion() int {
	files, _ := migrations.ReadDir("migrations")
	v := 0
	for _, f := range files {
		var n int
		if _, err := fmt.Sscanf(f.Name(), "%04d_", &n); err == nil && n > v {
			v = n
		}
	}
	return v
}

// Restore ersetzt die Datenbank dbPath durch das Backup src. Darf nur bei
// gestopptem Server laufen. Die bisherige Datenbank wird umbenannt, nicht
// gelöscht. Liefert den Namen der gesicherten alten Datenbank.
func Restore(ctx context.Context, src, dbPath string) (string, error) {
	if _, err := CheckBackup(ctx, src, SchemaVersion()); err != nil {
		return "", err
	}
	kept := ""
	if _, err := os.Stat(dbPath); err == nil {
		// WAL in die Datenbank übernehmen, damit die Sicherung vollständig ist
		if old, err := Open(ctx, dbPath); err == nil {
			old.DB.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
			old.Close()
		}
		kept = dbPath + ".vor-wiederherstellung-" + time.Now().Format("2006-01-02_150405")
		if err := os.Rename(dbPath, kept); err != nil {
			return "", err
		}
	}
	for _, ext := range []string{"-wal", "-shm"} {
		os.Remove(dbPath + ext)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return kept, err
	}
	if err := os.WriteFile(dbPath, data, 0o600); err != nil {
		return kept, err
	}
	// öffnen spielt fehlende Migrationen ein (älteres Backup)
	st, err := Open(ctx, dbPath)
	if err != nil {
		return kept, err
	}
	return kept, st.Close()
}
