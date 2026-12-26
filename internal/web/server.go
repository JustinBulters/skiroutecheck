// Package web serves the single status page and its static assets.
package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/JustinBulters/skiroutecheck/internal/routes"
	"github.com/JustinBulters/skiroutecheck/internal/status"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

//go:embed changelog.json
var changelogJSON []byte

// headScript runs before first paint: applies the stored theme and hides the
// page briefly when the stored language differs, so app.js can swap texts
// without a flash. It is the only inline script; CSP allows it by hash.
const headScript = `(function(){var d=document.documentElement;try{var t=localStorage.getItem('theme');if(t==='dark'||t==='light')d.setAttribute('data-theme',t);var l=localStorage.getItem('lang');if(l&&l!==d.lang&&/^(nl|en|de)$/.test(l)){d.classList.add('l10n');setTimeout(function(){d.classList.remove('l10n')},1500)}}catch(e){}})();`

// headScriptHTML is our own constant, never user data.
var headScriptHTML = template.HTML("<script>" + headScript + "</script>") // #nosec G203 -- constant

// Tile servers the map may load images from (keep in sync with static/map.js).
var tileHosts = []string{
	"https://a.tile.opentopomap.org",
	"https://b.tile.opentopomap.org",
	"https://c.tile.opentopomap.org",
	"https://tiles.opensnowmap.org",
}

// Bots get a 403 on everything except robots.txt.
var botUA = regexp.MustCompile(`(?i)\bbot\b|bot/|bot;|crawl|spider|slurp|gptbot|chatgpt-user|oai-searchbot|claudebot|claude-web|claude-user|claude-searchbot|anthropic-ai|ccbot|bytespider|perplexity|amazonbot|applebot|facebookexternalhit|meta-external|google-extended|googleother|bingpreview|yandex|baidu|duckduckgo|semrush|ahrefs|mj12|dotbot|petalbot|dataforseo|imagesift|diffbot|omgili|cohere|scrapy|python-requests|go-http-client|wget|headless|phantomjs|archive\.org|ia_archiver`)

// Config wires the server.
type Config struct {
	Catalog *routes.Catalog
	Store   *status.Store
	Version string
	Loc     *time.Location
	Season  status.Season
	Log     *slog.Logger
	Now     func() time.Time
	// HealthToken, when set, is required in the X-Health-Token header of
	// /healthz/data; without it the endpoint answers 404.
	HealthToken string
	// History feeds /history; without it that page does not exist.
	History *status.History
}

// Server is the HTTP handler of the site.
type Server struct {
	cat          *routes.Catalog
	store        *status.Store
	version      string
	loc          *time.Location
	season       status.Season
	log          *slog.Logger
	now          func() time.Time
	tr           *translator
	tmpl         *template.Template
	static       map[string]*asset
	staticPrefix string
	csp          string
	history      []release
	healthToken  []byte
	hist         *status.History

	// Rendered pages, so a burst of requests costs one render and one gzip
	// per pageTTL instead of one per request.
	pcMu    sync.Mutex
	pc      map[pageKey]*cachedPage
	renders atomic.Int64 // pages rendered; for tests
}

// pageTTL is how long a rendered page is reused. Data changes every few
// hours; the page clock only needs to be roughly right.
const pageTTL = 30 * time.Second

// pageKey identifies a cached page. Every field has a small, fixed set of
// values, so requests cannot grow the cache.
type pageKey struct {
	lang, tmpl string
	all        string // /history: route id shown for the whole season
}

type cachedPage struct {
	until    time.Time
	body, gz []byte
	etag     string
}

type asset struct {
	body, gz []byte
	ctype    string
	etag     string
}

var safeVersion = regexp.MustCompile(`[^a-zA-Z0-9.\-]`)

