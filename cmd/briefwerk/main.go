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
	"syscall"
	"time"

	"briefwerk/internal/letter"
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
}

func loadConfig() config {
	return config{
		Addr:        env("BRIEFWERK_ADDR", ":8080"),
		DataDir:     env("BRIEFWERK_DATA", "./data"),
		Typst:       env("BRIEFWERK_TYPST", "typst"),
		Jobs:        envInt("BRIEFWERK_RENDER_JOBS", 1),
		Concurrency: envInt("BRIEFWERK_RENDER_CONCURRENCY", 1),
		TZ:          env("TZ", "Europe/Berlin"),
	}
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
	case "version", "--version", "-v":
		fmt.Println("briefwerk", version)
	default:
		fmt.Fprintf(os.Stderr, "Aufruf: briefwerk [serve | render | sample | healthcheck | version]\n")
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

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, filepath.Join(cfg.DataDir, "briefwerk.db"))
	if err != nil {
		return fmt.Errorf("Datenbank: %w", err)
	}
	defer st.Close()

	rd, err := newRenderer(cfg)
	if err != nil {
		return err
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
		}).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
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

func envInt(key string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil && v > 0 {
		return v
	}
	return def
}
