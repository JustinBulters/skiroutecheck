// Command skiroutecheck serves the ski route status page.
//
// Configuration (environment):
//
//	LISTEN_ADDR     address to listen on            (default ":8080")
//	DATA_DIR        directory for cache.json and history.json (default "./data")
//	FETCH_INTERVAL  time between fetches             (default "30m", minimum 15m)
//	SEASON          fetch window "MM-DD..MM-DD"      (default "11-20..04-30")
//	HEALTH_TOKEN    optional; when set, /healthz/data requires the header
//	                "X-Health-Token: <token>" and answers 404 otherwise
//	                (/healthz stays public)
//	DEMO_DIR        dev only: load recorded fixtures from this directory
//	                instead of fetching (e.g. internal/scrape/testdata)
package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // the container has no zoneinfo

	"github.com/JustinBulters/skiroutecheck/internal/routes"
	"github.com/JustinBulters/skiroutecheck/internal/scrape"
	"github.com/JustinBulters/skiroutecheck/internal/status"
	"github.com/JustinBulters/skiroutecheck/internal/web"
)

// version is set at build time: -ldflags "-X main.version=0.1.0".
var version = "dev"

func main() {
	// "skiroutecheck healthcheck" is used by the container HEALTHCHECK
	// (the distroless image has no shell or curl).
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck())
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := run(log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func run(log *slog.Logger) error {
	loc, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		return err
	}
	interval, err := time.ParseDuration(env("FETCH_INTERVAL", "30m"))
	if err != nil || interval < 15*time.Minute {
		return fmt.Errorf("FETCH_INTERVAL must be a duration of at least 15m")
	}
	season, err := parseSeason(env("SEASON", "11-20..04-30"))
	if err != nil {
		return err
	}
	cat, err := routes.Load()
	if err != nil {
		return fmt.Errorf("routes: %w", err)
	}

	dataDir := env("DATA_DIR", "./data")
	store := status.NewStore(filepath.Join(dataDir, "cache.json"))
	var history *status.History
	demo := os.Getenv("DEMO_DIR")
	if demo != "" {
		store = status.NewStore("")
		if err := loadDemo(store, demo); err != nil {
			return fmt.Errorf("demo: %w", err)
		}
		log.Warn("DEMO MODE: serving recorded fixtures, not fetching")
		history = demoHistory(store, cat, season, loc)
	} else {
		if err := os.MkdirAll(dataDir, 0o750); err != nil {
			return err
		}
		if err := store.Load(); err != nil {
			log.Warn("ignoring unreadable cache", "err", err)
		}
		history = openHistory(dataDir, cat, season, loc, log)
	}

	srv, err := web.New(web.Config{
		Catalog: cat, Store: store, Version: version, Loc: loc, Season: season, Log: log,
		HealthToken: os.Getenv("HEALTH_TOKEN"), History: history,
	})
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if demo == "" {
		sched := &status.Scheduler{
			Store:    store,
			Scrapers: []scrape.Scraper{scrape.Arlberg{}, scrape.Saalbach{}, scrape.Hochkoenig{}, scrape.Dolomiti{}, scrape.Les3Vallees{}},
			Client:   scrape.NewClient("skiroutecheck/" + version + " (+" + env("USER_AGENT_CONTACT", "https://github.com/JustinBulters/skiroutecheck") + ")"),
			Interval: interval,
			Season:   season,
			Loc:      loc,
			Log:      log,
			History:  history,
		}
		go sched.Run(ctx)
	}

	hs := &http.Server{
		Addr:              env("LISTEN_ADDR", ":8080"),
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	errc := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", hs.Addr, "version", version)
		errc <- hs.ListenAndServe()
	}()
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
	}
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return hs.Shutdown(sctx)
}

func openHistory(dataDir string, cat *routes.Catalog, season status.Season, loc *time.Location, log *slog.Logger) *status.History {
	h := status.NewHistory(filepath.Join(dataDir, "history.json"), cat, season, loc)
	if err := h.Load(); err != nil {
		log.Error("starting with an empty history", "err", err)
	}
	return h
}

func healthcheck() int {
	addr := env("LISTEN_ADDR", ":8080")
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	c := &http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://" + addr + "/healthz")
	if err != nil {
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

func parseSeason(s string) (status.Season, error) {
	bad := fmt.Errorf("SEASON must look like 11-20..04-30")
	parts := strings.Split(s, "..")
	if len(parts) != 2 {
		return status.Season{}, bad
	}
	var v [4]int
	for i, p := range parts {
		md := strings.Split(p, "-")
		if len(md) != 2 {
			return status.Season{}, bad
		}
		m, err1 := strconv.Atoi(md[0])
		d, err2 := strconv.Atoi(md[1])
		if err1 != nil || err2 != nil || m < 1 || m > 12 || d < 1 || d > 31 {
			return status.Season{}, bad
		}
		v[i*2], v[i*2+1] = m, d
	}
	return status.Season{StartMonth: v[0], StartDay: v[1], EndMonth: v[2], EndDay: v[3]}, nil
}

// loadDemo fills the store from the recorded test fixtures.
func loadDemo(store *status.Store, dir string) error {
	root := os.DirFS(dir) // rooted: fixture names are constants below
	arlberg := func(b ...[]byte) ([]scrape.Facility, error) {
		lifts, err := scrape.ParseArlberg(b[0], scrape.Lift)
		if err != nil {
			return nil, err
		}
		pistes, err := scrape.ParseArlberg(b[1], scrape.Piste)
		return append(lifts, pistes...), err
	}
	hochkoenig := func(b ...[]byte) ([]scrape.Facility, error) {
		facs, err := scrape.ParseHochkoenig(b[0])
		if err != nil {
			return nil, err
		}
		tours, err := scrape.ParseHochkoenigTours(b[1])
		return append(facs, tours...), err
	}
	one := func(parse func([]byte) ([]scrape.Facility, error)) func(...[]byte) ([]scrape.Facility, error) {
		return func(b ...[]byte) ([]scrape.Facility, error) { return parse(b[0]) }
	}
	fixtures := []struct {
		resort string
		files  []string
		parse  func(...[]byte) ([]scrape.Facility, error)
		age    time.Duration
	}{
		{"arlberg", []string{"lifts.json", "slopes.json"}, arlberg, 25 * time.Minute},
		{"saalbach", []string{"lifts.html"}, one(scrape.ParseSaalbach), 25 * time.Minute},
		{"hochkoenig", []string{"status.html", "elements.json"}, hochkoenig, 25 * time.Minute},
		{"dolomiti", []string{"lifts.html"}, one(scrape.ParseDolomiti), 40 * time.Minute},
		{"les3vallees", []string{"lifts.html"}, one(scrape.ParseLes3Vallees), 40 * time.Minute},
	}
	now := time.Now().UTC()
	for _, fx := range fixtures {
		var bodies [][]byte
		for _, f := range fx.files {
			b, err := fs.ReadFile(root, path.Join(fx.resort, f))
			if err != nil {
				return err
			}
			bodies = append(bodies, b)
		}
		facs, err := fx.parse(bodies...)
		if err != nil {
			return fmt.Errorf("%s: %w", fx.resort, err)
		}
		store.Put(scrape.Snapshot{Resort: fx.resort, Fetched: now.Add(-fx.age), Facilities: facs})
	}
	return nil
}
