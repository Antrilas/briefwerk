package letter

import (
	"strings"
	"testing"
	"time"
)

func TestSampleIsValid(t *testing.T) {
	l := Sample()
	l.Normalize(time.Now())
	if err := l.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestSheet(t *testing.T) {
	l := Sample()
	l.Kind = " Sheet "
	l.Subject = ""
	l.Normalize(time.Now())
	if err := l.Validate(); err != nil {
		t.Fatalf("Adressblatt ohne Betreff muss gültig sein: %v", err)
	}
	if l.Kind != KindSheet || l.Body != "" || l.Salutation != "" || l.Closing != "" || l.Signature.Name != "" || len(l.Copies) != 0 {
		t.Errorf("Adressblatt enthält noch Brieftext: %+v", l)
	}
	if len(l.Enclosures) == 0 {
		t.Error("Anlagen müssen beim Adressblatt erhalten bleiben")
	}
	l.Kind = "postkarte"
	if err := l.Validate(); err == nil || !strings.Contains(err.Error(), "Briefart") {
		t.Errorf("unbekannte Briefart nicht erkannt: %v", err)
	}
}

func TestNormalizeDefaults(t *testing.T) {
	l := Letter{Recipient: Recipient{Lines: []string{" A ", "", "B"}}}
	l.Normalize(time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC))
	if l.Layout.Form != "B" {
		t.Errorf("Form = %q, erwartet B", l.Layout.Form)
	}
	if l.Date != "13.12.2026" {
		t.Errorf("Datum = %q", l.Date)
	}
	if got := strings.Join(l.Recipient.Lines, "|"); got != "A|B" {
		t.Errorf("Zeilen = %q", got)
	}
	if l.Info == nil || l.Enclosures == nil || l.Recipient.Notes == nil {
		t.Error("leere Listen müssen als [] statt null ausgegeben werden")
	}
}

func TestValidateLimits(t *testing.T) {
	l := Sample()
	l.Recipient.Lines = []string{"1", "2", "3", "4", "5", "6", "7"}
	l.Recipient.Notes = []string{"a", "b", "c", "d"}
	l.Subject = ""
	l.Normalize(time.Now())
	err := l.Validate()
	if err == nil {
		t.Fatal("Fehler erwartet")
	}
	for _, want := range []string{"7 Zeilen", "4 Vermerkzeilen", "Betreff fehlt"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Fehlermeldung enthält nicht %q: %v", want, err)
		}
	}
}

func TestParseRejectsUnknownFields(t *testing.T) {
	if _, err := Parse([]byte(`{"subject":"x","unbekannt":1}`)); err == nil {
		t.Fatal("unbekanntes Feld muss abgelehnt werden")
	}
}
