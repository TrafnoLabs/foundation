package budget

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// A bank's file, brought in by hand (forge 83b-4). Its lines are kept beside
// those a connection gave, as one list. A file's line has an id worked out
// from itself, so a file brought in twice, or one that overlaps another, adds
// nothing twice; a line a connection gave as well has another id there, and
// is known by its account, its amount and the nearest day.

// near is how many days apart a file and a service may put one line.
const near = 5

// FiledLine is a line of a file, as Read bank statement gives it.
type FiledLine struct {
	ID          string `json:"id"`
	Date        string `json:"date"`
	Amount      string `json:"amount"`
	Description string `json:"description"`
}

// FoldFile is what lines of a file change: had are the lines kept of the
// account from near days before the first to near days after the last. It
// also says how many are new. A line kept already is only noted as held by
// this file too, so taking one of two files away keeps what the other has.
func FoldFile(bankID, account, file string, given []FiledLine, had []KeptLine) (out []Write, added int, err error) {
	kept := map[string]*KeptLine{}
	var others []*KeptLine // a connection's
	for _, l := range had {
		if l.Account != account {
			continue
		}
		kept[l.OutsideID] = &l
		if !l.FromFile && !l.Pending && !slices.Contains(l.Files, file) {
			others = append(others, &l)
		}
	}
	note := func(l *KeptLine) {
		if !slices.Contains(l.Files, file) {
			l.Files = append(slices.Clone(l.Files), file)
			out = append(out, Write{ID: l.ID, Set: map[string]any{"files": l.Files}})
		}
	}
	var left []FiledLine
	for _, g := range given {
		if g.ID == "" {
			return nil, 0, fmt.Errorf("the file has a line with no id")
		}
		if _, err := ParseDay(g.Date); err != nil {
			return nil, 0, fmt.Errorf("the file has a line with no day")
		}
		if g.Amount, err = cents(g.Amount); err != nil || g.Amount == "" {
			return nil, 0, fmt.Errorf("the file has a line that has no amount")
		}
		if l := kept[g.ID]; l != nil {
			note(l)
			continue
		}
		left = append(left, g)
	}
	// The nearest first, so that two equal payments days apart are not taken
	// for one another when the connection has only one of them
	same := map[int]*KeptLine{}
	taken := map[*KeptLine]bool{}
	for days := 0; days <= near; days++ {
		for i, g := range left {
			if same[i] != nil {
				continue
			}
			for _, l := range others {
				if !taken[l] && l.Amount == g.Amount && daysApart(l.Day, g.Date) == days {
					same[i], taken[l] = l, true
					break
				}
			}
		}
	}
	for i, g := range left {
		if l := same[i]; l != nil {
			note(l)
			continue
		}
		l := KeptLine{ID: OutsideRecord(bankID, g.ID), OutsideID: g.ID, Account: account, Day: g.Date, Amount: g.Amount, Description: text(g.Description), FromFile: true}
		values := diff(nil, l.fields())
		values["files"] = []string{file}
		out = append(out, Write{ID: l.ID, Values: values})
		added++
	}
	return out, added, nil
}

// filed are the lines kept that only files gave.
type filed struct {
	lines []KeptLine
	taken map[string]bool
}

func filedLines(had []KeptLine) *filed {
	f := &filed{taken: map[string]bool{}}
	for _, l := range had {
		if l.FromFile {
			f.lines = append(f.lines, l)
		}
	}
	slices.SortStableFunc(f.lines, func(a, b KeptLine) int { return strings.Compare(a.Day, b.Day) })
	return f
}

// take is the nearest of them that is the one the bank gives, once.
func (f *filed) take(account, amount, day string) *KeptLine {
	best, apart := -1, near+1
	for i, l := range f.lines {
		if d := daysApart(l.Day, day); l.Account == account && l.Amount == amount && !f.taken[l.ID] && d < apart {
			best, apart = i, d
		}
	}
	if best < 0 {
		return nil
	}
	f.taken[f.lines[best].ID] = true
	return &f.lines[best]
}

// daysApart is how many days lie between two; many when either is none.
func daysApart(a, b string) int {
	x, err := ParseDay(a)
	y, err2 := ParseDay(b)
	if err != nil || err2 != nil {
		return 1 << 20
	}
	d := int(x.Sub(y) / (24 * time.Hour))
	return max(d, -d)
}
