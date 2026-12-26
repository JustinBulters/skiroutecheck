package status

import (
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/JustinBulters/skiroutecheck/internal/routes"
	"github.com/JustinBulters/skiroutecheck/internal/scrape"
)

var vienna = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		panic(err)
	}
	return loc
}()

// day returns a Vienna time in the 2026/27 season.
func day(month time.Month, d, hour, min int) time.Time {
	year := 2026
	if month < time.July {
		year = 2027
	}
	return time.Date(year, month, d, hour, min, 0, 0, vienna)
}

// at is a time on 5 December 2026.
func at(hour, min int) time.Time { return day(time.December, 5, hour, min) }

func testHistory(path string, rs ...routes.Route) *History {
	if len(rs) == 0 {
		r := testRoute()
		r.Resort = "arlberg"
		rs = []routes.Route{r}
	}
	return NewHistory(path, &routes.Catalog{Routes: rs}, DefaultSeason, vienna)
}

func fac(k scrape.Kind, n string, s scrape.State) scrape.Facility {
	return scrape.Facility{Kind: k, Name: n, State: s}
}

// check is a snapshot of testRoute: everything open, with changes applied by
// name. A change with state "" removes the facility.
func check(t time.Time, changes ...scrape.Facility) scrape.Snapshot {
	facs := []scrape.Facility{
		fac(scrape.Lift, "Rüfikopfbahn I", scrape.Open),
		fac(scrape.Piste, "181 Steinmännle", scrape.Open),
		fac(scrape.Lift, "Seekopfbahn", scrape.Open),
		fac(scrape.Lift, "Zürserseebahn", scrape.Open),
	}
	for _, c := range changes {
		for i := range facs {
			if facs[i].Name == c.Name {
				facs[i] = c
			}
		}
	}
	var out []scrape.Facility
	for _, f := range facs {
		if f.State != "" {
			out = append(out, f)
		}
	}
	return *snap(t, out...)
}

func lift1(s scrape.State) scrape.Facility  { return fac(scrape.Lift, "Rüfikopfbahn I", s) }
func piste1(s scrape.State) scrape.Facility { return fac(scrape.Piste, "181 Steinmännle", s) }

func record(h *History, snaps ...scrape.Snapshot) []Entry {
	for _, s := range snaps {
		h.Record(s)
	}
	return h.View().Entries
}

