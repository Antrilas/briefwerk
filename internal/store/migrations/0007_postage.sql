-- Phase 7: Porto per INTERNETMARKE

-- Absenderanschrift für die Post (Rücksendeangabe der Marke), JSON
-- {name, additional_name, street, extra, postcode, city, country(ISO-3)}
ALTER TABLE sender_profiles ADD COLUMN postage_address TEXT NOT NULL DEFAULT '{}';

-- Gekaufte Marken. Die Zeile bleibt, auch wenn der Archiveintrag gelöscht wird.
CREATE TABLE stamps (
    id            INTEGER PRIMARY KEY,
    created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    archive_id    INTEGER REFERENCES archive(id) ON DELETE SET NULL,
    shop_order_id TEXT NOT NULL,
    voucher_id    TEXT NOT NULL UNIQUE,     -- national zugleich Sendungsnummer
    track_id      TEXT NOT NULL DEFAULT '', -- nur internationale Einschreiben
    product_code  INTEGER NOT NULL,
    product_name  TEXT NOT NULL,
    price_cents   INTEGER NOT NULL,
    receiver      TEXT NOT NULL,            -- Anschrift wie an die Post gesendet (JSON)
    png           BLOB NOT NULL,            -- Marke mit Anschrift, 300 dpi
    refund_id     TEXT NOT NULL DEFAULT '', -- shopRetoureId
    refund_status TEXT NOT NULL DEFAULT '', -- '' | open | refunded | rejected
    refund_at     TEXT
);
CREATE INDEX stamps_archive ON stamps(archive_id);
CREATE INDEX stamps_created ON stamps(created_at);

-- Jede Ausgabe eines PDFs mit Marke (erster Druck und Nachdrucke).
CREATE TABLE stamp_prints (
    id         INTEGER PRIMARY KEY,
    stamp_id   INTEGER NOT NULL REFERENCES stamps(id) ON DELETE CASCADE,
    printed_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    reprint    INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX stamp_prints_stamp ON stamp_prints(stamp_id);