// New builds the server; it fails fast on broken templates or translations.
func New(cfg Config) (*Server, error) {
	tr, err := loadTranslator()
	if err != nil {
		return nil, err
	}
	s := &Server{
		cat: cfg.Catalog, store: cfg.Store, version: cfg.Version, loc: cfg.Loc,
		season: cfg.Season, log: cfg.Log, now: cfg.Now, tr: tr,
		static: map[string]*asset{}, pc: map[pageKey]*cachedPage{}, hist: cfg.History,
	}
	if s.now == nil {
		s.now = time.Now
	}
	if cfg.HealthToken != "" {
		s.healthToken = []byte(cfg.HealthToken)
	}
	v := safeVersion.ReplaceAllString(cfg.Version, "")
	if v == "" {
		v = "dev"
	}
	s.staticPrefix = "/static/" + v + "/"

	if err := json.Unmarshal(changelogJSON, &s.history); err != nil {
		return nil, err
	}
	s.tmpl, err = template.New("").Funcs(template.FuncMap{"pair": pair}).ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	if err := s.loadStatic(); err != nil {
		return nil, err
	}
	s.addAsset("i18n.json", tr.json)
	if v == "dev" {
		// Assets are cached as immutable; without a release version, key the URL on their content.
		s.staticPrefix = "/static/dev-" + s.assetsHash() + "/"
	}

	sum := sha256.Sum256([]byte(headScript))
	s.csp = strings.Join([]string{
		"default-src 'none'",
		"script-src 'self' 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'",
		"style-src 'self'",
		"img-src 'self' data: " + strings.Join(tileHosts, " "),
		"font-src 'self'",
		"connect-src 'self'",
		"manifest-src 'self'",
		"base-uri 'none'",
		"form-action 'none'",
		"frame-ancestors 'none'",
		"object-src 'none'",
	}, "; ")
	return s, nil
}

func (s *Server) loadStatic() error {
	return fs.WalkDir(staticFS, "static", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := staticFS.ReadFile(p)
		if err != nil {
			return err
		}
		s.addAsset(strings.TrimPrefix(p, "static/"), b)
		return nil
	})
}

// assetsHash is a short digest over every static asset, stable across runs.
func (s *Server) assetsHash() string {
	names := make([]string, 0, len(s.static))
	for n := range s.static {
		names = append(names, n)
	}
	sort.Strings(names)
	h := sha256.New()
	for _, n := range names {
		_, _ = io.WriteString(h, n+"\x00"+s.static[n].etag+"\n")
	}
	return hex.EncodeToString(h.Sum(nil)[:4])
}

func (s *Server) addAsset(name string, b []byte) {
	ct := mime.TypeByExtension(path.Ext(name))
	switch path.Ext(name) {
	case ".geojson":
		ct = "application/geo+json"
	case ".woff2":
		ct = "font/woff2"
	case ".svg":
		ct = "image/svg+xml"
	}
	if ct == "" {
		ct = "application/octet-stream"
	}
	sum := sha256.Sum256(b)
	a := &asset{body: b, ctype: ct, etag: `"` + hex.EncodeToString(sum[:8]) + `"`}
	if compressible(ct) {
		a.gz = gz(b)
	}
	s.static[name] = a
}

func (s *Server) hasStatic(name string) bool { _, ok := s.static[name]; return ok }

func compressible(ct string) bool {
	return strings.HasPrefix(ct, "text/") || strings.Contains(ct, "json") ||
		strings.Contains(ct, "javascript") || strings.Contains(ct, "svg")
}

func gz(b []byte) []byte {
	var buf bytes.Buffer
	w, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	_, _ = w.Write(b)
	_ = w.Close()
	return buf.Bytes()
}

// Handler returns the root handler with all middleware applied.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handlePage)
	mux.HandleFunc("GET /history", s.handleHistory)
	mux.HandleFunc("GET /history/{$}", s.handleHistory)
	mux.HandleFunc("GET /robots.txt", s.handleRobots)
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /healthz/data", s.handleDataHealth)
	mux.HandleFunc("GET /favicon.ico", s.handleFavicon)
	mux.HandleFunc("GET "+s.staticPrefix+"{file...}", s.handleStatic)
	mux.HandleFunc("/", s.handleNotFound)
	return s.accessLog(s.secure(mux))
}

