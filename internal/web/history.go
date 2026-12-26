package web

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/JustinBulters/skiroutecheck/internal/routes"
	"github.com/JustinBulters/skiroutecheck/internal/scrape"
	"github.com/JustinBulters/skiroutecheck/internal/status"
)

// historyDays is how many calendar days, today included, a route shows.
const historyDays = 14

// Base hands the embedded page to nested templates.
func (p *historyPage) Base() *page { return p.page }

// historyPage is the view model of /history. The embedded page serves the
// shared "head" and "foot" templates.
type historyPage struct {
	*page
	Recorded    *dated // set when recording does not cover all shown days
	NoRecording bool
	Sections    []histResort
}

type histResort struct {
	ID, Name string
	Routes   []histRoute
}

type histRoute struct {
	ID, Name  string
	Light     status.Light
	Lamps     []status.Light // one per direction, only for routes with several
	Open      bool           // card is unfolded on load
	Since     *dated         // the line under the name ...
	SubKey    string         // ... or this text when there is no date to show
	Count     int
	CountArgs string
	Rows      []histRow
	More      bool // older entries exist and are not shown
}

// histRow is either a day heading (Day set) or one entry.
type histRow struct {
	Day          *dated
	At, Time     string
	Light, Below status.Light // rail colour above (also a heading's) and below the node
	Changed      bool
	Dirs         []histDir
	Moves        []histMove
	Via          []histItem // optional route the open circuit depends on
}

type histDir struct {
	Label routes.Text
	Open  bool
}

type histMove struct {
	State scrape.State
	Items []histItem
}

type histItem struct {
	Kind, Name, Number, Level string
	HideDisc                  bool // the disc says nothing the text does not
	Optional                  bool
}

// dated is a date, or a sentence (Key) around one. app.js rebuilds it from the
// data-day, data-since and data-a attributes with the same rules: {day} is
// today/yesterday (Rel) or hist.date, a sentence may also use {d}, {month} and
// {time}. Keep both in step.
type dated struct {
	ISO, Rel, Key, Args, Text string
	Cap                       bool
}

func (s *Server) dated(lang, key string, t, now time.Time, clock string, relative, capital bool) *dated {
	t, now = t.In(s.loc), now.In(s.loc)
	d := &dated{ISO: t.Format(time.DateOnly), Key: key, Cap: capital}
	if relative {
		switch d.ISO {
		case now.Format(time.DateOnly):
			d.Rel = "today"
		case now.AddDate(0, 0, -1).Format(time.DateOnly):
			d.Rel = "yesterday"
		}
	}
	month := s.tr.T(lang, "month."+strconv.Itoa(int(t.Month())), nil)
	var day string
	if d.Rel != "" {
		day = s.tr.T(lang, "hist."+d.Rel, nil)
	} else {
		day = s.tr.T(lang, "hist.date", kv("day", s.tr.T(lang, "day."+strconv.Itoa(int(t.Weekday())), nil), "d", t.Day(), "month", month))
	}
	if capital {
		day = capitalize(day)
	}
	d.Text = day
	if key == "" {
		return d
	}
	args := kv("day", day, "d", t.Day(), "month", month)
	if clock != "" {
		args["time"] = clock
		b, _ := json.Marshal(kv("time", clock))
		d.Args = string(b)
	}
	d.Text = s.tr.T(lang, key, args)
	return d
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	if s.hist == nil {
		s.handleNotFound(w, r)
		return
	}
	// Only known route ids reach the cache key, so it cannot be flooded.
	all := r.URL.Query().Get("all")
	if !slices.ContainsFunc(s.cat.Routes, func(rt routes.Route) bool { return rt.ID == all }) {
		all = ""
	}
	lang := s.lang(r)
	s.servePage(w, r, pageKey{lang: lang, tmpl: "history.html", all: all}, func(now time.Time) any {
		return s.buildHistory(lang, all, now)
	})
}

func (s *Server) buildHistory(lang, all string, now time.Time) *historyPage {
	local := now.In(s.loc)
	start := time.Date(local.Year(), local.Month(), local.Day()-(historyDays-1), 0, 0, 0, 0, s.loc)
	p := &historyPage{page: &page{
		tr: s.tr, Lang: lang, Static: s.staticPrefix, Version: s.version,
		HeadScript: headScriptHTML, History: s.history,
	}}
	hist := s.hist.View()
	since := hist.Since
	switch {
	case since.IsZero():
		p.NoRecording = true
	case since.After(start):
		p.Recorded = s.dated(lang, "hist.recorded", since, now, "", false, false)
	}

	// Entries are newest first; those of removed routes are never looked up.
	byRoute := map[string][]status.Entry{}
	for _, e := range hist.Entries {
		byRoute[e.Route] = append(byRoute[e.Route], e)
	}
	open := all
	if open == "" {
		var newest time.Time
		for _, r := range s.cat.Routes { // catalog order decides a tie
			if es := byRoute[r.ID]; len(es) > 0 && !es[0].At.Before(start) && es[0].At.After(newest) {
				open, newest = r.ID, es[0].At
			}
		}
	}

	for _, res := range s.cat.Resorts {
		check := hist.Checks[res.ID]
		sec := histResort{ID: res.ID, Name: res.Name}
		for _, r := range s.cat.Routes {
			if r.Resort != res.ID {
				continue
			}
			entries := byRoute[r.ID]
			recent := 0
			for recent < len(entries) && !entries[recent].At.Before(start) {
				recent++
			}
			v := histRoute{ID: r.ID, Name: r.Name, Open: r.ID == open, Count: recent, CountArgs: p.A("n", recent)}
			s.currentLight(&v, r, check)
			s.sinceLine(&v, lang, hist.Routes[r.ID], now)
			shown := entries[:recent]
			if r.ID == all {
				shown = entries
			}
			v.More = len(shown) < len(entries)
			v.Rows = s.historyRows(lang, r, shown, now)
			sec.Routes = append(sec.Routes, v)
		}
		if len(sec.Routes) > 0 {
			p.Sections = append(p.Sections, sec)
		}
	}
	return p
}

