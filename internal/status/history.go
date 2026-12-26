package status

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/JustinBulters/skiroutecheck/internal/routes"
	"github.com/JustinBulters/skiroutecheck/internal/scrape"
)

// Only checks inside these local times of day (both inclusive, to the minute)
// are recorded, so the morning opening and evening closing never show up.
const (
	historyFrom = 9*time.Hour + 30*time.Minute
	historyTo   = 15*time.Hour + 30*time.Minute
)

// historyMaxGap is how old the state we compare with may be. After a longer
// gap (off-season, long outage) the changes say nothing useful.
const historyMaxGap = 7 * 24 * time.Hour

// Entry is what one check changed for one route.
type Entry struct {
	At       time.Time       `json:"at"`   // the check that saw the change
	Prev     time.Time       `json:"prev"` // the check it was compared with
	Route    string          `json:"route"`
	Light    Light           `json:"light"`   // route light after this check
	Changed  bool            `json:"changed"` // the route light flipped
	Variants []VariantChange `json:"variants,omitempty"`
	Items    []ItemChange    `json:"items,omitempty"`
	// Via lists the optional lifts and pistes an open circuit depends on since
	// this check, because they replace a closed part of it.
	Via []ItemChange `json:"via,omitempty"`
}

// VariantChange is a direction that opened or closed. Routes with a single
// variant never have one: Entry.Changed says the same.
type VariantChange struct {
	ID   string `json:"id"`
	Open bool   `json:"open"`
}

// ItemChange is a lift or piste that opened or stopped being open. It copies
// the route item, so later edits of the route files leave history alone.
type ItemChange struct {
	Kind   string       `json:"kind"`
	Name   string       `json:"name,omitempty"`
	Code   string       `json:"code,omitempty"`
	Number string       `json:"number,omitempty"`
	Level  string       `json:"level,omitempty"`
	State  scrape.State `json:"state"` // the new state
	// Optional: not on the circuit itself, but it can replace a part of it.
	Optional bool `json:"optional,omitempty"`
}

// RouteState says since when a route has its light.
type RouteState struct {
	Light Light     `json:"light"`
	From  time.Time `json:"from"`
	// Exact: a check saw the light flip at From. Otherwise it may be older:
	// recording started then, or the light changed without a visible opening
	// or closing (a release changed the route, a lift was not listed before).
	Exact bool `json:"exact"`
}

// baseline is the last compared check of a resort.
type baseline struct {
	Fetched    time.Time      `json:"fetched"`
	Facilities []seenFacility `json:"facilities"`
}

// seenFacility is a lift or piste in its last known state. Seen is when the
// resort last listed it, set only when that was before the baseline's check.
type seenFacility struct {
	scrape.Facility
	Seen time.Time `json:"seen,omitzero"`
}

func (b baseline) snapshot(resort string) *scrape.Snapshot {
	sn := &scrape.Snapshot{Resort: resort, Fetched: b.Fetched, Facilities: make([]scrape.Facility, len(b.Facilities))}
	for i, f := range b.Facilities {
		sn.Facilities[i] = f.Facility
	}
	return sn
}

type historyState struct {
	Since     time.Time             `json:"since"`
	Baselines map[string]baseline   `json:"baselines"` // by resort
	Routes    map[string]RouteState `json:"routes"`
	Entries   []Entry               `json:"entries"`
}

func (st *historyState) init() {
	if st.Baselines == nil {
		st.Baselines = map[string]baseline{}
	}
	if st.Routes == nil {
		st.Routes = map[string]RouteState{}
	}
}

// History records when routes, lifts and pistes opened or closed during the
// current season, and persists that to disk.
type History struct {
	path   string
	cat    *routes.Catalog
	season Season
	loc    *time.Location

	saveMu sync.Mutex // one writer of the file at a time

	mu      sync.RWMutex
	state   historyState
	version int // bumped on every change
	saved   int // version that is on disk
}

