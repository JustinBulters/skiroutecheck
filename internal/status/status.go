// Package status turns resort snapshots into a green/red/grey light per route.
package status

import (
	"strings"
	"time"

	"github.com/JustinBulters/skiroutecheck/internal/routes"
	"github.com/JustinBulters/skiroutecheck/internal/scrape"
)

// Light is what the visitor sees.
type Light string

const (
	Green Light = "go"    // the whole circuit can be skied, if need be via an optional route
	Red   Light = "stop"  // a required lift or piste is not open and nothing replaces it
	Grey  Light = "stale" // no data, or data older than StaleAfter
)

// StaleAfter is how old a snapshot may be before lights turn grey.
const StaleAfter = 6 * time.Hour

// ItemStatus is one lift/piste of a route with its current state.
type ItemStatus struct {
	routes.Item
	State   scrape.State
	Matched string // the resort's own name, empty when not found
}

// Open reports whether the item is fully open.
func (i ItemStatus) Open() bool { return i.State == scrape.Open }

// StepStatus is one step: open when any alternative is fully open, or when an
// option replaces it.
type StepStatus struct {
	Alts    [][]ItemStatus
	Options []OptionStatus
	Extra   bool // only a suggestion; never decides the light
	Open    bool
}

// OptionStatus is one optional route of a step.
type OptionStatus struct {
	Items []ItemStatus
	Note  routes.Text
	Open  bool
	Used  bool // the step is only open because of this option
}

// VariantStatus is the evaluation of one variant (direction).
type VariantStatus struct {
	ID    string
	Label routes.Text
	Steps []StepStatus
	Open  bool
	// ItemsOpen: every step is open, optional routes included. Open equals ItemsOpen unless the
	// resort's own status for this variant decided (Official is set).
	ItemsOpen bool
	// Official is the resort's own state for this variant ("" when the
	// route has none or it was not found); OfficialMissing is set when the
	// route expects one but the resort data does not have it.
	Official        scrape.State
	OfficialMissing bool
	Problems        []ItemStatus // items that keep the variant closed, in route order, de-duplicated
	Replaced        []ItemStatus // closed items that an open option replaces
	Skipped         []ItemStatus // closed pistes without an option, where the choice of pistes is free
	Lifts           int          // number of distinct lifts in this variant
	Pistes          int          // number of distinct pistes in this variant
}

// RouteStatus is the evaluation of one route.
type RouteStatus struct {
	Route    routes.Route
	Light    Light
	Variants []VariantStatus
}

// Evaluate computes the status of r from snap (which may be nil).
func Evaluate(r routes.Route, snap *scrape.Snapshot, now time.Time) RouteStatus {
	rs := RouteStatus{Route: r, Light: Grey}
	var lifts, pistes, tours map[string]scrape.Facility
	if snap != nil {
		lifts = scrape.Index(snap.Facilities, scrape.Lift)
		pistes = scrape.Index(snap.Facilities, scrape.Piste)
		tours = scrape.Index(snap.Facilities, scrape.Tour)
	}
	anyOpen, allOpen := false, len(r.Variants) > 0
	for _, v := range r.Variants {
		vs := evalVariant(v, r.FreePistes, lifts, pistes)
		applyOfficial(&vs, v, tours)
		anyOpen = anyOpen || vs.Open
		allOpen = allOpen && vs.Open
		rs.Variants = append(rs.Variants, vs)
	}
	open := anyOpen
	if r.AllVariants {
		open = allOpen
	}
	switch {
	case snap == nil || now.Sub(snap.Fetched) > StaleAfter:
		rs.Light = Grey
	case open:
		rs.Light = Green
	default:
		rs.Light = Red
	}
	return rs
}

