// Package contact enthält das Adressbuch-Modell und die Regeln für
// Anschrift und Anrede nach DIN 5008.
package contact

import (
	"errors"
	"strings"
	"unicode"
)

// Anrede-Arten.
const (
	Frau    = "frau"
	Herr    = "herr"
	Divers  = "divers"
	Familie = "familie" // Familie Müller
	Paar    = "paar"    // Herr und Frau Müller
	None    = ""        // keine Person (z. B. nur Firma) oder unbekannt
)

type Contact struct {
	ID           int64             `json:"id"`
	Salutation   string            `json:"salutation"`
	Title        string            `json:"title"`
	FirstName    string            `json:"first_name"`
	LastName     string            `json:"last_name"`
	Company      string            `json:"company"`
	Department   string            `json:"department"`
	AddressExtra string            `json:"address_extra"`
	Street       string            `json:"street"`
	Postcode     string            `json:"postcode"`
	City         string            `json:"city"`
	Country      string            `json:"country"`
	Email        string            `json:"email"`
	Phone        string            `json:"phone"`
	Notes        string            `json:"notes"`
	Tags         []string          `json:"tags"`
	Fields       map[string]string `json:"fields"`
	// PreferredTemplateID: Vorlage, die bei diesem Empfänger vorgeschlagen wird.
	PreferredTemplateID *int64  `json:"preferred_template_id"`
	UseCount            int     `json:"use_count"`
	LastUsedAt          *string `json:"last_used_at"`
	CreatedAt           string  `json:"created_at,omitempty"`
	UpdatedAt           string  `json:"updated_at,omitempty"`
}

// Normalize trimmt alle Felder und vereinheitlicht Anrede, Tags und Land.
func (c *Contact) Normalize() {
	for _, p := range []*string{&c.Title, &c.FirstName, &c.LastName, &c.Company, &c.Department,
		&c.AddressExtra, &c.Street, &c.Postcode, &c.City, &c.Country, &c.Email, &c.Phone} {
		*p = strings.Join(strings.Fields(*p), " ")
	}
	c.Notes = strings.TrimSpace(c.Notes)
	c.Salutation = strings.ToLower(strings.TrimSpace(c.Salutation))
	switch c.Salutation {
	case "f", "w", "frau":
		c.Salutation = Frau
	case "m", "herr":
		c.Salutation = Herr
	case "d", "x", "o", "divers":
		c.Salutation = Divers
	case "familie", "fam", "fam.":
		c.Salutation = Familie
	case "paar", "herr und frau", "herrn und frau", "frau und herr", "herr & frau", "ehepaar", "eheleute":
		c.Salutation = Paar
	default:
		c.Salutation = None
	}
	if isDomestic(c.Country) {
		c.Country = ""
	}
	seen := map[string]bool{}
	tags := []string{}
	for _, t := range c.Tags {
		t = strings.TrimSpace(t)
		if k := strings.ToLower(t); t != "" && !seen[k] {
			seen[k] = true
			tags = append(tags, t)
		}
	}
	c.Tags = tags
	if c.Fields == nil {
		c.Fields = map[string]string{}
	}
	for k, v := range c.Fields {
		nk, nv := strings.TrimSpace(k), strings.TrimSpace(v)
		delete(c.Fields, k)
		if nk != "" && nv != "" {
			c.Fields[nk] = nv
		}
	}
}

// Validate prüft, ob ein Kontakt als Empfänger taugt.
func (c *Contact) Validate() error {
	var errs []error
	if c.LastName == "" && c.Company == "" {
		errs = append(errs, errors.New("Nachname oder Firma angeben"))
	}
	if c.Salutation != None && c.LastName == "" {
		errs = append(errs, errors.New("zur Anrede gehört ein Nachname"))
	}
	if n := len(c.AddressLines()); n > 6 {
		errs = append(errs, errors.New("die Anschrift ergibt mehr als 6 Zeilen (DIN 5008)"))
	}
	return errors.Join(errs...)
}

