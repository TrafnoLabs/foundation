package wiring

import (
	"encoding/json"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	gamelore "github.com/SgtFlame/foundation/backend/features/game/lore"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// A game's lore beside the story bible it is from (forge 394b-1), read as
// whoever looks.
func init() {
	Register(Feature{
		Name: "gamelore",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			gamelore.Contribute(reg, func() gamelore.Deps { return gameLoreDeps(env) })
			return nil
		},
	})
}

func gameLoreDeps(env *Env) gamelore.Deps {
	return gamelore.Deps{
		Changes: env.ChronicleChanges,
		Bible: func(args foundation.ServiceArgs, project string) chronicleservice.BibleResponse {
			return env.Chronicle().Bible(chronicleservice.BibleArgs{ServiceArgs: args, Scope: chronicle.ScopeProject + project})
		},
		Title: func(args foundation.ServiceArgs, project string) string {
			id, _ := json.Marshal(project)
			got, err := data.Find(args, env.RecordDeps(), data.Query{Entity: docs.EntityPage, Filter: &data.Filter{Field: "_id", Op: "eq", Value: id}, Fields: []string{"title"}, Limit: 1})
			if err != nil || len(got.Records) == 0 {
				return ""
			}
			var title string
			_ = json.Unmarshal(got.Records[0]["title"], &title)
			return title
		},
	}
}