func TestHistoryEntry(t *testing.T) {
	got := record(testHistory(""), check(at(10, 0)), check(at(12, 0), lift1(scrape.Closed)))
	want := []Entry{{
		At: at(12, 0), Prev: at(10, 0), Route: "t", Light: Red, Changed: true,
		Items: []ItemChange{{Kind: "lift", Name: "Rüfikopfbahn I", State: scrape.Closed}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestHistoryLiftHours(t *testing.T) {
	for _, tc := range []struct {
		hour, min int
		recorded  bool
	}{{9, 29, false}, {9, 30, true}, {15, 30, true}, {15, 31, false}, {17, 0, false}} {
		h := testHistory("")
		got := record(h, check(day(time.December, 4, 10, 0)), check(at(tc.hour, tc.min), lift1(scrape.Closed)))
		if (len(got) == 1) != tc.recorded {
			t.Errorf("%02d:%02d: %d entries", tc.hour, tc.min, len(got))
		}
	}
	// The evening closing is not a baseline: next morning equals the last
	// check in lift hours.
	got := record(testHistory(""),
		check(day(time.December, 4, 15, 0)),
		check(day(time.December, 4, 17, 0), lift1(scrape.Closed), piste1(scrape.Closed)),
		check(at(8, 0), lift1(scrape.Closed)),
		check(at(9, 30)),
	)
	if len(got) != 0 {
		t.Errorf("evening closing recorded: %+v", got)
	}
}

func TestHistoryUsesTodaysRoutesOnBothSides(t *testing.T) {
	old := routes.Route{ID: "t", Resort: "arlberg", Variants: []routes.Variant{{ID: "main", Steps: []routes.Step{
		one(lift("Rüfikopfbahn I")),
	}}}}
	path := filepath.Join(t.TempDir(), "history.json")
	h := testHistory(path, old)
	h.Record(check(at(10, 0), piste1(scrape.Closed)))
	if err := h.Save(); err != nil {
		t.Fatal(err)
	}
	// A release adds the closed piste: the route turns red, nothing changed.
	h = testHistory(path)
	if err := h.Load(); err != nil {
		t.Fatal(err)
	}
	if got := record(h, check(at(12, 0), piste1(scrape.Closed))); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestHistoryStaleness(t *testing.T) {
	// The checks are far apart and long ago; neither side may turn grey.
	got := record(testHistory(""), check(day(time.December, 1, 10, 0)), check(at(10, 0), lift1(scrape.Closed)))
	if len(got) != 1 || got[0].Light != Red || !got[0].Changed {
		t.Fatalf("got %+v", got)
	}
}

func TestHistoryUnknownIsNotClosed(t *testing.T) {
	for name, gone := range map[string]scrape.Facility{
		"missing": lift1(""),
		"unknown": lift1(scrape.Unknown),
	} {
		t.Run(name, func(t *testing.T) {
			h := testHistory("")
			if got := record(h, check(at(10, 0)), check(at(11, 0), gone), check(at(12, 0))); len(got) != 0 {
				t.Fatalf("hiccup recorded: %+v", got)
			}
			// Unknown in the older check only.
			h = testHistory("")
			if got := record(h, check(at(10, 0), gone), check(at(11, 0), lift1(scrape.Closed))); len(got) != 0 {
				t.Fatalf("first sighting recorded: %+v", got)
			}
			// Gone for one check, back in another state.
			h = testHistory("")
			got := record(h, check(at(10, 0)), check(at(11, 0), gone), check(at(12, 0), lift1(scrape.Closed)))
			if len(got) != 1 || !got[0].Changed || len(got[0].Items) != 1 || got[0].Items[0].State != scrape.Closed {
				t.Fatalf("return in another state: %+v", got)
			}
		})
	}
	t.Run("renamed piste is matched by number", func(t *testing.T) {
		renamed := check(at(11, 0), piste1(""))
		renamed.Facilities = append(renamed.Facilities, fac(scrape.Piste, "181 Other name", scrape.Closed))
		got := record(testHistory(""), check(at(10, 0)), renamed)
		if len(got) != 1 || len(got[0].Items) != 1 || got[0].Items[0].State != scrape.Closed {
			t.Fatalf("got %+v", got)
		}
		if got := record(testHistory(""), renamed, check(at(12, 0), piste1(scrape.Closed))); len(got) != 0 {
			t.Fatalf("rename recorded: %+v", got)
		}
	})
	t.Run("tour status", func(t *testing.T) {
		r := routes.Route{ID: "k", Resort: "arlberg", Variants: []routes.Variant{
			{ID: "yellow", Official: "Tour gelb", Steps: []routes.Step{one(lift("Rüfikopfbahn I"))}},
			{ID: "orange", Official: "Tour orange", Steps: []routes.Step{one(lift("Seekopfbahn"))}},
		}}
		tours := func(tm time.Time, yellow scrape.State) scrape.Snapshot {
			// Both lifts are closed, so only the tour status keeps it open.
			s := check(tm, lift1(scrape.Closed), fac(scrape.Lift, "Seekopfbahn", scrape.Closed))
			if yellow != "" {
				s.Facilities = append(s.Facilities, fac(scrape.Tour, "Tour gelb", yellow))
			}
			s.Facilities = append(s.Facilities, fac(scrape.Tour, "Tour orange", scrape.Closed))
			return s
		}
		for _, gone := range []scrape.State{"", scrape.Unknown, scrape.Limited} {
			h := testHistory("", r)
			if got := record(h, tours(at(10, 0), scrape.Open), tours(at(11, 0), gone), tours(at(12, 0), scrape.Open)); len(got) != 0 {
				t.Fatalf("tour %q recorded: %+v", gone, got)
			}
		}
		got := record(testHistory("", r), tours(at(10, 0), scrape.Open), tours(at(11, 0), ""), tours(at(12, 0), scrape.Closed))
		want := []VariantChange{{ID: "yellow", Open: false}}
		if len(got) != 1 || !got[0].Changed || !reflect.DeepEqual(got[0].Variants, want) || len(got[0].Items) != 0 {
			t.Fatalf("got %+v", got)
		}
	})
}

func TestHistoryItemChanges(t *testing.T) {
	h := testHistory("")
	got := record(h, check(at(10, 0), lift1(scrape.Closed)), check(at(11, 0), lift1(scrape.Limited)))
	if len(got) != 0 {
		t.Fatalf("closed to limited is no change: %+v", got)
	}
	got = record(h, check(at(12, 0)))
	if len(got) != 1 || got[0].Items[0].State != scrape.Open || got[0].Light != Green {
		t.Fatalf("got %+v", got)
	}
	// An item used by two directions is listed once, in route order; a
	// changed item without a light flip is still an entry.
	r := routes.Route{ID: "t", Resort: "arlberg", Variants: []routes.Variant{
		{ID: "a", Steps: []routes.Step{one(lift("Rüfikopfbahn I")), one(piste("181", "Steinmännle"))}},
		{ID: "b", Steps: []routes.Step{one(piste("181", "Steinmännle")), one(lift("Seekopfbahn"))}},
	}}
	got = record(testHistory("", r), check(at(10, 0)), check(at(11, 0), piste1(scrape.Closed)))
	if len(got) != 1 || len(got[0].Items) != 1 || len(got[0].Variants) != 2 {
		t.Fatalf("got %+v", got)
	}
	got = record(testHistory("", r), check(at(10, 0)), check(at(11, 0), lift1(scrape.Closed)))
	if len(got) != 1 || got[0].Changed || got[0].Light != Green || len(got[0].Variants) != 1 {
		t.Fatalf("got %+v", got)
	}
}

func TestHistoryBaseline(t *testing.T) {
	h := testHistory("")
	if got := record(h, check(at(10, 0), lift1(scrape.Closed))); len(got) != 0 || !h.View().Since.Equal(at(10, 0)) {
		t.Fatalf("first check: %+v since %v", got, h.View().Since)
	}
	if got := record(h, check(day(time.December, 12, 10, 1))); len(got) != 0 {
		t.Fatalf("baseline over 7 days old: %+v", got)
	}
	got := record(h, check(day(time.December, 19, 10, 1), lift1(scrape.Closed)))
	if len(got) != 1 {
		t.Fatalf("exactly 7 days is compared: %+v", got)
	}
}

func TestHistoryIgnoresOldChecks(t *testing.T) {
	h := testHistory("")
	got := record(h,
		check(at(11, 0)),
		check(at(11, 0), lift1(scrape.Closed)),
		check(at(10, 0), lift1(scrape.Closed)),
		check(at(12, 0)),
	)
	if len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestHistorySeason(t *testing.T) {
	// changes records a closing on the given day.
	changes := func(h *History, d time.Time) {
		h.Record(check(d))
		h.Record(check(d.Add(time.Hour), lift1(scrape.Closed)))
	}
	at10 := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 10, 0, 0, 0, vienna) }

	t.Run("wrapping", func(t *testing.T) {
		h := testHistory("")
		changes(h, at10(2026, 12, 5))
		changes(h, at10(2027, 4, 30))
		if got := h.View().Entries; len(got) != 2 || !h.View().Since.Equal(at10(2026, 12, 5)) {
			t.Fatalf("new year is the same season: %d since %v", len(got), h.View().Since)
		}
		h.Record(check(at10(2027, 11, 20)))
		if got := h.View().Entries; len(got) != 0 || !h.View().Since.Equal(at10(2027, 11, 20)) {
			t.Fatalf("next season: %d since %v", len(got), h.View().Since)
		}
	})
	t.Run("not wrapping", func(t *testing.T) {
		h := testHistory("")
		h.season = Season{1, 10, 4, 30}
		changes(h, at10(2026, 2, 1))
		changes(h, at10(2027, 1, 9)) // still counts as the 2026 season
		if got := h.View().Entries; len(got) != 2 {
			t.Fatalf("got %d", len(got))
		}
		changes(h, at10(2027, 1, 10))
		// The reopening at 10:00 and the closing at 11:00.
		if got := h.View().Entries; len(got) != 2 || !h.View().Since.Equal(at10(2027, 1, 10)) {
			t.Fatalf("new season: %d since %v", len(got), h.View().Since)
		}
	})
}

func TestHistoryOrderAndCopy(t *testing.T) {
	a, b := testRoute(), testRoute()
	a.ID, a.Resort, b.ID, b.Resort = "z-first", "arlberg", "a-second", "arlberg"
	h := testHistory("", a, b)
	got := record(h, check(at(10, 0)), check(at(11, 0), lift1(scrape.Closed)), check(at(12, 0)))
	var order []string
	for _, e := range got {
		order = append(order, e.At.Format("15:04")+" "+e.Route)
	}
	want := []string{"12:00 z-first", "12:00 a-second", "11:00 z-first", "11:00 a-second"}
	if !reflect.DeepEqual(order, want) {
		t.Fatalf("got %v", order)
	}
	got[0].Items[0].Name = "changed"
	if h.View().Entries[0].Items[0].Name == "changed" {
		t.Fatal("Entries does not copy")
	}
}

func TestHistoryLoadSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	h := testHistory(path)
	if err := h.Load(); err != nil {
		t.Fatalf("missing file: %v", err)
	}
	if err := h.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("saved without a change")
	}
	want := record(h, check(at(10, 0)), check(at(11, 0), lift1(scrape.Closed)))
	if err := h.Save(); err != nil {
		t.Fatal(err)
	}

	h2 := testHistory(path)
	if err := h2.Load(); err != nil {
		t.Fatal(err)
	}
	got := h2.View().Entries
	if len(got) != 1 || !got[0].At.Equal(want[0].At) || !got[0].Prev.Equal(want[0].Prev) ||
		!reflect.DeepEqual(got[0].Items, want[0].Items) || !h2.View().Since.Equal(at(10, 0)) {
		t.Fatalf("got %+v since %v", got, h2.View().Since)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := h2.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("saved again without a change")
	}
	// The baseline survived the restart.
	if got := record(h2, check(at(12, 0))); len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
}

// readBad returns the one file that Load moved aside.
func readBad(t *testing.T, path string) []byte {
	t.Helper()
	moved, err := filepath.Glob(path + ".bad-*")
	if err != nil || len(moved) != 1 {
		t.Fatalf("moved aside: %v, %v", moved, err)
	}
	b, err := os.ReadFile(moved[0])
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestHistoryDamagedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := testHistory(path)
	if err := h.Load(); err == nil {
		t.Fatal("want an error")
	}
	record(h, check(at(10, 0)))
	if err := h.Save(); err != nil {
		t.Fatal(err)
	}
	if b := readBad(t, path); string(b) != "{broken" {
		t.Fatalf("bad file: %q", b)
	}
}

func TestHistoryConcurrent(t *testing.T) {
	h := testHistory(filepath.Join(t.TempDir(), "history.json"))
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := range 100 {
			state := scrape.Open
			if i%2 == 1 {
				state = scrape.Closed
			}
			h.Record(check(at(10, 0).Add(time.Duration(i)*time.Minute), lift1(state)))
			if err := h.Save(); err != nil {
				t.Error(err)
			}
		}
	})
	for range 4 {
		wg.Go(func() {
			for range 100 {
				for _, e := range h.View().Entries {
					_ = e.Items[0].Name
				}
				_ = h.View().Since
			}
		})
	}
	wg.Wait()
	if got := h.View().Entries; len(got) != 99 {
		t.Fatalf("got %d entries", len(got))
	}
}
