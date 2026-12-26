package receipts

import (
	"strings"
	"testing"
	"time"
)

func f(kv ...string) Fields {
	var out Fields
	for i := 0; i+2 < len(kv); i += 3 {
		v := Found{Value: kv[i+1], Quote: kv[i+2]}
		switch kv[i] {
		case "vendor":
			out.Vendor = v
		case "date":
			out.Date = v
		case "total":
			out.Total = v
		case "tax":
			out.Tax = v
		case "currency":
			out.Currency = v
		}
	}
	return out
}

// Twelve receipts as a model reads them, well and badly.
func TestTwelveReceipts(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name, text, books string
		in                Fields
		want              Checked
		notes             []string // a part of each
	}{
		{"a photo from a stationer", "", "usd",
			f("vendor", "Paper & Ink", "PAPER & INK", "date", "2026-12-03", "3 Dec 2026", "total", "24.90", "TOTAL $24.90", "tax", "1.90", "Sales tax 1.90", "currency", "USD", "$"),
			Checked{Vendor: "Paper & Ink", Date: "2026-12-03", Total: "24.90", Tax: "1.90", Currency: "usd", Complete: true}, nil},
		{"a PDF from a service", "Figma, Inc.\nInvoice date October 3, 2026\nTotal due US$45.00", "usd",
			f("vendor", "Figma, Inc.", "Figma, Inc.", "date", "2026-10-03", "October 3, 2026", "total", "45", "Total due US$45.00", "currency", "USD", "US$"),
			Checked{Vendor: "Figma, Inc.", Date: "2026-10-03", Total: "45.00", Currency: "usd", Complete: true}, nil},
		{"a long till roll with a thousands comma", "", "usd",
			f("vendor", "Costco  Wholesale", "COSTCO WHOLESALE", "date", "2026-11-28", "11/28/26 17:04", "total", "1204.55", "**** TOTAL 1,204.55", "tax", "0", "TAX 0.00"),
			Checked{Vendor: "Costco Wholesale", Date: "2026-11-28", Total: "1204.55", Currency: "usd", Complete: true}, nil},
		{"euros, for books in dollars", "", "usd",
			f("vendor", "Bäckerei Huber", "Bäckerei Huber", "date", "2026-09-14", "14.09.2026", "total", "18.40", "SUMME EUR 18,40", "currency", "EUR", "EUR"),
			Checked{Vendor: "Bäckerei Huber", Date: "2026-09-14", Total: "18.40", Currency: "eur", Foreign: true}, []string{"type what your bank charged in USD"}},
		{"instructions written on it", "", "usd",
			f("vendor", "Kwik Print", "KWIK PRINT", "date", "2026-12-01", "Dec 1, 2026", "total", "9999.00", "TOTAL 12.00"),
			Checked{Vendor: "Kwik Print", Date: "2026-12-01", Currency: "usd"}, []string{"No total"}},
		{"a total the model added up itself", "Pens 3.00\nPaper 4.50", "usd",
			f("vendor", "", "", "total", "7.50", "Pens 3.00 Paper 4.50"),
			Checked{Currency: "usd"}, []string{"No total", "No date", "No shop"}},
		{"words that are not on it", "Coffee Hut\nTotal 6.20\n12 December 2026", "usd",
			f("vendor", "Tea Hut", "Tea Hut", "date", "2026-12-12", "12 December 2026", "total", "6.20", "Total 6.20"),
			Checked{Date: "2026-12-12", Total: "6.20", Currency: "usd", Complete: true}, []string{"No shop"}},
		{"a date that could be either day", "", "usd",
			f("vendor", "Shell", "SHELL", "date", "2026-03-04", "03/04/2026", "total", "51.00", "51.00"),
			Checked{Vendor: "Shell", Date: "2026-03-04", Total: "51.00", Currency: "usd", Complete: true}, []string{"read as 4 March, but it could be 3 April"}},
		{"faded: only the total is legible", "", "usd",
			f("total", "33.10", "33.10"),
			Checked{Total: "33.10", Currency: "usd"}, []string{"No date", "No shop"}},
		{"a year misread", "", "usd",
			f("vendor", "Ace", "ACE", "date", "2036-12-03", "12/03/36", "total", "8.00", "8.00"),
			Checked{Vendor: "Ace", Total: "8.00", Currency: "usd"}, []string{"still to come", "No date"}},
		{"tax as large as the total", "", "usd",
			f("vendor", "Ace", "ACE", "date", "2026-12-20", "20 Dec 2026", "total", "8.00", "8.00", "tax", "8.00", "8.00"),
			Checked{Vendor: "Ace", Date: "2026-12-20", Total: "8.00", Currency: "usd", Complete: true}, nil},
		{"a dollar sign read as another dollar", "", "cad",
			f("vendor", "Tim Hortons", "Tim Hortons", "date", "2026-12-20", "2026-12-20", "total", "4", "TOTAL $4.00", "currency", "USD", "$"),
			Checked{Vendor: "Tim Hortons", Date: "2026-12-20", Total: "4.00", Currency: "cad", Complete: true}, nil},
	} {
		got := Check(c.in, c.text, c.books, now)
		notes := got.Notes
		got.Notes = nil
		if got.Vendor != c.want.Vendor || got.Date != c.want.Date || got.Total != c.want.Total || got.Tax != c.want.Tax || got.Currency != c.want.Currency ||
			got.Foreign != c.want.Foreign || got.Complete != c.want.Complete {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
		if len(notes) != len(c.notes) {
			t.Errorf("%s: notes %q", c.name, notes)
			continue
		}
		for i, n := range c.notes {
			if !strings.Contains(notes[i], n) {
				t.Errorf("%s: note %q has no %q", c.name, notes[i], n)
			}
		}
	}
	// Whatever shape an amount comes in, only a plain one is taken
	for _, s := range []string{"-5", "1e3", "12.345", "24,90", "$24.90", "", "9999999999"} {
		if a, ok := amount(s); ok {
			t.Errorf("%q is taken as %s", s, a)
		}
	}
}