func evalVariant(v routes.Variant, freePistes bool, lifts, pistes map[string]scrape.Facility) VariantStatus {
	vs := VariantStatus{ID: v.ID, Label: v.Label, Open: true, ItemsOpen: true}
	seenItem := map[string]bool{}
	for _, step := range v.Steps {
		ss := StepStatus{Extra: step.Extra}
		liftsOpen := false // some alternative has all its lifts open
		for _, alt := range step.Any {
			items, altOpen, altLifts := lookup(alt, lifts, pistes)
			ss.Alts = append(ss.Alts, items)
			ss.Open = ss.Open || altOpen
			liftsOpen = liftsOpen || altLifts
			for _, it := range alt {
				if key := itemKey(it); !step.Extra && !seenItem[key] {
					seenItem[key] = true
					if it.Kind == "lift" {
						vs.Lifts++
					} else {
						vs.Pistes++
					}
				}
			}
		}
		used := ss.Open || ss.Extra // nothing to replace
		for _, o := range step.Options {
			items, open, _ := lookup(o.Items, lifts, pistes)
			ss.Options = append(ss.Options, OptionStatus{Items: items, Note: o.Note, Open: open, Used: open && !used})
			used = used || open
		}
		switch {
		case ss.Open || ss.Extra:
		case used:
			ss.Open = true
			vs.Replaced = appendClosed(vs.Replaced, ss.Alts)
		case freePistes && liftsOpen:
			ss.Open = true
			vs.Skipped = appendClosed(vs.Skipped, ss.Alts)
		default:
			vs.Open, vs.ItemsOpen = false, false
			vs.Problems = appendClosed(vs.Problems, ss.Alts)
		}
		vs.Steps = append(vs.Steps, ss)
	}
	return vs
}

// lookup finds the state of every item. open: all items are open; liftsOpen:
// all lifts among them are.
func lookup(in []routes.Item, lifts, pistes map[string]scrape.Facility) (items []ItemStatus, open, liftsOpen bool) {
	open, liftsOpen = true, true
	for _, it := range in {
		is := ItemStatus{Item: it, State: scrape.Unknown}
		if f, ok := Match(it, lifts, pistes); ok {
			is.State, is.Matched = f.State, f.Name
		}
		if !is.Open() {
			open = false
			liftsOpen = liftsOpen && it.Kind != "lift"
		}
		items = append(items, is)
	}
	return items, open, liftsOpen
}

// appendClosed adds the items of alts that are not open and not in list yet.
func appendClosed(list []ItemStatus, alts [][]ItemStatus) []ItemStatus {
	for _, alt := range alts {
		for _, is := range alt {
			known := is.Open()
			for _, have := range list {
				known = known || itemKey(have.Item) == itemKey(is.Item)
			}
			if !known {
				list = append(list, is)
			}
		}
	}
	return list
}

// itemKey identifies an item for de-duplication within a variant.
func itemKey(it routes.Item) string { return it.Kind + "|" + it.Number + "|" + it.Name }

// applyOfficial lets the resort's own status for a variant decide whether
// it is open. Only a clear open or closed counts; anything else falls back
// to the lift and piste check.
func applyOfficial(vs *VariantStatus, v routes.Variant, tours map[string]scrape.Facility) {
	if v.Official == "" {
		return
	}
	f, ok := tours[scrape.Normalize(v.Official)]
	if !ok {
		vs.OfficialMissing = true
		return
	}
	if f.State != scrape.Open && f.State != scrape.Closed {
		return
	}
	vs.Official = f.State
	vs.Open = f.State == scrape.Open
}

// Match finds the resort facility for a route item.
func Match(it routes.Item, lifts, pistes map[string]scrape.Facility) (scrape.Facility, bool) {
	idx := lifts
	if it.Kind == "piste" {
		idx = pistes
	}
	if idx == nil {
		return scrape.Facility{}, false
	}
	for _, c := range it.Candidates() {
		if f, ok := idx[scrape.Normalize(c)]; ok {
			return f, true
		}
	}
	// Pistes are often published as "<number> <name>" with slightly different
	// names; fall back to matching on the piste number alone. An exact number
	// wins; otherwise the first "<number> ..." key in sorted order, so the
	// result does not depend on map iteration order.
	if it.Kind == "piste" && it.Number != "" {
		n := scrape.Normalize(it.Number)
		if f, ok := idx[n]; ok {
			return f, true
		}
		best := ""
		for k := range idx {
			if strings.HasPrefix(k, n+" ") && (best == "" || k < best) {
				best = k
			}
		}
		if best != "" {
			return idx[best], true
		}
	}
	return scrape.Facility{}, false
}

// Unmatched lists the route items (deduplicated, in route order) that did not
// match anything in the resort's data, e.g. because a lift was renamed.
func Unmatched(rs RouteStatus) []string {
	var out []string
	seen := map[string]bool{}
	for _, v := range rs.Variants {
		if v.OfficialMissing {
			if name := "official status of " + v.ID; !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
		for _, st := range v.Steps {
			lists := append([][]ItemStatus{}, st.Alts...)
			for _, o := range st.Options {
				lists = append(lists, o.Items)
			}
			for _, items := range lists {
				for _, it := range items {
					if it.Matched != "" {
						continue
					}
					if name := it.Label(); !seen[name] {
						seen[name] = true
						out = append(out, name)
					}
				}
			}
		}
	}
	return out
}
