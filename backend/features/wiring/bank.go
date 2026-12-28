package wiring

import (
	"github.com/SgtFlame/foundation/backend/features/bank"
	"github.com/SgtFlame/foundation/backend/features/bank/banktest"
	"github.com/SgtFlame/foundation/backend/features/bank/plaid"
	"github.com/SgtFlame/foundation/backend/features/bank/simplefin"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// Bank (forge 83b-1): bank.accounts@1, the contract for services that let a
// person read their own bank accounts, the Bank test server with its
// control call, Plaid, and SimpleFIN (forge 83b-3).
func init() {
	Register(Feature{
		Name: "bank",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			bank.Contribute(reg)
			banktest.Contribute(reg)
			banktest.ContributeLive(reg, func() connections.Deps { return env.Connections() }) // banktest.call, for forge banktest
			return nil
		},
		Adapter: func(o *adapter.Options) {
			o.Types = append(o.Types, banktest.Type(), plaid.Type(), simplefin.Type())
			o.Contracts = append(o.Contracts, bank.Contract(), banktest.ControlContract())
			o.Impls = append(o.Impls, banktest.Default.Impl(), plaid.Impl(plaid.Options{}), simplefin.Impl(simplefin.Options{}))
		},
	})
}
