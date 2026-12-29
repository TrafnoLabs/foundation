package tenantdto

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

type ExportRequest struct {
	TenantID uint64 `json:"tenantId,string"`
	Mine     bool   `json:"mine"`
}

func (r ExportRequest) ToArgs(args features.ServiceArgs, session string) tenantservice.ExportArgs {
	return tenantservice.ExportArgs{ServiceArgs: args, TenantID: r.TenantID, Mine: r.Mine, Session: session}
}

// Export is a copy of what is in a tenant (forge 88k-11).
type Export struct {
	ID       uint64     `json:"id,string"`
	TenantID uint64     `json:"tenantId,string"`
	Tenant   string     `json:"tenant,omitempty"`
	Mine     bool       `json:"mine,omitempty"`
	State    string     `json:"state"` // waiting, running, ready or failed
	Step     string     `json:"step,omitempty"`
	Size     int64      `json:"size,omitempty"`
	Error    string     `json:"error,omitempty"`
	AskedAt  time.Time  `json:"askedAt"`
	Until    *time.Time `json:"until,omitempty"` // when a ready one is dropped
	// Parting: from a personal tenant they are no longer in (forge 79a-4)
	Parting bool `json:"parting,omitempty"`
}

func exportFrom(e tenantservice.Export) Export {
	out := Export{ID: e.ID, TenantID: e.TenantID, Tenant: e.Tenant, Mine: e.Mine, State: e.State, Step: e.Step, Size: e.Size, Error: e.Error, AskedAt: e.AskedAt, Parting: e.Parting}
	if e.ReadyAt != nil {
		until := e.Until()
		out.Until = &until
	}
	return out
}

type ExportResponse struct {
	rest.Status
	Export *Export `json:"export,omitempty"`
}

func ExportResponseFrom(resp tenantservice.ExportResponse) ExportResponse {
	out := ExportResponse{Status: rest.StatusFrom(resp.Common)}
	if resp.Common.Code < 300 {
		e := exportFrom(tenantservice.Export{Export: resp.Export})
		out.Export = &e
	}
	return out
}

type ExportsResponse struct {
	rest.Status
	Exports []Export `json:"exports"`
}

func ExportsResponseFrom(resp tenantservice.ExportsResponse) ExportsResponse {
	out := ExportsResponse{Status: rest.StatusFrom(resp.Common), Exports: make([]Export, len(resp.Exports))}
	for i, e := range resp.Exports {
		out.Exports[i] = exportFrom(e)
	}
	return out
}
