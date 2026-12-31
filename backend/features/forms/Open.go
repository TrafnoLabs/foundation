package forms

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// OpenQuery is forms.open (forge 60d-3).
const OpenQuery = "forms.open"

// openMost is how many forms forms.open lists.
const openMost = 500

// OpenForm is a form a member may fill in.
type OpenForm struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Entity      string `json:"entity"`
}

// Open is the published forms for signed-in members, by title, without
// those left out of the list. Any member may fill each of them in
// (forms.fill, form.submit), so they are read as the forms service.
func Open(args features.ServiceArgs, deps data.Deps) ([]OpenForm, error) {
	out := []OpenForm{}
	pr := args.Principal
	if pr.Kind != features.PrincipalService && (pr.Kind != features.PrincipalUser || pr.Guest) {
		return out, nil
	}
	service := args
	service.Principal = features.ServicePrincipalFor(pr.TenantID, "forms")
	res, err := data.Find(service, deps, data.Query{Entity: EntityForm, Limit: openMost})
	if err != nil {
		return nil, err
	}
	for _, r := range res.Records {
		var audience string
		var unlisted bool
		_ = json.Unmarshal(r["audience"], &audience)
		_ = json.Unmarshal(r["unlisted"], &unlisted)
		var def Definition
		if audience == "public" || unlisted || records.IsNull(r["published"]) || json.Unmarshal(r["published"], &def) != nil || def.Entity == "" {
			continue
		}
		f := OpenForm{Title: def.Title, Entity: def.Entity}
		_ = json.Unmarshal(r["_id"], &f.ID)
		_ = json.Unmarshal(r["description"], &f.Description)
		if f.Title == "" {
			f.Title = "Form"
		}
		out = append(out, f)
	}
	slices.SortStableFunc(out, func(a, b OpenForm) int {
		return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
	})
	return out, nil
}

// contributeOpen registers forms.open.
func contributeOpen(reg *extensions.Registry, deps func() data.Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: OpenQuery, Source: "forms"}, Title: "Forms to fill in",
		Description: fmt.Sprintf("The published forms the tenant's signed-in members may fill in, by title, kept current: {forms: [{id, title, description, entity (what an answer makes)}]}, at most %d. Forms for anyone with the link and forms left out of the list are not in it. Every member may read it; a guest gets none.", openMost),
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			args, d := f.Args(), deps()
			return data.RerunKeys(f, d, []string{EntityForm}, func() (map[string]json.RawMessage, error) {
				l, err := Open(args, d)
				if err != nil {
					return nil, err
				}
				raw, err := json.Marshal(l)
				return map[string]json.RawMessage{"forms": raw}, err
			})
		},
	})
}
