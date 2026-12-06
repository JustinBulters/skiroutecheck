package status

import (
	"testing"
	"time"

	"github.com/JustinBulters/skiroutecheck/internal/routes"
	"github.com/JustinBulters/skiroutecheck/internal/scrape"
)

func lift(n string) routes.Item            { return routes.Item{Kind: "lift", Name: n} }
func piste(num, n string) routes.Item      { return routes.Item{Kind: "piste", Name: n, Number: num} }
func one(items ...routes.Item) routes.Step { return routes.Step{Any: [][]routes.Item{items}} }

func testRoute() routes.Route {
	return routes.Route{ID: "t", Name: "T", Variants: []routes.Variant{{ID: "main", Steps: []routes.Step{
		one(lift("Rüfikopfbahn I")),
		one(piste("181", "Steinmännle")),
		{Any: [][]routes.Item{{lift("Seekopfbahn")}, {lift("Zürserseebahn")}}},
	}}}}
}

func snap(now time.Time, facs ...scrape.Facility) *scrape.Snapshot {
	return &scrape.Snapshot{Resort: "arlberg", Fetched: now, Facilities: facs}
}

func TestEvaluate(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	open := func(k scrape.Kind, n string) scrape.Facility {
		return scrape.Facility{Kind: k, Name: n, State: scrape.Open}
	}
	closed := func(k scrape.Kind, n string) scrape.Facility {
		return scrape.Facility{Kind: k, Name: n, State: scrape.Closed}
	}

	t.Run("all open, one alternative closed is fine", func(t *testing.T) {
		rs := Evaluate(testRoute(), snap(now,
			open(scrape.Lift, "Rüfikopfbahn I"),
			open(scrape.Piste, "181 Steinmännle"),
			closed(scrape.Lift, "Seekopfbahn"),
			open(scrape.Lift, "Zürserseebahn"),
		), now)
		if rs.Light != Green {
			t.Fatalf("light = %s, want go", rs.Light)
		}
	})
	t.Run("piste matched by number even with different name", func(t *testing.T) {
		rs := Evaluate(testRoute(), snap(now,
			open(scrape.Lift, "Rüfikopfbahn I"),
			closed(scrape.Piste, "181 Steinmännle - Zürs"),
			open(scrape.Lift, "Seekopfbahn"),
		), now)
		if rs.Light != Red || len(rs.Variants[0].Problems) != 1 || rs.Variants[0].Problems[0].Name != "Steinmännle" {
			t.Fatalf("got %+v", rs.Variants[0].Problems)
		}
	})
	t.Run("missing lift counts as not open", func(t *testing.T) {
		rs := Evaluate(testRoute(), snap(now, open(scrape.Piste, "181 Steinmännle"), open(scrape.Lift, "Seekopfbahn")), now)
		if rs.Light != Red {
			t.Fatalf("light = %s, want stop", rs.Light)
		}
	})
	t.Run("stale data is grey", func(t *testing.T) {
		rs := Evaluate(testRoute(), snap(now.Add(-7*time.Hour)), now)
		if rs.Light != Grey {
			t.Fatalf("light = %s, want stale", rs.Light)
		}
	})
	t.Run("no data is grey", func(t *testing.T) {
		if rs := Evaluate(testRoute(), nil, now); rs.Light != Grey {
			t.Fatalf("light = %s, want stale", rs.Light)
		}
	})
}

