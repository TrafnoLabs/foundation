package impl

import (
	"context"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
)

func TestSignUpOffers(t *testing.T) {
	h := newShop(t)
	read := func() appcatalogservice.SignUpOffersResponse {
		t.Helper()
		r := h.s.SignUpOffers(appcatalogservice.SignUpOffersArgs{ServiceArgs: h.server()})
		h.ok(r.Common)
		return r
	}
	if r := read(); r.Seller != 0 || len(r.Offers)+len(r.Plans) != 0 {
		t.Errorf("offered with no seller: %+v", r)
	}
	item := func(id, rate, every string) appcatalogservice.SaleItem {
		return appcatalogservice.SaleItem{Item: id, Name: id, Rate: rate, Interval: every}
	}
	gone := item("i-gone", "1.00", "month")
	gone.Ended = true
	deps := h.s.(*service).deps
	h.s.(*service).deps = func() Deps {
		d := deps()
		d.Selling = func(context.Context, uint64) (appcatalogservice.Shop, error) {
			return appcatalogservice.Shop{Currency: "usd", Items: []appcatalogservice.SaleItem{item("i-sell", "39.00", "month"), item("i-year", "120.00", "year"), item("i-write", "12.00", "month"),
				item("i-more", "3.00", "month"), item("i-me", "5.00", "month"), item("i-hidden", "2.00", "month"), gone}}, nil
		}
		return d
	}
	h.sells()
	if r := read(); len(r.Offers)+len(r.Plans) != 0 {
		t.Errorf("offered without being put on the page: %+v", r)
	}
	set := func(a appcatalogservice.SetSaleArgs) appcatalogservice.SetSaleResponse {
		a.ServiceArgs = h.as(1, 5)
		return h.s.SetSale(a)
	}
	for _, a := range []appcatalogservice.SetSaleArgs{
		{Item: "i-sell", App: "sell", SignUp: true},
		{Item: "i-year", App: "write", SignUp: true, Trial: true},
		{Item: "i-write", App: "write", SignUp: true, Trial: true, Preset: "writer"},
		{Item: "i-gone", App: "write", SignUp: true, Trial: true},
		{Item: "i-hidden", App: "write", Trial: true}, // a trial needs the page
		{Item: "i-me", Plan: true, SignUp: true, Trial: true},
	} {
		h.ok(set(a).Common)
	}
	if r := set(appcatalogservice.SetSaleArgs{Item: "i-more", App: "write", Extra: true, SignUp: true}); r.Common.Code != 400 {
		t.Errorf("more people were put on the page: %+v", r.Common)
	}
	r := read()
	if r.Seller != 5 || r.Currency != "usd" || len(r.Offers) != 2 || len(r.Plans) != 1 {
		t.Fatalf("%+v", r)
	}
	w, s, me := r.Offers[0], r.Offers[1], r.Plans[0]
	if w.App != "write" || len(w.Holds) != 2 || len(w.Items) != 2 || w.Items[0].Item != "i-write" || w.Items[0].Preset != "writer" || !w.Items[0].Trial || w.Items[1].Item != "i-year" {
		t.Errorf("write: %+v", w)
	}
	if s.App != "sell" || s.Items[0].Trial {
		t.Errorf("sell: %+v", s)
	}
	if me.Item != "i-me" || me.App != "" || !me.Plan || me.Trial {
		t.Errorf("the plan: %+v", me)
	}
	// Administrators see what was said; the offers are for the server alone
	sales := h.s.Sales(appcatalogservice.SalesArgs{ServiceArgs: h.as(1, 5)})
	h.ok(sales.Common)
	for _, it := range sales.Items {
		if it.Item == "i-hidden" && (it.SignUp || it.Trial) || it.Item == "i-write" && !(it.SignUp && it.Trial) {
			t.Errorf("shown: %+v", it)
		}
	}
	if r := h.s.SignUpOffers(appcatalogservice.SignUpOffersArgs{ServiceArgs: h.as(1, 5)}); r.Common.Code != 403 {
		t.Errorf("a person read the offers: %d", r.Common.Code)
	}
	// A plan paid for opens nothing and breaks nothing
	h.send("s1", active("Ana", "i-me", h.now.AddDate(0, 1, 0)))
	h.join("s1", 10)
	if h.offered("write", 10) {
		t.Error("a person's plan opened a bundle")
	}
	h.ok(set(appcatalogservice.SetSaleArgs{Item: "i-me"}).Common)
	if r := read(); len(r.Plans) != 0 {
		t.Error("the plan is still sold")
	}
}
