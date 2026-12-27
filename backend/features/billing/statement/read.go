// Package statement reads the files banks and card companies give for
// download, and matches their lines with the books (forge 55l-1). It holds
// no state and asks no model: the same file and the same books always give
// the same lines, the same suggestions and the same check.
package statement

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/SgtFlame/foundation/backend/features/decimal"
)

// The orders a date's numbers may be written in.
const (
	MonthFirst = "monthFirst" // 12/31/2026
	DayFirst   = "dayFirst"   // 31/12/2026
)

// Map says which of a file's columns hold what, by their names in it. It
// is kept once per account. Either Amount is set, with Sign for a file that
// says debit or credit in a column of its own, or In and Out are.
type Map struct {
	Date        string `json:"date"`
	Description string `json:"description"`
	Amount      string `json:"amount"`
	In          string `json:"in"`
	Out         string `json:"out"`
	Sign        string `json:"sign"`
	Balance     string `json:"balance"`
	Dates       string `json:"dates"` // MonthFirst or DayFirst, for dates of numbers alone
	Flip        bool   `json:"flip"`  // the file writes money out as above zero, as some cards do
	Since       string `json:"since"` // lines before this day are left out
}

// Column is one of the file's columns, for a person to choose from.
type Column struct {
	Name     string   `json:"name"`
	Examples []string `json:"examples"`
}

// Line is one line of a statement. Amount is above zero for money that
// came into the account (or paid a card), below for money that left it.
type Line struct {
	ID          string `json:"id"`
	Account     string `json:"account"`
	Date        string `json:"date"`
	Amount      string `json:"amount"`
	Description string `json:"description"`
	Place       int    `json:"place"` // its place among identical lines of the day, from 1
	Balance     string `json:"balance,omitempty"`
}

// Problem is a row that could not be read.
type Problem struct {
	Row int    `json:"row"` // in the file, from 1
	Why string `json:"why"`
}

// Closing is what the account held at the end of a month, by the file.
type Closing struct {
	Month   string `json:"month"` // YYYY-MM
	Balance string `json:"balance"`
}

// File is a file as read.
type File struct {
	Columns  []Column  `json:"columns"`
	Map      Map       `json:"map"`     // the one used: what was given, else guessed
	Missing  []string  `json:"missing"` // what the map still needs: date, description, amount
	Unsure   bool      `json:"unsure"`  // the dates may be read both ways and nobody has said which
	Lines    []Line    `json:"lines"`
	Problems []Problem `json:"problems"`
	Early    int       `json:"early"` // lines before Since, left out
	From     string    `json:"from"`
	To       string    `json:"to"`
	In       string    `json:"in"`  // the sum of the lines above zero
	Out      string    `json:"out"` // the sum of those below it, without its sign
	Closings []Closing `json:"closings"`
	Opening  string    `json:"opening"` // what the account held before the oldest line, when the balances follow
}

const dayLayout = "2006-01-02"

