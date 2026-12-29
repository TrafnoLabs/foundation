package wiring

import (
	"context"
	"strings"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/programs"
	"github.com/gin-gonic/gin"
)

// Connected programs (forge 077e-1): the settings that allow them, the
// routes they sign in at and the ones a person manages them with.
func init() {
	Register(Feature{
		Name: "programs",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			programs.Contribute(reg)
			return nil
		},
		Routes: func(router gin.IRouter, env *Env) {
			if env == nil || env.Identity == nil {
				return
			}
			programs.Register(router, env.Programs)
		},
	})
}

// Programs is what a feature that programs work at checks their tokens with.
func (e *Env) Programs() programs.Deps {
	return programs.Deps{
		Programs:   identity.Programs{DB: e.Identity.DB, Signer: e.Identity.Signer},
		PublicBase: func() string { return strings.TrimRight(e.Connections().PublicBase, "/") },
		Enabled: func(ctx context.Context) bool {
			if e.Config == nil {
				return false
			}
			s, err := config.Read[programs.Settings](e.Config, deploymentArgs(ctx), programs.SectionID)
			return err == nil && s.Enabled
		},
		Knowledge: func(ctx context.Context, tenant uint64) bool {
			if e.Config == nil {
				return false
			}
			s, err := config.Read[programs.Settings](e.Config, foundation.ServiceArgs{Ctx: ctx, Principal: foundation.ServicePrincipal(tenant)}, programs.KnowledgeID)
			return err == nil && s.Enabled
		},
	}
}
