package wiring

import (
	"context"
	"sync"

	"github.com/gin-gonic/gin"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/amounts"
	aisettings "github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/fiction"
	"github.com/SgtFlame/foundation/backend/features/live/services/liveservice"
	"github.com/SgtFlame/foundation/backend/features/manuscript/companion"
	"github.com/SgtFlame/foundation/backend/features/manuscript/imports"
	manuscriptnodes "github.com/SgtFlame/foundation/backend/features/manuscript/nodes"
	"github.com/SgtFlame/foundation/backend/features/manuscript/share"
	"github.com/SgtFlame/foundation/backend/features/manuscript/story"
	nexusfiles "github.com/SgtFlame/foundation/backend/features/nexus/files"
	"github.com/SgtFlame/foundation/backend/features/text/epub"
)

// The writing app (forge 81a-1): its nodes. The library app itself is
// seeded by Forge's starter, after Docs, which it requires.
func init() {
	// Closed once the server is up, since work begun at the start would come
	// before there are records to read
	up := make(chan struct{})
	var once sync.Once
	Register(Feature{
		Name: "manuscript",
		Seed: func(context.Context, Started) error {
			once.Do(func() { close(up) })
			return nil
		},
		Contribute: func(reg *extensions.Registry, env *Env) error {
			manuscriptnodes.Contribute(reg, func() imports.Deps {
				return imports.Deps{Parse: parseService(env), Files: env.RecordFiles(), Docs: docsDeps(env)}
			})
			// Who and what is in a scene, and how they stand (forge 81b-1)
			storyDeps := storyDepsOf(env)
			story.Contribute(reg, storyDeps)
			if env != nil { // which works are fiction (forge 77g-8)
				fiction.Set(story.Teller(storyDeps))
			}
			// The ✒️ Story companion (forge 81c-1)
			companion.Contribute(reg, func() companion.Deps {
				return companion.Deps{Story: storyDeps(), Writing: docsToolsDeps(env)}
			})
			return nil
		},
		// A story bible's entries of its maps follow the bible (forge 394g-1)
		Start: func(ctx context.Context, env *Env) error {
			go func() {
				select {
				case <-up:
				case <-ctx.Done():
					return
				}
				if env.Work != nil && !env.Work.Wait(ctx) {
					return
				}
				story.WatchMaps(ctx, storyDepsOf(env), func() ([]uint64, error) {
					l, err := heldTenants(ctx, env)
					out := make([]uint64, len(l))
					for i, t := range l {
						out[i] = t.ID
					}
					return out, err
				})
			}()
			return nil
		},
		// A book sent to one person by a link (forge 81n-4), and one as it
		// is about to be published (forge 81d-2)
		Routes: func(router gin.IRouter, env *Env) {
			share.Register(router, func() share.Deps {
				return share.Deps{Records: env.RecordDeps(), Files: env.RecordFiles()}
			}, books(env))
			share.RegisterPreview(router, storyDepsOf(env), books(env))
		},
	})
}

func storyDepsOf(env *Env) func() story.Deps {
	return func() story.Deps {
		return story.Deps{Docs: docsDeps(env), Chronicle: env.Chronicle, Changes: env.ChronicleChanges, Price: priceOf(env), Epub: epub.ChildReader(env.Executable()),
			Base:     func(ctx context.Context, tenant uint64) string { return formsBase(ctx, env, tenant) },
			Channels: func() nexusfiles.Deps { return nexusFiles(env) }, Member: liveservice.MemberArgs,
			Engine: func() *engine.Engine { return env.Engine },
			// who may share more of a book (forge 81n-3): the app a tenant is
			// offered is its pages, not the library app beneath them
			Offered: func(ctx context.Context, tenant uint64) (bool, error) {
				return AppIncluded(ctx, tenant, "manuscriptapp")
			},
			Near: func(args foundation.ServiceArgs, project, words string, except []string) ([]story.Near, bool) {
				return companion.Near(docsToolsDeps(env), args, project, words, except)
			},
			Closest: func(args foundation.ServiceArgs, words string, texts []string) ([]int, bool) {
				if env.Embeddings == nil {
					return nil, false
				}
				return companion.Closest(env.Embeddings(), args, words, texts)
			},
			TrashDays: func(args foundation.ServiceArgs) int {
				set, err := config.Read[struct {
					TrashDays int `json:"trashDays"`
				}](env.Config, args, "app."+docs.AppID)
				if err == nil && set.TrashDays > 0 {
					return set.TrashDays
				}
				return 30
			}}
	}
}

// priceOf is about what a model asked at the default level costs for so many
// tokens, in dollars, priced as many small calls. Whoever pays with credits
// is told no amount: the catalog's price is not theirs.
func priceOf(env *Env) func(args foundation.ServiceArgs, in, out int) float64 {
	return func(args foundation.ServiceArgs, in, out int) float64 {
		if env.Config == nil || amounts.InCredits(args.Context(), args.Principal) {
			return 0
		}
		levels, err := config.Read[aisettings.Levels](env.Config, args, aisettings.LevelsID)
		if err != nil {
			return 0
		}
		models, err := config.Read[aisettings.Models](env.Config, args, aisettings.ModelsID)
		if err != nil {
			return 0
		}
		level, _ := levels.Find("")
		m, ok := models.ByID(level.ModelRef)
		if !ok || (m.Pricing.Currency != "" && m.Pricing.Currency != "USD") {
			return 0
		}
		const some = 10_000 // tokens of one call
		micros := float64(m.Pricing.CostMicros(aisettings.Tokens{Input: some}))*float64(in) + float64(m.Pricing.CostMicros(aisettings.Tokens{Output: some}))*float64(out)
		return micros / some / 1e6
	}
}