// statusWriter records the status code a handler sends.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// accessLog logs failed requests (status >= 400) only. It never logs the
// client IP: that is personal data, and behind the proxy it is the proxy's.
func (s *Server) accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		if sw.status >= 400 {
			s.log.Warn("http",
				"method", clip(r.Method, 16),
				"path", clip(r.URL.Path, 200),
				"status", sw.status,
				"dur_ms", time.Since(start).Milliseconds(),
				"ua", clip(r.UserAgent(), 200),
			)
		}
	})
}

// clip shortens client-supplied values so they cannot flood the log.
func clip(v string, n int) string {
	if len(v) <= n {
		return v
	}
	return strings.ToValidUTF8(v[:n], "") + "…"
}

func (s *Server) secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", s.csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=(), interest-cohort=(), browsing-topics=()")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Strict-Transport-Security", "max-age=31536000")
		h.Set("X-Robots-Tag", "noindex, nofollow, noarchive, nosnippet, noimageindex")

		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if r.URL.Path != "/robots.txt" && r.URL.Path != "/healthz" && r.URL.Path != "/healthz/data" && botUA.MatchString(r.UserAgent()) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) lang(r *http.Request) string { return negotiate(r.Header.Get("Accept-Language")) }

func (s *Server) handlePage(w http.ResponseWriter, r *http.Request) {
	lang := s.lang(r)
	s.servePage(w, r, pageKey{lang: lang, tmpl: "page.html"}, func(now time.Time) any { return s.buildPage(lang, now) })
}

