-- Briefe als eigene, änderbare Datensätze (Entwurf → PDF → heruntergeladen →
-- verschickt). Erzeugte PDFs bleiben unveränderliche Archiveinträge; ein Brief
-- kann mehrere Fassungen haben. Marken sind eigenständig und werden Briefen
-- zugeordnet.

CREATE TABLE letters (
    id         INTEGER PRIMARY KEY,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    kind       TEXT NOT NULL DEFAULT '',  -- '' = Brief, 'sheet' = Adressblatt, 'series' = Serienbrief-Entwurf
    series_id  TEXT,                      -- erzeugter Brief eines Serienbriefs
    subject    TEXT NOT NULL DEFAULT '',
    recipient  TEXT NOT NULL DEFAULT '',  -- Anschrift, eine Zeile je Zeile
    contact_id INTEGER,                   -- ohne Fremdschlüssel (Kontakt darf gelöscht werden)
    draft_json TEXT,                      -- Entwurf der Oberfläche
    sent_at    TEXT,                      -- von Hand als verschickt markiert
    search     TEXT NOT NULL DEFAULT ''
);
CREATE INDEX letters_updated ON letters(updated_at);
CREATE INDEX letters_contact ON letters(contact_id) WHERE contact_id IS NOT NULL;
CREATE INDEX letters_series ON letters(series_id) WHERE series_id IS NOT NULL;

-- Jeder bisherige Archiveintrag wird ein Brief mit derselben Nummer.
INSERT INTO letters (id, created_at, updated_at, kind, series_id, subject, recipient, contact_id, draft_json, search)
    SELECT id, created_at, created_at, kind, series_id, subject, recipient, contact_id, draft_json, search FROM archive;

-- Archiveinträge sind unveränderlich; für die Zuordnung einmalig aussetzen.
DROP TRIGGER archive_immutable;
ALTER TABLE archive ADD COLUMN letter_id INTEGER REFERENCES letters(id) ON DELETE CASCADE;
ALTER TABLE archive ADD COLUMN stamp_id INTEGER; -- im PDF gedruckte Marke
UPDATE archive SET letter_id = id;
UPDATE archive SET stamp_id = (SELECT max(s.id) FROM stamps s WHERE s.archive_id = archive.id);
CREATE TRIGGER archive_immutable BEFORE UPDATE ON archive
BEGIN
    SELECT RAISE(ABORT, 'Archiveinträge sind unveränderlich');
END;
CREATE INDEX archive_letter ON archive(letter_id);

-- Marken: Brief, dem sie zugeordnet ist, und der Empfänger als Kontakt (JSON),
-- damit ein Brief beim Zuordnen diesen Empfänger übernehmen kann.
ALTER TABLE stamps ADD COLUMN letter_id INTEGER REFERENCES letters(id) ON DELETE SET NULL;
ALTER TABLE stamps ADD COLUMN contact TEXT NOT NULL DEFAULT 'null';
UPDATE stamps SET letter_id = archive_id WHERE archive_id IS NOT NULL;
CREATE INDEX stamps_letter ON stamps(letter_id) WHERE letter_id IS NOT NULL;

-- Jedes Herunterladen einer Fassung.
CREATE TABLE downloads (
    id          INTEGER PRIMARY KEY,
    archive_id  INTEGER NOT NULL REFERENCES archive(id) ON DELETE CASCADE,
    at          TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    reprint     INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX downloads_archive ON downloads(archive_id);
-- Bisher wurde jeder Brief beim Erzeugen heruntergeladen; Nachdrucke frankierter Briefe dazu.
INSERT INTO downloads (archive_id, at) SELECT id, created_at FROM archive;
INSERT INTO downloads (archive_id, at, reprint)
    SELECT s.archive_id, p.printed_at, 1 FROM stamp_prints p JOIN stamps s ON s.id = p.stamp_id
    WHERE p.reprint = 1 AND s.archive_id IS NOT NULL;
