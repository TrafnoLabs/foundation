package tenantdto

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// Removal is a deleted tenant (forge 88k-10).
type Removal struct {
	TenantID uint64 `json:"tenantId,string"`
	// Name is empty once its data is gone, and for one deleted before names
	// were kept.
	Name  string `json:"name,omitempty"`
	State string `json:"state"` // closed, running or done
	// People is how many were in it, left out where that is not known.
	People    *int       `json:"people,omitempty"`
	DeletedAt time.Time  `json:"deletedAt"`
	RemoveAt  *time.Time `json:"removeAt,omitempty"`
	// Ordered says that somebody asked for its data to go now.
	Ordered    bool       `json:"ordered,omitempty"`
	CanRestore bool       `json:"canRestore,omitempty"`
	CanRemove  bool       `json:"canRemove,omitempty"`
	Own        bool       `json:"own,omitempty"`
	Personal   bool       `json:"personal,omitempty"`
	Step       string     `json:"step,omitempty"`
	Problem    string     `json:"problem,omitempty"`
	DoneAt     *time.Time `json:"doneAt,omitempty"`
}

type RemovalsResponse struct {
	rest.Status
	Removals []Removal `json:"removals"`
	// All says that everybody's are listed, for a Super Administrator.
	All bool `json:"all,omitempty"`
}

func RemovalsResponseFrom(resp tenantservice.RemovalsResponse) RemovalsResponse {
	out := RemovalsResponse{Status: rest.StatusFrom(resp.Common), Removals: make([]Removal, len(resp.Removals)), All: resp.All}
	for i, r := range resp.Removals {
		d := Removal{TenantID: r.Subject, Name: r.Name, State: r.State, DeletedAt: r.AskedAt, Ordered: r.OrderedBy != 0, CanRestore: r.CanRestore, CanRemove: r.CanRemove, Own: r.Own, Personal: r.Personal, DoneAt: r.DoneAt}
		if r.People >= 0 {
			d.People = &r.People
		}
		if r.State == identity.RemovalClosed && !r.RemoveAt.IsZero() {
			d.RemoveAt = &r.RemoveAt
		}
		if resp.All { // how it goes is for whoever runs the server
			d.Step, d.Problem = r.Step, r.Error
		}
		out.Removals[i] = d
	}
	return out
}

func (r TenantID) ToRestoreArgs(args features.ServiceArgs) tenantservice.RestoreArgs {
	return tenantservice.RestoreArgs{ServiceArgs: args, TenantID: r.TenantID}
}

func (r TenantID) ToRemoveNowArgs(args features.ServiceArgs, session string) tenantservice.RemoveNowArgs {
	return tenantservice.RemoveNowArgs{ServiceArgs: args, TenantID: r.TenantID, Session: session}
}
