package when

import (
	"slices"
	"testing"
	"time"
)

func dates(t *testing.T, h Holiday, from, to string) []string {
	t.Helper()
	f, err := ParseDate(from)
	if err != nil {
		t.Fatal(err)
	}
	u, err := ParseDate(to)
	if err != nil {
		t.Fatal(err)
	}
	days, err := Holidays([]Holiday{h}, f, u)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, d := range days {
		out = append(out, d.Date)
	}
	return out
}

func TestEaster(t *testing.T) {
	for _, want := range []string{"2000-04-23", "2008-03-23", "2024-03-31", "2025-04-20", "2026-04-05", "2027-03-28", "2038-04-25"} {
		d, _ := ParseDate(want)
		if got := Easter(d.Year()).Format(DateLayout); got != want {
			t.Errorf("Easter %d is %s, not %s", d.Year(), got, want)
		}
	}
}

func TestHolidays(t *testing.T) {
	for _, c := range []struct {
		name     string
		h        Holiday
		from, to string
		want     []string
	}{
		{"once", Holiday{Date: "2027-01-04"}, "2026-01-01", "2030-01-01", []string{"2027-01-04"}},
		{"once, several days, cut by the window", Holiday{Date: "2026-12-24", Days: 9}, "2026-12-30", "2027-06-01", []string{"2026-12-30", "2026-12-31", "2027-01-01"}},
		{"the window's ends count", Holiday{Date: "2026-07-01", Repeats: "yearly"}, "2027-07-01", "2028-07-01", []string{"2027-07-01", "2028-07-01"}},
		{"never before its first year", Holiday{Date: "2027-07-01", Repeats: "yearly"}, "2025-01-01", "2028-12-31", []string{"2027-07-01", "2028-07-01"}},
		{"February 29", Holiday{Date: "2028-02-29", Repeats: "yearly"}, "2028-01-01", "2032-12-31", []string{"2028-02-29", "2029-02-28", "2030-02-28", "2031-02-28", "2032-02-29"}},
		{"Thanksgiving", Holiday{Date: "2026-11-26", Repeats: "weekday"}, "2026-01-01", "2028-12-31", []string{"2026-11-26", "2027-11-25", "2028-11-23"}},
		{"Labor Day", Holiday{Date: "2026-09-07", Repeats: "weekday"}, "2026-01-01", "2028-12-31", []string{"2026-09-07", "2027-09-06", "2028-09-04"}},
		{"a fifth Friday is the last", Holiday{Date: "2027-01-29", Repeats: "weekday"}, "2027-01-01", "2028-12-31", []string{"2027-01-29", "2028-01-28"}},
		{"Memorial Day", Holiday{Date: "2026-05-25", Repeats: "lastWeekday"}, "2026-01-01", "2028-12-31", []string{"2026-05-25", "2027-05-31", "2028-05-29"}},
		{"Good Friday", Holiday{Date: "2026-04-03", Repeats: "easter"}, "2026-01-01", "2028-12-31", []string{"2026-04-03", "2027-03-26", "2028-04-14"}},
		{"Whit Monday", Holiday{Date: "2026-05-25", Repeats: "easter"}, "2027-01-01", "2027-12-31", []string{"2027-05-17"}},
		{"the Fourth on the nearest weekday", Holiday{Date: "2026-07-04", Repeats: "yearly", Observed: "nearest"}, "2026-01-01", "2028-12-31", []string{"2026-07-03", "2027-07-05", "2028-07-04"}},
		{"New Year's Day kept the year before", Holiday{Date: "2027-01-01", Repeats: "yearly", Observed: "nearest"}, "2027-12-01", "2027-12-31", []string{"2027-12-31"}},
		{"the Monday after", Holiday{Date: "2026-12-26", Repeats: "yearly", Observed: "monday"}, "2026-01-01", "2027-12-31", []string{"2026-12-28", "2027-12-27"}},
		{"a week over New Year", Holiday{Date: "2025-12-30", Days: 4, Repeats: "yearly", Observed: "nearest"}, "2028-01-01", "2028-02-01", []string{"2028-01-01", "2028-01-02"}},
	} {
		if got := dates(t, c.h, c.from, c.to); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, not %v", c.name, got, c.want)
		}
	}
	f, _ := ParseDate("2026-07-01")
	days, err := Holidays([]Holiday{{ID: "b", Name: "Zed", Date: "2026-07-03"}, {ID: "a", Name: "Independence Day", Date: "2026-07-04", Observed: "nearest"}}, f, f.AddDate(0, 1, 0))
	if err != nil || len(days) != 2 || days[0] != (HolidayDay{Date: "2026-07-03", Name: "Independence Day", Holiday: "a", Moved: "2026-07-04"}) {
		t.Errorf("%v %+v", err, days)
	}
	if _, err := Holidays([]Holiday{{Name: "Bad", Date: "soon"}}, f, f); err == nil {
		t.Error("a date that is none was taken")
	}
}

// A day off is off from the person's own midnight to midnight.
func TestWorkingHoursOff(t *testing.T) {
	w := Window{From: time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)}
	wh := DefaultWorkingHours("Pacific/Auckland") // Friday 25 starts on Thursday in UTC
	wh.Off = []string{"2026-12-25"}
	got, err := wh.Within(w)
	if err != nil {
		t.Fatal(err)
	}
	for _, iv := range got {
		if iv.Start.In(mustZone(t, "Pacific/Auckland")).Format(DateLayout) == "2026-12-25" {
			t.Errorf("works on the 25th: %+v", iv)
		}
	}
	all, _ := DefaultWorkingHours("Pacific/Auckland").Within(w)
	if len(all) != len(got)+1 {
		t.Errorf("%d spans with the day off, %d without", len(got), len(all))
	}
	// Days off are kept by somebody whose hours are not known
	slots, err := FreeSlots(SlotArgs{People: []Person{{ID: "1", Hours: WorkingHours{Off: []string{"2026-12-24", "2026-12-25"}}}}, Duration: time.Hour, Window: w, Count: 1})
	if err != nil || len(slots) != 1 || slots[0].Start[:10] != "2026-12-28" {
		t.Errorf("%v %+v", err, slots)
	}
	open, err := OpenSlots(OpenArgs{People: []Person{{ID: "1", Hours: WorkingHours{Off: []string{"2026-12-24", "2026-12-25"}}}}, Duration: time.Hour, Window: w, Count: 1})
	if err != nil || len(open) != 1 || open[0].Start[:10] != "2026-12-28" {
		t.Errorf("%v %+v", err, open)
	}
}

func mustZone(t *testing.T, z string) *time.Location {
	t.Helper()
	loc, err := Location(z)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}
