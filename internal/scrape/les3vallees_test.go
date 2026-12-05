package scrape

import (
	"os"
	"strings"
	"testing"
)

func TestParseLes3ValleesFixture(t *testing.T) {
	b, err := os.ReadFile("testdata/les3vallees/lifts.html")
	if err != nil {
		t.Fatal(err)
	}
	facs, err := ParseLes3Vallees(b)
	if err != nil {
		t.Fatal(err)
	}
	lifts, pistes := 0, 0
	for _, f := range facs {
		switch f.Kind {
		case Lift:
			lifts++
		case Piste:
			pistes++
		default:
			t.Errorf("%q: kind %s", f.Name, f.Kind)
		}
		if f.State == Unknown {
			t.Errorf("unknown state for %q", f.Name)
		}
	}
	t.Logf("lifts=%d pistes=%d", lifts, pistes)
	if lifts < 150 || pistes < 350 {
		t.Fatalf("too few facilities: lifts=%d pistes=%d", lifts, pistes)
	}
	liftIdx := Index(facs, Lift)
	for _, n := range []string{"Val Thorens - Orelle: Cime Caron", "Courchevel Valley: Verdons.", "Meribel Valley: Saulire 1", "Les Menuires - Saint-Martin: POINTE DE LA MASSE"} {
		if _, ok := liftIdx[Normalize(n)]; !ok {
			t.Errorf("lift %q missing", n)
		}
	}
	if _, ok := Index(facs, Piste)[Normalize("Courchevel Valley: Eclipse")]; !ok {
		t.Error("piste Courchevel Valley: Eclipse missing")
	}
}

func TestParseLes3ValleesInline(t *testing.T) {
	const page = `<span class="prl__state-action-name">3 Vallées links</span>
<span class="prl__state-table-sub-label-name">Link</span>
<span class="prl__state-action-name"> Meribel Valley </span>
<span class="prl__state-table-action-name"><svg></svg> Lifts </span>
<div class="prl__state-track-item"><p><span class="prl__state-track-label-container"><span>Saulire   1</span></span></p>
<p class="prl__state-track-tag"><span class="tag tag--success">Opened</span></p></div>
<div class="prl__state-track-item"><p><span class="prl__state-track-label-container"><span>Loze</span></span></p>
<p class="prl__state-track-tag"><span class="tag tag--error">Closed</span></p></div>
<span class="prl__state-table-action-name"><svg></svg>Alpine ski slopes</span>
<div class="prl__state-track-item"><p><span class="prl__state-track-label-container"><span>Loze</span></span></p>
<p class="prl__state-track-tag"><span class="tag tag--warning">Forecast</span></p></div>
<div class="prl__state-track-item"><p><span class="prl__state-track-label-container"><span>Blanchot</span></span></p>
<p class="prl__state-track-tag"><span class="tag tag--disabled">Closed (off season)</span></p></div>
<div class="prl__state-track-item"><p><span class="prl__state-track-label-container"><span>Coqs</span></span></p>
<p class="prl__state-track-tag"><span class="tag tag--new">Something</span></p></div>
<span class="prl__state-table-action-name"><svg></svg>Fun zones</span>
<div class="prl__state-track-item"><p><span class="prl__state-track-label-container"><span>Snowpark</span></span></p>
<p class="prl__state-track-tag"><span class="tag tag--success">Opened</span></p></div>
<span class="prl__state-action-name">Courchevel Valley</span>
<span class="prl__state-table-action-name">Sledding trails</span>
<div class="prl__state-track-item"><p><span class="prl__state-track-label-container"><span>Luge</span></span></p>
<p class="prl__state-track-tag"><span class="tag tag--success">Opened</span></p></div>`
	facs, err := ParseLes3Vallees([]byte(page))
	if err != nil {
		t.Fatal(err)
	}
	want := []Facility{
		{Lift, "Meribel Valley: Saulire 1", Open},
		{Lift, "Meribel Valley: Loze", Closed},
		{Piste, "Meribel Valley: Loze", Closed},
		{Piste, "Meribel Valley: Blanchot", Closed},
		{Piste, "Meribel Valley: Coqs", Unknown},
	}
	if len(facs) != len(want) {
		t.Fatalf("got %v", facs)
	}
	for i := range want {
		if facs[i] != want[i] {
			t.Errorf("%d: got %v want %v", i, facs[i], want[i])
		}
	}
	if _, err := ParseLes3Vallees([]byte("<html></html>")); err == nil || !strings.Contains(err.Error(), "les3vallees") {
		t.Error("expected error for empty page")
	}
}
