package tenantdto

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
)

// Suspension is one of a tenant's (forge 88k-5); without LiftedAt it is
// closed now.
type Suspension struct {
	Why       string     `json:"why"`
	By        string     `json:"by,omitempty"` // a person's name
	At        time.Time  `json:"at"`
	LiftedWhy string     `json:"liftedWhy,omitempty"`
	LiftedBy  string     `json:"liftedBy,omitempty"`
	LiftedAt  *time.Time `json:"liftedAt,omitempty"`
}

func suspensionsFrom(all []tenantservice.Suspension) []Suspension {
	var out []Suspension
	for _, s := range all {
		out = append(out, Suspension{Why: s.Why, By: s.ByName, At: s.At, LiftedWhy: s.LiftedWhy, LiftedBy: s.LiftedByName, LiftedAt: s.LiftedAt})
	}
	return out
}

// SuspendRequest suspends a tenant or lifts it.
type SuspendRequest struct {
	TenantID uint64 `json:"tenantId,string"`
	Why      string `json:"why"`
}

func (r SuspendRequest) ToSuspendArgs(args features.ServiceArgs) tenantservice.SuspendArgs {
	return tenantservice.SuspendArgs{ServiceArgs: args, TenantID: r.TenantID, Why: r.Why}
}

func (r SuspendRequest) ToLiftArgs(args features.ServiceArgs) tenantservice.LiftArgs {
	return tenantservice.LiftArgs{ServiceArgs: args, TenantID: r.TenantID, Why: r.Why}
}
