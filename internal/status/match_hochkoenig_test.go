package status

import (
	"os"
	"testing"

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
				for _, alt := range s.Any {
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
