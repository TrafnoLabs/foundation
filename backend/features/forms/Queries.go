package forms

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// The queries.
const (
	DefinitionQuery  = "forms.definition"
	SubmissionsQuery = "forms.submissions"
)

// DefinitionView is what forms.definition sends.
type DefinitionView struct {
	Form     data.Record `json:"form"`
	Fields   []Field     `json:"fields"`
	Targets  []Target    `json:"targets"`
	Problems []Problem   `json:"problems"`
	// Changed is set while a published form differs from what it serves
	Changed bool `json:"changed"`
	// Intake is set when the owning app makes the form's records from its
	// responses (records.Access.Intake)
	Intake *records.Intake `json:"intake"`
}

// ContributeQueries registers forms.definition and forms.submissions.
func ContributeQueries(reg *extensions.Registry, deps func() data.Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: DefinitionQuery, Source: "forms"}, Title: "A form's definition",
		Description: "A form as the builder and the Form view show it, kept current: {form (its record), fields (in page and rank order), targets (its extra records), problems ([{path, code, message}]: what form.publish would refuse, and whether its publisher can still write its records), changed (whether a published form has changes form.publish has not published, which form.revert drops), intake (for a type such as a support ticket, which its own app makes from each response: {fields a question may fill, asked, the ones worth asking}; answers to questions that fill no field become its message)}. Each key changes as a whole.",
		Params:      json.RawMessage(`{"type":"object","properties":{"form":{"type":"string","description":"The form's id"}},"required":["form"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"form":"7349201"}`)},
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p struct{ Form string }
			_ = json.Unmarshal(f.Params(), &p)
			args := f.Args()
			res := records.Resource(args.Principal, EntityForm)
			if err := authz.Check(args.Context(), args.Principal, "record.read", res).Err("record.read", res); err != nil {
				return err
			}
			d := deps()
			return data.RerunKeys(f, d, []string{EntityForm, EntityField, EntityTarget}, func() (map[string]json.RawMessage, error) {
				v, err := View(args, d, p.Form)
				if err != nil {
					return nil, err
				}
				keys := map[string]json.RawMessage{}
				for k, x := range map[string]any{"form": v.Form, "fields": v.Fields, "targets": v.Targets, "problems": v.Problems, "changed": v.Changed, "intake": v.Intake} {
					keys[k], _ = json.Marshal(x)
				}
				return keys, nil
			})
		},
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: SubmissionsQuery, Source: "forms"}, Title: "A form's submissions",
		Description: "A form's submissions, newest first, as records.find gives them ({records, next, plan}, changing by insert, update, move and remove): each with answers (by field id), records ([{entity, id}] it made or updated), submitter, source and at. limit is the page's size (50 when left out).",
		Params:      json.RawMessage(`{"type":"object","properties":{"form":{"type":"string","description":"The form's id"},"limit":{"type":"integer","description":"The page's size, 50 when left out"},"cursor":{"type":"string","description":"A previous result's next"}},"required":["form"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"form":"7349201","limit":20}`)},
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p struct {
				Form   string
				Limit  int
				Cursor string
			}
			_ = json.Unmarshal(f.Params(), &p)
			if p.Limit <= 0 {
				p.Limit = 50
			}
			var find live.Query
			for _, q := range live.Queries.All(reg) {
				if q.ID == "records.find" {
					find = q
				}
			}
			if find.Run == nil {
				return fmt.Errorf("records.find is not registered")
			}
			raw, _ := json.Marshal(map[string]any{"entity": EntitySubmission, "where": map[string]any{"form": p.Form},
				"sort": []any{map[string]any{"field": "at", "desc": true}}, "limit": p.Limit, "cursor": p.Cursor})
			return find.Run(params{Feed: f, params: raw})
		},
	})
}

// params is a feed with its params replaced.
type params struct {
	live.Feed
	params json.RawMessage
}

func (p params) Params() json.RawMessage { return p.params }

// View reads a form's definition with its problems, as args may read it.
// A form args may not read is an error naming none of it.
func View(args features.ServiceArgs, deps data.Deps, form string) (DefinitionView, error) {
	r, _, err := data.Get(args, deps, EntityForm, form)
	if err != nil {
		return DefinitionView{}, err
	}
	if r == nil {
		return DefinitionView{}, fmt.Errorf("there is no form %s", form)
	}
	def, err := Load(args, deps, r)
	if err != nil {
		return DefinitionView{}, err
	}
	types := typesOf(args, deps)
	v := DefinitionView{Form: r, Fields: def.Order(), Targets: def.Targets, Problems: slices.Concat(Check(def, types), CheckAudience(def, types, r), CheckSettings(r))}
	if e, ok := types(def.Entity); ok {
		v.Intake = intakeOf(e)
	}
	if pub, ok := Published(r); ok {
		v.Changed = !Same(pub, def)
	}
	if v.Fields == nil {
		v.Fields = []Field{}
	}
	if v.Targets == nil {
		v.Targets = []Target{}
	}
	// A published form whose publisher can no longer write its records
	// refuses submissions until it is published again
	var by string
	_ = json.Unmarshal(r["publishedBy"], &by)
	if !records.IsNull(r["published"]) && by != "" {
		var pubID uint64
		if _, err := fmt.Sscan(by, &pubID); err == nil && pubID != 0 {
			as := features.Principal{Kind: features.PrincipalUser, UserID: pubID, TenantID: args.Principal.TenantID}
			if msg := mayWrite(args, as, def); msg != "" {
				v.Problems = append(v.Problems, Problem{Path: "publishedBy", Code: "publisher_lost_access", Message: "submissions are refused: its publisher " + msg + "; publish it again"})
			}
		}
	}
	if v.Problems == nil {
		v.Problems = []Problem{}
	}
	return v, nil
}

// mayWrite says what p may not do to the records def writes, or "".
func mayWrite(args features.ServiceArgs, p features.Principal, def Definition) string {
	for _, e := range append([]string{def.Entity}, targetEntities(def)...) {
		res := records.Resource(p, e)
		for _, action := range []string{"record.create", "record.update"} {
			if authz.Check(args.Context(), p, action, res).Err(action, res) != nil {
				return fmt.Sprintf("cannot %s records of %s", action, e)
			}
		}
	}
	return ""
}
