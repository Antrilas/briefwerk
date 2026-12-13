package server

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"briefwerk/internal/store"
)

func TestSystemBackupAndTagDelete(t *testing.T) {
	ts := newTestServer(t)
	for _, c := range []map[string]any{
		{"last_name": "Test1", "city": "Ort", "tags": []string{"Testdaten"}},
		{"last_name": "Test2", "city": "Ort", "tags": []string{"testdaten", "Kunde"}},
		{"last_name": "Echt", "city": "Ort", "tags": []string{"Kunde"}},
	} {
		if code := call(t, ts, "POST", "/api/contacts", c, nil); code != 201 && code != 200 {
			t.Fatalf("Kontakt anlegen: %d", code)
		}
	}

	var created struct{ Name string }
	if code := call(t, ts, "POST", "/api/backups", nil, &created); code != 201 || created.Name == "" {
		t.Fatalf("Backup: %d %+v", code, created)
	}
	var info struct {
		Stats   store.Stats        `json:"stats"`
		Backups []store.BackupInfo `json:"backups"`
		DBSize  int64              `json:"db_size"`
	}
	call(t, ts, "GET", "/api/system", nil, &info)
	if info.Stats.Contacts != 3 || len(info.Backups) != 1 || info.Backups[0].Name != created.Name || info.DBSize == 0 {
		t.Fatalf("System: %+v", info)
	}
	res, _ := http.Get(ts.URL + "/api/backups/" + created.Name)
	head := make([]byte, 16)
	io.ReadFull(res.Body, head)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.HasPrefix(string(head), "SQLite format 3") {
		t.Fatalf("Download: %d %q", res.StatusCode, head)
	}
	// Pfade außerhalb des Backup-Ordners sind nicht erreichbar
	for _, bad := range []string{"..%2Ft.db", "t.db", "briefwerk-..%2F..%2Ft.db"} {
		if res, _ := http.Get(ts.URL + "/api/backups/" + bad); res.StatusCode != 404 {
			t.Fatalf("%s: %d", bad, res.StatusCode)
		}
	}

	// Löschen nach Tag (ohne Tag: nichts)
	if code := call(t, ts, "DELETE", "/api/contacts", nil, nil); code != 400 {
		t.Fatalf("ohne Tag: %d", code)
	}
	var del struct{ Deleted int }
	call(t, ts, "DELETE", "/api/contacts?tag=TESTDATEN", nil, &del)
	if del.Deleted != 2 {
		t.Fatalf("gelöscht: %d", del.Deleted)
	}
	var left []map[string]any
	call(t, ts, "GET", "/api/contacts", nil, &left)
	if len(left) != 1 || left[0]["last_name"] != "Echt" {
		t.Fatalf("übrig: %+v", left)
	}
}
