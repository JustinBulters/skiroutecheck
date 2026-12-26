# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [Unreleased]

### Security
- A weekly GitHub Actions job (`go update`) looks for a new Go patch release, updates `go.mod` and the pinned build image together, runs the tests and opens a pull request. Dependabot does not update the Go version in `go.mod`.

## [1.4.0] - 2026-12-26

### Added
- Optional routes: a step of a circuit can have optional lifts/pistes with the same start and end, taken from the official maps. They are always shown in the line diagram. When the official line is closed and an optional route is open, the circuit stays green, the card says "open via an optional route" and the diagram marks which one to take.
- Runs a resort only suggests on top of a circuit (3 Vallées: Téléphone, Combe Saulire) are shown as "Extra" and never count.
- `/history`: per route, when the circuit (or a direction) opened or closed and which lifts and pistes changed. The last 14 days, or the whole season for one route. Only checks between 09:30 and 15:30 are compared, so the normal evening closing does not show up. Nothing links to the page. Recording starts with this version and is kept in `/data/history.json`.

### Changed
- The Challenge: only the lifts decide the light, because the resort leaves the choice of pistes to the skier ("The choice of slopes between lift rides is entirely up to you", fieberbrunn.com). Closed pistes are still shown.
- Resort data is fetched every 30 minutes instead of every 2 hours (default of `FETCH_INTERVAL`). A compose file that sets `FETCH_INTERVAL: "2h"` keeps the old interval until you change it.
- `/healthz/data` also reports optional routes that no longer match the resort's data.

### Security
- Updated Go to 1.27.5 and `golang.org/x/net` to 0.65.0, which fix four vulnerabilities in Go's HTTP and JSON code (GO-2026-7038, GO-2026-7049, GO-2026-7051, GO-2026-7052). The Docker build image is pinned to the matching Go 1.27.5 version.

## [1.3.2] - 2026-12-06

### Fixed
- Clients that send `Accept-Encoding: gzip;q=0.8` (any q-value starting with 0) now get the gzipped page; before, they got it uncompressed.
- A piste matched on its number alone now always picks the same resort entry (an exact number first, then the first "<number> …" name in sorted order) instead of depending on map order.

### Changed
- Code cleanup: removed unused fetch bookkeeping from `cache.json`, an unused catalog lookup and an unused route field; one helper for piste labels; the scheduler no longer reaches into the store's lock; the demo fixtures load from a table.

## [1.3.1] - 2026-12-06

### Changed
- Piste numbers are easier to read: the orange skiroute diamond has dark figures, and the blue and red discs are darker in dark mode (white figures now at least 4.5:1).
- On wide screens, an open route's figures and buttons stay in view while you scroll through a long diagram.
- The length/vertical column on the route rows has a fixed width, so names and status lines wrap the same way on every row.

## [1.3.0] - 2026-12-06

### Changed
- Königstour: each direction now follows Hochkönig's own status for that direction (the yellow and orange lines on the official map, `ski.hochkoenig.at` GetElements.api). The resort can mark a direction open while single pistes on the line are closed, because skiers take a detour; the card then says so above the diagram. When the resort's status is missing, the direction falls back to requiring every lift and piste open, and `/healthz/data` reports it.

## [1.2.0] - 2026-12-05

### Security
- The scraper only follows HTTPS redirects that stay on the resort's own site, and refuses to connect to private, loopback, link-local and other non-public addresses.
- The page is rendered and compressed at most once every 30 seconds per language instead of on every request, and nothing is compressed per request any more.
- Optional `HEALTH_TOKEN`: when set, `/healthz/data` needs a matching `X-Health-Token` header and answers 404 otherwise. The HAProxy example can also limit it to the monitor's IP.
- Map tooltips show OpenStreetMap names as plain text, never as HTML.
- Failed requests (403, 404, 405, 5xx) are logged with method, path, status, duration and user agent. Client IP addresses are never logged.
- Deployment examples: the Compose file pins the image by version and digest and publishes the port on loopback only; the HAProxy example enables the rate limit and redirects HTTP to HTTPS. GitHub Releases now list the image digest.

## [1.1.0] - 2026-12-05

