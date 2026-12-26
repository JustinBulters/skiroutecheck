# skiroutecheck

skiroutecheck is a small status page that shows whether six ski circuits are fully open today. It is a single page with no cookies and no tracking.

The circuits are:

- **Der Weisse Ring** and **Run of Fame** (Ski Arlberg)
- **The Challenge** (Skicircus Saalbach Hinterglemm Leogang Fieberbrunn)
- **Königstour** (Hochkönig)
- **Sellaronda** (Dolomiti Superski)
- **3 Vallées Challenge** (Les 3 Vallées)

Each circuit has a light:

- **Green** means you can ski the whole route: every lift and piste it needs is open, or an optional route replaces the closed part (the card then says which one). For a route with two directions, green means at least one direction is fully open.
- **Red** means the route is not fully open.
- **Grey** means the data is older than 6 hours, or has never been fetched.

This is a status summary, not a guarantee. Check the official resort sites before you go.

## Features

- Available in Dutch, English and German. The language is picked from the browser's `Accept-Language` header.
- Light and dark theme. The choice is stored in `localStorage`.
- No cookies. Nothing is stored on the visitor's device except the theme and language preference.
- Works without JavaScript. Scripts only add the language and theme switches and the map.
- Page weight under 20 KB gzipped, without the map.
- The map (Leaflet) loads only when a route card is opened.
- Not indexed by search engines. `robots.txt` disallows crawlers, every response carries `X-Robots-Tag: noindex`, and known bots receive a 403.

## How it works

The server fetches the public live-status pages of the resorts every 30 minutes. It parses the lift and piste status from each page, compares it with the lifts and pistes each route needs, and caches the result in memory and in `/data/cache.json`. Requests are answered from the cache, so the resort sites are not hit per visitor.

`/history` lists per route when it opened or closed and which lifts and pistes changed. The changes of the current season are kept in `/data/history.json`.

Every value taken from a resort page is HTML-escaped before it is shown.

## Run locally

You need Go (see `go.mod` for the version).

```sh
go run ./cmd/skiroutecheck
```

Then open http://localhost:8080.

The program reads these environment variables. All of them are optional.

| Variable | Default | Meaning |
|---|---|---|
| `LISTEN_ADDR` | `:8080` | Address and port to listen on |
| `DATA_DIR` | `./data` | Directory for `cache.json` and `history.json` (back up the latter: past changes can't be fetched again) |
| `FETCH_INTERVAL` | `30m` | How often the resort pages are fetched (Go duration) |
| `SEASON` | `11-20..04-30` | Yearly window in which fetching is active, as `MM-DD..MM-DD` |
| `USER_AGENT_CONTACT` | this repository's URL | URL added to the User-Agent of outgoing requests, so resorts know who is asking |
| `HEALTH_TOKEN` | (empty) | Optional. When set, `/healthz/data` requires the header `X-Health-Token: <token>` and answers `404` without it. `/healthz` stays public |
| `DEMO_DIR` | (empty) | Development only: serve the recorded fixtures from this directory (e.g. `internal/scrape/testdata`) instead of fetching |

## Run with Docker

CI publishes a multi-arch image (linux/amd64, linux/arm64) to `ghcr.io/justinbulters/skiroutecheck` for every version tag, after the tests and the Trivy scan pass. Tags: `latest`, `x.y` and `x.y.z` (for example `0.3` and `0.3.0`). Each version tag also gets a GitHub Release with its changelog entry.

```sh
cp compose.example.yml compose.yml
mkdir -p data && sudo chown 65532:65532 data
docker compose pull && docker compose up -d
```

To build from source instead, swap the `image:` line for the commented `build:` block in the compose file.

The example compose file pins the image by version and digest, publishes the container's port 8080 on host port 8089 on loopback only (bind the LAN IP that faces your proxy if it runs on another host, see the comments in the file), and mounts a volume for `/data`. The container image is distroless, runs as a non-root user, and has a read-only root filesystem.

The service speaks plain HTTP. Put it behind a reverse proxy that terminates TLS. An example HAProxy configuration is in `deploy/haproxy.example.cfg`. Use your own domain in place of `skiroutecheck.example.com`.

The image tag `latest` always points at the newest release, so an updater such as Watchtower can keep the container current.

### Monitoring

- `/healthz` answers `ok` while the server runs. Use it for Docker and the reverse proxy.
- `/healthz/data` is for an uptime monitor such as Uptime Kuma. In season it returns `503` with the reason when a resort's data is more than 6 hours old (`stale arlberg`), or when a route's lift or piste no longer appears on the resort's site (`unmatched the-challenge: 212`), which usually means it was renamed. Off-season it always returns `ok`. The response names routes and lifts, so restrict it: set `HEALTH_TOKEN` and send it as the `X-Health-Token` header from the monitor (Uptime Kuma: Headers `{"X-Health-Token": "…"}`), or allow only the monitor's IP in the reverse proxy (see `deploy/haproxy.example.cfg`).
- A weekly GitHub Actions job (`live check`, Mondays from December to April) fetches the three resort sites and runs the same name check, so a renamed lift fails a CI run and GitHub notifies you.

## Adding a route

Each route is a JSON file in `internal/routes/data/`, named `route-<id>.json`. The resorts are defined in `resorts.json` in the same directory.

A route has one or more variants (for example the two directions of the Königstour). A variant is an ordered list of steps. A step is satisfied when any one of its alternatives is open, and an alternative lists the lifts and pistes that must all be open.

When you add or change a route:

1. Add the JSON file. Unknown fields are rejected at startup, so typos show up immediately.
2. Add a match test in `internal/status/` (see `match_arlberg_test.go`) that parses the resort's fixture from `internal/scrape/testdata/` and checks that every lift and piste of the route is found.
3. Run `go test ./...`.

## Data sources and disclaimer

skiroutecheck is an unofficial project. It is not affiliated with, endorsed by, or connected to Ski Arlberg, Skicircus Saalbach Hinterglemm Leogang Fieberbrunn, Hochkönig, Dolomiti Superski, Val Gardena, Les 3 Vallées, or any other ski area. The status comes from the resorts' public websites and may be delayed, incomplete, or wrong. Always check the official status and route information before you ski a circuit.

The Run of Fame list follows the official Ski Arlberg leaflet (both directions, lifts and pistes). The Königstour follows the Königstour lines on the official Hochkönig map (map.hochkoenig.at); whether each direction is open comes from the resort's own status for that line, which can count a direction open while a single piste is closed. The Sellaronda follows the official Dolomiti Superski Sellaronda map; its status comes from the Val Gardena open-lifts page. Les 3 Vallées has no signposted circuit: the 3 Vallées Challenge is the resort's published itinerary for good skiers. Check the current route with the resort.

Map data is from OpenStreetMap contributors. The full list of data and asset sources is in [THIRD_PARTY.md](THIRD_PARTY.md).

## Security

To report a vulnerability, see [SECURITY.md](SECURITY.md). Please do not open a public issue for security problems.

## License

MIT. See [LICENSE](LICENSE). Third-party components and their licences are listed in [THIRD_PARTY.md](THIRD_PARTY.md).
