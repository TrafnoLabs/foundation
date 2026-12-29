package signup

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/enrichment"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/guest"
	"github.com/SgtFlame/foundation/backend/features/infra"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/samber/oops"
)

// PlacesQuery is the live query of the trial's places.
const PlacesQuery = "signup.places"

// View is what whoever gives places sees.
type View struct {
	Stopped   bool    `json:"stopped"` // whatever the rest says
	Trials    string  `json:"trials"`
	Places    int     `json:"places"`
	Subscribe bool    `json:"subscribe"`
	OfferDays int     `json:"offerDays"`
	Mail      bool    `json:"mail"` // the server can send the links
	Held      []Place `json:"held"`
	Bundles   []Named `json:"bundles"` // those with a trial
	// Problem is why cards cannot be taken now, which closes the page.
	Problem string `json:"problem,omitempty"`
	// Stuck are the sign-ups whose workspace is not made yet and was tried.
	Stuck []Stuck `json:"stuck"`
	// Reports are pages visitors reported and nobody looked at (forge 88k-5c).
	Reports []Report `json:"reports"`
	Figures Figures  `json:"figures"`
}

// Stuck is a sign-up that gave a card and waits.
type Stuck struct {
	Email   string    `json:"email"`
	Since   time.Time `json:"since"`
	Problem string    `json:"problem"`
	Back    bool      `json:"back"` // it is being taken back
}

// Named is something by name.
type Named struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Look reads the places with what whoever gives them must know.
func (d Deps) Look(ctx context.Context) (View, error) {
	st := d.Settings(ctx)
	v := View{Stopped: st.Stopped, Trials: st.Trials, Places: st.Places, Subscribe: st.Subscribe, OfferDays: st.OfferDays, Bundles: []Named{}, Mail: d.Guest.Configured != nil && d.Guest.Configured(ctx)}
	var err error
	if v.Held, err = d.Places.All(ctx); err != nil {
		return v, err
	}
	if v.Held == nil {
		v.Held = []Place{}
	}
	v.Stuck = []Stuck{}
	var rows []identity.SignUp
	if err := d.DB.WithContext(ctx).Where("state IN ? AND attempts > 0", []string{identity.SignUpPaid, identity.SignUpUndo}).Order("id").Limit(50).Find(&rows).Error; err != nil {
		return v, err
	}
	for _, s := range rows {
		x := Stuck{Email: s.Email, Problem: s.Problem, Back: s.State == identity.SignUpUndo}
		if s.PaidAt != nil {
			x.Since = *s.PaidAt
		}
		v.Stuck = append(v.Stuck, x)
	}
	if v.Reports, err = d.reports(ctx); err != nil {
		return v, err
	}
	if v.Figures, err = d.figures(ctx, st); err != nil {
		return v, err
	}
	sale, err := d.Offers(ctx)
	if err != nil { // the places are worth seeing without
		log.Warn(ctx, "what is on sale cannot be read: %v", err)
		return v, nil
	}
	for _, o := range sale.Offers {
		if slices.ContainsFunc(o.Items, func(it appcatalogservice.SaleItem) bool { return it.Trial }) {
			v.Bundles = append(v.Bundles, Named{ID: o.App, Name: o.Name})
		}
	}
	if len(sale.Offers)+len(sale.Plans) > 0 {
		if why := d.Shop.Ready(ctx, sold(sale)); why != nil {
			v.Problem = sentence(why.Error())
		}
	}
	return v, nil
}

func codeOf(err error) string {
	if o, ok := oops.AsOops(err); ok {
		return fmt.Sprint(o.Code())
	}
	return ""
}

