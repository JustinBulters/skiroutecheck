// Package routes holds the static definitions of the monitored ski circuits.
//
// A route has one or more variants (e.g. the two directions of the
// Königstour). A variant is an ordered list of steps; a step is satisfied
// when ANY of its alternatives is open (Weisse Ring: Seekopfbahn or
// Zürserseebahn). A step can also have options: optional routes that are not
// on the official line but replace it when it is closed. An item is one lift
// or one piste.
package routes

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
)

//go:embed data/*.json
var dataFS embed.FS

// Text is a small translated string: {"nl": "...", "en": "...", "de": "..."}.
type Text map[string]string

// Get returns the text for lang, falling back to English.
func (t Text) Get(lang string) string {
	if s, ok := t[lang]; ok && s != "" {
		return s
	}
	return t["en"]
}

// Item is one lift or piste a route needs.
type Item struct {
	Kind   string   `json:"kind"`             // "lift" or "piste"
	Name   string   `json:"name"`             // display name
	Code   string   `json:"code,omitempty"`   // lift code, e.g. "A1" (Saalbach)
	Number string   `json:"number,omitempty"` // piste number, e.g. "181"
	Level  string   `json:"level,omitempty"`  // piste: blue, red, black, route
	Match  []string `json:"match,omitempty"`  // extra names to match against resort data
}

// Step is satisfied when any one of its alternatives is fully open, or else
// when one of its options is.
type Step struct {
	Any [][]Item `json:"any"`
	// Options are optional routes with the same start and end as the step.
	// The page always shows them, and says so when the circuit needs one.
	Options []Option `json:"options,omitempty"`
	// Extra marks a run the resort only suggests on top of the circuit. It is
	// shown as optional and never decides the light.
	Extra bool `json:"extra,omitempty"`
}

// Option is one optional route: all its items must be open.
type Option struct {
	Items []Item `json:"items"`
	Note  Text   `json:"note,omitempty"` // e.g. "ride the gondola down"
}

// Variant is one way of skiing the route (direction or version).
type Variant struct {
	ID    string `json:"id"`
	Label Text   `json:"label,omitempty"`
	// Official is the name under which the resort publishes its own status
	// for this variant (Hochkönig: "Königstour gelb (...)"). When the resort
	// reports it open or closed, that decides the variant; the lifts and
	// pistes are still shown. Without it, every step must be open.
	Official string `json:"official,omitempty"`
	Steps    []Step `json:"steps"`
}

// Route is one monitored ski circuit.
type Route struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Resort      string  `json:"resort"`
	Order       int     `json:"order"`
	LengthKm    float64 `json:"length_km"`  // 0 = not published, hidden
	VerticalM   int     `json:"vertical_m"` // 0 = not published, hidden
	Duration    Text    `json:"duration"`
	Level       string  `json:"level"` // blue, red, black
	OfficialURL string  `json:"official_url"`
	MapURL      string  `json:"map_url,omitempty"`
	GeoJSON     string  `json:"geojson,omitempty"` // file name under web/static/geo
	Note        Text    `json:"note,omitempty"`
	// AllVariants: the route is only open when every variant is open (e.g. the
	// two halves of a circuit). Default: one open variant is enough.
	AllVariants bool `json:"all_variants,omitempty"`
	// FreePistes: the resort leaves the choice of pistes to the skier (The
	// Challenge), so a closed piste is shown but only lifts decide the light.
	FreePistes bool      `json:"free_pistes,omitempty"`
	Variants   []Variant `json:"variants"`
}

// Resort describes one ski area / data source.
type Resort struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	ShortName string `json:"short_name"`
	StatusURL string `json:"status_url"` // public page for humans
	Order     int    `json:"order"`
}

// Catalog is the full, validated set of resorts and routes.
type Catalog struct {
	Resorts []Resort
	Routes  []Route
}

// Load parses and validates the embedded definitions.
func Load() (*Catalog, error) { return load(dataFS) }

