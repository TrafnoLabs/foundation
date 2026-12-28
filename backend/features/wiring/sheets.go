package wiring

import (
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/sheets"
)

// Tables of apps' records in spreadsheets (forge 80b-1): an app registers
// its own on sheets.Tables from its own file.
func init() {
	Register(Feature{
		Name: "sheets",
		Contribute: func(reg *extensions.Registry, _ *Env) error {
			sheets.Contribute(reg)
			return nil
		},
	})
}
