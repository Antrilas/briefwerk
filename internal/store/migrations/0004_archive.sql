-- Phase 5: Archiv. Einträge sind unveränderlich (nur Anlegen und Löschen).

CREATE TABLE archive (
    id                INTEGER PRIMARY KEY,
    created_at        TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    series_id         TEXT,                -- Serienbrief (Phase 6)
    letter_date       TEXT NOT NULL,       -- Briefdatum TT.MM.JJJJ
    subject           TEXT NOT NULL,
    recipient         TEXT NOT NULL,       -- Anschrift, eine Zeile je Zeile
    contact_id        INTEGER,             -- Kontakt (falls aus dem Adressbuch), ohne Fremdschlüssel
    template_id       INTEGER,
    template_name     TEXT NOT NULL DEFAULT '',
    sender_name       TEXT NOT NULL DEFAULT '',
    letter_json       TEXT NOT NULL,       -- vollständiger Brief, wie gerendert (Platzhalter ersetzt)
    draft_json        TEXT,                -- Editor-Entwurf zum Wiederherstellen
    logo_image_id     INTEGER,             -- verwendete Bilder bleiben erhalten
    signature_image_id INTEGER,
    typst_version     TEXT NOT NULL,
    app_version       TEXT NOT NULL,
    search            TEXT NOT NULL DEFAULT ''
);
CREATE INDEX archive_created ON archive(created_at);
CREATE INDEX archive_series ON archive(series_id) WHERE series_id IS NOT NULL;
CREATE INDEX archive_contact ON archive(contact_id) WHERE contact_id IS NOT NULL;

CREATE TABLE archive_files (
    id         INTEGER PRIMARY KEY,
    archive_id INTEGER NOT NULL REFERENCES archive(id) ON DELETE CASCADE,
    mode       TEXT NOT NULL,                 -- flat | source
    pdf_a      TEXT NOT NULL,                 -- a-2u | a-3u
    filename   TEXT NOT NULL,
    sha256     TEXT NOT NULL,
    size       INTEGER NOT NULL,
    data       BLOB NOT NULL
);
CREATE INDEX archive_files_archive ON archive_files(archive_id);

CREATE TRIGGER archive_immutable BEFORE UPDATE ON archive
BEGIN
    SELECT RAISE(ABORT, 'Archiveinträge sind unveränderlich');
END;
CREATE TRIGGER archive_files_immutable BEFORE UPDATE ON archive_files
BEGIN
    SELECT RAISE(ABORT, 'Archiveinträge sind unveränderlich');
END;
