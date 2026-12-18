package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"briefwerk/internal/letter"
	"briefwerk/internal/store"
)

// made: Ergebnis von „Brief anlegen, PDF erzeugen, herunterladen“.
type made struct {
	Code        int // Status beim Erzeugen
	Err         string
	LetterID    int64
	ArchiveID   string
	Paperless   bool
	Warnings    []string
	DLCode      int // Status beim Herunterladen
	File        []byte
	Type        string
	Disposition string
}

// newDraft legt einen Briefentwurf an.
func newDraft(t *testing.T, ts *httptest.Server, body map[string]any) store.Letter {
	t.Helper()
	if body == nil {
		body = map[string]any{}
	}
	if body["draft"] == nil {
		body["draft"] = json.RawMessage(`{"fields":{}}`)
	}
	var l store.Letter
	if code := call(t, ts, "POST", "/api/letters", body, &l); code != http.StatusCreated {
		t.Fatalf("Entwurf anlegen: %d", code)
	}
	return l
}

// makeLetter: Entwurf anlegen, Fassung erzeugen, herunterladen.
func makeLetter(t *testing.T, ts *httptest.Server, body map[string]any) made {
	t.Helper()
	l := newDraft(t, ts, map[string]any{"draft": body["draft"]})
	return pdfFor(t, ts, l.ID, body)
}

// pdfFor erzeugt eine Fassung eines Briefes und lädt sie herunter.
func pdfFor(t *testing.T, ts *httptest.Server, id int64, body map[string]any) made {
	t.Helper()
	res := post(t, ts, "/api/letters/"+itoa(id)+"/pdf", body)
	b, _ := io.ReadAll(res.Body)
	m := made{Code: res.StatusCode, LetterID: id}
	if res.StatusCode != http.StatusCreated {
		var e struct{ Error string }
		json.Unmarshal(b, &e)
		m.Err = e.Error
		return m
	}
	var out struct {
		ArchiveID int64 `json:"archive_id"`
		Paperless bool
		Warnings  []string
	}
	json.Unmarshal(b, &out)
	m.ArchiveID, m.Paperless, m.Warnings = itoa(out.ArchiveID), out.Paperless, out.Warnings
	dl, err := http.Get(ts.URL + "/api/archive/" + m.ArchiveID + "/download")
	if err != nil {
		t.Fatal(err)
	}
	defer dl.Body.Close()
	m.DLCode = dl.StatusCode
	m.File, _ = io.ReadAll(dl.Body)
	m.Type, m.Disposition = dl.Header.Get("Content-Type"), dl.Header.Get("Content-Disposition")
	return m
}