// NewHistory creates a history persisted at path ("" = memory only).
func NewHistory(path string, cat *routes.Catalog, season Season, loc *time.Location) *History {
	h := &History{path: path, cat: cat, season: season, loc: loc}
	h.state.init()
	return h
}

// Load reads the persisted history, if any. A file that cannot be read is
// moved aside, so the next save never overwrites a season of history; when
// even that fails, the history stays in memory only.
func (h *History) Load() error {
	if h.path == "" {
		return nil
	}
	b, err := os.ReadFile(h.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	var st historyState
	if err == nil {
		err = json.Unmarshal(b, &st)
	}
	if err != nil {
		bad := h.path + ".bad-" + time.Now().UTC().Format("20060102T150405.000")
		if rerr := os.Rename(h.path, bad); rerr != nil {
			h.path = ""
			return fmt.Errorf("history is not saved until the file is fixed: %w", errors.Join(err, rerr))
		}
		return fmt.Errorf("unreadable history moved to %s: %w", bad, err)
	}
	st.init()
	h.mu.Lock()
	defer h.mu.Unlock()
	h.state = st
	return nil
}

// Save writes the history if it changed since the last save.
func (h *History) Save() error {
	if h.path == "" {
		return nil
	}
	h.saveMu.Lock()
	defer h.saveMu.Unlock()
	h.mu.RLock()
	version, saved := h.version, h.saved
	var b []byte
	var err error
	if version != saved {
		b, err = json.Marshal(h.state)
	}
	h.mu.RUnlock()
	if version == saved || err != nil {
		return err
	}
	if err := writeFileAtomic(h.path, b); err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.saved = version
	return nil
}

// HistoryView is a consistent copy of the history.
type HistoryView struct {
	Since   time.Time // when recording started this season, zero before the first check
	Entries []Entry   // newest first; the same time is in catalog route order
	// Checks holds the last compared check per resort. A page shows this
	// instead of the live status, which also follows the evening closing.
	Checks map[string]*scrape.Snapshot
	Routes map[string]RouteState // by route id
}

// View returns a copy of everything, taken at one moment.
func (h *History) View() HistoryView {
	h.mu.RLock()
	v := HistoryView{
		Since: h.state.Since, Entries: slices.Clone(h.state.Entries),
		Checks: map[string]*scrape.Snapshot{}, Routes: maps.Clone(h.state.Routes),
	}
	for i := range v.Entries {
		e := &v.Entries[i]
		e.Variants, e.Items, e.Via = slices.Clone(e.Variants), slices.Clone(e.Items), slices.Clone(e.Via)
	}
	for id, b := range h.state.Baselines {
		v.Checks[id] = b.snapshot(id)
	}
	h.mu.RUnlock()
	order := map[string]int{}
	for i, r := range h.cat.Routes {
		order[r.ID] = i
	}
	slices.SortStableFunc(v.Entries, func(a, b Entry) int {
		if c := b.At.Compare(a.At); c != 0 {
			return c
		}
		return cmp.Compare(order[a.Route], order[b.Route])
	})
	return v
}

// Record compares a check with the previous one of the same resort and adds
// an entry for every route that changed.
func (h *History) Record(snap scrape.Snapshot) {
	at := snap.Fetched.Round(0) // drop the monotonic clock reading
	local := at.In(h.loc)
	tod := time.Duration(local.Hour())*time.Hour + time.Duration(local.Minute())*time.Minute
	if tod < historyFrom || tod > historyTo {
		return
	}
	var rs []routes.Route
	for _, r := range h.cat.Routes {
		if r.Resort == snap.Resort {
			rs = append(rs, r)
		}
	}
	if len(rs) == 0 {
		return
	}
	next := baseline{Fetched: at, Facilities: known(snap.Facilities)}

	h.mu.Lock()
	defer h.mu.Unlock()
	base, ok := h.state.Baselines[snap.Resort]
	if ok && !at.After(base.Fetched) {
		return
	}
	h.version++
	h.startSeason(at)
	if !ok || at.Sub(base.Fetched) > historyMaxGap {
		h.state.Baselines[snap.Resort] = next
		for _, r := range rs {
			light := Evaluate(r, next.snapshot(snap.Resort), at).Light
			h.state.Routes[r.ID] = RouteState{Light: light, From: at}
		}
		return
	}
	// Both sides are evaluated with today's route files, so a release that
	// changes a route does not look like lifts opening or closing.
	before, next := align(rs, base, next)
	h.state.Baselines[snap.Resort] = next
	old, now := before.snapshot(snap.Resort), next.snapshot(snap.Resort)
	for _, r := range rs {
		e := diffRoute(Evaluate(r, old, old.Fetched), Evaluate(r, now, at))
		if e.Changed || len(e.Variants) > 0 || len(e.Items) > 0 || len(e.Via) > 0 {
			e.At, e.Prev = at, base.Fetched
			h.state.Entries = append(h.state.Entries, e)
		}
		if e.Changed || h.state.Routes[r.ID].Light != e.Light {
			h.state.Routes[r.ID] = RouteState{Light: e.Light, From: at, Exact: e.Changed}
		}
	}
}

// startSeason drops everything from before the season that t belongs to.
func (h *History) startSeason(t time.Time) {
	year := t.In(h.loc).Year()
	start := time.Date(year, time.Month(h.season.StartMonth), h.season.StartDay, 0, 0, 0, 0, h.loc)
	if start.After(t) {
		start = time.Date(year-1, time.Month(h.season.StartMonth), h.season.StartDay, 0, 0, 0, 0, h.loc)
	}
	if !h.state.Since.Before(start) {
		return
	}
	h.state.Entries = slices.DeleteFunc(h.state.Entries, func(e Entry) bool { return e.At.Before(start) })
	h.state.Since = t             // also when it was not set yet
	if len(h.state.Entries) > 0 { // SEASON was changed halfway: keep what still fits
		h.state.Since = start
	}
}

// align makes "unknown" never count as a change: a lift or piste that one
// check lacks gets the state it has in the other (a renamed lift, a hiccup in
// the resort's page). It works on the resort's own names, because a piste
// that is missing could otherwise be mistaken for another one with the same
// number. What the resort has not listed for historyMaxGap is dropped.
func align(rs []routes.Route, before, after baseline) (baseline, baseline) {
	before.Facilities = slices.DeleteFunc(slices.Clone(before.Facilities), func(f seenFacility) bool {
		return !f.Seen.IsZero() && after.Fetched.Sub(f.Seen) > historyMaxGap
	})
	inBefore, inAfter := names(before), names(after)

	// A piste found by its number under a new name, while its old name is
	// gone, was renamed: the old name must not live on next to the new one.
	renamed := map[string]bool{}
	old, now := before.snapshot(""), after.snapshot("")
	for _, r := range rs {
		a, b := routeItems(Evaluate(r, old, old.Fetched)), routeItems(Evaluate(r, now, now.Fetched))
		for i := range a { // same route, so same items in the same order
			if a[i].Matched == "" || b[i].Matched == "" {
				continue
			}
			x, y := facilityKey(a[i].Kind, a[i].Matched), facilityKey(b[i].Kind, b[i].Matched)
			if x != y && !inAfter[x] && !inBefore[y] {
				renamed[x], renamed[y] = true, true
			}
		}
	}

	var addBefore, addAfter []seenFacility
	for _, f := range after.Facilities {
		if k := facilityKey(string(f.Kind), f.Name); !inBefore[k] && !renamed[k] {
			addBefore = append(addBefore, f)
		}
	}
	for _, f := range before.Facilities {
		if k := facilityKey(string(f.Kind), f.Name); !inAfter[k] && !renamed[k] {
			if f.Seen.IsZero() {
				f.Seen = before.Fetched
			}
			addAfter = append(addAfter, f)
		}
	}
	before.Facilities = append(before.Facilities, addBefore...)
	after.Facilities = append(after.Facilities, addAfter...)
	return before, after
}

func facilityKey(kind, name string) string { return kind + "|" + scrape.Normalize(name) }

func names(b baseline) map[string]bool {
	m := make(map[string]bool, len(b.Facilities))
	for _, f := range b.Facilities {
		m[facilityKey(string(f.Kind), f.Name)] = true
	}
	return m
}

// known keeps only the states that say something; Index would let an unknown
// one hide a known one. A resort's tour status only counts when it is a clear
// open or closed.
func known(facs []scrape.Facility) []seenFacility {
	out := make([]seenFacility, 0, len(facs))
	for _, f := range facs {
		clearState := f.State == scrape.Open || f.State == scrape.Closed
		if f.State == scrape.Unknown || (f.Kind == scrape.Tour && !clearState) {
			continue
		}
		out = append(out, seenFacility{Facility: f})
	}
	return out
}

// routeItem is an item of an evaluated route; optional ones belong to an
// optional route of a step.
type routeItem struct {
	ItemStatus
	optional bool
}

// routeItems lists every item of an evaluated route in route order, repeats
// included. Extra steps are left out: they are only suggestions.
func routeItems(rs RouteStatus) []routeItem {
	var out []routeItem
	for _, v := range rs.Variants {
		for _, st := range v.Steps {
			if st.Extra {
				continue
			}
			for _, alt := range st.Alts {
				for _, it := range alt {
					out = append(out, routeItem{ItemStatus: it})
				}
			}
			for _, o := range st.Options {
				for _, it := range o.Items {
					out = append(out, routeItem{ItemStatus: it, optional: true})
				}
			}
		}
	}
	return out
}

// usedOptions lists the items of the optional routes that keep rs open.
func usedOptions(rs RouteStatus) []ItemChange {
	var out []ItemChange
	for _, v := range rs.Variants {
		for _, st := range v.Steps {
			for _, o := range st.Options {
				if !o.Used || !v.Open || rs.Light != Green {
					continue
				}
				for _, it := range o.Items {
					if c := itemChange(it, true); !slices.Contains(out, c) {
						out = append(out, c)
					}
				}
			}
		}
	}
	return out
}

func itemChange(it ItemStatus, optional bool) ItemChange {
	return ItemChange{
		Kind: it.Kind, Name: it.Name, Code: it.Code, Number: it.Number, Level: it.Level,
		State: it.State, Optional: optional,
	}
}

// diffRoute describes how a route went from before to after.
func diffRoute(before, after RouteStatus) Entry {
	e := Entry{Route: after.Route.ID, Light: after.Light, Changed: before.Light != after.Light}
	if len(after.Variants) > 1 {
		for i, v := range after.Variants {
			if v.Open != before.Variants[i].Open {
				e.Variants = append(e.Variants, VariantChange{ID: v.ID, Open: v.Open})
			}
		}
	}
	old, now := routeItems(before), routeItems(after)
	seen, required := map[string]bool{}, map[string]bool{}
	for _, it := range now {
		if !it.optional {
			required[itemKey(it.Item)] = true // also when it is an option elsewhere
		}
	}
	for i, it := range now {
		key := itemKey(it.Item)
		if seen[key] {
			continue
		}
		seen[key] = true
		// Unknown in both checks leaves nothing to compare.
		if it.State == scrape.Unknown || old[i].State == scrape.Unknown || it.Open() == old[i].Open() {
			continue
		}
		e.Items = append(e.Items, itemChange(it.ItemStatus, !required[key]))
	}
	if via := usedOptions(after); !slices.Equal(via, usedOptions(before)) {
		e.Via = via
	}
	return e
}
