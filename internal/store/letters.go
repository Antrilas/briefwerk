package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"briefwerk/internal/contact"
)

// Letter ist ein Brief: änderbarer Entwurf, dazu die erzeugten Fassungen
// (unveränderliche Archiveinträge), eine zugeordnete Marke und der Versand.
type Letter struct {
	ID        int64           `json:"id"`
	CreatedAt string          `json:"created_at"`
	UpdatedAt string          `json:"updated_at"`
	Kind      string          `json:"kind"` // "" = Brief, "sheet" = Adressblatt, "series" = Serienbrief-Entwurf
	SeriesID  *string         `json:"series_id"`
	Subject   string          `json:"subject"`
	Recipient string          `json:"recipient"`
	ContactID *int64          `json:"contact_id"`
	SentAt    *string         `json:"sent_at"`
	Draft     json.RawMessage `json:"draft,omitempty"` // nur in der Einzelansicht

	// Übersicht der Fassungen
	Versions        int              `json:"versions"`
	LastPDFAt       *string          `json:"last_pdf_at"`
	LatestArchiveID *int64           `json:"latest_archive_id"`
	Downloads       int              `json:"downloads"`
	LastDownloadAt  *string          `json:"last_download_at"`
	Paperless       *PaperlessUpload `json:"paperless,omitempty"` // letzte Übergabe der neuesten Fassung
	Stamp           *Stamp           `json:"stamp,omitempty"`
	Archive         []ArchiveEntry   `json:"archive,omitempty"` // Einzelansicht: Fassungen, neueste zuerst
}

// LetterQuery filtert die Briefliste.
type LetterQuery struct {
	Search    string
	ContactID int64
	SeriesID  string
	Status    string // "" alle | draft (ohne PDF) | open (PDF, nicht verschickt) | sent
	Limit     int
	Offset    int
}

func letterSearch(l *Letter) string {
	words := []string{l.Subject, l.Recipient}
	switch l.Kind {
	case "sheet":
		words = append(words, "Adressblatt")
	case "series":
		words = append(words, "Serienbrief")
	}
	return contact.Fold(strings.Join(words, " "))
}

func nullDraft(d json.RawMessage) any {
	if len(d) == 0 || string(d) == "null" {
		return nil
	}
	return string(d)
}

// AddLetter legt einen Brief an.
func (s *Store) AddLetter(ctx context.Context, l *Letter) error {
	return s.DB.QueryRowContext(ctx, `INSERT INTO letters (kind, series_id, subject, recipient, contact_id, draft_json, search)
		VALUES (?,?,?,?,?,?,?) RETURNING id, created_at, updated_at`,
		l.Kind, l.SeriesID, l.Subject, l.Recipient, l.ContactID, nullDraft(l.Draft), letterSearch(l)).
		Scan(&l.ID, &l.CreatedAt, &l.UpdatedAt)
}

