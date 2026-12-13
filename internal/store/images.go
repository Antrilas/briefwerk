package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
)

const MaxImageBytes = 2 << 20 // 2 MiB

// ImageExt liefert die Dateiendung, die Typst zum Erkennen des Formats braucht.
func ImageExt(mime string) string {
	switch mime {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/svg+xml":
		return ".svg"
	}
	return ""
}

// DetectImage erkennt PNG, JPEG und SVG am Inhalt, nicht an der Dateiendung.
func DetectImage(data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.New("leere Datei")
	}
	if len(data) > MaxImageBytes {
		return "", fmt.Errorf("Bild ist größer als %d MiB", MaxImageBytes>>20)
	}
	switch m := http.DetectContentType(data); m {
	case "image/png", "image/jpeg":
		return m, nil
	}
	head := bytes.ToLower(data[:min(len(data), 1024)])
	if bytes.Contains(head, []byte("<svg")) {
		return "image/svg+xml", nil
	}
	return "", errors.New("nur PNG, JPEG oder SVG erlaubt")
}

// SaveImage speichert ein Bild; identische Bilder werden nur einmal abgelegt.
func (s *Store) SaveImage(ctx context.Context, data []byte) (int64, error) {
	mime, err := DetectImage(data)
	if err != nil {
		return 0, &ValidationError{err}
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	var id int64
	err = s.DB.QueryRowContext(ctx, `INSERT INTO images (mime, sha256, data) VALUES (?,?,?)
		ON CONFLICT(sha256) DO UPDATE SET mime = excluded.mime RETURNING id`, mime, hash, data).Scan(&id)
	return id, err
}

func (s *Store) Image(ctx context.Context, id int64) (mime string, data []byte, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT mime, data FROM images WHERE id = ?`, id).Scan(&mime, &data)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return
}

// deleteUnusedImages entfernt Bilder, auf die weder ein Absender noch ein
// archivierter Brief verweist.
func deleteUnusedImages(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM images WHERE id NOT IN (
		SELECT logo_image_id FROM sender_profiles WHERE logo_image_id IS NOT NULL
		UNION SELECT signature_image_id FROM sender_profiles WHERE signature_image_id IS NOT NULL
		UNION SELECT logo_image_id FROM archive WHERE logo_image_id IS NOT NULL
		UNION SELECT signature_image_id FROM archive WHERE signature_image_id IS NOT NULL)
		AND created_at < strftime('%Y-%m-%dT%H:%M:%SZ','now','-1 day')`)
	return err
}
