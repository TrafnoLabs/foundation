package wiring

import (
	"github.com/SgtFlame/foundation/backend/features/billing/receipts"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	recordsdata "github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/text/receipt"
)

// Receipts (forge 55f-2): the nodes the Billing app reads receipts with; the
// files are opened in a child of this program.
func init() {
	Register(Feature{
		Name: "receipts",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			receipts.Contribute(reg, func() receipts.Deps {
				d := receipts.Deps{Files: env.RecordFiles(), Held: recordsdata.HeldFiles(env.RecordDeps())}
				if exe := env.Executable(); exe != "" {
					d.Read = receipt.Child(exe)
				}
				return d
			})
			return nil
		},
	})
}
