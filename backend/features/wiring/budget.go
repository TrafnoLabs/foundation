package wiring

import (
	budgetnodes "github.com/SgtFlame/foundation/backend/features/budget/nodes"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// The personal budget (forge 83a-1): the nodes that play one forward and
// check what goes in it. The library app itself is seeded by Forge's starter.
func init() {
	Register(Feature{
		Name: "budget",
		Contribute: func(reg *extensions.Registry, _ *Env) error {
			budgetnodes.Contribute(reg)
			return nil
		},
	})
}
