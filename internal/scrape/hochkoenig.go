package scrape

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"
)

const (
	hochkoenigURL = "https://www.hochkoenig.at/de/winter/skigebiet/lift-und-pistenstatus.html"
	// The official interactive map (map.hochkoenig.at) loads its elements
	// from here, including one line per Königstour direction with its own
	// open/closed state.
	hochkoenigMapURL = "https://ski.hochkoenig.at/SkigebieteManager/Micado.SkigebieteManager.Plugin.Map/GetElements.api?map=winter&lang=de"
)

// Hochkoenig scrapes the server-rendered status page of Hochkönig
// (Maria Alm, Dienten, Mühlbach). Every area block embeds its facilities as
// JSON inside <mski-core-liftstate> / <mski-core-piststate> elements.
type Hochkoenig struct{}

// Resort implements Scraper.
func (Hochkoenig) Resort() string { return "hochkoenig" }

// Fetch implements Scraper.
func (Hochkoenig) Fetch(ctx context.Context, c *Client) (Snapshot, error) {
	body, err := c.Get(ctx, hochkoenigURL)
	if err != nil {
		return Snapshot{}, err
	}
	facs, err := ParseHochkoenig(body)
	if err != nil {
		return Snapshot{}, err
	}
	// The official per-direction Königstour state. Without it the route
	// falls back to checking every lift and piste, and /healthz/data reports
	// the missing tour, so a failure here must not discard the lift data.
	if mb, err := c.Get(ctx, hochkoenigMapURL); err == nil {
		if tours, err := ParseHochkoenigTours(mb); err == nil {
			facs = append(facs, tours...)
		}
	}
	return Snapshot{Resort: "hochkoenig", Fetched: time.Now().UTC(), Facilities: facs}, nil
}

type hkItems struct {
	Items []struct {
		Title string `json:"title"`
		State string `json:"state"`
	} `json:"items"`
}

// ParseHochkoenig extracts all lifts and pistes from the status page.
// The page is normally UTF-8; if the bytes are not valid UTF-8 they are
// treated as ISO-8859-1.
func ParseHochkoenig(page []byte) ([]Facility, error) {
	if !utf8.Valid(page) {
		page = latin1ToUTF8(page)
	}
	doc, err := ParseHTML(page)
	if err != nil {
		return nil, err
	}
	var facs []Facility
	var perr error
	Walk(doc, func(n *html.Node) {
		var kind Kind
		switch n.Data {
		case "mski-core-liftstate":
			kind = Lift
		case "mski-core-piststate":
			kind = Piste
		default:
			return
		}
		for _, s := range FindAll(n, IsTag("script")) {
			if !strings.Contains(Attr(s, "type"), "json") || s.FirstChild == nil {
				continue
			}
			var data hkItems
			if err := json.Unmarshal([]byte(s.FirstChild.Data), &data); err != nil {
				perr = fmt.Errorf("hochkoenig: bad component data: %w", err)
				return
			}
			for _, it := range data.Items {
				name := strings.Join(strings.Fields(it.Title), " ")
				if name == "" {
					continue
				}
				facs = append(facs, Facility{Kind: kind, Name: name, State: hkState(it.State)})
			}
		}
	})
	if perr != nil {
		return nil, perr
	}
	if len(facs) == 0 {
		return nil, errors.New("hochkoenig: no facilities found")
	}
	return facs, nil
}

// ParseHochkoenigTours extracts the Königstour lines (one per direction)
// from the official map's element list as Tour facilities.
func ParseHochkoenigTours(b []byte) ([]Facility, error) {
	if !utf8.Valid(b) {
		b = latin1ToUTF8(b)
	}
	var elems []struct {
		Title string `json:"title"`
		State int    `json:"state"`
	}
	if err := json.Unmarshal(b, &elems); err != nil {
		return nil, fmt.Errorf("hochkoenig map: %w", err)
	}
	var facs []Facility
	for _, e := range elems {
		name := strings.Join(strings.Fields(e.Title), " ")
		if !strings.HasPrefix(Normalize(name), "koenigstour") {
			continue
		}
		facs = append(facs, Facility{Kind: Tour, Name: name, State: hkState(strconv.Itoa(e.State))})
	}
	if len(facs) == 0 {
		return nil, errors.New("hochkoenig map: no Königstour found")
	}
	return facs, nil
}

func hkState(s string) State {
	switch strings.TrimSpace(s) {
	case "1":
		return Open
	case "2":
		return Closed
	default:
		return Unknown
	}
}

func latin1ToUTF8(b []byte) []byte {
	var buf bytes.Buffer
	buf.Grow(len(b) + len(b)/8)
	for _, c := range b {
		buf.WriteRune(rune(c))
	}
	return buf.Bytes()
}
