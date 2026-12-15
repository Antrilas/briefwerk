package server

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"briefwerk/internal/letter"
	"briefwerk/internal/store"
)

func TestCreateLetterArchiveAndRestore(t *testing.T) {
	if !hasTypst() {
		t.Skip("typst fehlt")
	}
	ts := newTestServer(t)
	l := letter.Sample()
	l.Subject = "Angebot für {{empfaenger.name}}"
	l.Vars = map[string]string{"empfaenger.name": "Muster GmbH"}
	raw, _ := json.Marshal(l)
	draft := json.RawMessage(`{"templateId":1,"fields":{"subject":"Angebot für {{empfaenger.name}}"}}`)

	// beide Fassungen als ZIP
	res := post(t, ts, "/api/letters", map[string]any{"letter": json.RawMessage(raw), "draft": draft, "mode": "both"})
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "application/zip" || res.Header.Get("X-Briefwerk-Archive-Id") == "" {
		t.Fatalf("both: %d %s %s", res.StatusCode, res.Header.Get("Content-Type"), body[:min(len(body), 200)])
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil || len(zr.File) != 2 || !strings.HasSuffix(zr.File[0].Name, "-versand.pdf") || !strings.HasSuffix(zr.File[1].Name, "-archiv.pdf") {
		t.Fatalf("ZIP: %v %v", err, zr)
	}
	rc, _ := zr.File[1].Open()
	sourcePDF, _ := io.ReadAll(rc)

	// nur flach: ein PDF
	res = post(t, ts, "/api/letters", map[string]any{"letter": json.RawMessage(raw), "mode": "flat"})
	if res.Header.Get("Content-Type") != "application/pdf" {
		t.Fatalf("flat: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	flatPDF, _ := io.ReadAll(res.Body)

	// Archiv: neuester zuerst, Platzhalter im Archiv bereits ersetzt
	var list struct {
		Entries []store.ArchiveEntry `json:"entries"`
		Total   int                  `json:"total"`
	}
	call(t, ts, "GET", "/api/archive?q=muster+angebot", nil, &list)
	if list.Total != 2 || len(list.Entries[0].Files) != 1 || len(list.Entries[1].Files) != 2 {
		t.Fatalf("Archiv: %+v", list)
	}
	if list.Entries[1].Subject != "Angebot für Muster GmbH" || list.Entries[1].TypstVersion == "" {
		t.Fatalf("Eintrag: %+v", list.Entries[1])
	}
	// Prüfsumme der gespeicherten Datei = heruntergeladene Datei
	f := list.Entries[0].Files[0]
	sum := sha256.Sum256(flatPDF)
	if f.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatal("Prüfsumme passt nicht zur ausgelieferten Datei")
	}
	dl, _ := http.Get(ts.URL + "/api/archive/" + itoa(list.Entries[0].ID) + "/files/" + itoa(f.ID))
	stored, _ := io.ReadAll(dl.Body)
	dl.Body.Close()
	if !bytes.Equal(stored, flatPDF) || dl.Header.Get("X-Briefwerk-SHA256") != f.SHA256 {
		t.Fatal("archivierte Datei weicht ab")
	}
	var full store.ArchiveEntry
	call(t, ts, "GET", "/api/archive/"+itoa(list.Entries[1].ID), nil, &full)
	if !bytes.Contains(full.Draft, []byte(`"templateId":1`)) || !bytes.Contains(full.Letter, []byte("Muster GmbH")) {
		t.Fatalf("Einzelansicht: %s / %s", full.Draft, full.Letter)
	}

	// Wiederherstellen aus dem Quell-PDF; das flache PDF enthält nichts
	res = postRaw(t, ts, "/api/source", "application/pdf", sourcePDF)
	var src struct {
		Letter json.RawMessage `json:"letter"`
		Editor json.RawMessage `json:"editor"`
	}
	json.NewDecoder(res.Body).Decode(&src)
	if res.StatusCode != 200 || !bytes.Contains(src.Editor, []byte(`"templateId":1`)) {
		t.Fatalf("Quelle: %d %s", res.StatusCode, src.Editor)
	}
	if res := postRaw(t, ts, "/api/source", "application/pdf", flatPDF); res.StatusCode != 422 {
		t.Fatalf("flaches PDF: %d", res.StatusCode)
	}

	if code := call(t, ts, "DELETE", "/api/archive/"+itoa(list.Entries[0].ID), nil, nil); code != 204 {
		t.Fatalf("löschen: %d", code)
	}
	call(t, ts, "GET", "/api/archive", nil, &list)
	if list.Total != 1 {
		t.Fatalf("nach Löschen: %d", list.Total)
	}
}

func postRaw(t *testing.T, ts *httptest.Server, path, ctype string, body []byte) *http.Response {
	t.Helper()
	res, err := http.Post(ts.URL+path, ctype, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

func TestAddressSheet(t *testing.T) {
	if !hasTypst() {
		t.Skip("typst fehlt")
	}
	ts := newTestServer(t)
	l := letter.Sample()
	l.Kind = letter.KindSheet
	l.Subject = ""
	l.Recipient.Lines = []string{"Jan Kowalski", "ul. Marszałkowska 1", "00-950 Warszawa", "POLEN"}
	raw, _ := json.Marshal(l)
	res := post(t, ts, "/api/letters", map[string]any{"letter": json.RawMessage(raw), "mode": "flat"})
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || !bytes.HasPrefix(body, []byte("%PDF-")) {
		t.Fatalf("Adressblatt: %d %s", res.StatusCode, body[:min(len(body), 300)])
	}
	if cd := res.Header.Get("Content-Disposition"); !strings.Contains(cd, "Adressblatt-Jan-Kowalski") {
		t.Errorf("Dateiname: %q", cd)
	}
	var e store.ArchiveEntry
	call(t, ts, "GET", "/api/archive/"+res.Header.Get("X-Briefwerk-Archive-Id"), nil, &e)
	if e.Kind != letter.KindSheet || e.Subject != "" || !strings.Contains(e.Recipient, "00-950 Warszawa") {
		t.Fatalf("Archiveintrag: kind=%q subject=%q recipient=%q", e.Kind, e.Subject, e.Recipient)
	}
	var found struct {
		Total int `json:"total"`
	}
	call(t, ts, "GET", "/api/archive?q=adressblatt+warszawa", nil, &found)
	if found.Total != 1 {
		t.Errorf("Suche nach Adressblatt: %d Treffer", found.Total)
	}
	var stored letter.Letter
	_ = json.Unmarshal(e.Letter, &stored)
	if stored.Body != "" || stored.Closing != "" || stored.Signature.Name != "" {
		t.Errorf("Brieftext im Adressblatt gespeichert: %+v", stored)
	}
	// ein normaler Brief braucht weiterhin einen Betreff
	l.Kind = ""
	raw, _ = json.Marshal(l)
	if code := call(t, ts, "POST", "/api/letters", map[string]any{"letter": json.RawMessage(raw)}, nil); code != http.StatusBadRequest && code != http.StatusUnprocessableEntity {
		t.Errorf("Brief ohne Betreff: %d", code)
	}
}
