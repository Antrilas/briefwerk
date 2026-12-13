package contact

import (
	"reflect"
	"testing"
)

func TestAddressLinesAndSalutation(t *testing.T) {
	cases := []struct {
		name  string
		c     Contact
		lines []string
		salut string
	}{
		{
			name:  "Privatperson",
			c:     Contact{Salutation: "frau", Title: "Dr.", FirstName: "Anna", LastName: "Beispiel", Street: "Hauptstraße 1", Postcode: "54321", City: "Beispielstadt"},
			lines: []string{"Frau Dr. Anna Beispiel", "Hauptstraße 1", "54321 Beispielstadt"},
			salut: "Sehr geehrte Frau Dr. Beispiel,",
		},
		{
			name:  "Firma mit Ansprechpartner",
			c:     Contact{Salutation: "herr", FirstName: "Max", LastName: "Muster", Company: "Muster GmbH", Department: "Einkauf", Street: "Weg 2", Postcode: "10115", City: "Berlin"},
			lines: []string{"Muster GmbH", "Einkauf", "Herr Max Muster", "Weg 2", "10115 Berlin"},
			salut: "Sehr geehrter Herr Muster,",
		},
		{
			name:  "nur Firma",
			c:     Contact{Company: "Finanzamt Musterstadt", AddressExtra: "Postfach 12 34", Postcode: "12345", City: "Musterstadt"},
			lines: []string{"Finanzamt Musterstadt", "Postfach 12 34", "12345 Musterstadt"},
			salut: "Sehr geehrte Damen und Herren,",
		},
		{
			name:  "divers, Ausland",
			c:     Contact{Salutation: "divers", FirstName: "Kim", LastName: "Lee", Street: "Bahnhofstrasse 5", Postcode: "8001", City: "Zürich", Country: "Schweiz"},
			lines: []string{"Kim Lee", "Bahnhofstrasse 5", "8001 Zürich", "SCHWEIZ"},
			salut: "Guten Tag Kim Lee,",
		},
		{
			name:  "Deutschland wird nicht angegeben",
			c:     Contact{LastName: "Meier", Street: "A 1", Postcode: "1", City: "B", Country: "Germany"},
			lines: []string{"Meier", "A 1", "1 B"},
			salut: "Sehr geehrte Damen und Herren,",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.c.Normalize()
			if got := tc.c.AddressLines(); !reflect.DeepEqual(got, tc.lines) {
				t.Errorf("Anschrift = %q, erwartet %q", got, tc.lines)
			}
			if got := tc.c.LetterSalutation(); got != tc.salut {
				t.Errorf("Anrede = %q, erwartet %q", got, tc.salut)
			}
			if err := tc.c.Validate(); err != nil {
				t.Errorf("Validate: %v", err)
			}
		})
	}
}

func TestValidateTooManyLines(t *testing.T) {
	c := Contact{Company: "A", Department: "B", LastName: "C", AddressExtra: "D", Street: "E", Postcode: "1", City: "F", Country: "Österreich"}
	c.Normalize()
	if c.Validate() == nil {
		t.Fatal("7 Zeilen müssen abgelehnt werden")
	}
}

func TestDedupeKey(t *testing.T) {
	a := Contact{FirstName: "Jürgen", LastName: "Müller", Street: "Lange Straße 5", Postcode: "12345"}
	b := Contact{FirstName: "Juergen", LastName: "MUELLER", Street: "Lange Str. 5", Postcode: "12345 "}
	if a.DedupeKey() != b.DedupeKey() {
		t.Errorf("%q != %q", a.DedupeKey(), b.DedupeKey())
	}
}

func TestSearchTextFoldsUmlauts(t *testing.T) {
	c := Contact{LastName: "Größe", Tags: []string{"Behörde"}}
	if got := c.SearchText(); got != "groesse behoerde" {
		t.Errorf("SearchText = %q", got)
	}
}
