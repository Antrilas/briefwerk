# Briefwerk

DIN-5008-Briefe als PDF/A – selbst gehostet, schlank und millimetergenau.

Briefwerk setzt Geschäfts- und Privatbriefe nach **DIN 5008** (Form A und B) mit
[Typst](https://typst.app). Brieftexte werden in **Markdown** geschrieben, das
Ergebnis ist ein archivtaugliches **PDF/A**.

> **Status:** Phase 1 (Grundgerüst). Layout, PDF-Erzeugung, Docker-Image und CI
> stehen; Adressbuch, Vorlagen, Editor, Archiv und Serienbrief folgen.

## Merkmale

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
- **Wenig RAM:** etwa 15 MB im Leerlauf. Typst läuft nur während des Renderns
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

Für ein Backup genügt eine Kopie von `data/`.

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

Voraussetzungen: Go (Version aus `go.mod`) und Typst (Version aus dem `Dockerfile`).

```sh
go test ./...                                   # inkl. DIN-Geometrie-Tests
go run ./cmd/briefwerk serve                    # http://localhost:8080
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
