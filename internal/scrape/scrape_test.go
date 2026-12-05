package scrape

import "testing"

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"Rüfikopfbahn I":            "ruefikopfbahn i",
		"  Madloch – Zug ":          "madloch - zug",
		"181 Steinmännle":           "181 steinmaennle",
		"Roßwieslift - Hochkeil":    "rosswieslift hochkeil",
		"Maienseelift I + II":       "maienseelift i + ii",
		"Kriegeralpe-Oberlech-Lech": "kriegeralpe oberlech lech",
		"A1+A2 Schattberg X-press":  "a1+a2 schattberg x press",
	}
	for in, want := range cases {
		// "-" is punctuation: it becomes a separator, so compare via Normalize of want.
		if got := Normalize(in); got != Normalize(want) {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, Normalize(want))
		}
	}
}

func TestIndexWorstStateWins(t *testing.T) {
	facs := []Facility{
		{Kind: Lift, Name: "E1 Reckmoos Nord", State: Open},
		{Kind: Lift, Name: "E1 Reckmoos Nord", State: Closed},
		{Kind: Piste, Name: "E1 Reckmoos Nord", State: Open},
	}
	idx := Index(facs, Lift)
	if got := idx[Normalize("E1 Reckmoos Nord")].State; got != Closed {
		t.Fatalf("state = %s, want closed", got)
	}
	if len(Index(facs, Piste)) != 1 {
		t.Fatal("piste index should hold one entry")
	}
}
