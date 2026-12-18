package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"briefwerk/internal/contact"
)

// ArchiveEntry ist ein erzeugter Brief. Einträge werden nie geändert.
type ArchiveEntry struct {
	ID               int64            `json:"id"`
	LetterID         *int64           `json:"letter_id"`
	StampID          *int64           `json:"stamp_id"` // im PDF gedruckte Marke
	CreatedAt        string           `json:"created_at"`
	SeriesID         *string          `json:"series_id"`
	Kind             string           `json:"kind"` // "" = Brief, "sheet" = Adressblatt
	LetterDate       string           `json:"letter_date"`
	Subject          string           `json:"subject"`
	Recipient        string           `json:"recipient"`
	ContactID        *int64           `json:"contact_id"`
	TemplateID       *int64           `json:"template_id"`
	TemplateName     string           `json:"template_name"`
	SenderName       string           `json:"sender_name"`
	TypstVersion     string           `json:"typst_version"`
	AppVersion       string           `json:"app_version"`
	LogoImageID      *int64           `json:"-"`
	SignatureImageID *int64           `json:"-"`
	Files            []ArchiveFile    `json:"files"`
	Letter           json.RawMessage  `json:"letter,omitempty"` // nur in der Einzelansicht
	Draft            json.RawMessage  `json:"draft,omitempty"`
	Paperless        *PaperlessUpload `json:"paperless,omitempty"` // letzte Übergabe
	Stamps           []Stamp          `json:"stamps,omitempty"`    // gedruckte Internetmarke
	Downloads        []Download       `json:"downloads"`
}

// ArchiveFile ist ein PDF eines Archiveintrags (flach und/oder mit Quelldaten).
type ArchiveFile struct {
	ID       int64  `json:"id"`
	Mode     string `json:"mode"`
	PDFA     string `json:"pdf_a"`
	Filename string `json:"filename"`
	SHA256   string `json:"sha256"`
	Size     int    `json:"size"`
	Data     []byte `json:"-"`
}

// NewArchiveFile berechnet Prüfsumme und Größe.
func NewArchiveFile(mode, pdfA, filename string, data []byte) ArchiveFile {
	sum := sha256.Sum256(data)
	return ArchiveFile{Mode: mode, PDFA: pdfA, Filename: filename, SHA256: hex.EncodeToString(sum[:]), Size: len(data), Data: data}
}

// AddArchive legt einen Eintrag samt Dateien an.
func (s *Store) AddArchive(ctx context.Context, e *ArchiveEntry) error {
	if len(e.Files) == 0 {
		return errors.New("Archiv: keine Dateien")
	}
	words := []string{e.Subject, e.Recipient, e.TemplateName, e.SenderName, e.LetterDate}
	if e.Kind == "sheet" {
		words = append(words, "Adressblatt")
	}
	search := contact.Fold(strings.Join(words, " "))
	var draft any
	if len(e.Draft) > 0 && string(e.Draft) != "null" {
		draft = string(e.Draft)
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `INSERT INTO archive (letter_id, stamp_id, series_id, kind, letter_date, subject, recipient,
		contact_id, template_id, template_name, sender_name, letter_json, draft_json, logo_image_id,
		signature_image_id, typst_version, app_version, search)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) RETURNING id, created_at`,
		e.LetterID, e.StampID, e.SeriesID, e.Kind, e.LetterDate, e.Subject, e.Recipient, e.ContactID, e.TemplateID, e.TemplateName,
		e.SenderName, string(e.Letter), draft, e.LogoImageID, e.SignatureImageID, e.TypstVersion,
		e.AppVersion, search).Scan(&e.ID, &e.CreatedAt)
	if err != nil {
		return err
	}
	for i := range e.Files {
		f := &e.Files[i]
		res, err := tx.ExecContext(ctx, `INSERT INTO archive_files (archive_id, mode, pdf_a, filename, sha256, size, data)
			VALUES (?,?,?,?,?,?,?)`, e.ID, f.Mode, f.PDFA, f.Filename, f.SHA256, f.Size, f.Data)
		if err != nil {
			return err
		}
		f.ID, _ = res.LastInsertId()
	}
	return tx.Commit()
}

// ArchiveQuery filtert die Archivliste.
type ArchiveQuery struct {
	Search    string
	ContactID int64
	SeriesID  string
	LetterID  int64
	Limit     int
	Offset    int
}

const archiveCols = `id, letter_id, stamp_id, created_at, series_id, kind, letter_date, subject, recipient, contact_id, template_id,
	template_name, sender_name, typst_version, app_version`

