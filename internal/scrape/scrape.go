// Package scrape fetches live lift and piste status from resort websites.
//
// Every resort has its own file with a Scraper implementation and a pure
// Parse function that is unit-tested against recorded fixtures in testdata/.
// Everything read from a resort is untrusted input: it is only ever used as
// plain text (html/template escapes it) and matched against our own route
// definitions.
package scrape

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"syscall"
	"time"
)

// State is the operating state of a single lift or piste.
type State string

const (
	Open    State = "open"
	Closed  State = "closed"
	Limited State = "limited" // upstream "warning"/partial; counts as not open
	Unknown State = "unknown" // not found in the resort data
)

// Kind tells lifts and pistes apart.
type Kind string

const (
	Lift  Kind = "lift"
	Piste Kind = "piste"
	// Tour is a resort's own status for a whole circuit or one direction of
	// it (Hochkönig: "Königstour gelb"). When present it decides the variant.
	Tour Kind = "tour"
)

// Facility is one lift or piste as reported by a resort.
type Facility struct {
	Kind  Kind   `json:"kind"`
	Name  string `json:"name"`  // as published by the resort, e.g. "Rüfikopfbahn I" or "181 Steinmännle"
	State State  `json:"state"` // normalised state
}

// Snapshot is everything one fetch of one resort returned.
type Snapshot struct {
	Resort     string     `json:"resort"`
	Fetched    time.Time  `json:"fetched"`
	Facilities []Facility `json:"facilities"`
}

// Scraper fetches one resort.
type Scraper interface {
	Resort() string // stable resort id, e.g. "arlberg"
	Fetch(ctx context.Context, c *Client) (Snapshot, error)
}

// MaxBody caps every upstream response.
const MaxBody = 4 << 20 // 4 MiB

// ErrTooLarge is returned when an upstream response exceeds MaxBody.
var ErrTooLarge = errors.New("upstream response too large")

// Client is a small, hardened HTTP client for the fixed list of resort URLs.
type Client struct {
	HTTP      *http.Client
	UserAgent string
}

// NewClient returns a client with strict timeouts and no cookie jar. It only
// follows HTTPS redirects within the same site and refuses to connect to
// private, loopback, link-local and other non-public addresses.
func NewClient(userAgent string) *Client { return newClient(userAgent, false) }

// newClient is NewClient with the dial guard optional: tests talk to
// httptest servers on 127.0.0.1 and set allowPrivate.
func newClient(userAgent string, allowPrivate bool) *Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.MaxIdleConns = 4
	tr.IdleConnTimeout = 30 * time.Second
	tr.ResponseHeaderTimeout = 20 * time.Second
	d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	if !allowPrivate {
		d.Control = dialGuard
	}
	tr.DialContext = d.DialContext
	return &Client{
		HTTP: &http.Client{
			Timeout:   30 * time.Second,
			Transport: tr,
			// Only follow redirects that stay on HTTPS and on the same site.
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 3 {
					return errors.New("too many redirects")
				}
				if req.URL.Scheme != "https" {
					return errors.New("refusing non-https redirect")
				}
				if h := req.URL.Hostname(); !sameSite(via[0].URL.Hostname(), h) {
					return fmt.Errorf("refusing cross-site redirect to %s", h)
				}
				return nil
			},
		},
		UserAgent: userAgent,
	}
}

// sameSite reports whether a redirect from host orig to host target stays on
// the same site: the same host (ignoring a leading "www.") or a subdomain of it.
func sameSite(orig, target string) bool {
	orig = strings.ToLower(strings.TrimPrefix(strings.ToLower(orig), "www."))
	target = strings.ToLower(target)
	return orig != "" && (target == orig || strings.HasSuffix(target, "."+orig))
}

// cgnat is the shared address space (RFC 6598), used by carrier NAT and
// overlay VPNs such as Tailscale; never a resort website.
var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// dialGuard runs after DNS resolution, right before each connection, so it
// also covers redirects and DNS answers that point at internal hosts.
func dialGuard(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("refusing to dial %q: %w", address, err)
	}
	ip := ap.Addr().Unmap()
	if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() ||
		ip.IsMulticast() || ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() || cgnat.Contains(ip) {
		return fmt.Errorf("refusing to dial non-public address %s", ip)
	}
	return nil
}

// Do performs req and returns at most MaxBody bytes of a 2xx response body.
func (c *Client) Do(ctx context.Context, req *http.Request) ([]byte, error) {
	req = req.WithContext(ctx)
	req.Header.Set("User-Agent", c.UserAgent)
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "text/html,application/json;q=0.9,*/*;q=0.5")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("%s %s: status %d", req.Method, req.URL.Host, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxBody+1))
	if err != nil {
		return nil, err
	}
	if len(body) > MaxBody {
		return nil, ErrTooLarge
	}
	return body, nil
}

// Get is a convenience wrapper for a GET request.
func (c *Client) Get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	return c.Do(ctx, req)
}

// Index builds a lookup from normalised name to facility for one kind.
func Index(facs []Facility, kind Kind) map[string]Facility {
	m := make(map[string]Facility, len(facs))
	for _, f := range facs {
		if f.Kind != kind {
			continue
		}
		k := Normalize(f.Name)
		// If a name occurs twice, the worst state wins (safe side).
		if prev, ok := m[k]; ok && rank(prev.State) >= rank(f.State) {
			continue
		}
		m[k] = f
	}
	return m
}

func rank(s State) int {
	switch s {
	case Open:
		return 0
	case Limited:
		return 1
	case Closed:
		return 2
	default:
		return 3
	}
}

// Normalize makes resort names comparable: lower case, German umlauts
// folded, punctuation and repeated spaces removed.
func Normalize(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	r := strings.NewReplacer(
		"ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss",
		"é", "e", "è", "e", "&", "+",
		"–", "-", "—", "-", " ", " ",
	)
	s = r.Replace(s)
	var b strings.Builder
	space := false
	for _, ch := range s {
		switch {
		case ch >= 'a' && ch <= 'z', ch >= '0' && ch <= '9', ch == '+':
			b.WriteRune(ch)
			space = false
		default:
			if !space && b.Len() > 0 {
				b.WriteByte(' ')
				space = true
			}
		}
	}
	return strings.TrimSpace(b.String())
}
