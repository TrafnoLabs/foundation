package appcatalogdto

import (
	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/apps/updates"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// Pick is which stays where the tenant and an update changed one thing.
type Pick struct {
	App   string `json:"app"`
	Type  string `json:"type"`
	ID    string `json:"id"`
	Path  string `json:"path"`
	Yours bool   `json:"yours"`
}

// PicksOf are picks as the service takes them.
func PicksOf(picks []Pick) []updates.Pick {
	var out []updates.Pick
	for _, p := range picks {
		out = append(out, updates.Pick(p))
	}
	return out
}

type ReviewUpdateRequest struct {
	App      string `json:"app"`
	TenantID uint64 `json:"tenantId,string"`
	Picks    []Pick `json:"picks,omitempty"`
}

// ToArgs are the request's service args.
func (r ReviewUpdateRequest) ToArgs(args features.ServiceArgs) appcatalogservice.ReviewUpdateArgs {
	return appcatalogservice.ReviewUpdateArgs{ServiceArgs: args, App: r.App, TenantID: r.TenantID, Picks: PicksOf(r.Picks)}
}

// ChangeGroup is what changed in one part, in words.
type ChangeGroup struct {
	Type    string   `json:"type"`
	ID      string   `json:"id"`
	Part    string   `json:"part"`
	Lines   []string `json:"lines"`
	More    int      `json:"more"`    // lines left out
	Waiting bool     `json:"waiting"` // the tenant's own, not published yet: the update brings it into use
}

// UpdateClash is one thing both changed.
type UpdateClash struct {
	App    string `json:"app"`
	Type   string `json:"type"`
	ID     string `json:"id"`
	Path   string `json:"path"`
	Part   string `json:"part"`
	What   string `json:"what"`
	Before string `json:"before"`
	Yours  string `json:"yours"`
	Theirs string `json:"theirs"`
}

// UpdateReview is what an update of one application would do.
type UpdateReview struct {
	App     string        `json:"app"`
	Name    string        `json:"name"`
	Yours   []ChangeGroup `json:"yours"`
	New     []ChangeGroup `json:"new"`
	Clashes []UpdateClash `json:"clashes"`
}

type ReviewUpdateResponse struct {
	rest.Status
	Apps []UpdateReview `json:"apps"`
}

// ReviewUpdateResponseFrom is the service's response.
func ReviewUpdateResponseFrom(resp appcatalogservice.ReviewUpdateResponse) ReviewUpdateResponse {
	out := ReviewUpdateResponse{Status: rest.StatusFrom(resp.Common), Apps: []UpdateReview{}}
	groups := func(in []updates.Group) []ChangeGroup {
		list := []ChangeGroup{}
		for _, g := range in {
			list = append(list, ChangeGroup(g))
		}
		return list
	}
	for _, r := range resp.Apps {
		v := UpdateReview{App: r.App, Name: r.Name, Yours: groups(r.Yours), New: groups(r.New), Clashes: []UpdateClash{}}
		for _, c := range r.Clashes {
			v.Clashes = append(v.Clashes, UpdateClash{App: c.App, Type: c.Type, ID: c.ID, Path: c.Path, Part: c.Part, What: c.What, Before: c.Before, Yours: c.Yours, Theirs: c.Theirs})
		}
		out.Apps = append(out.Apps, v)
	}
	return out
}