// Give offers somebody a place in the trial and mails them the link to it.
// Asked again, it keeps the place longer and mails the link again.
func Give(args features.ServiceArgs, d Deps, email, name, bundle string) (Place, error) {
	ctx := args.Context()
	if err := May(args); err != nil {
		return Place{}, err
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if why, ok := enrichment.Syntax(email); !ok {
		return Place{}, refuse("bad_email", "%q is no email address: %s", email, why)
	}
	v, err := d.Look(ctx)
	switch {
	case err != nil:
		return Place{}, log.Wrap(err)
	case v.Stopped:
		return Place{}, refuse("signups_stopped", "sign-ups are stopped, so the link would not work: allow them again first")
	case !v.Mail:
		return Place{}, refuse("no_mail", "this server has no mail sender, and a place is given by mail: set one in Settings › Deployment mail")
	case len(v.Bundles) == 0:
		return Place{}, refuse("no_trial", "nothing on sale has a trial: say so in Administration › Application catalog › Subscriptions")
	case bundle != "" && !slices.ContainsFunc(v.Bundles, func(b Named) bool { return b.ID == bundle }):
		return Place{}, refuse("no_trial", "%q has no trial: name one of those that have, or none and they choose", bundle)
	}
	by := ""
	if d.Person != nil {
		by = d.Person(ctx, args.Principal.UserID)
	}
	p, err := d.Places.Give(ctx, email, clean(name, 80), bundle, by, d.now().AddDate(0, 0, max(v.OfferDays, 1)))
	if err != nil {
		return Place{}, err
	}
	link, err := d.OfferLink(ctx, p)
	if err != nil {
		return p, log.Wrap(err)
	}
	hello := "Hello,"
	if p.Name != "" {
		hello = "Hello " + p.Name + ","
	}
	what := "Axiom"
	if i := slices.IndexFunc(v.Bundles, func(b Named) bool { return b.ID == p.Bundle }); i >= 0 {
		what = v.Bundles[i].Name + ", in Axiom,"
	}
	if err := d.Guest.Send(ctx, guest.Message{To: email, Subject: "Your free trial of Axiom is ready",
		Body: hello + "\n\nThere is a place for you to try " + what + " free for " + strconv.Itoa(d.Settings(ctx).TrialDays) + " days. Start here:\n\n" + link +
			"\n\nThe place is kept for you until " + p.end().Format("January 2, 2006") + ". The page shows what it costs afterwards and when, before you give a card.\n\nThe link is yours alone: please do not pass it on."}); err != nil {
		log.Error(ctx, log.Wrap(err), "cannot mail a place in the trial")
		return p, refuse("mail_failed", "the place is kept for %s, but the mail with its link could not be sent: give it again to send it once more", email)
	}
	if err := d.Places.Mailed(ctx, p.ID); err != nil {
		log.Warn(ctx, "a mailed place could not be marked: %v", err)
	}
	p.Mailed = true
	if d.Listed != nil {
		d.Listed(ctx, email, "offered")
	}
	return p, nil
}

func contributeAdmin(reg *extensions.Registry, deps func() Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: PlacesQuery, Source: source}, Title: "Places in the free trial",
		Description: "For who may give places in Axiom's free trial: {stopped (sign-ups are stopped, whatever the rest says), trials (closed or open), places (how many trials may run at once), subscribe, offerDays, mail (the server can send the links), held: [{id, kind (offered, card: a card is being given, running), email, name, bundle, until, at, by, mailed}], bundles: [{id, name}] those with a trial, problem: why cards cannot be taken now, which closes the page, stuck: [{email, since, problem, back}] those who gave a card and wait for their workspace, reports: [{id, tenantId, tenant, page, kind, why, at}] public pages visitors reported and nobody looked at, figures: {days: [{day, trials, subscribed}] new workspaces of the last 30 days that had any, running (trials now), waiting (on the trial list), today, dayCap, atCard: [{email, name, bundle, at}] who proved their address in the last week and never gave a card}}. Empty for anybody else.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Model:       live.ModelNever,
		Run: func(f live.Feed) error {
			ctx := f.Context()
			if May(f.Args()) != nil {
				f.Snapshot(View{Held: []Place{}, Bundles: []Named{}, Stuck: []Stuck{}, Reports: []Report{}, Figures: Figures{Days: []Day{}, AtCard: []AtCard{}}}, nil)
				<-ctx.Done()
				return nil
			}
			d := deps()
			changed, err := d.Places.Watch.Follow(ctx, d.Places.bucket)
			if err != nil {
				return err
			}
			tick := time.NewTicker(10 * time.Second) // places run out, settings change, and a sign-up gets stuck
			defer tick.Stop()
			last := ""
			for {
				v, err := d.Look(ctx)
				if err != nil {
					return err
				}
				if raw, _ := json.Marshal(v); string(raw) != last {
					last = string(raw)
					f.Snapshot(v, nil)
				}
				select {
				case <-ctx.Done():
					return nil
				case <-changed:
				case <-tick.C:
				}
			}
		},
	})
	for i, t := range adminTools(deps) {
		t.Order, t.Source = 770+i, source
		infra.RegisterToolAndCall(reg, t)
	}
}

