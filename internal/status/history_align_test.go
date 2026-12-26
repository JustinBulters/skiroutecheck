package status

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/JustinBulters/skiroutecheck/internal/routes"
	"github.com/JustinBulters/skiroutecheck/internal/scrape"
)

// Several pistes of a resort share a number, and a route item falls back to
// its number when the name is missing. Hiding any one item for one check, with
// every other piste of that number closed, must not look like a change.
func TestHistoryHiccupOnRealRoutes(t *testing.T) {
	cat, err := routes.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, res := range cat.Resorts {
		var facs []scrape.Facility
		have := map[string]bool{}
		add := func(k scrape.Kind, name string, s scrape.State) {
			if key := facilityKey(string(k), name); name != "" && !have[key] {
				have[key] = true
				facs = append(facs, fac(k, name, s))
			}
		}
		for _, r := range cat.Routes {
			if r.Resort != res.ID {
				continue
			}
			for _, v := range r.Variants {
				add(scrape.Tour, v.Official, scrape.Open)
			}
			for _, it := range routeItems(Evaluate(r, nil, at(10, 0))) {
				name := it.Label()
				if len(it.Match) > 0 {
					name = it.Match[0]
				}
				add(scrape.Kind(it.Kind), name, scrape.Open)
			}
		}
		onRoute := len(facs)
		for _, r := range cat.Routes {
			for _, it := range routeItems(Evaluate(r, nil, at(10, 0))) {
				if r.Resort == res.ID && it.Kind == "piste" && it.Number != "" {
					add(scrape.Piste, it.Number+" Somewhere else", scrape.Closed)
				}
			}
		}
		for i := range onRoute {
			for _, gone := range []scrape.State{"", scrape.Unknown} {
				mk := func(tm time.Time, hide bool) scrape.Snapshot {
					s := scrape.Snapshot{Resort: res.ID, Fetched: tm}
					for j, f := range facs {
						if hide && i == j {
							if gone == "" {
								continue
							}
							f.State = gone
						}
						s.Facilities = append(s.Facilities, f)
					}
					return s
				}
				h := NewHistory("", cat, DefaultSeason, vienna)
				if got := record(h, mk(at(10, 0), false), mk(at(10, 30), true), mk(at(11, 0), false)); len(got) != 0 {
					t.Errorf("%s: %q as %q for one check: %+v", res.ID, facs[i].Name, gone, got[0])
				}
			}
		}
	}
}

// Seen for the first time says nothing about before, also when it is open.
func TestHistoryFirstSighting(t *testing.T) {
	for _, first := range []scrape.State{scrape.Open, scrape.Closed} {
		for _, gone := range []scrape.State{"", scrape.Unknown} {
			got := record(testHistory(""), check(at(10, 0), lift1(gone)), check(at(11, 0), lift1(first)))
			if len(got) != 0 {
				t.Errorf("%q, then %s: %+v", gone, first, got)
			}
		}
	}
}

func TestHistoryTwoRoutesInOneResort(t *testing.T) {
	a, b := testRoute(), testRoute()
	a.ID, a.Resort, b.ID, b.Resort = "a", "arlberg", "b", "arlberg"
	b.Variants = []routes.Variant{{ID: "main", Steps: []routes.Step{one(lift("Seekopfbahn"))}}}
	seekopf := func(s scrape.State) scrape.Facility { return fac(scrape.Lift, "Seekopfbahn", s) }
	h := testHistory("", a, b)
	if got := record(h, check(at(10, 0)), check(at(10, 30), seekopf("")), check(at(11, 0))); len(got) != 0 {
		t.Fatalf("hiccup recorded: %+v", got)
	}
	// Route a has the Zürserseebahn as the other way up; route b does not.
	got := record(h, check(at(11, 30), seekopf(scrape.Closed)))
	if len(got) != 2 || got[0].Route != "a" || got[0].Changed || len(got[0].Items) != 1 || got[1].Route != "b" || !got[1].Changed {
		t.Fatalf("got %+v", got)
	}
	// The second alternative is recorded as well.
	got = record(h, check(at(12, 0), seekopf(scrape.Closed), fac(scrape.Lift, "Zürserseebahn", scrape.Closed)))
	if len(got) != 3 || !got[0].Changed || len(got[0].Items) != 1 || got[0].Items[0].Name != "Zürserseebahn" {
		t.Fatalf("got %+v", got)
	}
}

