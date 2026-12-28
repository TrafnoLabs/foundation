package wiring

import (
	"github.com/gin-gonic/gin"

	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/sheets"
	"github.com/SgtFlame/foundation/backend/features/text/xlsx"
)

// Tables of apps' records in spreadsheets (forge 80b-1): an app registers
// its own on sheets.Tables from its own file. Excel files are read and
// written (forge 80a-4) in a child of this program.
func init() {
	Register(Feature{
		Name: "sheets",
		Contribute: func(reg *extensions.Registry, _ *Env) error {
			sheets.Contribute(reg)
			return nil
		},
		Routes: func(router gin.IRouter, env *Env) {
			sheets.RegisterExcel(router, func() xlsx.Converter { return xlsx.Child(env.Executable()) })
		},
	})
}