// PersonLine ergibt z. B. "Frau Dr. Anna Beispiel" (DIN 5008: Anrede, Titel
// und Name in einer Zeile).
func (c *Contact) PersonLine() string {
	if c.LastName == "" && c.FirstName == "" {
		return ""
	}
	parts := []string{}
	switch c.Salutation {
	case Frau:
		parts = append(parts, "Frau")
	case Herr:
		parts = append(parts, "Herr")
	case Familie, Paar:
		parts = append(parts, salutationLabel(c.Salutation))
	}
	return strings.Join(append(parts, nonEmpty(c.Title, c.FirstName, c.LastName)...), " ")
}

// AddressLines baut die Anschriftzone (höchstens 6 Zeilen) nach DIN 5008.
func (c *Contact) AddressLines() []string {
	lines := nonEmpty(c.Company, c.Department, c.PersonLine(), c.AddressExtra, c.Street,
		strings.TrimSpace(c.Postcode+" "+c.City))
	if c.Country != "" {
		lines = append(lines, strings.ToUpper(c.Country))
	}
	return lines
}

// LetterSalutation liefert die Briefanrede.
func (c *Contact) LetterSalutation() string {
	name := strings.Join(nonEmpty(c.Title, c.LastName), " ")
	switch {
	case c.Salutation == Frau && c.LastName != "":
		return "Sehr geehrte Frau " + name + ","
	case c.Salutation == Herr && c.LastName != "":
		return "Sehr geehrter Herr " + name + ","
	case c.Salutation == Familie && c.LastName != "":
		return "Sehr geehrte Familie " + name + ","
	case c.Salutation == Paar && c.LastName != "":
		return "Sehr geehrter Herr " + name + ", sehr geehrte Frau " + name + ","
	case c.LastName != "" && c.Salutation == Divers:
		return "Guten Tag " + strings.Join(nonEmpty(c.FirstName, c.LastName), " ") + ","
	}
	return "Sehr geehrte Damen und Herren,"
}

// DisplayName für Listen und Suchtreffer.
func (c *Contact) DisplayName() string {
	person := c.DisplayNameNoCompany()
	switch {
	case person != "" && c.Company != "":
		return person + " (" + c.Company + ")"
	case person != "":
		return person
	}
	return c.Company
}

// SearchText ist der normalisierte Text, in dem gesucht wird.
func (c *Contact) SearchText() string {
	parts := nonEmpty(c.Title, c.FirstName, c.LastName, c.Company, c.Department, c.Street,
		c.Postcode, c.City, c.Country, c.Email, c.Phone)
	parts = append(parts, c.Tags...)
	if c.Salutation == Familie || c.Salutation == Paar {
		parts = append(parts, salutationLabel(c.Salutation))
	}
	for k, v := range c.Fields {
		parts = append(parts, k, v)
	}
	return Fold(strings.Join(parts, " "))
}

// DedupeKey erkennt dieselbe Anschrift trotz abweichender Schreibweise.
func (c *Contact) DedupeKey() string {
	who := c.LastName + " " + c.FirstName
	if strings.TrimSpace(who) == "" {
		who = c.Company
	}
	street := Fold(c.Street)
	for _, r := range []struct{ old, new string }{{"strasse", "str"}, {"str.", "str"}} {
		street = strings.ReplaceAll(street, r.old, r.new)
	}
	key := Fold(who) + "|" + street + "|" + Fold(c.Postcode)
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '|' {
			return r
		}
		return -1
	}, key)
}

// Fold: Kleinbuchstaben, Umlaute ausgeschrieben, Akzente entfernt.
func Fold(s string) string {
	s = strings.ToLower(s)
	return strings.NewReplacer(
		"ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss",
		"é", "e", "è", "e", "ê", "e", "á", "a", "à", "a", "â", "a",
		"ó", "o", "ò", "o", "ô", "o", "í", "i", "ì", "i", "ú", "u", "ù", "u",
		"ç", "c", "ñ", "n", "ø", "o", "å", "a", "æ", "ae", "š", "s", "ž", "z", "č", "c",
	).Replace(s)
}

func isDomestic(country string) bool {
	switch Fold(strings.TrimSpace(country)) {
	case "", "de", "deu", "d", "deutschland", "germany", "bundesrepublik deutschland":
		return true
	}
	return false
}

func nonEmpty(values ...string) []string {
	out := []string{}
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}
