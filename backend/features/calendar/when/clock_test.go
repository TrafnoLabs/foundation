package when

import (
	"testing"
	"time"
)

func TestClock(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	nine := DefaultWorkingHours("America/Chicago")
	off := nine
	off.Off = []string{"2026-12-25"}
	on := func(s string) Turn { return Turn{At: s, On: true} }
	stop := func(s string) Turn { return Turn{At: s} }
	for name, c := range map[string]struct {
		turns   []Turn
		hours   *WorkingHours
		minutes float64
		now     string
		at      string
		spent   float64
		running bool
	}{
		// Friday 4 PM in Chicago: an hour that day, the second on Monday
		"over a weekend":        {[]Turn{on("2026-12-04T22:00:00Z")}, &nine, 120, "2026-12-04T22:30:00Z", "2026-12-07T16:00:00Z", 30, true},
		"started at night":      {[]Turn{on("2026-12-02T05:00:00Z")}, &nine, 60, "2026-12-02T05:10:00Z", "2026-12-02T16:00:00Z", 0, true},
		"over a holiday":        {[]Turn{on("2026-12-24T22:00:00Z")}, &off, 120, "2026-12-24T22:00:00Z", "2026-12-28T16:00:00Z", 0, true},
		"around the clock":      {[]Turn{on("2026-12-04T22:00:00Z")}, nil, 120, "2026-12-04T23:00:00Z", "2026-12-05T00:00:00Z", 60, true},
		"stopped before it":     {[]Turn{on("2026-12-02T15:00:00Z"), stop("2026-12-02T15:30:00Z")}, &nine, 60, "2026-12-03T15:00:00Z", "", 30, false},
		"stopped after it":      {[]Turn{on("2026-12-02T15:00:00Z"), stop("2026-12-02T17:00:00Z")}, &nine, 60, "2026-12-03T15:00:00Z", "2026-12-02T16:00:00Z", 120, false},
		"goes on where it left": {[]Turn{stop("2026-12-02T15:30:00Z"), on("2026-12-03T15:00:00Z"), on("2026-12-02T15:00:00Z"), on("2026-12-02T15:10:00Z")}, &nine, 60, "2026-12-03T15:10:00Z", "2026-12-03T15:30:00Z", 40, true},
		"no hour worked":        {[]Turn{on("2026-12-02T15:00:00Z")}, &WorkingHours{Zone: "UTC"}, 60, "2026-12-03T15:00:00Z", "", 0, true},
		"never started":         {nil, &nine, 60, "2026-12-03T15:00:00Z", "", 0, false},
		// The clocks change on March 8 in Chicago: 9 AM is an hour earlier in UTC
		"over daylight saving": {[]Turn{on("2026-03-06T22:00:00Z")}, &nine, 120, "2026-03-06T22:00:00Z", "2026-03-09T15:00:00Z", 0, true},
	} {
		got, err := Clock(c.turns, c.hours, map[string]float64{"m": c.minutes}, at(c.now))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got.At["m"] != c.at || got.Spent != c.spent || got.Running != c.running {
			t.Errorf("%s: got %+v, want %s, %g minutes, running %v", name, got, c.at, c.spent, c.running)
		}
	}
	two, err := Clock([]Turn{on("2026-12-02T15:00:00Z")}, &nine, map[string]float64{"due": 60, "warn": 30, "same": 30}, at("2026-12-02T15:00:00Z"))
	if err != nil || two.At["warn"] != "2026-12-02T15:30:00Z" || two.At["same"] != two.At["warn"] || two.At["due"] != "2026-12-02T16:00:00Z" {
		t.Errorf("two marks: %+v %v", two, err)
	}
	if _, err := Clock([]Turn{on("soon")}, nil, nil, time.Now()); err == nil {
		t.Error("a turn without a time was taken")
	}
	if _, err := Clock(nil, nil, map[string]float64{"m": -1}, time.Now()); err == nil {
		t.Error("a mark before the start was taken")
	}
}
