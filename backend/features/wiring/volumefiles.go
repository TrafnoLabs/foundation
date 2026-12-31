package wiring

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/SgtFlame/foundation/backend/features/ai/quote"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/credits"
	aisettings "github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	kblive "github.com/SgtFlame/foundation/backend/features/kb/live"
	"github.com/SgtFlame/foundation/backend/features/kb/pages"
	"github.com/SgtFlame/foundation/backend/features/kb/reading"
	"github.com/SgtFlame/foundation/backend/features/kb/scans"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	volumeimpl "github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice/impl"
	volumeproxy "github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice/proxy"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice"
)

// PDF and Word files in Volumes (forge 84b-2): their settings, the live
// query a folder on screen follows, and where the volume service keeps the
// pieces of a file on its way. Since forge 84b-3 what they say is read in the
// background, in the process that holds the Volumes, and since 84c-1 the pages
// of a PDF are shown, and since 84c-2 a model reads those that are scans.
func init() {
	Register(Feature{
		Name: "volumefiles",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			volumeservice.ContributeSettings(reg)
			kblive.ContributeFolder(reg, func() string { return env.Knowledge().Root })
			kblive.ContributeFiles(reg, func() string { return env.Knowledge().Root })
			if err := scans.Contribute(reg, func() volumeservice.Service { return env.Knowledge().Volumes }); err != nil {
				return err
			}
			if env != nil {
				volumeimpl.LateScanner(env.scanner())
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
			scans.Follow(ctx, root, events, func(ctx context.Context, by foundation.Principal, path kbservice.VolumePath) error {
				r := env.Knowledge().Volumes.StartScan(volumeservice.StartScanArgs{ServiceArgs: foundation.ServiceArgs{Ctx: ctx, Principal: by}, Path: path, Auto: true})
				if r.Common.Code >= 300 {
					return errors.New(r.Common.Message)
				}
				return nil
			})
			reading.New(root, events, func() parseservice.Service { return parseService(env) }).Start(ctx)
			return nil
		},
	})
}

// scanner has scanned pages read by a model, as the person who said yes to
// what it may cost.
func (e *Env) scanner() scans.Scanner {
	q := e.quoter()
	return scans.Scanner{
		Config: q.Config, Graph: q.Graph, Price: q.Price,
		Enqueue: func(args foundation.ServiceArgs, r jobs.Request) error {
			raw, err := json.Marshal(r)
			if err != nil {
				return err
			}
			args.Principal = foundation.ServicePrincipal(args.Principal.TenantID)
			if res := e.RecordDeps().Bus.Execute(bus.Request{ServiceArgs: args, ID: "enqueue-" + r.ID, Type: "job.enqueue", Target: r.ID, Args: raw}); res.Common.Code >= 300 {
				return errors.New(res.Common.Message)
			}
			return nil
		},
	}
}

// quoter says what the calls of a graph may cost whoever asks for them.
func (e *Env) quoter() quote.Quoter {
	return quote.Quoter{
		Config: func() config.Reader { return e.Config },
		Graph: func(args foundation.ServiceArgs, id string) (cognition.Graph, bool) {
			if e.Engine == nil {
				return cognition.Graph{}, false
			}
			return e.Engine.Graph(args, id)
		},
		Price: func(ctx context.Context, p foundation.Principal, m aisettings.Model, t aisettings.Tokens, calls int) (credits.Quote, error) {
			return e.AICredits().Quote(ctx, p, m, t, calls)
		},
	}
}
