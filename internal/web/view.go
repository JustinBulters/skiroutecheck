package web

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/JustinBulters/skiroutecheck/internal/routes"
	"github.com/JustinBulters/skiroutecheck/internal/scrape"
	"github.com/JustinBulters/skiroutecheck/internal/status"
)

// page is the view model of the status page.
type page struct {
	tr *translator

	Lang       string
	Static     string // URL prefix of static assets, ends with "/"
	Version    string
	HeadScript any // template.HTML of our own constant inline script
	Date       time.Time
	DateText   string
	OffSeason  bool
	AfterHours bool
	Summary    summary
	Resorts    []resortView
	Fetched    []fetchRow
	Next       string
	History    []release
	ErrorKey   string // set on error pages
}

type summary struct {
	Key      string
	N, Total int
}

type resortView struct {
	ID, Name, ShortName, StatusURL string
	Stale                          bool
	StaleHours                     int
	Fetched                        string // HH:MM local, "" when never
	Routes                         []routeView
}

type fetchRow struct {
	Name, Time string
	Old        bool
}

type routeView struct {
	ID, Name                     string
	Light                        status.Light
	Sub                          sub
	LengthKm                     string
	VerticalM                    int
	Duration                     routes.Text
	Level                        string
	OfficialURL, MapURL, GeoJSON string
	StatusURL                    string
	Note                         routes.Text
	Variants                     []variantView
	Multi                        bool
	LiftsOnly                    bool
	ResortName                   string
	Stale                        bool
	StaleNote                    sub
}

type variantView struct {
	Label routes.Text
	Light status.Light
	Note  sub // how to read the diagram: an optional route is needed, or the resort's own status decided
	Items []lineItem
}

type lineItem struct {
	Kind, Name, Code, Number, Level string
	State                           string // open, closed, limited, unknown
	Lamp                            string // go, stop, or "" (grey) when data is stale
	Alts                            []string

	// Optional routes (Kind "option"): shown under the step they can replace.
	Parts []lineItem  // the lifts and pistes of the option, or of a suggested extra run
	Hint  routes.Text // e.g. "ride the gondola down"
	Take  bool        // the circuit is only open because of this option
	Extra bool        // a run the resort suggests on top of the circuit, not a replacement
}

// sub is a translatable sentence: key + args, plus an optional bold name.
type sub struct {
	Key   string
	Name  string // shown bold in front of the sentence, untranslated
	Args  map[string]any
	State string
	More  int // other problems besides Name
}

type release struct {
	Version string      `json:"version"`
	Date    string      `json:"date"`
	Text    routes.Text `json:"text"`
}

// pair passes the page plus a sub-value into a nested template.
type pairT struct {
	P *page
	R any
}

func pair(p *page, r any) pairT { return pairT{P: p, R: r} }

// T translates for templates: {{$.T "key" "n" 1}}.
func (p *page) T(key string, pairs ...any) string { return p.tr.T(p.Lang, key, kv(pairs...)) }

// A returns the JSON args for data-a attributes.
func (p *page) A(pairs ...any) string {
	b, _ := json.Marshal(kv(pairs...))
	return string(b)
}

// ST translates a sub.
func (p *page) ST(s sub) string { return p.tr.T(p.Lang, s.Key, s.Args) }

// SA returns a sub's JSON args.
func (p *page) SA(s sub) string {
	b, _ := json.Marshal(s.Args)
	return string(b)
}

// TX renders a routes.Text in the page language.
func (p *page) TX(t routes.Text) string { return t.Get(p.Lang) }

// TXJ returns a routes.Text as JSON for client-side switching.
func (p *page) TXJ(t routes.Text) string {
	b, _ := json.Marshal(t)
	return string(b)
}

// N formats an integer for the page language.
func (p *page) N(n int) string { return formatInt(p.Lang, n) }

