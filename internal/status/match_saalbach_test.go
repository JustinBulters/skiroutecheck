package status

import (
	"os"
	"testing"

	"github.com/JustinBulters/skiroutecheck/internal/routes"
	"github.com/JustinBulters/skiroutecheck/internal/scrape"
)

func TestMatchSaalbachChallenge(t *testing.T) {
	b, err := os.ReadFile("../scrape/testdata/saalbach/lifts.html")
	if err != nil {
		t.Fatal(err)
	}
	facs, err := scrape.ParseSaalbach(b)
	if err != nil {
		t.Fatal(err)
	}
	lifts := scrape.Index(facs, scrape.Lift)
	pistes := scrape.Index(facs, scrape.Piste)
	cat, err := routes.Load()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range cat.Routes {
		if r.ID != "the-challenge" {
			continue
		}
		found = true
		n := 0
		for _, v := range r.Variants {
			for _, s := range v.Steps {
				for _, alt := range allItems(s) {
					for _, it := range alt {
						n++
						if _, ok := Match(it, lifts, pistes); !ok {
							t.Errorf("no match for %s %q", it.Code, it.Name)
						}
					}
				}
			}
		}
		t.Logf("%d items matched", n)
	}
	if !found {
		t.Fatal("route the-challenge not found")
	}
}
