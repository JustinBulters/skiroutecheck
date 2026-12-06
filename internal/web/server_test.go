package web

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/JustinBulters/skiroutecheck/internal/routes"
	"github.com/JustinBulters/skiroutecheck/internal/scrape"
	"github.com/JustinBulters/skiroutecheck/internal/status"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	cat, err := routes.Load()
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Europe/Vienna")
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	st := status.NewStore("")
	st.Put(scrape.Snapshot{Resort: "arlberg", Fetched: now.Add(-time.Hour), Facilities: []scrape.Facility{
		{Kind: scrape.Lift, Name: "Rüfikopfbahn I", State: scrape.Open},
		{Kind: scrape.Lift, Name: "<script>alert(1)</script>", State: scrape.Closed},
	}})
	s, err := New(Config{Catalog: cat, Store: st, Version: "1.2.3", Loc: loc, Season: status.DefaultSeason,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func get(t *testing.T, h http.Handler, path string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148 Safari/604.1")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func TestPage(t *testing.T) {
	h := newTestServer(t).Handler()
	rr := get(t, h, "/", map[string]string{"Accept-Language": "de-AT,de;q=0.9,en;q=0.5"})
	if rr.Code != 200 {
		t.Fatalf("status %d", rr.Code)
	}
	body := rr.Body.String()
	for _, want := range []string{`<html lang="de"`, "Der Weisse Ring", "Version", "1.2.3"} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(body, "<script>alert(1)") {
		t.Error("unescaped upstream data")
	}
	hd := rr.Header()
	for _, k := range []string{"Content-Security-Policy", "X-Robots-Tag", "X-Content-Type-Options", "Strict-Transport-Security"} {
		if hd.Get(k) == "" {
			t.Errorf("missing header %s", k)
		}
	}
	if hd.Get("Server") != "" || hd.Get("Set-Cookie") != "" {
		t.Error("must not send Server or Set-Cookie")
	}
	// Conditional request returns 304.
	if rr2 := get(t, h, "/", map[string]string{"Accept-Language": "de", "If-None-Match": hd.Get("ETag")}); rr2.Code != http.StatusNotModified {
		t.Errorf("etag revalidation: %d", rr2.Code)
	}
}

func TestLanguages(t *testing.T) {
	h := newTestServer(t).Handler()
	cases := map[string]string{"nl-NL,nl;q=0.9": `lang="nl"`, "fr-FR": `lang="en"`, "": `lang="en"`, "en-GB,de;q=0.8": `lang="en"`}
	for al, want := range cases {
		if body := get(t, h, "/", map[string]string{"Accept-Language": al}).Body.String(); !strings.Contains(body, want) {
			t.Errorf("Accept-Language %q: want %s", al, want)
		}
	}
}

func TestRoutingAndBots(t *testing.T) {
	h := newTestServer(t).Handler()
	if rr := get(t, h, "/nope", nil); rr.Code != 404 {
		t.Errorf("unknown path: %d", rr.Code)
	}
	if rr := get(t, h, "/healthz", nil); rr.Code != 200 || rr.Body.String() != "ok" {
		t.Errorf("healthz: %d %q", rr.Code, rr.Body.String())
	}
	if rr := get(t, h, "/robots.txt", map[string]string{"User-Agent": "Googlebot/2.1"}); rr.Code != 200 || !strings.Contains(rr.Body.String(), "Disallow: /") {
		t.Errorf("robots: %d", rr.Code)
	}
	for _, ua := range []string{"Mozilla/5.0 (compatible; Googlebot/2.1)", "GPTBot/1.2", "Mozilla/5.0 ClaudeBot/1.0", "python-requests/2.32"} {
		if rr := get(t, h, "/", map[string]string{"User-Agent": ua}); rr.Code != 403 {
			t.Errorf("bot %q: %d", ua, rr.Code)
		}
	}
	for _, ua := range []string{
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Claude/18.1 Chrome/156.0 Safari/537.36",
		"Mozilla/5.0 (Linux; Android 14; CUBOT P80) AppleWebKit/537.36 Chrome/131 Mobile Safari/537.36",
	} {
		if rr := get(t, h, "/", map[string]string{"User-Agent": ua}); rr.Code != 200 {
			t.Errorf("browser %q blocked: %d", ua, rr.Code)
		}
	}
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 405 {
		t.Errorf("POST: %d", rr.Code)
	}
}

func TestStaticAndGzip(t *testing.T) {
	s := newTestServer(t)
	h := s.Handler()
	rr := get(t, h, s.staticPrefix+"app.css", map[string]string{"Accept-Encoding": "gzip, br"})
	if rr.Code != 200 || rr.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("app.css: %d enc=%q", rr.Code, rr.Header().Get("Content-Encoding"))
	}
	if !strings.Contains(rr.Header().Get("Cache-Control"), "immutable") {
		t.Error("static assets should be immutable")
	}
	// ServeMux cleans "../" with a redirect; the cleaned path must not serve anything.
	if rr := get(t, h, s.staticPrefix+"../server.go", nil); rr.Code != 404 && rr.Code != http.StatusTemporaryRedirect {
		t.Errorf("traversal: %d", rr.Code)
	}
	if rr := get(t, h, "/static/server.go", nil); rr.Code != 404 {
		t.Errorf("cleaned traversal: %d", rr.Code)
	}
	if rr := get(t, h, s.staticPrefix+"i18n.json", nil); rr.Code != 200 {
		t.Errorf("i18n.json: %d", rr.Code)
	}
}

func TestPageWeight(t *testing.T) {
	h := newTestServer(t).Handler()
	rr := get(t, h, "/", map[string]string{"Accept-Encoding": "gzip"})
	if n := rr.Body.Len(); n > 20*1024 {
		t.Errorf("gzipped page is %d bytes, budget is 20 KB", n)
	}
}

func TestPageCache(t *testing.T) {
	s := newTestServer(t)
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	h := s.Handler()
	de := map[string]string{"Accept-Language": "de", "Accept-Encoding": "gzip"}

	r1 := get(t, h, "/", de)
	r2 := get(t, h, "/", de)
	if r1.Code != 200 || r2.Code != 200 {
		t.Fatalf("status %d %d", r1.Code, r2.Code)
	}
	if r1.Header().Get("ETag") != r2.Header().Get("ETag") || r1.Body.String() != r2.Body.String() {
		t.Error("cached responses differ")
	}
	if r1.Header().Get("Content-Encoding") != "gzip" {
		t.Error("page not served gzipped")
	}
	if n := s.renders.Load(); n != 1 {
		t.Fatalf("renders = %d, want 1 within the TTL", n)
	}

	// Another language is a separate entry.
	if body := get(t, h, "/", map[string]string{"Accept-Language": "nl"}).Body.String(); !strings.Contains(body, `lang="nl"`) {
		t.Error("nl request served another language")
	}
	if n := s.renders.Load(); n != 2 {
		t.Fatalf("renders = %d, want 2 after a second language", n)
	}

	// 304 still works from the cache.
	if rr := get(t, h, "/", map[string]string{"Accept-Language": "de", "If-None-Match": r1.Header().Get("ETag")}); rr.Code != http.StatusNotModified {
		t.Errorf("revalidation: %d", rr.Code)
	}
	if n := s.renders.Load(); n != 2 {
		t.Fatalf("renders = %d, want 2", n)
	}

	// Past the TTL the page is rendered again.
	now = now.Add(pageTTL)
	get(t, h, "/", de)
	if n := s.renders.Load(); n != 3 {
		t.Fatalf("renders = %d, want 3 after the TTL", n)
	}
}

func TestAccessLog(t *testing.T) {
	s := newTestServer(t)
	var buf bytes.Buffer
	s.log = slog.New(slog.NewTextHandler(&buf, nil))
	h := s.Handler()

	get(t, h, "/", nil)
	get(t, h, s.staticPrefix+"app.css", nil)
	if buf.Len() != 0 {
		t.Fatalf("successful requests were logged:\n%s", buf.String())
	}

	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set("User-Agent", "test-agent")
	req.RemoteAddr = "203.0.113.7:1234"
	h.ServeHTTP(httptest.NewRecorder(), req)
	out := buf.String()
	if n := strings.Count(out, "\n"); n != 1 {
		t.Fatalf("want 1 log line, got %d:\n%s", n, out)
	}
	for _, want := range []string{"msg=http", "method=POST", "path=/", "status=405", "dur_ms=", "ua=test-agent"} {
		if !strings.Contains(out, want) {
			t.Errorf("log line lacks %q: %s", want, out)
		}
	}
	if strings.Contains(out, "203.0.113.7") {
		t.Error("client IP was logged")
	}

	buf.Reset()
	get(t, h, "/nope", nil)
	get(t, h, "/", map[string]string{"User-Agent": "GPTBot/1.2"})
	if !strings.Contains(buf.String(), "status=404") || !strings.Contains(buf.String(), "status=403") {
		t.Errorf("404/403 not logged:\n%s", buf.String())
	}
}

// A direction the resort itself reports as open is green, with a note that
// explains the closed pistes in the diagram.
func TestPageOfficialTourNote(t *testing.T) {
	cat, err := routes.Load()
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Europe/Vienna")
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	st := status.NewStore("")
	st.Put(scrape.Snapshot{Resort: "hochkoenig", Fetched: now.Add(-time.Hour), Facilities: []scrape.Facility{
		{Kind: scrape.Lift, Name: "Natrunbahn", State: scrape.Closed},
		{Kind: scrape.Tour, Name: "Königstour gelb (Maria Alm nach Mühlbach)", State: scrape.Open},
		{Kind: scrape.Tour, Name: "Königstour orange (Mühlbach nach Maria Alm)", State: scrape.Closed},
	}})
	s, err := New(Config{Catalog: cat, Store: st, Version: "1.2.3", Loc: loc, Season: status.DefaultSeason,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	body := get(t, s.Handler(), "/", map[string]string{"Accept-Language": "en"}).Body.String()
	for _, want := range []string{
		"Hochkönig reports this direction as open, despite the closures below.",
		`data-t="sub.variants" data-a="{&#34;n&#34;:1}"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	// Orange: the resort says closed and the lifts are unknown here, so the
	// two agree and no note is shown.
	if strings.Contains(body, "reports this direction as closed") {
		t.Error("unexpected closed note")
	}
}
