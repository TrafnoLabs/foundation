package wiring

import (
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	kbnodes "github.com/SgtFlame/foundation/backend/features/kb/nodes"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/nexus/library"
)

// Read-only Volumes in Nexus spaces (forge 68s-2): Readable Volumes for
// the space.setVolumes command, the spaces' volume.read voucher, and the
// library queries.
func init() {
	Register(Feature{
		Name: "nexuslibrary",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			guides := DocumentationGuides(func() *Env { return env })
			root := func() string { return env.Knowledge().Root }
			deps := func() library.Deps {
				d := nexusLibrary(env)
				d.Guides = guides
				return d
			}
			kbnodes.ContributeVolumes(reg, root)
			kbnodes.ContributeMakeVolume(reg, func() volumeservice.Service { return env.Knowledge().Volumes })
			library.Contribute(reg, deps)
			if env != nil {
				authz.Vouch("volume.read", "nexus.spaces", library.Vouch(deps))
			}
			return nil
		},
	})
}

func nexusLibrary(env *Env) library.Deps {
	kb := env.Knowledge()
	return library.Deps{Records: env.RecordDeps(), Root: kb.Root, Retrieval: kb.Retrieval}
}
