package signup

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/guest"
	"github.com/SgtFlame/foundation/backend/features/identity/services/invitationservice"
	"github.com/SgtFlame/foundation/backend/features/payments"
)

// Shop is what signing up needs to take a card and make a workspace (forge
// 88k-3), each done as the server.
type Shop struct {
	// Ready answers nil when a card can be taken for the items, else why
	// not, which is for administrators.
	Ready func(ctx context.Context, items []string) error
	// Customer makes or finds whoever pays in the seller's Billing.
	Customer func(ctx context.Context, c Customer) (Account, error)
	// Stripe calls an operation of payments.stripe@1 on the seller's
	// connection.
	Stripe func(ctx context.Context, seller uint64, connection, operation string, args any) (json.RawMessage, *connectors.Error)
	// Reserve and Join join what is paid for to its workspace.
	Reserve func(args appcatalogservice.ReserveArgs) appcatalogservice.ReserveResponse
	Join    func(args appcatalogservice.JoinPurchaseArgs) appcatalogservice.JoinPurchaseResponse
	// Make makes the workspace, and Unmake takes it away again.
	Make   func(args invitationservice.SignUpArgs) invitationservice.SignUpResponse
	Unmake func(args invitationservice.CancelArgs) invitationservice.CancelResponse
	// Credits gives a trial its AI, once for a key.
	Credits func(ctx context.Context, tenant uint64, dollars float64, key string) error
	// TakeBack takes back what is left of the AI given under key, and
	// GiveBack gives that again, each once (forge 88k-4a).
	TakeBack func(ctx context.Context, tenant uint64, key string) error
	GiveBack func(ctx context.Context, tenant uint64, key string) error
	// Trial is how a workspace's trial stands, nil when it has none, and
	// Cancel cancels it or, with Keep, takes that back.
	Trial  func(ctx context.Context, tenant uint64) (*appcatalogservice.Trial, error)
	Cancel func(args appcatalogservice.CancelTrialArgs) appcatalogservice.CancelTrialResponse
	// Owners are the users who may pay for a workspace.
	Owners func(ctx context.Context, tenant uint64) ([]uint64, error)
	// Over tells whether the bundle's subscription of a workspace's trial has
	// stopped and nothing else gives what it gave (forge 88k-4b).
	Over func(ctx context.Context, tenant uint64, subscription string) (bool, error)
	// Delete deletes a workspace, whose data may go from removeAt on.
	Delete func(ctx context.Context, tenant uint64, removeAt time.Time) error
	// Alarm tells the administrators of something only they can see to.
	Alarm func(ctx context.Context, key, title, body string)
}

// Customer is who pays. Email is proved to be theirs.
type Customer struct {
	ID, Name, Person, Email string
	Items                   []string
}

// Account is a customer with what they are charged through.
type Account struct {
	Customer string `json:"customer"` // the CRM company
	Shop     struct {
		Connection string `json:"connection"`
		Prices     []struct {
			Item  string `json:"item"`
			Price string `json:"price"`
			Rate  string `json:"rate"`
		} `json:"prices"`
	} `json:"shop"`
}

// Price is Stripe's price of an item at its rate, or "".
func (a Account) Price(it appcatalogservice.SaleItem) string {
	for _, p := range a.Shop.Prices {
		if p.Item == it.Item && p.Rate == it.Rate {
			return p.Price
		}
	}
	return ""
}

const (
	// formTime is how long Stripe's form is open: Stripe's least is 30
	// minutes.
	formTime = 32 * time.Minute
	// giveUp is how long after the card a workspace may take; then all is
	// taken back.
	giveUp = time.Hour
	lease  = 3 * time.Minute
)

// Why something was taken back.
const (
	whyCard     = "card"     // the card or the mailbox has had its trial
	whyDisabled = "disabled" // the person's account is disabled
	whyAccount  = "account"  // they have an account, made meanwhile, so no personal tenant by signing up
	whyLate     = "late"     // it could not be finished
)

var working = []string{identity.SignUpCard, identity.SignUpPaid, identity.SignUpUndo}

