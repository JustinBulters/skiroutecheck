package status

import (
	"os"
	"testing"
	"time"

	"github.com/JustinBulters/skiroutecheck/internal/routes"
	"github.com/JustinBulters/skiroutecheck/internal/scrape"
)

func TestHochkoenigRoutesMatchFixture(t *testing.T) {
	b, err := os.ReadFile("../scrape/testdata/hochkoenig/status.html")
	if err != nil {
		t.Fatal(err)
	}
	facs, err := scrape.ParseHochkoenig(b)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := routes.Load()
	if err != nil {
		t.Fatal(err)
	}
	lifts, pistes := scrape.Index(facs, scrape.Lift), scrape.Index(facs, scrape.Piste)
	found := false
	for _, r := range cat.Routes {
		if r.ID != "koenigstour" {
			continue
		}
		found = true
		if len(r.Variants) != 2 {
			t.Fatalf("variants = %d", len(r.Variants))
		}
		for _, v := range r.Variants {
			for _, s := range v.Steps {
				for _, alt := range allItems(s) {
					for _, it := range alt {
						if _, ok := Match(it, lifts, pistes); !ok {
							t.Errorf("%s/%s: %s %q not found in status page", r.ID, v.ID, it.Kind, it.Name)
						}
					}
				}
			}
		}
	}
	if !found {
		t.Fatal("koenigstour not loaded")
	}
}

// The Königstour variants name the resort's own tour lines; they must exist
// in the official map data, and with today's recording (yellow and orange
// both open, pistes 13, 14b and 3 closed) both directions are open.
func TestHochkoenigOfficialToursFixture(t *testing.T) {
	sb, err := os.ReadFile("../scrape/testdata/hochkoenig/status.html")
	if err != nil {
		t.Fatal(err)
	}
	mb, err := os.ReadFile("../scrape/testdata/hochkoenig/elements.json")
	if err != nil {
		t.Fatal(err)
	}
	facs, err := scrape.ParseHochkoenig(sb)
	if err != nil {
		t.Fatal(err)
	}
	tours, err := scrape.ParseHochkoenigTours(mb)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := routes.Load()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	snap := &scrape.Snapshot{Resort: "hochkoenig", Fetched: now, Facilities: append(facs, tours...)}
	for _, r := range cat.Routes {
		if r.ID != "koenigstour" {
			continue
		}
		rs := Evaluate(r, snap, now)
		if missing := Unmatched(rs); len(missing) > 0 {
			t.Fatalf("unmatched: %v", missing)
		}
		for _, v := range rs.Variants {
			if v.Official != scrape.Open || !v.Open {
				t.Errorf("%s: official=%q open=%v", v.ID, v.Official, v.Open)
			}
		}
		if rs.Variants[0].ItemsOpen {
			t.Error("yellow: want closed pistes in the recording")
		}
		if rs.Light != Green {
			t.Errorf("light = %v", rs.Light)
		}
	}
}
