package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"briefwerk/internal/letter"
	"briefwerk/internal/store"
)

func TestTemplatesAPI(t *testing.T) {
	ts := newTestServer(t)

	var list []store.Template
	if code := call(t, ts, "GET", "/api/templates", nil, &list); code != 200 || len(list) != 2 {
		t.Fatalf("Startvorlagen: %d %+v", code, list)
	}
	if list[0].Name != "Privat" || list[0].Fields["your_ref"].Visible || !list[1].Fields["your_ref"].Visible {
		t.Fatalf("Startvorlagen falsch konfiguriert: %+v", list)
	}
	if list[0].Fields["salutation"].Default != "{{empfaenger.anrede}}" {
		t.Fatalf("Standard-Anrede fehlt: %+v", list[0].Fields["salutation"])
	}

	// Neue Vorlage mit eigenem Feld
	in := store.Template{Name: "Geschäftlich 2", Form: "a", RefStyle: "line", OutputMode: "source",
		CustomFields: []store.CustomField{{Label: "Kunden-Nr.", Default: "{{empfaenger.kundennummer}}"}}}
	var created store.Template
	if code := call(t, ts, "POST", "/api/templates", in, &created); code != 201 {
		t.Fatalf("anlegen: %d", code)
	}
	if created.Form != "A" || created.CustomFields[0].Key != "kunden_nr" || created.Sort != 3 {
		t.Fatalf("angelegt: %+v", created)
	}
	var bad map[string]string
	if code := call(t, ts, "POST", "/api/templates", store.Template{Name: "x", Layout: "../etc"}, &bad); code != 422 {
		t.Fatalf("ungültiges Layout: %d %v", code, bad)
	}

	// Export → Import ergibt Kopien mit eindeutigen Namen
	res, err := http.Get(ts.URL + "/api/templates/export")
	if err != nil {
		t.Fatal(err)
	}
	var exp store.TemplateExport
	json.NewDecoder(res.Body).Decode(&exp)
	res.Body.Close()
	if exp.Format != "briefwerk-vorlagen" || len(exp.Templates) != 3 || exp.Templates[0].ID != 0 {
		t.Fatalf("Export: %+v", exp)
	}
	var imported []store.Template
	if code := call(t, ts, "POST", "/api/templates/import", exp, &imported); code != 200 || len(imported) != 3 {
		t.Fatalf("Import: %d %+v", code, imported)
	}
	if imported[0].Name != "Privat (2)" {
		t.Fatalf("Importname: %q", imported[0].Name)
	}
	if code := call(t, ts, "POST", "/api/templates/import", map[string]string{"format": "x"}, nil); code != 422 {
		t.Fatalf("falsches Format: %d", code)
	}

	// Alle bis auf eine löschen; die letzte bleibt
	call(t, ts, "GET", "/api/templates", nil, &list)
	for i, tpl := range list {
		code := call(t, ts, "DELETE", "/api/templates/"+itoa(tpl.ID), nil, nil)
		if want := map[bool]int{true: 422, false: 204}[i == len(list)-1]; code != want {
			t.Fatalf("löschen %d: %d, erwartet %d", i, code, want)
		}
	}

	var layouts []map[string]any
	if call(t, ts, "GET", "/api/layouts", nil, &layouts); len(layouts) != 1 || layouts[0]["name"] != "din5008" {
		t.Fatalf("Layouts: %v", layouts)
	}
}

func TestRenderPlaceholders(t *testing.T) {
	ts := newTestServer(t)
	if !hasTypst() {
		t.Skip("typst fehlt")
	}
	l := letter.Sample()
	l.Subject = "Ihr Vertrag {{empfaenger.vertrag}} vom {{heute}}"
	l.Salutation = "{{empfaenger.anrede}}"
	l.Vars = map[string]string{"empfaenger.anrede": "Sehr geehrte Frau Beispiel,"}
	res := post(t, ts, "/api/render", l)
	if res.StatusCode != 200 {
		t.Fatalf("render: %d", res.StatusCode)
	}
	raw, _ := url.PathUnescape(res.Header.Get("X-Briefwerk-Warnings"))
	var warn []string
	json.Unmarshal([]byte(raw), &warn)
	if len(warn) != 1 || !strings.Contains(warn[0], "{{empfaenger.vertrag}}") {
		t.Fatalf("Hinweise: %q", raw)
	}

	l.Body = "Text {{gibtsnicht}}"
	res = post(t, ts, "/api/render", l)
	var e map[string]string
	json.NewDecoder(res.Body).Decode(&e)
	if res.StatusCode != 422 || !strings.Contains(e["error"], "{{gibtsnicht}}") {
		t.Fatalf("unbekannter Platzhalter: %d %v", res.StatusCode, e)
	}
}

func itoa(id int64) string { return strconv.FormatInt(id, 10) }

func hasTypst() bool {
	_, err := exec.LookPath("typst")
	return err == nil
}

func post(t *testing.T, ts *httptest.Server, path string, body any) *http.Response {
	t.Helper()
	b, _ := json.Marshal(body)
	res, err := http.Post(ts.URL+path, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

func TestPreviewSVG(t *testing.T) {
	if !hasTypst() {
		t.Skip("typst fehlt")
	}
	ts := newTestServer(t)
	l := letter.Sample()
	l.Body += "\n\n<pagebreak>\n\nZweite Seite."
	res := post(t, ts, "/api/preview", l) // Go-Client entpackt gzip selbst
	var out struct {
		Pages    []string `json:"pages"`
		Warnings []string `json:"warnings"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil || res.StatusCode != 200 {
		t.Fatalf("preview: %d %v", res.StatusCode, err)
	}
	if len(out.Pages) != 2 || !strings.HasPrefix(out.Pages[0], "<svg") || out.Warnings == nil {
		t.Fatalf("%d Seiten, Hinweise %v", len(out.Pages), out.Warnings)
	}
	if strings.Contains(strings.Join(out.Pages, ""), "<script") {
		t.Fatal("SVG enthält Skript")
	}
}