// Sweep goes on with every sign-up that is due, in whichever process.
func Sweep(ctx context.Context, d Deps) error {
	var ids []uint64
	now := d.now()
	if err := d.DB.WithContext(ctx).Model(&identity.SignUp{}).Where("state IN ? AND next_at <= ? AND (lease_until IS NULL OR lease_until < ?)", working, now, now).
		Order("next_at").Limit(20).Pluck("id", &ids).Error; err != nil {
		return err
	}
	for _, id := range ids {
		d.Work(ctx, id)
	}
	return nil
}

// Work goes on with a sign-up as far as it gets now, unless another does.
// What went wrong is kept in its row, and tried again later.
func (d Deps) Work(ctx context.Context, id uint64) {
	now, me := d.now(), strconv.FormatUint(features.NewTSID(), 10)
	r := d.DB.WithContext(ctx).Model(&identity.SignUp{}).Where("id = ? AND state IN ? AND (lease_until IS NULL OR lease_until < ?)", id, working, now).
		Updates(map[string]any{"worker": me, "lease_until": now.Add(lease)})
	if r.Error != nil || r.RowsAffected == 0 {
		if r.Error != nil {
			log.Error(ctx, log.Wrap(r.Error), "a sign-up cannot be taken up")
		}
		return
	}
	w := &work{d: d, ctx: ctx, me: me, args: features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(features.LocalTenantID)}}
	if err := d.DB.WithContext(ctx).First(&w.s, id).Error; err != nil {
		log.Error(ctx, log.Wrap(err), "a sign-up cannot be read")
		return
	}
	var err error
	for {
		was := w.s.State
		if err = w.step(); err != nil || w.s.State == was {
			break
		}
	}
	if errors.Is(err, errLost) {
		return
	}
	next := map[string]any{"worker": "", "lease_until": nil, "problem": "", "attempts": 0, "next_at": d.now().Add(30 * time.Second)}
	if err != nil {
		log.With("signUpId", id).Warn(ctx, "a sign-up waits: %v", err)
		next["problem"], next["attempts"] = clean(err.Error(), 500), w.s.Attempts+1
		next["next_at"] = d.now().Add(min(5*time.Minute, time.Duration(1<<min(w.s.Attempts, 6))*5*time.Second))
	}
	if err := w.save(next); err != nil && !errors.Is(err, errLost) {
		log.Error(ctx, log.Wrap(err), "a sign-up's work cannot be put down")
	}
}

type work struct {
	d    Deps
	ctx  context.Context
	args features.ServiceArgs
	me   string
	s    identity.SignUp
}

var errLost = errors.New("another process goes on with it")

// save keeps what was done, while the work is still this one's.
func (w *work) save(set map[string]any) error {
	tx := w.d.DB.WithContext(w.ctx)
	if _, ends := set["lease_until"]; !ends {
		set["lease_until"] = w.d.now().Add(lease)
	}
	r := tx.Model(&identity.SignUp{}).Where("id = ? AND worker = ?", w.s.ID, w.me).Updates(set)
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected == 0 {
		return errLost
	}
	id := w.s.ID
	w.s = identity.SignUp{}
	return tx.First(&w.s, id).Error
}

func (w *work) id() string { return strconv.FormatUint(w.s.ID, 10) }

// key names something done for this sign-up, so that it is done once.
func (w *work) key(what string) string {
	if what == "" {
		return "signup-" + w.id()
	}
	return "signup-" + w.id() + "-" + what
}

func stripe[T any](w *work, operation string, args any) (T, error) {
	var out T
	raw, e := w.d.Shop.Stripe(w.ctx, w.s.Seller, w.s.Connection, operation, args)
	if e != nil {
		return out, e
	}
	return out, json.Unmarshal(raw, &out)
}

func failed(what string, r features.ServiceResponse) error {
	if r.Code < 300 {
		return nil
	}
	return log.Code(cmp.Or(r.ErrorCode, "failed")).Errorf("%s: %s", what, r.Message)
}

