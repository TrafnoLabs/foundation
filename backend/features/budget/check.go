package budget

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

var (
	currencyRE = regexp.MustCompile(`^[A-Z]{3}$`)
	monthRE    = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)
)

// CheckPlan tells what is wrong with a plan's own settings, before they are
// kept: one that could not be played forward would show nothing at all.
func CheckPlan(p Plan, zone string) error {
	if !currencyRE.MatchString(p.Currency) {
		return fmt.Errorf("%q is not a currency like USD", p.Currency)
	}
	if _, err := time.LoadLocation(zone); err != nil || zone == "" {
		return fmt.Errorf("%q is not a time zone like America/Chicago", zone)
	}
	if _, err := ParseDay(p.OpeningDay); err != nil {
		return err
	}
	if _, err := newMaker(p).cents(p.Opening); err != nil {
		return fmt.Errorf("what is in the account: %w", err)
	}
	return nil
}

// CheckIncome tells what is wrong with a source of income.
func CheckIncome(inc Income) error {
	if strings.TrimSpace(inc.Name) == "" {
		return errors.New("money coming in needs a name")
	}
	start, err := ParseDay(inc.Start)
	if err != nil {
		if inc.Kind == Once {
			return errors.New("say on which day it comes")
		}
		return errors.New("say when one of its pay periods begins")
	}
	if err := inOrder(inc.From, inc.Until); err != nil {
		return err
	}
	from := start
	if d, err := ParseDay(inc.From); err == nil && d.After(from) {
		from = d
	}
	inc.Name, inc.From, inc.Until = "", "", "" // every kind of period is tried
	_, err = newMaker(Plan{}).incomePaydays(inc, from, from.AddDate(1, 0, 0))
	return err
}

// CheckLine tells what is wrong with a line.
func CheckLine(l Line) error {
	if strings.TrimSpace(l.Name) == "" {
		return errors.New("a line needs a name")
	}
	if err := inOrder(l.Start, l.Until); err != nil {
		return err
	}
	from, err := ParseDay(l.Start)
	if err != nil {
		return errors.New("say when it is first due")
	}
	l.Until = ""
	return newMaker(Plan{}).line(l, from, from.AddDate(1, 0, 0), func(time.Time, int64, bool) {}, func(string, LineMonth) {})
}

// CheckPaycheck tells what is wrong with a paycheck typed over: its period
// must be one of its income's.
func CheckPaycheck(inc Income, c Paycheck) error {
	from, err := ParseDay(c.Period)
	if err != nil {
		return err
	}
	if blank(c.Hours) && blank(c.Amount) {
		return errors.New("type its hours, or what arrives")
	}
	if !blank(c.Hours) && inc.Kind != Hourly {
		return errors.New("only an hourly income has hours")
	}
	c.Income = inc.ID
	list, err := newMaker(Plan{Paychecks: []Paycheck{c}}).incomePaydays(inc, from.AddDate(0, 0, -7), from.AddDate(0, 6, 0))
	if err != nil {
		return err
	}
	for _, pd := range list {
		if pd.From == c.Period {
			return nil
		}
	}
	return fmt.Errorf("no pay period of %s begins on %s", inc.Name, c.Period)
}

// CheckMonth tells what is wrong with a line's amount in one month.
func CheckMonth(c Month) error {
	if !monthRE.MatchString(c.Month) {
		return fmt.Errorf("%q is not a month like 2027-06", c.Month)
	}
	return notBelow(c.Amount, "an amount going out is typed without a minus")
}

// CheckDayOff tells what is wrong with a day off.
func CheckDayOff(d DayOff) error {
	if _, err := ParseDay(d.Day); err != nil {
		return err
	}
	if blank(d.Hours) {
		return nil
	}
	if err := notBelow(d.Hours, "the hours not worked are from 0 to 24"); err != nil {
		return err
	}
	if c, _ := newMaker(Plan{}).cents(d.Hours); c > 2400 {
		return errors.New("the hours not worked are from 0 to 24")
	}
	return nil
}

func notBelow(v any, why string) error {
	c, err := newMaker(Plan{}).cents(v)
	if err != nil {
		return err
	}
	if c < 0 {
		return errors.New(why)
	}
	return nil
}

// inOrder tells what is wrong with when something begins and ends.
func inOrder(from, until string) error {
	if from != "" {
		if _, err := ParseDay(from); err != nil {
			return err
		}
	}
	if until == "" {
		return nil
	}
	b, err := ParseDay(until)
	if err != nil {
		return err
	}
	if a, err := ParseDay(from); err == nil && b.Before(a) {
		return errors.New("it ends before it begins")
	}
	return nil
}
