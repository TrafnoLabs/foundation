package wiring

import (
	"context"
	"slices"
	"strconv"
	"strings"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/dataclass/things"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/docs/drive"
	docsnodes "github.com/SgtFlame/foundation/backend/features/docs/nodes"
	docstools "github.com/SgtFlame/foundation/backend/features/docs/tools"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// Docs (forge 35a-2): the nodes the docs library app's graphs reach a
// Volume with, and page.saved whenever a page's document file is written;
// since 35a-3 also the tools docs.search and docs.read; since 35d-2 the
// docs.drive@1 contract and the docs.google type (Google Docs import).
func init() {
	Register(Feature{
		Name: "docs",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			docsEnv = env
			if env != nil {
				// Who reads a book reads its story bible (forge 81b-1)
				chronicle.SetProjectClosed(func(ctx context.Context, tenant uint64, scope string) (bool, error) {
					return docsDeps(env).Closed(ctx, tenant, strings.TrimPrefix(scope, chronicle.ScopeProject))
				})
				data.SetClosedVolumes(func(p foundation.Principal) []string {
					root := env.Knowledge().Root
					if root == "" {
						return nil
					}
					var ids []string
					for id := range volumeservice.ClosedVolumes(kbservice.RootFor(root, p)) {
						ids = append(ids, strconv.FormatUint(id, 10))
					}
					slices.Sort(ids)
					return ids
				})
				things.SetClosed(func(args foundation.ServiceArgs, open []things.Thing) []bool { return ClosedThings(env, args, open) })
				chronicle.SetProjectAccess(func(ctx context.Context, p foundation.Principal) []chronicle.ProjectGrant {
					return docs.ProjectAccess(ctx, env.RecordDeps(), p)
				})
			}
			// Passages of pages are cited as pages (forge 84a-1)
			docs.ContributeSearch(reg, func() docs.Deps { return docsDeps(env) })
			drive.Contribute(reg)
			docsnodes.Contribute(reg, func() docs.Deps { return docsDeps(env) })
			docs.ContributeCollab(reg, func() docs.CollabDeps {
				return docs.CollabDeps{Root: env.Knowledge().Root, Records: env.RecordDeps()}
			})
			docstools.Contribute(reg, func() docstools.Deps { return docsToolsDeps(env) })
			return nil
		},
		Adapter: func(o *adapter.Options) {
			o.Types = append(o.Types, drive.Type())
			o.Contracts = append(o.Contracts, drive.Contract())
			o.Impls = append(o.Impls, drive.Impl(drive.Options{Files: func() drive.Store {
				if docsEnv == nil {
					return nil
				}
				if f := docsEnv.RecordFiles(); f != nil {
					return f
				}
				return nil
			}}))
		},
		Start: func(ctx context.Context, env *Env) error {
			stop := docs.FollowSaves(ctx, env.Knowledge().Root, env.VolumeFiles(), func() *bus.Bus { return busOf(env.Connections()) })
			go func() { <-ctx.Done(); stop() }()
			return nil
		},
	})
}

// docsDeps are what Docs' nodes and those built on its pages need.
func docsDeps(env *Env) docs.Deps {
	kb := env.Knowledge()
	return docs.Deps{Root: kb.Root, Volumes: kb.Volumes, Records: env.RecordDeps(), Files: env.RecordFiles(), Collab: kb.Collab, Parse: parseService(env)}
}

// docsEnv is the env docs was contributed with, read by docs.google when
// an export comes.
var docsEnv *Env

func busOf(d connections.Deps) *bus.Bus { return d.Bus }

// docsToolsDeps are what the Docs tools read and change pages with.
func docsToolsDeps(env *Env) docstools.Deps {
	kb := env.Knowledge()
	return docstools.Deps{Root: kb.Root, Retrieval: kb.Retrieval, Records: env.RecordDeps(), Collab: kb.Collab,
		Bus: func() *bus.Bus { return busOf(env.Connections()) }}
}
