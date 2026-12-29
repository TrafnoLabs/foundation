package wiring

import (
	"github.com/SgtFlame/foundation/backend/features/extensions"
	followupsnodes "github.com/SgtFlame/foundation/backend/features/followups/nodes"
)

// Follow-up templates and plans (forge 61a): the nodes that change their
// steps and work out what a plan does next. The library app itself is seeded
// by Forge's starter.
func init() {
	Register(Feature{
		Name: "followups",
		Contribute: func(reg *extensions.Registry, _ *Env) error {
			followupsnodes.Contribute(reg)
			return nil
		},
	})
}
