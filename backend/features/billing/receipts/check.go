package receipts

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Found is one value a model says a receipt holds, with the words it was
// read from.
type Found struct {
	Value string `json:"value"`
	Quote string `json:"quote"`
}

// Fields are what a model says a receipt holds.
type Fields struct {
	Vendor   Found `json:"vendor"`
	Date     Found `json:"date"`
	Total    Found `json:"total"`
	Tax      Found `json:"tax"`
	Currency Found `json:"currency"`
}

// Checked is what is left of it once each value was held against its own
// words: a value that fails is blank, and Notes says what a person must look
// at.
type Checked struct {
	Vendor   string `json:"vendor"`
	Date     string `json:"date"`
	Total    string `json:"total"`
	Tax      string `json:"tax"`
	Currency string `json:"currency"` // lowercase ISO; the books' own when the receipt names none
	// Foreign is a receipt in another currency than the books: what it cost
	// in theirs is on the bank statement, never worked out here
	Foreign bool `json:"foreign"`
	// Complete is whether an expense can be drafted from it as it is
	Complete bool     `json:"complete"`
	Notes    []string `json:"notes"`
}

var (
	amountShape = regexp.MustCompile(`^\d{1,9}(\.\d{1,2})?$`)
	isoShape    = regexp.MustCompile(`^[a-z]{3}$`)
	numericDate = regexp.MustCompile(`\b(\d{1,2})[/.\-](\d{1,2})[/.\-](\d{4}|\d{2})\b`)
	dollars     = map[string]bool{"usd": true, "cad": true, "aud": true, "nzd": true, "sgd": true, "hkd": true, "mxn": true}
)

// Check holds what a model read against the words it says it read it from,
// so that a guess, a sum of its own or an instruction printed on the receipt
// does not become an amount. text is the receipt's text where it has some:
// then the words must be in it. books is the currency the books are kept in.
func Check(f Fields, text, books string, now time.Time) Checked {
	c := Checked{Notes: []string{}}
	books = strings.ToLower(strings.TrimSpace(books))
	note := func(format string, args ...any) { c.Notes = append(c.Notes, fmt.Sprintf(format, args...)) }
	hay := squeeze(text)
	said := func(v Found) bool {
		q := squeeze(v.Quote)
		return q != "" && (hay == "" || strings.Contains(hay, q))
	}

	if v := strings.Join(strings.Fields(f.Vendor.Value), " "); v != "" && said(f.Vendor) && len([]rune(v)) <= 100 {
		c.Vendor = v
	}

	if a, ok := amount(f.Total.Value); ok && said(f.Total) && printed(a, f.Total.Quote) && a != "0.00" {
		c.Total = a
	}
	if a, ok := amount(f.Tax.Value); ok && said(f.Tax) && printed(a, f.Tax.Quote) && a != "0.00" {
		if c.Total != "" && cents(a) < cents(c.Total) {
			c.Tax = a
		}
	}

	if d, err := time.Parse("2006-01-02", strings.TrimSpace(f.Date.Value)); err == nil && said(f.Date) && dated(d, f.Date.Quote) {
		switch {
		case d.After(now.AddDate(0, 0, 1)):
			note("The date on it, %s, is still to come.", d.Format("2 January 2006"))
		case d.Before(now.AddDate(-10, 0, 0)):
			note("The date on it, %s, is more than ten years ago.", d.Format("2 January 2006"))
		default:
			c.Date = d.Format("2006-01-02")
			if m := numericDate.FindStringSubmatch(f.Date.Quote); m != nil && m[1] != m[2] {
				a, _ := strconv.Atoi(m[1])
				b, _ := strconv.Atoi(m[2])
				if a != b && a <= 12 && b <= 12 {
					other := time.Date(d.Year(), time.Month(d.Day()), int(d.Month()), 0, 0, 0, 0, time.UTC)
					note("The date is printed %s: read as %s, but it could be %s.", m[0], d.Format("2 January"), other.Format("2 January"))
				}
			}
		}
	}

	c.Currency = books
	if cur := strings.ToLower(strings.TrimSpace(f.Currency.Value)); isoShape.MatchString(cur) && said(f.Currency) && books != "" && cur != books {
		plain := strings.TrimSpace(f.Currency.Quote)
		if named := strings.Contains(strings.ToLower(plain), cur); named || !strings.Contains(plain, "$") || !dollars[books] || !dollars[cur] {
			c.Currency, c.Foreign = cur, true
		}
	}

	switch {
	case c.Total == "":
		note("No total could be read: type the amount.")
	case c.Foreign:
		note("It is for %s %s: type what your bank charged in %s.", c.Total, strings.ToUpper(c.Currency), strings.ToUpper(books))
	}
	if c.Date == "" {
		note("No date could be read: choose the day it was paid.")
	}
	if c.Vendor == "" {
		note("No shop or supplier could be read.")
	}
	c.Complete = c.Total != "" && c.Date != "" && !c.Foreign
	return c
}

// amount is a decimal with two places.
func amount(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if !amountShape.MatchString(s) {
		return "", false
	}
	whole, part, _ := strings.Cut(s, ".")
	if whole = strings.TrimLeft(whole, "0"); whole == "" {
		whole = "0"
	}
	return whole + "." + (part + "00")[:2], true
}

func cents(a string) int64 {
	n, _ := strconv.ParseInt(strings.Replace(a, ".", "", 1), 10, 64)
	return n
}

// printed is whether an amount's own digits are in the words it was read
// from, however the receipt writes them: 1,234.50, 1.234,50 or 1 234.
func printed(a, quote string) bool {
	d := digits(quote)
	return strings.Contains(d, digits(a)) || strings.HasSuffix(a, ".00") && strings.Contains(d, strings.TrimSuffix(a, ".00"))
}

// dated is whether the words name the date's day and year.
func dated(d time.Time, quote string) bool {
	q := digits(quote)
	return strings.Contains(q, strconv.Itoa(d.Day())) && strings.Contains(q, d.Format("06"))
}

func digits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

// squeeze is text as it is compared: small letters and no spaces, since a
// PDF's lines break where its boxes do.
func squeeze(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}
