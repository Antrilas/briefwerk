package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"modernc.org/sqlite"
)

// RestoreLive ersetzt den Inhalt der geöffneten Datenbank durch das Backup src
// (Online-Backup-Schnittstelle von SQLite: ganz oder gar nicht). Ältere Backups
// werden vorher in einer Arbeitskopie in workDir auf den aktuellen Stand
// gebracht; src selbst bleibt unverändert.
func (s *Store) RestoreLive(ctx context.Context, src, workDir string) error {
	if _, err := CheckBackup(ctx, src, SchemaVersion()); err != nil {
		return err
	}
	work := filepath.Join(workDir, ".wiederherstellung.tmp")
	RemoveDB(work)
	defer RemoveDB(work)
	if err := copyFile(src, work); err != nil {
		return err
	}
	w, err := Open(ctx, work)
	if err != nil {
		return err
	}
	_, err = w.DB.ExecContext(ctx, `PRAGMA journal_mode = DELETE`)
	if err := errors.Join(err, w.Close()); err != nil {
		return err
	}
	conn, err := s.DB.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	return conn.Raw(func(dc any) error {
		r, ok := dc.(interface {
			NewRestore(string) (*sqlite.Backup, error)
		})
		if !ok {
			return errors.New("SQLite-Treiber unterstützt keine Wiederherstellung")
		}
		b, err := r.NewRestore("file:" + work + "?mode=ro")
		if err != nil {
			return err
		}
		more, err := b.Step(-1)
		if err == nil && more {
			err = errors.New("Wiederherstellung unvollständig")
		}
		return errors.Join(err, b.Finish())
	})
}

// StampsMissingIn zählt Marken der laufenden Datenbank, die im Backup path
// fehlen (sie gingen beim Wiederherstellen verloren).
func (s *Store) StampsMissingIn(ctx context.Context, path string) (int, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=query_only(1)")
	if err != nil {
		return 0, err
	}
	defer db.Close()
	known := map[string]bool{}
	var has int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'stamps'`).Scan(&has); err != nil {
		return 0, err
	}
	if has > 0 { // Backups vor der Porto-Funktion kennen keine Marken
		list, err := vouchers(ctx, db)
		if err != nil {
			return 0, err
		}
		for _, v := range list {
			known[v] = true
		}
	}
	current, err := vouchers(ctx, s.DB)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, v := range current {
		if !known[v] {
			n++
		}
	}
	return n, nil
}

func vouchers(ctx context.Context, db *sql.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT voucher_id FROM stamps`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// RemoveDB löscht eine Datenbankdatei samt Nebendateien.
func RemoveDB(path string) {
	for _, ext := range []string{"", "-wal", "-shm", "-journal"} {
		os.Remove(path + ext)
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err := errors.Join(err, out.Close()); err != nil {
		return fmt.Errorf("Arbeitskopie: %w", err)
	}
	return nil
}
