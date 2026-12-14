package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"briefwerk/internal/placeholder"
)

// FieldConfig legt fest, wie ein Briefbaustein in einer Vorlage erscheint.
type FieldConfig struct {
	Visible  bool   `json:"visible"`
	Required bool   `json:"required"`
	Locked   bool   `json:"locked"` // Standardwert kann im Brief nicht geändert werden
	Default  string `json:"default"`
	Label    string `json:"label"` // eigene Bezeichnung im Formular; leer = Standard
}

// CustomField ist ein zusätzliches Feld im Infoblock bzw. in der
// Bezugszeichenzeile, z. B. "Kundennummer".
type CustomField struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Default  string `json:"default"`
	Required bool   `json:"required"`
}

// Template ist eine Briefvorlage ("Privat", "Geschäftlich 1", …).
type Template struct {
	ID              int64                  `json:"id"`
	Name            string                 `json:"name"`
	Sort            int                    `json:"sort"`
	Layout          string                 `json:"layout"`
	Form            string                 `json:"form"`
	Marks           bool                   `json:"marks"`
	FooterEveryPage bool                   `json:"footer_every_page"`
	RefStyle        string                 `json:"ref_style"`   // block | line
	OutputMode      string                 `json:"output_mode"` // flat | source | both
	Paperless       bool                   `json:"paperless"`   // „An Paperless senden“ vorausgewählt
	SenderID        *int64                 `json:"sender_id"`
	Fields          map[string]FieldConfig `json:"fields"`
	CustomFields    []CustomField          `json:"custom_fields"`
	CreatedAt       string                 `json:"created_at,omitempty"`
	UpdatedAt       string                 `json:"updated_at,omitempty"`
}

// FieldSpec beschreibt einen konfigurierbaren Briefbaustein.
type FieldSpec struct {
	Key   string      `json:"key"`
	Label string      `json:"label"`
	Info  bool        `json:"info"` // erscheint im Infoblock / in der Bezugszeichenzeile
	Multi bool        `json:"multi"`
	Def   FieldConfig `json:"default"`
}

// FieldSpecs sind alle Bausteine in Formular-Reihenfolge.
var FieldSpecs = []FieldSpec{
	{Key: "notes", Label: "Vermerk (Einschreiben, Persönlich …)", Multi: true, Def: FieldConfig{Visible: true}},
	{Key: "your_ref", Label: "Ihr Zeichen", Info: true, Def: FieldConfig{Visible: true}},
	{Key: "your_date", Label: "Ihre Nachricht vom", Info: true, Def: FieldConfig{Visible: true}},
	{Key: "our_ref", Label: "Unser Zeichen", Info: true, Def: FieldConfig{Visible: true}},
	{Key: "our_date", Label: "Unsere Nachricht vom", Info: true, Def: FieldConfig{}},
	{Key: "contact", Label: "Kontaktangaben des Absenders", Info: true, Def: FieldConfig{Visible: true}},
	{Key: "subject", Label: "Betreff", Def: FieldConfig{Visible: true, Required: true}},
	{Key: "salutation", Label: "Anrede", Def: FieldConfig{Visible: true, Default: "{{empfaenger.anrede}}"}},
	{Key: "body", Label: "Text", Multi: true, Def: FieldConfig{Visible: true}},
	{Key: "closing", Label: "Grußformel", Def: FieldConfig{Visible: true, Default: "Mit freundlichen Grüßen"}},
	{Key: "enclosures", Label: "Anlagen", Multi: true, Def: FieldConfig{Visible: true}},
	{Key: "copies", Label: "Verteiler", Multi: true, Def: FieldConfig{}},
}

func fieldSpec(key string) (FieldSpec, bool) {
	for _, f := range FieldSpecs {
		if f.Key == key {
			return f, true
		}
	}
	return FieldSpec{}, false
}

