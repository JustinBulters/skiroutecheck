package main

import (
	"io"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"github.com/JustinBulters/skiroutecheck/internal/routes"
	"github.com/JustinBulters/skiroutecheck/internal/scrape"
	"github.com/JustinBulters/skiroutecheck/internal/status"
)

func TestDemoHistory(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Fatal(err)
	}
	cat, err := routes.Load()
	if err != nil {
		t.Fatal(err)
	}
	store := status.NewStore("")
	if err := loadDemo(store, "../../internal/scrape/testdata"); err != nil {
		t.Fatal(err)
	}
	h := demoHistory(store, cat, status.DefaultSeason, loc)
	entries := h.View().Entries

	flips, count := map[string]int{}, map[string]int{}
	last := map[string]status.Light{}
	most := 0
	for _, e := range entries { // newest first
		count[e.Route]++
		if e.Changed {
			flips[e.Route]++
		}
		if _, ok := last[e.Route]; !ok {
			last[e.Route] = e.Light
		}
		most = max(most, len(e.Items))
		if local := e.At.In(loc); local.Hour() < 9 || local.Hour() > 15 || !e.Prev.Before(e.At) {
			t.Errorf("odd times: %v after %v", e.At, e.Prev)
		}
	}
	for _, r := range cat.Routes {
		t.Logf("%s: %d entries, %d light flips", r.ID, count[r.ID], flips[r.ID])
		if flips[r.ID] == 0 {
			t.Errorf("%s never opened or closed", r.ID)
		}
		sn := store.Snapshot(r.Resort)
		if want := status.Evaluate(r, sn, sn.Fetched).Light; last[r.ID] != want {
			t.Errorf("%s ends %s, fixture is %s", r.ID, last[r.ID], want)
		}
	}
	t.Logf("%d entries, most items in one entry: %d, since %v", len(entries), most, h.View().Since)
	if most < 3 {
		t.Errorf("no busy day: at most %d items in one entry", most)
	}
	if span := entries[0].At.Sub(entries[len(entries)-1].At); span < 14*24*time.Hour {
		t.Errorf("history spans only %v", span)
	}
	if again := demoHistory(store, cat, status.DefaultSeason, loc).View().Entries; !reflect.DeepEqual(entries, again) {
		t.Error("demo history is not deterministic")
	}
}

// A restart must continue with the history that is on disk.
func TestOpenHistoryLoadsTheFile(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Fatal(err)
	}
	cat, err := routes.Load()
	if err != nil {
		t.Fatal(err)
	}
	dir, log := t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil))
	h := openHistory(dir, cat, status.DefaultSeason, loc, log)
	h.Record(scrape.Snapshot{Resort: "arlberg", Fetched: time.Date(2026, 12, 5, 10, 0, 0, 0, loc)})
	if err := h.Save(); err != nil {
		t.Fatal(err)
	}
	want := h.View().Since
	if got := openHistory(dir, cat, status.DefaultSeason, loc, log).View().Since; want.IsZero() || !got.Equal(want) {
		t.Fatalf("since %v, want %v", got, want)
	}
}
