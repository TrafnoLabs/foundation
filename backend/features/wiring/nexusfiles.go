package wiring

import (
	"context"
	"net/http"
	"time"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/guest"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/live/services/liveservice"
	"github.com/SgtFlame/foundation/backend/features/logging"
	nexusfiles "github.com/SgtFlame/foundation/backend/features/nexus/files"
	"github.com/SgtFlame/foundation/backend/features/nexus/library"
	"github.com/SgtFlame/foundation/backend/features/reader"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/text/epub"
	"github.com/gin-gonic/gin"
)

// Files in Nexus messages (forge 68v-1): the guard over them, the guest's
// and the member's routes, and the sweep of the bytes no message holds.
func init() {
	Register(Feature{
		Name: "nexusfiles",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			nexusfiles.ContributeNodes(reg, func() nexusfiles.Deps {
				if env == nil {
					return nexusfiles.Deps{}
				}
				return nexusFiles(env)
			})
			if env != nil {
				data.GuardFiles("nexus", nexusfiles.Guard{Deps: func() nexusfiles.Deps { return nexusFiles(env) }})
			}
			return nil
		},
		Start: func(ctx context.Context, env *Env) error {
			if env == nil || env.Identity == nil || env.JetStreamFor == nil {
				return nil
			}
			go func() {
				tick := time.NewTicker(15 * time.Minute)
				defer tick.Stop()
				for {
					select {
					case <-ctx.Done():
						return
					case <-tick.C:
						sweepNexusFiles(ctx, env)
					}
				}
			}()
			return nil
		},
		Routes: func(router gin.IRouter, env *Env) {
			if env == nil || env.Identity == nil {
				return
			}
			deps := func() nexusfiles.Deps { return nexusFiles(env) }
			sessions := nexusfiles.Sessions{
				Guest:  func(r *http.Request) (foundation.Principal, error) { return guest.Authenticate(r, env.Identity.Signer) },
				Member: liveservice.MemberArgs,
			}
			nexusfiles.Register(router, deps, sessions)
			// an EPUB in a message is read here (forge 81n-1)
			reader.RegisterAssets(router)
			nexusfiles.RegisterReader(router, deps, sessions, books(env))
			library.RegisterPictures(router, func() library.Deps { return nexusLibrary(env) }, sessions)
			library.RegisterFiles(router, func() library.Deps { return nexusLibrary(env) }, func() volumeservice.Service { return env.Knowledge().Volumes }, sessions)
		},
	})
}

// books is the process's one EPUB reader, which keeps the books read lately
// open, opening each in a child process.
func books(env *Env) *reader.Server {
	env.reader.once.Do(func() {
		env.reader.books = reader.New(func() reader.Deps {
			return reader.Deps{Read: epub.ChildReader(env.Executable()), JetStreamFor: env.JetStreamFor}
		})
	})
	return env.reader.books
}

func nexusFiles(env *Env) nexusfiles.Deps {
	return nexusfiles.Deps{Records: env.RecordDeps(), Files: env.RecordFiles(), JetStreamFor: env.JetStreamFor,
		Settings: func(ctx context.Context, tenant uint64) nexusfiles.Settings {
			if env.Config == nil {
				return nexusfiles.Settings{}
			}
			st, _ := config.Read[nexusfiles.Settings](env.Config, foundation.ServiceArgs{Ctx: ctx, Principal: foundation.ServicePrincipal(tenant)}, "app.nexus")
			return st
		}}
}

func sweepNexusFiles(ctx context.Context, env *Env) {
	log := logging.In("nexus").Tags("files")
	var tenants []uint64
	if err := env.Identity.DB.WithContext(ctx).Model(&identity.Tenant{}).Pluck("id", &tenants).Error; err != nil {
		log.Warn(ctx, "cannot list the tenants to sweep message files: %v", err)
		return
	}
	for _, t := range append(tenants, foundation.GlobalTenantID) {
		if n, err := nexusFiles(env).Sweep(ctx, t); err != nil {
			log.With("tenantId", t).Warn(ctx, "sweeping message files: %v", err)
		} else if n > 0 {
			log.With("tenantId", t).Info(ctx, "deleted %d message files no message holds", n)
		}
	}
}
