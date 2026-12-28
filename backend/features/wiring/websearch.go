package wiring

import (
	"context"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	feat "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/web/search"
	"github.com/SgtFlame/foundation/backend/features/web/search/exa"
	"github.com/SgtFlame/foundation/backend/features/web/search/searchtest"
)

// Web search (forge 67a): web.search@1, Exa (forge 67b), the Web search
// test server with its control call, the Web search node and the
// web.search tool, searching on the tenant's first web search connection
// the caller may use, cached an hour in the tenant's JetStream and charged
// to usage.
func init() {
	Register(Feature{
		Name: "websearch",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			search.Contribute(reg)
			searchtest.Contribute(reg)
			var cache search.Store
			search.ContributeNodes(reg, func() search.Deps {
				if cache == nil && env != nil && env.JetStreamFor != nil {
					cache = search.KV(func(ctx context.Context, tenant uint64) (jetstream.JetStream, error) {
						return env.JetStreamFor(ctx, tenant)
					})
				}
				return search.Deps{
					Connectors: env.Connectors(),
					Cache:      cache,
					Meter: func(ctx context.Context, provider, op string, status int, start time.Time, cost int64, currency string) {
						env.Recorder().Charge(ctx, search.Feature, provider, op, status, start, cost, currency)
					},
					Default: func(args feat.ServiceArgs) string { return defaultSearch(args, env.Connections()) },
				}
			})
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
// may use, "" when none (web search is then off); 67c's settings name one.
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
