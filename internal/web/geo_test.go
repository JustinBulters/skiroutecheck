package web

import (
	"encoding/json"
	"io/fs"
	"strings"
	"testing"
)

// Feature names come from OpenStreetMap. map.js renders them as text, but
// markup in the bundled data is a sign of a bad import: keep it out.
func TestGeoJSONNamesArePlainText(t *testing.T) {
	files, err := fs.Glob(staticFS, "static/geo/*.geojson")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no geojson files found")
	}
	for _, p := range files {
		b, err := staticFS.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var fc struct {
			Features []struct {
				Properties map[string]any `json:"properties"`
			} `json:"features"`
		}
		if err := json.Unmarshal(b, &fc); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		for i, f := range fc.Features {
			n, ok := f.Properties["name"]
			if !ok || n == nil {
				continue
			}
			s, ok := n.(string)
			if !ok {
				t.Errorf("%s feature %d: name is %T, not a string", p, i, n)
				continue
			}
			if strings.ContainsAny(s, "<>&") {
				t.Errorf("%s feature %d: name %q contains <, > or &", p, i, s)
			}
		}
	}
}