func TestEvaluateVariants(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	r := routes.Route{ID: "t", Variants: []routes.Variant{
		{ID: "north", Steps: []routes.Step{one(lift("Galzigbahn"))}},
		{ID: "south", Steps: []routes.Step{one(lift("Rendlbahn"))}},
	}}
	s := snap(now,
		scrape.Facility{Kind: scrape.Lift, Name: "Galzigbahn", State: scrape.Open},
		scrape.Facility{Kind: scrape.Lift, Name: "Rendlbahn", State: scrape.Closed},
	)
	if got := Evaluate(r, s, now).Light; got != Green {
		t.Fatalf("one open variant: light = %s, want go", got)
	}
	r.AllVariants = true
	if got := Evaluate(r, s, now).Light; got != Red {
		t.Fatalf("all_variants with one closed: light = %s, want stop", got)
	}
	s.Facilities[1].State = scrape.Open
	if got := Evaluate(r, s, now).Light; got != Green {
		t.Fatalf("all_variants all open: light = %s, want go", got)
	}
}

func TestEvaluateOfficialVariantStatus(t *testing.T) {
	r := routes.Route{ID: "t", Variants: []routes.Variant{
		{ID: "a", Official: "Tour A", Steps: []routes.Step{{Any: [][]routes.Item{{{Kind: "lift", Name: "L1"}}}}}},
		{ID: "b", Official: "Tour B", Steps: []routes.Step{{Any: [][]routes.Item{{{Kind: "lift", Name: "L2"}}}}}},
		{ID: "c", Official: "Tour C", Steps: []routes.Step{{Any: [][]routes.Item{{{Kind: "lift", Name: "L1"}}}}}},
		{ID: "d", Official: "Tour D", Steps: []routes.Step{{Any: [][]routes.Item{{{Kind: "lift", Name: "L2"}}}}}},
	}}
	now := time.Now()
	snap := &scrape.Snapshot{Fetched: now, Facilities: []scrape.Facility{
		{Kind: scrape.Lift, Name: "L1", State: scrape.Closed},
		{Kind: scrape.Lift, Name: "L2", State: scrape.Open},
		{Kind: scrape.Tour, Name: "Tour A", State: scrape.Open},   // resort says open despite L1
		{Kind: scrape.Tour, Name: "Tour B", State: scrape.Closed}, // resort says closed despite L2
		{Kind: scrape.Tour, Name: "Tour C", State: scrape.Unknown},
		// Tour D missing: falls back to the lifts, reported as unmatched.
	}}
	rs := Evaluate(r, snap, now)
	want := []struct {
		open, items, missing bool
		official             scrape.State
	}{
		{true, false, false, scrape.Open},
		{false, true, false, scrape.Closed},
		{false, false, false, ""},
		{true, true, true, ""},
	}
	for i, w := range want {
		v := rs.Variants[i]
		if v.Open != w.open || v.ItemsOpen != w.items || v.OfficialMissing != w.missing || v.Official != w.official {
			t.Errorf("%s: got open=%v items=%v missing=%v official=%q", v.ID, v.Open, v.ItemsOpen, v.OfficialMissing, v.Official)
		}
	}
	if got := Unmatched(rs); len(got) != 1 || got[0] != "official status of d" {
		t.Errorf("Unmatched = %v", got)
	}
}

func TestMatchPisteNumberDeterministic(t *testing.T) {
	pistes := scrape.Index([]scrape.Facility{
		{Kind: scrape.Piste, Name: "14 Zeta", State: scrape.Closed},
		{Kind: scrape.Piste, Name: "14 Alpha", State: scrape.Open},
		{Kind: scrape.Piste, Name: "140 Other", State: scrape.Closed},
	}, scrape.Piste)
	for i := 0; i < 20; i++ {
		f, ok := Match(piste("14", "Renamed"), nil, pistes)
		if !ok || f.Name != "14 Alpha" {
			t.Fatalf("got %q, %v; want 14 Alpha", f.Name, ok)
		}
	}
	exact := scrape.Index([]scrape.Facility{
		{Kind: scrape.Piste, Name: "7 Abfahrt", State: scrape.Closed},
		{Kind: scrape.Piste, Name: "7", State: scrape.Open},
	}, scrape.Piste)
	if f, _ := Match(piste("7", "X"), nil, exact); f.Name != "7" {
		t.Fatalf("exact number should win, got %q", f.Name)
	}
}