// A lift that was away for more than 7 days is not compared with what it was.
func TestHistoryForgetsWhatIsLongGone(t *testing.T) {
	for days, want := range map[int]int{5: 1, 9: 0} {
		h := testHistory("")
		h.Record(check(day(time.December, 1, 10, 0)))
		for d := 2; d <= 1+days; d++ {
			h.Record(check(day(time.December, d, 10, 0), lift1("")))
		}
		if got := record(h, check(day(time.December, 1+days, 11, 0), lift1(scrape.Closed))); len(got) != want {
			t.Errorf("away for %d days: %+v", days, got)
		}
	}
}

func TestHistoryRouteState(t *testing.T) {
	want := func(h *History, light Light, from time.Time, exact bool) {
		t.Helper()
		if st := h.View().Routes["t"]; st.Light != light || !st.From.Equal(from) || st.Exact != exact {
			t.Errorf("got %+v, want %s from %v exact %v", st, light, from, exact)
		}
	}
	h := testHistory("")
	h.Record(check(at(10, 0)))
	want(h, Green, at(10, 0), false) // may have been open for longer
	h.Record(check(at(10, 30)))
	want(h, Green, at(10, 0), false)
	h.Record(check(at(11, 0), lift1(scrape.Closed)))
	want(h, Red, at(11, 0), true)
	h.Record(check(at(11, 30), lift1(scrape.Closed), piste1(scrape.Closed)))
	want(h, Red, at(11, 0), true)

	later := day(time.December, 20, 10, 0) // too long ago to compare
	h.Record(check(later))
	want(h, Green, later, false)

	// First listed at 12:00: not an opening, but the light is new.
	h = testHistory("")
	h.Record(check(at(10, 0), lift1("")))
	seen := at(12, 0)
	if got := record(h, check(seen)); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
	want(h, Green, seen, false)
}

func TestHistorySeasonSettingChanged(t *testing.T) {
	h := testHistory("")
	record(h,
		check(day(time.November, 25, 10, 0)), check(day(time.November, 25, 11, 0), lift1(scrape.Closed)),
		check(day(time.December, 1, 10, 0)), check(day(time.December, 5, 10, 0), lift1(scrape.Closed)))
	h.season = Season{12, 1, 4, 30}
	h.Record(check(day(time.December, 7, 10, 0), lift1(scrape.Closed)))
	v := h.View()
	if start := day(time.December, 1, 0, 0); len(v.Entries) != 2 || !v.Since.Equal(start) {
		t.Fatalf("%d entries since %v", len(v.Entries), v.Since)
	}
}

func TestHistoryUnreadableFile(t *testing.T) {
	dir := t.TempDir()
	// A folder in its place: it exists, but reading it fails.
	path := filepath.Join(dir, "history.json")
	if err := os.Mkdir(path, 0o750); err != nil {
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
	if moved, _ := filepath.Glob(path + ".bad-*"); len(moved) != 1 {
		t.Fatalf("moved aside: %v", moved)
	}

	// It can't be moved either: nothing may be written over it.
	h = testHistory(filepath.Join(dir, "no\x00name"))
	if err := h.Load(); err == nil {
		t.Fatal("want an error")
	}
	if got := record(h, check(at(10, 0)), check(at(11, 0), lift1(scrape.Closed))); len(got) != 1 || h.path != "" {
		t.Fatalf("got %+v, path %q", got, h.path)
	}
	if err := h.Save(); err != nil {
		t.Fatal(err)
	}
}

func TestHistorySaveRetries(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "later")
	path := filepath.Join(dir, "history.json")
	h := testHistory(path)
	record(h, check(at(10, 0)), check(at(11, 0), lift1(scrape.Closed)))
	if err := h.Save(); err == nil {
		t.Fatal("want an error")
	}
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := h.Save(); err != nil {
		t.Fatal(err)
	}
	h = testHistory(path)
	if err := h.Load(); err != nil || len(h.View().Entries) != 1 {
		t.Fatalf("%v, %+v", err, h.View().Entries)
	}
}

