package status

import (
	"testing"
	"time"

	"github.com/JustinBulters/skiroutecheck/internal/routes"
	"github.com/JustinBulters/skiroutecheck/internal/scrape"
)

// A circuit of one lift and piste 304, which piste 270 can replace. Piste 9
// is only a suggestion, and piste 1 is required although it is an option too.
func optionHistory(t *testing.T) (*History, func(clock string, p304, p270, p9, p1 scrape.State)) {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Fatal(err)
	}
	cat := &routes.Catalog{
		Resorts: []routes.Resort{{ID: "arlberg", Name: "A"}},
		Routes: []routes.Route{{ID: "t", Name: "T", Resort: "arlberg", Variants: []routes.Variant{{ID: "main", Steps: []routes.Step{
			{Any: [][]routes.Item{{piste("304", "Bildegg")}}, Options: []routes.Option{{Items: []routes.Item{piste("270", "Luchere")}}, {Items: []routes.Item{piste("1", "One")}}}},
			one(piste("1", "One")),
			{Any: [][]routes.Item{{piste("9", "Nine")}}, Extra: true},
		}}}}},
	}
	h := NewHistory("", cat, DefaultSeason, loc)
	return h, func(clock string, p304, p270, p9, p1 scrape.State) {
		t.Helper()
		at, err := time.ParseInLocation("2006-01-02 15:04", "2026-12-10 "+clock, loc)
		if err != nil {
			t.Fatal(err)
		}
		h.Record(scrape.Snapshot{Resort: "arlberg", Fetched: at, Facilities: []scrape.Facility{
			{Kind: scrape.Piste, Name: "304 Bildegg", State: p304}, {Kind: scrape.Piste, Name: "270 Luchere", State: p270},
			{Kind: scrape.Piste, Name: "9 Nine", State: p9}, {Kind: scrape.Piste, Name: "1 One", State: p1},
		}})
	}
}

func TestHistoryOptionalRoute(t *testing.T) {
	const o, c = scrape.Open, scrape.Closed
	h, check := optionHistory(t)
	check("10:00", o, o, o, o)

	check("10:30", c, o, o, o) // 270 takes over: the light stays green
	es := h.View().Entries
	if len(es) != 1 || es[0].Changed || es[0].Light != Green {
		t.Fatalf("got %+v", es)
	}
	if e := es[0]; len(e.Items) != 1 || e.Items[0].Number != "304" || e.Items[0].Optional ||
		len(e.Via) != 1 || e.Via[0].Number != "270" {
		t.Fatalf("items %+v via %+v", e.Items, e.Via)
	}

	check("11:00", c, o, c, o) // only the suggestion closed
	if n := len(h.View().Entries); n != 1 {
		t.Fatalf("a suggested run made an entry: %+v", h.View().Entries[0])
	}

	check("11:30", c, c, c, o) // the next option (piste 1) takes over
	if e := h.View().Entries[0]; e.Changed || len(e.Items) != 1 || !e.Items[0].Optional || len(e.Via) != 1 || e.Via[0].Number != "1" {
		t.Fatalf("got %+v", e)
	}

	check("12:00", c, c, c, c) // nothing left; piste 1 is required, so not "optional"
	if e := h.View().Entries[0]; !e.Changed || e.Light != Red || len(e.Items) != 1 || e.Items[0].Optional || len(e.Via) != 0 {
		t.Fatalf("got %+v", e)
	}

	check("12:30", o, c, c, o) // open again on the official line
	if e := h.View().Entries[0]; !e.Changed || e.Light != Green || len(e.Via) != 0 {
		t.Fatalf("got %+v", e)
	}
}

func TestHistoryUnknownOptionIsNoChange(t *testing.T) {
	const o, c, u = scrape.Open, scrape.Closed, scrape.Unknown
	h, check := optionHistory(t)
	check("10:00", c, o, o, o)
	check("10:30", c, u, o, o) // 270 not readable for one check
	if es := h.View().Entries; len(es) != 0 {
		t.Fatalf("got %+v", es)
	}
	check("11:00", c, c, o, o)
	if es := h.View().Entries; len(es) != 1 || es[0].Prev.In(time.UTC).Format("15:04") != "09:30" {
		t.Fatalf("got %+v", es)
	}
}
