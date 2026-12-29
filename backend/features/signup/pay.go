package signup

import (
	"cmp"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/guest"
	"github.com/SgtFlame/foundation/backend/features/text/storehtml"
)

// selling reads what is on sale, which is nothing while cards cannot be
// taken for it. A visitor is not told why; whoever gives places is.
func (v *visit) selling() (err error) {
	if v.sale, err = v.d.Offers(v.ctx); err != nil || len(v.sale.Offers)+len(v.sale.Plans) == 0 {
		return err
	}
	if why := v.d.Shop.Ready(v.ctx, sold(v.sale)); why != nil {
		log.Warn(v.ctx, "the sign-up page is closed: %v", why)
		v.sale = appcatalogservice.SignUpOffersResponse{}
	}
	return nil
}

// sold are the items on the page.
func sold(sale appcatalogservice.SignUpOffersResponse) (out []string) {
	for _, o := range sale.Offers {
		for _, it := range o.Items {
			out = append(out, it.Item)
		}
	}
	for _, it := range sale.Plans {
		out = append(out, it.Item)
	}
	return out
}

// next sends somebody to the page their sign-up is at, unless that is here.
func (v *visit) next(s *identity.SignUp, here string) bool {
	at := "/done"
	switch s.State {
	case identity.SignUpAsked:
		at = "/code"
	case identity.SignUpProved:
		at = "/pay"
	case identity.SignUpCard:
		at = "/card"
	}
	if at == here {
		return false
	}
	v.to(Path + at)
	return true
}

// order is what a sign-up is about to pay for.
type order struct {
	items []appcatalogservice.SaleItem // the bundle's, then the plan's
	first time.Time                    // when the card is first charged
}

// order checks that a proved sign-up can go on to its card, holding its
// place if it is a trial; when it cannot, the page says why and it is nil.
func (v *visit) order(s *identity.SignUp) *order {
	if v.st.Stopped { // meanwhile (forge 88k-5): only who is at the card goes on
		v.closed(s.App, s.Campaign)
		return nil
	}
	items, plan := v.chosen(*s)
	if items == nil {
		v.say(http.StatusConflict, "This has changed", "What you chose is no longer offered that way. Nothing was charged: please choose again.")
		return nil
	}
	if shut, err := v.shut(s.Email); err != nil {
		v.trouble(err)
		return nil
	} else if shut {
		v.say(http.StatusConflict, "This account is closed", "The Axiom account with this address cannot be used, so nothing can be added to it. Please write to us, or sign up with another address.")
		return nil
	}
	if s.App == PlanOnly {
		if has, err := identity.HasAccount(v.d.DB.WithContext(v.ctx), s.Email); err != nil {
			v.trouble(err)
			return nil
		} else if has {
			v.say(http.StatusConflict, "You have an account already", "There is an Axiom account with this address. Sign in to it and open Account › Tenants, where you get your personal tenant. If you never signed in, use the link in our last email. Nothing was charged.")
			return nil
		}
	}
	if n, err := v.d.today(v.ctx); err != nil {
		v.trouble(err)
		return nil
	} else if n >= int64(v.st.TenantsPerDay) {
		dayFull.Add(1)
		v.say(http.StatusServiceUnavailable, "Please come back tomorrow", "We open only so many workspaces a day, and today's are taken. Nothing was charged.")
		return nil
	}
	first := v.d.now()
	if s.Trial {
		var had int64
		if err := v.d.DB.WithContext(v.ctx).Model(&identity.SignUp{}).Where("email_key = ? AND trial = ? AND tenant_id <> 0", s.EmailKey, true).Count(&had).Error; err != nil {
			v.trouble(err)
			return nil
		}
		if had > 0 {
			v.hadTrial(s)
			return nil
		}
		free, err := v.free()
		if err != nil {
			v.trouble(err)
			return nil
		}
		_, err = v.d.Places.Hold(v.ctx, strconv.FormatUint(s.ID, 10), s.Email, s.Name, s.App, free)
		switch {
		case errors.Is(err, ErrNoPlace):
			v.full(*s)
			return nil
		case codeOf(err) == "trial_running":
			v.hadTrial(s)
			return nil
		case err != nil:
			v.trouble(err)
			return nil
		}
		first = first.AddDate(0, 0, v.st.TrialDays)
	}
	return &order{items: append(items, plan...), first: first}
}

