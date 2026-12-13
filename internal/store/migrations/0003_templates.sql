-- Phase 3: Vorlagen

CREATE TABLE templates (
    id                INTEGER PRIMARY KEY,
    name              TEXT NOT NULL,
    icon              TEXT NOT NULL DEFAULT '',
    sort              INTEGER NOT NULL DEFAULT 0,
    layout            TEXT NOT NULL DEFAULT 'din5008', -- eingebautes oder eigenes Layout
    form              TEXT NOT NULL DEFAULT 'B',       -- DIN 5008 Form A oder B
    marks             INTEGER NOT NULL DEFAULT 1,      -- Falz- und Lochmarken
    footer_every_page INTEGER NOT NULL DEFAULT 0,
    ref_style         TEXT NOT NULL DEFAULT 'block',   -- block = Infoblock, line = Bezugszeichenzeile
    output_mode       TEXT NOT NULL DEFAULT 'flat',    -- flat | source
    sender_id         INTEGER REFERENCES sender_profiles(id) ON DELETE SET NULL,
    fields            TEXT NOT NULL DEFAULT '{}',      -- JSON: Feldkonfiguration
    custom_fields     TEXT NOT NULL DEFAULT '[]',      -- JSON: eigene Infoblock-Felder
    created_at        TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    updated_at        TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);

-- Startvorlagen; fehlende Bausteine ergänzt die Anwendung mit Standardwerten.
INSERT INTO templates (name, sort, fields) VALUES
    ('Privat', 1, '{"your_ref":{"visible":false},"your_date":{"visible":false},"our_ref":{"visible":false}}'),
    ('Geschäftlich', 2, '{}');

-- Bevorzugte Vorlage je Kontakt (z. B. Finanzamt → Geschäftlich)
ALTER TABLE contacts ADD COLUMN preferred_template_id INTEGER REFERENCES templates(id) ON DELETE SET NULL;
