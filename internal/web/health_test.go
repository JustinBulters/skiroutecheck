package web

import (
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/JustinBulters/skiroutecheck/internal/routes"
	"github.com/JustinBulters/skiroutecheck/internal/scrape"
	"github.com/JustinBulters/skiroutecheck/internal/status"
)

// fixtureServer serves the recorded resort data, as fetched at `fetched`.
func fixtureServer(t *testing.T, now, fetched time.Time) *Server {
	t.Helper()
	read := func(p string) []byte {
		b, err := os.ReadFile("../scrape/testdata/" + p)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	must := func(f []scrape.Facility, err error) []scrape.Facility {
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	st := status.NewStore("")
	arl := append(must(scrape.ParseArlberg(read("arlberg/lifts.json"), scrape.Lift)),
		must(scrape.ParseArlberg(read("arlberg/slopes.json"), scrape.Piste))...)
	st.Put(scrape.Snapshot{Resort: "arlberg", Fetched: fetched, Facilities: arl})
	st.Put(scrape.Snapshot{Resort: "saalbach", Fetched: fetched, Facilities: must(scrape.ParseSaalbach(read("saalbach/lifts.html")))})
	st.Put(scrape.Snapshot{Resort: "hochkoenig", Fetched: fetched, Facilities: must(scrape.ParseHochkoenig(read("hochkoenig/status.html")))})
	st.Put(scrape.Snapshot{Resort: "dolomiti", Fetched: fetched, Facilities: must(scrape.ParseDolomiti(read("dolomiti/lifts.html")))})
	st.Put(scrape.Snapshot{Resort: "les3vallees", Fetched: fetched, Facilities: must(scrape.ParseLes3Vallees(read("les3vallees/lifts.html")))})
	cat, err := routes.Load()
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Europe/Vienna")
	s, err := New(Config{Catalog: cat, Store: st, Version: "t", Loc: loc, Season: status.DefaultSeason,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestDataHealth(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

	t.Run("fresh fixtures are healthy", func(t *testing.T) {
		rr := get(t, fixtureServer(t, now, now.Add(-time.Hour)).Handler(), "/healthz/data", nil)
		if rr.Code != 200 || strings.TrimSpace(rr.Body.String()) != "ok" {
			t.Fatalf("got %d %q", rr.Code, rr.Body.String())
		}
	})
	t.Run("stale data", func(t *testing.T) {
		rr := get(t, fixtureServer(t, now, now.Add(-7*time.Hour)).Handler(), "/healthz/data", nil)
		if rr.Code != 503 || !strings.Contains(rr.Body.String(), "stale arlberg") {
			t.Fatalf("got %d %q", rr.Code, rr.Body.String())
		}
	})
	t.Run("missing data and renamed lifts", func(t *testing.T) {
		rr := get(t, newTestServer(t).Handler(), "/healthz/data", nil)
		body := rr.Body.String()
		for _, want := range []string{"stale saalbach", "stale hochkoenig", "unmatched weisse-ring: Rüfikopfbahn II"} {
			if !strings.Contains(body, want) {
				t.Errorf("body lacks %q:\n%s", want, body)
			}
		}
		if rr.Code != 503 {
			t.Fatalf("status %d", rr.Code)
		}
	})
	t.Run("off-season is ok", func(t *testing.T) {
		summer := time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)
		rr := get(t, fixtureServer(t, summer, summer.Add(-30*24*time.Hour)).Handler(), "/healthz/data", nil)
		if rr.Code != 200 {
			t.Fatalf("got %d %q", rr.Code, rr.Body.String())
		}
	})
	t.Run("monitoring bots are not blocked", func(t *testing.T) {
		rr := get(t, fixtureServer(t, now, now).Handler(), "/healthz/data", map[string]string{"User-Agent": "Uptime-Kuma/2.0.0 bot"})
		if rr.Code != 200 {
			t.Fatalf("got %d", rr.Code)
		}
	})
}
