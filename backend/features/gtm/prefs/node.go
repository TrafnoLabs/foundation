package gtmprefs

import (
	"context"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
)

// LinkID is the Preferences link node's type.
const LinkID = "gtm.preferencesLink"

// TrackID is the Track links node's type.
const TrackID = "gtm.trackLinks"

// Base gives a tenant's public address.
type Base func(ctx context.Context, tenant uint64) string

// Contribute registers the Preferences link and Track links nodes.
func Contribute(reg *extensions.Registry, base Base, js func() JetStreamFor) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: LinkID, Source: "gtm", Order: 967}, Title: "Preferences link", Category: "Go to market",
		Description: "A contact's signed preferences link: /prefs/<token> at this deployment's public address, where the contact chooses their topics or unsubscribes without signing in, for a year. Given a topic, the link to confirm that topic's double opt-in. The token is signed for that contact alone. Given contacts (a list of ids) in place of contact, gives urls, each contact's link by id, for a batch of emails; the one-click unsubscribe address is a link with /unsubscribe added. Gives problem, and an empty url, when the contact is missing or no public address is set.",
		Example:     "Preferences link for the new contact and the topic, then put url in the confirmation email",
		Tags:        []string{"gtm", "consent", "unsubscribe", "link", "public"},
		Kinds:       []string{livenodes.KindAction, livenodes.KindTrigger, uinodes.KindHandler, cognition.KindFunction, cognition.KindAgent},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "contact", Name: "Contact", Type: "string", Optional: true, Description: "The CRM contact's id"},
				{ID: "contacts", Name: "Contacts", Type: "json", Optional: true, Description: "Several contacts' ids, for urls"},
				{ID: "topic", Name: "Topic", Type: "string", Optional: true, Description: "A topic's id, for the link that confirms its double opt-in"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("url", "Address", "string", "The link's full address, or empty"),
				cognition.DataPin("urls", "Addresses", "json", "With contacts: each contact's link by id"),
				cognition.DataPin("problem", "Problem", "string", "Why there is no link, or empty"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			contact, _ := cognition.Get[string](in, "contact")
			topic, _ := cognition.Get[string](in, "topic")
			many, _ := cognition.Get[[]string](in, "contacts")
			contact, topic = strings.TrimSpace(contact), strings.TrimSpace(topic)
			urls := map[string]any{}
			if many != nil {
				for _, c := range many {
					if !validID(strings.TrimSpace(c)) {
						return cognition.Values{"url": "", "urls": urls, "problem": "give contacts' ids"}, "", nil
					}
				}
			} else if !validID(contact) || (topic != "" && !validID(topic)) {
				return cognition.Values{"url": "", "urls": urls, "problem": "give a contact's id"}, "", nil
			}
			b := ""
			if base != nil {
				b = strings.TrimSpace(base(x.Context(), x.Principal.TenantID))
			}
			if b == "" {
				return cognition.Values{"url": "", "urls": urls, "problem": "this server's public address is not set (Settings › Forms › Public address)"}, "", nil
			}
			var j JetStreamFor
			if js != nil {
				j = js()
			}
			if many != nil {
				for _, c := range many {
					u, err := Link(x.Context(), j, b, x.Principal.TenantID, strings.TrimSpace(c), "", time.Now())
					if err != nil {
						return nil, "", err
					}
					urls[strings.TrimSpace(c)] = u
				}
				return cognition.Values{"url": "", "urls": urls, "problem": ""}, "", nil
			}
			u, err := Link(x.Context(), j, b, x.Principal.TenantID, contact, topic, time.Now())
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"url": u, "urls": urls, "problem": ""}, "", nil
		},
	})

	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: TrackID, Source: "gtm", Order: 968}, Title: "Track links", Category: "Go to market",
		Description: "Makes a bulk email's links tracked: every http(s) link of the HTML body becomes a merge field {{track1}}, {{track2}}… whose value for each recipient row is a signed link through this deployment's redirector /t/<token>, which notes the click on that gtmSendTo row (clickedAt, lastUrl) and sends the reader on. With opens, adds a 1×1 image {{trackOpen}} that notes openedAt (off unless the send asks: many readers block it and it counts privacy proxies). Links holding a merge field such as {{preferences}}, mailto: links and links past the 50th stay as they are. Gives html unchanged and an empty merge when no public address is set.",
		Example:     "Track links of the send's html for the batch's row keys, then add merge[row key] to each recipient's merge",
		Tags:        []string{"gtm", "email", "tracking", "link", "click"},
		Kinds:       []string{livenodes.KindAction, livenodes.KindTrigger, cognition.KindFunction},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "html", Name: "HTML", Type: "string", Description: "The email's HTML body, with its merge fields"},
				{ID: "rows", Name: "Rows", Type: "json", Description: "The recipients' gtmSendTo keys (<send>-<contact>)"},
				{ID: "links", Name: "Track links", Type: "bool", Optional: true, Description: "Track the links (true when not given); false leaves them as they are"},
				{ID: "opens", Name: "Track opens", Type: "bool", Optional: true, Description: "Add the open image"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("html", "HTML", "string", "The body with tracked links as merge fields"),
				cognition.DataPin("merge", "Merge", "json", "Each row key's merge fields: {track1: url, …, trackOpen: url}"),
				cognition.DataPin("problem", "Problem", "string", "Why links are not tracked, or empty"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			body, _ := cognition.Get[string](in, "html")
			rows, _ := cognition.Get[[]string](in, "rows")
			opens, _ := cognition.Get[bool](in, "opens")
			links := true
			if v, ok := in["links"]; ok && v != nil {
				links, _ = cognition.Get[bool](in, "links")
			}
			for _, r := range rows {
				if !validRow(r) {
					return cognition.Values{"html": body, "merge": map[string]any{}, "problem": "rows are gtmSendTo keys"}, "", nil
				}
			}
			b := ""
			if base != nil {
				b = strings.TrimSpace(base(x.Context(), x.Principal.TenantID))
			}
			if b == "" {
				return cognition.Values{"html": body, "merge": map[string]any{}, "problem": "this server's public address is not set (Settings › Forms › Public address)"}, "", nil
			}
			var j JetStreamFor
			if js != nil {
				j = js()
			}
			k, err := Key(x.Context(), j, x.Principal.TenantID)
			if err != nil {
				return nil, "", err
			}
			out, merge, err := Track(k, b, x.Principal.TenantID, body, rows, links, opens)
			if err != nil {
				return nil, "", err
			}
			m := map[string]any{}
			for r, v := range merge {
				m[r] = v
			}
			return cognition.Values{"html": out, "merge": m, "problem": ""}, "", nil
		},
	})
}
