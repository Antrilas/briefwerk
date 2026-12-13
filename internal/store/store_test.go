package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"briefwerk/internal/contact"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestContactsSearchOrderAndDuplicates(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	a := contact.Contact{Salutation: "frau", FirstName: "Jürgen", LastName: "Müller", Street: "Lange Straße 5", Postcode: "12345", City: "Ort", Tags: []string{"Kunde"}}
	b := contact.Contact{Company: "Finanzamt Musterstadt", Postcode: "54321", City: "Musterstadt", Tags: []string{"Behörde"}}
	for _, c := range []*contact.Contact{&a, &b} {
		if err := s.SaveContact(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	// Umlaut-tolerante Suche mit mehreren Begriffen
	got, err := s.Contacts(ctx, ContactQuery{Search: "muell lange"})
	if err != nil || len(got) != 1 || got[0].ID != a.ID {
		t.Fatalf("Suche: %v %+v", err, got)
	}
	// Tag-Filter
	got, _ = s.Contacts(ctx, ContactQuery{Tag: "behörde"})
	if len(got) != 1 || got[0].ID != b.ID {
		t.Fatalf("Tag-Filter: %+v", got)
	}
	// Häufig genutzte zuerst
	if err := s.MarkContactUsed(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Contacts(ctx, ContactQuery{})
	if got[0].ID != b.ID || got[0].UseCount != 1 || got[0].LastUsedAt == nil {
		t.Fatalf("Sortierung: %+v", got[0])
	}
	// Dublette trotz anderer Schreibweise
	dup := contact.Contact{FirstName: "Juergen", LastName: "Mueller", Street: "Lange Str. 5", Postcode: "12345"}
	dups, _ := s.Duplicates(ctx, dup)
	if len(dups) != 1 || dups[0].ID != a.ID {
		t.Fatalf("Dubletten: %+v", dups)
	}
	// Import überspringt die Dublette
	res, err := s.ImportContacts(ctx, []contact.Contact{dup, {LastName: "Neu", City: "X"}, {City: "ohne Namen"}})
	if err != nil || res.Imported != 1 || res.Duplicates != 1 || len(res.Invalid) != 1 {
		t.Fatalf("Import: %v %+v", err, res)
	}
	// Ungültig
	var ve *ValidationError
	if err := s.SaveContact(ctx, &contact.Contact{City: "X"}); !errors.As(err, &ve) {
		t.Fatalf("ValidationError erwartet, bekommen %v", err)
	}
}

func TestSenderDefaultHandling(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	p1 := SenderProfile{Label: "Privat", Name: "Erika", Footer: [][]string{{"a", " "}, {" "}}}
	p2 := SenderProfile{Label: "Firma", Name: "Erika GmbH"}
	if err := s.SaveSender(ctx, &p1); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSender(ctx, &p2); err != nil {
		t.Fatal(err)
	}
	if !p1.IsDefault || p2.IsDefault {
		t.Fatalf("erstes Profil muss Standard sein: %v %v", p1.IsDefault, p2.IsDefault)
	}
	if len(p1.Footer) != 1 || len(p1.Footer[0]) != 1 {
		t.Fatalf("leere Fußzeilen nicht entfernt: %q", p1.Footer)
	}
	if err := s.SetDefaultSender(ctx, p2.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteSender(ctx, p2.ID); err != nil {
		t.Fatal(err)
	}
	p1, _ = s.Sender(ctx, p1.ID)
	if !p1.IsDefault {
		t.Fatal("nach Löschen des Standards muss das verbleibende Profil Standard werden")
	}
}

func TestImages(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"/>`)
	id1, err := s.SaveImage(ctx, svg)
	if err != nil {
		t.Fatal(err)
	}
	id2, _ := s.SaveImage(ctx, svg)
	if id1 != id2 {
		t.Fatal("gleiches Bild muss nur einmal gespeichert werden")
	}
	mime, data, err := s.Image(ctx, id1)
	if err != nil || mime != "image/svg+xml" || string(data) != string(svg) {
		t.Fatalf("%v %s", err, mime)
	}
	if _, err := s.SaveImage(ctx, []byte("kein Bild")); err == nil {
		t.Fatal("Text darf nicht als Bild durchgehen")
	}
}
