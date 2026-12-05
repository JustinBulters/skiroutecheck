package scrape

import (
	"context"
	"errors"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// les3ValleesURL is the server-rendered live page of the 3 Vallées with the
// opening status of every lift and piste of the four valleys.
const les3ValleesURL = "https://www.les3vallees.com/en/live/lifts-and-trails-opening"

// Les3Vallees scrapes Les 3 Vallées (Courchevel, Méribel, Les Menuires, Val
// Thorens - Orelle).
type Les3Vallees struct{}

// Resort implements Scraper.
func (Les3Vallees) Resort() string { return "les3vallees" }

// Fetch implements Scraper.
func (Les3Vallees) Fetch(ctx context.Context, c *Client) (Snapshot, error) {
	body, err := c.Get(ctx, les3ValleesURL)
	if err != nil {
		return Snapshot{}, err
	}
	facs, err := ParseLes3Vallees(body)
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{Resort: "les3vallees", Fetched: time.Now().UTC(), Facilities: facs}, nil
}

// ParseLes3Vallees parses the live page. A valley is a "prl__state-action-name"
// span ("Courchevel Valley", "Meribel Valley", "Les Menuires - Saint-Martin",
// "Val Thorens - Orelle"); below it a "prl__state-table-action-name" span names
// the category. Only "Lifts" and "Alpine ski slopes" are used. Each
// "prl__state-track-item" has its name in "prl__state-track-label-container" and
// its state in a "tag tag--X" span: success is open; error, warning (forecast,
// not yet opened) and disabled (closed off season) all count as closed. Names
// repeat across valleys (Coqs, Blanchot) and even between a lift and a piste
// (Loze), so a facility is named "<valley>: <name>" exactly as published. The
// separate "3 Vallées links" section uses other markup and is ignored.
func ParseLes3Vallees(page []byte) ([]Facility, error) {
	doc, err := ParseHTML(page)
	if err != nil {
		return nil, err
	}
	var facs []Facility
	group := ""
	var kind Kind
	use := false
	Walk(doc, func(n *html.Node) {
		if n.Data == "span" {
			switch {
			case HasClass(n, "prl__state-action-name"):
				group = Text(n)
				use = false
			case HasClass(n, "prl__state-table-action-name"):
				switch strings.ToLower(Text(n)) {
				case "lifts":
					kind, use = Lift, true
				case "alpine ski slopes":
					kind, use = Piste, true
				default:
					use = false
				}
			}
			return
		}
		if n.Data != "div" || !HasClass(n, "prl__state-track-item") || !use || group == "" {
			return
		}
		var name string
		for _, c := range FindAll(n, func(x *html.Node) bool { return x.Data == "span" && HasClass(x, "prl__state-track-label-container") }) {
			name = Text(c)
			break
		}
		if name == "" {
			return
		}
		state := Unknown
		for _, t := range FindAll(n, func(x *html.Node) bool { return x.Data == "span" && HasClass(x, "tag") }) {
			state = les3ValleesState(t)
			break
		}
		facs = append(facs, Facility{Kind: kind, Name: group + ": " + name, State: state})
	})
	if len(facs) == 0 {
		return nil, errors.New("les3vallees: no lifts or pistes found (markup changed?)")
	}
	return facs, nil
}

func les3ValleesState(tag *html.Node) State {
	switch {
	case HasClass(tag, "tag--success"):
		return Open
	case HasClass(tag, "tag--error"), HasClass(tag, "tag--warning"), HasClass(tag, "tag--disabled"):
		return Closed
	}
	return Unknown
}
