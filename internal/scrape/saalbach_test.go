package scrape

import (
	"os"
	"strings"
	"testing"
)

func TestParseSaalbachFixture(t *testing.T) {
	b, err := os.ReadFile("testdata/saalbach/lifts.html")
	if err != nil {
		t.Fatal(err)
	}
	facs, err := ParseSaalbach(b)
	if err != nil {
		t.Fatal(err)
	}
	var lifts, pistes int
	for _, f := range facs {
		if f.Kind == Lift {
			lifts++
		} else {
			pistes++
		}
	}
	t.Logf("lifts=%d pistes=%d", lifts, pistes)
	if lifts < 40 || pistes < 100 {
		t.Fatalf("too few: lifts=%d pistes=%d", lifts, pistes)
	}
	if _, ok := Index(facs, Lift)[Normalize("D2 Hasenauer 8er")]; !ok {
		t.Error("D2 Hasenauer 8er missing")
	}
	for _, f := range facs {
		if f.State == Unknown {
			t.Errorf("unknown state for %q", f.Name)
		}
	}
}

func TestParseSaalbachInline(t *testing.T) {
	const page = `<div id="lifte"><div class="info-row fz20"><div class="row">
<div class="col-xs-2"><span class="icon state state-open" aria-label="operating"></span></div>
<div class="col-xs-10"><span class="fz16 mr10">D2</span>Hasenauer 8er</div></div></div>
<div class="info-row fz20"><div class="row">
<div class="col-xs-2"><span class="icon state state-close" aria-label="closed"></span></div>
<div class="col-xs-10"><span class="fz16 mr10">A1</span>Schattberg X-press</div></div></div></div>
<div id="pisten"><div class="info-row fz20"><div class="row">
<div class="col-xs-4"><span class="icon state state-open" aria-label="operating"></span></div>
<div class="col-xs-8"><span class="fz16 mr10">86a</span></div></div></div></div>`
	facs, err := ParseSaalbach([]byte(page))
	if err != nil {
		t.Fatal(err)
	}
	want := []Facility{
		{Lift, "D2 Hasenauer 8er", Open},
		{Lift, "A1 Schattberg X-press", Closed},
		{Piste, "86a", Open},
	}
	if len(facs) != len(want) {
		t.Fatalf("got %v", facs)
	}
	for i := range want {
		if facs[i] != want[i] {
			t.Errorf("%d: got %v want %v", i, facs[i], want[i])
		}
	}
	if _, err := ParseSaalbach([]byte("<html></html>")); err == nil || !strings.Contains(err.Error(), "saalbach") {
		t.Error("expected error for empty page")
	}
}
