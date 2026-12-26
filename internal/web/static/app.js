// skiroutecheck — progressive enhancement only; the page works without JS.
// Language and theme preferences live in localStorage (no cookies).
(function () {
  'use strict';
  var d = document.documentElement;
  var base = d.getAttribute('data-static') || '/';
  var dicts = null;

  function store(k, v) { try { localStorage.setItem(k, v); } catch (e) {} }
  function read(k) { try { return localStorage.getItem(k); } catch (e) { return null; } }

  // ---- theme ----
  function isDark() {
    var t = d.getAttribute('data-theme');
    return t === 'dark' || (t !== 'light' && window.matchMedia && matchMedia('(prefers-color-scheme: dark)').matches);
  }

  // ---- i18n (same rules as internal/web/i18n.go) ----
  function pick(dict, key, args) {
    if (args && typeof args.n === 'number') {
      var c = [];
      if (args.n === 0) c.push(key + '.zero');
      if (typeof args.total === 'number' && args.n === args.total) c.push(key + '.all');
      if (args.n === 1) c.push(key + '.one');
      for (var i = 0; i < c.length; i++) if (dict[c[i]] != null) return dict[c[i]];
    }
    return dict[key] != null ? dict[key] : key;
  }
  function t(dict, key, args) {
    var s = pick(dict, key, args);
    if (args) Object.keys(args).forEach(function (k) { s = s.split('{' + k + '}').join(String(args[k])); });
    return s;
  }
  function parse(s) { try { return s ? JSON.parse(s) : null; } catch (e) { return null; } }
  function fmtInt(lang, n) {
    var s = String(n), sep = lang === 'en' ? ',' : '.', out = '';
    for (var i = 0; i < s.length; i++) { if (i > 0 && (s.length - i) % 3 === 0) out += sep; out += s[i]; }
    return out;
  }
  function fmtNum(lang, s) { return lang === 'en' ? s : s.replace('.', ','); }
  function cap(s) { return s.charAt(0).toUpperCase() + s.slice(1); }
  function isoDate(iso) { var p = iso.split('-'); return new Date(+p[0], +p[1] - 1, +p[2]); }

  function loadDicts() {
    if (dicts) return Promise.resolve(dicts);
    return fetch(base + 'i18n.json', { credentials: 'omit' })
      .then(function (r) { if (!r.ok) throw new Error(r.status); return r.json(); })
      .then(function (j) { dicts = j; return j; });
  }

  function apply(lang) {
    return loadDicts().then(function (all) {
      var dict = all[lang];
      if (!dict) return;
      d.lang = lang;
      document.querySelectorAll('[data-t]').forEach(function (el) {
        el.textContent = t(dict, el.getAttribute('data-t'), parse(el.getAttribute('data-a')));
      });
      document.querySelectorAll('[data-t-aria]').forEach(function (el) {
        el.setAttribute('aria-label', t(dict, el.getAttribute('data-t-aria')));
      });
      document.querySelectorAll('[data-tx]').forEach(function (el) {
        var m = parse(el.getAttribute('data-tx'));
        if (m) el.textContent = m[lang] || m.en || el.textContent;
      });
      document.querySelectorAll('[data-n]').forEach(function (el) {
        el.textContent = fmtInt(lang, parseInt(el.getAttribute('data-n'), 10));
      });
      document.querySelectorAll('[data-num]').forEach(function (el) {
        el.textContent = fmtNum(lang, el.getAttribute('data-num'));
      });
      document.querySelectorAll('[data-date]').forEach(function (el) {
        var dt = isoDate(el.getAttribute('data-date'));
        el.textContent = t(dict, 'date', { Day: cap(t(dict, 'day.' + dt.getDay())), d: dt.getDate(), month: t(dict, 'month.' + (dt.getMonth() + 1)) });
      });
      // /history dates and the sentences around them (same rules as dated in
      // internal/web/history.go). The server decides what is today.
      document.querySelectorAll('[data-day]').forEach(function (el) {
        var dt = isoDate(el.getAttribute('data-day'));
        var rel = el.getAttribute('data-day-rel'), key = el.getAttribute('data-since');
        var month = t(dict, 'month.' + (dt.getMonth() + 1));
        var day = rel ? t(dict, 'hist.' + rel) : t(dict, 'hist.date', { day: t(dict, 'day.' + dt.getDay()), d: dt.getDate(), month: month });
        if (el.hasAttribute('data-day-cap')) day = cap(day);
        var args = parse(el.getAttribute('data-a')) || {};
        args.day = day; args.d = dt.getDate(); args.month = month;
        el.textContent = key ? t(dict, key, args) : day;
      });
      document.querySelectorAll('[data-lang]').forEach(function (b) {
        b.setAttribute('aria-pressed', String(b.getAttribute('data-lang') === lang));
      });
    });
  }

  // ---- map (Leaflet is loaded only when someone opens a map) ----
  var leaflet = null;
  function loadLeaflet() {
    if (leaflet) return leaflet;
    leaflet = new Promise(function (resolve, reject) {
      var css = document.createElement('link');
      css.rel = 'stylesheet';
      css.href = base + 'leaflet/leaflet.css';
      document.head.appendChild(css);
      var load = function (src, next) {
        var s = document.createElement('script');
        s.src = src; s.onload = next; s.onerror = reject;
        document.head.appendChild(s);
      };
      load(base + 'leaflet/leaflet.js', function () { load(base + 'map.js', resolve); });
    });
    return leaflet;
  }

  // Bring a just-opened map into view; moves only when it is (partly) off-screen.
  function revealMap(box) {
    var still = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    box.scrollIntoView({ block: 'nearest', behavior: still ? 'auto' : 'smooth' });
  }

  function toggleMap(btn) {
    var body = btn.closest('.body');
    var box = body && body.querySelector('.map');
    if (!box) return;
    var dict = dicts && dicts[d.lang];
    var label = btn.querySelector('[data-t]');
    if (!box.hidden) {
      box.hidden = true;
      if (label) { label.setAttribute('data-t', 'btn.map'); if (dict) label.textContent = t(dict, 'btn.map'); }
      return;
    }
    box.hidden = false;
    if (label) { label.setAttribute('data-t', 'btn.maphide'); if (dict) label.textContent = t(dict, 'btn.maphide'); }
    revealMap(box);
    if (box.getAttribute('data-ready')) return;
    box.setAttribute('data-ready', '1');
    loadDicts().catch(function () {}).then(function () {
      var dd = (dicts && dicts[d.lang]) || {};
      box.innerHTML = '';
      var msg = document.createElement('div');
      msg.className = 'msg';
      msg.textContent = dd['map.loading'] || '…';
      box.appendChild(msg);
      return loadLeaflet().then(function () {
        return window.skiMap(box, base + 'geo/' + btn.getAttribute('data-map'), btn.getAttribute('data-level'));
      }).then(function () {
        if (msg.parentNode) msg.parentNode.removeChild(msg);
      }).catch(function () {
        msg.textContent = dd['map.error'] || 'Map error';
        box.removeAttribute('data-ready');
      });
    });
  }

  function init() {
    var stored = read('lang');
    if (stored && stored !== d.lang && /^(nl|en|de)$/.test(stored)) {
      apply(stored).catch(function () {}).then(function () { d.classList.remove('l10n'); });
    } else {
      d.classList.remove('l10n');
    }

    document.querySelectorAll('[data-lang]').forEach(function (b) {
      b.disabled = false;
      b.addEventListener('click', function () {
        var l = b.getAttribute('data-lang');
        store('lang', l);
        apply(l);
      });
    });

    var themeBtn = document.getElementById('theme');
    if (themeBtn) {
      themeBtn.disabled = false;
      themeBtn.addEventListener('click', function () {
        var next = isDark() ? 'light' : 'dark';
        d.setAttribute('data-theme', next);
        store('theme', next);
      });
    }

    document.querySelectorAll('.js[hidden]').forEach(function (el) { el.hidden = false; });
    document.querySelectorAll('[data-map]').forEach(function (b) {
      b.addEventListener('click', function () { toggleMap(b); });
    });
  }

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init);
  else init();
})();
