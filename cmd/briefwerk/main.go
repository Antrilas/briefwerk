// Briefwerk – DIN-5008-Briefe als PDF/A.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"briefwerk/internal/internetmarke"
	"briefwerk/internal/letter"
	"briefwerk/internal/paperless"
	"briefwerk/internal/render"
	"briefwerk/internal/server"
	"briefwerk/internal/store"
)

// version wird beim Build per -ldflags gesetzt.
var version = "dev"

type config struct {
	Addr        string
	DataDir     string
	Typst       string
	Jobs        int
	Concurrency int
	TZ          string
	BackupKeep  int
	// Paperless-ngx: nur mit BRIEFWERK_PAPERLESS=on aktiv
	Paperless        bool
	PaperlessURL     string
	PaperlessToken   string
	PaperlessTags    string
	PaperlessDocType string
	// INTERNETMARKE: nur mit BRIEFWERK_PORTO=on aktiv
	Porto            bool
	PortoAPIKey      string
	PortoAPISecret   string
	PortoUser        string
	PortoPassword    string
	PortoLimit       string // Euro pro Tag
	PortoBaseURL     string // nur für Tests
	PortoProductsURL string // nur für Tests
}

func loadConfig() config {
	return config{
		Addr:             env("BRIEFWERK_ADDR", ":8080"),
		DataDir:          env("BRIEFWERK_DATA", "./data"),
		Typst:            env("BRIEFWERK_TYPST", "typst"),
		Jobs:             envInt("BRIEFWERK_RENDER_JOBS", 1),
		Concurrency:      envInt("BRIEFWERK_RENDER_CONCURRENCY", 1),
		TZ:               env("TZ", "Europe/Berlin"),
		BackupKeep:       envIntZero("BRIEFWERK_BACKUP_KEEP", 14),
		Paperless:        envBool("BRIEFWERK_PAPERLESS"),
		PaperlessURL:     os.Getenv("BRIEFWERK_PAPERLESS_URL"),
		PaperlessToken:   envSecret("BRIEFWERK_PAPERLESS_TOKEN"),
		PaperlessTags:    os.Getenv("BRIEFWERK_PAPERLESS_TAGS"),
		PaperlessDocType: os.Getenv("BRIEFWERK_PAPERLESS_DOCUMENT_TYPE"),
		Porto:            envBool("BRIEFWERK_PORTO"),
		PortoAPIKey:      envSecret("BRIEFWERK_PORTO_API_KEY"),
		PortoAPISecret:   envSecret("BRIEFWERK_PORTO_API_SECRET"),
		PortoUser:        envSecret("BRIEFWERK_PORTO_USER"),
		PortoPassword:    envSecret("BRIEFWERK_PORTO_PASSWORD"),
		PortoLimit:       os.Getenv("BRIEFWERK_PORTO_LIMIT"),
		PortoBaseURL:     os.Getenv("BRIEFWERK_PORTO_BASE_URL"),
		PortoProductsURL: os.Getenv("BRIEFWERK_PORTO_PRODUCTS_URL"),
	}
}

// envBool: on/true/1/ja schaltet ein, alles andere aus.
func envBool(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "on", "true", "1", "ja", "yes":
		return true
	}
	return false
}

// envSecret liest KEY oder, für Docker-Secrets, die Datei aus KEY_FILE.
func envSecret(key string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	if f := os.Getenv(key + "_FILE"); f != "" {
		if b, err := os.ReadFile(f); err == nil {
			return strings.TrimSpace(string(b))
		}
	}
	return ""
}

// paperlessClient: ausgeschaltet → nil; eingeschaltet, aber unvollständig → Fehler.
func paperlessClient(cfg config) (*paperless.Client, error) {
	if !cfg.Paperless {
		return nil, nil
	}
	tags, err := paperless.ParseIDs(cfg.PaperlessTags)
	if err != nil {
		return nil, fmt.Errorf("BRIEFWERK_PAPERLESS_TAGS: %w", err)
	}
	docType := 0
	if cfg.PaperlessDocType != "" {
		ids, err := paperless.ParseIDs(cfg.PaperlessDocType)
		if err != nil || len(ids) != 1 {
			return nil, fmt.Errorf("BRIEFWERK_PAPERLESS_DOCUMENT_TYPE: genau eine ID angeben")
		}
		docType = ids[0]
	}
	c, err := paperless.New(cfg.PaperlessURL, cfg.PaperlessToken, tags, docType)
	if err != nil {
		return nil, fmt.Errorf("BRIEFWERK_PAPERLESS=on, aber: %w (BRIEFWERK_PAPERLESS_URL und BRIEFWERK_PAPERLESS_TOKEN prüfen)", err)
	}
	return c, nil
}

