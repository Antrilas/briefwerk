package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"briefwerk/internal/placeholder"
)

// SenderProfile ist ein Absender mit Briefkopf, Fußzeile und Unterschrift.
type SenderProfile struct {
	ID               int64      `json:"id"`
	Label            string     `json:"label"`
	Name             string     `json:"name"`
	Tagline          string     `json:"tagline"`
	ReturnLine       string     `json:"return_line"`
	Footer           [][]string `json:"footer"`
	ContactPerson    string     `json:"contact_person"`
	Phone            string     `json:"phone"`
	Email            string     `json:"email"`
	Website          string     `json:"website"`
	LogoImageID      *int64     `json:"logo_image_id"`
	SignatureImageID *int64     `json:"signature_image_id"`
	SignatureName    string     `json:"signature_name"`
	SignatureTitle   string     `json:"signature_title"`
	SignatureCompany string     `json:"signature_company"`
	// PostageAddress: Absender in Feldern für die Internetmarke.
	PostageAddress PostalAddress `json:"postage_address"`
	IsDefault      bool          `json:"is_default"`
	CreatedAt      string        `json:"created_at,omitempty"`
	UpdatedAt      string        `json:"updated_at,omitempty"`
	// Placeholders: Werte für {{absender.…}} (berechnet, wird nicht gespeichert).
	Placeholders map[string]string `json:"placeholders,omitempty"`
}

// placeholders berechnet die Werte für {{absender.…}}.
func (p *SenderProfile) placeholders() map[string]string {
	return placeholder.With(nil, "absender", map[string]string{
		"name":            p.Name,
		"zusatz":          p.Tagline,
		"profil":          p.Label,
		"ansprechpartner": p.ContactPerson,
		"telefon":         p.Phone,
		"email":           p.Email,
		"web":             p.Website,
		"unterzeichner":   p.SignatureName,
		"funktion":        p.SignatureTitle,
		"firma":           p.SignatureCompany,
	})
}

func (p *SenderProfile) normalize() error {
	for _, f := range []*string{&p.Label, &p.Name, &p.Tagline, &p.ReturnLine, &p.ContactPerson,
		&p.Phone, &p.Email, &p.Website, &p.SignatureName, &p.SignatureTitle, &p.SignatureCompany} {
		*f = strings.TrimSpace(*f)
	}
	p.PostageAddress.Normalize()
	cols := [][]string{}
	for _, col := range p.Footer {
		lines := []string{}
		for _, l := range col {
			if l = strings.TrimSpace(l); l != "" {
				lines = append(lines, l)
			}
		}
		if len(lines) > 0 {
			cols = append(cols, lines)
		}
	}
	p.Footer = cols
	var errs []error
	if p.Label == "" {
		errs = append(errs, errors.New("Bezeichnung des Profils fehlt"))
	}
	if p.Name == "" {
		errs = append(errs, errors.New("Name für den Briefkopf fehlt"))
	}
	if len(p.Footer) > 4 {
		errs = append(errs, errors.New("höchstens 4 Spalten in der Fußzeile"))
	}
	if err := errors.Join(errs...); err != nil {
		return &ValidationError{err}
	}
	return nil
}

const senderCols = `id, label, name, tagline, return_line, footer, contact_person, phone, email,
	website, logo_image_id, signature_image_id, signature_name, signature_title, signature_company,
	is_default, created_at, updated_at, postage_address`

func scanSender(row interface{ Scan(...any) error }) (SenderProfile, error) {
	var p SenderProfile
	var footer, postage string
	err := row.Scan(&p.ID, &p.Label, &p.Name, &p.Tagline, &p.ReturnLine, &footer, &p.ContactPerson,
		&p.Phone, &p.Email, &p.Website, &p.LogoImageID, &p.SignatureImageID, &p.SignatureName,
		&p.SignatureTitle, &p.SignatureCompany, &p.IsDefault, &p.CreatedAt, &p.UpdatedAt, &postage)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	json.Unmarshal([]byte(footer), &p.Footer)
	json.Unmarshal([]byte(postage), &p.PostageAddress)
	if p.Footer == nil {
		p.Footer = [][]string{}
	}
	p.Placeholders = p.placeholders()
	return p, err
}

func (s *Store) Senders(ctx context.Context) ([]SenderProfile, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+senderCols+` FROM sender_profiles ORDER BY is_default DESC, label COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SenderProfile{}
	for rows.Next() {
		p, err := scanSender(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) Sender(ctx context.Context, id int64) (SenderProfile, error) {
	return scanSender(s.DB.QueryRowContext(ctx, `SELECT `+senderCols+` FROM sender_profiles WHERE id = ?`, id))
}

// SaveSender legt an oder aktualisiert. Das erste Profil wird automatisch Standard.
func (s *Store) SaveSender(ctx context.Context, p *SenderProfile) error {
	if err := p.normalize(); err != nil {
		return err
	}
	footer, _ := json.Marshal(p.Footer)
	postage, _ := json.Marshal(p.PostageAddress)
	vals := []any{p.Label, p.Name, p.Tagline, p.ReturnLine, string(footer), p.ContactPerson, p.Phone,
		p.Email, p.Website, p.LogoImageID, p.SignatureImageID, p.SignatureName, p.SignatureTitle,
		p.SignatureCompany, string(postage)}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if p.ID == 0 {
		res, err := tx.ExecContext(ctx, `INSERT INTO sender_profiles (label, name, tagline, return_line,
			footer, contact_person, phone, email, website, logo_image_id, signature_image_id,
			signature_name, signature_title, signature_company, postage_address, is_default)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?, NOT EXISTS (SELECT 1 FROM sender_profiles))`, vals...)
		if err != nil {
			return err
		}
		p.ID, _ = res.LastInsertId()
	} else {
		res, err := tx.ExecContext(ctx, `UPDATE sender_profiles SET label=?, name=?, tagline=?,
			return_line=?, footer=?, contact_person=?, phone=?, email=?, website=?, logo_image_id=?,
			signature_image_id=?, signature_name=?, signature_title=?, signature_company=?, postage_address=?,
			updated_at=strftime('%Y-%m-%dT%H:%M:%SZ','now') WHERE id=?`, append(vals, p.ID)...)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
	}
	if p.IsDefault {
		if err := setDefaultSender(ctx, tx, p.ID); err != nil {
			return err
		}
	}
	if err := deleteUnusedImages(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	saved, err := s.Sender(ctx, p.ID)
	if err == nil {
		*p = saved
	}
	return err
}

func setDefaultSender(ctx context.Context, tx *sql.Tx, id int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE sender_profiles SET is_default = (id = ?)`, id)
	return err
}

func (s *Store) SetDefaultSender(ctx context.Context, id int64) error {
	if _, err := s.Sender(ctx, id); err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := setDefaultSender(ctx, tx, id); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteSender löscht; war es der Standard, wird das nächste Profil Standard.
func (s *Store) DeleteSender(ctx context.Context, id int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM sender_profiles WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `UPDATE sender_profiles SET is_default = 1
		WHERE id = (SELECT id FROM sender_profiles ORDER BY id LIMIT 1)
		AND NOT EXISTS (SELECT 1 FROM sender_profiles WHERE is_default = 1)`); err != nil {
		return err
	}
	if err := deleteUnusedImages(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}