// servePage answers with the cached page for key, with ETag and gzip.
func (s *Server) servePage(w http.ResponseWriter, r *http.Request, key pageKey, build func(now time.Time) any) {
	cp, err := s.cachedPage(key, build)
	if err != nil {
		s.log.Error("render", "err", err)
		s.renderError(w, r, http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Vary", "Accept-Language, Accept-Encoding")
	h.Set("ETag", cp.etag)
	if match(r.Header.Get("If-None-Match"), cp.etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	s.write(w, r, cp.body, cp.gz)
}

// cachedPage returns the rendered page for key, rendering it at most once
// per pageTTL. Rendering happens under the lock, so concurrent requests for
// an expired page wait for one render instead of each doing their own.
func (s *Server) cachedPage(key pageKey, build func(now time.Time) any) (*cachedPage, error) {
	now := s.now()
	s.pcMu.Lock()
	defer s.pcMu.Unlock()
	if cp := s.pc[key]; cp != nil && now.Before(cp.until) {
		return cp, nil
	}
	s.renders.Add(1)
	var buf bytes.Buffer
	if err := s.tmpl.ExecuteTemplate(&buf, key.tmpl, build(now)); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(buf.Bytes())
	cp := &cachedPage{
		until: now.Add(pageTTL),
		body:  buf.Bytes(),
		gz:    gz(buf.Bytes()),
		etag:  `W/"` + hex.EncodeToString(sum[:8]) + `"`,
	}
	s.pc[key] = cp
	return cp, nil
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	a, ok := s.static[r.PathValue("file")]
	if !ok {
		s.handleNotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", a.ctype)
	h.Set("Cache-Control", "public, max-age=31536000, immutable")
	h.Set("ETag", a.etag)
	h.Set("Vary", "Accept-Encoding")
	if match(r.Header.Get("If-None-Match"), a.etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	s.write(w, r, a.body, a.gz)
}

// write sends body, or its precompressed gzip form pre when there is one and
// the client accepts it. Nothing is compressed per request: pages are
// compressed once per pageTTL, static assets once at start-up.
func (s *Server) write(w http.ResponseWriter, r *http.Request, body, pre []byte) {
	if pre != nil && acceptsGzip(r) && len(body) > 512 {
		w.Header().Set("Content-Encoding", "gzip")
		body = pre
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(body)
}

// acceptsGzip reports whether the client accepts gzip with a q-value above 0.
func acceptsGzip(r *http.Request) bool {
	for _, p := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		coding, params, _ := strings.Cut(p, ";")
		if strings.TrimSpace(coding) != "gzip" {
			continue
		}
		q := 1.0
		for _, param := range strings.Split(params, ";") {
			if v, ok := strings.CutPrefix(strings.TrimSpace(param), "q="); ok {
				if f, err := strconv.ParseFloat(v, 64); err == nil {
					q = f
				}
			}
		}
		return q > 0
	}
	return false
}

func match(header, etag string) bool {
	for _, t := range strings.Split(header, ",") {
		if strings.TrimSpace(t) == etag || strings.TrimSpace(t) == "*" {
			return true
		}
	}
	return false
}

const robots = `User-agent: *
Disallow: /

User-agent: GPTBot
Disallow: /

User-agent: ChatGPT-User
Disallow: /

User-agent: ClaudeBot
Disallow: /

User-agent: anthropic-ai
Disallow: /

User-agent: CCBot
Disallow: /

User-agent: Google-Extended
Disallow: /

User-agent: PerplexityBot
Disallow: /

User-agent: Bytespider
Disallow: /

User-agent: Applebot-Extended
Disallow: /

User-agent: meta-externalagent
Disallow: /
`

func (s *Server) handleRobots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write([]byte(robots))
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte("ok"))
}

// handleDataHealth is for monitoring (e.g. Uptime Kuma), separate from /healthz
// so stale upstream data never takes the site itself out of a load balancer.
// 503 when, in season, a resort's data is stale or a route item no longer
// matches anything the resort publishes (usually a renamed lift).
// With a health token configured, callers without the right X-Health-Token
// get the ordinary 404 page, so the endpoint looks like it does not exist.
func (s *Server) handleDataHealth(w http.ResponseWriter, r *http.Request) {
	if s.healthToken != nil && subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Health-Token")), s.healthToken) != 1 {
		s.handleNotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	now := s.now()
	if !s.season.In(now.In(s.loc)) {
		_, _ = w.Write([]byte("ok (off-season)\n"))
		return
	}
	var problems []string
	for _, res := range s.cat.Resorts {
		snap := s.store.Snapshot(res.ID)
		if snap == nil || now.Sub(snap.Fetched) > status.StaleAfter {
			problems = append(problems, "stale "+res.ID)
		}
	}
	for _, r := range s.cat.Routes {
		snap := s.store.Snapshot(r.Resort)
		if snap == nil {
			continue
		}
		if n := status.Unmatched(status.Evaluate(r, snap, now)); len(n) > 0 {
			problems = append(problems, "unmatched "+r.ID+": "+strings.Join(n, ", "))
		}
	}
	if len(problems) > 0 {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(strings.Join(problems, "\n") + "\n"))
		return
	}
	_, _ = w.Write([]byte("ok\n"))
}

func (s *Server) handleFavicon(w http.ResponseWriter, r *http.Request) {
	a, ok := s.static["favicon.svg"]
	if !ok {
		s.handleNotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", a.ctype)
	w.Header().Set("Cache-Control", "public, max-age=604800")
	_, _ = w.Write(a.body)
}

func (s *Server) handleNotFound(w http.ResponseWriter, r *http.Request) {
	s.renderError(w, r, http.StatusNotFound)
}

func (s *Server) renderError(w http.ResponseWriter, r *http.Request, code int) {
	lang := s.lang(r)
	p := &page{tr: s.tr, Lang: lang, Static: s.staticPrefix, Version: s.version, HeadScript: headScriptHTML, History: s.history}
	p.ErrorKey = "err.404"
	if code >= 500 {
		p.ErrorKey = "err.500"
	}
	var buf bytes.Buffer
	if err := s.tmpl.ExecuteTemplate(&buf, "error.html", p); err != nil {
		http.Error(w, http.StatusText(code), code)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_, _ = w.Write(buf.Bytes())
}
