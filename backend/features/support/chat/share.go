package supportchat

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// ShareQuery is support.chatShare.
const ShareQuery = "support.chatShare"

// ContributeShare registers support.chatShare; base gives a tenant's public
// address (where its forms are, else the deployment's).
func ContributeShare(reg *extensions.Registry, deps func() data.Deps, base func(ctx context.Context, tenant uint64) string) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: ShareQuery, Source: "support"}, Title: "A website chat's line of script",
		Description: "What puts a website chat on a site, kept current: {link (its window's address), script (the <script> tag for the site's pages), problem (why visitors do not see it yet: it is off, no site is named, or there is no public address)}.",
		Params:      json.RawMessage(`{"type":"object","properties":{"chat":{"type":"string","description":"The website chat's id"}},"required":["chat"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"chat":"7349201"}`)},
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p struct{ Chat string }
			_ = json.Unmarshal(f.Params(), &p)
			args, d := f.Args(), deps()
			at := ""
			if base != nil {
				at = strings.TrimRight(strings.TrimSpace(base(args.Context(), args.Principal.TenantID)), "/")
			}
			return data.RerunKeys(f, d, []string{entityChat}, func() (map[string]json.RawMessage, error) {
				r, _, err := data.Get(args, d, entityChat, p.Chat)
				if err != nil {
					return nil, err
				}
				if r == nil {
					return nil, fmt.Errorf("there is no website chat %s", p.Chat)
				}
				c := chat{tenant: args.Principal.TenantID}
				into(r, &c)
				link := fmt.Sprintf("%s%s%d/%s", at, Path, c.tenant, c.ID)
				problem := ""
				switch {
				case at == "":
					problem = "This server has no public address yet, so the line works only here. Set it in Settings › Applications › Forms › Public address."
				case !c.Active:
					problem = "It is off, so visitors do not see it."
				case c.ancestors() == "'self'":
					problem = "Name the website it stands on, or no site can show it."
				}
				return map[string]json.RawMessage{"link": quote(link), "script": quote(`<script src="` + html.EscapeString(link) + `/chat.js" async></script>`), "problem": quote(problem)}, nil
			})
		},
	})
}
