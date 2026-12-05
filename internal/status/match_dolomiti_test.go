package status

import (
	"os"
	"testing"
	"time"

	"github.com/JustinBulters/skiroutecheck/internal/routes"
	"github.com/JustinBulters/skiroutecheck/internal/scrape"
)

func TestMatchDolomitiSellaronda(t *testing.T) {
	b, err := os.ReadFile("../scrape/testdata/dolomiti/lifts.html")
	if err != nil {
		t.Fatal(err)
	}
	facs, err := scrape.ParseDolomiti(b)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := routes.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range cat.Routes {
		if r.ID != "sellaronda" {
			continue
		}
		if len(r.Variants) != 2 {
			t.Fatalf("variants = %d", len(r.Variants))
		}
		now := time.Now()
		rs := Evaluate(r, &scrape.Snapshot{Resort: "dolomiti", Fetched: now, Facilities: facs}, now)
		if missing := Unmatched(rs); len(missing) > 0 {
			t.Errorf("not found in the status page: %v", missing)
		}
		// Recorded on 2026-12-05 with the Sellaronda officially open in both
		// directions: every lift on it was open.
		if rs.Light != Green {
			t.Errorf("light = %s, want go", rs.Light)
		}
		for _, v := range rs.Variants {
			if !v.Open {
				t.Errorf("variant %s not open: %v", v.ID, v.Problems)
			}
		}
		return
	}
	t.Fatal("route sellaronda not found")
}
