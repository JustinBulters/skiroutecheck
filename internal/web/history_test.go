package web

import (
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JustinBulters/skiroutecheck/internal/routes"
	"github.com/JustinBulters/skiroutecheck/internal/scrape"
	"github.com/JustinBulters/skiroutecheck/internal/status"
)

var vienna, _ = time.LoadLocation("Europe/Vienna")

// dec is a time in December 2026; the tests' "now" is Saturday the 26th.
func dec(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, vienna) }

func loadCat(t *testing.T) *routes.Catalog {
	t.Helper()
	cat, err := routes.Load()
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

func findRoute(t *testing.T, cat *routes.Catalog, id string) routes.Route {
	t.Helper()
	for _, r := range cat.Routes {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("no route %q", id)
	return routes.Route{}
}

// item returns the first item of a variant that want accepts and that every
// pass of the variant needs (no alternative).
func item(t *testing.T, r routes.Route, variant int, want func(routes.Item) bool) routes.Item {
	t.Helper()
	for _, st := range r.Variants[variant].Steps {
		if len(st.Any) == 1 {
			for _, it := range st.Any[0] {
				if want(it) {
					return it
				}
			}
		}
	}
	t.Fatalf("route %q has no such item", r.ID)
	return routes.Item{}
}

func uses(r routes.Route, variant int, name string) bool {
	for _, st := range r.Variants[variant].Steps {
		for _, alt := range st.Any {
			if slices.ContainsFunc(alt, func(it routes.Item) bool { return it.Name == name }) {
				return true
			}
		}
	}
	return false
}

// onlyNorth is a lift that only the north half of the Run of Fame needs.
func onlyNorth(t *testing.T, cat *routes.Catalog) routes.Item {
	t.Helper()
	rof, ring := findRoute(t, cat, "run-of-fame"), findRoute(t, cat, "weisse-ring")
	return item(t, rof, 0, func(it routes.Item) bool {
		return it.Kind == "lift" && !uses(rof, 1, it.Name) && !uses(ring, 0, it.Name)
	})
}

// shared is a lift that both Arlberg circuits need.
func shared(t *testing.T, cat *routes.Catalog) routes.Item {
	t.Helper()
	rof := findRoute(t, cat, "run-of-fame")
	return item(t, findRoute(t, cat, "weisse-ring"), 0, func(it routes.Item) bool {
		return it.Kind == "lift" && (uses(rof, 0, it.Name) || uses(rof, 1, it.Name))
	})
}

type change struct {
	it    routes.Item
	state scrape.State
}

func closed(it routes.Item) change { return change{it, scrape.Closed} }

// check is a resort's snapshot at at: everything its routes need is open,
// apart from the changes.
func check(cat *routes.Catalog, resort string, at time.Time, changes ...change) scrape.Snapshot {
	sn := scrape.Snapshot{Resort: resort, Fetched: at}
	add := func(it routes.Item) {
		f := scrape.Facility{Kind: scrape.Kind(it.Kind), Name: it.Name, State: scrape.Open}
		if f.Name == "" {
			f.Name = it.Number
		}
		for _, c := range changes {
			if c.it.Kind == it.Kind && c.it.Name == it.Name && c.it.Number == it.Number {
				f.State = c.state
			}
		}
		sn.Facilities = append(sn.Facilities, f)
	}
	for _, r := range cat.Routes {
		if r.Resort != resort {
			continue
		}
		for _, v := range r.Variants {
			for _, st := range v.Steps {
				for _, alt := range st.Any {
					for _, it := range alt {
						add(it)
					}
				}
			}
		}
	}
	return sn
}

func newHist(cat *routes.Catalog, snaps ...scrape.Snapshot) *status.History {
	h := status.NewHistory("", cat, status.DefaultSeason, vienna)
	for _, s := range snaps {
		h.Record(s)
	}
	return h
}

func histServer(t *testing.T, cat *routes.Catalog, h *status.History) *Server {
	t.Helper()
	s, err := New(Config{Catalog: cat, Store: status.NewStore(""), History: h, Version: "1.2.3", Loc: vienna,
		Season: status.DefaultSeason, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now: func() time.Time { return dec(26, 12) }})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func historyBody(t *testing.T, s *Server, path, lang string) string {
	t.Helper()
	rr := get(t, s.Handler(), path, map[string]string{"Accept-Language": lang})
	if rr.Code != 200 {
		t.Fatalf("%s: status %d", path, rr.Code)
	}
	return rr.Body.String()
}

// card cuts one route's <details> out of the page.
func card(t *testing.T, body, id string) string {
	t.Helper()
	_, rest, ok := strings.Cut(body, `<details class="route" id="`+id+`"`)
	rest, _, ok2 := strings.Cut(rest, "</details>")
	if !ok || !ok2 {
		t.Fatalf("no card %q", id)
	}
	return rest
}

func isOpen(card string) bool { return strings.HasPrefix(card, " open>") }

var (
	scripts = regexp.MustCompile(`(?s)<script.*?</script>`)
	tags    = regexp.MustCompile(`<[^>]*>`)
	labels  = regexp.MustCompile(`aria-label="([^"]*)"`)
)

// visible is what a visitor reads or hears: text and aria labels.
func visible(body string) string {
	body = scripts.ReplaceAllString(body, "")
	out := tags.ReplaceAllString(body, " ")
	for _, m := range labels.FindAllStringSubmatch(body, -1) {
		out += " " + m[1]
	}
	return out
}

func wants(t *testing.T, s string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(s, w) {
			t.Errorf("lacks %q in:\n%s", w, s)
		}
	}
}

func lacks(t *testing.T, s string, not ...string) {
	t.Helper()
	for _, w := range not {
		if strings.Contains(s, w) {
			t.Errorf("must not contain %q:\n%s", w, s)
		}
	}
}

func TestHistoryPage(t *testing.T) {
	cat := loadCat(t)
	lift := shared(t, cat)
	s := histServer(t, cat, newHist(cat,
		check(cat, "arlberg", dec(22, 10)),
		check(cat, "arlberg", dec(23, 10), closed(lift)),
		check(cat, "arlberg", dec(26, 10)),
	))
	h := s.Handler()
	for lang, title := range map[string]string{"nl": "Wat ging er open en dicht?", "en": "What opened and closed?", "de": "Was ging auf, was ging zu?"} {
		rr := get(t, h, "/history", map[string]string{"Accept-Language": lang})
		body := rr.Body.String()
		if rr.Code != 200 {
			t.Fatalf("%s: status %d", lang, rr.Code)
		}
		wants(t, body, `<html lang="`+lang+`"`, title, "Der Weisse Ring", "3 Vallées Challenge")
		lacks(t, visible(body), "{", "}", "hist.", "legend.", "state.")
		for _, k := range []string{"Content-Security-Policy", "X-Robots-Tag"} {
			if rr.Header().Get(k) == "" {
				t.Errorf("missing header %s", k)
			}
		}
		if got := rr.Header().Get("Vary"); got != "Accept-Language, Accept-Encoding" {
			t.Errorf("Vary %q", got)
		}
		lacks(t, body, "style=", "Set-Cookie")

		main := get(t, h, "/", map[string]string{"Accept-Language": lang}).Body.String()
		lacks(t, main, "/history", "hist.", title)
	}
	if rr := get(t, h, "/history", map[string]string{"User-Agent": "GPTBot/1.2"}); rr.Code != 403 {
		t.Errorf("bot: %d", rr.Code)
	}
	if a, b := historyBody(t, s, "/history", "en"), historyBody(t, s, "/history/", "en"); a != b {
		t.Error("/history/ differs from /history")
	}

	rr := get(t, h, "/history", map[string]string{"Accept-Encoding": "gzip"})
	if rr.Header().Get("Content-Encoding") != "gzip" {
		t.Error("not gzipped")
	}
	if rr2 := get(t, h, "/history", map[string]string{"If-None-Match": rr.Header().Get("ETag")}); rr2.Code != http.StatusNotModified {
		t.Errorf("etag revalidation: %d", rr2.Code)
	}
}

func TestHistoryDisabled(t *testing.T) {
	h := newTestServer(t).Handler()
	for _, p := range []string{"/history", "/history/", "/history?all=weisse-ring"} {
		if rr := get(t, h, p, nil); rr.Code != 404 {
			t.Errorf("%s: %d", p, rr.Code)
		}
	}
}

func TestHistoryWindow(t *testing.T) {
	cat := loadCat(t)
	lift := shared(t, cat)
	// Day 12 is just outside the 14 days, day 13 is the first one inside.
	s := histServer(t, cat, newHist(cat,
		check(cat, "arlberg", dec(7, 10)),
		check(cat, "arlberg", dec(12, 10), closed(lift)),
		check(cat, "arlberg", dec(13, 10)),
	))
	plain := historyBody(t, s, "/history", "nl")
	for _, id := range []string{"weisse-ring", "run-of-fame"} {
		c := card(t, plain, id)
		wants(t, c, "Zondag 13 december", "<strong>1</strong>", ">wijziging<",
			`href="/history?all=`+id+`#`+id+`"`, "Hele seizoen tonen")
		lacks(t, c, "Zaterdag 12 december")
	}

	all := historyBody(t, s, "/history?all=run-of-fame", "nl")
	c := card(t, all, "run-of-fame")
	wants(t, c, "Zondag 13 december", "Zaterdag 12 december", "<strong>1</strong>") // the figure stays at 14 days
	lacks(t, c, "Hele seizoen tonen")
	if !isOpen(c) || isOpen(card(t, all, "weisse-ring")) {
		t.Error("?all should unfold only its own card")
	}
	lacks(t, card(t, all, "weisse-ring"), "Zaterdag 12 december")

	s = histServer(t, cat, s.hist) // empty cache
	plain = historyBody(t, s, "/history", "nl")
	for _, p := range []string{"/history?all=nope", "/history?all=", "/history?all=%3Cscript%3E"} {
		if historyBody(t, s, p, "nl") != plain {
			t.Errorf("%s differs from /history", p)
		}
	}
	if len(s.pc) != 1 || s.renders.Load() != 1 {
		t.Errorf("unknown ids grew the cache: %d entries, %d renders", len(s.pc), s.renders.Load())
	}

	// Nothing in the 14 days, but older entries: say so and offer the season.
	s = histServer(t, cat, newHist(cat,
		check(cat, "arlberg", dec(1, 10)),
		check(cat, "arlberg", dec(2, 10), closed(lift)),
	))
	c = card(t, historyBody(t, s, "/history", "en"), "weisse-ring")
	wants(t, c, "No changes in the last 14 days.", "Show the whole season", "<strong>0</strong>", ">changes<",
		"Closed since 10:00 on Wednesday 2 December")
	lacks(t, c, `class="log"`)
	if isOpen(c) {
		t.Error("no recent entry, so no card should be unfolded")
	}
}

func TestHistorySinceLine(t *testing.T) {
	cat := loadCat(t)
	lift := shared(t, cat)
	flip := func(day int) *Server {
		return histServer(t, cat, newHist(cat,
			check(cat, "arlberg", dec(20, 10)),
			check(cat, "arlberg", dec(21, 10), closed(lift)),
			check(cat, "arlberg", dec(day, 11)),
		))
	}
	cases := []struct {
		day  int
		want map[string]string
	}{
		{26, map[string]string{"nl": "Open sinds vandaag, 11:00", "en": "Open since 11:00 today", "de": "Offen seit heute, 11:00"}},
		{25, map[string]string{"nl": "Open sinds gisteren, 11:00", "en": "Open since 11:00 yesterday", "de": "Offen seit gestern, 11:00"}},
		{22, map[string]string{"nl": "Open sinds dinsdag 22 december, 11:00", "en": "Open since 11:00 on Tuesday 22 December", "de": "Offen seit Dienstag, 22. Dezember, 11:00"}},
	}
	for _, tc := range cases {
		s := flip(tc.day)
		for lang, want := range tc.want {
			wants(t, card(t, historyBody(t, s, "/history", lang), "weisse-ring"), ">"+want+"<")
		}
	}
	// The data app.js needs to rebuild the line, and the day headings.
	c := card(t, historyBody(t, flip(26), "/history", "nl"), "weisse-ring")
	wants(t, c, `data-day="2026-12-26" data-day-rel="today" data-since="hist.since.open.near" data-a="{&#34;time&#34;:&#34;11:00&#34;}"`,
		`data-day="2026-12-26" data-day-rel="today" data-day-cap>Vandaag<`, ">Maandag 21 december<")

	// Never flipped: since the start of recording, and that is said on top too.
	s := histServer(t, cat, newHist(cat, check(cat, "arlberg", dec(20, 10))))
	for lang, want := range map[string][2]string{
		"nl": {"Open sinds minstens 20 december", "Bijgehouden sinds zondag 20 december."},
		"en": {"Open since at least 20 December", "Recorded since Sunday 20 December."},
		"de": {"Offen seit mindestens 20. Dezember", "Erfasst seit Sonntag, 20. Dezember."},
	} {
		body := historyBody(t, s, "/history", lang)
		wants(t, body, ">"+want[1]+"<")
		wants(t, card(t, body, "weisse-ring"), ">"+want[0]+"<", `class="lamp go"`)
	}
	// Each resort counts from its own first check, not from the oldest one.
	s = histServer(t, cat, newHist(cat, check(cat, "arlberg", dec(18, 10)), check(cat, "saalbach", dec(20, 10))))
	body := historyBody(t, s, "/history", "en")
	wants(t, card(t, body, "weisse-ring"), "Open since at least 18 December")
	wants(t, card(t, body, "the-challenge"), "Open since at least 20 December")
	// A light that changed without a visible opening gives no exact time.
	s = histServer(t, cat, newHist(cat,
		check(cat, "arlberg", dec(8, 10), closed(lift)), check(cat, "arlberg", dec(20, 10))))
	wants(t, card(t, historyBody(t, s, "/history", "en"), "weisse-ring"), "Open since at least 20 December", "<strong>0</strong>")
	// Recording older than the shown days needs no such sentence.
	s = histServer(t, cat, newHist(cat, check(cat, "arlberg", dec(6, 10))))
	lacks(t, historyBody(t, s, "/history", "en"), "Recorded since", "hist.recorded")
}

// A release can change what a route needs; the last flip then no longer
// explains the current light, so no date is given. Removed routes vanish.
func TestHistoryDefinitionChanged(t *testing.T) {
	old := loadCat(t)
	lift := shared(t, old)
	h := newHist(old,
		check(old, "arlberg", dec(22, 10)),
		check(old, "arlberg", dec(23, 10), closed(lift)),
	)
	cat := loadCat(t)
	for i, r := range cat.Routes {
		if r.ID == "weisse-ring" {
			cat.Routes[i].Variants[0].Steps = slices.DeleteFunc(r.Variants[0].Steps, func(st routes.Step) bool {
				return st.Any[0][0].Name == lift.Name
			})
		}
	}
	cat.Routes = slices.DeleteFunc(cat.Routes, func(r routes.Route) bool { return r.ID == "run-of-fame" })
	body := historyBody(t, histServer(t, cat, h), "/history", "nl")
	c := card(t, body, "weisse-ring")
	wants(t, c, `class="lamp go"`, `<span data-t="hist.now.open">Open</span>`, "Ronde dicht")
	lacks(t, c, "Open sinds", "Dicht sinds")
	lacks(t, body, `id="run-of-fame"`)
	if !isOpen(c) {
		t.Error("newest entry of a known route should be unfolded")
	}
}

func TestHistoryTimeline(t *testing.T) {
	cat := loadCat(t)
	north, lift := onlyNorth(t, cat), shared(t, cat)
	s := histServer(t, cat, newHist(cat,
		check(cat, "arlberg", dec(22, 10)),
		check(cat, "arlberg", dec(23, 10), closed(lift)),
		check(cat, "arlberg", dec(24, 10), closed(lift), closed(north)), // lift only for Run of Fame
	))
	body := historyBody(t, s, "/history", "nl")
	rof, ring := card(t, body, "run-of-fame"), card(t, body, "weisse-ring")
	if !isOpen(rof) || isOpen(ring) {
		t.Error("the route with the newest entry should be unfolded")
	}
	wants(t, rof, `<span class="lamp pair" role="img"`, `<i class="stop"></i><i class="stop"></i>`, "Dicht sinds woensdag 23 december, 10:00")

	rows := strings.Split(rof, `<li class="at">`)
	if len(rows) != 3 {
		t.Fatalf("want 2 entries, got %d", len(rows)-1)
	}
	// Newest first: an entry that only changed a lift keeps the rail colour.
	wants(t, rows[0], `<span class="rail stop"`, "Donderdag 24 december")
	wants(t, rows[1], `<i></i>`, `class="rail up stop"`, `class="rail down stop"`, north.Name)
	lacks(t, rows[1], `class="turn"`)
	// The flip: red above, green below.
	wants(t, rows[2], `<span class="lamp stop"></span>`, "Ronde dicht", `class="rail up stop"`, `class="rail down go"`)

	// Direction lines, labels without "from ... to": the shared lift closes the
	// south half first, the other lift the north half a day later.
	wants(t, rows[2], `>Zuidroute (oranje)</span> <span data-t="state.closed">dicht</span>`)
	wants(t, rows[1], `>Noordroute (paars)</span> <span data-t="state.closed">dicht</span>`)
	lacks(t, rof, "St. Anton")

	// Same time: catalog order decides which card is unfolded.
	body = historyBody(t, histServer(t, cat, newHist(cat,
		check(cat, "arlberg", dec(22, 10)),
		check(cat, "arlberg", dec(23, 10), closed(lift)),
	)), "/history", "nl")
	if !isOpen(card(t, body, "weisse-ring")) || isOpen(card(t, body, "run-of-fame")) {
		t.Error("on a tie the first route in the catalog is unfolded")
	}
}

func TestHistoryItems(t *testing.T) {
	cat := loadCat(t)
	rof := findRoute(t, cat, "run-of-fame")
	lift := shared(t, cat)
	other := onlyNorth(t, cat)
	piste := item(t, rof, 0, func(it routes.Item) bool { return it.Level == "route" && it.Name != "" && it.Number != "" })
	numberOnly := item(t, findRoute(t, cat, "the-challenge"), 0, func(it routes.Item) bool {
		return it.Kind == "piste" && it.Name == "" && it.Number != ""
	})
	nameOnly := item(t, findRoute(t, cat, "les-3-vallees"), 0, func(it routes.Item) bool {
		return it.Kind == "piste" && it.Number == "" && !strings.ContainsAny(it.Name, "'+&")
	})
	var snaps []scrape.Snapshot
	for _, c := range []struct {
		resort string
		it     routes.Item
	}{{"saalbach", numberOnly}, {"les3vallees", nameOnly}} {
		snaps = append(snaps, check(cat, c.resort, dec(22, 10)), check(cat, c.resort, dec(23, 10), closed(c.it)))
	}
	snaps = append(snaps,
		check(cat, "arlberg", dec(22, 10), closed(other)),
		check(cat, "arlberg", dec(23, 10), closed(lift), change{piste, scrape.Limited}),
	)
	body := historyBody(t, histServer(t, cat, newHist(cat, snaps...)), "/history", "en")

	c := card(t, body, "run-of-fame")
	order := []string{
		`data-t="hist.moved.closed">Closed<`, `<li class="lift">` + lift.Name + `</li>`,
		`data-t="hist.moved.limited">Limited<`,
		`<li class="route-s"><span class="disc"><span>` + piste.Number + `</span></span>` + piste.Name + `</li>`,
		`data-t="hist.moved.open">Open<`, `<li class="lift">` + other.Name + `</li>`,
	}
	wants(t, c, order...)
	if !slices.IsSortedFunc(order, func(a, b string) int { return strings.Index(c, a) - strings.Index(c, b) }) {
		t.Errorf("items not grouped closed, limited, open:\n%s", c)
	}
	wants(t, card(t, body, "the-challenge"),
		`<span class="disc" aria-hidden="true">`+numberOnly.Number+`</span>Piste `+numberOnly.Number+`</li>`)
	wants(t, card(t, body, "les-3-vallees"), `<span class="disc" aria-hidden="true"></span>`+nameOnly.Name+`</li>`)
}

func TestHistoryEmpty(t *testing.T) {
	cat := loadCat(t)
	s := histServer(t, cat, newHist(cat))
	for lang, want := range map[string][3]string{
		"nl": {"Er is nog niets gemeten.", "Nog geen gegevens", "Geen wijzigingen in de laatste 14 dagen."},
		"en": {"Nothing has been recorded yet.", "No data yet", "No changes in the last 14 days."},
		"de": {"Es wurde noch nichts erfasst.", "Noch keine Daten", "Keine Änderungen in den letzten 14 Tagen."},
	} {
		body := historyBody(t, s, "/history", lang)
		wants(t, body, want[0])
		lacks(t, visible(body), "{", "hist.")
		lacks(t, body, `<details class="route" id="weisse-ring" open`, "?all=", `class="log"`)
		wants(t, card(t, body, "weisse-ring"), `class="lamp stale"`, want[1], want[2])
		wants(t, card(t, body, "run-of-fame"), `<i class="stale"></i><i class="stale"></i>`)
	}
}
