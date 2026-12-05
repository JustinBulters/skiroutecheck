/* Route map: Leaflet + OpenTopoMap + OpenSnowMap pistes. Tile hosts must match tileHosts in server.go. */
window.skiMap = function (el, url, level) {
  'use strict';
  return fetch(url, { credentials: 'omit' }).then(function (r) {
    if (!r.ok) throw new Error('geojson ' + r.status);
    return r.json();
  }).then(function (data) {
    var cs = getComputedStyle(document.documentElement);
    var col = function (n, d) { return cs.getPropertyValue(n).trim() || d; };
    var pc = {
      blue: col('--p-blue', '#2160b6'), red: col('--p-red', '#c8202f'),
      black: col('--p-black', '#15191d'), route: col('--p-route', '#e8891c')
    };
    var ink = col('--ink', '#18232d');
    if (el.offsetHeight < 120) el.style.height = '360px';
    var map = L.map(el, { scrollWheelZoom: false, zoomSnap: 0.5, attributionControl: false });
    L.control.attribution({ prefix: '<a href="https://leafletjs.com">Leaflet</a>' }).addTo(map);
    var tile = { referrerPolicy: 'strict-origin', crossOrigin: false };
    L.tileLayer('https://{s}.tile.opentopomap.org/{z}/{x}/{y}.png', L.extend({
      subdomains: 'abc', maxZoom: 17,
      attribution: 'Map data: &copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> contributors, SRTM | Style: &copy; <a href="https://opentopomap.org">OpenTopoMap</a> (<a href="https://creativecommons.org/licenses/by-sa/3.0/">CC-BY-SA</a>)'
    }, tile)).addTo(map);
    L.tileLayer('https://tiles.opensnowmap.org/pistes/{z}/{x}/{y}.png', L.extend({
      maxZoom: 18, opacity: 0.8,
      attribution: 'Pistes: <a href="https://www.opensnowmap.org">OpenSnowMap.org</a>'
    }, tile)).addTo(map);

    var layer = L.geoJSON(data, {
      style: function (f) {
        var p = f.properties || {};
        if (p.kind === 'lift') {
          return { color: ink, weight: 2.5, opacity: 0.95, dashArray: (p.variant === 'orange' || p.variant === 'south') ? '6 4' : null };
        }
        return { color: pc[p.level] || pc[level] || pc.route, weight: 5, opacity: 0.9, lineCap: 'round' };
      },
      onEachFeature: function (f, l) {
        if (f.properties && f.properties.name) l.bindTooltip(f.properties.name, { sticky: true });
      }
    }).addTo(map);

    map.fitBounds(layer.getBounds(), { padding: [16, 16] });
    // Wheel zoom only after the user has clicked/tapped the map, so page scrolling is not hijacked.
    map.once('click focus', function () { map.scrollWheelZoom.enable(); });
    setTimeout(function () { map.invalidateSize(); map.fitBounds(layer.getBounds(), { padding: [16, 16] }); }, 50);
  });
};
