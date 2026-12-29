// Package signup is how a stranger gets a workspace (forge 88k-2,
// documentation/SignUp.md): the public pages at /start, the places that
// limit how many trials run at once, and who may give one.
package signup

import (
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/logging"
)

var log = logging.In("signup")

const (
	source = "signup"
	// SectionID is the settings' section, of the whole server.
	SectionID = "signup"
	// Action is what giving places and changing the settings need, on app.
	Action = "signup.manage"
)

// Settings say what the sign-up page offers. Everything starts closed.
type Settings struct {
	// Stopped closes the page whatever else is set, places given by hand too
	// (forge 88k-5); who is giving a card finishes.
	Stopped       bool    `json:"stopped"`
	Trials        string  `json:"trials"` // closed or open
	Places        int     `json:"places"`
	OfferDays     int     `json:"offerDays"`
	TrialDays     int     `json:"trialDays"`
	AIDollars     float64 `json:"aiDollars"`
	Subscribe     bool    `json:"subscribe"`
	TenantsPerDay int     `json:"tenantsPerDay"`
	List          string  `json:"list"` // the trial waiting list's form
	// Where the terms and the privacy policy are, linked beside what somebody
	// agrees to pay (forge 88k-6); empty while they are not published.
	Terms   string `json:"terms"`
	Privacy string `json:"privacy"`
	// What a trial may have until its first payment; 0 is no limit
	// (forge 88k-5b).
	Members     int `json:"members"`
	Guests      int `json:"guests"`
	Invites     int `json:"invites"`
	StorageGB   int `json:"storageGB"`
	Assignments int `json:"assignments"`
	Jobs        int `json:"jobs"`
}

// TrialsOpen tells whether a trial can be had at all, at once or by the list.
func (s Settings) TrialsOpen() bool { return s.Trials == "open" }

const schema = `{
  "type": "object",
  "properties": {
    "stopped": {"type": "boolean", "title": "Sign-ups are stopped", "description": "Closes trials and subscriptions at once, and the links of places already given. Whoever is giving a card finishes. The switch on Administration › Sign-ups"},
    "trials": {"type": "enum", "title": "Free trials", "description": "Closed: the page offers no trial. Places you give by hand work all the same", "options": [{"value": "closed", "label": "Closed"}, {"value": "open", "label": "Open"}]},
    "places": {"type": "integer", "title": "Places", "description": "How many trials may run at once. 0: everyone waits on the list, and you give each place by hand", "min": 0, "max": 10000},
    "offerDays": {"type": "integer", "title": "Days an offered place is kept", "min": 1, "max": 60},
    "trialDays": {"type": "integer", "title": "Days a trial lasts", "min": 1, "max": 31},
    "aiDollars": {"type": "number", "title": "AI in a trial, in dollars", "description": "Given once, as credits; it costs you at most half, at the usual margin", "min": 0, "max": 100},
    "subscribe": {"type": "boolean", "title": "Subscribe without a trial", "description": "Lets anybody subscribe on the page, paying at once"},
    "tenantsPerDay": {"type": "integer", "title": "New workspaces a day", "description": "The most the page makes in a day, trials and subscriptions together", "min": 0, "max": 1000},
    "list": {"type": "string", "title": "Trial waiting list", "description": "The address of the trial list's form, where whoever finds no place is sent"},
    "terms": {"type": "string", "title": "Terms of service", "description": "The address of their page. Set, whoever signs up agrees to them on the page before the card"},
    "privacy": {"type": "string", "title": "Privacy policy", "description": "The address of its page, linked beside the terms"},
    "members": {"type": "integer", "title": "Members in a trial", "description": "Until the first payment, as the limits below. 0: no limit", "min": 0, "max": 1000},
    "guests": {"type": "integer", "title": "Guests in a trial", "description": "0: no limit", "min": 0, "max": 10000},
    "invites": {"type": "integer", "title": "Invitations a day in a trial", "description": "Those mailed from Axiom's own servers. 0: no limit", "min": 0, "max": 10000},
    "storageGB": {"type": "integer", "title": "Files and Libraries in a trial, in GB", "description": "0: no limit", "min": 0, "max": 1000},
    "assignments": {"type": "integer", "title": "Agent assignments at work at once in a trial", "description": "The next wait their turn. 0: no limit", "min": 0, "max": 100},
    "jobs": {"type": "integer", "title": "Background jobs at once in a trial", "description": "The next wait their turn. 0: no limit", "min": 0, "max": 100}
  }
}`

// Contribute registers the section, the access, the query and the tools.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	config.Sections.Register(reg, config.Section{
		Descriptor:  extensions.Descriptor{ID: SectionID, Order: 122, Source: source},
		Title:       "Sign-up",
		Description: "The public page where people start a trial or subscribe, /start: whether it is open, and how many trials may run at once. What it sells is chosen in Administration › Application catalog.",
		Category:    []string{"System", "Sign-up"},
		Scopes:      []string{"app"},
		Schema:      json.RawMessage(schema),
		Defaults:    json.RawMessage(`{"stopped": false, "trials": "closed", "places": 0, "offerDays": 7, "trialDays": 30, "aiDollars": 10, "subscribe": false, "tenantsPerDay": 20, "list": "", "terms": "", "privacy": "", "members": 3, "guests": 20, "invites": 20, "storageGB": 1, "assignments": 2, "jobs": 5}`),
		Version:     1,
	})
	authz.ResourceTypes.Register(reg, authz.ResourceType{
		Descriptor: extensions.Descriptor{ID: "signup", Source: source, Order: 99}, Title: "Sign-up", Parent: "app",
		Actions: []authz.Action{
			{Name: "manage", Title: "Give places in the free trial, and see who has one", Class: authz.ClassAdmin, On: authz.OnApp},
		},
	})
	contributeAdmin(reg, deps)
}

// May says whether the caller may give places.
func May(args features.ServiceArgs) error {
	return authz.Check(args.Context(), args.Principal, Action, "app").Err(Action, "app")
}
