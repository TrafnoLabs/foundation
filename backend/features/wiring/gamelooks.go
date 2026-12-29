package wiring

import (
	"github.com/SgtFlame/foundation/backend/features/extensions"
	gamefiles "github.com/SgtFlame/foundation/backend/features/game/files"
	gamelooks "github.com/SgtFlame/foundation/backend/features/game/looks"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

// Models of a game made of how something in its story looks (forge 394f-2).
func init() {
	Register(Feature{
		Name: "gamelooks",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			return gamelooks.Contribute(reg, func() gamelooks.Deps {
				return gamelooks.Deps{
					Lore:   gameLoreDeps(nil, env), // which starts no story from here
					Bus:    func() *bus.Bus { return env.RecordDeps().Bus },
					Quoter: env.quoter(),
					Files:  func() gamefiles.Store { return gameFiles(env) },
					Outbox: env.Outbox,
				}
			})
		},
	})
}