// Read reads the rows of a file, every value as text and no row taken as
// the header, for the account named. The header is found where the lines
// begin, since many banks write the account and the dates above it. card
// says the account is one that is owed on, whose files often write what
// was spent as above zero. A nil map is guessed from the columns' names
// and values.
func Read(account string, card bool, rows [][]string, given *Map) File {
	names, first := columns(rows)
	body := rows[min(first, len(rows)):]
	f := File{Columns: []Column{}, Missing: []string{}, Lines: []Line{}, Problems: []Problem{}, Closings: []Closing{}, In: "0.00", Out: "0.00"}
	for i, n := range names {
		c := Column{Name: n, Examples: []string{}}
		for _, r := range body {
			if v := cell(r, i); v != "" && len(c.Examples) < 3 && !slices.Contains(c.Examples, v) {
				c.Examples = append(c.Examples, v)
			}
		}
		f.Columns = append(f.Columns, c)
	}
	guess := guessMap(names, body, card)
	m := guess
	if given != nil {
		m = *given
	}
	at := func(name string) int {
		if name == "" {
			return -1
		}
		return slices.IndexFunc(names, func(n string) bool { return strings.EqualFold(n, name) })
	}
	date, desc, amount, in, out, sign, balance := at(m.Date), at(m.Description), at(m.Amount), at(m.In), at(m.Out), at(m.Sign), at(m.Balance)
	if date < 0 {
		f.Missing = append(f.Missing, "date")
	}
	if desc < 0 {
		f.Missing = append(f.Missing, "description")
	}
	if amount < 0 && in < 0 && out < 0 {
		f.Missing = append(f.Missing, "amount")
	}
	if date >= 0 {
		// What the file itself shows wins over what was kept for the account
		switch order := orderOf(body, date); {
		case order == MonthFirst || order == DayFirst:
			m.Dates = order
		case order == "either" && m.Dates != MonthFirst && m.Dates != DayFirst:
			f.Unsure, m.Dates = true, MonthFirst
		}
	}
	f.Map = m
	if len(f.Missing) > 0 {
		return f
	}
	places := map[string]int{}
	total := map[bool]*big.Rat{true: new(big.Rat), false: new(big.Rat)}
	type balanced struct {
		line    Line
		amount  *big.Rat
		balance *big.Rat
	}
	var kept []balanced
	whole := balance >= 0 // every line has a balance that reads
	for i, r := range body {
		row := first + i + 1
		rawDate := cell(r, date)
		day, okDay := parseDay(rawDate, m.Dates)
		amt, some, err := rowAmount(r, amount, in, out, sign)
		switch {
		case rawDate == "" || (!okDay && !some):
			continue // a total, a note or a blank row
		case !okDay:
			f.Problems = append(f.Problems, Problem{row, fmt.Sprintf("%q is not a date", short(rawDate))})
			continue
		case err != nil:
			f.Problems = append(f.Problems, Problem{row, err.Error()})
			continue
		case !some || amt.Sign() == 0:
			continue
		}
		if m.Flip {
			amt.Neg(amt)
		}
		l := Line{Account: account, Date: day, Amount: decimal.String(amt, 2), Description: strings.Join(strings.Fields(cell(r, desc)), " ")}
		if n := []rune(l.Description); len(n) > 300 {
			l.Description = string(n[:300])
		}
		if m.Since != "" && l.Date < m.Since {
			f.Early++
			whole = false
			continue
		}
		key := strings.Join([]string{account, l.Date, l.Amount, strings.ToLower(l.Description)}, "\x00")
		places[key]++
		l.Place = places[key]
		sum := sha256.Sum256([]byte(key + "\x00" + strconv.Itoa(l.Place)))
		l.ID = "sl-" + hex.EncodeToString(sum[:16])
		b := balanced{line: l, amount: amt}
		if balance >= 0 {
			if v, ok, err := parseAmount(cell(r, balance)); ok && err == nil {
				b.balance = v
			} else {
				whole = false
			}
		}
		total[amt.Sign() > 0].Add(total[amt.Sign() > 0], amt)
		kept = append(kept, b)
	}
	f.In, f.Out = decimal.String(total[true], 2), decimal.String(new(big.Rat).Neg(total[false]), 2)
	if len(kept) == 0 {
		return f
	}
	if whole && len(kept) > 1 {
		// The balances are used only when they follow from one line to the
		// next, read down the file or up it; a card's are what is owed
		follows := func(neg bool) bool {
			for i := 1; i < len(kept); i++ {
				a, b := new(big.Rat).Set(kept[i-1].balance), new(big.Rat).Set(kept[i].balance)
				if neg {
					a.Neg(a)
					b.Neg(b)
				}
				if a.Add(a, kept[i].amount).Cmp(b) != 0 {
					return false
				}
			}
			return true
		}
		ok, neg := false, false
		for range 2 {
			if follows(false) {
				ok = true
			} else if follows(true) {
				ok, neg = true, true
			}
			if ok {
				break
			}
			slices.Reverse(kept)
		}
		if ok && slices.IsSortedFunc(kept, func(a, b balanced) int { return strings.Compare(a.line.Date, b.line.Date) }) {
			end := map[string]string{}
			var months []string
			for i := range kept {
				if neg {
					kept[i].balance.Neg(kept[i].balance)
				}
				kept[i].line.Balance = decimal.String(kept[i].balance, 2)
				mo := kept[i].line.Date[:7]
				if _, seen := end[mo]; !seen {
					months = append(months, mo)
				}
				end[mo] = kept[i].line.Balance
			}
			f.Opening = decimal.String(new(big.Rat).Sub(kept[0].balance, kept[0].amount), 2)
			for i, mo := range months {
				// The file's last month may go on after the file ends
				if i < len(months)-1 || lastDay(kept[len(kept)-1].line.Date) {
					f.Closings = append(f.Closings, Closing{mo, end[mo]})
				}
			}
		}
	}
	for _, k := range kept {
		f.Lines = append(f.Lines, k.line)
	}
	slices.SortStableFunc(f.Lines, func(a, b Line) int { return strings.Compare(a.Date, b.Date) })
	f.From, f.To = f.Lines[0].Date, f.Lines[len(f.Lines)-1].Date
	return f
}

