package signup

import (
	"context"
	"crypto/hmac"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	gtmsignups "github.com/SgtFlame/foundation/backend/features/gtm/signups"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/guest"
	"github.com/SgtFlame/foundation/backend/features/payments"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
	"github.com/SgtFlame/foundation/backend/features/text/storehtml"
)

// The end of a free trial (forge 88k-4a, documentation/SignUp.md): whoever
// pays is written to a week before their card is charged, with a page where
// they cancel without signing in, and what a trial that ended unpaid left of
// its AI is taken back.

const (
	// RemindBefore is how long before the first charge the mail goes out.
	RemindBefore = 7 * 24 * time.Hour
	// remindAnyway is when it goes out though the card cannot be read.
	remindAnyway = 5 * 24 * time.Hour
)

// Trials sees to every trial that ends soon or has ended, in whichever
// process. What fails is tried again the next time.
func Trials(ctx context.Context, d Deps) error {
	var rows []identity.SignUp
	if err := d.DB.WithContext(ctx).Where("trial = ? AND state = ? AND tenant_id <> 0 AND subscription <> '' AND (lifted_at IS NULL OR ended_at IS NOT NULL)", true, identity.SignUpDone).Find(&rows).Error; err != nil {
		return err
	}
	now := d.now()
	for part := range slices.Chunk(rows, 500) {
		ids := make([]string, len(part))
		for i, s := range part {
			ids[i] = s.Subscription
		}
		var list []catalog.Entitlement
		if err := d.DB.WithContext(ctx).Where("subscription IN ?", ids).Find(&list).Error; err != nil {
			return err
		}
		for _, s := range part {
			i := slices.IndexFunc(list, func(e catalog.Entitlement) bool { return e.SellerID == s.Seller && e.Subscription == s.Subscription })
			if i < 0 || tenancy.Gone(s.TenantID) || tenancy.Closed(s.TenantID) && !tenancy.Suspended(s.TenantID) {
				continue
			}
			if err := d.ending(ctx, s, list[i], now); err != nil && ctx.Err() == nil {
				log.With("signUpId", s.ID).Warn(ctx, "a trial's end was not seen to: %v", err)
			}
		}
	}
	return nil
}

func (d Deps) ending(ctx context.Context, s identity.SignUp, e catalog.Entitlement, now time.Time) error {
	keep := func(field string, v any) error {
		return d.DB.WithContext(ctx).Model(&identity.SignUp{}).Where("id = ?", s.ID).UpdateColumn(field, v).Error
	}
	key := "trial:" + strconv.FormatUint(s.TenantID, 10)
	switch standing, _ := e.Standing(now); {
	case s.LiftedAt != nil: // paid for after it had ended
		if err := d.Shop.GiveBack(ctx, s.TenantID, key); err != nil {
			return err
		}
		return d.DB.WithContext(ctx).Model(&identity.SignUp{}).Where("id = ?", s.ID).UpdateColumns(map[string]any{"ended_at": nil, "remove_on": nil, "warned": 0}).Error
	case standing == catalog.StandingStopped && s.EndedAt == nil:
		if err := d.Shop.TakeBack(ctx, s.TenantID, key); err != nil {
			return err
		}
		return keep("ended_at", now)
	case e.Status == "trialing" && e.PaidUntil != nil && e.PaidUntil.After(now) && e.PaidUntil.Sub(now) <= RemindBefore &&
		(s.RemindedFor == nil || !s.RemindedFor.Equal(*e.PaidUntil)):
		if sent, err := d.remind(ctx, s, *e.PaidUntil, now); err != nil || !sent {
			return err
		}
		return keep("reminded_for", *e.PaidUntil)
	}
	return nil
}

// payer is somebody who may pay for a workspace and cancel its trial; User
// is 0 for whoever signed up, where only they are written to.
type payer struct {
	User  uint64
	Email string
}

// payers are who is written to about a trial's end: a business's Owners and
// Administrators, and of a personal tenant, or one without either, whoever
// signed up, at the address they gave for it.
func (d Deps) payers(ctx context.Context, s identity.SignUp) ([]payer, error) {
	var t identity.Tenant
	if err := d.DB.WithContext(ctx).Where("id = ?", s.TenantID).Limit(1).Find(&t).Error; err != nil {
		return nil, err
	}
	if t.ID == 0 {
		return nil, nil
	}
	if !t.Personal() {
		ids, err := d.Shop.Owners(ctx, s.TenantID)
		if err != nil {
			return nil, err
		}
		var users []identity.User
		if err := d.DB.WithContext(ctx).Select("id", "email").Where("id IN ? AND email <> '' AND disabled = ?", ids, false).Order("id").Find(&users).Error; err != nil {
			return nil, err
		}
		if len(users) > 0 {
			out := make([]payer, len(users))
			for i, u := range users {
				out[i] = payer{User: u.ID, Email: u.Email}
			}
			return out, nil
		}
	}
	return []payer{{Email: s.Email}}, nil
}

