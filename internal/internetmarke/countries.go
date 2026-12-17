package internetmarke

import (
	_ "embed"
	"strings"

	"briefwerk/internal/contact"
)

// countries.csv ist die Länderliste der Post aus dem DHL Developer Portal
// (countries_ppl_v610.csv, nach UTF-8 umgewandelt): Name;ISO-3;Kennzeichen.
//
//go:embed countries.csv
var countriesCSV string

var countryCodes = func() map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(countriesCSV, "\n") {
		f := strings.Split(strings.TrimSpace(line), ";")
		if len(f) != 3 {
			continue
		}
		key := contact.Fold(f[0])
		if _, ok := m[key]; !ok {
			m[key] = f[1]
		}
		m[contact.Fold(f[1])] = f[1]
	}
	return m
}()

// CountryCode liefert den ISO-3-Code zu einem Ländernamen der Postliste
// (z. B. "POLEN" → "POL") oder zu einem ISO-3-Code. Leer = Deutschland.
func CountryCode(name string) (string, bool) {
	if strings.TrimSpace(name) == "" {
		return "DEU", true
	}
	switch contact.Fold(strings.TrimSpace(name)) {
	case "d", "de", "germany", "bundesrepublik deutschland":
		return "DEU", true // wie contact.isDomestic
	}
	code, ok := countryCodes[contact.Fold(strings.TrimSpace(name))]
	return code, ok
}
