package wiring

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	feat "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/notifications"
	"github.com/SgtFlame/foundation/backend/features/web/search"
	"github.com/SgtFlame/foundation/backend/features/web/search/exa"
	"github.com/SgtFlame/foundation/backend/features/web/search/searchtest"
)

// Web search (forge 67a): web.search@1, Exa (forge 67b), the Web search
// test server with its control call, the Web search node and the
// web.search tool, searching on the tenant's first web search connection
// the caller may use unless its settings name one, cached in the tenant's
// JetStream, held to the settings and the day's budgets (forge 67c) and
// charged to usage; and the web retrieval source.
func init() {
	Register(Feature{
		Name: "websearch",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			search.Contribute(reg)
			search.ContributeAccess(reg)
			search.ContributeSettings(reg)
			searchtest.Contribute(reg)
			js := func(ctx context.Context, tenant uint64) (jetstream.JetStream, error) {
				if env == nil || env.JetStreamFor == nil {
					return nil, errors.New("no JetStream")
				}
				return env.JetStreamFor(ctx, tenant)
			}
			cache, budget := search.KV(js), search.KVBudget(js)
			deps := func() search.Deps {
				return search.Deps{
					Connectors: env.Connectors(),
					Cache:      cache,
					Budget:     budget,
					Config:     env.Config,
					Meter: func(ctx context.Context, provider, op string, status int, start time.Time, cost int64, currency string) {
						env.Recorder().Charge(ctx, search.Feature, provider, op, status, start, cost, currency)
					},
					Default: func(args feat.ServiceArgs) string { return defaultSearch(args, env.Connections()) },
					Warn: func(ctx context.Context, tenant uint64, day string, used, limit int) {
						warnSearches(ctx, env, tenant, day, used, limit)
					},
				}
			}
			search.ContributeNodes(reg, deps)
			search.ContributeSource(reg, deps)
			search.ContributeGoogle(reg, deps)
			searchtest.ContributeLive(reg, func() connections.Deps { return env.Connections() }) // searchtest.call, for forge searchtest
			return nil
		},
		Adapter: func(o *adapter.Options) {
			o.Types = append(o.Types, searchtest.Type(), exa.Type())
			o.Contracts = append(o.Contracts, search.Contract(), searchtest.ControlContract())
			o.Impls = append(o.Impls, searchtest.Default.Impl(), exa.Impl(exa.Options{}))
		},
	})
}

// defaultSearch is the tenant's first web.search connection the caller
// may use, "" when none (web search is then off), for a tenant whose
// settings name none.
func defaultSearch(args feat.ServiceArgs, d connections.Deps) string {
	if d.Projections == nil {
		return ""
	}
	list, err := connections.List(args, d, "", search.ContractRef)
	if err != nil {
		return ""
	}
	for _, v := range list {
		if connections.Usable(v.Connection) == "" && d.CheckUse(args, v.Connection) == nil {
			return v.ID
		}
	}
	return ""
}

// warnSearches tells the tenant's Owners once a day that 80% of its web
// searches are used.
func warnSearches(ctx context.Context, env *Env, tenant uint64, day string, used, limit int) {
	n := notifications.Notification{App: "web", Kind: "webSearch", Key: "web:search:" + day, Title: "Most of today's web searches are used",
		Body: fmt.Sprintf("%d of the tenant's %d web searches for today are used. More can be allowed in Settings › AI › Web search; the count starts again at midnight UTC.", used, limit)}
	for _, o := range authz.Owners(tenant) {
		n.Recipients = append(n.Recipients, strconv.FormatUint(o, 10))
	}
	if len(n.Recipients) > 0 {
		// It logs what failed itself
		_, _ = notifications.Notify(feat.ServiceArgs{Ctx: ctx, Principal: feat.ServicePrincipal(tenant)}, env.RecordDeps(), n)
	}
}