// charges are the prices in words, such as "$12.00 a month for Ideas and
// $5.00 a month for Personal".
func (v *visit) charges(items []appcatalogservice.SaleItem) string {
	out := []string{}
	for _, it := range items {
		out = append(out, v.amount(it)+" for "+it.Name)
	}
	return strings.Join(out, " and ")
}

// terms are what somebody agrees to before they give a card.
func (v *visit) terms(s *identity.SignUp, o *order) string {
	what := "I agree that my card is charged " + v.charges(o.items)
	if s.Trial {
		what += ", for the first time on " + day(o.first) + " when my free trial ends,"
	} else {
		what += ", for the first time today,"
	}
	return what + " and again each time until I cancel. I can cancel online at any time."
}

func day(t time.Time) string { return t.Format("January 2, 2006") }

// payPage is the last page before the card: what is paid and when. A
// trial's place is held from here.
func payPage(v *visit) {
	s := v.mine()
	if s == nil || v.next(s, "/pay") {
		return
	}
	if o := v.order(s); o != nil {
		v.showPay(http.StatusOK, s, o, "")
	}
}

func (v *visit) showPay(status int, s *identity.SignUp, o *order, problem string) {
	page := view{Page: "pay", Title: "One more step", Trial: s.Trial, TrialDays: v.st.TrialDays, Email: s.Email, Work: s.Workspace, First: day(o.first), Back: Path,
		Agree: v.terms(s, o), Charged: o.first.Format("2006-01-02"), Problem: problem, Total: v.total(o.items),
		Terms: v.st.Terms, Privacy: v.st.Privacy}
	for _, it := range o.items {
		page.Lines = append(page.Lines, line{What: it.Name, Price: v.amount(it)})
	}
	page.Alone = s.App == PlanOnly
	n, err := v.accounts(s.Email)
	if err != nil {
		v.trouble(err)
		return
	}
	page.HaveAnAcct = n > 0
	v.draw(status, page)
}

func (v *visit) hadTrial(s *identity.SignUp) {
	page := view{Page: "full", Title: "You have had your free trial", Lead: "There is one for each person. Nothing was charged."}
	if v.st.Subscribe {
		page.Back = Path + "/" + url.PathEscape(s.App) + "?plan=subscribe"
	}
	v.draw(http.StatusConflict, page)
}

// shut tells whether an address has only accounts that were disabled.
func (v *visit) shut(email string) (bool, error) {
	var all []identity.User
	err := v.d.DB.WithContext(v.ctx).Select("id", "disabled", "password_hash").Where("LOWER(email) = ?", email).Find(&all).Error
	return len(all) > 0 && !slices.ContainsFunc(all, func(u identity.User) bool {
		return !u.Disabled || u.PasswordHash == identity.NoPasswordInvited // whose invitation was taken back
	}), err
}