// postage: ausgeschaltet → nil; eingeschaltet, aber unvollständig → Fehler.
func postage(cfg config) (*server.Postage, error) {
	if !cfg.Porto {
		return nil, nil
	}
	limit := 20.0
	if v := strings.TrimSpace(cfg.PortoLimit); v != "" {
		f, err := strconv.ParseFloat(strings.Replace(v, ",", ".", 1), 64)
		if err != nil || f <= 0 || f > 1000 {
			return nil, fmt.Errorf("BRIEFWERK_PORTO_LIMIT: Betrag in Euro zwischen 0 und 1000 angeben, z. B. 20")
		}
		limit = f
	}
	c, err := internetmarke.New(internetmarke.Config{
		ClientID: cfg.PortoAPIKey, ClientSecret: cfg.PortoAPISecret, Username: cfg.PortoUser, Password: cfg.PortoPassword,
		BaseURL: cfg.PortoBaseURL, ProductsURL: cfg.PortoProductsURL,
	})
	if err != nil {
		return nil, fmt.Errorf("BRIEFWERK_PORTO=on, aber: %w (BRIEFWERK_PORTO_API_KEY, _API_SECRET, _USER, _PASSWORD prüfen)", err)
	}
	return &server.Postage{IM: c, DailyLimitCents: int(limit*100 + 0.5)}, nil
}

func main() {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve()
	case "render":
		err = renderCmd(os.Args[2:])
	case "sample":
		err = json.NewEncoder(os.Stdout).Encode(letter.Sample())
	case "healthcheck":
		err = healthcheck()
	case "backup":
		err = backupCmd(os.Args[2:])
	case "restore":
		err = restoreCmd(os.Args[2:])
	case "version", "--version", "-v":
		fmt.Println("briefwerk", version)
	default:
		fmt.Fprintf(os.Stderr, "Aufruf: briefwerk [serve | render | sample | backup | restore | healthcheck | version]\n")
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Fehler:", err)
		os.Exit(1)
	}
}

func serve() error {
	cfg := loadConfig()
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	loc, err := time.LoadLocation(cfg.TZ)
	if err != nil {
		loc = time.Local
	}
	if err := ensureWritable(cfg.DataDir); err != nil {
		return err
	}
	lock, err := lockDataDir(cfg.DataDir)
	if err != nil {
		return err
	}
	defer lock.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dbPath := filepath.Join(cfg.DataDir, "briefwerk.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		return fmt.Errorf("Datenbank: %w", err)
	}
	defer st.Close()

	rd, err := newRenderer(cfg)
	if err != nil {
		return err
	}
	pl, err := paperlessClient(cfg)
	if err != nil {
		return err
	}
	if pl != nil {
		log.Info("Paperless-Anbindung eingeschaltet", "url", pl.BaseURL)
		if n, err := st.AbortPendingPaperless(ctx); err == nil && n > 0 {
			log.Warn("Unterbrochene Paperless-Übergaben als fehlgeschlagen markiert", "anzahl", n)
		}
	} else if cfg.PaperlessURL != "" {
		log.Info("Paperless-Adresse gesetzt, Anbindung aber ausgeschaltet (BRIEFWERK_PAPERLESS=on fehlt)")
	}
	pg, err := postage(cfg)
	if err != nil {
		return err
	}
	if pg != nil {
		log.Info("Porto per Internetmarke eingeschaltet", "tageslimit_cent", pg.DailyLimitCents)
	}
	if v, err := rd.TypstVersion(ctx); err != nil {
		log.Warn("Typst nicht gefunden – PDF-Erzeugung schlägt fehl", "pfad", cfg.Typst, "err", err)
	} else {
		log.Info("Typst gefunden", "version", v)
	}

	srv := &http.Server{
		Addr: cfg.Addr,
		Handler: (&server.Server{
			Store: st, Renderer: rd, Version: version, Log: log, Location: loc,
			DBPath: dbPath, BackupDir: backupDir(cfg), BackupKeep: cfg.BackupKeep, Paperless: pl,
			Postage: pg,
		}).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	if cfg.BackupKeep > 0 {
		go autoBackup(ctx, st, cfg, loc, log)
	}
	log.Info("Briefwerk gestartet", "version", version, "addr", cfg.Addr, "daten", cfg.DataDir)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("Beende …")
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdown)
}

func newRenderer(cfg config) (*render.Renderer, error) {
	return render.New(render.Options{
		Typst:       cfg.Typst,
		CacheDir:    filepath.Join(cfg.DataDir, ".cache"),
		Concurrency: cfg.Concurrency,
		Jobs:        cfg.Jobs,
		LayoutsDir:  filepath.Join(cfg.DataDir, "layouts"),
	})
}