// LayoutName: Name eines eingebauten oder eigenen Layouts (Ordnername).
var LayoutName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,40}$`)

const maxCustomFields = 8

func (t *Template) normalize() error {
	t.Name = strings.TrimSpace(t.Name)
	t.Layout = strings.ToLower(strings.TrimSpace(t.Layout))
	if t.Layout == "" {
		t.Layout = "din5008"
	}
	t.Form = strings.ToUpper(strings.TrimSpace(t.Form))
	if t.Form == "" {
		t.Form = "B"
	}
	if t.RefStyle == "" {
		t.RefStyle = "block"
	}
	if t.OutputMode == "" {
		t.OutputMode = "flat"
	}
	fields := map[string]FieldConfig{}
	for _, spec := range FieldSpecs {
		fc, ok := t.Fields[spec.Key]
		if !ok {
			fc = spec.Def
		}
		fc.Label = strings.TrimSpace(fc.Label)
		if spec.Key == "body" || spec.Key == "subject" {
			fc.Visible = true // ohne Betreff und Text kein Brief
		}
		if spec.Key == "contact" {
			fc.Required, fc.Locked, fc.Default = false, false, ""
		}
		if !spec.Multi {
			fc.Default = strings.TrimSpace(fc.Default)
		}
		fields[spec.Key] = fc
	}
	t.Fields = fields

	var errs []error
	if t.Name == "" {
		errs = append(errs, errors.New("Name der Vorlage fehlt"))
	}
	if !LayoutName.MatchString(t.Layout) {
		errs = append(errs, fmt.Errorf("ungültiger Layoutname %q", t.Layout))
	}
	if t.Form != "A" && t.Form != "B" {
		errs = append(errs, fmt.Errorf("Form %q unbekannt (erlaubt: A, B)", t.Form))
	}
	if t.RefStyle != "block" && t.RefStyle != "line" {
		errs = append(errs, fmt.Errorf("Bezugszeichen-Stil %q unbekannt", t.RefStyle))
	}
	if t.OutputMode != "flat" && t.OutputMode != "source" && t.OutputMode != "both" {
		errs = append(errs, fmt.Errorf("Ausgabe-Modus %q unbekannt", t.OutputMode))
	}

	custom := []CustomField{}
	seen := map[string]bool{}
	for _, f := range t.CustomFields {
		f.Label = strings.TrimSpace(f.Label)
		f.Default = strings.TrimSpace(f.Default)
		if f.Label == "" {
			continue
		}
		f.Key = placeholder.Key(f.Label)
		if _, builtin := fieldSpec(f.Key); builtin || f.Key == "" || seen[f.Key] {
			errs = append(errs, fmt.Errorf("Feld %q ist doppelt", f.Label))
			continue
		}
		seen[f.Key] = true
		custom = append(custom, f)
	}
	if len(custom) > maxCustomFields {
		errs = append(errs, fmt.Errorf("höchstens %d eigene Felder", maxCustomFields))
	}
	t.CustomFields = custom
	if err := errors.Join(errs...); err != nil {
		return &ValidationError{err}
	}
	return nil
}

const templateCols = `id, name, sort, layout, form, marks, footer_every_page, ref_style, output_mode, paperless,
	sender_id, fields, custom_fields, created_at, updated_at`

func scanTemplate(row interface{ Scan(...any) error }) (Template, error) {
	var t Template
	var fields, custom string
	err := row.Scan(&t.ID, &t.Name, &t.Sort, &t.Layout, &t.Form, &t.Marks, &t.FooterEveryPage,
		&t.RefStyle, &t.OutputMode, &t.Paperless, &t.SenderID, &fields, &custom, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNotFound
	}
	if err != nil {
		return t, err
	}
	json.Unmarshal([]byte(fields), &t.Fields)
	json.Unmarshal([]byte(custom), &t.CustomFields)
	t.normalize() // fehlende (neue) Bausteine ergänzen
	return t, nil
}

func (s *Store) Templates(ctx context.Context) ([]Template, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+templateCols+` FROM templates ORDER BY sort, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Template{}
	for rows.Next() {
		t, err := scanTemplate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) Template(ctx context.Context, id int64) (Template, error) {
	return scanTemplate(s.DB.QueryRowContext(ctx, `SELECT `+templateCols+` FROM templates WHERE id = ?`, id))
}

// SaveTemplate legt an (ID 0) oder aktualisiert.
func (s *Store) SaveTemplate(ctx context.Context, t *Template) error {
	if err := t.normalize(); err != nil {
		return err
	}
	if t.SenderID != nil {
		if _, err := s.Sender(ctx, *t.SenderID); errors.Is(err, ErrNotFound) {
			t.SenderID = nil
		}
	}
	fields, _ := json.Marshal(t.Fields)
	custom, _ := json.Marshal(t.CustomFields)
	vals := []any{t.Name, t.Layout, t.Form, t.Marks, t.FooterEveryPage, t.RefStyle, t.OutputMode, t.Paperless,
		t.SenderID, string(fields), string(custom)}
	if t.ID == 0 {
		res, err := s.DB.ExecContext(ctx, `INSERT INTO templates (name, layout, form, marks,
			footer_every_page, ref_style, output_mode, paperless, sender_id, fields, custom_fields, sort)
			VALUES (?,?,?,?,?,?,?,?,?,?,?, (SELECT coalesce(max(sort), 0) + 1 FROM templates))`, vals...)
		if err != nil {
			return err
		}
		t.ID, _ = res.LastInsertId()
	} else {
		res, err := s.DB.ExecContext(ctx, `UPDATE templates SET name=?, layout=?, form=?, marks=?,
			footer_every_page=?, ref_style=?, output_mode=?, paperless=?, sender_id=?, fields=?, custom_fields=?,
			updated_at=strftime('%Y-%m-%dT%H:%M:%SZ','now') WHERE id=?`, append(vals, t.ID)...)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
	}
	saved, err := s.Template(ctx, t.ID)
	if err == nil {
		*t = saved
	}
	return err
}

