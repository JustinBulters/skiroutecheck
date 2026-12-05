package scrape

import (
	"context"
	"errors"
	"time"

	"golang.org/x/net/html"
)

// saalbachURL is the public, server-side rendered lift and piste status page
// of Skicircus Saalbach Hinterglemm Leogang Fieberbrunn. One request returns
// lifts (#lifte) and pistes (#pisten).
const saalbachURL = "https://www.saalbach.com/en/live-info/lifts-and-pistes"

// Saalbach scrapes Skicircus Saalbach Hinterglemm Leogang Fieberbrunn.
type Saalbach struct{}

// Resort implements Scraper.
func (Saalbach) Resort() string { return "saalbach" }

// Fetch implements Scraper.
func (Saalbach) Fetch(ctx context.Context, c *Client) (Snapshot, error) {
	body, err := c.Get(ctx, saalbachURL)
	if err != nil {
		return Snapshot{}, err
	}
	facs, err := ParseSaalbach(body)
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{Resort: "saalbach", Fetched: time.Now().UTC(), Facilities: facs}, nil
}

// ParseSaalbach parses the status page. Lifts live in the tab pane
// id="lifte" as rows "<span>D2</span>Hasenauer 8er"; pistes and ski routes in
// id="pisten" as rows holding just the number. Every row carries a state icon
// with aria-label "operating" or "closed".
func ParseSaalbach(page []byte) ([]Facility, error) {
	doc, err := ParseHTML(page)
	if err != nil {
		return nil, err
	}
	var facs []Facility
	for _, p := range []struct {
		id   string
		kind Kind
	}{{"lifte", Lift}, {"pisten", Piste}} {
		panes := FindAll(doc, func(n *html.Node) bool { return Attr(n, "id") == p.id })
		if len(panes) == 0 {
			continue
		}
		rows := FindAll(panes[0], func(n *html.Node) bool { return n.Data == "div" && HasClass(n, "info-row") })
		for _, row := range rows {
			state, found := Unknown, false
			for _, s := range FindAll(row, func(n *html.Node) bool { return n.Data == "span" && HasClass(n, "state") }) {
				if l := Attr(s, "aria-label"); l != "" {
					state, found = saalbachState(l), true
					break
				}
			}
			if !found {
				continue
			}
			var name string
			for _, c := range FindAll(row, func(n *html.Node) bool {
				return n.Data == "div" && (HasClass(n, "col-xs-10") || HasClass(n, "col-xs-8"))
			}) {
				name = Text(c)
				break
			}
			if name == "" {
				continue
			}
			facs = append(facs, Facility{Kind: p.kind, Name: name, State: state})
		}
	}
	if len(facs) == 0 {
		return nil, errors.New("saalbach: no lifts or pistes found (markup changed?)")
	}
	return facs, nil
}

func saalbachState(label string) State {
	switch label {
	case "operating":
		return Open
	case "closed":
		return Closed
	case "limited", "partially operating":
		return Limited
	}
	return Unknown
}
