package gtmtrack

import (
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
)

// SnippetID is the Tracking snippet node's type.
const SnippetID = "gtm.trackingSnippet"

// Contribute registers the Tracking snippet node.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: SnippetID, Source: "gtm", Order: 972}, Title: "Tracking snippet", Category: "Go to market",
		Description: "The tenant's first-party tracking snippet: the script tag a website pastes into its pages so page views (with UTM and referrer) become touches on the Go to market app, and a form sign-up names the contact they belong to. Landing pages carry it themselves. Gives problem, and empty url and snippet, while tracking is off (the gtm app's Track visitors setting) or no public address is set.",
		Example:     "Tracking snippet, then show snippet with a Copy button on the Pages tab",
		Tags:        []string{"gtm", "tracking", "analytics", "utm", "snippet", "attribution"},
		Kinds:       []string{livenodes.KindAction, livenodes.KindTrigger, uinodes.KindHandler, cognition.KindFunction, cognition.KindAgent},
		Pins: cognition.Pins{
			Out: []cognition.Pin{
				cognition.DataPin("url", "Script address", "string", "The snippet's address, or empty"),
				cognition.DataPin("snippet", "Snippet", "string", "The script tag to paste before </head>, or empty"),
				cognition.DataPin("domains", "Allowed domains", "json", "The outside sites (and their subdomains) whose pages may send views"),
				cognition.DataPin("consent", "Waits for consent", "bool", "Whether the snippet waits for the site's consent before keeping a cookie or sending anything"),
				cognition.DataPin("problem", "Problem", "string", "Why there is no snippet, or empty"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var d Deps
			if deps != nil {
				d = deps()
			}
			ctx, tenant := x.Context(), x.Principal.TenantID
			st := d.settings(ctx, tenant)
			doms := Domains(st.TrackingDomains)
			if doms == nil {
				doms = []string{}
			}
			out := cognition.Values{"url": "", "snippet": "", "domains": doms, "consent": st.TrackingConsent, "problem": ""}
			switch {
			case !st.TrackingOn:
				out["problem"] = "tracking is off (Settings › Go to market › Track visitors)"
			case d.base(ctx, tenant) == "":
				out["problem"] = "this server's public address is not set (Settings › Forms › Public address)"
			default:
				u := ScriptURL(ctx, d, tenant)
				if u == "" {
					out["problem"] = "the site key cannot be read; try again"
				} else {
					out["url"], out["snippet"] = u, Snippet(u)
				}
			}
			return out, "", nil
		},
	})
}
