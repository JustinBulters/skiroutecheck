package scrape

import (
	"os"
	"testing"
)

func loadArlberg(t *testing.T, file string, kind Kind) map[string]Facility {
	t.Helper()
	b, err := os.ReadFile("testdata/arlberg/" + file)
	if err != nil {
		t.Fatal(err)
	}
	facs, err := ParseArlberg(b, kind)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s: %d facilities", file, len(facs))
	if kind == Lift && len(facs) <= 50 || kind == Piste && len(facs) <= 100 {
		t.Fatalf("%s: too few facilities: %d", file, len(facs))
	}
	return Index(facs, kind)
}

func TestParseArlbergFixtures(t *testing.T) {
	lifts := loadArlberg(t, "lifts.json", Lift)
	for _, n := range []string{"Rüfikopfbahn I", "Flexenbahn", "Riffelbahn I", "Zürserseebahn", "Dorfbahn Warth"} {
		f, ok := lifts[Normalize(n)]
		if !ok {
			t.Errorf("lift %q not found", n)
			continue
		}
		if f.State == Unknown {
			t.Errorf("lift %q has unknown state", n)
		}
	}
	pistes := loadArlberg(t, "slopes.json", Piste)
	for _, n := range []string{"181 Steinmännle", "185 Schüttboden-Zürs", "200 Kriegeralpe-Oberlech-Lech", "170 Madloch - Zug"} {
		if _, ok := pistes[Normalize(n)]; !ok {
			t.Errorf("piste %q not found", n)
		}
	}
}

func TestParseArlbergSample(t *testing.T) {
	const body = `{"success":true,"html":"<table><thead><tr><th id=\"liveInfoTable-name\">Lift</th></tr></thead><tbody>` +
		`<tr><td headers=\"liveInfoTable-name\"><b>Flexenbahn</b></td><td headers=\"liveInfoTable-state\"><div><span class=\"live-info__status \"></span> open</div></td></tr>` +
		`<tr><td headers=\"liveInfoTable-name\"><b>Zugerbergbahn</b></td><td headers=\"liveInfoTable-state\"><div><span class=\"live-info__status live-info__status--closed\"></span> closed</div></td></tr>` +
		`<tr><td headers=\"liveInfoTable-name\"><b>Seekopfbahn</b></td><td headers=\"liveInfoTable-state\"><div><span class=\"live-info__status live-info__status--warning\"></span> Unknown</div></td></tr>` +
		`<tr><td headers=\"liveInfoTable-name\"><b>Mystery</b></td><td headers=\"liveInfoTable-state\"><div><span class=\"live-info__status \"></span> ???</div></td></tr>` +
		`</tbody></table>"}`
	facs, err := ParseArlberg([]byte(body), Lift)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]State{"Flexenbahn": Open, "Zugerbergbahn": Closed, "Seekopfbahn": Limited, "Mystery": Unknown}
	if len(facs) != len(want) {
		t.Fatalf("got %d facilities: %+v", len(facs), facs)
	}
	for _, f := range facs {
		if f.Kind != Lift || want[f.Name] != f.State {
			t.Errorf("%+v, want state %q", f, want[f.Name])
		}
	}
}

func TestParseArlbergErrors(t *testing.T) {
	for name, body := range map[string]string{
		"failure": `{"success":false,"html":""}`,
		"empty":   `{"success":true,"html":"<table></table>"}`,
		"garbage": `not json`,
	} {
		if _, err := ParseArlberg([]byte(body), Lift); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}