func (s *Server) buildPage(lang string, now time.Time) *page {
	local := now.In(s.loc)
	p := &page{
		tr:         s.tr,
		Lang:       lang,
		Static:     s.staticPrefix,
		Version:    s.version,
		HeadScript: headScriptHTML,
		Date:       local,
		OffSeason:  !s.season.In(local),
		AfterHours: local.Hour() < 8 || local.Hour() >= 17,
		History:    s.history,
	}
	p.DateText = s.tr.T(lang, "date", kv(
		"Day", capitalize(s.tr.T(lang, "day."+strconv.Itoa(int(local.Weekday())), nil)),
		"d", local.Day(),
		"month", s.tr.T(lang, "month."+strconv.Itoa(int(local.Month())), nil),
	))
	if next := s.store.Next(); !next.IsZero() {
		p.Next = next.In(s.loc).Format("15:04")
	}

	open, total, grey := 0, 0, 0
	for _, res := range s.cat.Resorts {
		snap := s.store.Snapshot(res.ID)
		rv := resortView{ID: res.ID, Name: res.Name, ShortName: res.ShortName, StatusURL: res.StatusURL}
		row := fetchRow{Name: res.ShortName}
		if snap != nil {
			rv.Fetched = snap.Fetched.In(s.loc).Format("15:04")
			age := now.Sub(snap.Fetched)
			rv.Stale = age > status.StaleAfter
			rv.StaleHours = int(age.Hours())
			row.Time = rv.Fetched
			row.Old = rv.Stale
		} else {
			rv.Stale = true
			row.Old = true
		}
		p.Fetched = append(p.Fetched, row)

		for _, r := range s.cat.Routes {
			if r.Resort != res.ID {
				continue
			}
			rs := status.Evaluate(r, snap, now)
			total++
			switch rs.Light {
			case status.Green:
				open++
			case status.Grey:
				grey++
			}
			rv.Routes = append(rv.Routes, s.routeView(rs, res, rv, p))
		}
		if len(rv.Routes) > 0 {
			p.Resorts = append(p.Resorts, rv)
		}
	}
	switch {
	case total > 0 && grey == total:
		p.Summary = summary{Key: "summary.nodata", Total: total}
	default:
		p.Summary = summary{Key: "summary", N: open, Total: total}
	}
	return p
}

