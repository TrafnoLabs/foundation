package wiring

import (
	"context"
	"errors"
	"slices"
	"time"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/logging"
)

// resumeAgain is how long a tenant that could not be resumed waits.
var resumeAgain = time.Minute

// Resume starts again, in every tenant and the global one, the projectors
// and followers that ran there before this process (forge 099-178). Each
// otherwise starts when somebody first needs it, and what an upgrade or a
// job commits before then waits: the copy of apps' names waited until the
// tenant's App Builder was opened. follow are the features' Follow functions;
// one that never ran in a tenant is left for its first use.
//
// serve calls it in the background once its services are made. It returns
// when every tenant there was has been resumed, or ctx ends; a tenant made
// later starts what it needs itself.
func Resume(ctx context.Context, p *project.Projections, tenants func() ([]uint64, error), follow ...func(foundation.ServiceArgs) error) {
	log := logging.In("resume")
	done := map[uint64]bool{}
	for {
		ids, err := tenants()
		if err != nil && ctx.Err() == nil {
			log.Warn(ctx, "cannot list the tenants: %v", err)
		}
		if !slices.Contains(ids, foundation.GlobalTenantID) {
			ids = append(slices.Clone(ids), foundation.GlobalTenantID)
		}
		again := err != nil
		for _, t := range ids {
			if done[t] || ctx.Err() != nil {
				continue
			}
			if err := resumeTenant(ctx, p, t, follow); err != nil {
				if ctx.Err() == nil {
					log.Error(ctx, err, "cannot start everything that follows the changes of tenant %d; trying again", t)
				}
				again = true
				continue
			}
			done[t] = true
		}
		if !again {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(resumeAgain):
		}
	}
}

func resumeTenant(ctx context.Context, p *project.Projections, tenant uint64, follow []func(foundation.ServiceArgs) error) error {
	// the projectors first: followers read them
	errs := []error{p.ResumeAll(ctx, tenant)}
	args := foundation.ServiceArgs{Ctx: project.Resuming(ctx), Principal: foundation.ServicePrincipal(tenant)}
	for _, f := range follow {
		errs = append(errs, f(args))
	}
	return errors.Join(errs...)
}
