package identitydto

import (
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity/leaving"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// LeaveRequest deletes the person's account (forge 88k-9), with the tenants
// they alone own.
type LeaveRequest struct {
	With []string `json:"with,omitempty"`
}

// IDs reads ids that travel as text; one that is none is left out.
func IDs(all []string) (out []uint64) {
	for _, s := range all {
		if id, err := strconv.ParseUint(s, 10, 64); err == nil {
			out = append(out, id)
		}
	}
	return out
}

// LeavingLinkRequest is about a mailed link.
type LeavingLinkRequest struct {
	Token string   `json:"token"`
	Do    string   `json:"do"`
	With  []string `json:"with,omitempty"`
}

func (r LeavingLinkRequest) ToArgs(args features.ServiceArgs) identityservice.LeavingLinkArgs {
	return identityservice.LeavingLinkArgs{ServiceArgs: args, Token: r.Token, Do: r.Do, With: IDs(r.With)}
}

type ComeBackRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// Held is a tenant the person alone owns.
type Held struct {
	ID       uint64 `json:"id,string"`
	Name     string `json:"name"`
	People   int    `json:"people"`
	Personal bool   `json:"personal,omitempty"`
	Paid     bool   `json:"paid,omitempty"`
	Stays    bool   `json:"stays,omitempty"`
}

// HeldFrom converts what must be settled.
func HeldFrom(all []leaving.Held) []Held {
	out := make([]Held, 0, len(all))
	for _, t := range all {
		out = append(out, Held{ID: t.ID, Name: t.Name, People: t.People, Personal: t.Personal, Paid: t.Paid, Stays: t.Stays})
	}
	return out
}

type LeavingResponse struct {
	rest.Status
	Does      string     `json:"does,omitempty"`
	Until     *time.Time `json:"until,omitempty"`
	Name      string     `json:"name,omitempty"`
	Guest     bool       `json:"guest,omitempty"`
	LastAdmin bool       `json:"lastAdmin,omitempty"`
	Tenants   []Held     `json:"tenants"`
}

func LeavingResponseFrom(resp identityservice.LeavingResponse) LeavingResponse {
	return LeavingResponse{Status: rest.StatusFrom(resp.Common), Does: resp.Does, Until: resp.Until, Name: resp.Name, Guest: resp.Guest, LastAdmin: resp.Settle.LastAdmin, Tenants: HeldFrom(resp.Settle.Tenants)}
}