// renderCmd: briefwerk render [-mode flat|source] brief.json ausgabe.pdf
func renderCmd(args []string) error {
	fs := flag.NewFlagSet("render", flag.ContinueOnError)
	modeFlag := fs.String("mode", "flat", "Ausgabe-Modus: flat oder source")
	form := fs.String("form", "", "Form A oder B überschreiben")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 2 {
		return errors.New("Aufruf: briefwerk render [-mode flat|source] [-form A|B] brief.json ausgabe.pdf (\"-\" für stdin)")
	}
	mode, err := render.ParseMode(*modeFlag)
	if err != nil {
		return err
	}
	var data []byte
	if fs.Arg(0) == "-" {
		data, err = io.ReadAll(os.Stdin)
	} else {
		data, err = os.ReadFile(fs.Arg(0))
	}
	if err != nil {
		return err
	}
	l, err := letter.Parse(data)
	if err != nil {
		return err
	}
	if *form != "" {
		l.Layout.Form = *form
	}
	l.Normalize(time.Now())
	if err := l.Validate(); err != nil {
		return err
	}
	cfg := loadConfig()
	tmp, err := os.MkdirTemp("", "briefwerk-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	cfg.DataDir = tmp
	rd, err := newRenderer(cfg)
	if err != nil {
		return err
	}
	pdf, err := rd.Render(context.Background(), l, mode)
	if err != nil {
		return err
	}
	return os.WriteFile(fs.Arg(1), pdf, 0o644)
}

func backupDir(cfg config) string { return filepath.Join(cfg.DataDir, "backups") }

// autoBackup legt einmal täglich ein Backup an (stündliche Prüfung, damit
// Neustarts und Ruhezeiten des Rechners nichts auslassen).
func autoBackup(ctx context.Context, st *store.Store, cfg config, loc *time.Location, log *slog.Logger) {
	run := func() {
		name, err := st.AutoBackup(ctx, backupDir(cfg), time.Now().In(loc), 24*time.Hour, cfg.BackupKeep)
		if err != nil {
			log.Error("Automatisches Backup fehlgeschlagen", "err", err)
		} else if name != "" {
			log.Info("Automatisches Backup angelegt", "datei", name)
		}
	}
	timer := time.NewTimer(time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			run()
			timer.Reset(time.Hour)
		}
	}
}

// backupCmd: briefwerk backup [ziel.db] – auch bei laufendem Server möglich.
func backupCmd(args []string) error {
	cfg := loadConfig()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(cfg.DataDir, "briefwerk.db"))
	if err != nil {
		return err
	}
	defer st.Close()
	dst := ""
	if len(args) > 0 {
		dst = args[0]
	} else {
		dst = filepath.Join(backupDir(cfg), store.BackupPrefix+time.Now().Format("2006-01-02_150405")+store.BackupSuffix)
	}
	if err := st.Backup(ctx, dst); err != nil {
		return err
	}
	fmt.Println("Backup geschrieben:", dst)
	return nil
}

// restoreCmd: briefwerk restore backup.db – nur bei gestopptem Server.
func restoreCmd(args []string) error {
	if len(args) != 1 {
		return errors.New("Aufruf: briefwerk restore <backup.db> (Briefwerk vorher stoppen)")
	}
	cfg := loadConfig()
	lock, err := lockDataDir(cfg.DataDir)
	if err != nil {
		return err
	}
	defer lock.Close()
	ctx := context.Background()
	src := args[0]
	if !filepath.IsAbs(src) && !strings.Contains(src, string(filepath.Separator)) {
		// nur ein Dateiname: im Backup-Verzeichnis suchen
		if _, err := os.Stat(src); err != nil {
			src = filepath.Join(backupDir(cfg), src)
		}
	}
	stats, err := store.CheckBackup(ctx, src, store.SchemaVersion())
	if err != nil {
		return err
	}
	kept, err := store.Restore(ctx, src, filepath.Join(cfg.DataDir, "briefwerk.db"))
	if err != nil {
		return err
	}
	fmt.Printf("Wiederhergestellt aus %s: %d Kontakte, %d Vorlagen, %d archivierte Briefe.\n",
		src, stats.Contacts, stats.Templates, stats.Letters)
	if kept != "" {
		fmt.Println("Die bisherige Datenbank liegt unter", kept)
	}
	return nil
}

// healthcheck wird vom Docker-HEALTHCHECK aufgerufen (kein curl im Image).
func healthcheck() error {
	_, port, err := net.SplitHostPort(loadConfig().Addr)
	if err != nil {
		return err
	}
	client := http.Client{Timeout: 3 * time.Second}
	res, err := client.Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("Status %d", res.StatusCode)
	}
	return nil
}

func ensureWritable(dir string) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("Datenverzeichnis %s anlegen: %w", dir, err)
	}
	probe := filepath.Join(dir, ".write-test")
	if err := os.WriteFile(probe, nil, 0o600); err != nil {
		return fmt.Errorf("Datenverzeichnis %s ist nicht beschreibbar (UID %d). "+
			"Tipp: im Compose-File `user:` auf den Eigentümer des Ordners setzen "+
			"oder `chown %d %s` ausführen: %w", dir, os.Getuid(), os.Getuid(), dir, err)
	}
	return os.Remove(probe)
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// envIntZero erlaubt auch 0 (z. B. Backups abschalten).
func envIntZero(key string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil && v >= 0 {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil && v > 0 {
		return v
	}
	return def
}