func (s *Server) routeView(rs status.RouteStatus, res routes.Resort, rv resortView, p *page) routeView {
	r := rs.Route
	v := routeView{
		ID: r.ID, Name: r.Name, Light: rs.Light,
		LengthKm:    strconv.FormatFloat(r.LengthKm, 'f', -1, 64),
		VerticalM:   r.VerticalM,
		Duration:    r.Duration,
		Level:       r.Level,
		OfficialURL: r.OfficialURL,
		MapURL:      r.MapURL,
		StatusURL:   res.StatusURL,
		Note:        r.Note,
		Multi:       len(r.Variants) > 1,
		LiftsOnly:   true,
		ResortName:  res.ShortName,
		Stale:       rv.Stale,
	}
	if r.GeoJSON != "" && s.hasStatic("geo/"+r.GeoJSON) {
		v.GeoJSON = r.GeoJSON
	}

	openVariants := 0
	for _, vs := range rs.Variants {
		vv := variantView{Label: vs.Label, Light: status.Red}
		if vs.Open {
			vv.Light = status.Green
			openVariants++
		}
		if rs.Light == status.Grey {
			vv.Light = status.Grey
		} else if vs.Open && vs.ItemsOpen && len(vs.Replaced) > 0 {
			vv.Note = sub{Key: "variant.option"}
		} else if vs.Official != "" && vs.Open != vs.ItemsOpen {
			key := "variant.official.closed"
			if vs.Open {
				key = "variant.official.open"
			}
			vv.Note = sub{Key: key, Args: kv("resort", res.ShortName)}
		}
		for _, st := range vs.Steps {
			if st.Extra {
				li := optionItem(st.Alts[0], nil, st.Open, false)
				li.Extra = true
				vv.Items = append(vv.Items, li)
				continue
			}
			if len(st.Alts) > 1 {
				li := lineItem{Kind: "lift", State: "closed"}
				if st.Open {
					li.State = "open"
				}
				for _, alt := range st.Alts {
					parts := make([]string, 0, len(alt))
					for _, it := range alt {
						parts = append(parts, it.Label())
					}
					li.Alts = append(li.Alts, strings.Join(parts, " + "))
					if alt[0].Kind == "piste" {
						li.Kind = "piste"
					}
				}
				vv.Items = append(vv.Items, li)
			} else {
				for _, it := range st.Alts[0] {
					if it.Kind == "piste" {
						v.LiftsOnly = false
					}
					vv.Items = append(vv.Items, facilityItem(it))
				}
			}
			for _, o := range st.Options {
				vv.Items = append(vv.Items, optionItem(o.Items, o.Note, o.Open, o.Used && vs.Open))
			}
		}
		for i := range vv.Items {
			switch {
			case rs.Light == status.Grey:
				vv.Items[i].Lamp = ""
			case vv.Items[i].State == "open":
				vv.Items[i].Lamp = "go"
			default:
				vv.Items[i].Lamp = "stop"
			}
		}
		v.Variants = append(v.Variants, vv)
	}

	// The one-line summary under the route name.
	switch {
	case rs.Light == status.Grey:
		v.Sub = sub{Key: "sub.nodata"}
		key := "stale.note"
		if rv.Fetched == "" {
			key = "stale.never"
		}
		if p.Next == "" {
			key += ".nonext"
		}
		v.StaleNote = sub{Key: key, Args: kv("resort", res.ShortName, "time", rv.Fetched, "next", p.Next)}
	case len(rs.Variants) > 1:
		v.Sub = sub{Key: "sub.variants", Args: kv("n", openVariants)}
		for _, vs := range rs.Variants {
			if vs.Open && len(vs.Replaced) > 0 {
				v.Sub.Key = "sub.variants.option"
			}
		}
	case rs.Light == status.Green:
		vs := rs.Variants[0]
		switch {
		case len(vs.Replaced) > 0:
			v.Sub = sub{Key: "sub.option", Name: problemName(vs.Replaced[0]), More: len(vs.Replaced) + len(vs.Skipped) - 1}
		case len(vs.Skipped) > 0:
			v.Sub = sub{Key: "sub.skipped", Name: problemName(vs.Skipped[0]), More: len(vs.Skipped) - 1}
		case vs.Pistes == 0:
			v.Sub = sub{Key: "sub.allopen.lifts", Args: kv("lifts", vs.Lifts)}
		default:
			v.Sub = sub{Key: "sub.allopen", Args: kv("lifts", vs.Lifts, "pistes", vs.Pistes)}
		}
	default:
		probs := rs.Variants[0].Problems
		if len(probs) == 0 {
			v.Sub = sub{Key: "sub.nodata"}
			break
		}
		first := probs[0]
		key := "sub.closed"
		switch first.State {
		case scrape.Limited:
			key = "sub.limited"
		case scrape.Unknown:
			key = "sub.unknown"
		}
		v.Sub = sub{Key: key, Name: problemName(first), State: string(first.State), More: len(probs) - 1}
	}
	return v
}

func capitalize(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}

// facilityItem is one lift or piste as a row of the diagram.
func facilityItem(it status.ItemStatus) lineItem {
	lvl := it.Level
	if lvl == "route" {
		lvl = "route-s"
	}
	return lineItem{
		Kind: it.Kind, Name: it.Name, Code: it.Code, Number: it.Number,
		Level: lvl, State: string(it.State),
	}
}

// optionItem is an optional route as one row of the diagram.
func optionItem(items []status.ItemStatus, hint routes.Text, open, take bool) lineItem {
	li := lineItem{Kind: "option", State: "closed", Hint: hint, Take: take}
	if open {
		li.State = "open"
	}
	for _, it := range items {
		li.Parts = append(li.Parts, facilityItem(it))
	}
	return li
}

// problemName is a closed item as named in the line under the route name.
func problemName(it status.ItemStatus) string {
	if it.Kind == "piste" && it.Name == "" {
		return "Piste " + it.Number // same word in nl, en and de
	}
	return it.Label()
}
