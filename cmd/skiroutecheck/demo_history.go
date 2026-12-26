package main

import (
	"slices"
	"time"

	"github.com/JustinBulters/skiroutecheck/internal/routes"
	"github.com/JustinBulters/skiroutecheck/internal/scrape"
	"github.com/JustinBulters/skiroutecheck/internal/status"
)

// demoDays is how far back the made-up history of demo mode goes.
const demoDays = 25

// The made-up weather, by day number (0 is the oldest). Other days are quiet,
// and so is the last one, so the replay ends in the fixture state.
var (
	demoWindyDays = []int{6, 18}
	demoSmallDays = []int{1, 4, 7, 10, 13, 15, 20, 22}
	demoRouteDays = []int{2, 8, 11, 16, 21, 23} // one per route: its light flips
)

// demoToggle turns a group of facilities into another state for a while.
type demoToggle struct {
	from, to time.Time
	facs     []int // indexes into the resort's fixture facilities
	state    scrape.State
}

type demoResort struct {
	snap    scrape.Snapshot
	toggles []demoToggle
	open    [][]int // route lifts and pistes that are open in the fixture
}

// demoHistory replays invented checks through the real recorder, ending in
// the fixture snapshots of store. It is deterministic and memory only.
func demoHistory(store *status.Store, cat *routes.Catalog, season status.Season, loc *time.Location) *status.History {
	var resorts []*demoResort
	byID := map[string]*demoResort{}
	var newest time.Time
	for _, r := range cat.Resorts {
		if sn := store.Snapshot(r.ID); sn != nil {
			d := &demoResort{snap: *sn}
			resorts, byID[r.ID] = append(resorts, d), d
			if sn.Fetched.After(newest) {
				newest = sn.Fetched
			}
		}
	}

	// The replay ends at the last half hour check inside lift hours.
	end := newest.In(loc).Truncate(30 * time.Minute)
	clock := func(day int, hour, min int) time.Time { // day 0 = end's date
		return time.Date(end.Year(), end.Month(), end.Day()+day, hour, min, 0, 0, loc)
	}
	if end.Before(clock(0, 9, 30)) {
		end = clock(-1, 15, 30)
	} else if end.After(clock(0, 15, 30)) {
		end = clock(0, 15, 30)
	}
	at := func(day, halfHours int) time.Time { // half hours after 09:30
		return clock(day-(demoDays-1), 9, 30+30*halfHours)
	}

	for _, d := range resorts {
		seen := map[int]bool{}
		for _, r := range cat.Routes {
			if r.Resort != d.snap.Resort {
				continue
			}
			for _, v := range status.Evaluate(r, &d.snap, d.snap.Fetched).Variants {
				for _, st := range v.Steps {
					for _, alt := range st.Alts {
						for _, it := range alt {
							g := demoGroup(d.snap, scrape.Kind(it.Kind), it.Matched)
							if it.Open() && len(g) > 0 && !seen[g[0]] {
								seen[g[0]] = true
								d.open = append(d.open, g)
							}
						}
					}
				}
			}
		}
	}

	// Windy days: many closures at the resorts with the most open lifts.
	windy := slices.Clone(resorts)
	slices.SortStableFunc(windy, func(a, b *demoResort) int { return len(b.open) - len(a.open) })
	for i, day := range demoWindyDays {
		if len(windy) == 0 {
			break
		}
		d := windy[i%len(windy)]
		n := min(8+i, len(d.open))
		for j := range n {
			d.toggles = append(d.toggles, demoToggle{
				from: at(day, 1+j%3), to: at(day, 7+j%5),
				facs: d.open[j*len(d.open)/n], state: scrape.Closed,
			})
		}
	}

	// Small days: one to three lifts or pistes closed for a few hours.
	for i, day := range demoSmallDays {
		if len(resorts) == 0 {
			break
		}
		d := resorts[i%len(resorts)]
		for j := range min(1+i%3, len(d.open)) {
			d.toggles = append(d.toggles, demoToggle{
				from: at(day, 1+i%4+j), to: at(day, 7+i%3+j),
				facs: d.open[(i*7+j*5+3)%len(d.open)], state: scrape.Closed,
			})
		}
	}

	// Every route gets one spell with the opposite light.
	for i, r := range cat.Routes {
		if d := byID[r.Resort]; d != nil {
			day := demoRouteDays[i%len(demoRouteDays)]
			d.toggles = append(d.toggles, demoFlip(r, d.snap, at(day, 2+i%3), at(day, 8+i%3))...)
		}
	}

	first := at(0, 0)
	// The demo "season" starts on the first replayed day, so nothing is
	// dropped when the real season started more recently than that.
	season.StartMonth, season.StartDay = int(first.Month()), first.Day()
	h := status.NewHistory("", cat, season, loc)
	for _, d := range resorts {
		// A check every morning, and around every change the check before it.
		var times []time.Time
		for day := range demoDays {
			times = append(times, at(day, 0))
		}
		for _, t := range d.toggles {
			for _, c := range []time.Time{t.from, t.to} {
				times = append(times, c.Add(-30*time.Minute), c)
			}
		}
		times = append(times, end)
		slices.SortFunc(times, time.Time.Compare)
		for _, t := range slices.CompactFunc(times, time.Time.Equal) {
			if t.After(end) {
				break
			}
			snap := d.snap
			snap.Fetched, snap.Facilities = t, slices.Clone(d.snap.Facilities)
			for _, tg := range d.toggles {
				if !t.Before(tg.from) && t.Before(tg.to) {
					for _, f := range tg.facs {
						snap.Facilities[f].State = tg.state
					}
				}
			}
			h.Record(snap)
		}
	}
	return h
}

// demoFlip closes a green route (one item per direction, plus the resort's
// own tour status) or opens everything a red route needs.
func demoFlip(r routes.Route, snap scrape.Snapshot, from, to time.Time) []demoToggle {
	rs := status.Evaluate(r, &snap, snap.Fetched)
	closing := rs.Light == status.Green
	want := scrape.Open
	if closing {
		want = scrape.Closed
	}
	var out []demoToggle
	add := func(kind scrape.Kind, name string) bool {
		g := demoGroup(snap, kind, name)
		if len(g) == 0 {
			return false
		}
		t := demoToggle{from: from, to: to, facs: g, state: want}
		if !closing { // a long list opens and closes bit by bit
			step := time.Duration(len(out)%4) * 30 * time.Minute
			t.from, t.to = from.Add(step), to.Add(step/2).Truncate(30*time.Minute)
		}
		out = append(out, t)
		return true
	}
	for i, v := range rs.Variants {
		add(scrape.Tour, r.Variants[i].Official)
		done := false
		for _, st := range v.Steps {
			if st.Extra {
				continue
			}
			for _, alt := range st.Alts {
				for _, it := range alt {
					// Closing must really close the route: no other way around.
					decides := len(st.Alts) == 1 && len(st.Options) == 0 && (it.Kind == "lift" || !r.FreePistes)
					switch {
					case !closing && !it.Open():
						add(scrape.Kind(it.Kind), it.Matched)
					case closing && !done && decides:
						done = add(scrape.Kind(it.Kind), it.Matched)
					}
				}
			}
		}
	}
	return out
}

// demoGroup returns the facilities that go by name: a name can occur twice.
func demoGroup(snap scrape.Snapshot, kind scrape.Kind, name string) []int {
	var out []int
	for i, f := range snap.Facilities {
		if name != "" && f.Kind == kind && scrape.Normalize(f.Name) == scrape.Normalize(name) {
			out = append(out, i)
		}
	}
	return out
}
