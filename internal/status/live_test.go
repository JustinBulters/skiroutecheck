package status

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/JustinBulters/skiroutecheck/internal/routes"
	"github.com/JustinBulters/skiroutecheck/internal/scrape"
)

// TestLiveMatch fetches the real resort pages (3 requests per resort at most)
// and checks that every route item still matches. It only runs with
// SKIROUTECHECK_LIVE=1, from the weekly CI job, so a renamed lift is noticed
// before the season's lights quietly turn red.
func TestLiveMatch(t *testing.T) {
	if os.Getenv("SKIROUTECHECK_LIVE") != "1" {
		t.Skip("set SKIROUTECHECK_LIVE=1 to check against the live resort sites")
	}
	cat, err := routes.Load()
	if err != nil {
		t.Fatal(err)
	}
	client := scrape.NewClient("skiroutecheck-ci (+https://github.com/JustinBulters/skiroutecheck)")
	snaps := map[string]*scrape.Snapshot{}
	for _, sc := range []scrape.Scraper{scrape.Arlberg{}, scrape.Saalbach{}, scrape.Hochkoenig{}, scrape.Dolomiti{}, scrape.Les3Vallees{}} {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		snap, err := sc.Fetch(ctx, client)
		cancel()
		if err != nil {
			t.Errorf("%s: fetch failed: %v", sc.Resort(), err)
			continue
		}
		if len(snap.Facilities) == 0 {
			t.Errorf("%s: no lifts or pistes parsed (page layout changed?)", sc.Resort())
			continue
		}
		t.Logf("%s: %d items", sc.Resort(), len(snap.Facilities))
		snaps[sc.Resort()] = &snap
	}
	now := time.Now()
	for _, r := range cat.Routes {
		snap := snaps[r.Resort]
		if snap == nil {
			continue
		}
		if missing := Unmatched(Evaluate(r, snap, now)); len(missing) > 0 {
			t.Errorf("%s: not found on the resort site: %v", r.ID, missing)
		}
	}
}
