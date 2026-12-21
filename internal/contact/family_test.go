package contact

import (
	"bytes"
	"testing"
)

func TestFamilyAndCouple(t *testing.T) {
	for _, tc := range []struct{ in, first, line, salut string }{
		{"Familie", "", "Familie Müller", "Sehr geehrte Familie Müller,"},
		{"Fam.", "Anna", "Familie Anna Müller", "Sehr geehrte Familie Müller,"},
		{"Herr und Frau", "", "Herr und Frau Müller", "Sehr geehrter Herr Müller, sehr geehrte Frau Müller,"},
	} {
		c := Contact{Salutation: tc.in, FirstName: tc.first, LastName: "Müller", Street: "Weg 1", Postcode: "12345", City: "Ort"}
		c.Normalize()
		if err := c.Validate(); err != nil {
			t.Fatal(err)
		}
		if got := c.AddressLines()[0]; got != tc.line {
			t.Errorf("%s: Anschrift %q", tc.in, got)
		}
		if got := c.LetterSalutation(); got != tc.salut {
			t.Errorf("%s: Anrede %q", tc.in, got)
		}
		if got := c.DisplayName(); got != tc.line {
			t.Errorf("%s: Listenname %q", tc.in, got)
		}
		if got := c.Placeholders()["empfaenger.name"]; got != tc.line {
			t.Errorf("%s: Platzhalter name %q", tc.in, got)
		}
		// Export und Import erhalten die Anrede
		var csv, vcf bytes.Buffer
		if err := WriteCSV(&csv, []Contact{c}); err != nil {
			t.Fatal(err)
		}
		if err := WriteVCards(&vcf, []Contact{c}); err != nil {
			t.Fatal(err)
		}
		a, err := ReadCSV(&csv)
		if err != nil || len(a) != 1 || a[0].Salutation != c.Salutation || a[0].LastName != "Müller" {
			t.Errorf("%s: CSV %+v %v", tc.in, a, err)
		}
		b, err := ReadVCards(&vcf)
		if err != nil || len(b) != 1 || b[0].Salutation != c.Salutation || b[0].LastName != "Müller" {
			t.Errorf("%s: vCard %+v %v", tc.in, b, err)
		}
	}
	// ohne Nachname ungültig
	c := Contact{Salutation: Familie, Company: "X"}
	if c.Validate() == nil {
		t.Error("Familie ohne Nachname muss abgelehnt werden")
	}
}
