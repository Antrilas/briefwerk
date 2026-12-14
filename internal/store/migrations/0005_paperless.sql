-- Phase 9: Übergabe an Paperless-ngx

-- Jede Übergabe eines Archiveintrags (auch Wiederholungen).
CREATE TABLE paperless_uploads (
    id         INTEGER PRIMARY KEY,
    archive_id INTEGER NOT NULL REFERENCES archive(id) ON DELETE CASCADE,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    status     TEXT NOT NULL DEFAULT 'pending',  -- pending | ok | error
    task_id    TEXT NOT NULL DEFAULT '',         -- UUID der Paperless-Verarbeitung
    error      TEXT NOT NULL DEFAULT ''
);
CREATE INDEX paperless_uploads_archive ON paperless_uploads(archive_id);

-- Vorlage: „An Paperless senden“ vorausgewählt
ALTER TABLE templates ADD COLUMN paperless INTEGER NOT NULL DEFAULT 0;
