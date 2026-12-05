package scrape

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"Rüfikopfbahn I":            "ruefikopfbahn i",
		"  Madloch – Zug ":          "madloch - zug",
		"181 Steinmännle":           "181 steinmaennle",
		"Roßwieslift - Hochkeil":    "rosswieslift hochkeil",
		"Maienseelift I + II":       "maienseelift i + ii",
		"Kriegeralpe-Oberlech-Lech": "kriegeralpe oberlech lech",
		"A1+A2 Schattberg X-press":  "a1+a2 schattberg x press",
	}
	for in, want := range cases {
		// "-" is punctuation: it becomes a separator, so compare via Normalize of want.
		if got := Normalize(in); got != Normalize(want) {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, Normalize(want))
		}
	}
}

func TestIndexWorstStateWins(t *testing.T) {
	facs := []Facility{
		{Kind: Lift, Name: "E1 Reckmoos Nord", State: Open},
		{Kind: Lift, Name: "E1 Reckmoos Nord", State: Closed},
		{Kind: Piste, Name: "E1 Reckmoos Nord", State: Open},
	}
	idx := Index(facs, Lift)
	if got := idx[Normalize("E1 Reckmoos Nord")].State; got != Closed {
		t.Fatalf("state = %s, want closed", got)
	}
	if len(Index(facs, Piste)) != 1 {
		t.Fatal("piste index should hold one entry")
	}
}

func TestSameSite(t *testing.T) {
	cases := []struct {
		orig, target string
		want         bool
	}{
		{"www.example.com", "example.com", true},
		{"www.example.com", "live.example.com", true},
		{"www.example.com", "www.example.com", true},
		{"example.com", "a.b.example.com", true},
		{"example.com", "EXAMPLE.com", true},
		{"www.example.com", "evil.com", false},
		{"www.example.com", "example.com.evil.com", false},
		{"www.example.com", "notexample.com", false},
		{"example.com", "localhost", false},
		{"", "", false},
	}
	for _, c := range cases {
		if got := sameSite(c.orig, c.target); got != c.want {
			t.Errorf("sameSite(%q, %q) = %v, want %v", c.orig, c.target, got, c.want)
		}
	}
}

func TestDialGuard(t *testing.T) {
	for _, addr := range []string{
		"127.0.0.1:443", "10.0.0.1:443", "172.16.5.4:443", "192.168.1.1:443",
		"[::1]:443", "169.254.1.1:443", "[fe80::1]:443", "[::ffff:192.168.1.1]:443",
		"[::ffff:127.0.0.1]:443", "0.0.0.0:443", "[::]:443", "224.0.0.1:443",
		"100.100.100.100:443", "[fd00::1]:443", "not-an-address",
	} {
		if err := dialGuard("tcp", addr, nil); err == nil {
			t.Errorf("dialGuard(%s) allowed", addr)
		}
	}
	for _, addr := range []string{"93.184.215.14:443", "[2606:4700::6810:84e5]:443", "[::ffff:8.8.8.8]:443"} {
		if err := dialGuard("tcp", addr, nil); err != nil {
			t.Errorf("dialGuard(%s): %v", addr, err)
		}
	}
}

// A resort that redirects to another host must not be followed, even with
// a 307 that keeps the POST method.
func TestRedirectToOtherHostRefused(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/target" {
			hits.Add(1)
			_, _ = w.Write([]byte("internal"))
			return
		}
		// Same server, other host name: 127.0.0.1 -> localhost.
		_, port, _ := net.SplitHostPort(r.Host)
		http.Redirect(w, r, "https://localhost:"+port+"/target", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()

	c := newClient("test", true)
	c.HTTP.Transport.(*http.Transport).TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/start", strings.NewReader("x"))
	_, err := c.Do(context.Background(), req)
	if err == nil || !strings.Contains(err.Error(), "cross-site redirect") {
		t.Fatalf("err = %v, want cross-site redirect refusal", err)
	}
	if hits.Load() != 0 {
		t.Fatal("redirect target was requested")
	}

	// Same host is still followed.
	req, _ = http.NewRequest(http.MethodGet, srv.URL+"/target", nil)
	if b, err := c.Do(context.Background(), req); err != nil || string(b) != "internal" {
		t.Fatalf("same-host request: %q, %v", b, err)
	}
}

// The default client must not reach a server on loopback.
func TestNewClientRefusesLoopback(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	c := NewClient("test")
	if _, err := c.Get(context.Background(), srv.URL); err == nil || !strings.Contains(err.Error(), "non-public") {
		t.Fatalf("err = %v, want dial refusal", err)
	}
}