func adminTools(deps func() Deps) []tools.Tool {
	return []tools.Tool{
		{Descriptor: extensions.Descriptor{ID: "signup.show"}, Title: "Look at the trial's places", Effect: tools.EffectRead,
			Description: "Who has a place in Axiom's free trial (free trials, sign-ups, waiting list): offered and not used yet, giving a card, or running; whether trials are open and how many may run at once. For super administrators.",
			Input:       json.RawMessage(`{"type":"object","properties":{}}`),
			Run: func(c tools.Call) (tools.Result, error) {
				if err := May(c.ServiceArgs); err != nil {
					return tools.Result{}, err
				}
				v, err := deps().Look(c.Context())
				return tools.Result{Content: map[string]any{"result": v}, Summary: fmt.Sprintf("Looked at the trial's places: %d held", len(v.Held))}, err
			}},
		{Descriptor: extensions.Descriptor{ID: "signup.give"}, Title: "Give a place in the free trial", Effect: tools.EffectExternal,
			Description: "Offers somebody a place in Axiom's free trial, whatever the number of places, and mails them the link to start it; given again, the place is kept longer and the link mailed again. If they are on the trial waiting list they are marked Offered there. For super administrators.",
			Input:       json.RawMessage(`{"type":"object","properties":{"email":{"type":"string","description":"Whom it is for; the link is mailed there"},"name":{"type":"string","description":"What to call them"},"bundle":{"type":"string","description":"The bundle's id, such as ideasbundle; left out, they choose"}},"required":["email"]}`),
			Run: func(c tools.Call) (tools.Result, error) {
				a, err := tools.Decode[struct{ Email, Name, Bundle string }](c)
				if err != nil {
					return tools.Result{}, err
				}
				p, err := Give(c.ServiceArgs, deps(), a.Email, a.Name, a.Bundle)
				return tools.Result{Content: map[string]any{"result": p}, Summary: "Offered " + p.Email + " a place in the free trial"}, err
			}},
		{Descriptor: extensions.Descriptor{ID: "signup.takeBack"}, Title: "Take back a place in the free trial", Effect: tools.EffectWrite,
			Description: "Frees a place somebody was offered and has not used: the link mailed to them stops working. A trial that runs is not ended by this. For super administrators.",
			Input:       json.RawMessage(`{"type":"object","properties":{"id":{"type":"string","description":"The place's id, from signup.show"}},"required":["id"]}`),
			Run: func(c tools.Call) (tools.Result, error) {
				a, err := tools.Decode[struct{ ID string }](c)
				if err != nil {
					return tools.Result{}, err
				}
				if err := May(c.ServiceArgs); err != nil {
					return tools.Result{}, err
				}
				p, err := deps().Places.TakeBack(c.Context(), a.ID)
				return tools.Result{Content: map[string]any{"result": p}, Summary: "Took back the place of " + p.Email}, err
			}},
		{Descriptor: extensions.Descriptor{ID: "signup.reportSeen"}, Title: "Take a reported page off the list", Effect: tools.EffectWrite,
			Description: "Marks a visitor's report of a public page (abuse, spam, phishing) as looked at, so it leaves the list. It does nothing to the page or its workspace: suspend the tenant for that. For super administrators.",
			Input:       json.RawMessage(`{"type":"object","properties":{"id":{"type":"string","description":"The report's id, from signup.show"}},"required":["id"]}`),
			Run: func(c tools.Call) (tools.Result, error) {
				a, err := tools.Decode[struct {
					ID uint64 `json:"id,string"`
				}](c)
				if err != nil {
					return tools.Result{}, err
				}
				return tools.Result{Content: map[string]any{"seen": true}, Summary: "Took a reported page off the list"}, Seen(c.ServiceArgs, deps(), a.ID)
			}},
	}
}
