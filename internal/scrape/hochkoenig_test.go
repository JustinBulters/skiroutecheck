package scrape

import (
	"os"
	"testing"
)

func TestParseHochkoenigFixture(t *testing.T) {
	b, err := os.ReadFile("testdata/hochkoenig/status.html")
	if err != nil {
		t.Fatal(err)
	}
	facs, err := ParseHochkoenig(b)
	if err != nil {
		t.Fatal(err)
	}
	lifts, pistes := Index(facs, Lift), Index(facs, Piste)
	if len(lifts) < 30 || len(pistes) < 50 {
		t.Fatalf("lifts=%d pistes=%d", len(lifts), len(pistes))
	}
	for _, n := range []string{"Schönangerbahn", "Übungslift Hintermoos", "Roßwieslift - Hochkeil", "Wastlhöhelift", "Bürglalmbahn"} {
		if _, ok := lifts[Normalize(n)]; !ok {
			t.Errorf("lift %q missing", n)
		}
	}
	if f := lifts[Normalize("Natrunbahn")]; f.State != Open {
		t.Errorf("Natrunbahn state = %q", f.State)
	}
	if f := lifts[Normalize("Natrunlift")]; f.State != Closed {
		t.Errorf("Natrunlift state = %q", f.State)
	}
	if _, ok := pistes[Normalize("30 Hintermoosabfahrt")]; !ok {
		t.Error("piste 30 Hintermoosabfahrt missing")
	}
}

func TestParseHochkoenigInline(t *testing.T) {
	page := `<html><body>
<mski-core-liftstate><template is="component-data"><script type="application/json">{"items":[{"title":"Sinalcobahn","state":"1"},{"title":"Karlift","state":"2"},{"title":"X","state":"9"}]}</script></template></mski-core-liftstate>
<mski-core-piststate><template is="component-data"><script type="application/json">{"items":[{"title":" 30 Hintermoosabfahrt","state":"1"}]}</script></template></mski-core-piststate>
</body></html>`
	facs, err := ParseHochkoenig([]byte(page))
	if err != nil {
		t.Fatal(err)
	}
	want := []Facility{
		{Lift, "Sinalcobahn", Open}, {Lift, "Karlift", Closed}, {Lift, "X", Unknown},
		{Piste, "30 Hintermoosabfahrt", Open},
	}
	if len(facs) != len(want) {
		t.Fatalf("got %v", facs)
	}
	for i := range want {
		if facs[i] != want[i] {
			t.Errorf("%d: got %v want %v", i, facs[i], want[i])
		}
	}
}

func TestParseHochkoenigLatin1(t *testing.T) {
	page := []byte("<mski-core-liftstate><template><script type=\"application/json\">{\"items\":[{\"title\":\"Sch\xf6nangerbahn\",\"state\":\"1\"}]}</script></template></mski-core-liftstate>")
	facs, err := ParseHochkoenig(page)
	if err != nil || len(facs) != 1 || facs[0].Name != "Schönangerbahn" {
		t.Fatalf("got %v, %v", facs, err)
	}
}

func TestParseHochkoenigEmpty(t *testing.T) {
	if _, err := ParseHochkoenig([]byte("<html></html>")); err == nil {
		t.Fatal("expected error")
	}
}

func TestParseHochkoenigToursFixture(t *testing.T) {
	b, err := os.ReadFile("testdata/hochkoenig/elements.json")
	if err != nil {
		t.Fatal(err)
	}
	facs, err := ParseHochkoenigTours(b)
	if err != nil {
		t.Fatal(err)
	}
	tours := Index(facs, Tour)
	for _, n := range []string{"Königstour gelb (Maria Alm nach Mühlbach)", "Königstour orange (Mühlbach nach Maria Alm)"} {
		if f, ok := tours[Normalize(n)]; !ok || f.State != Open {
			t.Errorf("%q = %+v, %v", n, f, ok)
		}
	}
	for _, f := range facs {
		if f.Kind != Tour {
			t.Errorf("non-tour facility %+v", f)
		}
	}
}

func TestParseHochkoenigToursInline(t *testing.T) {
	b := []byte(`[{"title":"Natrunbahn","state":1},{"title":"Königstour gelb (Maria Alm nach Mühlbach)","state":2},{"title":"Königstour orange","state":1},{"title":"Königstour x","state":0}]`)
	facs, err := ParseHochkoenigTours(b)
	if err != nil {
		t.Fatal(err)
	}
	want := []Facility{
		{Tour, "Königstour gelb (Maria Alm nach Mühlbach)", Closed},
		{Tour, "Königstour orange", Open},
		{Tour, "Königstour x", Unknown},
	}
	if len(facs) != len(want) {
		t.Fatalf("got %v", facs)
	}
	for i := range want {
		if facs[i] != want[i] {
			t.Errorf("%d: got %v want %v", i, facs[i], want[i])
		}
	}
	if _, err := ParseHochkoenigTours([]byte(`[{"title":"Natrunbahn","state":1}]`)); err == nil {
		t.Error("want error without any Königstour")
	}
	if _, err := ParseHochkoenigTours([]byte(`<html>`)); err == nil {
		t.Error("want error on non-JSON")
	}
}
