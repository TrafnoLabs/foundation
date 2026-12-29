package gtmsignups

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// CountID is the Count sign-ups node.
const CountID = "gtm.countSignups"

// Contribute adds the Count sign-ups node.
func Contribute(reg *extensions.Registry) {
	in := func(id, name, description string) cognition.Pin {
		return cognition.Pin{ID: id, Name: name, Type: "json", Optional: true, Description: description}
	}
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: CountID, Source: "gtm", Order: 973}, Title: "Count sign-ups", Category: "Go to market",
		Description: "Works out who signed up for the business's subscriptions and what became of them (forge 88k-7): a row for each sign-up and each subscription without one, with where it stands, its trial's outcome and the campaign and source it came from; and the figures over them: people signed up, trials and how many of them became paying customers, who pays, monthly recurring revenue, and how many customers are kept. A customer counts as paying only once a payment went through. A share is given as a percentage from 10 on, and as a count under that. Rows left out are in no figure. The totals hold no name, address or id, and put groups of fewer than 5 people under Other. The same records give the same answer at the same time. Reads and writes nothing.",
		Example:     "Count sign-ups from From to To, for the Subscribers page of Go to market",
		Tags:        []string{"gtm", "signup", "subscribers", "trial", "customers", "conversion", "churn", "retention", "mrr", "campaign"},
		Sample:      cognition.Values{"report": map[string]any{"rows": []any{}, "figures": map[string]any{"signups": 0, "paying": 0, "mrr": "0.00"}, "months": []any{}, "byBundle": []any{}, "bySource": []any{}, "byCampaign": []any{}, "bundles": []any{}, "sources": []any{}}, "totals": map[string]any{"figures": map[string]any{"signups": 0, "paying": 0, "mrr": "0.00"}, "months": []any{}}},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				in("signups", "Sign-ups", "The app's gtmSignup records"),
				in("subscriptions", "Subscriptions", "Its gtmMrr records, one for each subscription"),
				in("companies", "Companies", "The CRM companies of both"),
				in("contacts", "Contacts", "The people at them"),
				in("profiles", "Marketing profiles", "Those people's gtmProfile records, for their source"),
				in("touches", "Touches", "Those people's gtmTouch records that name a campaign: the first one is the campaign a customer is counted under when the sign-up names none"),
				in("campaigns", "Campaigns", "The gtmCampaign records, for their names"),
				in("filter", "Filter", "{from, to} days of signing up as YYYY-MM-DD, both included, bundle (a billing item) and source, any of them left out"),
			},
			Out: []cognition.Pin{
				cognition.DataPin("report", "Report", "json", "{rows: [{id, customer, company, contact, email, bundle, bundleName, plan, source, campaign, campaignName, signedUpAt, trialStartedAt, trialEndsAt, state (waiting, stoppedAtCard, trial, trialCanceled, firstPayment, paying, paymentFailed, leftTrial or leftPaying), trial (running, paid, canceled, cardFailed, undecided or empty), firstPaidAt, monthly, mrr, currency, paid, endedAt, why, leftOut, leftOutWhy, subscription}], figures, months, byBundle, bySource, byCampaign, bundles, sources (to filter by)}"),
				cognition.DataPin("totals", "Totals", "json", "The same figures with nobody in them, and what each one means: {asOf, figures, meaning, months, byBundle, bySource, byCampaign}"),
			},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var input Input
			var f Filter
			for pin, to := range map[string]any{"signups": &input.Signups, "subscriptions": &input.Subscriptions, "companies": &input.Companies,
				"contacts": &input.Contacts, "profiles": &input.Profiles, "touches": &input.Touches, "campaigns": &input.Campaigns, "filter": &f} {
				if in[pin] == nil {
					continue
				}
				if err := as(in[pin], to); err != nil {
					return nil, "", fmt.Errorf("%s: %w", pin, err)
				}
			}
			now := time.Now()
			rep := Work(input, f, now)
			var report, totals map[string]any
			if err := as(rep, &report); err != nil {
				return nil, "", err
			}
			if err := as(rep.Quiet(now), &totals); err != nil {
				return nil, "", err
			}
			return cognition.Values{"report": report, "totals": totals}, "", nil
		},
	})
}

func as(v, to any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, to)
}