func scanArchive(row interface{ Scan(...any) error }, extra ...any) (ArchiveEntry, error) {
	var e ArchiveEntry
	err := row.Scan(append([]any{&e.ID, &e.LetterID, &e.StampID, &e.CreatedAt, &e.SeriesID, &e.Kind, &e.LetterDate, &e.Subject, &e.Recipient,
		&e.ContactID, &e.TemplateID, &e.TemplateName, &e.SenderName, &e.TypstVersion, &e.AppVersion}, extra...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return e, ErrNotFound
	}
	return e, err
}

// Archive liefert Einträge, neueste zuerst, und die Gesamtzahl der Treffer.
func (s *Store) Archive(ctx context.Context, q ArchiveQuery) ([]ArchiveEntry, int, error) {
	where := []string{"1=1"}
	args := []any{}
	for _, term := range strings.Fields(contact.Fold(q.Search)) {
		where = append(where, "search LIKE ? ESCAPE '\\'")
		args = append(args, "%"+likeEscape(term)+"%")
	}
	if q.ContactID > 0 {
		where = append(where, "contact_id = ?")
		args = append(args, q.ContactID)
	}
	if q.SeriesID != "" {
		where = append(where, "series_id = ?")
		args = append(args, q.SeriesID)
	}
	if q.LetterID > 0 {
		where = append(where, "letter_id = ?")
		args = append(args, q.LetterID)
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM archive WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit := q.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+archiveCols+` FROM archive WHERE `+cond+
		` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`, append(args, limit, max(q.Offset, 0))...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []ArchiveEntry{}
	byID := map[int64]int{}
	for rows.Next() {
		e, err := scanArchive(rows)
		if err != nil {
			return nil, 0, err
		}
		e.Files = []ArchiveFile{}
		byID[e.ID] = len(out)
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	rows.Close()
	if len(out) == 0 {
		return out, total, nil
	}
	// Dateiangaben (ohne Inhalt) nachladen
	ids := make([]string, 0, len(out))
	fargs := make([]any, 0, len(out))
	for _, e := range out {
		ids = append(ids, "?")
		fargs = append(fargs, e.ID)
	}
	frows, err := s.DB.QueryContext(ctx, `SELECT id, archive_id, mode, pdf_a, filename, sha256, size
		FROM archive_files WHERE archive_id IN (`+strings.Join(ids, ",")+`) ORDER BY id`, fargs...)
	if err != nil {
		return nil, 0, err
	}
	defer frows.Close()
	for frows.Next() {
		var f ArchiveFile
		var aid int64
		if err := frows.Scan(&f.ID, &aid, &f.Mode, &f.PDFA, &f.Filename, &f.SHA256, &f.Size); err != nil {
			return nil, 0, err
		}
		out[byID[aid]].Files = append(out[byID[aid]].Files, f)
	}
	if err := frows.Err(); err != nil {
		return nil, 0, err
	}
	pl, err := s.latestPaperless(ctx, func() []int64 {
		ids := make([]int64, len(out))
		for i, e := range out {
			ids[i] = e.ID
		}
		return ids
	}())
	if err != nil {
		return nil, 0, err
	}
	for i := range out {
		out[i].Paperless = pl[out[i].ID]
		if err := s.archiveExtras(ctx, &out[i]); err != nil {
			return nil, 0, err
		}
	}
	return out, total, nil
}

// archiveExtras: gedruckte Marke und Downloads einer Fassung.
func (s *Store) archiveExtras(ctx context.Context, e *ArchiveEntry) error {
	var err error
	e.Stamps = nil
	if e.StampID != nil {
		if e.Stamps, err = s.stampsWhere(ctx, "id = ?", *e.StampID); err != nil {
			return err
		}
	}
	e.Downloads, err = s.downloads(ctx, e.ID)
	return err
}

// ArchiveEntry liefert einen Eintrag mit Briefdaten und Entwurf.
func (s *Store) ArchiveEntry(ctx context.Context, id int64) (ArchiveEntry, error) {
	var letter string
	var draft sql.NullString
	e, err := scanArchive(s.DB.QueryRowContext(ctx, `SELECT `+archiveCols+`, letter_json, draft_json
		FROM archive WHERE id = ?`, id), &letter, &draft)
	if err != nil {
		return e, err
	}
	e.Letter = json.RawMessage(letter)
	if draft.Valid {
		e.Draft = json.RawMessage(draft.String)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, mode, pdf_a, filename, sha256, size FROM archive_files
		WHERE archive_id = ? ORDER BY id`, id)
	if err != nil {
		return e, err
	}
	defer rows.Close()
	e.Files = []ArchiveFile{}
	for rows.Next() {
		var f ArchiveFile
		if err := rows.Scan(&f.ID, &f.Mode, &f.PDFA, &f.Filename, &f.SHA256, &f.Size); err != nil {
			return e, err
		}
		e.Files = append(e.Files, f)
	}
	if err := rows.Err(); err != nil {
		return e, err
	}
	pl, err := s.latestPaperless(ctx, []int64{id})
	if err != nil {
		return e, err
	}
	e.Paperless = pl[id]
	return e, s.archiveExtras(ctx, &e)
}

// ArchiveFileData liefert eine Datei samt Inhalt.
func (s *Store) ArchiveFileData(ctx context.Context, archiveID, fileID int64) (ArchiveFile, error) {
	var f ArchiveFile
	err := s.DB.QueryRowContext(ctx, `SELECT id, mode, pdf_a, filename, sha256, size, data FROM archive_files
		WHERE archive_id = ? AND id = ?`, archiveID, fileID).Scan(&f.ID, &f.Mode, &f.PDFA, &f.Filename, &f.SHA256, &f.Size, &f.Data)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return f, err
}

// DeleteArchive löscht einen Eintrag mit seinen Dateien (nicht änderbar,
// aber entfernbar, z. B. Testbriefe).
func (s *Store) DeleteArchive(ctx context.Context, id int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM archive WHERE id = ?`, id)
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
