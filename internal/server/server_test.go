package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"briefwerk/internal/letter"
	"briefwerk/internal/render"
	"briefwerk/internal/store"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	return newTestServerWith(t, nil)
}

// newTestServerWith erlaubt, den Server vor dem Start anzupassen.
func newTestServerWith(t *testing.T, setup func(*Server)) *httptest.Server {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(context.Background(), filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	typst, _ := exec.LookPath("typst")
	rd, err := render.New(render.Options{Typst: typst, CacheDir: filepath.Join(dir, "cache")})
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Store: st, Renderer: rd, Version: "test", Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Location: time.UTC,
		DBPath: filepath.Join(dir, "t.db"), BackupDir: filepath.Join(dir, "backups"), BackupKeep: 2}
	if setup != nil {
		setup(s)
	}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return ts
}

func call(t *testing.T, ts *httptest.Server, method, path string, body any, out any) int {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, ts.URL+path, rd)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if out != nil {
		json.NewDecoder(res.Body).Decode(out)
	}
	return res.StatusCode
}

func TestContactsAPI(t *testing.T) {
	ts := newTestServer(t)
	var created contactView
	code := call(t, ts, "POST", "/api/contacts", map[string]any{
		"salutation": "frau", "title": "Dr.", "first_name": "Anna", "last_name": "Beispiel",
		"street": "Hauptstraße 1", "postcode": "54321", "city": "Beispielstadt", "tags": []string{"Kunde"},
	}, &created)
	if code != http.StatusCreated || created.ID == 0 {
		t.Fatalf("anlegen: %d %+v", code, created)
	}
	if created.LetterSalutation != "Sehr geehrte Frau Dr. Beispiel," || len(created.AddressLines) != 3 {
		t.Errorf("berechnete Felder: %+v", created)
	}
	// Dublette erkennen
	var dups []contactView
	call(t, ts, "POST", "/api/contacts/duplicates", map[string]any{"last_name": "BEISPIEL", "first_name": "Anna", "street": "Hauptstr. 1", "postcode": "54321"}, &dups)
	if len(dups) != 1 {
		t.Errorf("Dubletten: %+v", dups)
	}
	// Suche
	var list []contactView
	call(t, ts, "GET", "/api/contacts?q=beisp", nil, &list)
	if len(list) != 1 {
		t.Errorf("Suche: %+v", list)
	}
	// ungültig
	if code := call(t, ts, "POST", "/api/contacts", map[string]any{"city": "X"}, nil); code != http.StatusUnprocessableEntity {
		t.Errorf("ungültiger Kontakt: Status %d", code)
	}
	// Export und Re-Import als Dublette
	res, _ := http.Get(ts.URL + "/api/contacts/export?format=vcf")
	vcf, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(vcf), "BEGIN:VCARD") {
		t.Fatalf("Export: %s", vcf)
	}
	var imp store.ImportResult
	upload(t, ts, "/api/contacts/import", "a.vcf", vcf, &imp)
	if imp.Imported != 0 || imp.Duplicates != 1 {
		t.Errorf("Import: %+v", imp)
	}
	if code := call(t, ts, "DELETE", "/api/contacts/999", nil, nil); code != http.StatusNotFound {
		t.Errorf("Löschen unbekannt: %d", code)
	}
}

func TestRenderWithLogoAndSignature(t *testing.T) {
	if _, err := exec.LookPath("typst"); err != nil {
		t.Skip("typst nicht gefunden")
	}
	ts := newTestServer(t)
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="40" height="20"><rect width="40" height="20" fill="#1f4e79"/></svg>`)
	var img map[string]int64
	upload(t, ts, "/api/images", "logo.svg", svg, &img)
	if img["id"] == 0 {
		t.Fatal("Bild-Upload fehlgeschlagen")
	}
	id := img["id"]
	l := letter.Sample()
	l.Sender.LogoImage = &id
	l.Signature.ImageID = &id
	l.Sender.Logo = "/etc/passwd" // muss vom Server überschrieben werden
	for _, form := range []string{"A", "B"} {
		l.Layout.Form = form
		b, _ := json.Marshal(l)
		res, err := http.Post(ts.URL+"/api/render?mode=flat", "application/json", bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != http.StatusOK || !bytes.HasPrefix(body, []byte("%PDF-")) {
			t.Fatalf("Form %s: %d %s", form, res.StatusCode, body[:min(len(body), 300)])
		}
	}
}

func upload(t *testing.T, ts *httptest.Server, path, name string, data []byte, out any) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", name)
	fw.Write(data)
	mw.Close()
	res, err := http.Post(ts.URL+path, mw.FormDataContentType(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	json.NewDecoder(res.Body).Decode(out)
}
