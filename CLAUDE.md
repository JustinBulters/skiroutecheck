# skiroutecheck

One light, cookie-free status page that shows whether six ski circuits are fully skiable today:

| Route | Resort | Status source |
|---|---|---|
| Run of Fame | Ski Arlberg | skiarlberg.at live-info (POST `/table/lifts`, `/table/slopes`, JSON wrapping an HTML table) |
| Der Weisse Ring | Ski Arlberg | same as above |
| The Challenge | Skicircus Saalbach Hinterglemm Leogang Fieberbrunn | saalbach.com live-info (server-rendered HTML) |
| Königstour | Hochkönig | hochkoenig.at lift-und-pistenstatus (embedded JSON, ISO-8859-1) + official map GetElements.api for the per-direction tour status |
| Sellaronda | Dolomiti Superski | valgardena.it open-lifts (server-rendered HTML, all four Sellaronda valleys; dolomitisuperski.com is behind a Cloudflare bot wall) |
| 3 Vallées Challenge | Les 3 Vallées | les3vallees.com live (server-rendered HTML) |

A route is **green** only when every required lift **and** piste is open or replaced by an open **optional route** (the card then says so), otherwise **red**.
**Grey** means the data is more than 6 hours old.

## Stack
- Go, standard library only (+ `golang.org/x/net/html`). Server-rendered `html/template`, works without JS.
- Data is fetched every 30 minutes (`FETCH_INTERVAL`), cached in memory and in `/data/cache.json`.
- Docker image: distroless, non-root, read-only filesystem.

