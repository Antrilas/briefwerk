package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"briefwerk/internal/letter"
	"briefwerk/internal/paperless"
	"briefwerk/internal/store"
)

// fakePaperless nimmt Uploads an wie Paperless-ngx.
type fakePaperless struct {
	mu      sync.Mutex
	uploads []map[string]string // Feld -> Wert, "file" = Dateiname
	fail    atomic.Bool
}

func (f *fakePaperless) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/documents/post_document/" || r.Header.Get("Authorization") != "Token test-token" {
			http.Error(w, "falsch", http.StatusUnauthorized)
			return
		}
		if f.fail.Load() {
			http.Error(w, `{"detail":"kaputt"}`, http.StatusInternalServerError)
			return
		}
		if err := r.ParseMultipartForm(10 << 20); err != nil {
			t.Error(err)
		}
		file, h, err := r.FormFile("document")
		if err != nil {
			t.Error(err)
			return
		}
		data, _ := io.ReadAll(file)
		up := map[string]string{"file": h.Filename, "pdf": fmt.Sprint(strings.HasPrefix(string(data), "%PDF"))}
		for k, v := range r.MultipartForm.Value {
			up[k] = strings.Join(v, ",")
		}
		f.mu.Lock()
		f.uploads = append(f.uploads, up)
		n := len(f.uploads)
		f.mu.Unlock()
		fmt.Fprintf(w, `"task-%d"`, n)
	}
}

// waitPaperless wartet, bis die letzte Übergabe eines Eintrags fertig ist.
func waitPaperless(t *testing.T, ts *httptest.Server, id string) *store.PaperlessUpload {
	t.Helper()
	for i := 0; i < 100; i++ {
		var e store.ArchiveEntry
		call(t, ts, "GET", "/api/archive/"+id, nil, &e)
		if e.Paperless != nil && e.Paperless.Status != "pending" {
			return e.Paperless
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("Paperless-Übergabe endet nicht")
	return nil
}

func TestPaperless(t *testing.T) {
	if !hasTypst() {
		t.Skip("typst fehlt")
	}
	fake := &fakePaperless{}
	pts := httptest.NewServer(fake.handler(t))
	defer pts.Close()
	ts := newTestServerWith(t, func(s *Server) {
		s.Paperless, _ = paperless.New(pts.URL, "test-token", []int{4, 9}, 2)
	})

	var v map[string]any
	call(t, ts, "GET", "/api/version", nil, &v)
	if v["paperless"] != true {
		t.Fatalf("version: %v", v)
	}

	l := letter.Sample()
	l.Date = "14.12.2026"
	raw, _ := json.Marshal(l)

	// ohne Häkchen: keine Übergabe
	res := post(t, ts, "/api/letters", map[string]any{"letter": json.RawMessage(raw), "mode": "flat"})
	idNo := res.Header.Get("X-Briefwerk-Archive-Id")
	if res.StatusCode != 200 || res.Header.Get("X-Briefwerk-Paperless") != "" {
		t.Fatalf("ohne: %d", res.StatusCode)
	}

	// mit Häkchen, Modus "beide": die Fassung mit Quelldaten wird übergeben
	res = post(t, ts, "/api/letters", map[string]any{"letter": json.RawMessage(raw), "mode": "both", "paperless": true})
	id := res.Header.Get("X-Briefwerk-Archive-Id")
	if res.StatusCode != 200 || res.Header.Get("X-Briefwerk-Paperless") != "1" {
		t.Fatalf("mit: %d %q", res.StatusCode, res.Header.Get("X-Briefwerk-Paperless"))
	}
	up := waitPaperless(t, ts, id)
	if up.Status != "ok" || up.TaskID != "task-1" {
		t.Fatalf("Status: %+v", up)
	}
	fake.mu.Lock()
	got := fake.uploads[0]
	fake.mu.Unlock()
	if !strings.HasSuffix(got["file"], "-archiv.pdf") || got["pdf"] != "true" || got["title"] != l.Subject ||
		got["created"] != "2026-12-14" || got["tags"] != "4,9" || got["document_type"] != "2" {
		t.Fatalf("Upload: %v", got)
	}

	// Liste zeigt den Status, der andere Eintrag hat keinen
	var list struct{ Entries []store.ArchiveEntry }
	call(t, ts, "GET", "/api/archive", nil, &list)
	for _, e := range list.Entries {
		if fmt.Sprint(e.ID) == idNo && e.Paperless != nil || fmt.Sprint(e.ID) == id && (e.Paperless == nil || e.Paperless.Status != "ok") {
			t.Fatalf("Liste: %+v", e)
		}
	}

	// Fehler wird vermerkt, erneutes Senden aus dem Archiv klappt danach
	fake.fail.Store(true)
	if code := call(t, ts, "POST", "/api/archive/"+idNo+"/paperless", nil, nil); code != http.StatusAccepted {
		t.Fatalf("senden: %d", code)
	}
	if up := waitPaperless(t, ts, idNo); up.Status != "error" || !strings.Contains(up.Error, "500") {
		t.Fatalf("Fehler: %+v", up)
	}
	fake.fail.Store(false)
	call(t, ts, "POST", "/api/archive/"+idNo+"/paperless", nil, nil)
	if up := waitPaperless(t, ts, idNo); up.Status != "ok" {
		t.Fatalf("erneut: %+v", up)
	}
	if code := call(t, ts, "POST", "/api/archive/999/paperless", nil, nil); code != http.StatusNotFound {
		t.Fatalf("unbekannt: %d", code)
	}

	// System-Seite zeigt Einstellungen, nie den Token
	var sys map[string]any
	call(t, ts, "GET", "/api/system", nil, &sys)
	b, _ := json.Marshal(sys["paperless"])
	if !strings.Contains(string(b), `"enabled":true`) || strings.Contains(string(b), "test-token") {
		t.Fatalf("system: %s", b)
	}
}

func TestPaperlessOff(t *testing.T) {
	ts := newTestServer(t)
	l := letter.Sample()
	raw, _ := json.Marshal(l)
	if code := call(t, ts, "POST", "/api/letters", map[string]any{"letter": json.RawMessage(raw), "paperless": true}, nil); code != http.StatusConflict {
		t.Fatalf("Brief: %d", code)
	}
	if code := call(t, ts, "POST", "/api/series", map[string]any{"letter": json.RawMessage(raw), "paperless": true}, nil); code != http.StatusConflict {
		t.Fatalf("Serie: %d", code)
	}
	if code := call(t, ts, "POST", "/api/archive/1/paperless", nil, nil); code != http.StatusConflict {
		t.Fatalf("senden: %d", code)
	}
	var v map[string]any
	call(t, ts, "GET", "/api/version", nil, &v)
	if v["paperless"] != false {
		t.Fatalf("version: %v", v)
	}
}

func TestTemplatePaperlessFlag(t *testing.T) {
	ts := newTestServer(t)
	var tpl store.Template
	if code := call(t, ts, "POST", "/api/templates", map[string]any{"name": "Mit Paperless", "paperless": true}, &tpl); code != 201 && code != 200 {
		t.Fatalf("anlegen: %d", code)
	}
	var got store.Template
	call(t, ts, "GET", fmt.Sprintf("/api/templates/%d", tpl.ID), nil, &got)
	if !got.Paperless {
		t.Fatalf("Vorlage: %+v", got)
	}
}
