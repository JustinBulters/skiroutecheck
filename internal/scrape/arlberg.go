package scrape

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// Ski Arlberg publishes its live info as an AJAX endpoint that returns JSON
// wrapping an HTML table fragment. It only answers POST with this header.
const (
	arlbergLiftsURL  = "https://www.skiarlberg.at/en/live-info/table/lifts?regionId=0&loadMore=1&orderState=ASC"
	arlbergSlopesURL = "https://www.skiarlberg.at/en/live-info/table/slopes?regionId=0&loadMore=1&orderState=ASC&orderDifficulty=DESC"
)

// Arlberg scrapes Ski Arlberg (Lech Zürs, St. Anton, Warth-Schröcken, ...).
type Arlberg struct{}

// Resort implements Scraper.
func (Arlberg) Resort() string { return "arlberg" }

// Fetch implements Scraper.
func (Arlberg) Fetch(ctx context.Context, c *Client) (Snapshot, error) {
	snap := Snapshot{Resort: "arlberg"}
	for i, src := range []struct {
		url  string
		kind Kind
	}{{arlbergLiftsURL, Lift}, {arlbergSlopesURL, Piste}} {
		if i > 0 {
			select {
			case <-time.After(2 * time.Second):
			case <-ctx.Done():
				return Snapshot{}, ctx.Err()
			}
		}
		req, err := http.NewRequest(http.MethodPost, src.url, nil)
		if err != nil {
			return Snapshot{}, err
		}
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		req.Header.Set("Accept", "application/json")
		body, err := c.Do(ctx, req)
		if err != nil {
			return Snapshot{}, fmt.Errorf("arlberg %s: %w", src.kind, err)
		}
		facs, err := ParseArlberg(body, src.kind)
		if err != nil {
			return Snapshot{}, fmt.Errorf("arlberg %s: %w", src.kind, err)
		}
		snap.Facilities = append(snap.Facilities, facs...)
	}
	snap.Fetched = time.Now().UTC()
	return snap, nil
}

// ParseArlberg parses one JSON response (lifts or slopes table).
func ParseArlberg(body []byte, kind Kind) ([]Facility, error) {
	var payload struct {
		Success bool   `json:"success"`
		HTML    string `json:"html"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("decode json: %w", err)
	}
	if !payload.Success {
		return nil, errors.New("upstream reported success=false")
	}
	doc, err := ParseHTML([]byte(payload.HTML))
	if err != nil {
		return nil, err
	}
	var out []Facility
	for _, tr := range FindAll(doc, IsTag("tr")) {
		var (
			name      string
			stateCell *html.Node
		)
		for c := tr.FirstChild; c != nil; c = c.NextSibling {
			if !IsTag("td")(c) {
				continue
			}
			switch Attr(c, "headers") {
			case "liveInfoTable-name":
				name = Text(c)
			case "liveInfoTable-state":
				stateCell = c
			}
		}
		if name == "" || stateCell == nil {
			continue // header rows and anything else
		}
		out = append(out, Facility{Kind: kind, Name: name, State: arlbergState(stateCell)})
	}
	if len(out) == 0 {
		return nil, errors.New("no facilities found (markup changed?)")
	}
	return out, nil
}

// arlbergState maps the status span modifier and the visible text.
func arlbergState(cell *html.Node) State {
	text := strings.ToLower(Text(cell))
	mod := ""
	for _, sp := range FindAll(cell, IsTag("span")) {
		if HasClass(sp, "live-info__status") {
			switch {
			case HasClass(sp, "live-info__status--closed"):
				mod = "closed"
			case HasClass(sp, "live-info__status--warning"):
				mod = "warning"
			}
			break
		}
	}
	switch {
	case mod == "closed":
		return Closed
	case mod == "warning":
		return Limited
	case text == "open":
		return Open
	default:
		return Unknown
	}
}