### Added
- Route maps for The Challenge, Königstour and Sellaronda now draw the pistes between the lifts, so the whole circuit reads as one line. Piste lines come from OpenStreetMap (ODbL, via Overpass, December 2026), picked along the official piste numbers where the route lists them.

### Changed
- Opening a map scrolls it into view when it would otherwise open below the screen.
- The route stands out on the map: white casing under thicker route lines, a muted base map and a fainter piste overlay. Lifts on the map stay dark in dark mode.
- Development builds put a content hash in the static URL (`/static/dev-<hash>/`), so browsers pick up changed assets.

## [1.0.0] - 2026-12-05

### Added
- Sellaronda (Dolomiti Superski): orange (clockwise) and green (counterclockwise) direction, every lift from the official Dolomiti Superski Sellaronda map 2026/27. Status from the Val Gardena open-lifts page, which covers all four Sellaronda valleys (dolomitisuperski.com blocks automated requests).
- 3 Vallées Challenge: the official Les 3 Vallées itinerary for good skiers ("entre amis et bons skieurs"), lifts and pistes, status from les3vallees.com.
- Length and vertical metres are optional: a route without official figures shows none.

### Changed
- Königstour: lifts and pistes now follow the yellow and orange Königstour lines on the official Hochkönig map (map.hochkoenig.at) instead of our own compilation. The orange route skis past the Wastlhöhe lift instead of riding it.

## [0.3.0] - 2026-12-05

### Added
- The Challenge: the pistes per lift from the official list (saalbach.com / fieberbrunn.com). Saalbach lists pistes by number only; route items may now be a piste number without a name.
- `/healthz/data` for uptime monitors: 503 in season when a resort's data is stale or a route item no longer matches the resort's site.
- Weekly CI job that checks every route against the live resort sites (December to April).
- A GitHub Release for every version tag, with its changelog entry.
- Tests for route loading/validation, the `SEASON` setting, and that CHANGELOG.md and the footer history list the same versions.

### Changed
- Repository rules: `main` cannot be force-pushed or deleted; release tags can only be created by an admin and cannot be moved or deleted.

## [0.2.0] - 2026-12-05

### Changed
- Run of Fame follows the official Ski Arlberg RUN of FAME leaflet: north route (St. Anton → Warth) and south route (Warth → St. Anton), every lift and piste in order. The circuit is green only when both directions are open (new route option `all_variants`).
- Run of Fame map line redrawn for both directions; official route map linked.
- A step with alternatives shows every item of each alternative ("Riffelbahn II + 16 Riffelscharte of Riffelbahn I + 14 Riffel I").

### Security
- GitHub Actions pinned to commit SHAs, CI tools pinned to versions, checkouts without persisted credentials.
- Base images pinned by digest.
- The published image is scanned with Trivy as well.

## [0.1.2] - 2026-12-05

### Added
- CI publishes a multi-arch image (amd64, arm64) to ghcr.io on every version tag, after tests and the Trivy scan.

### Changed
- Dockerfile cross-compiles instead of building under emulation.
- Compose example pulls the published image; building from source is a commented alternative.

## [0.1.1] - 2026-12-05

### Fixed
- Dark mode: the black piste marker was drawn light grey; it is now black with a light rim.
- CI: Trivy action tag, gitleaks permission on pull requests, actions moved to Node 24.

### Changed
- Compose example: no CPU limit (not supported on some NAS kernels).

## [0.1.0] - 2026-12-05

First release.

### Added

- Status page for four ski circuits: Der Weisse Ring and Run of Fame (Ski Arlberg), The Challenge (Skicircus Saalbach Hinterglemm Leogang Fieberbrunn), and Königstour (Hochkönig).
- Green, red and grey status per route, based on the lifts and pistes each route needs. Grey when the data is older than 6 hours.
- Route cards with a line diagram of the lifts and pistes, and a lazily loaded map.
- Dutch, English and German, chosen from the `Accept-Language` header.
- Light and dark theme.
- Works without JavaScript.
- Cookie-free operation. Preferences are stored in `localStorage` only.
- Not indexed by search engines: `robots.txt`, `X-Robots-Tag` and bot blocking.
- Resort data fetched every 2 hours and cached in memory and in `cache.json`.
- Docker image (distroless, non-root, read-only filesystem) and example compose file.
