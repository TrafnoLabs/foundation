package wiring

import (
	"context"

	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	kblive "github.com/SgtFlame/foundation/backend/features/kb/live"
	"github.com/SgtFlame/foundation/backend/features/kb/pages"
	"github.com/SgtFlame/foundation/backend/features/kb/reading"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	volumeimpl "github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice/impl"
	volumeproxy "github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice/proxy"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice"
)

// PDF and Word files in Volumes (forge 84b-2): their settings, the live
// query a folder on screen follows, and where the volume service keeps the
// pieces of a file on its way. Since forge 84b-3 what they say is read in the
// background, in the process that holds the Volumes, and since 84c-1 the pages
// of a PDF are shown.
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
				volumeimpl.LateViewer(&pages.Viewer{
					Parse: func() parseservice.Service { return parseService(env) },
					Pictures: func() pages.Pictures {
						if env.JetStreamFor == nil {
							return nil
						}
						return pages.Store{JetStreamFor: env.JetStreamFor}
					},
				})
			}
			return nil
		},
		Start: func(ctx context.Context, env *Env) error {
			root, events := env.Knowledge().Root, env.VolumeFiles()
			if root == "" || events == nil || !env.Services().Runs(volumeproxy.Service) {
				return nil
			}
			reading.New(root, events, func() parseservice.Service { return parseService(env) }).Start(ctx)
			return nil
		},
	})
}
