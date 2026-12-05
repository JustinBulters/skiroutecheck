package main

import (
	"testing"
	"time"

	"github.com/JustinBulters/skiroutecheck/internal/status"
)

func TestParseSeason(t *testing.T) {
	got, err := parseSeason("11-20..04-30")
	if err != nil || got != status.DefaultSeason {
		t.Fatalf("got %+v, %v", got, err)
	}
	for _, bad := range []string{"", "11-20", "11-20..04", "13-01..04-30", "11-00..04-30", "aa-bb..04-30", "11-20..04-30..05-01"} {
		if _, err := parseSeason(bad); err == nil {
			t.Errorf("parseSeason(%q) accepted", bad)
		}
	}
}

func TestSeasonIn(t *testing.T) {
	se := status.DefaultSeason // wraps over new year
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 12, 0, 0, 0, time.UTC) }
	for _, c := range []struct {
		t    time.Time
		want bool
	}{
		{day(11, 19), false}, {day(11, 20), true}, {day(1, 1), true}, {day(4, 30), true}, {day(5, 1), false}, {day(7, 15), false},
	} {
		if got := se.In(c.t); got != c.want {
			t.Errorf("In(%s) = %v, want %v", c.t.Format("01-02"), got, c.want)
		}
	}
	summer := status.Season{StartMonth: 6, StartDay: 1, EndMonth: 9, EndDay: 30} // no wrap
	if !summer.In(day(7, 1)) || summer.In(day(10, 1)) {
		t.Error("non-wrapping season wrong")
	}
}