func lastDay(day string) bool {
	t, err := time.Parse(dayLayout, day)
	return err == nil && t.AddDate(0, 0, 1).Day() == 1
}

func cell(r []string, i int) string {
	if i < 0 || i >= len(r) {
		return ""
	}
	return strings.TrimSpace(strings.ReplaceAll(r[i], "\u00a0", " "))
}

func short(s string) string {
	if r := []rune(s); len(r) > 40 {
		return string(r[:40]) + "…"
	}
	return s
}

// columns finds where the lines begin, and names the columns by the row
// just above them when it is a header.
func columns(rows [][]string) ([]string, int) {
	width := 0
	for _, r := range rows {
		width = max(width, len(r))
	}
	filled := func(r []string) int {
		n := 0
		for i := range r {
			if cell(r, i) != "" {
				n++
			}
		}
		return n
	}
	first := -1
	for i, r := range rows[:min(len(rows), 60)] {
		days, amounts := 0, 0
		for c := range r {
			if _, ok := parseDay(cell(r, c), MonthFirst); ok {
				days++
			} else if _, ok := parseDay(cell(r, c), DayFirst); ok {
				days++
			} else if _, ok, err := parseAmount(cell(r, c)); ok && err == nil {
				amounts++
			}
		}
		if days > 0 && amounts > 0 && filled(r) >= 3 {
			first = i
			break
		}
	}
	names := make([]string, width)
	from := max(first, 0)
	if first != 0 {
		// The nearest row above with several names in it; the first row when
		// nothing below reads as a line
		h := 0
		for i := first - 1; i >= 0; i-- {
			if filled(rows[i]) >= 3 {
				h = i
				break
			}
		}
		if h < len(rows) && filled(rows[h]) >= 3 {
			copy(names, rows[h])
			if first < 0 {
				from = h + 1
			}
		}
	}
	used := map[string]int{}
	for i := range names {
		n := cell(names, i)
		if n == "" {
			n = "Column " + strconv.Itoa(i+1)
		}
		used[strings.ToLower(n)]++
		if k := used[strings.ToLower(n)]; k > 1 {
			n += " " + strconv.Itoa(k)
		}
		names[i] = n
	}
	return names, from
}