// pay takes the yes to being charged, and goes on to Stripe's form.
func pay(v *visit) {
	s := v.mine()
	if s == nil || v.next(s, "/pay") {
		return
	}
	o := v.order(s)
	if o == nil {
		return
	}
	f := v.c.Request.PostForm
	switch {
	case f.Get("agree") != "yes":
		v.showPay(http.StatusUnprocessableEntity, s, o, "Tick the box to go on: we may not charge a card that renews without it.")
		return
	case f.Get("terms") != v.terms(s, o): // a price changed, or midnight passed
		v.showPay(http.StatusConflict, s, o, "This has changed since you opened the page. Read it again before you go on.")
		return
	}
	id := strconv.FormatUint(s.ID, 10)
	items := []string{}
	for _, it := range o.items {
		items = append(items, it.Item)
	}
	who, err := v.d.Shop.Customer(v.ctx, Customer{ID: "signup-" + id, Name: cmp.Or(s.Workspace, s.Name), Person: s.Name, Email: s.Email, Items: items})
	if err != nil {
		v.trouble(err)
		return
	}
	at := v.d.now()
	until := at.Add(formTime)
	set := map[string]any{"state": identity.SignUpCard, "seller": v.sale.Seller, "connection": who.Shop.Connection, "customer": who.Customer, "price": "", "plan_price": "", "preset": o.items[0].Preset,
		"agreed": v.terms(s, o), "agreed_at": at, "agreed_from": guest.ClientIP(v.c), "charges": v.charges(o.items), "trial_days": 0, "first_charge": o.first,
		"try": s.Try + 1, "session": "", "session_until": until, "elsewhere": false, "next_at": at.Add(time.Minute), "problem": "", "attempts": 0}
	if s.Trial {
		set["trial_days"] = v.st.TrialDays
	}
	args := features.ServiceArgs{Ctx: v.ctx, Principal: features.ServicePrincipal(features.LocalTenantID)}
	kept := *s
	kept.Customer = who.Customer
	for i, it := range o.items {
		p := who.Price(it)
		if p == "" {
			v.trouble(errors.New("Stripe's price of " + it.Name + " is not the one on the page"))
			return
		}
		field, what, personal := "price", "", false
		if it.Plan {
			field, personal = "plan_price", true
			if i > 0 {
				what = "plan"
			}
		}
		set[field] = p
		// kept for them before they pay, so that no one else's it becomes
		if err := failed("what is paid for cannot be kept", v.d.Shop.Reserve(v.d.purchase(args, kept, what, it.Item, personal)).Common); err != nil {
			v.trouble(err)
			return
		}
	}
	if err := v.d.DB.WithContext(v.ctx).Model(&identity.SignUp{}).Where("id = ? AND state = ? AND try = ?", s.ID, identity.SignUpProved, s.Try).Updates(set).Error; err != nil {
		v.trouble(err)
		return
	}
	v.to(Path + "/card") // also when another window of theirs was first
}

// cardPage is Stripe's form inside a page, which may be loaded again until
// it is paid or runs out.
func cardPage(v *visit) {
	s := v.mine()
	if s == nil || v.next(s, "/card") {
		return
	}
	c, err := v.d.open(v.ctx, s)
	if err != nil {
		v.trouble(err)
		return
	}
	page := view{Page: "card", Title: "Your card", Trial: s.Trial, Agree: s.Charges}
	if s.FirstCharge != nil {
		page.First = day(*s.FirstCharge)
	}
	switch {
	case c.Status != "open":
		v.to(Path + "/done")
		return
	case c.ClientSecret != "":
		page.Key, page.Secret = c.PublishableKey, c.ClientSecret
		page.Script = template.HTML(`<script src="` + storehtml.StripeJS + `"></script><script>` + storehtml.PayScript + `</script>`) //nolint:gosec // our own
	case strings.HasPrefix(c.URL, "https://"):
		page.Away, page.Refresh = c.URL, 1
	default:
		v.trouble(errors.New("Stripe gave neither a form nor a page for a sign-up's card"))
		return
	}
	v.draw(http.StatusOK, page)
}

// close ends an open form, so that nothing can be paid on it any more, and
// reports whether it did: it is not when it was paid just now.
func (v *visit) close(s *identity.SignUp) (bool, error) {
	if s.Session == "" {
		return true, nil
	}
	w := &work{d: v.d, ctx: v.ctx, s: *s}
	_, err := stripe[struct{}](w, "checkout.expire", map[string]any{"id": s.Session})
	if err == nil {
		return true, nil
	}
	c, e := stripe[struct{ Status string }](w, "checkout.get", map[string]any{"id": s.Session})
	if e == nil && c.Status == "complete" {
		return false, nil
	}
	return c.Status == "expired", errors.Join(err, e)
}

