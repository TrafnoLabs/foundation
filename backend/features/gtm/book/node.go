package gtmbook

import (
	"context"
	"strings"

	calendarbook "github.com/SgtFlame/foundation/backend/features/calendar/book"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	gtmprefs "github.com/SgtFlame/foundation/backend/features/gtm/prefs"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
)

// LinkID is the Booking link node's type.
const LinkID = "gtm.bookingLink"

// Contribute registers the Booking link node.
func Contribute(reg *extensions.Registry, base func(ctx context.Context, tenant uint64) string, js func() gtmprefs.JetStreamFor) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: LinkID, Source: "gtm", Order: 969}, Title: "Booking link", Category: "Go to market",
		Description: "A booking page's public link (forge 62g-2): /book/<token> at this deployment's public address, where a visitor without an account picks one of the page's free times and books a meeting. The token is signed for that page alone and never expires; pausing or deleting the page closes it. Also gives embed, an iframe snippet for a website (the link with ?embed=1). Gives problem, and an empty url, when the page id is invalid or no public address is set.",
		Example:     "Booking link for the booking page, then show url and embed on the page's Share panel",
		Tags:        []string{"gtm", "booking", "demo", "link", "public", "embed"},
		Kinds:       []string{livenodes.KindAction, livenodes.KindTrigger, uinodes.KindHandler, cognition.KindFunction, cognition.KindAgent},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "page", Name: "Booking page", Type: "string", Description: "The gtmBookingPage record's id"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("url", "Address", "string", "The page's full public address, or empty"),
				cognition.DataPin("embed", "Embed", "string", "An iframe snippet showing the page on a website, or empty"),
				cognition.DataPin("problem", "Problem", "string", "Why there is no link, or empty"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			page, _ := cognition.Get[string](in, "page")
			page = strings.TrimSpace(page)
			if !calendarbook.ValidID(page) {
				return cognition.Values{"url": "", "embed": "", "problem": "give a booking page's id"}, "", nil
			}
			b := ""
			if base != nil {
				b = strings.TrimSpace(base(x.Context(), x.Principal.TenantID))
			}
			if b == "" {
				return cognition.Values{"url": "", "embed": "", "problem": "this server's public address is not set (Settings › Forms › Public address)"}, "", nil
			}
			var j gtmprefs.JetStreamFor
			if js != nil {
				j = js()
			}
			u, err := Link(x.Context(), j, b, x.Principal.TenantID, page)
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"url": u, "embed": calendarbook.Embed(u), "problem": ""}, "", nil
		},
	})
}
