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
