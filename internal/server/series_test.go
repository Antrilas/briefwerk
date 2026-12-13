package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"briefwerk/internal/letter"
	"briefwerk/internal/render"
	"briefwerk/internal/store"
)

func TestSeries(t *testing.T) {
	if !hasTypst() {
		t.Skip("typst fehlt")
	}
	ts := newTestServer(t)
	l := letter.Sample()
	l.Salutation = "{{empfaenger.anrede}}"
	l.Subject = "Einladung"
	l.Body = "Kundennummer: {{empfaenger.kundennummer}}"
	// Platzhalter des Editors für einen anderen Empfänger werden ersetzt
	l.Vars = map[string]string{"empfaenger.anrede": "FALSCH", "absender.name": "Erika"}
	raw, _ := json.Marshal(l)
	one, two := int64(7), int64(8)
	recipients := []map[string]any{
		{"contact_id": one, "lines": []string{"Frau Anna Ähm", "Weg 1", "12345 Ort"},
			"vars": map[string]string{"empfaenger.anrede": "Sehr geehrte Frau Ähm,", "empfaenger.kundennummer": "K-1"}},
		{"contact_id": two, "lines": []string{"Herrn Bernd Beta", "Weg 2", "12345 Ort"},
			"vars": map[string]string{"empfaenger.anrede": "Sehr geehrter Herr Beta,"}},
	}

	// Ausgabe "both": ZIP mit Druck-PDF und einem PDF je Empfänger
	res := post(t, ts, "/api/series", map[string]any{"letter": json.RawMessage(raw), "mode": "flat", "output": "both", "recipients": recipients})
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || res.Header.Get("X-Briefwerk-Count") != "2" {
		t.Fatalf("Serie: %d %s", res.StatusCode, body[:min(len(body), 300)])
	}
	warn := res.Header.Get("X-Briefwerk-Warnings")
	if !strings.Contains(warn, "Bernd") || strings.Contains(warn, "Anna") {
		t.Fatalf("Warnung zum leeren Platzhalter nur bei Bernd erwartet: %s", warn)
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil || len(zr.File) != 3 {
		t.Fatalf("ZIP: %v %d", err, len(zr.File))
	}
	names := []string{zr.File[0].Name, zr.File[1].Name, zr.File[2].Name}
	if !strings.HasSuffix(names[0], "Serienbrief-drucken.pdf") || !strings.Contains(names[1], "_001-Frau-Anna-Aehm") || !strings.Contains(names[2], "_002-Herrn-Bernd-Beta") {
		t.Fatalf("Dateinamen: %v", names)
	}
	rc, _ := zr.File[0].Open()
	printPDF, _ := io.ReadAll(rc)
	if render.PageCount(printPDF) != 2 {
		t.Fatalf("Druck-PDF: %d Seiten", render.PageCount(printPDF))
	}

	// Archiv: zwei Einträge mit gemeinsamer Serie, je Empfänger eigene Werte
	var list struct {
		Entries []store.ArchiveEntry `json:"entries"`
	}
	call(t, ts, "GET", "/api/archive", nil, &list)
	if len(list.Entries) != 2 || list.Entries[0].SeriesID == nil || *list.Entries[0].SeriesID != *list.Entries[1].SeriesID {
		t.Fatalf("Archiv: %+v", list.Entries)
	}
	var anna store.ArchiveEntry
	for _, e := range list.Entries {
		if e.ContactID != nil && *e.ContactID == one {
			call(t, ts, "GET", "/api/archive/"+itoa(e.ID), nil, &anna)
		}
	}
	if !bytes.Contains(anna.Letter, []byte("Sehr geehrte Frau Ähm,")) || !bytes.Contains(anna.Letter, []byte("K-1")) || bytes.Contains(anna.Letter, []byte("FALSCH")) {
		t.Fatalf("Brief an Anna: %s", anna.Letter)
	}
	call(t, ts, "GET", "/api/archive?series="+*anna.SeriesID, nil, &list)
	if len(list.Entries) != 2 {
		t.Fatalf("Filter Serie: %d", len(list.Entries))
	}

	// nur Druck-PDF
	res = post(t, ts, "/api/series", map[string]any{"letter": json.RawMessage(raw), "recipients": recipients})
	if res.Header.Get("Content-Type") != "application/pdf" {
		t.Fatalf("print: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}

	// Fehler bei einem Empfänger: nichts wird archiviert
	bad := append(recipients, map[string]any{"lines": []string{}})
	res = post(t, ts, "/api/series", map[string]any{"letter": json.RawMessage(raw), "recipients": bad})
	if res.StatusCode != 422 {
		t.Fatalf("ohne Anschrift: %d", res.StatusCode)
	}
	call(t, ts, "GET", "/api/archive", nil, &list)
	if len(list.Entries) != 4 {
		t.Fatalf("nach Fehler: %d Einträge", len(list.Entries))
	}
}
