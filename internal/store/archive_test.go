package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

func TestArchiveImmutableAndKeepsImages(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	img, err := s.SaveImage(ctx, []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`))
	if err != nil {
		t.Fatal(err)
	}
	e := ArchiveEntry{
		LetterDate: "13.12.2026", Subject: "Kündigung", Recipient: "Muster GmbH\nHauptstraße 1",
		Letter: json.RawMessage(`{"subject":"Kündigung"}`), Draft: json.RawMessage(`{"fields":{}}`),
		LogoImageID: &img, TypstVersion: "typst 0.15.1", AppVersion: "test",
		Files: []ArchiveFile{NewArchiveFile("flat", "a-2u", "a.pdf", []byte("%PDF-1"))},
	}
	if err := s.AddArchive(ctx, &e); err != nil {
		t.Fatal(err)
	}
	if sum := sha256.Sum256([]byte("%PDF-1")); e.Files[0].SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("Prüfsumme: %q", e.Files[0].SHA256)
	}

	// Änderungen verhindert die Datenbank selbst
	for _, q := range []string{`UPDATE archive SET subject = 'x'`, `UPDATE archive_files SET data = 'x'`} {
		if _, err := s.DB.ExecContext(ctx, q); err == nil || !strings.Contains(err.Error(), "unveränderlich") {
			t.Fatalf("%s: erwartet Fehler, bekam %v", q, err)
		}
	}

	// Bild bleibt erhalten, obwohl kein Absender mehr darauf verweist
	s.DB.ExecContext(ctx, `UPDATE images SET created_at = '2000-01-01T00:00:00Z'`)
	p := SenderProfile{Label: "x", Name: "x"}
	if err := s.SaveSender(ctx, &p); err != nil { // löst Aufräumen aus
		t.Fatal(err)
	}
	if _, _, err := s.Image(ctx, img); err != nil {
		t.Fatalf("Bild des Archivbriefs gelöscht: %v", err)
	}

	got, total, err := s.Archive(ctx, ArchiveQuery{Search: "kuendigung muster"})
	if err != nil || total != 1 || len(got[0].Files) != 1 {
		t.Fatalf("Suche: %v %d %+v", err, total, got)
	}
	full, err := s.ArchiveEntry(ctx, e.ID)
	if err != nil || string(full.Draft) != `{"fields":{}}` {
		t.Fatalf("Eintrag: %v %s", err, full.Draft)
	}
	f, err := s.ArchiveFileData(ctx, e.ID, e.Files[0].ID)
	if err != nil || string(f.Data) != "%PDF-1" {
		t.Fatalf("Datei: %v", err)
	}

	// Löschen entfernt Eintrag, Dateien und das nicht mehr benötigte Bild
	if err := s.DeleteArchive(ctx, e.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	s.DB.QueryRowContext(ctx, `SELECT count(*) FROM archive_files`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d Dateien übrig", n)
	}
	if _, _, err := s.Image(ctx, img); err != ErrNotFound {
		t.Fatalf("Bild nicht aufgeräumt: %v", err)
	}
}
