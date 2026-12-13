package contact

import (
	"strings"

	"briefwerk/internal/placeholder"
)

// Placeholders liefert die Werte für {{empfaenger.…}}. Eigene Felder
// erscheinen unter ihrem vereinheitlichten Namen, z. B. {{empfaenger.kundennummer}}.
func (c *Contact) Placeholders() map[string]string {
	m := map[string]string{}
	for k, v := range c.Fields {
		if k := placeholder.Key(k); k != "" {
			m[k] = v
		}
	}
	name := strings.Join(nonEmpty(c.Title, c.FirstName, c.LastName), " ")
	if name == "" {
		name = c.Company
	}
	for k, v := range map[string]string{
		"anrede":    c.LetterSalutation(),
		"name":      name,
		"person":    c.PersonLine(),
		"vorname":   c.FirstName,
		"nachname":  c.LastName,
		"titel":     c.Title,
		"firma":     c.Company,
		"abteilung": c.Department,
		"strasse":   c.Street,
		"plz":       c.Postcode,
		"ort":       c.City,
		"land":      c.Country,
		"email":     c.Email,
		"telefon":   c.Phone,
	} {
		m[k] = v
	}
	return placeholder.With(nil, "empfaenger", m)
}
