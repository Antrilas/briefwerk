package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"briefwerk/internal/contact"
)

var ErrNotFound = errors.New("nicht gefunden")

const contactCols = `id, salutation, title, first_name, last_name, company, department, address_extra,
	street, postcode, city, country, email, phone, notes, tags, fields, preferred_template_id, use_count,
	last_used_at, created_at, updated_at`

func scanContact(row interface{ Scan(...any) error }) (contact.Contact, error) {
	var c contact.Contact
	var tags, fields string
	err := row.Scan(&c.ID, &c.Salutation, &c.Title, &c.FirstName, &c.LastName, &c.Company,
		&c.Department, &c.AddressExtra, &c.Street, &c.Postcode, &c.City, &c.Country, &c.Email,
		&c.Phone, &c.Notes, &tags, &fields, &c.PreferredTemplateID, &c.UseCount, &c.LastUsedAt, &c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	if err != nil {
		return c, err
	}
	json.Unmarshal([]byte(tags), &c.Tags)
	json.Unmarshal([]byte(fields), &c.Fields)
	if c.Tags == nil {
		c.Tags = []string{}
	}
	if c.Fields == nil {
		c.Fields = map[string]string{}
	}
	return c, nil
}

// ContactQuery filtert und sortiert die Kontaktliste.
type ContactQuery struct {
	Search string // Suchbegriffe, alle müssen vorkommen
	Tag    string
	Limit  int
}

// Contacts liefert Kontakte, die häufig und zuletzt genutzten zuerst.
func (s *Store) Contacts(ctx context.Context, q ContactQuery) ([]contact.Contact, error) {
	where := []string{"1=1"}
	args := []any{}
	for _, term := range strings.Fields(contact.Fold(q.Search)) {
		where = append(where, "search LIKE ? ESCAPE '\\'")
		args = append(args, "%"+likeEscape(term)+"%")
	}
	if q.Tag != "" {
		where = append(where, "EXISTS (SELECT 1 FROM json_each(contacts.tags) WHERE lower(value) = lower(?))")
		args = append(args, q.Tag)
	}
	limit := q.Limit
	if limit <= 0 || limit > 5000 {
		limit = 5000
	}
	args = append(args, limit)
	rows, err := s.DB.QueryContext(ctx, `SELECT `+contactCols+` FROM contacts WHERE `+
		strings.Join(where, " AND ")+
		` ORDER BY use_count DESC, last_used_at DESC, last_name COLLATE NOCASE, company COLLATE NOCASE LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []contact.Contact{}
	for rows.Next() {
		c, err := scanContact(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) Contact(ctx context.Context, id int64) (contact.Contact, error) {
	return scanContact(s.DB.QueryRowContext(ctx, `SELECT `+contactCols+` FROM contacts WHERE id = ?`, id))
}

// SaveContact legt an (ID 0) oder aktualisiert.
func (s *Store) SaveContact(ctx context.Context, c *contact.Contact) error {
	c.Normalize()
	if err := c.Validate(); err != nil {
		return &ValidationError{err}
	}
	tags, _ := json.Marshal(c.Tags)
	fields, _ := json.Marshal(c.Fields)
	vals := []any{c.Salutation, c.Title, c.FirstName, c.LastName, c.Company, c.Department,
		c.AddressExtra, c.Street, c.Postcode, c.City, c.Country, c.Email, c.Phone, c.Notes,
		string(tags), string(fields), c.PreferredTemplateID, c.SearchText(), c.DedupeKey()}
	if c.ID == 0 {
		res, err := s.DB.ExecContext(ctx, `INSERT INTO contacts (salutation, title, first_name, last_name,
			company, department, address_extra, street, postcode, city, country, email, phone, notes,
			tags, fields, preferred_template_id, search, dedupe_key)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, vals...)
		if err != nil {
			return err
		}
		c.ID, _ = res.LastInsertId()
	} else {
		res, err := s.DB.ExecContext(ctx, `UPDATE contacts SET salutation=?, title=?, first_name=?,
			last_name=?, company=?, department=?, address_extra=?, street=?, postcode=?, city=?,
			country=?, email=?, phone=?, notes=?, tags=?, fields=?, preferred_template_id=?, search=?, dedupe_key=?,
			updated_at=strftime('%Y-%m-%dT%H:%M:%SZ','now') WHERE id=?`, append(vals, c.ID)...)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
	}
	saved, err := s.Contact(ctx, c.ID)
	if err == nil {
		*c = saved
	}
	return err
}

func (s *Store) DeleteContact(ctx context.Context, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM contacts WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteContactsByTag löscht alle Kontakte mit dem Tag (Groß-/Kleinschreibung egal).
func (s *Store) DeleteContactsByTag(ctx context.Context, tag string) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM contacts WHERE EXISTS
		(SELECT 1 FROM json_each(contacts.tags) WHERE lower(value) = lower(?))`, tag)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// MarkContactUsed zählt die Verwendung als Empfänger (für die Sortierung).
func (s *Store) MarkContactUsed(ctx context.Context, id int64) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE contacts SET use_count = use_count + 1,
		last_used_at = strftime('%Y-%m-%dT%H:%M:%SZ','now') WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Duplicates findet Kontakte mit derselben Anschrift (abweichende Schreibweise
// wie "Str." / "Straße" oder Umlaute werden toleriert).
func (s *Store) Duplicates(ctx context.Context, c contact.Contact) ([]contact.Contact, error) {
	c.Normalize()
	rows, err := s.DB.QueryContext(ctx, `SELECT `+contactCols+` FROM contacts
		WHERE dedupe_key = ? AND id != ? LIMIT 10`, c.DedupeKey(), c.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []contact.Contact{}
	for rows.Next() {
		d, err := scanContact(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ImportResult fasst einen Import zusammen.
type ImportResult struct {
	Imported   int      `json:"imported"`
	Duplicates int      `json:"duplicates"`
	Invalid    []string `json:"invalid"`
}

// ImportContacts übernimmt neue Kontakte; Dubletten werden übersprungen.
func (s *Store) ImportContacts(ctx context.Context, cs []contact.Contact) (ImportResult, error) {
	res := ImportResult{Invalid: []string{}}
	for _, c := range cs {
		c.ID = 0
		c.Normalize()
		if err := c.Validate(); err != nil {
			res.Invalid = append(res.Invalid, c.DisplayName()+": "+err.Error())
			continue
		}
		dups, err := s.Duplicates(ctx, c)
		if err != nil {
			return res, err
		}
		if len(dups) > 0 {
			res.Duplicates++
			continue
		}
		if err := s.SaveContact(ctx, &c); err != nil {
			return res, err
		}
		res.Imported++
	}
	return res, nil
}

// Tags liefert alle verwendeten Tags mit Anzahl.
func (s *Store) Tags(ctx context.Context) (map[string]int, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT value, count(*) FROM contacts, json_each(contacts.tags) GROUP BY lower(value) ORDER BY value COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var t string
		var n int
		if err := rows.Scan(&t, &n); err != nil {
			return nil, err
		}
		out[t] = n
	}
	return out, rows.Err()
}

// ValidationError kennzeichnet fehlerhafte Eingaben (HTTP 422).
type ValidationError struct{ Err error }

func (e *ValidationError) Error() string { return e.Err.Error() }
func (e *ValidationError) Unwrap() error { return e.Err }

func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