// guessMap reads the columns' names, then their values.
func guessMap(names []string, body [][]string, card bool) Map {
	body = body[:min(len(body), 200)]
	share := func(c int, is func(string) bool) (yes, some int) {
		for _, r := range body {
			if v := cell(r, c); v != "" {
				some++
				if is(v) {
					yes++
				}
			}
		}
		return
	}
	isDay := func(v string) bool {
		_, a := parseDay(v, MonthFirst)
		_, b := parseDay(v, DayFirst)
		return a || b
	}
	isAmount := func(v string) bool { _, ok, err := parseAmount(v); return ok && err == nil }
	mostly := func(c int, is func(string) bool) bool {
		yes, some := share(c, is)
		return some > 0 && yes*10 >= some*8
	}
	taken := map[int]bool{}
	named := func(ok func(int) bool, words ...string) string {
		for _, w := range words {
			for c, n := range names {
				if !taken[c] && strings.Contains(strings.ToLower(n), w) && ok(c) {
					taken[c] = true
					return n
				}
			}
		}
		return ""
	}
	days := func(c int) bool { return mostly(c, isDay) }
	money := func(c int) bool { return mostly(c, isAmount) && !days(c) }
	empty := func(c int) bool { _, some := share(c, isAmount); return some == 0 }
	moneyOrEmpty := func(c int) bool { return money(c) || empty(c) }
	var m Map
	if m.Date = named(days, "transaction date", "trans. date", "trans date", "date", "posted", "day"); m.Date == "" {
		for c, n := range names {
			if days(c) {
				m.Date, taken[c] = n, true
				break
			}
		}
	}
	m.Balance = named(money, "balance")
	if m.Amount = named(money, "amount", "value"); m.Amount == "" {
		m.In = named(moneyOrEmpty, "credit", "deposit", "money in", "paid in", "received", "payments")
		m.Out = named(moneyOrEmpty, "debit", "withdraw", "money out", "paid out", "charge", "spent")
		if m.In == "" || m.Out == "" {
			for _, n := range []string{m.In, m.Out} {
				taken[slices.Index(names, n)] = false
			}
			m.In, m.Out = "", ""
			for c, n := range names {
				if !taken[c] && money(c) {
					m.Amount, taken[c] = n, true
					break
				}
			}
		}
	}
	amount := slices.Index(names, m.Amount)
	negatives, positives := 0, 0
	if amount >= 0 {
		for _, r := range body {
			if v, ok, err := parseAmount(cell(r, amount)); ok && err == nil {
				if v.Sign() < 0 {
					negatives++
				} else if v.Sign() > 0 {
					positives++
				}
			}
		}
		if negatives == 0 {
			for c, n := range names {
				if !taken[c] && mostly(c, func(v string) bool { return signOf(v) != 0 }) {
					m.Sign, taken[c] = n, true
					break
				}
			}
		}
		// What is spent on a card is most of its lines
		m.Flip = card && m.Sign == "" && positives > negatives
	}
	text := func(c int) bool { return !days(c) && !mostly(c, isAmount) && !empty(c) }
	if m.Description = named(text, "description", "details", "narrative", "memo", "payee", "merchant", "particulars", "name", "reference"); m.Description == "" {
		best := 0
		for c, n := range names {
			if taken[c] || !text(c) {
				continue
			}
			long := 0
			for _, r := range body {
				long += len(cell(r, c))
			}
			if long > best {
				m.Description, best = n, long
			}
		}
	}
	return m
}

// signOf reads a column that says which way the money went.
func signOf(v string) int {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "credit", "cr", "c", "deposit", "in", "+":
		return 1
	case "debit", "dr", "d", "withdrawal", "out", "-":
		return -1
	}
	return 0
}

// rowAmount is a row's amount, above zero for money in; some is false for
// a row without one.
func rowAmount(r []string, amount, in, out, sign int) (v *big.Rat, some bool, err error) {
	if amount >= 0 {
		v, some, err = parseAmount(cell(r, amount))
		if err != nil || !some || sign < 0 {
			return v, some, err
		}
		switch signOf(cell(r, sign)) {
		case 1:
			v.Abs(v)
		case -1:
			v.Abs(v).Neg(v)
		}
		return v, true, nil
	}
	a, okA, errA := parseAmount(cell(r, in))
	b, okB, errB := parseAmount(cell(r, out))
	if errA != nil {
		return nil, true, errA
	}
	if errB != nil {
		return nil, true, errB
	}
	v = new(big.Rat)
	if okA {
		v.Add(v, a.Abs(a))
	}
	if okB {
		v.Sub(v, b.Abs(b))
	}
	return v, okA || okB, nil
}

