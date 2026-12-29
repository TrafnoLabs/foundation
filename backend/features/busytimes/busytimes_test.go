package busytimes

import (
	"slices"
	"testing"
)

// Times that overlap or meet are one, whole days apart from times, and what
// takes no time is nothing.
func TestJoin(t *testing.T) {
	at := func(from, to string) Block {
		return Block{Start: "2027-01-05T" + from + ":00Z", End: "2027-01-05T" + to + ":00Z"}
	}
	day := func(from, to string) Block {
		return Block{Start: from + "T00:00:00Z", End: to + "T00:00:00Z", AllDay: true}
	}
	for name, c := range map[string]struct{ in, want []Block }{
		"none":     {nil, []Block{}},
		"overlap":  {[]Block{at("10:00", "11:00"), at("09:00", "10:30")}, []Block{at("09:00", "11:00")}},
		"meet":     {[]Block{at("09:00", "10:00"), at("10:00", "11:00")}, []Block{at("09:00", "11:00")}},
		"within":   {[]Block{at("09:00", "12:00"), at("10:00", "11:00")}, []Block{at("09:00", "12:00")}},
		"apart":    {[]Block{at("12:00", "13:00"), at("09:00", "10:00"), at("09:00", "10:00")}, []Block{at("09:00", "10:00"), at("12:00", "13:00")}},
		"no time":  {[]Block{at("09:00", "09:00")}, []Block{}},
		"all days": {[]Block{day("2027-01-05", "2027-01-06"), at("09:00", "10:00"), day("2027-01-06", "2027-01-07")}, []Block{day("2027-01-05", "2027-01-07"), at("09:00", "10:00")}},
	} {
		if got := Join(c.in); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v", name, got)
		}
	}
}
