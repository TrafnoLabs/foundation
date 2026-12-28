package calendarbook

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
)

// LinkID is the node that gives people's booking links.
const LinkID = "calendar.bookingLink"

// Contribute registers the Personal booking links node.
func Contribute(reg *extensions.Registry, base func(ctx context.Context, tenant uint64) string, js func() JetStreamFor) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: LinkID, Source: "calendar", Order: 4873}, Title: "Personal booking links", Category: "Calendar",
		Description: "The public links of people's own booking pages (forge 28n-2): /book/<token> at this deployment's public address, where somebody without an account picks one of the person's free times. Each link is signed for that page and its linkVersion, so raising that stops the old link. Give the calBookingPage records; links has each one's address by its id, and url and embed (an iframe snippet for a website) are the first one's. Gives problem, and no links, when no public address is set.",
		Example:     "Personal booking links for my booking pages, each shown with Copy beside its name",
		Tags:        []string{"calendar", "booking", "appointment", "link", "public", "embed"},
		Kinds:       []string{livenodes.KindAction, livenodes.KindTrigger, uinodes.KindHandler, uinodes.KindPrefab, cognition.KindFunction, cognition.KindAgent},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "pages", Name: "Booking pages", Type: "json", Description: "The calBookingPage records, or one of them"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("links", "Links", "json", "{page id: its full public address}"),
				cognition.DataPin("url", "Address", "string", "The first page's address, or empty"),
				cognition.DataPin("embed", "Embed", "string", "An iframe snippet showing the first page on a website, or empty"),
				cognition.DataPin("problem", "Problem", "string", "Why there are no links, or empty"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			raw, _ := json.Marshal(in["pages"])
			type page struct {
				ID      string  `json:"_id"`
				Version float64 `json:"linkVersion"`
			}
			var l []page
			if json.Unmarshal(raw, &l) != nil {
				var one page
				if json.Unmarshal(raw, &one) == nil && one.ID != "" {
					l = []page{one}
				}
			}
			links, first := map[string]any{}, ""
			out := func(problem string) (cognition.Values, string, error) {
				embed := ""
				if first != "" {
					embed = Embed(first)
				}
				return cognition.Values{"links": links, "url": first, "embed": embed, "problem": problem}, "", nil
			}
			b := ""
			if base != nil {
				b = strings.TrimSpace(base(x.Context(), x.Principal.TenantID))
			}
			if b == "" {
				return out("this server's public address is not set (Settings › Forms › Public address)")
			}
			var j JetStreamFor
			if js != nil {
				j = js()
			}
			for _, p := range l {
				if !ValidID(p.ID) {
					continue
				}
				u, err := Link(x.Context(), j, b, x.Principal.TenantID, p.ID, max(1, int(p.Version)))
				if err != nil {
					return nil, "", err
				}
				if links[p.ID] = u; first == "" {
					first = u
				}
			}
			return out("")
		},
	})
}
