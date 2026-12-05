package status

import (
	"os"
	"testing"
	"time"

	"github.com/JustinBulters/skiroutecheck/internal/routes"
	"github.com/JustinBulters/skiroutecheck/internal/scrape"
)

func TestMatchLes3ValleesChallenge(t *testing.T) {
	b, err := os.ReadFile("../scrape/testdata/les3vallees/lifts.html")
	if err != nil {
		t.Fatal(err)
	}
	facs, err := scrape.ParseLes3Vallees(b)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := routes.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range cat.Routes {
		if r.ID != "les-3-vallees" {
			continue
		}
		now := time.Now()
		rs := Evaluate(r, &scrape.Snapshot{Resort: "les3vallees", Fetched: now, Facilities: facs}, now)
		if missing := Unmatched(rs); len(missing) > 0 {
			t.Errorf("not found in the status page: %v", missing)
		}
		// Recorded on 2026-12-05, opening day: Masse, Roc 2, Teppes and Loze
		// were still closed for the season, so the route must be red.
		if rs.Light != Red {
			t.Errorf("light = %s, want stop", rs.Light)
		}
		return
	}
	t.Fatal("route les-3-vallees not found")
}
