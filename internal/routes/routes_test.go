package routes

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestLoadEmbedded(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Resorts) != 5 || len(c.Routes) != 6 {
		t.Fatalf("got %d resorts, %d routes", len(c.Resorts), len(c.Routes))
	}
	for i := 1; i < len(c.Routes); i++ {
		if c.Routes[i-1].Order > c.Routes[i].Order {
			t.Error("routes not sorted by order")
		}
	}
}

const resortsJSON = `[{"id":"a","name":"A","short_name":"A","status_url":"https://a.example","order":1}]`

func loadRoute(t *testing.T, route string) error {
	t.Helper()
	_, err := load(fstest.MapFS{
		"data/resorts.json": {Data: []byte(resortsJSON)},
		"data/route-x.json": {Data: []byte(route)},
	})
	return err
}

// A variant made only of suggestions would always be green.
func TestValidateOnlyExtraSteps(t *testing.T) {
	err := loadRoute(t, `{"id":"x","name":"X","resort":"a","official_url":"https://a.example/x","variants":[{"id":"m","steps":[
		{"extra":true,"any":[[{"kind":"lift","name":"L1"}]]}]}]}`)
	if err == nil || !strings.Contains(err.Error(), "only extra steps") {
		t.Fatalf("got %v", err)
	}
}

func TestValidate(t *testing.T) {
	ok := `{"id":"x","name":"X","resort":"a","official_url":"https://a.example/x","variants":[{"id":"m","steps":[
		{"any":[[{"kind":"lift","name":"L1"}]]},
		{"any":[[{"kind":"piste","name":"","number":"3","level":"red"}]]}]}]}`
	if err := loadRoute(t, ok); err != nil {
		t.Fatalf("valid route rejected (number-only piste must be allowed): %v", err)
	}
	for name, c := range map[string]struct{ from, to, want string }{
		"unknown field":    {`"resort":"a"`, `"resort":"a","colour":"red"`, "unknown field"},
		"http url":         {`https://a.example/x`, `http://a.example/x`, "https"},
		"unknown resort":   {`"resort":"a"`, `"resort":"b"`, "unknown resort"},
		"unnamed lift":     {`"name":"L1"`, `"name":""`, "without name"},
		"unnumbered piste": {`"number":"3",`, ``, "without name"},
		"bad kind":         {`"kind":"lift"`, `"kind":"gondola"`, "kind"},
		"empty option":     {`{"any":[[{"kind":"lift"`, `{"options":[{"items":[]}],"any":[[{"kind":"lift"`, "empty alternative"},
		"bad option item":  {`{"any":[[{"kind":"lift"`, `{"options":[{"items":[{"kind":"lift","name":""}]}],"any":[[{"kind":"lift"`, "without name"},
		"extra + option":   {`{"any":[[{"kind":"lift"`, `{"extra":true,"options":[{"items":[{"kind":"lift","name":"O"}]}],"any":[[{"kind":"lift"`, "extra step"},
	} {
		bad := strings.Replace(ok, c.from, c.to, 1)
		if bad == ok {
			t.Fatalf("%s: replacement did not apply", name)
		}
		if err := loadRoute(t, bad); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want error containing %q", name, err, c.want)
		}
	}
}