// elsewhere is for a browser that does not open Stripe's form: another is
// opened on Stripe's own page.
func elsewhere(v *visit) {
	s := v.mine()
	if s == nil {
		return
	}
	if s.State != identity.SignUpCard {
		v.next(s, "")
		return
	}
	v.instead(s, map[string]any{"try": s.Try + 1, "session": "", "session_until": v.d.now().Add(formTime), "elsewhere": true}, "/card")
}

// back is for somebody who wants to choose again.
func back(v *visit) {
	s := v.mine()
	if s == nil {
		return
	}
	if s.State != identity.SignUpCard || v.c.Request.Method != http.MethodPost {
		v.next(s, "")
		return
	}
	v.instead(s, map[string]any{"state": identity.SignUpProved, "session": "", "session_until": nil, "elsewhere": false}, "/pay")
}

// instead closes the form that is open and goes on with something else.
func (v *visit) instead(s *identity.SignUp, set map[string]any, next string) {
	ok, err := v.close(s)
	if !ok && err != nil {
		v.trouble(err)
		return
	}
	if ok {
		if err := v.d.DB.WithContext(v.ctx).Model(&identity.SignUp{}).Where("id = ? AND state = ? AND try = ?", s.ID, identity.SignUpCard, s.Try).Updates(set).Error; err != nil {
			v.trouble(err)
			return
		}
	} else {
		next = "/done"
	}
	v.to(Path + next)
}

// donePage follows a sign-up from the card into its workspace. What
// happened is read from Stripe, whatever this browser says.
func donePage(v *visit) {
	s := v.mine()
	if s == nil {
		return
	}
	if s.State == identity.SignUpCard || s.State == identity.SignUpPaid && s.Attempts == 0 {
		v.d.Work(v.ctx, s.ID)
		if s = v.mine(); s == nil {
			return
		}
	}
	switch s.State {
	case identity.SignUpDone:
		r := v.d.Shop.Make(v.d.workspace(features.ServiceArgs{Ctx: v.ctx, Principal: features.ServicePrincipal(features.LocalTenantID)}, *s, false))
		if r.Common.ErrorCode == "invitation_cancelled" {
			v.say(http.StatusGone, "This workspace is no longer there", "It was taken away after it was made.")
			return
		}
		if err := failed("the way into a workspace cannot be read", r.Common); err != nil {
			v.trouble(err)
			return
		}
		v.to(r.URL)
	case identity.SignUpPaid:
		page := view{Page: "wait", Title: "Making your workspace", Lead: "Your card was taken. This takes a few seconds; the page goes on by itself.", Refresh: 2}
		if s.Attempts > 0 {
			page.Lead, page.Refresh = "Your card was taken. This takes longer than it should. You can close this page: we email "+s.Email+" when your workspace is ready.", 10
		}
		v.draw(http.StatusOK, page)
	case identity.SignUpUndo, identity.SignUpRefused, identity.SignUpUndone:
		switch s.Why {
		case whyCard:
			v.hadTrial(s)
		case whyDisabled:
			v.say(http.StatusConflict, "This account is closed", "The Axiom account with this address cannot be used, so no workspace was made. The subscription is canceled, and whatever was charged goes back to your card.")
		default:
			v.say(http.StatusServiceUnavailable, "Your workspace could not be made", "Something went wrong on our side. The subscription is canceled, and whatever was charged goes back to your card. We have been told.")
		}
	case identity.SignUpCard:
		c, err := v.d.open(v.ctx, s)
		switch {
		case err != nil:
			v.trouble(err)
		case c.Status == "open": // they came back without paying
			v.to(Path + "/card")
		default: // another process reads it now
			v.draw(http.StatusOK, view{Page: "wait", Title: "One moment", Refresh: 2})
		}
	default:
		v.next(s, "")
	}
}
