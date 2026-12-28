package wiring

import (
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	kblive "github.com/SgtFlame/foundation/backend/features/kb/live"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	volumeimpl "github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice/impl"
)

// PDF and Word files in Volumes (forge 84b-2): their settings, the live
// query a folder on screen follows, and where the volume service keeps the
// pieces of a file on its way.
func init() {
	Register(Feature{
		Name: "volumefiles",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			volumeservice.ContributeSettings(reg)
			kblive.ContributeFolder(reg, func() string { return env.Knowledge().Root })
			if env != nil {
				volumeimpl.Late(
					func() volumeservice.Uploads {
						if files := env.RecordFiles(); files != nil {
							return files
						}
						return nil
					},
					func() config.Reader { return env.Config })
			}
			return nil
		},
	})
}