// currentLight evaluates the last compared check at its own time: the history
// page shows the last daytime state, which never goes grey with age.
func (s *Server) currentLight(v *histRoute, r routes.Route, check *scrape.Snapshot) {
	v.Light = status.Grey
	var variants []status.VariantStatus
	if check != nil {
		rs := status.Evaluate(r, check, check.Fetched)
		v.Light, variants = rs.Light, rs.Variants
	}
	if len(r.Variants) < 2 {
		return
	}
	for i := range r.Variants {
		l := status.Grey
		if variants != nil {
			l = status.Red
			if variants[i].Open {
				l = status.Green
			}
		}
		v.Lamps = append(v.Lamps, l)
	}
}

// sinceLine fills the line under the route name.
func (s *Server) sinceLine(v *histRoute, lang string, st status.RouteState, now time.Time) {
	var word string
	switch v.Light {
	case status.Green:
		word = "open"
	case status.Red:
		word = "closed"
	default:
		v.SubKey = "hist.nodata"
		return
	}
	from := st.From.In(s.loc)
	switch {
	case st.Light != v.Light: // a release changed the route after the last check
		v.SubKey = "hist.now." + word
	case st.Exact:
		clock := from.Format("15:04")
		v.Since = s.dated(lang, "hist.since."+word, from, now, clock, true, false)
		if v.Since.Rel != "" { // English words it differently for today and yesterday
			v.Since = s.dated(lang, "hist.since."+word+".near", from, now, clock, true, false)
		}
	default:
		v.Since = s.dated(lang, "hist.atleast."+word, from, now, "", false, false)
	}
}

func (s *Server) historyRows(lang string, r routes.Route, entries []status.Entry, now time.Time) []histRow {
	var rows []histRow
	day := ""
	for _, e := range entries {
		at := e.At.In(s.loc)
		if iso := at.Format(time.DateOnly); iso != day {
			day = iso
			rows = append(rows, histRow{Day: s.dated(lang, "", at, now, "", true, true), Light: e.Light})
		}
		row := histRow{
			At: at.Format(time.RFC3339), Time: at.Format("15:04"),
			Light: e.Light, Below: e.Light, Changed: e.Changed,
		}
		if e.Changed {
			row.Below = status.Green
			if e.Light == status.Green {
				row.Below = status.Red
			}
		}
		for _, c := range e.Variants {
			if i := slices.IndexFunc(r.Variants, func(v routes.Variant) bool { return v.ID == c.ID }); i >= 0 {
				row.Dirs = append(row.Dirs, histDir{Label: shortLabel(r.Variants[i].Label), Open: c.Open})
			}
		}
		row.Moves = moves(e.Items)
		for _, it := range e.Via {
			it.Optional = false // the line already says so
			row.Via = append(row.Via, histItemOf(it))
		}
		rows = append(rows, row)
	}
	return rows
}

// shortLabel drops the "from ... to ..." part of a direction label.
func shortLabel(t routes.Text) routes.Text {
	out := routes.Text{}
	for lang, s := range t {
		out[lang], _, _ = strings.Cut(s, ":")
	}
	return out
}

// moves groups the changed lifts and pistes by their new state.
func moves(items []status.ItemChange) []histMove {
	var out []histMove
	for _, state := range []scrape.State{scrape.Closed, scrape.Limited, scrape.Open} {
		m := histMove{State: state}
		for _, it := range items {
			if it.State != state {
				continue
			}
			m.Items = append(m.Items, histItemOf(it))
		}
		if len(m.Items) > 0 {
			out = append(out, m)
		}
	}
	return out
}

func histItemOf(it status.ItemChange) histItem {
	v := histItem{Kind: it.Kind, Name: it.Name, Number: it.Number, Level: it.Level, Optional: it.Optional}
	if v.Level == "route" {
		v.Level = "route-s"
	}
	if it.Kind == "piste" {
		v.HideDisc = it.Name == "" || it.Number == ""
		if it.Name == "" {
			v.Name = "Piste " + it.Number // same word in nl, en and de
		}
	}
	return v
}
