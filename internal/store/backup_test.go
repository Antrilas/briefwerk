package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"briefwerk/internal/contact"
)

func TestBackupRotateAndRestore(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "briefwerk.db")
	s, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	c := contact.Contact{LastName: "Vorher", City: "Ort"}
	if err := s.SaveContact(ctx, &c); err != nil {
		t.Fatal(err)
	}
	bdir := filepath.Join(dir, "backups")
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)

	// erstes Backup sofort, danach erst wieder nach Ablauf des Intervalls
	name, err := s.AutoBackup(ctx, bdir, t0, 24*time.Hour, 3)
	if err != nil || name == "" {
		t.Fatalf("erstes Backup: %q %v", name, err)
	}
	if name, _ := s.AutoBackup(ctx, bdir, time.Now(), 24*time.Hour, 3); name != "" {
		t.Fatalf("zu früh: %s", name)
	}
	// Rotation: höchstens 3 behalten
	for i := 1; i <= 4; i++ {
		ts := t0.Add(time.Duration(i) * 25 * time.Hour)
		name, err := s.AutoBackup(ctx, bdir, ts, 0, 3)
		if err != nil {
			t.Fatal(err)
		}
		os.Chtimes(filepath.Join(bdir, name), ts, ts)
	}
	list, _ := ListBackups(bdir)
	if len(list) != 3 || list[0].Name != "briefwerk-2026-12-05_070000.db" {
		t.Fatalf("Rotation: %+v", list)
	}
	backup := filepath.Join(bdir, list[0].Name)
	st, err := CheckBackup(ctx, backup, SchemaVersion())
	if err != nil || st.Contacts != 1 {
		t.Fatalf("Prüfung: %v %+v", err, st)
	}

	// nach dem Backup geändert …
	c2 := contact.Contact{LastName: "Nachher", City: "Ort"}
	s.SaveContact(ctx, &c2)
	s.Close()

	// … und wiederhergestellt: der spätere Kontakt ist weg, die alte DB bleibt erhalten
	kept, err := Restore(ctx, backup, dbPath)
	if err != nil || kept == "" {
		t.Fatalf("Restore: %v %q", err, kept)
	}
	s, _ = Open(ctx, dbPath)
	defer s.Close()
	got, _ := s.Contacts(ctx, ContactQuery{})
	if len(got) != 1 || got[0].LastName != "Vorher" {
		t.Fatalf("nach Restore: %+v", got)
	}
	if st, err := CheckBackup(ctx, kept, SchemaVersion()); err != nil || st.Contacts != 2 {
		t.Fatalf("alte DB: %v %+v", err, st)
	}

	// Unsinn wird abgelehnt
	junk := filepath.Join(dir, "junk.db")
	os.WriteFile(junk, []byte("kein sqlite"), 0o600)
	if _, err := Restore(ctx, junk, dbPath); err == nil {
		t.Fatal("ungültiges Backup akzeptiert")
	}
}
