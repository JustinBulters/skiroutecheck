package web

import (
	"embed"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

//go:embed i18n/*.json
var i18nFS embed.FS

// Langs are the supported languages; the first is the fallback.
var Langs = []string{"en", "nl", "de"}

type dict map[string]string

type translator struct {
	dicts map[string]dict
	json  []byte // all dictionaries, served to the client for language switching
}

func loadTranslator() (*translator, error) {
	tr := &translator{dicts: map[string]dict{}}
	for _, l := range Langs {
		b, err := i18nFS.ReadFile("i18n/" + l + ".json")
		if err != nil {
			return nil, err
		}
		var d dict
		if err := json.Unmarshal(b, &d); err != nil {
			return nil, fmt.Errorf("i18n %s: %w", l, err)
		}
		tr.dicts[l] = d
	}
	// Every key of the reference language must exist in all languages.
	for k := range tr.dicts["en"] {
		for _, l := range Langs {
			if _, ok := tr.dicts[l][k]; !ok {
				return nil, fmt.Errorf("i18n %s: missing key %q", l, k)
			}
		}
	}
	b, err := json.Marshal(tr.dicts)
	if err != nil {
		return nil, err
	}
	tr.json = b
	return tr, nil
}

// pick resolves plural/edge variants exactly like app.js does:
// n==0 -> key.zero, n==total -> key.all, n==1 -> key.one, else key.
func (tr *translator) pick(lang, key string, args map[string]any) string {
	d := tr.dicts[lang]
	if d == nil {
		d = tr.dicts["en"]
	}
	if n, ok := asInt(args["n"]); ok {
		var cands []string
		if n == 0 {
			cands = append(cands, key+".zero")
		}
		if t, ok := asInt(args["total"]); ok && n == t {
			cands = append(cands, key+".all")
		}
		if n == 1 {
			cands = append(cands, key+".one")
		}
		for _, c := range cands {
			if s, ok := d[c]; ok {
				return s
			}
		}
	}
	if s, ok := d[key]; ok {
		return s
	}
	return key
}

// T translates key with args into lang.
func (tr *translator) T(lang, key string, args map[string]any) string {
	s := tr.pick(lang, key, args)
	if len(args) == 0 {
		return s
	}
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		s = strings.ReplaceAll(s, "{"+k+"}", fmt.Sprint(args[k]))
	}
	return s
}

func asInt(v any) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, true
	case string:
		n, err := strconv.Atoi(x)
		return n, err == nil
	}
	return 0, false
}

// kv turns ("a", 1, "b", 2) into a map.
func kv(pairs ...any) map[string]any {
	m := make(map[string]any, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		if k, ok := pairs[i].(string); ok {
			m[k] = pairs[i+1]
		}
	}
	return m
}

// negotiate picks a language from an Accept-Language header.
func negotiate(header string) string {
	best, bestQ := "", -1.0
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		tag, q := part, 1.0
		if i := strings.Index(part, ";"); i >= 0 {
			tag = strings.TrimSpace(part[:i])
			if p := strings.TrimSpace(part[i+1:]); strings.HasPrefix(p, "q=") {
				if f, err := strconv.ParseFloat(p[2:], 64); err == nil {
					q = f
				}
			}
		}
		primary := strings.ToLower(strings.SplitN(tag, "-", 2)[0])
		for _, l := range Langs {
			if primary == l && q > bestQ {
				best, bestQ = l, q
			}
		}
	}
	if best == "" {
		return Langs[0]
	}
	return best
}

// formatInt formats n with the thousands separator of lang.
func formatInt(lang string, n int) string {
	s := strconv.Itoa(n)
	sep := "."
	if lang == "en" {
		sep = ","
	}
	var b strings.Builder
	for i, ch := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteString(sep)
		}
		b.WriteRune(ch)
	}
	return b.String()
}
