package contact

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func sampleContacts() []Contact {
	cs := []Contact{
		{Salutation: Frau, Title: "Dr.", FirstName: "Anna", LastName: "Beispiel", Company: "Muster GmbH; Co. KG",
			Department: "Einkauf", Street: "Hauptstraße 1", Postcode: "54321", City: "Beispielstadt",
			Email: "anna@example.org", Phone: "+49 1234 5678", Notes: "Zeile 1\nZeile 2, mit Komma",
			Tags: []string{"Kunde", "Wichtig"}, Fields: map[string]string{"Kundennummer": "K-4711"}},
		{Company: "Finanzamt Musterstadt", AddressExtra: "Postfach 12 34", Postcode: "12345", City: "Musterstadt"},
		{Salutation: Divers, FirstName: "Kim", LastName: "Lee", Street: "Bahnhofstrasse 5", Postcode: "8001",
			City: "Zürich", Country: "Schweiz", Tags: []string{}, Fields: map[string]string{}},
	}
	for i := range cs {
		cs[i].Normalize()
	}
	return cs
}

func TestVCardRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteVCards(&buf, sampleContacts()); err != nil {
		t.Fatal(err)
	}
	got, err := ReadVCards(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, sampleContacts()) {
		t.Errorf("vCard-Rundreise verändert Daten:\n got %+v\nwant %+v", got, sampleContacts())
	}
}

func TestCSVRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteCSV(&buf, sampleContacts()); err != nil {
		t.Fatal(err)
	}
	got, err := ReadCSV(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, sampleContacts()) {
		t.Errorf("CSV-Rundreise verändert Daten:\n got %+v\nwant %+v", got, sampleContacts())
	}
}

func TestReadForeignVCard(t *testing.T) {
	// vCard 4.0 aus einem anderen Programm, mit Faltung und Gruppen-Präfix
	src := "BEGIN:VCARD\r\nVERSION:4.0\r\nFN:Max Muster\r\nN:Muster;Max;;Prof.;\r\nGENDER:M\r\n" +
		"item1.ADR;TYPE=home:;;Lange Str\r\n aße 5;Köln;;50667;Deutschland\r\nTEL;VALUE=uri:tel:+49-221-1\r\nEND:VCARD\r\n"
	got, err := ReadVCards(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("%d Kontakte gelesen", len(got))
	}
	c := got[0]
	want := []string{"Herr Prof. Max Muster", "Lange Straße 5", "50667 Köln"}
	if !reflect.DeepEqual(c.AddressLines(), want) {
		t.Errorf("Anschrift = %q, erwartet %q", c.AddressLines(), want)
	}
	if c.Phone != "+49-221-1" {
		t.Errorf("Telefon = %q", c.Phone)
	}
}

func TestReadCSVWithCommaAndAliases(t *testing.T) {
	src := "First Name,Last Name,Company,Street,Zip,City\nAnna,Beispiel,,Weg 1,12345,Ort\n,,,,,\n"
	got, err := ReadCSV(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].LastName != "Beispiel" || got[0].Postcode != "12345" {
		t.Errorf("gelesen: %+v", got)
	}
}
