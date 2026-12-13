-- Phase 2: Bilder, Absenderprofile, Adressbuch

-- Bilder (Logos, Unterschriften). Klein genug für die Datenbank; so bleibt
-- ein Backup eine einzige Datei.
CREATE TABLE images (
    id         INTEGER PRIMARY KEY,
    mime       TEXT NOT NULL,
    sha256     TEXT NOT NULL UNIQUE,
    data       BLOB NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);

CREATE TABLE sender_profiles (
    id                 INTEGER PRIMARY KEY,
    label              TEXT NOT NULL,             -- z. B. "Privat", "Firma"
    name               TEXT NOT NULL,             -- Name im Briefkopf
    tagline            TEXT NOT NULL DEFAULT '',  -- Zeile unter dem Namen
    return_line        TEXT NOT NULL DEFAULT '',  -- Rücksendeangabe
    footer             TEXT NOT NULL DEFAULT '[]',-- JSON: Spalten mit Zeilen
    contact_person     TEXT NOT NULL DEFAULT '',
    phone              TEXT NOT NULL DEFAULT '',
    email              TEXT NOT NULL DEFAULT '',
    website            TEXT NOT NULL DEFAULT '',
    logo_image_id      INTEGER REFERENCES images(id) ON DELETE SET NULL,
    signature_image_id INTEGER REFERENCES images(id) ON DELETE SET NULL,
    signature_name     TEXT NOT NULL DEFAULT '',
    signature_title    TEXT NOT NULL DEFAULT '',
    signature_company  TEXT NOT NULL DEFAULT '',
    is_default         INTEGER NOT NULL DEFAULT 0,
    created_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    updated_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);

CREATE TABLE contacts (
    id            INTEGER PRIMARY KEY,
    salutation    TEXT NOT NULL DEFAULT '',  -- frau | herr | divers | '' (keine Person)
    title         TEXT NOT NULL DEFAULT '',  -- akademischer Titel, z. B. "Dr."
    first_name    TEXT NOT NULL DEFAULT '',
    last_name     TEXT NOT NULL DEFAULT '',
    company       TEXT NOT NULL DEFAULT '',
    department    TEXT NOT NULL DEFAULT '',
    address_extra TEXT NOT NULL DEFAULT '',  -- Adresszusatz, z. B. "c/o", "Postfach"
    street        TEXT NOT NULL DEFAULT '',
    postcode      TEXT NOT NULL DEFAULT '',
    city          TEXT NOT NULL DEFAULT '',
    country       TEXT NOT NULL DEFAULT '',  -- leer = Deutschland
    email         TEXT NOT NULL DEFAULT '',
    phone         TEXT NOT NULL DEFAULT '',
    notes         TEXT NOT NULL DEFAULT '',
    tags          TEXT NOT NULL DEFAULT '[]', -- JSON-Array
    fields        TEXT NOT NULL DEFAULT '{}', -- JSON-Objekt, eigene Felder (Kundennummer …)
    search        TEXT NOT NULL DEFAULT '',   -- normalisierter Suchtext
    dedupe_key    TEXT NOT NULL DEFAULT '',   -- für die Dubletten-Erkennung
    use_count     INTEGER NOT NULL DEFAULT 0,
    last_used_at  TEXT,
    created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    updated_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);

CREATE INDEX contacts_dedupe ON contacts(dedupe_key);
CREATE INDEX contacts_usage ON contacts(use_count DESC, last_used_at DESC);
