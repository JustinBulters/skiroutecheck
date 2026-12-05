package scrape

import (
	"context"
	"errors"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// dolomitiURL is the server-rendered "open lifts" page of Val Gardena. Besides
// Val Gardena it lists every lift of the other Sellaronda valleys (Alta Badia,
// Arabba, Val di Fassa) with its Dolomiti Superski status. dolomitisuperski.com
// itself sits behind a bot wall, so this is the page we read.
const dolomitiURL = "https://www.valgardena.it/en/winter-holidays-dolomites/slopes-ski-lifts/open-lifts/"

// Dolomiti scrapes the Sellaronda valleys of Dolomiti Superski.
type Dolomiti struct{}

// Resort implements Scraper.
func (Dolomiti) Resort() string { return "dolomiti" }

// Fetch implements Scraper.
func (Dolomiti) Fetch(ctx context.Context, c *Client) (Snapshot, error) {
	body, err := c.Get(ctx, dolomitiURL)
	if err != nil {
		return Snapshot{}, err
	}
	facs, err := ParseDolomiti(body)
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{Resort: "dolomiti", Fetched: time.Now().UTC(), Facilities: facs}, nil
}

// ParseDolomiti parses the lift table. Areas are rows with class
// "row-caption" ("Arabba", "Canazei - Belvedere"); each lift row after it has a
// "state" column whose icon carries data-bs-title "opened"/"closed" and a
// "name" column "<b>Porta Vescovo</b> Cable car". Lift numbers restart per
// valley and names repeat across valleys (Bamby), so a facility is named
// "<area>: <lift>". Rows before the first area are the per-type summary.
func ParseDolomiti(page []byte) ([]Facility, error) {
	doc, err := ParseHTML(page)
	if err != nil {
		return nil, err
	}
	var facs []Facility
	area := ""
	Walk(doc, func(n *html.Node) {
		if n.Data != "div" || !HasClass(n, "row") {
			return
		}
		if HasClass(n, "row-caption") {
			area = Text(n)
			return
		}
		if area == "" {
			return
		}
		var stateCol, nameCol *html.Node
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode || c.Data != "div" {
				continue
			}
			switch {
			case HasClass(c, "state"):
				stateCol = c
			case HasClass(c, "name"):
				nameCol = c
			}
		}
		if stateCol == nil || nameCol == nil {
			return
		}
		state := Unknown
		for _, s := range FindAll(stateCol, func(x *html.Node) bool { return Attr(x, "data-bs-title") != "" }) {
			state = dolomitiState(Attr(s, "data-bs-title"))
			break
		}
		bs := FindAll(nameCol, IsTag("b"))
		if len(bs) == 0 {
			return
		}
		name := Text(bs[0])
		if name == "" {
			return
		}
		facs = append(facs, Facility{Kind: Lift, Name: area + ": " + name, State: state})
	})
	if len(facs) == 0 {
		return nil, errors.New("dolomiti: no lifts found (markup changed?)")
	}
	return facs, nil
}

func dolomitiState(title string) State {
	switch strings.ToLower(strings.TrimSpace(title)) {
	case "opened", "open", "geöffnet", "aperto":
		return Open
	case "closed", "geschlossen", "chiuso":
		return Closed
	}
	return Unknown
}