// remind writes to whoever pays that their card is charged on end. It may be
// done again: each mail names itself, so a mail server gets it once. Nobody
// is written to while nothing will be charged.
func (d Deps) remind(ctx context.Context, s identity.SignUp, end, now time.Time) (sent bool, err error) {
	t, err := d.Shop.Trial(ctx, s.TenantID)
	if err != nil || t == nil || t.Ends {
		return false, err
	}
	card, err := d.card(ctx, s)
	if err != nil && end.Sub(now) > remindAnyway {
		return false, err
	}
	to, err := d.payers(ctx, s)
	if err != nil {
		return false, err
	}
	var failed error
	for _, p := range to {
		link, err := d.TrialLink(ctx, s.ID, p.User)
		if err != nil {
			return false, err
		}
		m := guest.Message{To: p.Email, Subject: "Your free trial of Axiom ends on " + day(end.UTC()),
			Body: d.reminder(s, *t, end, card, link),
			ID:   fmt.Sprintf("trial-end-%d-%d-%s", s.ID, p.User, end.UTC().Format("20060102"))}
		if err := d.Guest.Send(ctx, m); err != nil { // the others are written to all the same
			failed = errors.Join(failed, errors.New(strings.ReplaceAll(err.Error(), p.Email, "the address")))
		}
	}
	return failed == nil, failed
}

func (d Deps) reminder(s identity.SignUp, t appcatalogservice.Trial, end time.Time, card, link string) string {
	var b strings.Builder
	first, every := due(s, t)
	fmt.Fprintf(&b, "Hello,\n\nyour free trial of Axiom ends on %s. That day %s is charged %s%s, until you cancel.\n", day(end.UTC()), card, first, every)
	if len(t.Charges) > 1 {
		b.WriteString("\n")
		for _, c := range t.Charges {
			fmt.Fprintf(&b, "  %s: %s\n", c.Name, storehtml.Money(c.Amount, t.Currency)+" a "+c.Interval)
		}
	}
	if len(t.Stops) > 0 {
		fmt.Fprintf(&b, "\nYou canceled %s, which ends that day.\n", strings.Join(t.Stops, " and "))
	}
	fmt.Fprintf(&b, "\nIf you want to go on, you need do nothing.\n\nIf you do not, cancel here. You need not sign in, nothing is charged, and you can still use everything until that day:\n%s\n", link)
	fmt.Fprintf(&b, "\nTo pay with another card, sign in at %s/workbench and open Administration › Tenants › Applications.\n", strings.TrimRight(d.Base(), "/"))
	return b.String()
}

// due is what is charged when a trial ends, and how often from then on. A
// price that cannot be read is told as it was agreed to.
func due(s identity.SignUp, t appcatalogservice.Trial) (first, every string) {
	if len(t.Charges) == 0 {
		return s.Charges, ""
	}
	first = storehtml.Money(t.Total, t.Currency)
	if slices.ContainsFunc(t.Charges, func(c appcatalogservice.Charge) bool { return c.Interval != t.Charges[0].Interval }) {
		return first, ", and then each part again when its time is over"
	}
	return first, ", and the same every " + t.Charges[0].Interval
}

// card names the card that is charged, as its owner knows it.
func (d Deps) card(ctx context.Context, s identity.SignUp) (string, error) {
	w := &work{d: d, ctx: ctx, s: s}
	sub, err := stripe[payments.Subscription](w, "subscription.get", map[string]any{"id": s.Subscription})
	if err != nil {
		return "your card", err
	}
	if sub.Card == nil || sub.Card.Last4 == "" {
		return "your card", nil
	}
	brand := map[string]string{"visa": "Visa ", "mastercard": "Mastercard ", "amex": "American Express ", "discover": "Discover "}[sub.Card.Brand]
	return "your " + brand + "card ending in " + sub.Card.Last4, nil
}

// TrialLink is where user cancels a trial without signing in. It is only
// ever mailed to them, and works while they may pay for the workspace.
func (d Deps) TrialLink(ctx context.Context, id, user uint64) (string, error) {
	k, err := guest.Key(ctx, d.Guest.JetStream)
	if err != nil {
		return "", err
	}
	of := strconv.FormatUint(id, 10) + "." + strconv.FormatUint(user, 10)
	return strings.TrimRight(d.Base(), "/") + Path + "/trial/" + of + "." + sign(k, "trial", of), nil
}