// DeleteTemplate löscht eine Vorlage; die letzte bleibt immer erhalten.
func (s *Store) DeleteTemplate(ctx context.Context, id int64) error {
	var n int
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM templates`).Scan(&n); err != nil {
		return err
	}
	if _, err := s.Template(ctx, id); err != nil {
		return err
	}
	if n <= 1 {
		return &ValidationError{errors.New("die letzte Vorlage kann nicht gelöscht werden")}
	}
	_, err := s.DB.ExecContext(ctx, `DELETE FROM templates WHERE id = ?`, id)
	return err
}

// OrderTemplates setzt die Reihenfolge (IDs in gewünschter Folge).
func (s *Store) OrderTemplates(ctx context.Context, ids []int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE templates SET sort = ? WHERE id = ?`, i+1, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// --- Export / Import ---------------------------------------------------------

// TemplateExport ist das Dateiformat für den Austausch von Vorlagen. Der
// Absender wird über seine Bezeichnung zugeordnet, nicht über die ID.
type TemplateExport struct {
	Format    string           `json:"format"`
	Version   int              `json:"version"`
	Templates []ExportTemplate `json:"templates"`
}

type ExportTemplate struct {
	Template
	SenderLabel string `json:"sender_label,omitempty"`
}

const templateFormat = "briefwerk-vorlagen"

func (s *Store) ExportTemplates(ctx context.Context) (TemplateExport, error) {
	ts, err := s.Templates(ctx)
	if err != nil {
		return TemplateExport{}, err
	}
	senders, err := s.Senders(ctx)
	if err != nil {
		return TemplateExport{}, err
	}
	out := TemplateExport{Format: templateFormat, Version: 1, Templates: []ExportTemplate{}}
	for _, t := range ts {
		e := ExportTemplate{Template: t}
		for _, p := range senders {
			if t.SenderID != nil && p.ID == *t.SenderID {
				e.SenderLabel = p.Label
			}
		}
		e.ID, e.SenderID, e.CreatedAt, e.UpdatedAt = 0, nil, "", ""
		out.Templates = append(out.Templates, e)
	}
	return out, nil
}

// ImportTemplates legt alle Vorlagen der Datei neu an. Gleichnamige erhalten
// einen Zusatz, z. B. "Privat (2)".
func (s *Store) ImportTemplates(ctx context.Context, data []byte) ([]Template, error) {
	var in TemplateExport
	if err := json.Unmarshal(data, &in); err != nil {
		return nil, &ValidationError{fmt.Errorf("keine gültige Vorlagen-Datei: %w", err)}
	}
	if in.Format != templateFormat {
		return nil, &ValidationError{fmt.Errorf("keine Briefwerk-Vorlagen-Datei (format %q)", in.Format)}
	}
	existing, err := s.Templates(ctx)
	if err != nil {
		return nil, err
	}
	senders, err := s.Senders(ctx)
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, t := range existing {
		names[strings.ToLower(t.Name)] = true
	}
	// Erst alles prüfen, dann speichern: ungültige Dateien ändern nichts.
	var out []Template
	for _, e := range in.Templates {
		t := e.Template
		t.ID, t.SenderID = 0, nil
		for _, p := range senders {
			if e.SenderLabel != "" && strings.EqualFold(p.Label, e.SenderLabel) {
				id := p.ID
				t.SenderID = &id
			}
		}
		if err := t.normalize(); err != nil {
			return nil, &ValidationError{fmt.Errorf("Vorlage %q: %w", e.Name, err)}
		}
		base, name := t.Name, t.Name
		for i := 2; names[strings.ToLower(name)]; i++ {
			name = fmt.Sprintf("%s (%d)", base, i)
		}
		names[strings.ToLower(name)] = true
		t.Name = name
		out = append(out, t)
	}
	for i := range out {
		if err := s.SaveTemplate(ctx, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}
