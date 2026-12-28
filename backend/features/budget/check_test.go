package budget

import (
	"strings"
	"testing"
)

func TestChecks(t *testing.T) {
	job := Income{ID: "job", Name: "Job", Kind: Hourly, Rate: "50", Every: "twoWeeks", Start: "2027-01-04", PayLag: 5}
	with := func(f func(*Income)) Income { i := job; f(&i); return i }
	rent := Line{ID: "rent", Name: "Rent", Kind: Bill, Amount: "1200", Every: "month", Start: "2027-01-01"}
	line := func(f func(*Line)) Line { l := rent; f(&l); return l }
	for name, c := range map[string]struct {
		err error
		why string
	}{
		"income":               {CheckIncome(job), ""},
		"income later":         {CheckIncome(with(func(i *Income) { i.From = "2030-01-01"; i.Until = "2030-02-01" })), ""},
		"no name":              {CheckIncome(with(func(i *Income) { i.Name = " " })), "needs a name"},
		"no start":             {CheckIncome(with(func(i *Income) { i.Start = "" })), "pay periods begins"},
		"once without a day":   {CheckIncome(Income{Name: "Gift", Kind: Once, Rate: 5}), "which day"},
		"no such period":       {CheckIncome(with(func(i *Income) { i.Every = "often" })), "often"},
		"ends first":           {CheckIncome(with(func(i *Income) { i.From = "2027-02-01"; i.Until = "2027-01-01" })), "ends before"},
		"below zero":           {CheckIncome(with(func(i *Income) { i.Rate = "-1" })), "below zero"},
		"six days":             {CheckIncome(with(func(i *Income) { i.Hours = []any{8, 8, 8, 8, 8, 8} })), "seven"},
		"line":                 {CheckLine(rent), ""},
		"a minus":              {CheckLine(line(func(l *Line) { l.Amount = "-3" })), "without a minus"},
		"no due day":           {CheckLine(line(func(l *Line) { l.Start = "" })), "first due"},
		"not money":            {CheckLine(line(func(l *Line) { l.Amount = "lots" })), "lots"},
		"paycheck":             {CheckPaycheck(job, Paycheck{Period: "2027-01-18", Hours: 72}), ""},
		"paycheck long after":  {CheckPaycheck(job, Paycheck{Period: "2028-01-17", Amount: 1}), ""},
		"no such paycheck":     {CheckPaycheck(job, Paycheck{Period: "2027-01-19", Hours: 72}), "no pay period"},
		"nothing typed":        {CheckPaycheck(job, Paycheck{Period: "2027-01-18"}), "type its hours"},
		"hours of a salary":    {CheckPaycheck(with(func(i *Income) { i.Kind = Fixed }), Paycheck{Period: "2027-01-18", Hours: 1}), "only an hourly"},
		"month":                {CheckMonth(Month{Month: "2027-06", Amount: 0}), ""},
		"no such month":        {CheckMonth(Month{Month: "2027-13", Amount: 0}), "not a month"},
		"day off":              {CheckDayOff(DayOff{Day: "2027-07-05", Hours: 4}), ""},
		"a long day off":       {CheckDayOff(DayOff{Day: "2027-07-05", Hours: 25}), "0 to 24"},
		"a day that never was": {CheckDayOff(DayOff{Day: "2027-02-30"}), "not a day"},
		"plan":                 {CheckPlan(Plan{Currency: "USD", OpeningDay: "2027-01-01"}, "America/Chicago"), ""},
		"no zone":              {CheckPlan(Plan{Currency: "USD", OpeningDay: "2027-01-01"}, "Here"), "time zone"},
		"no currency":          {CheckPlan(Plan{Currency: "$", OpeningDay: "2027-01-01"}, "UTC"), "currency"},
	} {
		got := ""
		if c.err != nil {
			got = c.err.Error()
		}
		if c.why == "" && got != "" || c.why != "" && !strings.Contains(got, c.why) {
			t.Errorf("%s: got %q, want %q", name, got, c.why)
		}
	}
}