func load(fsys fs.FS) (*Catalog, error) {
	c := &Catalog{}
	raw, err := fs.ReadFile(fsys, "data/resorts.json")
	if err != nil {
		return nil, err
	}
	if err := strictUnmarshal(raw, &c.Resorts); err != nil {
		return nil, fmt.Errorf("resorts.json: %w", err)
	}
	files, err := fs.Glob(fsys, "data/route-*.json")
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		b, err := fs.ReadFile(fsys, f)
		if err != nil {
			return nil, err
		}
		var r Route
		if err := strictUnmarshal(b, &r); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		c.Routes = append(c.Routes, r)
	}
	sort.Slice(c.Resorts, func(i, j int) bool { return c.Resorts[i].Order < c.Resorts[j].Order })
	sort.Slice(c.Routes, func(i, j int) bool { return c.Routes[i].Order < c.Routes[j].Order })
	return c, c.validate()
}

func strictUnmarshal(b []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func (c *Catalog) validate() error {
	resorts := map[string]bool{}
	for _, r := range c.Resorts {
		if r.ID == "" || r.Name == "" {
			return fmt.Errorf("resort without id/name")
		}
		resorts[r.ID] = true
	}
	ids := map[string]bool{}
	for _, r := range c.Routes {
		switch {
		case r.ID == "" || r.Name == "":
			return fmt.Errorf("route without id/name")
		case ids[r.ID]:
			return fmt.Errorf("duplicate route id %q", r.ID)
		case !resorts[r.Resort]:
			return fmt.Errorf("route %q: unknown resort %q", r.ID, r.Resort)
		case !strings.HasPrefix(r.OfficialURL, "https://"):
			return fmt.Errorf("route %q: official_url must be https", r.ID)
		case r.MapURL != "" && !strings.HasPrefix(r.MapURL, "https://"):
			return fmt.Errorf("route %q: map_url must be https", r.ID)
		case len(r.Variants) == 0:
			return fmt.Errorf("route %q: no variants", r.ID)
		}
		ids[r.ID] = true
		for _, v := range r.Variants {
			if len(v.Steps) == 0 {
				return fmt.Errorf("route %q variant %q: no steps", r.ID, v.ID)
			}
			required := 0
			for si, s := range v.Steps {
				if err := s.validate(); err != nil {
					return fmt.Errorf("route %q step %d: %w", r.ID, si, err)
				}
				if !s.Extra {
					required++
				}
			}
			if required == 0 {
				return fmt.Errorf("route %q variant %q: only extra steps", r.ID, v.ID)
			}
		}
	}
	return nil
}

func (s Step) validate() error {
	if len(s.Any) == 0 {
		return errors.New("empty")
	}
	if s.Extra && len(s.Options) > 0 {
		return errors.New("an extra step cannot have options")
	}
	lists := append([][]Item{}, s.Any...)
	for _, o := range s.Options {
		lists = append(lists, o.Items)
	}
	for _, items := range lists {
		if len(items) == 0 {
			return errors.New("empty alternative")
		}
		for _, it := range items {
			if it.Kind != "lift" && it.Kind != "piste" {
				return fmt.Errorf("item %q has kind %q", it.Name, it.Kind)
			}
			// A piste may go by its number alone (Saalbach publishes no names).
			if it.Name == "" && (it.Kind != "piste" || it.Number == "") {
				return errors.New("item without name")
			}
		}
	}
	return nil
}

// Label is the item as shown to people: a piste with a number reads
// "<number> <name>" (or the number alone), everything else just its name.
func (it Item) Label() string {
	if it.Kind == "piste" && it.Number != "" {
		return strings.TrimSpace(it.Number + " " + it.Name)
	}
	return it.Name
}

// Candidates are the names under which an item may appear in resort data.
func (it Item) Candidates() []string {
	out := append([]string{}, it.Match...)
	if it.Name != "" {
		out = append(out, it.Name)
	}
	if it.Number != "" {
		out = append(out, strings.TrimSpace(it.Number+" "+it.Name))
	}
	if it.Code != "" {
		out = append(out, it.Code+" "+it.Name, it.Code+it.Name)
	}
	return out
}