func (w *work) step() error {
	switch w.s.State {
	case identity.SignUpCard:
		return w.card()
	case identity.SignUpPaid:
		return w.make()
	case identity.SignUpUndo:
		return w.undo()
	}
	return nil
}

// card reads from Stripe what became of the form: a browser is never
// believed.
func (w *work) card() error {
	if w.s.Session == "" { // it never opened
		if w.s.SessionUntil != nil && w.d.now().Before(*w.s.SessionUntil) {
			return nil
		}
		return w.again()
	}
	c, err := stripe[payments.Session](w, "checkout.get", map[string]any{"id": w.s.Session})
	if err != nil {
		return err
	}
	switch {
	case c.Status == "expired":
		return w.again()
	case c.Status != "complete":
		return nil
	case c.Subscription == "":
		return log.Errorf("Stripe's session %s is complete without a subscription", c.ID)
	}
	return w.save(map[string]any{"state": identity.SignUpPaid, "subscription": c.Subscription, "paid_at": w.d.now()})
}

// again is after a form that ran out: they may open another.
func (w *work) again() error {
	if err := w.d.Places.Release(w.ctx, w.id()); err != nil {
		return err
	}
	return w.save(map[string]any{"state": identity.SignUpProved, "session": "", "session_until": nil, "elsewhere": false})
}

// takeBack begins to take back what was done.
func (w *work) takeBack(why string) error {
	return w.save(map[string]any{"state": identity.SignUpUndo, "why": why})
}

// claim keeps a card or a mailbox as this sign-up's: false when another had
// it.
func (w *work) claim(kind, what string) (bool, error) {
	k, err := guest.Key(w.ctx, w.d.Guest.JetStream)
	if err != nil {
		return false, err
	}
	key, tx := sign(k, "trial", kind, what), w.d.DB.WithContext(w.ctx)
	made := tx.Create(&identity.SignUpClaim{Key: key, SignUpID: w.s.ID}).Error
	if made == nil {
		return true, nil
	}
	var had identity.SignUpClaim
	if err := w.d.DB.WithContext(w.ctx).Where("key = ?", key).Limit(1).Find(&had).Error; err != nil || had.ID == 0 {
		return false, errors.Join(made, err)
	}
	return had.SignUpID == w.s.ID, nil
}

// make turns a card into a workspace. Every step may be done again.
func (w *work) make() error {
	if w.s.PaidAt != nil && w.d.now().After(w.s.PaidAt.Add(giveUp)) && w.s.Attempts > 2 { // a server that was off has its try
		opened := false
		if w.s.InvitationID != 0 { // its setup may have begun, and the way in be mailed
			r := w.d.Shop.Make(w.workspace(false))
			if err := failed("the workspace cannot be read", r.Common); err != nil {
				return err
			}
			opened = r.Invitation.Setup != identity.InviteSetupWaiting
		}
		if !opened {
			return w.takeBack(whyLate)
		}
	}
	sub, err := stripe[payments.Subscription](w, "subscription.get", map[string]any{"id": w.s.Subscription})
	if err != nil {
		return err
	}
	if w.s.Trial {
		mine, err := w.claim("mailbox", w.s.EmailKey)
		if err == nil && mine && sub.Card != nil && sub.Card.Fingerprint != "" {
			mine, err = w.claim("card", sub.Card.Fingerprint)
		}
		if err != nil {
			return err
		}
		if !mine {
			return w.takeBack(whyCard)
		}
	}

	alone := w.s.App == PlanOnly
	plan, err := w.plan(sub)
	if err != nil {
		return err
	}

	r := w.d.Shop.Make(w.workspace(false))
	if r.Common.ErrorCode == "account_disabled" {
		return w.takeBack(whyDisabled)
	}
	if r.Common.ErrorCode == "account_exists" {
		return w.takeBack(whyAccount)
	}
	if err := failed("the workspace is not made", r.Common); err != nil {
		return err
	}
	inv := r.Invitation
	if w.s.InvitationID != inv.ID {
		if err := w.save(map[string]any{"invitation_id": inv.ID, "tenant_id": inv.TenantID}); err != nil {
			return err
		}
	}
	if alone {
		err = w.join("", w.s.PlanItem, true, sub, inv)
	} else if err = w.join("", w.s.Item, false, sub, inv); err == nil && plan.ID != "" {
		err = w.join("plan", w.s.PlanItem, true, plan, inv)
	}
	if err != nil {
		return err
	}
	tenant := strconv.FormatUint(inv.TenantID, 10)
	if w.s.Trial {
		if err := Limit(w.ctx, w.d); err != nil { // before anybody can open it
			return err
		}
		if usd := w.d.Settings(w.ctx).AIDollars; usd > 0 {
			if err := w.d.Shop.Credits(w.ctx, inv.TenantID, usd, "trial:"+tenant); err != nil {
				return err
			}
		}
		ends, err := time.Parse(time.RFC3339, sub.TrialEnd)
		if err != nil {
			ends = w.d.now().AddDate(0, 0, w.s.TrialDays)
		}
		if err := w.d.Places.Run(w.ctx, w.id(), w.s.Email, w.s.Name, w.s.App, tenant, ends); err != nil {
			return err
		}
	}
	if err := failed("the workspace's setup does not start", w.d.Shop.Make(w.workspace(true)).Common); err != nil {
		return err
	}
	if w.d.Listed != nil {
		w.d.Listed(w.ctx, w.s.Email, "started")
	}
	log.With("signUpId", w.s.ID, "tenantId", inv.TenantID, "trial", w.s.Trial).Info(w.ctx, "a sign-up has its workspace")
	return w.save(map[string]any{"state": identity.SignUpDone, "done_at": w.d.now()})
}

