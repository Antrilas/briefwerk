package contact

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"sort"
	"strings"
)

// CSV-Spalten (deutsch, Semikolon-getrennt wie bei Excel in deutscher Einstellung).
var csvHeader = []string{
	"Anrede", "Titel", "Vorname", "Nachname", "Firma", "Abteilung", "Adresszusatz",
	"Straße", "PLZ", "Ort", "Land", "E-Mail", "Telefon", "Notizen", "Tags",
}

// Eigene Felder werden als zusätzliche Spalten "Feld: <Name>" ausgegeben.
const csvFieldPrefix = "Feld: "

func WriteCSV(w io.Writer, contacts []Contact) error {
	// BOM, damit Excel UTF-8 erkennt
	if _, err := io.WriteString(w, "\ufeff"); err != nil {
		return err
	}
	fieldSet := map[string]bool{}
	for _, c := range contacts {
		for k := range c.Fields {
			fieldSet[k] = true
		}
	}
	fields := make([]string, 0, len(fieldSet))
	for k := range fieldSet {
		fields = append(fields, k)
	}
	sort.Strings(fields)

	cw := csv.NewWriter(w)
	cw.Comma = ';'
	cw.UseCRLF = true
	header := append([]string{}, csvHeader...)
	for _, f := range fields {
		header = append(header, csvFieldPrefix+f)
	}
	if err := cw.Write(header); err != nil {
		return err
	}
	for _, c := range contacts {
		row := []string{
			salutationLabel(c.Salutation), c.Title, c.FirstName, c.LastName, c.Company, c.Department,
			c.AddressExtra, c.Street, c.Postcode, c.City, c.Country, c.Email, c.Phone, c.Notes,
			strings.Join(c.Tags, "; "),
		}
		for _, f := range fields {
			row = append(row, c.Fields[f])
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// ReadCSV liest Kontakte. Trennzeichen (; oder ,) wird erkannt, Spalten werden
// über die Kopfzeile zugeordnet (Groß-/Kleinschreibung egal, einige Synonyme).
func ReadCSV(r io.Reader) ([]Contact, error) {
	br := bufio.NewReader(r)
	head, _ := br.Peek(4096)
	head = bytes.TrimPrefix(head, []byte("\ufeff"))
	firstLine, _, _ := bytes.Cut(head, []byte("\n"))
	comma := ';'
	if bytes.Count(firstLine, []byte(",")) > bytes.Count(firstLine, []byte(";")) {
		comma = ','
	}
	if bom, _ := br.Peek(3); bytes.Equal(bom, []byte("\ufeff")) {
		br.Discard(3)
	}
	cr := csv.NewReader(br)
	cr.Comma = comma
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	header, err := cr.Read()
	if err != nil {
		return nil, fmt.Errorf("CSV-Kopfzeile: %w", err)
	}
	cols := map[string]int{}
	fieldCols := map[int]string{}
	for i, h := range header {
		h = strings.TrimSpace(h)
		if strings.HasPrefix(h, csvFieldPrefix) {
			fieldCols[i] = strings.TrimPrefix(h, csvFieldPrefix)
			continue
		}
		if key, ok := csvAliases[Fold(h)]; ok {
			cols[key] = i
		}
	}
	if _, ok := cols["nachname"]; !ok {
		if _, ok := cols["firma"]; !ok {
			return nil, fmt.Errorf("CSV braucht mindestens eine Spalte „Nachname“ oder „Firma“")
		}
	}
	var out []Contact
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return out, err
		}
		get := func(k string) string {
			if i, ok := cols[k]; ok && i < len(rec) {
				return rec[i]
			}
			return ""
		}
		c := Contact{
			Salutation: get("anrede"), Title: get("titel"), FirstName: get("vorname"), LastName: get("nachname"),
			Company: get("firma"), Department: get("abteilung"), AddressExtra: get("adresszusatz"),
			Street: get("strasse"), Postcode: get("plz"), City: get("ort"), Country: get("land"),
			Email: get("email"), Phone: get("telefon"), Notes: get("notizen"),
			Tags:   strings.FieldsFunc(get("tags"), func(r rune) bool { return r == ';' || r == ',' }),
			Fields: map[string]string{},
		}
		for i, name := range fieldCols {
			if i < len(rec) {
				c.Fields[name] = rec[i]
			}
		}
		c.Normalize()
		if c.LastName == "" && c.Company == "" {
			continue // Leerzeile
		}
		out = append(out, c)
	}
	return out, nil
}

var csvAliases = map[string]string{
	"anrede": "anrede", "salutation": "anrede", "geschlecht": "anrede",
	"titel": "titel", "title": "titel",
	"vorname": "vorname", "first name": "vorname", "firstname": "vorname",
	"nachname": "nachname", "name": "nachname", "last name": "nachname", "lastname": "nachname",
	"firma": "firma", "unternehmen": "firma", "company": "firma", "organisation": "firma",
	"abteilung": "abteilung", "department": "abteilung",
	"adresszusatz": "adresszusatz", "zusatz": "adresszusatz",
	"strasse": "strasse", "street": "strasse", "strasse und hausnummer": "strasse", "adresse": "strasse",
	"plz": "plz", "postleitzahl": "plz", "zip": "plz", "postal code": "plz",
	"ort": "ort", "stadt": "ort", "city": "ort",
	"land": "land", "country": "land",
	"e-mail": "email", "email": "email", "mail": "email",
	"telefon": "telefon", "phone": "telefon", "tel": "telefon",
	"notizen": "notizen", "notiz": "notizen", "notes": "notizen", "bemerkung": "notizen",
	"tags": "tags", "gruppen": "tags", "kategorien": "tags",
}

func salutationLabel(s string) string {
	switch s {
	case Frau:
		return "Frau"
	case Herr:
		return "Herr"
	case Divers:
		return "divers"
	case Familie:
		return "Familie"
	case Paar:
		return "Herr und Frau"
	}
	return ""
}
