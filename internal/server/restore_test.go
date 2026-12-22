package server

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"briefwerk/internal/store"
)

func TestRestoreInBrowser(t *testing.T) {
	var srv *Server
	ts := newTestServerWith(t, func(s *Server) { srv = s })
	add := func(name string) {
		t.Helper()
		if c := call(t, ts, "POST", "/api/contacts", map[string]any{"last_name": name, "city": "Ort"}, nil); c != 201 && c != 200 {
			t.Fatalf("Kontakt: %d", c)
		}
	}
	names := func() string {
		t.Helper()
		st, err := srv.Store.Contacts(t.Context(), store.ContactQuery{})
		if err != nil {
			t.Fatal(err)
		}
		out := ""
		for _, c := range st {
			out += c.LastName + " "
		}
		return out
	}
	add("Vorher")
	var b struct{ Name string }
	if c := call(t, ts, "POST", "/api/backups", nil, &b); c != 201 {
		t.Fatal(c)
	}
	add("Nachher")
	if _, err := srv.Store.DB.Exec(`INSERT INTO stamps (shop_order_id, voucher_id, product_code, product_name, price_cents, receiver, png) VALUES ('1','V1',1,'S',95,'{}',x'')`); err != nil {
		t.Fatal(err)
	}

	var chk struct {
		Stats, Current store.Stats
		StampsLost     int `json:"stamps_lost"`
	}
	if c := call(t, ts, "GET", "/api/backups/"+b.Name+"/check", nil, &chk); c != 200 || chk.Stats.Contacts != 1 || chk.Current.Contacts != 2 || chk.StampsLost != 1 {
		t.Fatalf("Prüfung %d %+v", c, chk)
	}
	var res struct{ Saved string }
	if c := call(t, ts, "POST", "/api/backups/"+b.Name+"/restore", map[string]any{}, &res); c != 200 || res.Saved == "" || res.Saved == b.Name {
		t.Fatalf("Wiederherstellen %d %+v", c, res)
	}
	if n := names(); n != "Vorher " {
		t.Fatalf("nach Wiederherstellen: %q", n)
	}
	add("Neu") // Datenbank bleibt beschreibbar

	// der vorherige Stand lässt sich als Datei hochladen und zurückholen
	data, err := os.ReadFile(filepath.Join(srv.BackupDir, res.Saved))
	if err != nil {
		t.Fatal(err)
	}
	put := func(body []byte, typ string) int {
		t.Helper()
		req, _ := http.NewRequest("PUT", ts.URL+"/api/backups/upload", bytes.NewReader(body))
		req.Header.Set("Content-Type", typ)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, r.Body)
		r.Body.Close()
		return r.StatusCode
	}
	if c := put(data, "text/plain"); c != 415 {
		t.Fatalf("Content-Type: %d", c)
	}
	if c := put([]byte("kein sqlite"), "application/vnd.sqlite3"); c != 422 {
		t.Fatalf("Unsinn: %d", c)
	}
	if c := call(t, ts, "GET", "/api/backups/upload/check", nil, nil); c != 404 {
		t.Fatalf("Unsinn blieb liegen: %d", c)
	}
	if c := put(data, "application/vnd.sqlite3"); c != 200 {
		t.Fatalf("Hochladen: %d", c)
	}
	if c := call(t, ts, "POST", "/api/backups/upload/restore", map[string]any{}, &res); c != 200 {
		t.Fatalf("Upload wiederherstellen: %d", c)
	}
	if n := names(); n != "Nachher Vorher " && n != "Vorher Nachher " {
		t.Fatalf("nach Upload: %q", n)
	}
	// keine Arbeitsdateien übrig
	left, _ := filepath.Glob(filepath.Join(srv.BackupDir, ".*"))
	if len(left) != 0 {
		t.Fatalf("Reste: %v", left)
	}
	// ohne JSON-Content-Type (fremde Webseite) und mit fremden Pfaden nicht
	r, err := http.Post(ts.URL+"/api/backups/"+b.Name+"/restore", "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != 415 {
		t.Fatalf("CSRF: %d", r.StatusCode)
	}
	if c := call(t, ts, "POST", "/api/backups/..%2Ft.db/restore", map[string]any{}, nil); c != 404 {
		t.Fatalf("Pfad: %d", c)
	}
}

// Ein Backup einer neueren Version darf die Daten nicht anfassen.
func TestRestoreNewerSchema(t *testing.T) {
	var srv *Server
	ts := newTestServerWith(t, func(s *Server) { srv = s })
	name := "briefwerk-2026-01-01_000000.db"
	path := filepath.Join(srv.BackupDir, name)
	if err := srv.Store.Backup(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.Exec(`INSERT INTO schema_migrations(version) VALUES (9999)`); err != nil {
		t.Fatal(err)
	}
	st.Close()
	if c := call(t, ts, "POST", "/api/backups/"+name+"/restore", map[string]any{}, nil); c != 422 {
		t.Fatalf("neueres Schema: %d", c)
	}
}