// What stands for a person's plan's subscription until there is one.
const (
	noPlan  = "refused" // Stripe refused it
	askPlan = "asked"   // it may have been started
)

// plan starts the person's own plan beside a bundle, on the same card and
// with the same days, once; none when there is nothing to start.
func (w *work) plan(sub payments.Subscription) (payments.Subscription, error) {
	none := payments.Subscription{}
	if w.s.PlanItem == "" || w.s.App == PlanOnly || w.s.PlanSubscription == noPlan {
		return none, nil
	}
	if w.s.PlanSubscription == "" { // noted first, so that taking back finds it
		if err := w.save(map[string]any{"plan_subscription": askPlan}); err != nil {
			return none, err
		}
	}
	plan, err := stripe[payments.Subscription](w, "subscription.create", payments.NewSubscription{Key: w.key("plan"), Customer: sub.Customer, PaymentMethod: sub.PaymentMethod,
		Price: w.s.PlanPrice, Quantity: 1, TrialEnd: sub.TrialEnd, Metadata: w.metadata(w.s.PlanItem)})
	var no *connectors.Error
	switch {
	case errors.As(err, &no) && !no.Retry && no.Code == connectors.CodeInvalid:
		// the bundle is paid, so the workspace is made all the same
		if w.s.State == identity.SignUpPaid {
			w.d.Shop.Alarm(w.ctx, w.key("plan"), "A sign-up has no plan for its person", w.s.Email+" signed up for "+w.s.Workspace+", but Stripe refused the subscription to their own plan: "+no.Message)
		}
		return none, w.save(map[string]any{"plan_subscription": noPlan})
	case err != nil:
		return none, err
	case w.s.PlanSubscription != plan.ID:
		return plan, w.save(map[string]any{"plan_subscription": plan.ID})
	}
	return plan, nil
}

func (w *work) metadata(item string) map[string]string {
	return map[string]string{"company": w.s.Customer, "item": item, "signUp": w.id()}
}

// workspace is what the invitation service makes of the sign-up.
func (w *work) workspace(ready bool) invitationservice.SignUpArgs {
	return w.d.workspace(w.args, w.s, ready)
}