// tried is the sign-up whose trial this link is for, or nil, which is then
// told.
func (v *visit) tried() *identity.SignUp {
	at := strings.LastIndex(v.c.Param("token"), ".")
	if at > 0 {
		of, mac := v.c.Param("token")[:at], v.c.Param("token")[at+1:]
		k, err := guest.Key(v.ctx, v.d.Guest.JetStream)
		if err != nil {
			v.trouble(err)
			return nil
		}
		if hmac.Equal([]byte(mac), []byte(sign(k, "trial", of))) {
			id, user, _ := strings.Cut(of, ".")
			var s identity.SignUp
			if err := v.d.DB.WithContext(v.ctx).Where("id = ? AND trial = ? AND tenant_id <> 0", id, true).Limit(1).Find(&s).Error; err != nil {
				v.trouble(err)
				return nil
			}
			if s.ID != 0 {
				may, err := v.d.payers(v.ctx, s)
				if err != nil {
					v.trouble(err)
					return nil
				}
				if slices.ContainsFunc(may, func(p payer) bool { return strconv.FormatUint(p.User, 10) == user }) {
					return &s
				}
			}
		}
	}
	v.draw(http.StatusNotFound, view{Page: "over", Title: "This link does not work any more", Lead: "Sign in to Axiom, and open Administration › Tenants › Applications to see how your subscription stands."})
	return nil
}

func trialPage(v *visit) {
	if s := v.tried(); s != nil {
		if t := v.trial(*s); t != nil {
			v.showTrial(http.StatusOK, *s, *t, "")
		}
	}
}

// trial is how it stands, or nil once it is over, which is then told.
func (v *visit) trial(s identity.SignUp) *appcatalogservice.Trial {
	t, err := v.d.Shop.Trial(v.ctx, s.TenantID)
	if err != nil {
		v.trouble(err)
		return nil
	}
	if t == nil {
		v.draw(http.StatusOK, view{Page: "over", Title: "This free trial is over", Lead: "Sign in to Axiom, and open Administration › Tenants › Applications to see how your subscription stands."})
	}
	return t
}

func (v *visit) showTrial(status int, s identity.SignUp, t appcatalogservice.Trial, problem string) {
	end := day(t.Until.UTC())
	page := view{Page: "trial", Problem: problem, Canceled: t.Ends, First: end}
	if t.Ends {
		page.Title = "Your free trial is canceled"
		page.Lead = "Nothing is charged. You can use everything until " + end + ". After that, what you made can be read and exported, but not changed."
		v.draw(status, page)
		return
	}
	first, every := due(s, t)
	page.Title = "Cancel your free trial?"
	page.Lead = "It ends on " + end + ". That day your card is charged " + first + every + ". If you cancel now, nothing is charged, and you can still use everything until then."
	for _, c := range t.Charges {
		page.Lines = append(page.Lines, line{What: c.Name, Price: storehtml.Money(c.Amount, t.Currency) + " a " + c.Interval})
	}
	if len(t.Charges) > 1 {
		page.Total = first
	}
	for _, id := range []string{"price", "missing", "hard", "unused", "other"} {
		page.Reasons = append(page.Reasons, reason{ID: id, Label: gtmsignups.Reasons[id]})
	}
	v.draw(status, page)
}

func cancelTrial(v *visit) {
	s := v.tried()
	if s == nil {
		return
	}
	t := v.trial(*s)
	if t == nil {
		return
	}
	f := v.c.Request.PostForm
	keep := f.Get("keep") == "yes"
	resp := v.d.Shop.Cancel(appcatalogservice.CancelTrialArgs{ServiceArgs: features.ServiceArgs{Ctx: v.ctx}, TenantID: s.TenantID, Keep: keep, Reason: f.Get("reason"), Text: f.Get("why")})
	if resp.Common.Code >= 300 {
		log.With("signUpId", s.ID).Error(v.ctx, log.Errorf("%s", resp.Common.Message), "a trial was not canceled from its page")
		v.showTrial(http.StatusServiceUnavailable, *s, *t, "That did not work, and nothing was changed. Please try again in a few minutes, or write to us.")
		return
	}
	t.Ends = !keep // Stripe's word of it may be on its way
	if !keep {
		v.showTrial(http.StatusOK, *s, *t, "")
		return
	}
	v.draw(http.StatusOK, view{Page: "over", Title: "Your free trial goes on", Lead: "Your card is charged on " + day(t.Until.UTC()) + ". You can still cancel until then, with the same link."})
}

// Left keeps why a workspace's trial was canceled, for the seller's Go to
// market app.
func Left(ctx context.Context, d Deps, tenant uint64, reason, text string) error {
	if text = clean(text, 500); gtmsignups.Reasons[reason] == "" {
		if text == "" {
			return nil
		}
		reason = "other"
	}
	return d.DB.WithContext(ctx).Model(&identity.SignUp{}).Where("tenant_id = ? AND trial = ? AND lifted_at IS NULL", tenant, true).
		Updates(map[string]any{"reason": reason, "reason_text": text, "told": ""}).Error
}
