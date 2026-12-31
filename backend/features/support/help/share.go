package supporthelp

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// ShareQuery is support.helpShare.
const ShareQuery = "support.helpShare"

// ContributeShare registers support.helpShare; base gives a tenant's public
// address (where its forms are, else the deployment's).
func ContributeShare(reg *extensions.Registry, deps func() data.Deps, base func(ctx context.Context, tenant uint64) string) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: ShareQuery, Source: "support"}, Title: "Where the public help pages are",
		Description: "The address of the tenant's public help pages, kept current: {link (the front page's; an article's is link/<article id>), problem (why visitors do not see them yet: they are off, or there is no public address)}.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			args, d := f.Args(), deps()
			at := ""
			if base != nil {
				at = strings.TrimRight(strings.TrimSpace(base(args.Context(), args.Principal.TenantID)), "/")
			}
			return data.RerunKeys(f, d, []string{entityHelp}, func() (map[string]json.RawMessage, error) {
				r, _, err := data.Get(args, d, entityHelp, centreID)
				if err != nil {
					return nil, err
				}
				h := centre{tenant: args.Principal.TenantID}
				if r != nil {
					into(r, &h)
				}
				problem := ""
				switch {
				case at == "":
					problem = "This server has no public address yet, so the link works only here. Set it in Settings › Applications › Forms › Public address."
				case !h.Active:
					problem = "Help pages are off, so visitors do not see them."
				}
				return map[string]json.RawMessage{"link": quote(at + h.path()), "problem": quote(problem)}, nil
			})
		},
	})
}