func (d Deps) workspace(args features.ServiceArgs, s identity.SignUp, ready bool) invitationservice.SignUpArgs {
	note := "You pay " + s.Charges + ". It renews by itself until you cancel."
	if s.Trial && s.FirstCharge != nil {
		note = "Your trial lasts " + strconv.Itoa(s.TrialDays) + " days. Your card is first charged on " + s.FirstCharge.Format("January 2, 2006") + ": " + s.Charges + ". Nothing is charged if you cancel before."
	}
	app := s.App
	if app == PlanOnly {
		app = ""
	}
	return invitationservice.SignUpArgs{ServiceArgs: args, SignUp: s.ID, Email: s.Email, Name: s.Name, TenantName: s.Workspace, Preset: s.Preset, App: app, Personal: s.App == PlanOnly, Note: note,
		Base: strings.TrimRight(d.Base(), "/"), Ready: ready}
}

// purchase is what is reserved of the sign-up under a key.
func (d Deps) purchase(args features.ServiceArgs, s identity.SignUp, what, item string, personal bool) appcatalogservice.ReserveArgs {
	key := "signup-" + strconv.FormatUint(s.ID, 10)
	if what != "" {
		key += "-" + what
	}
	return appcatalogservice.ReserveArgs{ServiceArgs: args, Key: key, Item: item, Quantity: 1, Personal: personal, Customer: s.Customer, Until: d.now().Add(formTime + 2*giveUp)}
}

func (w *work) join(what, item string, personal bool, sub payments.Subscription, inv identity.Invitation) error {
	p := w.d.purchase(w.args, w.s, what, item, personal)
	if err := failed("what was paid for is not kept", w.d.Shop.Reserve(p).Common); err != nil { // kept longer, when a server was off
		return err
	}
	until, _ := time.Parse(time.RFC3339, sub.CurrentPeriodEnd)
	return failed("the subscription does not join its workspace", w.d.Shop.Join(appcatalogservice.JoinPurchaseArgs{ServiceArgs: w.args, Key: p.Key, Subscription: sub.ID, Item: item, Quantity: 1,
		Status: sub.Status, PaidUntil: until, TenantID: inv.TenantID, UserID: inv.UserID}).Common)
}

// undo ends the subscriptions, gives back what was charged, and takes the
// workspace away. Nobody has been in it: the way in is given last.
func (w *work) undo() error {
	if w.s.PlanSubscription == askPlan { // whether it was started is learned by asking for it again
		sub, err := stripe[payments.Subscription](w, "subscription.get", map[string]any{"id": w.s.Subscription})
		if err == nil {
			_, err = w.plan(sub)
		}
		if err != nil {
			return err
		}
	}
	for _, x := range [][2]string{{"", w.s.Subscription}, {"plan", w.s.PlanSubscription}} {
		if x[1] == "" || x[1] == noPlan {
			continue
		}
		sub, err := stripe[payments.Subscription](w, "subscription.get", map[string]any{"id": x[1]})
		if err != nil {
			return err
		}
		if sub.Status != "canceled" && sub.Status != "incompleteExpired" {
			if _, err := stripe[payments.Subscription](w, "subscription.cancel", map[string]any{"key": w.key("cancel" + x[0]), "id": x[1]}); err != nil {
				return err
			}
		}
		if sub.Invoice == "" {
			continue
		}
		by, err := stripe[struct{ Payment string }](w, "invoice.payment", map[string]any{"id": sub.Invoice})
		if err != nil {
			return err
		}
		if by.Payment != "" {
			if _, err := stripe[payments.Refund](w, "refund.create", map[string]any{"key": w.key("refund" + x[0]), "paymentIntent": by.Payment}); err != nil {
				return err
			}
		}
	}
	if w.s.InvitationID != 0 {
		if err := failed("the workspace is not taken away", w.d.Shop.Unmake(invitationservice.CancelArgs{ServiceArgs: w.args, ID: w.s.InvitationID}).Common); err != nil {
			return err
		}
	}
	if err := w.d.Places.Release(w.ctx, w.id()); err != nil {
		return err
	}
	if err := w.d.DB.WithContext(w.ctx).Where("sign_up_id = ?", w.s.ID).Delete(&identity.SignUpClaim{}).Error; err != nil {
		return err
	}
	state, subject, body := identity.SignUpUndone, "Your Axiom workspace could not be made", "Something went wrong on our side while we were making your workspace, and we stopped. Your subscription is canceled, and whatever was charged is on its way back to your card. You owe nothing.\n\nWe have been told and are looking into it. You can try again at "+strings.TrimRight(w.d.Base(), "/")+Path+"."
	switch w.s.Why {
	case whyCard:
		state, subject, body = identity.SignUpRefused, "Your free trial of Axiom did not start", "There is one free trial for each person, and this card or address has had one. Nothing was charged, and the subscription is canceled."
	case whyDisabled:
		state, subject, body = identity.SignUpRefused, "Your Axiom workspace was not made", "The Axiom account with this address is closed, so no workspace was made for it. Your subscription is canceled, and whatever was charged is on its way back to your card.\n\nIf you want to use that account again, please answer this email."
	case whyAccount:
		state, subject, body = identity.SignUpRefused, "You have an Axiom account already", "There is an Axiom account with this address, so no second one was made. Sign in to it and open Account › Tenants, where you get your personal tenant. The subscription you just began is canceled, and whatever was charged is on its way back to your card."
	}
	late, email, name := w.s.Why == whyLate, w.s.Email, w.s.Name
	problem := w.s.Problem
	if err := w.save(map[string]any{"state": state, "tenant_id": 0}); err != nil {
		return err
	}
	if err := w.d.Guest.Send(w.ctx, guest.Message{To: email, Subject: subject, Body: "Hello " + name + ",\n\n" + body}); err != nil {
		log.Error(w.ctx, log.Wrap(err), "somebody was not told that their sign-up was taken back")
	}
	if late {
		w.d.Shop.Alarm(w.ctx, w.key("undone"), "A sign-up could not be finished", email+" gave a card, and their workspace was not ready within an hour. The subscription was canceled, any charge refunded, and they were told. The last problem was: "+cmp.Or(problem, "none that was noted")+".")
	}
	return nil
}

