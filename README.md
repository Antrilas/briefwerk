# Briefwerk

DIN-5008-Briefe als PDF/A – selbst gehostet, schlank und millimetergenau.

Briefwerk setzt Geschäfts- und Privatbriefe nach **DIN 5008** (Form A und B) mit
[Typst](https://typst.app). Brieftexte werden in **Markdown** geschrieben, das
Ergebnis ist ein archivtaugliches **PDF/A**.

> **Status:** Phase 2. Layout, PDF-Erzeugung, Absenderprofile, Adressbuch und
> Brief-Editor mit Live-Vorschau stehen; Vorlagen, Archiv und Serienbrief folgen.

## Merkmale

- **Brief-Editor mit Live-Vorschau:** Absender wählen, Empfänger aus dem Adressbuch
  suchen oder neu eingeben, Text in Markdown. Der Entwurf bleibt im Browser erhalten.
- **Absenderprofile:** mehrere Profile (z. B. privat, Firma) mit Briefkopf, Logo,
  Rücksendeangabe, Kontaktdaten für den Infoblock, Fußzeile und Unterschrift (auch als Bild).
- **Adressbuch**
  - Anschrift und Anrede werden nach DIN 5008 gebildet („Frau Dr. Anna Beispiel“,
    „Sehr geehrte Frau Dr. Beispiel,“, Auslandsanschrift mit Land in Großbuchstaben)
  - Suche tolerant gegenüber Umlauten (ü/ue), sortiert nach Häufigkeit der Verwendung
  - neue Empfänger werden nach dem Erzeugen des PDFs zur Übernahme angeboten
  - Dubletten-Erkennung (auch bei „Str.“/„Straße“ oder „Müller“/„Mueller“)
  - Tags, eigene Felder (z. B. Kundennummer), Import und Export als vCard und CSV

- **DIN 5008 Form A und B:** Anschriftfeld mit Zusatz- und Vermerkzone,
  Informationsblock, Falz- und Lochmarken, Seitenzählung „Seite x von y“.
  Die Positionen werden bei jedem Build automatisch nachgemessen.
- **Markdown im Brieftext:** fett, kursiv, Listen, Tabellen, Zwischenüberschriften,
  Seitenumbruch mit `<pagebreak>`. Deutsche Anführungszeichen („…“) entstehen automatisch.
- **Zwei Ausgabe-Modi**
  - **Flach (Versand):** PDF/A-2u ohne eingebettete Dateien und ohne Autorenangabe,
    gut zum Verschicken per E-Mail.
  - **Mit Quelldaten (Archiv):** PDF/A-3u mit eingebettetem JSON; der Brief lässt
    sich daraus später wiederherstellen.
- **Wenig RAM:** unter 10 MB im Leerlauf (gemessen im Container). Typst läuft nur während des Renderns
  als kurzer Prozess.
- **Offline:** Schriften (Source Sans 3) und Typst-Pakete sind im Image enthalten.

## Betrieb mit Docker

```yaml
services:
  briefwerk:
    image: ghcr.io/antrilas/briefwerk:latest
    restart: unless-stopped
    user: "1000:1000"          # Eigentümer des Ordners ./data
    ports:
      - "127.0.0.1:8080:8080"  # Reverse Proxy davor
    volumes:
      - ./data:/data
    environment:
      TZ: Europe/Berlin
    read_only: true
    cap_drop: [ALL]
    security_opt: [no-new-privileges:true]
    mem_limit: 256m
```

```sh
mkdir -p data && docker compose up -d
```

Briefwerk hat **keine eigene Anmeldung**. Es ist für eine Person gedacht und
gehört hinter einen Reverse Proxy mit Zugangsschutz (z. B. Basic Auth,
Authelia, Authentik).

### Daten und Backup

Alles Veränderliche liegt im Volume `/data`:

| Pfad | Inhalt |
|---|---|
| `briefwerk.db` | SQLite-Datenbank |
| `.cache/` | entpackte Schriften und Arbeitsordner; kann gelöscht werden |

Die Datenbank enthält Adressbuch, Absenderprofile samt Logos und Unterschriften.
Für ein Backup genügt eine Kopie von `data/`. Das Adressbuch lässt sich zusätzlich
jederzeit als vCard oder CSV exportieren.

### Image-Tags

| Tag | Bedeutung |
|---|---|
| `latest`, `1.2.3`, `1.2` | Releases (Git-Tag `v1.2.3`) |
| `edge` | aktueller Stand von `main` |
| `sha-abc1234` | ein bestimmter Commit |

### Umgebungsvariablen

| Variable | Standard | Bedeutung |
|---|---|---|
| `BRIEFWERK_ADDR` | `:8080` | Adresse und Port |
| `BRIEFWERK_DATA` | `/data` | Datenverzeichnis |
| `BRIEFWERK_RENDER_JOBS` | `1` | Threads je Render-Vorgang |
| `BRIEFWERK_RENDER_CONCURRENCY` | `1` | gleichzeitige Render-Vorgänge |
| `TZ` | `Europe/Berlin` | Zeitzone für das Briefdatum |
| `GOMEMLIMIT` | `48MiB` | weiches Speicherlimit des Go-Prozesses |

## Entwicklung

Voraussetzungen: Go (Version aus `go.mod`), Node.js 26 und Typst (Version aus dem `Dockerfile`).

```sh
(cd web/ui && npm ci && npm run build)          # Weboberfläche → web/static/app
go test ./...                                   # inkl. DIN-Geometrie-Tests
go run ./cmd/briefwerk serve                    # http://localhost:8080
(cd web/ui && npm run dev)                      # Oberfläche mit Hot Reload, /api → :8080
go run ./cmd/briefwerk sample > brief.json      # Beispielbrief
go run ./cmd/briefwerk render -mode flat brief.json brief.pdf
```

Das Layout liegt in [`assets/layouts/din5008`](assets/layouts/din5008). Unsichtbare
Messpunkte (`<bw-probe>`) erlauben es den Tests, Anschriftfeld, Infoblock und
Marken auf 0,05 mm genau zu prüfen. Die CI prüft zusätzlich jedes Beispiel-PDF mit
[veraPDF](https://verapdf.org) auf PDF/A-Konformität und misst den RAM-Bedarf des Images.

## Lizenz

[MIT](LICENSE). Mitgelieferte Schrift: Source Sans 3 (SIL Open Font License 1.1).
Typst-Paket `cmarker` (MIT).
