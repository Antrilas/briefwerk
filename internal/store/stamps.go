package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// PostalAddress ist eine Anschrift in Feldern, wie die Post sie braucht.
type PostalAddress struct {
	Name           string `json:"name"`
	AdditionalName string `json:"additional_name"`
	Street         string `json:"street"`
	Extra          string `json:"extra"`
	Postcode       string `json:"postcode"`
	City           string `json:"city"`
	Country        string `json:"country"` // ISO-3, z. B. DEU
}

func (a *PostalAddress) Normalize() {
	for _, f := range []*string{&a.Name, &a.AdditionalName, &a.Street, &a.Extra, &a.Postcode, &a.City, &a.Country} {
		*f = strings.TrimSpace(*f)
	}
	a.Country = strings.ToUpper(a.Country)
	if (PostalAddress{Country: a.Country}) == *a {
		a.Country = "" // nur das vorbelegte Land: keine Anschrift
	}
}

// Empty: keine Angaben.
func (a PostalAddress) Empty() bool { return a == PostalAddress{} }

// Stamp ist eine gekaufte Marke.
type Stamp struct {
	ID           int64           `json:"id"`
	CreatedAt    string          `json:"created_at"`
	ArchiveID    *int64          `json:"archive_id"` // zuletzt damit erzeugte Fassung
	LetterID     *int64          `json:"letter_id"`  // zugeordneter Brief
	Contact      json.RawMessage `json:"contact"`    // Empfänger als Kontakt (null bei alten Marken)
	ShopOrderID  string          `json:"shop_order_id"`
	VoucherID    string          `json:"voucher_id"`
	TrackID      string          `json:"track_id,omitempty"`
	ProductCode  int             `json:"product_code"`
	ProductName  string          `json:"product_name"`
	PriceCents   int             `json:"price_cents"`
	Receiver     PostalAddress   `json:"receiver"`
	RefundID     string          `json:"refund_id,omitempty"`
	RefundStatus string          `json:"refund_status"`
	RefundAt     *string         `json:"refund_at"`
	Prints       []StampPrint    `json:"prints"`
	PNG          []byte          `json:"-"`
}

// StampPrint ist eine Ausgabe eines PDFs mit der Marke.
type StampPrint struct {
	PrintedAt string `json:"printed_at"`
	Reprint   bool   `json:"reprint"`
}

// AddStamp speichert eine gekaufte Marke (vor dem Erzeugen des Briefes).
func (s *Store) AddStamp(ctx context.Context, st *Stamp) error {
	if st.PNG == nil {
		st.PNG = []byte{} // Download fehlgeschlagen: Kauf trotzdem festhalten
	}
	st.Receiver.Normalize()
	rcv, _ := json.Marshal(st.Receiver)
	if len(st.Contact) == 0 {
		st.Contact = json.RawMessage("null")
	}
	return s.DB.QueryRowContext(ctx, `INSERT INTO stamps (shop_order_id, voucher_id, track_id, product_code,
		product_name, price_cents, receiver, contact, letter_id, png) VALUES (?,?,?,?,?,?,?,?,?,?) RETURNING id, created_at`,
		st.ShopOrderID, st.VoucherID, st.TrackID, st.ProductCode, st.ProductName, st.PriceCents, string(rcv),
		string(st.Contact), st.LetterID, st.PNG).
		Scan(&st.ID, &st.CreatedAt)
}

const stampCols = `id, created_at, archive_id, letter_id, contact, shop_order_id, voucher_id, track_id, product_code,
	product_name, price_cents, receiver, refund_id, refund_status, refund_at`

func scanStamp(row interface{ Scan(...any) error }, extra ...any) (Stamp, error) {
	var st Stamp
	var rcv, cont string
	err := row.Scan(append([]any{&st.ID, &st.CreatedAt, &st.ArchiveID, &st.LetterID, &cont, &st.ShopOrderID, &st.VoucherID, &st.TrackID,
		&st.ProductCode, &st.ProductName, &st.PriceCents, &rcv, &st.RefundID, &st.RefundStatus, &st.RefundAt}, extra...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return st, ErrNotFound
	}
	json.Unmarshal([]byte(rcv), &st.Receiver)
	st.Contact = json.RawMessage(cont)
	if cont == "" {
		st.Contact = json.RawMessage("null")
	}
	st.Prints = []StampPrint{}
	return st, err
}

// Stamp liefert eine Marke samt Bild und Druckvermerken.
func (s *Store) Stamp(ctx context.Context, id int64) (Stamp, error) {
	var png []byte
	st, err := scanStamp(s.DB.QueryRowContext(ctx, `SELECT `+stampCols+`, png FROM stamps WHERE id = ?`, id), &png)
	if err != nil {
		return st, err
	}
	st.PNG = png
	return st, s.addPrints(ctx, []*Stamp{&st})
}

// Stamps liefert die letzten limit Marken ohne Bild, neueste zuerst.
func (s *Store) Stamps(ctx context.Context, limit int) ([]Stamp, error) {
	return s.stampsWhere(ctx, `1=1 ORDER BY id DESC LIMIT ?`, limit)
}

// stampsWhere: Marken ohne Bild nach einer Bedingung.
func (s *Store) stampsWhere(ctx context.Context, cond string, args ...any) ([]Stamp, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+stampCols+` FROM stamps WHERE `+cond, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Stamp{}
	for rows.Next() {
		st, err := scanStamp(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	ptrs := make([]*Stamp, len(out))
	for i := range out {
		ptrs[i] = &out[i]
	}
	return out, s.addPrints(ctx, ptrs)
}

func (s *Store) addPrints(ctx context.Context, sts []*Stamp) error {
	for _, st := range sts {
		rows, err := s.DB.QueryContext(ctx, `SELECT printed_at, reprint FROM stamp_prints WHERE stamp_id = ? ORDER BY id`, st.ID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var p StampPrint
			if err := rows.Scan(&p.PrintedAt, &p.Reprint); err != nil {
				rows.Close()
				return err
			}
			st.Prints = append(st.Prints, p)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}
	return nil
}

// LinkStamp ordnet eine Marke dem Archiveintrag zu, auf dem sie gedruckt ist.
func (s *Store) LinkStamp(ctx context.Context, stampID, archiveID int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE stamps SET archive_id = ? WHERE id = ?`, archiveID, stampID)
	return err
}

// AttachStamp ordnet eine Marke einem Brief zu (nil: Zuordnung lösen).
func (s *Store) AttachStamp(ctx context.Context, stampID int64, letterID *int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE stamps SET letter_id = ? WHERE id = ?`, letterID, stampID)
	return err
}

// AddStampPrint vermerkt eine Ausgabe (erster Druck oder Nachdruck).
func (s *Store) AddStampPrint(ctx context.Context, stampID int64, reprint bool) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO stamp_prints (stamp_id, reprint) VALUES (?, ?)`, stampID, reprint)
	return err
}

// SpentCents: Summe der nicht erstatteten Marken seit since (UTC, RFC 3339).
func (s *Store) SpentCents(ctx context.Context, since string) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(price_cents),0) FROM stamps
		WHERE created_at >= ? AND refund_status <> 'refunded'`, since).Scan(&n)
	return n, err
}

// SetStampRefund trägt Antrag bzw. Ergebnis einer Erstattung ein.
func (s *Store) SetStampRefund(ctx context.Context, id int64, refundID, status string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE stamps SET refund_id = ?, refund_status = ?,
		refund_at = strftime('%Y-%m-%dT%H:%M:%SZ','now') WHERE id = ?`, refundID, status, id)
	return err
}