## Hard rules
- **No cookies.** Language and theme preferences live in `localStorage` only. The status page is `/`, the history page `/history`; the server picks the language from `Accept-Language`.
- **Not findable.** `robots.txt` disallows all crawlers, every response sends `X-Robots-Tag: noindex…`, and known bots get a 403.
- **`/history` stays hidden (user's choice, Dec 2026).** Anyone who types the URL may see it, but nothing on the site links to it or mentions it: not the main page, not `robots.txt`, not `changelog.json` (shown in every footer). `CHANGELOG.md` may.
- **No private info in the repo.** The real domain, NAS IP, paths and HAProxy config go in gitignored local files only. Docs use `skiroutecheck.example.com` and `192.0.2.x`.
- **Security.** No `Server` header, a strict CSP, outbound URLs compiled into the binary, scraped text always escaped, and generic error pages.
- **Light.** The page must stay under 20 KB gzipped without the map. Leaflet loads only when a route card is opened.
- **Design must not look AI-generated.** See "Design" below.
- Version number shown lower-right on every page; keep `CHANGELOG.md` updated.

## Design
The page is modelled on a lift-station lamp board and Austrian piste signage.
- **Signature element:** each expanded route is drawn as a line diagram. Lifts are stations with a status lamp, and pistes are the segments between them, shown with their number in a marker coloured by difficulty (blue, red or black).
- **Fonts:** Barlow Condensed for route names and figures, system UI font for body text. No Inter, no monospace labels, no all-caps eyebrow labels.
- **Colours:** cold overcast-snow background and slate ink. Lamp green, lamp red and rock grey carry meaning only. Dark mode is a night-valley blue.
- **Avoid:** gradients, glass effects, shadowed rounded cards, emoji, decorative numbering, and arrows appended to links.
- **Copy:** short, plain and native per language ("Madlochbahn dicht", "Alles open").

## Layout
- `mockup/` — the approved static design mockup (reference only, not served).
- `cmd/skiroutecheck/` — main program: env config, scheduler, HTTP server, `healthcheck` subcommand, `DEMO_DIR` fixture mode.
- `internal/scrape/` — one scraper per resort (`arlberg.go`, `saalbach.go`, `hochkoenig.go`, `dolomiti.go`, `les3vallees.go`) plus pure `Parse*` functions; recorded fixtures in `testdata/`.
- `internal/routes/data/` — `resorts.json` and `route-*.json` (embedded). Each route has variants; a variant is a list of steps; a step is open when ANY alternative is fully open; an alternative lists lifts/pistes that must ALL be open. A step can have `options` (optional routes that replace it when closed, with an optional `note`) or be `extra` (shown, never counts); a route can have `free_pistes` (only lifts decide). Unknown JSON fields are rejected.
- `internal/status/` — `Evaluate` (green/red/grey), `Match` (name matching, piste number fallback), `Store` (cache.json), `Scheduler`. `match_<resort>_test.go` guards that route names still exist in the resort fixtures.
- `internal/status/history.go` — `History` (history.json): what changed per route between two checks. `internal/web/history.go` + `templates/history.html` show it; `cmd/skiroutecheck/demo_history.go` invents a history for `DEMO_DIR`.
- `internal/web/` — handlers, `templates/`, `i18n/{nl,en,de}.json`, `static/` (app.css, app.js, map.js, leaflet/, fonts/, geo/), `changelog.json` (shown in the footer).

## Working on it
- Go 1.27 is installed at `C:\Program Files\Go\bin` (not on the Bash PATH; prefix `export PATH="/c/Program Files/Go/bin:$PATH"`).
- Preview with real recorded data: `.claude/launch.json` config `demo` (runs `bin/skiroutecheck.exe` with `DEMO_DIR=internal/scrape/testdata`, port 8090). Rebuild first: `go build -o bin/skiroutecheck.exe ./cmd/skiroutecheck`.
- Before committing: `gofmt -l .`, `go vet ./...`, `go test ./...`, staticcheck, gosec, govulncheck (same as CI).
- i18n: every key must exist in all three files (startup fails otherwise). Plural rules (`.zero`, `.one`, `.all`) are implemented twice — `internal/web/i18n.go` and `static/app.js` — keep them identical.
- Adding a release: bump `internal/web/changelog.json` and `CHANGELOG.md`, then push an annotated tag `vX.Y.Z`; CI builds and publishes the image (the version comes from the tag).
- Refreshing fixtures: re-record with curl (generic UA, few requests), then run the match tests; a failing match test means a resort renamed a lift.

## Deployment (generic)
Docker Compose, port `8089:8080`, a `./data` volume, behind a TLS-terminating reverse proxy (HAProxy). See `compose.example.yml` and `deploy/haproxy.example.cfg`.
- CI publishes `ghcr.io/justinbulters/skiroutecheck` (amd64 + arm64) on every `v*` tag, after test + Trivy; the host runs `docker compose pull && docker compose up -d`. While the repo is private the package is private too: the host needs `docker login ghcr.io` once with a `read:packages` token. Build attestations only run when the repo is public.
- A local deploy script lives in `.claude/` (gitignored).
- Some NAS kernels have no CFS quota or PIDs cgroup: `cpus` is refused, `pids_limit` is ignored with a warning.

## Behaviour notes
- A route with several variants is green when at least one variant is fully open (Königstour: yellow/orange direction), or, with `"all_variants": true`, only when every variant is open (Run of Fame: north + south together make the 85 km circuit). The card shows a lamp per direction.
- Outside 08:00–17:00 Vienna time the page adds a note that the lifts are closed for the day; lights keep today's last status.
- History compares only checks between 09:30 and 15:30 Vienna time, the first of a day with the last of the day before, so the evening closing is never a change (user's choice). Both checks are evaluated with today's route files, so a release that edits a route makes no fake openings. A lift that is missing or unknown in one check is not a change (`align` fills it in by the resort's own name, never by piste number: numbers repeat within a resort). A resort, lift or piste that was away for more than 7 days starts over. One season is kept; it is dropped at the first check of the next one.
- "Open since" on a history card comes from the stored state per route: an exact time only when a check saw the light flip, else "since at least". An unreadable history.json is moved to `history.json.bad-<time>`, never overwritten.
- The history card shows the last daytime state, so in the evening it can differ from the main page.
- Off-season (`SEASON`, default 11-20..04-30) shows a "season closed" message and skips fetching.
- Visitor IPs are not logged.
- `/healthz` = process alive (Docker, HAProxy). `/healthz/data` = 503 in season when data is >6 h old or a route item no longer matches (for Uptime Kuma); with `HEALTH_TOKEN` set it needs a matching `X-Health-Token` header, else 404. Both bypass the bot block.
- Weekly `live check` workflow (Mon, Dec–Apr) runs `TestLiveMatch` (`SKIROUTECHECK_LIVE=1`) against the real resort sites. GitHub disables scheduled workflows after 60 days without repo activity; re-enable it in the Actions tab if needed.
- Weekly `go update` workflow (Fri, all year, `.github/scripts/update-go.sh`) opens one PR per new Go patch release, updating `go.mod` and the Dockerfile digest together: Dependabot doesn't bump the `go` line, and its image-only PR fails govulncheck. The Dockerfile tag (`golang:1.27-alpine`) decides the release line; moving to a new line stays manual. Needs the repo setting "Allow GitHub Actions to create and approve pull requests". CI on that PR starts after "Approve workflows to run". Same 60-day rule as the live check.
- Repo rules: `main` can't be force-pushed or deleted; `v*` tags can only be created by an admin and never moved or deleted (a tag is production within an hour via the `latest` image). Secret scanning + push protection are on.

- Optional routes (the user asked for this, Dec 2026): always shown in the diagram; when one is needed the light stays green, the sub line and the variant note say so, and the row is marked "go this way". Only add an option when an official map shows the same start and end. `VariantStatus.Replaced` = closed items an option replaces, `Skipped` = closed pistes under `free_pistes`, `Problems` = what really keeps the variant closed.

## Known open items
- Optional routes and their source: Weisse Ring 181→180, 125→123, 170→172 and Run of Fame 180→181, 304+269→270 (RUN of FAME leaflet map; 270 runs on to the Steffisalp-Express valley station in Warth). The Challenge 3→2, 160→155 or 156+166, 153a→152, 81→80+82, 52/51→50, 1b→1 (Saalbach piste map 2026/27; 153 is NOT an option for 160, it starts above the Panorama 6er). Königstour 19→10a, 3+1a→1+1, 14→14a+Skiweg, 30→Sinalcobahn downhill (line endpoints in GetElements.api; that the gondola takes skiers down is an assumption). 3 Vallées Grand Couloir→Couloir Tournier (itinerary text), Mauduit 1-3→Chamois 1+2, Rhodos, Doron (read from the itinerary map). Sellaronda: none.
- Run of Fame follows the official Ski Arlberg RUN of FAME leaflet (winter 2025/26, press materials asset id 2372): north route 13 lifts + 20 pistes, south route 14 lifts + 16 pistes. We add the Riffelbahn I/II lift to the north start (needed to reach route 16 / piste 14), and treat 170/172 Madloch-Zug as either-or. Re-check the leaflet each season.
- Königstour (Hochkönig) lifts and pistes are derived from the yellow/orange Königstour lines on the official interactive map (map.hochkoenig.at, data from `ski.hochkoenig.at/.../GetElements.api`, Dec 2026): items whose drawn geometry lies along the tour line, lifts only when the line runs bottom to top. Re-check each season.
- Königstour open/closed per direction comes from the resort itself: the variant's `official` field names the map's tour line ("Königstour gelb (...)", "Königstour orange (...)"), scraped as a `tour` facility. The user chose this (Dec 2026) because the resort counts a direction open with detours around closed pistes (e.g. 13, 14b, 3). Lifts/pistes are still shown; a note explains the mismatch. Missing tour status → strict fallback + `/healthz/data` 503.
- The Challenge: 26 lift steps + pistes per lift from the official list (saalbach.com, fieberbrunn.com "Lifts & slopes", Dec 2026). Saalbach publishes pistes by number only, so those items have a number and no name (allowed for pistes). E1 appears twice in the official order (alone and as E1+E2); kept, counted once. Only the lifts decide the light (`free_pistes`): fieberbrunn.com says "The choice of slopes between lift rides is entirely up to you". The resort contradicts itself on whether the challenge counts when a lift is closed; we require every lift.
- Sellaronda: lifts only, from the legend of the official DSS Sellaronda map 2026/27 (orange 16 lifts, green 18). Piz Setëur 2 (green) is not on valgardena.it and isn't checked. The map's «Senoner» is valgardena.it's "Plan de Gralba" ski lift (47). Scraped names are "<area>: <lift>" because numbers and names repeat across valleys. Default rule: green when one direction is open. Re-check the map each season.
- 3 Vallées Challenge: Les 3 Vallées has no signposted circuit; this is its published expert itinerary (les3vallees.com "an itinerary to challenge your friends" + PDF "entre amis et bons skieurs"), with the Couloir Tournier as an option for the Grand Couloir and Téléphone/Combe Saulire as extras (the text's "Saulire" run is assumed to be the feed's "Combe Saulire"). The order of Forêt/Bouc Blanc is inferred. French green pistes are shown as blue (lamp green carries status only). Scraped names are "<valley>: <name>"; feed spellings are odd (trailing dots, caps, "Cote Brune"), so items pin them in `match`. No map yet (Overpass was at capacity). The user chose this over the unofficial Snowplaza "Grand Tour" (Dec 2026).
- Weisse Ring uses ski route 170 (172 is a separate route with the same name).
- Arlberg `--warning` and Saalbach limited states count as not open. Saalbach "limited" labels are guessed (not seen in fixtures yet).