func TestLetterLifecycle(t *testing.T) {
	ts := newTestServer(t)
	draft := json.RawMessage(`{"templateId":1,"fields":{"subject":"Kündigung"}}`)
	l := newDraft(t, ts, map[string]any{"draft": draft, "subject": "Kündigung", "recipient": []string{"Muster GmbH", "Weg 1", "12345 Ort"}})
	if l.ID == 0 || l.Versions != 0 || l.Recipient != "Muster GmbH\nWeg 1\n12345 Ort" {
		t.Fatalf("angelegt: %+v", l)
	}
	if code := call(t, ts, "POST", "/api/letters", map[string]any{"subject": "ohne Entwurf"}, nil); code != http.StatusUnprocessableEntity {
		t.Fatalf("ohne Entwurf: %d", code)
	}
	if code := call(t, ts, "POST", "/api/letters", map[string]any{"draft": draft, "kind": "quatsch"}, nil); code != http.StatusUnprocessableEntity {
		t.Fatalf("unbekannte Art: %d", code)
	}
	// speichern
	upd := map[string]any{"draft": json.RawMessage(`{"fields":{"subject":"Kündigung zum 31.03."}}`), "subject": "Kündigung zum 31.03.", "recipient": []string{"Muster GmbH"}}
	if code := call(t, ts, "PUT", "/api/letters/"+itoa(l.ID), upd, nil); code != 200 {
		t.Fatalf("speichern: %d", code)
	}
	var got store.Letter
	call(t, ts, "GET", "/api/letters/"+itoa(l.ID), nil, &got)
	if got.Subject != "Kündigung zum 31.03." || !bytes.Contains(got.Draft, []byte("31.03.")) {
		t.Fatalf("gespeichert: %+v %s", got, got.Draft)
	}
	if code := call(t, ts, "PUT", "/api/letters/999", upd, nil); code != http.StatusNotFound {
		t.Fatalf("unbekannt: %d", code)
	}

	var list struct {
		Letters []store.Letter
		Total   int
	}
	call(t, ts, "GET", "/api/letters?status=draft&q=muster", nil, &list)
	if list.Total != 1 || list.Letters[0].ID != l.ID {
		t.Fatalf("Entwürfe: %+v", list)
	}
	if code := call(t, ts, "GET", "/api/letters?status=quatsch", nil, nil); code != http.StatusBadRequest {
		t.Fatalf("Status: %d", code)
	}

	// verschickt markieren und zurücknehmen
	call(t, ts, "POST", "/api/letters/"+itoa(l.ID)+"/sent", map[string]any{"sent": true}, &got)
	if got.SentAt == nil {
		t.Fatal("nicht als verschickt markiert")
	}
	call(t, ts, "GET", "/api/letters?status=sent", nil, &list)
	if list.Total != 1 {
		t.Fatalf("verschickt: %+v", list)
	}
	call(t, ts, "POST", "/api/letters/"+itoa(l.ID)+"/sent", map[string]any{"sent": false}, &got)
	if got.SentAt != nil {
		t.Fatal("Markierung nicht zurückgenommen")
	}

	if !hasTypst() {
		return
	}
	// zwei Fassungen erzeugen, eine herunterladen
	raw, _ := json.Marshal(letter.Sample())
	m := pdfFor(t, ts, l.ID, map[string]any{"letter": json.RawMessage(raw), "mode": "flat"})
	if m.Code != http.StatusCreated || m.DLCode != 200 || !bytes.HasPrefix(m.File, []byte("%PDF-")) {
		t.Fatalf("erste Fassung: %d %s / %d", m.Code, m.Err, m.DLCode)
	}
	res := post(t, ts, "/api/letters/"+itoa(l.ID)+"/pdf", map[string]any{"letter": json.RawMessage(raw), "mode": "both"})
	var second struct {
		ArchiveID int64 `json:"archive_id"`
		Letter    store.Letter
	}
	json.NewDecoder(res.Body).Decode(&second)
	if res.StatusCode != http.StatusCreated || second.Letter.Versions != 2 || second.Letter.Downloads != 1 {
		t.Fatalf("zweite Fassung: %d %+v", res.StatusCode, second.Letter)
	}
	if second.Letter.Subject != letter.Sample().Subject {
		t.Fatalf("Übersicht nicht aus dem Brief übernommen: %q", second.Letter.Subject)
	}
	dl, _ := http.Get(ts.URL + "/api/archive/" + itoa(second.ArchiveID) + "/download")
	dl.Body.Close()
	if dl.Header.Get("Content-Type") != "application/zip" || !strings.HasSuffix(dl.Header.Get("Content-Disposition"), `.zip"`) {
		t.Fatalf("ZIP: %s %s", dl.Header.Get("Content-Type"), dl.Header.Get("Content-Disposition"))
	}
	call(t, ts, "GET", "/api/letters/"+itoa(l.ID), nil, &got)
	if len(got.Archive) != 2 || got.Downloads != 2 || got.LastDownloadAt == nil || len(got.Archive[0].Downloads) != 1 {
		t.Fatalf("Fassungen: %d, Downloads %d", len(got.Archive), got.Downloads)
	}
	call(t, ts, "GET", "/api/letters?status=open", nil, &list)
	if list.Total != 1 {
		t.Fatalf("offen: %+v", list)
	}
	call(t, ts, "GET", "/api/letters?status=draft", nil, &list)
	if list.Total != 0 {
		t.Fatalf("kein Entwurf mehr erwartet: %+v", list)
	}

	// Serienbrief-Entwurf kann keine Einzelfassung erzeugen
	sd := newDraft(t, ts, map[string]any{"kind": "series"})
	if m := pdfFor(t, ts, sd.ID, map[string]any{"letter": json.RawMessage(raw)}); m.Code != http.StatusUnprocessableEntity {
		t.Fatalf("Serie als Einzelbrief: %d", m.Code)
	}

	// löschen entfernt die Fassungen
	if code := call(t, ts, "DELETE", "/api/letters/"+itoa(l.ID), nil, nil); code != http.StatusNoContent {
		t.Fatalf("löschen: %d", code)
	}
	var arch struct{ Total int }
	call(t, ts, "GET", "/api/archive", nil, &arch)
	if arch.Total != 0 {
		t.Fatalf("Fassungen nach Löschen: %d", arch.Total)
	}
}
