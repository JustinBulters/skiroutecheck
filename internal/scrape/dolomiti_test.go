package scrape

import (
	"os"
	"strings"
	"testing"
)

func TestParseDolomitiFixture(t *testing.T) {
	b, err := os.ReadFile("testdata/dolomiti/lifts.html")
	if err != nil {
		t.Fatal(err)
	}
	facs, err := ParseDolomiti(b)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("lifts=%d", len(facs))
	if len(facs) < 150 {
		t.Fatalf("too few lifts: %d", len(facs))
	}
	idx := Index(facs, Lift)
	for _, n := range []string{"Selva - Dantercepies: Dantercepies I", "Arabba: Porta Vescovo", "Corvara: Boé", "Campitello Col Rodella: Campitello - Col Rodella"} {
		if _, ok := idx[Normalize(n)]; !ok {
			t.Errorf("%q missing", n)
		}
	}
	for _, f := range facs {
		if f.Kind != Lift {
			t.Errorf("%q: kind %s", f.Name, f.Kind)
		}
		if f.State == Unknown {
			t.Errorf("unknown state for %q", f.Name)
		}
	}
}

func TestParseDolomitiInline(t *testing.T) {
	const page = `<div class="row gx-3"><div class="col state"><span data-bs-title="opened"></span></div>
<div class="col name"><div><b>Gondola</b></div></div></div>
<div class="row row-caption gx-3"><div class="col">Arabba</div></div>
<div class="row gx-3"><div class="col state"><div class="row"><div class="col-auto"><span class="icon-check text-success" data-bs-title="opened"></span></div><div class="col"><b>1</b></div></div></div>
<div class="col number"><b>1</b></div><div class="col type"><span class="icon-large-cablecar"></span></div>
<div class="col name"><div class="d-flex"><div><b>Porta Vescovo</b> Cable car</div></div></div></div>
<div class="row gx-3"><div class="col state"><span class="icon-cross text-danger" data-bs-title="closed"></span></div>
<div class="col name"><div><b>Mesola</b> Chairlift 4</div></div></div>
<div class="row row-caption gx-3"><div class="col">La Villa</div></div>
<div class="row gx-3"><div class="col state"><span data-bs-title="something new"></span></div>
<div class="col name"><div><b>Bamby</b> Chairlift 6</div></div></div>`
	facs, err := ParseDolomiti([]byte(page))
	if err != nil {
		t.Fatal(err)
	}
	want := []Facility{
		{Lift, "Arabba: Porta Vescovo", Open},
		{Lift, "Arabba: Mesola", Closed},
		{Lift, "La Villa: Bamby", Unknown},
	}
	if len(facs) != len(want) {
		t.Fatalf("got %v", facs)
	}
	for i := range want {
		if facs[i] != want[i] {
			t.Errorf("%d: got %v want %v", i, facs[i], want[i])
		}
	}
	if _, err := ParseDolomiti([]byte("<html></html>")); err == nil || !strings.Contains(err.Error(), "dolomiti") {
		t.Error("expected error for empty page")
	}
}
