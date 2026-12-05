package status

import (
	"os"
	"testing"

	"github.com/JustinBulters/skiroutecheck/internal/routes"
	"github.com/JustinBulters/skiroutecheck/internal/scrape"
)

// TestArlbergRoutesMatchFixtures guards that every lift and piste named in
// the Ski Arlberg routes exists in the recorded resort data.
func TestArlbergRoutesMatchFixtures(t *testing.T) {
	load := func(file string, kind scrape.Kind) map[string]scrape.Facility {
		b, err := os.ReadFile("../scrape/testdata/arlberg/" + file)
		if err != nil {
			t.Fatal(err)
		}
		facs, err := scrape.ParseArlberg(b, kind)
		if err != nil {
			t.Fatal(err)
		}
		return scrape.Index(facs, kind)
	}
	lifts := load("lifts.json", scrape.Lift)
	pistes := load("slopes.json", scrape.Piste)

	cat, err := routes.Load()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range cat.Routes {
		if r.Resort != "arlberg" {
			continue
		}
		n++
		for _, v := range r.Variants {
			for _, s := range v.Steps {
				for _, alt := range s.Any {
					for _, it := range alt {
						if _, ok := Match(it, lifts, pistes); !ok {
							t.Errorf("route %s: %s %q (%s) not found in Arlberg data", r.ID, it.Kind, it.Name, it.Number)
						}
					}
				}
			}
		}
	}
	if n < 2 {
		t.Errorf("expected at least 2 arlberg routes, found %d", n)
	}
}
