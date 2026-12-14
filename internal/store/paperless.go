package store

import (
	"context"
	"strings"
)

// PaperlessUpload ist die letzte Übergabe eines Archiveintrags an Paperless.
type PaperlessUpload struct {
	ID        int64  `json:"id"`
	CreatedAt string `json:"created_at"`
	Status    string `json:"status"` // pending | ok | error
	TaskID    string `json:"task_id,omitempty"`
	Error     string `json:"error,omitempty"`
}

// StartPaperless vermerkt eine neue, noch laufende Übergabe.
func (s *Store) StartPaperless(ctx context.Context, archiveID int64) (int64, error) {
	var id int64
	err := s.DB.QueryRowContext(ctx, `INSERT INTO paperless_uploads (archive_id) VALUES (?) RETURNING id`, archiveID).Scan(&id)
	return id, err
}

// FinishPaperless trägt das Ergebnis einer Übergabe ein.
func (s *Store) FinishPaperless(ctx context.Context, id int64, taskID string, uploadErr error) error {
	status, msg := "ok", ""
	if uploadErr != nil {
		status, msg = "error", uploadErr.Error()
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE paperless_uploads SET status = ?, task_id = ?, error = ? WHERE id = ?`,
		status, taskID, msg, id)
	return err
}

// AbortPendingPaperless markiert beim Start Übergaben, die ein Neustart
// unterbrochen hat.
func (s *Store) AbortPendingPaperless(ctx context.Context) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE paperless_uploads SET status = 'error',
		error = 'Übergabe durch Neustart abgebrochen' WHERE status = 'pending'`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// latestPaperless liefert die jeweils letzte Übergabe der Einträge.
func (s *Store) latestPaperless(ctx context.Context, ids []int64) (map[int64]*PaperlessUpload, error) {
	out := map[int64]*PaperlessUpload{}
	if len(ids) == 0 {
		return out, nil
	}
	ph := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		ph[i], args[i] = "?", id
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT archive_id, id, created_at, status, task_id, error
		FROM paperless_uploads WHERE id IN (SELECT max(id) FROM paperless_uploads
		WHERE archive_id IN (`+strings.Join(ph, ",")+`) GROUP BY archive_id)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var aid int64
		var u PaperlessUpload
		if err := rows.Scan(&aid, &u.ID, &u.CreatedAt, &u.Status, &u.TaskID, &u.Error); err != nil {
			return nil, err
		}
		out[aid] = &u
	}
	return out, rows.Err()
}
