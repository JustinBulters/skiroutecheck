# Third-party notices

skiroutecheck uses the following third-party software, data and assets.

## Go modules

- **golang.org/x/net** (BSD-3-Clause). Used for HTML parsing. Copyright The Go Authors. License: https://go.dev/LICENSE

## Front-end assets

- **Leaflet 1.9.4** (BSD-2-Clause). Vendored in `internal/web/static/leaflet`, used for the route map. Copyright Vladimir Agafonkin and contributors. License: https://github.com/Leaflet/Leaflet/blob/main/LICENSE
- **Barlow Condensed** font (SIL Open Font License 1.1). Included in `internal/web/static/fonts`. Copyright The Barlow Project Authors. License: https://openfontlicense.org

## Map data and tiles

- **OpenStreetMap** data is © OpenStreetMap contributors, licensed under the Open Database License (ODbL) 1.0. The route geometry in `internal/web/static/geo` is derived from OpenStreetMap and is therefore also subject to the ODbL. Details: https://www.openstreetmap.org/copyright
- **OpenTopoMap** tiles are licensed under CC-BY-SA. Map tiles are loaded from the OpenTopoMap servers in the browser. Details: https://opentopomap.org
- **OpenSnowMap** piste overlay is loaded from the OpenSnowMap servers in the browser. Details: https://opensnowmap.org

## Status data

Lift and piste status is taken from the public websites of the resorts Ski Arlberg, Skicircus Saalbach Hinterglemm Leogang Fieberbrunn, Hochkönig, Val Gardena (for the Sellaronda valleys of Dolomiti Superski) and Les 3 Vallées. Route definitions follow the resorts' official maps and itineraries (Hochkönig map, Dolomiti Superski Sellaronda map, Les 3 Vallées itinerary). All rights to this content belong to the respective resorts. It is used for personal, informational purposes only. skiroutecheck is not affiliated with these resorts.
