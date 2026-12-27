package wiring

import (
	"github.com/gin-gonic/gin"

	gamefiles "github.com/SgtFlame/foundation/backend/features/game/files"
)

// Files of games (forge 393j-1): the models, pictures and sounds a game's
// asset parts name, looked at in a child of this program and kept by hash.
func init() {
	Register(Feature{
		Name: "gamefiles",
		Routes: func(router gin.IRouter, env *Env) {
			if env == nil || env.JetStreamFor == nil {
				return
			}
			gamefiles.Register(router, func() gamefiles.Store { return gameFiles(env) })
		},
	})
}

func gameFiles(env *Env) gamefiles.Store {
	return gamefiles.Store{JetStreamFor: env.JetStreamFor, Look: gamefiles.Child(env.Executable())}
}
