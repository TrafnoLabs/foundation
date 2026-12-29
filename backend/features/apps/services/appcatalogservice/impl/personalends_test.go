package impl

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/identity"
)

// held is who is held in the home, "all" for everybody, and with what.
func (h *home) heldFor() string {
	h.t.Helper()
	r := h.s.Holds(appcatalogservice.HoldsArgs{ServiceArgs: h.server()})
	h.ok(r.Common)
	var out []string
	for _, x := range r.Holds {
		if x.TenantID != h.id || x.App == catalog.PersonalPlan {
			continue
		}
		who := "all"
		if x.UserID != 0 {
			who = fmt.Sprint(x.UserID)
		}
		out = append(out, who+" "+x.App)
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

// restarts is another process, which has looked at nothing yet.
func (h *home) restarts() { h.s.(*service).looked.Store(0) }

// day passes, and the server looks twice, over a restart.
func (h *home) on(d int) {
	h.t.Helper()
	h.now = start.AddDate(0, 0, d)
	h.restarts()
	h.keep()
	h.restarts()
	h.keep()
}

var start = time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC)

func (h *home) unsponsor(business uint64) {
	h.t.Helper()
	if err := h.db.Model(&identity.Tenant{}).Where("id = ?", business).Update("sponsors", false).Error; err != nil {
		h.t.Fatal(err)
	}
}

func (h *home) leaves(users ...uint64) {
	h.t.Helper()
	if err := h.db.Where("tenant_id = ? AND user_id IN ?", h.id, users).Delete(&identity.Membership{}).Error; err != nil {
		h.t.Fatal(err)
	}
}

// One of two whose business stops paying has 60 days, then reads and exports
// only; the other notices nothing, and a new business opens it at once
// (forge 79b-4).
func TestUnpaidPersonAlone(t *testing.T) {
	h := newHome(t)
	h.now = start
	h.leaves(23)
	first, second := h.sponsor(21), h.sponsor(22)
	h.on(0)
	h.unsponsor(second)
	h.on(1)
	h.is("mailed", h.mail[22], []string{"Your Personal plan in Home is no longer paid for"})
	h.is("nothing is held", h.heldFor(), "")
	me := h.sees(22).Tenants[0]
	if me.Held || me.FreeUntil == nil || !me.FreeUntil.Equal(start.AddDate(0, 0, 61)) {
		t.Errorf("free until %v, held %v", me.FreeUntil, me.Held)
	}
	h.on(53)
	h.is("not soon yet", len(h.mail[22]), 1)
	h.on(55)
	h.is("soon", len(h.mail[22]), 2)
	h.on(60)
	h.is("on the last day", h.heldFor(), "")
	h.on(62)
	h.is("after it", h.heldFor(), "22 docs, 22 till")
	h.is("told", h.mail[22][2:], []string{"You can read and export Home, and not change it"})
	h.is("the other hears nothing", len(h.mail[21]), 0)
	if x := h.sees(21).Tenants[0]; x.Held || x.FreeUntil != nil || x.By != "elsewhere" {
		t.Errorf("the other sees %+v", x)
	}
	h.on(900)
	h.is("deleted for one", len(h.ended), 0)

	third := h.sponsor(22)
	h.is("open at once", h.heldFor(), "")
	h.on(901)
	if x := h.sees(22).Tenants[0]; x.Held || x.FreeUntil != nil {
		t.Errorf("still %+v", x)
	}
	h.unsponsor(third) // and begins again
	h.on(902)
	h.is("60 days again", h.heldFor(), "")
	h.is("told again", len(h.mail[22]), 4)

	h.unsponsor(first)
	h.on(1000)
	h.is("both: 22 is held, 21 has days left", h.heldFor(), "22 docs, 22 till")
	h.on(1061)
	h.is("everybody", h.heldFor(), "all docs, all till")
	h.buys(22, h.id)
	h.is("one pays", h.heldFor(), "21 docs, 21 till")
	if x := h.sees(22).Tenants[0]; x.Held || x.By != "self" {
		t.Errorf("who paid sees %+v", x)
	}
}

// A business that stops within the hour, before the server went through every
// personal tenant again, leaves them the days it would have a day later
// (forge 79e-1).
func TestUnpaidWithinTheHour(t *testing.T) {
	h := newHome(t)
	h.leaves(22, 23)
	h.now = start
	h.keep() // the whole look, and the one five minutes later, before there is anything to see
	h.now = start.Add(6 * time.Minute)
	h.keep()
	business := h.sponsor(21)
	if err := h.db.Model(&identity.Membership{}).Where("tenant_id = ? AND user_id = ?", h.id, 21).Update("created_at", h.now).Error; err != nil {
		t.Fatal(err)
	}
	h.now = h.now.Add(time.Minute)
	h.keep()
	h.unsponsor(business)
	h.now = h.now.Add(time.Minute)
	h.keep()
	if me := h.sees(21).Tenants[0]; me.FreeUntil == nil || !me.FreeUntil.Equal(h.now.Add(catalog.FreeAfterBusiness)) {
		t.Errorf("free until %v", me.FreeUntil)
	}
	h.is("mailed", len(h.mail[21]), 1)
}

// Who paid themselves has the days of any subscription, and so have those
// they paid for; and one never covered is held to nothing.
func TestUnpaidAfterPaying(t *testing.T) {
	h := newHome(t)
	h.now = start
	h.leaves(23)
	h.on(0)
	h.on(200)
	h.is("never paid for", h.heldFor(), "")
	h.is("nor told", len(h.mail), 0)

	h.now = start
	sub := h.buys(21, h.id)
	h.must(21, "all", 0)
	h.must(22, "yes", 21)
	h.on(1)
	h.is("covered", h.heldFor(), "")
	h.mail = map[uint64][]string{}
	h.event(sub, "canceled", h.now)
	h.on(2)
	h.is("grace", h.heldFor(), "")
	h.is("told", fmt.Sprint(len(h.mail[21]), len(h.mail[22])), "1 1")
	ok, err := h.s.(*service).stillFree(t.Context(), h.id)
	h.is("the plan stays", fmt.Sprint(ok, err), "true <nil>")
	h.on(17)
	h.is("over", h.heldFor(), "all docs, all till")
	for _, x := range h.s.Holds(appcatalogservice.HoldsArgs{ServiceArgs: h.server()}).Tell {
		if x.TenantID == h.id {
			t.Errorf("told in the tenant too: %+v", x)
		}
	}
}

// A mail that cannot go out, as while the server starts, is not lost.
func TestUnpaidToldLater(t *testing.T) {
	h := newHome(t)
	h.now = start
	work := h.sponsor(21)
	h.on(0)
	h.unsponsor(work)
	h.noMail = true
	h.on(1)
	h.noMail = false
	h.keep()
	h.is("not again at once", len(h.mail[21]), 0)
	h.now = h.now.Add(6 * time.Minute)
	h.keep()
	h.keep()
	h.is("told", h.mail[21], []string{"Your Personal plan in Home is no longer paid for"})
	h.is("the days stay", h.sees(21).Tenants[0].FreeUntil.Equal(start.AddDate(0, 0, 61)), true)
}

// Nobody paid for in a year: three warnings, and gone; paying at any time
// before keeps it, and one who cannot be told keeps it too.
func TestUnpaidTenantGoes(t *testing.T) {
	h := newHome(t)
	h.now = start
	h.leaves(23)
	work, other := h.sponsor(21), h.sponsor(22)
	h.on(0)
	h.unsponsor(work)
	h.unsponsor(other)
	h.on(1) // free until 61, kept until 426
	goodbyes := func() (n int) {
		for _, m := range h.mail[22] {
			if strings.Contains(m, "is deleted on") {
				n++
			}
		}
		return n
	}
	h.on(334)
	h.is("91 days and more before", goodbyes(), 0)
	h.noMail = true
	h.on(337)
	h.is("nobody reached", goodbyes(), 0)
	h.noMail = false
	h.on(338)
	h.is("the first", goodbyes(), 1)
	me := h.sees(22).Tenants[0]
	if me.Goes == nil || me.Goes.Before(h.now.AddDate(0, 0, 88)) {
		t.Fatalf("goes on %v", me.Goes)
	}
	h.on(380)
	h.is("between", goodbyes(), 1)

	h.buys(21, h.id)
	h.on(385)
	h.is("paid: no day", h.sees(22).Tenants[0].Goes == nil, true)
	h.event(slices.Collect(func(yield func(string) bool) {
		for id := range h.subs {
			yield(id)
		}
	})[0], "canceled", h.now)
	h.on(386)
	h.on(660)
	h.is("begun again", goodbyes(), 1)
	h.on(765) // 385 + 14 days, kept until 764: the server was off
	h.is("the first again", goodbyes(), 2)
	h.is("not gone late without its warnings", len(h.ended), 0)
	h.on(765 + 62)
	h.is("the second", goodbyes(), 3)
	h.on(765 + 86)
	h.is("the last", goodbyes(), 4)
	h.on(765 + 89)
	h.is("the day before", len(h.ended), 0)
	h.on(765 + 93)
	h.is("gone, once", h.ended, []uint64{h.id})
}

// What a person offers by hand keeps it, and nothing is held where the plan
// is not sold.
func TestUnpaidKept(t *testing.T) {
	h := newHome(t)
	h.now = start
	h.leaves(22, 23)
	work := h.sponsor(21)
	h.on(0)
	h.unsponsor(work)
	h.on(1)
	h.on(70)
	h.is("held", h.heldFor(), "all docs, all till")
	h.ok(h.s.SetSale(appcatalogservice.SetSaleArgs{ServiceArgs: h.as(1, 5), Item: plan}).Common)
	h.is("not sold any more", h.heldFor(), "")
	h.ok(h.s.SetSale(appcatalogservice.SetSaleArgs{ServiceArgs: h.as(1, 5), Item: plan, Plan: true}).Common)
	h.is("sold again", h.heldFor(), "all docs, all till")
	h.make(&catalog.OfferTenant{TenantID: h.id, AppID: "docs"})
	h.make(&catalog.Offer{AppID: "docs", Audience: catalog.OfferSelected})
	h.is("one app is offered", h.heldFor(), "all till")
	h.on(500)
	h.is("so it is kept", len(h.ended), 0)
}

// Who is paid for has what the plan holds, and still in the free days after;
// then no more, until somebody pays again (forge 79b-5).
func TestCovers(t *testing.T) {
	h := newHome(t)
	h.now = start
	covers := func(tenant, user uint64) bool {
		t.Helper()
		r := h.s.Covers(appcatalogservice.CoversArgs{ServiceArgs: h.server(), TenantID: tenant, UserID: user})
		h.ok(r.Common)
		return r.Covered
	}
	h.leaves(23)
	first, second := h.sponsor(21), h.sponsor(22)
	h.on(0)
	h.is("both are paid for", []bool{covers(h.id, 21), covers(h.id, 22)}, []bool{true, true})
	h.is("not in a business, nor who is not there", []bool{covers(first, 21), covers(h.id, 23), covers(999, 21)}, []bool{false, false, false})
	h.unsponsor(second)
	h.on(1)
	h.is("in the free days", covers(h.id, 22), true)
	h.on(62)
	h.is("after them", []bool{covers(h.id, 21), covers(h.id, 22)}, []bool{true, false})
	if r := h.s.Covers(appcatalogservice.CoversArgs{ServiceArgs: h.as(21, h.id), TenantID: h.id, UserID: 21}); r.Common.Code != 403 {
		t.Errorf("a person asked: %d", r.Common.Code)
	}
}
