-- Grundeinstellungen der Instanz. Fachliche Tabellen (Adressbuch, Vorlagen,
-- Archiv) folgen mit den jeweiligen Phasen als eigene Migrationen.
CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

INSERT INTO settings(key, value) VALUES ('created_at', strftime('%Y-%m-%dT%H:%M:%SZ', 'now'));
