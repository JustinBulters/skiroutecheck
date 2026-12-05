# Roadmap

## v0.1.0 — first release
- [x] Design mockup approved
- [x] Go server: one page, i18n (nl/en/de), light/dark, security headers, robots blocking
- [x] Scrapers: Ski Arlberg, Saalbach, Hochkönig (with fixtures + tests)
- [x] Route definitions for the 4 routes
- [x] Route GeoJSON + lazy Leaflet map (OpenTopoMap + OpenSnowMap overlay)
- [x] Docker image + compose example, CI (vet, staticcheck, gosec, govulncheck, gitleaks, Trivy)
- [x] First deploy and a live fetch against all three resorts (2026-12-05: 289 / 227 / 93 items, every route item matched)
- [x] Pin GitHub Actions, CI tools and base images by digest/version (Dependabot keeps them current)
- [x] Publish the image to GHCR from CI on version tags (multi-arch), NAS pulls instead of builds
- [x] Run of Fame: official lift + piste list (both directions) from the Ski Arlberg leaflet
- [x] The Challenge: official piste numbers per lift
- [x] Monitoring: /healthz/data, weekly live check, repo rules, secret scanning, GitHub Releases
- [ ] Check the Königstour lift list on the mountain / with the resort

## Next
- Map: "Kaart tonen" should show the map right away, without scrolling. Today it opens at the bottom of a long
  card, far below the button. Idea: put the map full width at the top of the open card (desktop), or right under
  the button with figures + buttons above the line diagram (mobile), and scroll it into view only if needed.
- Königstour: official lift/piste list from the paper piste map (ticket offices); not published online
- Trim the recorded fixtures to the status tables only

## To do (outside the code)
- Uptime Kuma: HTTP monitor on the host's `:8089/healthz/data` (503 = stale data or an unmatched route item)
- Photograph the Königstour paper piste map at a Hochkönig ticket office
- Merge the local HAProxy snippet into the live config (bot deny, rate limit, health check)
- December: check the "live check" workflow still runs; GitHub disables it after 60 days without repo activity

## Ideas for later
- More routes (each needs a new resort scraper; check that a live lift-status page exists first):
  - Sella Ronda (Dolomiti Superski): orange and green direction, fits the two-variant model
  - Zillertal Ski Safari / Zillertal Arena circuit
  - SkiWelt Ski Safari (Wilder Kaiser–Brixental)
  - Kitzbühel Ski Safari
  - Ischgl–Samnaun Silvretta circuit / Smuggler's Route to Samnaun
  - 3 Vallées Grand Tour (official route definition less clear-cut)
  - Zermatt–Cervinia crossing (Matterhorn Ski Paradise, two countries)
- Show the time each lift closes, and warn when the last connecting lift (e.g. the Auenfeldjet) closes soon
- Per-route "partial" view: which part of the circuit is still skiable
- Snow and weather per resort (new snow, temperature, avalanche level)
- Offline support via a tiny service worker (last known status when there's no signal)
- Optional push or Home Assistant sensor (`/api/status.json`, read-only)
- Contact the resorts to ask for official data feeds and permission
- Self-hosted map tiles for the route areas, to remove the external tile dependency
