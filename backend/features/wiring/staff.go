package wiring

import (
	"github.com/SgtFlame/foundation/backend/features/extensions"
	staffnodes "github.com/SgtFlame/foundation/backend/features/staff/nodes"
)

// The staff directory (forge 65a): the node that works out who reports to
// whom. The library app itself is seeded by Forge's starter.
func init() {
	Register(Feature{
		Name: "staff",
		Contribute: func(reg *extensions.Registry, _ *Env) error {
			staffnodes.Contribute(reg)
			return nil
		},
	})
}
