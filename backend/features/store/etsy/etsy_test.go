package etsy

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

var names = []string{"TITLE", "DESCRIPTION", "PRICE", "CURRENCY_CODE", "QUANTITY", "TAGS", "MATERIALS", "IMAGE1", "IMAGE2", "IMAGE3", "VARIATION 1 TYPE", "VARIATION 1 NAME", "VARIATION 1 VALUES", "VARIATION 2 TYPE", "VARIATION 2 NAME", "VARIATION 2 VALUES", "SKU"}

func one(t *testing.T, r map[string]any) Listing {
	t.Helper()
	ls, missing := Listings(names, Rows{r})
	if len(missing) > 0 || len(ls) != 1 {
		t.Fatalf("%v %v", ls, missing)
	}
	return ls[0]
}

func TestListing(t *testing.T) {
	l := one(t, map[string]any{"TITLE": "Barn owl &quot;Luna&quot; print 🦉", "DESCRIPTION": "A print of Luna*\r\n\r\n• A4\r\n• 300 gsm\r\n~~~~~~\r\n# not a heading\r\nline two <b>x</b>", "PRICE": "24.00", "CURRENCY_CODE": "USD",
		"QUANTITY": "7", "TAGS": "barn_owl,wall_art,Barn_Owl", "MATERIALS": "cotton_paper,ink", "IMAGE1": "https://i.etsystatic.com/1.jpg", "IMAGE2": "", "IMAGE3": "https://i.etsystatic.com/3.jpg", "SKU": "OWL-1"})
	if l.Title != `Barn owl "Luna" print 🦉` || l.Price != "24.00" || l.Currency != "usd" || l.Stock == nil || *l.Stock != 7 || l.Kind != "physical" || l.Key != "sku:owl-1" || l.Problem != "" {
		t.Errorf("%+v", l)
	}
	if want := "A print of Luna\\*\n\n- A4\n- 300 gsm\n\n\\# not a heading  \nline two \\<b\\>x\\</b\\>\n\n**Made of**: cotton paper, ink"; l.Description != want {
		t.Errorf("%q\nwant %q", l.Description, want)
	}
	if !reflect.DeepEqual(l.Tags, []string{"barn owl", "wall art"}) || !reflect.DeepEqual(l.Images, []string{"https://i.etsystatic.com/1.jpg", "https://i.etsystatic.com/3.jpg"}) {
		t.Errorf("%v %v", l.Tags, l.Images)
	}
	if l := one(t, map[string]any{"TITLE": "Planner SVG bundle", "PRICE": "3,50", "QUANTITY": "999"}); l.Kind != "digital" || l.Stock != nil || l.Price != "3.50" || l.Key != "title:planner svg bundle" {
		t.Errorf("%+v", l)
	}
	if l := one(t, map[string]any{"TITLE": "Mug", "PRICE": "18", "QUANTITY": "12", "VARIATION 1 TYPE": "Custom Property", "VARIATION 1 NAME": "Colour", "VARIATION 1 VALUES": "Blue,Dark_Green", "VARIATION 2 NAME": "Size", "VARIATION 2 VALUES": "S,L"}); len(l.Variants) != 4 || l.Variants[3] != (Variant{"Dark Green", "L"}) || !reflect.DeepEqual(l.Options, []string{"Colour", "Size"}) || l.Stock != nil || l.Note == "" {
		t.Errorf("%+v", l)
	}
	for want, r := range map[string]map[string]any{"no title": {"PRICE": "1"}, "cannot be read": {"TITLE": "A", "PRICE": "ask me"}} {
		if l := one(t, r); !strings.Contains(l.Problem, want) {
			t.Errorf("%q, want %q", l.Problem, want)
		}
	}
}

func TestListingsKeys(t *testing.T) {
	rows := Rows{}
	for i := range 4 {
		rows = append(rows, map[string]any{"TITLE": fmt.Sprintf("Print %d", i/2), "PRICE": "5", "SKU": []any{"A", "B", "", "SAME"}[i]})
	}
	rows = append(rows, map[string]any{"TITLE": "Print 1", "PRICE": "5", "SKU": "same"})
	ls, _ := Listings(names, rows)
	var got []string
	for _, l := range ls {
		got = append(got, l.Key+"|"+cut(l.Problem, 15))
	}
	if want := []string{"sku:a|", "sku:b|", "title:print 1|", "title:print 1|another listing", "title:print 1|another listing"}; !reflect.DeepEqual(got, want) {
		t.Errorf("%q", got)
	}
	if _, missing := Listings([]string{"Sale Date", "Order ID"}, rows); !reflect.DeepEqual(missing, []string{"title", "price"}) {
		t.Errorf("%v", missing)
	}
}

func TestOrders(t *testing.T) {
	cols := []string{"Sale Date", "Order ID", "Full Name", "Order Value", "Discount Amount", "Shipping Discount", "Shipping", "Sales Tax", "Order Total", "Status", "Currency", "Adjusted Order Total"}
	row := func(day, id, value, off, post, tax, total, status, kept string) map[string]any {
		return map[string]any{"Sale Date": day, "Order ID": id, "Full Name": "Jo Private", "Order Value": value, "Discount Amount": off, "Shipping": post, "Sales Tax": tax, "Order Total": total, "Status": status, "Currency": "USD", "Adjusted Order Total": kept}
	}
	s := Orders(cols, Rows{
		row("11/03/26", "1", "40.00", "4.00", "5.00", "3.30", "44.30", "", ""),
		row("11/29/26", "2", "1,020.10", "0", "0", "0", "1,020.10", "", ""),
		row("11/29/26", "2", "1,020.10", "0", "0", "0", "1,020.10", "", ""), // the same order twice
		row("12/01/26", "3", "10.00", "0", "2.00", "1.00", "13.00", "Canceled", ""),
		row("12/02/26", "4", "10.00", "0", "2.00", "1.00", "13.00", "", "8.00"), // five given back
	})
	if want := []Month{{"2026-11", 2, "1061.10", "2026-11-29"}, {"2026-12", 1, "7.00", "2026-12-02"}}; !reflect.DeepEqual(s.Months, want) || s.Total != "1068.10" || s.Currency != "usd" || s.Skipped != 2 || s.Problem != "" {
		t.Errorf("%+v", s)
	}
	if strings.Contains(fmt.Sprintf("%+v", s), "Private") {
		t.Error("a buyer's name came along")
	}
	if s := Orders([]string{"TITLE", "PRICE"}, nil); len(s.Missing) != 2 {
		t.Errorf("%+v", s)
	}
}
