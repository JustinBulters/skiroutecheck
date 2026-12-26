package web

import (
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/JustinBulters/skiroutecheck/internal/routes"
	"github.com/JustinBulters/skiroutecheck/internal/scrape"
	"github.com/JustinBulters/skiroutecheck/internal/status"
)

// The card must say when a circuit is only open because of an optional route,
// and must not say so when it is not needed or does not help.
func TestPageOptionalRoute(t *testing.T) {
	cat := &routes.Catalog{
		Resorts: []routes.Resort{{ID: "a", Name: "A", ShortName: "A", StatusURL: "https://a.example"}},
		Routes: []routes.Route{{ID: "x", Name: "X", Resort: "a", OfficialURL: "https://a.example/x", Variants: []routes.Variant{{ID: "m", Steps: []routes.Step{
			{Any: [][]routes.Item{{{Kind: "lift", Name: "L1"}}}},
			{
				Any: [][]routes.Item{{{Kind: "piste", Number: "160", Level: "red"}}},
				Options: []routes.Option{{
					Items: []routes.Item{{Kind: "piste", Number: "155", Level: "blue"}},
					Note:  routes.Text{"en": "keep left"},
				}},
			},
			{Any: [][]routes.Item{{{Kind: "piste", Name: "Bonus", Level: "black"}}}, Extra: true},
		}}}}},
	}
	loc, _ := time.LoadLocation("Europe/Vienna")
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	const (
		take = `data-t="option.take"`
		sub  = "closed, open via an optional route"
	)
	for _, c := range []struct {
		name            string
		lift, main, opt scrape.State
		take, sub       bool
	}{
		{"line open", scrape.Open, scrape.Open, scrape.Open, false, false},
		{"option needed", scrape.Open, scrape.Closed, scrape.Open, true, true},
		{"option closed too", scrape.Open, scrape.Closed, scrape.Closed, false, false},
		{"circuit closed elsewhere", scrape.Closed, scrape.Closed, scrape.Open, false, false},
	} {
		st := status.NewStore("")
		st.Put(scrape.Snapshot{Resort: "a", Fetched: now, Facilities: []scrape.Facility{
			{Kind: scrape.Lift, Name: "L1", State: c.lift},
			{Kind: scrape.Piste, Name: "160", State: c.main},
			{Kind: scrape.Piste, Name: "155", State: c.opt},
			{Kind: scrape.Piste, Name: "Bonus", State: scrape.Closed},
		}})
		s, err := New(Config{Catalog: cat, Store: st, Version: "t", Loc: loc, Season: status.DefaultSeason,
			Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return now }})
		if err != nil {
			t.Fatal(err)
		}
		body := get(t, s.Handler(), "/", map[string]string{"Accept-Language": "en"}).Body.String()
		if got := strings.Contains(body, take); got != c.take {
			t.Errorf("%s: option marked as needed = %v, want %v", c.name, got, c.take)
		}
		if got := strings.Contains(body, sub); got != c.sub {
			t.Errorf("%s: sub line mentions the option = %v, want %v", c.name, got, c.sub)
		}
		for _, want := range []string{`data-t="option"`, `data-t="extra"`, "keep left", "Bonus"} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: page lacks %q", c.name, want)
			}
		}
	}
}
