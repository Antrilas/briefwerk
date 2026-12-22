# Briefwerk

DIN-5008-Briefe als PDF/A – selbst gehostet, schlank und millimetergenau.

Briefwerk setzt Geschäfts- und Privatbriefe nach **DIN 5008** (Form A und B) mit
[Typst](https://typst.app). Brieftexte werden in **Markdown** geschrieben, das
Ergebnis ist ein archivtaugliches **PDF/A**.

> **Status:** Phase 7 (Porto). Layout, PDF-Erzeugung, Absenderprofile, Adressbuch,
> Vorlagen, Brief-Editor mit Live-Vorschau, Briefliste, Serienbrief, Adressblatt, Backups,
> die Übergabe an Paperless-ngx und Porto per INTERNETMARKE stehen.

## Merkmale

- **Brief-Editor mit Live-Vorschau:** Vorlage wählen, Empfänger aus dem Adressbuch
  suchen oder neu eingeben, Text in Markdown mit Formatierungsleiste (fett, kursiv,
  Listen, Tabellen). Der Editor (CodeMirror) hebt Markdown und Platzhalter hervor
  und schlägt nach `{{` passende Platzhalter samt Wert vor. Die Vorschau zeigt die
  Seiten direkt (ohne PDF-Betrachter) mit Seitenwechsel und Zoom. Der Entwurf
  bleibt im Browser erhalten.
- **Vorlagen** (z. B. Privat, Geschäftlich 1, 2, …)
  - je Baustein (Vermerk, Bezugszeichen, Betreff, Anrede, Text, Gruß, Anlagen, Verteiler):
    sichtbar, Pflicht, gesperrt, Standardwert und eigene Bezeichnung
  - eigene Felder im Infoblock, z. B. „Kundennummer“
  - Absender, Form A/B, Infoblock oder Bezugszeichenzeile, Falzmarken und
    Standard-Ausgabemodus je Vorlage
  - Wechsel der Vorlage behält eingegebene Inhalte; Kontakte können eine bevorzugte
    Vorlage haben
  - Export und Import als JSON-Datei
- **Platzhalter** wie `{{heute}}`, `{{empfaenger.anrede}}`, `{{absender.name}}` oder
  `{{empfaenger.kundennummer}}` (eigenes Kontaktfeld) in allen Textbausteinen
- **Absenderprofile:** mehrere Profile (z. B. privat, Firma) mit Briefkopf, Logo,
  Rücksendeangabe, Kontaktdaten für den Infoblock, Fußzeile und Unterschrift (auch als Bild).
- **Adressbuch**
  - Anschrift und Anrede werden nach DIN 5008 gebildet („Frau Dr. Anna Beispiel“,
    „Sehr geehrte Frau Dr. Beispiel,“, Auslandsanschrift mit Land in Großbuchstaben)
  - auch für mehrere Personen: „Familie Beispiel“ oder „Herr und Frau Beispiel“
  - Suche tolerant gegenüber Umlauten (ü/ue), sortiert nach Häufigkeit der Verwendung
  - Hinweis bei ungewöhnlichen Postleitzahlen (Deutschland 5 Ziffern, Polen `00-950`,
    mit Umwandlung von `00950`); er warnt nur und sperrt nichts
  - neue Empfänger werden nach dem Erzeugen des PDFs zur Übernahme angeboten
  - Dubletten-Erkennung (auch bei „Str.“/„Straße“ oder „Müller“/„Mueller“)
  - Tags, eigene Felder (z. B. Kundennummer), Import und Export als vCard und CSV

- **DIN 5008 Form A und B:** Anschriftfeld mit Zusatz- und Vermerkzone,
  Informationsblock oder Bezugszeichenzeile, Falz- und Lochmarken, Seitenzählung „Seite x von y“.
  Die Positionen werden bei jedem Build automatisch nachgemessen.
- **Markdown im Brieftext:** fett, kursiv, Listen, Tabellen, Zwischenüberschriften,
  Seitenumbruch mit `<pagebreak>`. Deutsche Anführungszeichen („…“) entstehen automatisch.
- **Ausgabe-Modi** (bei jedem Brief wählbar, Vorgabe aus der Vorlage)
  - **Flach (Versand):** PDF/A-2u ohne eingebettete Dateien und ohne Autorenangabe,
    gut zum Verschicken per E-Mail.
  - **Mit Quelldaten (Archiv):** PDF/A-3u mit eingebettetem JSON; der Brief lässt
    sich daraus später wiederherstellen („Brief aus PDF“ in der Briefliste).
  - **Beide:** ein ZIP mit `…-versand.pdf` und `…-archiv.pdf`.
- **Serienbrief:** ein Brief an viele Empfänger aus dem Adressbuch (Suche, Tags,
  „alle Treffer“, bis 500). Platzhalter wie `{{empfaenger.anrede}}` werden je
  Empfänger ersetzt; die Vorschau lässt sich auf jeden Empfänger umschalten.
  Ergebnis: ein PDF zum Drucken mit allen Briefen, ein ZIP mit einem PDF je
  Empfänger oder beides. Für den beidseitigen Druck fügt Briefwerk auf Wunsch
  Leerseiten ein, damit jeder Brief auf einem neuen Blatt beginnt. Jeder Empfänger bekommt einen
  eigenen Brief in der Briefliste, als Serie erkennbar. Fehlt bei einem Empfänger etwas, wird nichts erzeugt.
- **Adressblatt:** eine Seite nur mit Briefkopf, Rücksendeangabe, Anschrift und
  Infoblock, optional mit Betreff und Anlagen – zum Vorlegen vor ein Formular ohne
  eigenes Adressfeld im Fensterumschlag (DL, C5 gefaltet oder C4). Die Anschrift
  steht genau wie im Brief nach DIN 5008; das Adressblatt steht in der Briefliste wie ein Brief.
- **Briefliste:** Jeder Brief wird beim Schreiben laufend auf dem Server
  gespeichert (von jedem Gerät erreichbar) und steht in der Liste mit den Spalten
  Empfänger, Betreff, Marke, PDF erzeugt, Heruntergeladen, Verschickt und Paperless;
  Filter: Entwürfe, nicht verschickt, verschickt, Kontakt, Suche. Im Editor sind
  die Schritte getrennte Knöpfe: **PDF erzeugen** legt eine Fassung ab,
  **Herunterladen** gibt sie aus (wird vermerkt), **Als verschickt markieren**
  setzt das Datum. Erzeugte Fassungen sind unveränderlich (PDFs, Briefdaten,
  SHA-256-Prüfsummen, Typst-Version; die Datenbank verhindert Änderungen); wird
  der Brief danach geändert, entsteht beim nächsten Erzeugen eine neue Fassung.
  Im Kontaktdialog führt „Briefe (n)“ zu den Briefen an diesen Kontakt.
- **Paperless-ngx (optional, abschaltbar):** Briefe gehen nur dann an Paperless,
  wenn beim Erzeugen „an Paperless“ angehakt ist (Vorauswahl je Vorlage) oder
  sie in der Briefliste mit „An Paperless senden“ übergeben werden. Der Status steht in
  der Briefliste; fehlgeschlagene Übergaben lassen sich erneut senden.
- **Porto per INTERNETMARKE (optional, abschaltbar):** Einzelbrief oder
  Adressblatt mit Internetmarke der Deutschen Post frankieren. Die Post liefert
  Rücksendeangabe, Marke und Anschrift als ein Bild; Briefwerk setzt es
  unverändert in Originalgröße ins Anschriftfeld (Fensterumschlag). Marken sind
  eigenständig: kaufen im Brief („Marke kaufen …“) oder unter **Marken** für einen
  Kontakt bzw. eine Anschrift; eine freie Marke lässt sich einem Brief zuordnen,
  der dann ihren Empfänger übernimmt. Gekauft wird erst nach einer Bestätigung
  mit Preis; Tageslimit, Preisprüfung gegen die Products API der Post. Briefwerk
  zeigt Sendungsnummer und Gültigkeit, warnt vor einem Nachdruck (und vermerkt
  ihn) und beantragt Erstattungen.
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
| `backups/` | automatische Backups (siehe unten) |
| `.cache/` | entpackte Schriften und Arbeitsordner; kann gelöscht werden |
| `layouts/` | optional: eigene Layouts (siehe unten) |

Die Datenbank enthält Adressbuch, Absenderprofile samt Logos und Unterschriften,
Vorlagen und das Archiv mit allen erzeugten PDFs (rund 40 KB je PDF).

**Automatische Backups:** Briefwerk legt einmal täglich eine konsistente Kopie
der Datenbank unter `data/backups/` an und behält die letzten 14
(`BRIEFWERK_BACKUP_KEEP`, `0` schaltet ab). Auf der Seite **System** siehst du
die Backups, kannst sofort eins anlegen und sie herunterladen. Da die Backups
im selben Ordner liegen, kopiere `data/` (oder `data/backups/`) zusätzlich
regelmäßig auf einen anderen Rechner.

Backup von außen, z. B. per Cron, auch bei laufendem Briefwerk:

```sh
docker exec briefwerk /app/briefwerk backup
```

**Wiederherstellen** geht auf der Seite **System**, ohne Neustart: ein Backup aus
der Liste wählen oder mit „Backup hochladen …“ eine Datei vom eigenen Rechner
nehmen (auch für den Umzug auf einen anderen Server). Briefwerk prüft die Datei,
zeigt, was sich ändert, und sichert den jetzigen Stand vorher als Backup. Begrenzt
der Reverse Proxy die Upload-Größe (nginx: `client_max_body_size`), dort erhöhen.

Startet Briefwerk nicht mehr, geht es auch von der Kommandozeile, dann nur bei
gestopptem Briefwerk (eine Sperre im Datenordner verhindert es sonst). Die bisherige Datenbank bleibt als
`briefwerk.db.vor-wiederherstellung-…` erhalten:

```sh
docker compose stop briefwerk
docker compose run --rm briefwerk restore briefwerk-2026-12-13_030000.db
docker compose start briefwerk
```

Ein Dateiname ohne Pfad wird in `data/backups/` gesucht. Ältere Backups werden
beim Start automatisch auf den aktuellen Stand gebracht; Backups einer neueren
Briefwerk-Version werden abgelehnt.

Das Adressbuch lässt sich zusätzlich jederzeit als vCard oder CSV exportieren.

### Paperless-ngx

Die Anbindung ist ausgeschaltet, solange `BRIEFWERK_PAPERLESS=on` fehlt. Briefwerk
nutzt nur den dokumentierten Upload `POST /api/documents/post_document/` mit
einem API-Token (in Paperless unter „Mein Profil“ erzeugen):

```yaml
    environment:
      BRIEFWERK_PAPERLESS: "on"
      BRIEFWERK_PAPERLESS_URL: "http://paperless:8000"
      BRIEFWERK_PAPERLESS_TOKEN_FILE: /run/secrets/paperless_token
      BRIEFWERK_PAPERLESS_TAGS: "12"            # optional: Tag-IDs, kommagetrennt
      BRIEFWERK_PAPERLESS_DOCUMENT_TYPE: "4"    # optional: Dokumenttyp-ID
```

Übergeben wird die Fassung mit Quelldaten (sonst die flache), mit dem Betreff als
Titel und dem Briefdatum als Erstellungsdatum. Die Übergabe läuft im Hintergrund;
das Erzeugen des Briefs wartet nie auf Paperless. Ob Paperless das Dokument danach
angelegt hat (z. B. kein Duplikat), zeigt Paperless unter „Aufgaben“. Ist die
Anbindung eingeschaltet, aber unvollständig konfiguriert, startet Briefwerk nicht.

### Porto (INTERNETMARKE)

Ausgeschaltet, solange `BRIEFWERK_PORTO=on` fehlt. Nötig sind:

1. eine **Portokasse** der Deutschen Post (nur für Unternehmer),
2. eine **App im DHL Developer Portal** mit der API „Post DE Internetmarke“
   (liefert API Key und API Secret),
3. die **Freigabe der App** in der Portokasse unter „Meine Daten →
   Geschäftsanwendungen“.

```yaml
    environment:
      BRIEFWERK_PORTO: "on"
      BRIEFWERK_PORTO_API_KEY_FILE: /run/secrets/im_api_key
      BRIEFWERK_PORTO_API_SECRET_FILE: /run/secrets/im_api_secret
      BRIEFWERK_PORTO_USER_FILE: /run/secrets/portokasse_user
      BRIEFWERK_PORTO_PASSWORD_FILE: /run/secrets/portokasse_password
      BRIEFWERK_PORTO_LIMIT: "20"     # höchstens 20 € Porto pro Tag
```

Wichtig:

- **Nur hinter einer Anmeldung betreiben.** Briefwerk hat keine eigene; wer die
  Oberfläche erreicht, kann Porto kaufen. Der Reverse-Proxy muss schützen.
- Zum Testen gibt es bei der Post eine **Entwickler-Portokasse**. Deren Marken
  tragen das Wasserzeichen „Muster“ und dürfen **nie verschickt** werden.
- Im Absenderprofil die **Anschrift für die Internetmarke** eintragen; die Post
  druckt daraus die Rücksendeangabe.
- Jede Marke darf nur einmal verwendet werden. Briefwerk vermerkt jede Ausgabe
  eines frankierten PDFs; ein Nachdruck geht nur nach Rückfrage. Eine schon
  ausgegebene Marke lässt sich keinem anderen Brief zuordnen.
- Die Marke wird nie skaliert. Beim Drucken „Tatsächliche Größe“ bzw. 100 %
  wählen, nicht „An Seite anpassen“.
- Erstattung: innerhalb von 14 Tagen unter „Marken“ oder im Brief beantragen; ob erstattet wird,
  entscheidet die Post.
- Die Sendungsnummer (bei Inlandssendungen die Marken-ID) steht unter „Marken“ und im Brief;
  den Status zeigt deutschepost.de/briefstatus.

Ist Porto eingeschaltet, aber unvollständig konfiguriert, startet Briefwerk nicht.

### Eigene Layouts

Wer das Aussehen ändern will, legt unter `data/layouts/<name>/main.typ` ein eigenes
Typst-Layout an (Name: Kleinbuchstaben, Ziffern, `-`, `_`). Es erscheint dann in
der Vorlagen-Verwaltung zur Auswahl. Die Briefdaten stehen in `/letter.json`; das
eingebaute Layout liegt unter `/din5008/` und kann wiederverwendet werden:

```typ
#import "/din5008/lib.typ": letter
#set text(font: "Source Sans 3", fill: rgb("#1f2a44"))
#letter(json("/letter.json"))
```

Weitere Dateien (Bilder, Schriften als Grafik o. Ä.) im selben Ordner sind unter
`/layout/…` erreichbar.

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
| `BRIEFWERK_BACKUP_KEEP` | `14` | Anzahl der täglichen Backups, `0` = aus |
| `BRIEFWERK_PAPERLESS` | aus | `on` schaltet die Übergabe an Paperless-ngx ein |
| `BRIEFWERK_PAPERLESS_URL` | – | Adresse von Paperless, z. B. `http://paperless:8000` |
| `BRIEFWERK_PAPERLESS_TOKEN` | – | API-Token (oder `BRIEFWERK_PAPERLESS_TOKEN_FILE` für Docker-Secrets) |
| `BRIEFWERK_PAPERLESS_TAGS` | – | Tag-IDs für jeden Brief, kommagetrennt |
| `BRIEFWERK_PAPERLESS_DOCUMENT_TYPE` | – | Dokumenttyp-ID |
| `BRIEFWERK_PORTO` | aus | `on` schaltet Porto per INTERNETMARKE ein |
| `BRIEFWERK_PORTO_API_KEY` | – | API Key der App im DHL Developer Portal (oder `…_FILE`) |
| `BRIEFWERK_PORTO_API_SECRET` | – | API Secret der App (oder `…_FILE`) |
| `BRIEFWERK_PORTO_USER` | – | E-Mail der Portokasse (oder `…_FILE`) |
| `BRIEFWERK_PORTO_PASSWORD` | – | Passwort der Portokasse (oder `…_FILE`) |
| `BRIEFWERK_PORTO_LIMIT` | `20` | höchstens so viele Euro Porto pro Tag |
| `TZ` | `Europe/Berlin` | Zeitzone für das Briefdatum und die Backup-Namen |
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