func TestHistoryViewCopies(t *testing.T) {
	h, _ := optionHistory(t)
	h.state.Entries = []Entry{{Variants: []VariantChange{{ID: "a"}}, Items: []ItemChange{{Name: "a"}}, Via: []ItemChange{{Name: "a"}}}}
	h.state.Routes["t"] = RouteState{Light: Red}
	h.state.Baselines["arlberg"] = baseline{Facilities: known(check(at(10, 0)).Facilities)}
	v := h.View()
	v.Entries[0].Variants[0].ID, v.Entries[0].Items[0].Name, v.Entries[0].Via[0].Name = "b", "b", "b"
	v.Routes["t"] = RouteState{Light: Green}
	v.Checks["arlberg"].Facilities[0].Name = "b"
	v = h.View()
	if e := v.Entries[0]; e.Variants[0].ID != "a" || e.Items[0].Name != "a" || e.Via[0].Name != "a" ||
		v.Routes["t"].Light != Red || v.Checks["arlberg"].Facilities[0].Name == "b" {
		t.Fatalf("not a copy: %+v", v)
	}
}

// One half is kept open by an option while the other half is closed: the
// circuit is red, so nothing "goes via" that option yet.
func TestHistoryViaOnlyWhenOpen(t *testing.T) {
	r := routes.Route{ID: "t", Resort: "arlberg", AllVariants: true, Variants: []routes.Variant{
		{ID: "north", Steps: []routes.Step{{Any: [][]routes.Item{{piste("181", "Steinmännle")}},
			Options: []routes.Option{{Items: []routes.Item{lift("Seekopfbahn")}}}}}},
		{ID: "south", Steps: []routes.Step{one(lift("Rüfikopfbahn I"))}},
	}}
	got := record(testHistory("", r),
		check(at(10, 0), lift1(scrape.Closed)),
		check(at(10, 30), lift1(scrape.Closed), piste1(scrape.Closed)),
		check(at(11, 0), piste1(scrape.Closed)),
	)
	if len(got) != 2 || len(got[1].Via) != 0 || !got[0].Changed || len(got[0].Via) != 1 || got[0].Via[0].Name != "Seekopfbahn" {
		t.Fatalf("got %+v", got)
	}
}

type fakeScraper struct {
	id    string
	fetch func() (scrape.Snapshot, error)
}

func (f fakeScraper) Resort() string { return f.id }
func (f fakeScraper) Fetch(context.Context, *scrape.Client) (scrape.Snapshot, error) {
	return f.fetch()
}

// The scheduler records every good fetch, and has it on disk before the next
// resort is fetched: the program can be stopped halfway a round.
func TestSchedulerRecordsHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	onDisk := func() int {
		h := testHistory(path)
		if err := h.Load(); err != nil {
			t.Fatal(err)
		}
		return len(h.View().Entries)
	}
	next := check(at(10, 0))
	next.Resort = "" // the scheduler fills this in
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	during, last := -1, false
	sc := &Scheduler{
		Store: NewStore(""), Season: DefaultSeason, Loc: vienna, History: testHistory(path),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Scrapers: []scrape.Scraper{
			fakeScraper{"arlberg", func() (scrape.Snapshot, error) { return next, nil }},
			fakeScraper{"saalbach", func() (scrape.Snapshot, error) {
				during = onDisk()
				if last {
					stop()
				}
				return scrape.Snapshot{}, errors.New("down")
			}},
		},
	}
	sc.fetchAll(ctx)
	if during != 0 {
		t.Fatalf("first check: %d entries", during)
	}
	next, last = check(at(10, 30), lift1(scrape.Closed)), true
	next.Resort = ""
	sc.fetchAll(ctx)
	if during != 1 || onDisk() != 1 {
		t.Fatalf("closing not on disk: %d during, %d after", during, onDisk())
	}
}