// parseAmount reads an amount however a bank writes it: "$1,234.56",
// "1.234,56", "1 234,56", "(45.00)", "45.00-", "45.00 DR". ok is false for
// an empty cell.
func parseAmount(s string) (v *big.Rat, ok bool, err error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, false, nil
	}
	bad := fmt.Errorf("%q is not an amount", short(s))
	neg := false
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		neg, s = true, s[1:len(s)-1]
	}
	var b strings.Builder
	letters, symbol := "", false
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9' || r == '.' || r == ',':
			b.WriteRune(r)
		case r == '-' || r == '−' || r == '–':
			neg = !neg
			b.WriteRune('~')
		case unicode.Is(unicode.Sc, r):
			symbol = true
		case r == '+' || r == '\'' || r == '’' || unicode.IsSpace(r):
		case unicode.IsLetter(r):
			letters += strings.ToUpper(string(r))
		default:
			return nil, true, bad
		}
	}
	d := b.String()
	// One sign, before the digits or after them
	if strings.Count(d, "~") > 1 || strings.Contains(strings.Trim(d, "~"), "~") {
		return nil, true, bad
	}
	d = strings.Trim(d, "~")
	switch {
	case letters == "DR":
		neg = true
	case letters == "CR" || letters == "" || symbol && len(letters) <= 3 || len(letters) == 3 || letters == "KR" || letters == "ZŁ" || letters == "FR":
	default:
		return nil, true, bad
	}
	dot, comma := strings.LastIndexByte(d, '.'), strings.LastIndexByte(d, ',')
	point := max(dot, comma)
	if point >= 0 {
		after := len(d) - point - 1
		both := dot >= 0 && comma >= 0
		one := strings.Count(d, d[point:point+1]) == 1
		if !one || !both && after == 3 {
			point = -1 // it groups thousands
		} else if after > 2 && strings.Trim(d[point+3:], "0") != "" {
			return nil, true, bad
		}
	}
	whole, cents := d, ""
	if point >= 0 {
		whole, cents = d[:point], d[point+1:]
	}
	groups := strings.FieldsFunc(whole, func(r rune) bool { return r == '.' || r == ',' })
	for i, g := range groups {
		if i > 0 && len(g) != 3 && len(g) != 2 {
			return nil, true, bad
		}
	}
	whole = strings.Join(groups, "")
	if whole == "" && cents == "" || len(whole) > 15 {
		return nil, true, bad
	}
	if whole == "" {
		whole = "0"
	}
	if cents == "" {
		cents = "0"
	}
	v, fine := new(big.Rat).SetString(whole + "." + cents)
	if !fine {
		return nil, true, bad
	}
	if neg {
		v.Neg(v)
	}
	return v, true, nil
}

// numbers are the three numbers of a date written with numbers alone, the
// year last.
func numbers(s string) (a, b, y int, ok bool) {
	s, _, _ = strings.Cut(strings.TrimSpace(s), " ")
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '/' || r == '.' || r == '-' })
	if len(parts) != 3 || len(parts[0]) > 2 || len(parts[1]) > 2 || len(parts[2]) != 2 && len(parts[2]) != 4 {
		return
	}
	n := make([]int, 3)
	for i, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil {
			return
		}
		n[i] = v
	}
	if len(parts[2]) == 2 {
		n[2] += 2000
	}
	return n[0], n[1], n[2], true
}

// orderOf reads a column's dates for which number is the day: MonthFirst,
// DayFirst, "either" when every date reads both ways, or "" when none is
// written with numbers alone.
func orderOf(body [][]string, date int) string {
	some, first, second := false, false, false
	for _, r := range body {
		a, b, _, ok := numbers(cell(r, date))
		if !ok {
			continue
		}
		some = true
		first = first || a > 12 && b <= 12
		second = second || b > 12 && a <= 12
	}
	switch {
	case !some:
		return ""
	case first && !second:
		return DayFirst
	case second && !first:
		return MonthFirst
	}
	return "either"
}

var written = []string{"2006-01-02", "2006/01/02", "2006.01.02", "20060102", "2006-1-2", "2006/1/2",
	"2 Jan 2006", "2-Jan-2006", "2/Jan/2006", "2 January 2006", "2-Jan-06", "2 Jan 06", "Jan 2, 2006", "January 2, 2006", "Jan 2 2006"}

// parseDay is a date as YYYY-MM-DD, whatever time follows it.
func parseDay(s, order string) (string, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 6 || len(s) > 40 {
		return "", false
	}
	if a, b, y, ok := numbers(s); ok {
		if order == DayFirst {
			a, b = b, a
		}
		t := time.Date(y, time.Month(a), b, 0, 0, 0, 0, time.UTC)
		if a < 1 || a > 12 || t.Day() != b || b < 1 {
			return "", false
		}
		return t.Format(dayLayout), true
	}
	try := []string{s}
	if len(s) > 10 && s[4] == '-' && (s[10] == 'T' || s[10] == ' ') {
		try = append(try, s[:10])
	}
	for _, v := range try {
		for _, l := range written {
			if t, err := time.Parse(l, v); err == nil && t.Year() >= 1990 && t.Year() < 2100 {
				return t.Format(dayLayout), true
			}
		}
	}
	return "", false
}
