package wiring

import (
	"github.com/SgtFlame/foundation/backend/features/extensions"
	manuscriptnodes "github.com/SgtFlame/foundation/backend/features/manuscript/nodes"
)

// The writing app (forge 81a-1): its nodes. The library app itself is
// seeded by Forge's starter, after Docs, which it requires.
func init() {
	Register(Feature{
		Name: "manuscript",
		Contribute: func(reg *extensions.Registry, _ *Env) error {
			manuscriptnodes.Contribute(reg)
			return nil
		},
	})
}