// today is how many workspaces were made of sign-ups in the last day, or
// are being made.
func (d Deps) today(ctx context.Context) (n int64, err error) {
	return n, d.DB.WithContext(ctx).Model(&identity.SignUp{}).Where("state IN ? AND paid_at > ?", []string{identity.SignUpPaid, identity.SignUpDone}, d.now().Add(-24*time.Hour)).Count(&n).Error
}

// open opens Stripe's form for a sign-up whose terms were agreed to, or
// reads the one that is open; asked again it opens the same.
func (d Deps) open(ctx context.Context, s *identity.SignUp) (payments.Session, error) {
	w := &work{d: d, ctx: ctx, s: *s}
	if s.Session == "" {
		if s.SessionUntil == nil {
			return payments.Session{}, log.Errorf("a sign-up in state %s has no time for its form", s.State)
		}
		here := strings.TrimRight(d.Base(), "/") + Path
		item, price := s.Item, s.Price
		if s.App == PlanOnly {
			item, price = s.PlanItem, s.PlanPrice
		}
		a := payments.CheckoutArgs{Key: w.key("card-" + strconv.Itoa(s.Try)), Mode: "subscription", CustomerEmail: s.Email, Lines: []payments.Line{{Price: price, Quantity: 1}},
			SuccessURL: here + "/done", CancelURL: here + "/back", ClientReference: w.key(""), Metadata: w.metadata(item), ExpiresAt: s.SessionUntil.UTC().Format(time.RFC3339),
			Embed: !s.Elsewhere, CardOnly: true}
		if s.Trial {
			a.TrialDays = s.TrialDays
		}
		c, err := stripe[payments.Session](w, "checkout.create", a)
		if err != nil {
			return c, err
		}
		if err := d.DB.WithContext(ctx).Model(&identity.SignUp{}).Where("id = ? AND state = ? AND try = ?", s.ID, identity.SignUpCard, s.Try).Update("session", c.ID).Error; err != nil {
			return c, err
		}
		s.Session, w.s.Session = c.ID, c.ID
	}
	return stripe[payments.Session](w, "checkout.get", map[string]any{"id": s.Session, "embed": !s.Elsewhere})
}