// UpdateLetter speichert Übersicht und (wenn gesetzt) den Entwurf.
func (s *Store) UpdateLetter(ctx context.Context, l *Letter) error {
	q := `UPDATE letters SET kind = ?, subject = ?, recipient = ?, contact_id = ?, search = ?,
		updated_at = strftime('%Y-%m-%dT%H:%M:%SZ','now')`
	args := []any{l.Kind, l.Subject, l.Recipient, l.ContactID, letterSearch(l)}
	if len(l.Draft) > 0 {
		q += `, draft_json = ?`
		args = append(args, nullDraft(l.Draft))
	}
	err := s.DB.QueryRowContext(ctx, q+` WHERE id = ? RETURNING updated_at`, append(args, l.ID)...).Scan(&l.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// SetLetterSent markiert einen Brief als verschickt (heute) oder nimmt das zurück.
func (s *Store) SetLetterSent(ctx context.Context, id int64, sent bool) error {
	q := `UPDATE letters SET sent_at = NULL WHERE id = ?`
	if sent {
		q = `UPDATE letters SET sent_at = COALESCE(sent_at, strftime('%Y-%m-%dT%H:%M:%SZ','now')) WHERE id = ?`
	}
	res, err := s.DB.ExecContext(ctx, q, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

const letterCols = `l.id, l.created_at, l.updated_at, l.kind, l.series_id, l.subject, l.recipient, l.contact_id, l.sent_at,
	(SELECT count(*) FROM archive a WHERE a.letter_id = l.id),
	(SELECT max(a.created_at) FROM archive a WHERE a.letter_id = l.id),
	(SELECT max(a.id) FROM archive a WHERE a.letter_id = l.id),
	(SELECT count(*) FROM downloads d JOIN archive a ON a.id = d.archive_id WHERE a.letter_id = l.id),
	(SELECT max(d.at) FROM downloads d JOIN archive a ON a.id = d.archive_id WHERE a.letter_id = l.id)`

func scanLetter(row interface{ Scan(...any) error }, extra ...any) (Letter, error) {
	var l Letter
	err := row.Scan(append([]any{&l.ID, &l.CreatedAt, &l.UpdatedAt, &l.Kind, &l.SeriesID, &l.Subject, &l.Recipient,
		&l.ContactID, &l.SentAt, &l.Versions, &l.LastPDFAt, &l.LatestArchiveID, &l.Downloads, &l.LastDownloadAt}, extra...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return l, ErrNotFound
	}
	return l, err
}

// Letters liefert Briefe, zuletzt geänderte zuerst, und die Gesamtzahl der Treffer.
func (s *Store) Letters(ctx context.Context, q LetterQuery) ([]Letter, int, error) {
	where := []string{"1=1"}
	args := []any{}
	for _, term := range strings.Fields(contact.Fold(q.Search)) {
		where = append(where, "l.search LIKE ? ESCAPE '\\'")
		args = append(args, "%"+likeEscape(term)+"%")
	}
	if q.ContactID > 0 {
		where = append(where, "l.contact_id = ?")
		args = append(args, q.ContactID)
	}
	if q.SeriesID != "" {
		where = append(where, "l.series_id = ?")
		args = append(args, q.SeriesID)
	}
	hasPDF := "EXISTS (SELECT 1 FROM archive a WHERE a.letter_id = l.id)"
	switch q.Status {
	case "draft":
		where = append(where, "NOT "+hasPDF)
	case "open":
		where = append(where, hasPDF+" AND l.sent_at IS NULL")
	case "sent":
		where = append(where, "l.sent_at IS NOT NULL")
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM letters l WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit := q.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+letterCols+` FROM letters l WHERE `+cond+
		` ORDER BY l.updated_at DESC, l.id DESC LIMIT ? OFFSET ?`, append(args, limit, max(q.Offset, 0))...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Letter{}
	for rows.Next() {
		l, err := scanLetter(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	rows.Close()
	return out, total, s.letterExtras(ctx, out)
}

// letterExtras: Marke und Paperless-Stand der neuesten Fassung nachladen.
func (s *Store) letterExtras(ctx context.Context, ls []Letter) error {
	if len(ls) == 0 {
		return nil
	}
	var archiveIDs []int64
	byLetter := map[int64]*Letter{}
	marks := make([]string, 0, len(ls))
	args := make([]any, 0, len(ls))
	for i := range ls {
		byLetter[ls[i].ID] = &ls[i]
		marks = append(marks, "?")
		args = append(args, ls[i].ID)
		if ls[i].LatestArchiveID != nil {
			archiveIDs = append(archiveIDs, *ls[i].LatestArchiveID)
		}
	}
	stamps, err := s.stampsWhere(ctx, `letter_id IN (`+strings.Join(marks, ",")+`)`, args...)
	if err != nil {
		return err
	}
	for i := range stamps {
		if l := byLetter[*stamps[i].LetterID]; l != nil {
			l.Stamp = &stamps[i]
		}
	}
	if len(archiveIDs) == 0 {
		return nil
	}
	pl, err := s.latestPaperless(ctx, archiveIDs)
	if err != nil {
		return err
	}
	for i := range ls {
		if ls[i].LatestArchiveID != nil {
			ls[i].Paperless = pl[*ls[i].LatestArchiveID]
		}
	}
	return nil
}

// Letter liefert einen Brief mit Entwurf, Marke und allen Fassungen.
func (s *Store) Letter(ctx context.Context, id int64) (Letter, error) {
	var draft sql.NullString
	l, err := scanLetter(s.DB.QueryRowContext(ctx, `SELECT `+letterCols+`, l.draft_json FROM letters l WHERE l.id = ?`, id), &draft)
	if err != nil {
		return l, err
	}
	if draft.Valid {
		l.Draft = json.RawMessage(draft.String)
	}
	ls := []Letter{l}
	if err := s.letterExtras(ctx, ls); err != nil {
		return l, err
	}
	l = ls[0]
	l.Archive, _, err = s.Archive(ctx, ArchiveQuery{LetterID: id, Limit: 500})
	return l, err
}

// DeleteLetter löscht einen Brief mit allen Fassungen. Zugeordnete Marken
// bleiben erhalten (wieder frei, sofern nicht schon ausgegeben).
func (s *Store) DeleteLetter(ctx context.Context, id int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM letters WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if err := deleteUnusedImages(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Download ist ein Herunterladen einer Fassung.
type Download struct {
	At      string `json:"at"`
	Reprint bool   `json:"reprint"`
}

// AddDownload vermerkt das Herunterladen einer Fassung.
func (s *Store) AddDownload(ctx context.Context, archiveID int64, reprint bool) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO downloads (archive_id, reprint) VALUES (?, ?)`, archiveID, reprint)
	return err
}

func (s *Store) downloads(ctx context.Context, archiveID int64) ([]Download, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT at, reprint FROM downloads WHERE archive_id = ? ORDER BY id`, archiveID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Download{}
	for rows.Next() {
		var d Download
		if err := rows.Scan(&d.At, &d.Reprint); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
