package forms

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// FillQuery is what the Form view draws (forge 45c).
const FillQuery = "forms.fill"

// FillView is a form ready to fill in: its pages, and each field with the
// records field its input is drawn as. Problem is why it cannot be filled
// in (an unpublished form, a guest at an internal form), shown in place.
type FillView struct {
	// Mode is form (form.submit) or entity (record.create), or empty with
	// Problem.
	Mode        string      `json:"mode"`
	Form        string      `json:"form,omitempty"`
	Entity      string      `json:"entity,omitempty"`
	Title       string      `json:"title"`
	Description string      `json:"description,omitempty"`
	Pages       []Page      `json:"pages"`
	Fields      []FillField `json:"fields"`
	// SubmitText is the text of the button that sends it; Send when empty.
	SubmitText   string `json:"submitText,omitempty"`
	Confirmation string `json:"confirmation,omitempty"`
	// Next is where the public page goes after the confirmation; inside
	// the app it is a link.
	Next *Redirect `json:"next,omitempty"`
	// Draft is set for the editors' preview, which sends nothing.
	Draft   bool   `json:"draft,omitempty"`
	Problem string `json:"problem,omitempty"`
}

// FillField is one field of a FillView.
type FillField struct {
	ID        string          `json:"id"`
	Page      string          `json:"page,omitempty"`
	Kind      string          `json:"kind"`
	Label     string          `json:"label,omitempty"`
	Help      string          `json:"help,omitempty"`
	Required  bool            `json:"required,omitempty"`
	Condition *Condition      `json:"condition,omitempty"`
	Default   json.RawMessage `json:"default,omitempty"`
	// Editor is the records field its input is drawn as
	// (record.fieldEditor): the form field's kind, label and options over
	// the target field's relation, scale and currency. None for layout
	// items.
	Editor *records.Field `json:"editor,omitempty"`
}

type FillParams struct {
	Form   string   `json:"form"`
	Draft  bool     `json:"draft"`
	Entity string   `json:"entity"`
	Fields []string `json:"fields"`
}

// ContributeFill registers forms.fill, and forms.open, the forms there are to
// fill in.
func ContributeFill(reg *extensions.Registry, deps func() data.Deps) {
	contributeOpen(reg, deps)
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: FillQuery, Source: "forms"}, Title: "A form to fill in",
		Description: "A form as the Form view draws it, kept current: {mode (form, or entity for a new record of a type), form, entity, title, description, pages [{id, title}], fields [{id, page, kind, label, help, required, condition, default, editor (the records field its input is drawn as)}], submitText (the text of the button that sends it; Send when left out), confirmation, next ({url, site, seconds}: where the public page goes after the confirmation), draft, problem (why it cannot be filled in, such as an unpublished form)}. With form: the published form, which any signed-in member may fill in (form.submit), or with draft its current fields (for its editors' preview). With entity and no form: a new record of that type (record.create), its fields or the ones fields names, in that order.",
		Params:      json.RawMessage(`{"type":"object","properties":{"form":{"type":"string","description":"The form's id"},"draft":{"type":"boolean","description":"The form's current fields rather than its published ones (needs record.read on forms)"},"entity":{"type":"string","description":"An entity type, without form: a form for a new record of it"},"fields":{"type":"array","items":{"type":"string"},"description":"With entity: only these fields, in this order"}}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"form":"7349201"}`), json.RawMessage(`{"entity":"crmContact","fields":["name","email"]}`)},
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p FillParams
			_ = json.Unmarshal(f.Params(), &p)
			args := f.Args()
			d := deps()
			var watch []string
			if p.Form != "" {
				watch = []string{EntityForm}
				if p.Draft {
					watch = []string{EntityForm, EntityField}
				}
			}
			return data.RerunKeys(f, d, watch, func() (map[string]json.RawMessage, error) {
				v := Fill(args, d, p)
				raw, _ := json.Marshal(v)
				var keys map[string]json.RawMessage
				_ = json.Unmarshal(raw, &keys)
				return keys, nil
			})
		},
	})
}

// Fill works out a FillView: a refusal is its Problem, never an error, so
// the view shows it in place.
func Fill(args features.ServiceArgs, deps data.Deps, p FillParams) FillView {
	switch {
	case p.Form != "":
		return fillForm(args, deps, p)
	case p.Entity != "":
		return fillEntity(args, deps, p)
	}
	return FillView{Pages: []Page{}, Fields: []FillField{}, Problem: "No form chosen"}
}

func refused(msg string) FillView {
	return FillView{Pages: []Page{}, Fields: []FillField{}, Problem: msg}
}

func fillForm(args features.ServiceArgs, deps data.Deps, p FillParams) FillView {
	if !live.ValidToken(p.Form) {
		return refused("There is no such form")
	}
	pr := args.Principal
	var def Definition
	var form data.Record
	if p.Draft {
		// its editors' preview: as they may read it
		res := records.Resource(pr, EntityForm)
		if authz.Check(args.Context(), pr, "record.read", res).Err("record.read", res) != nil {
			return refused("You may not read this form")
		}
		r, _, err := data.Get(args, deps, EntityForm, p.Form)
		if err != nil || r == nil {
			return refused("There is no such form")
		}
		form = r
		dd, err := Load(args, deps, r)
		if err != nil {
			return refused("This form cannot be read")
		}
		def = dd
		def.Fields = def.Order()
	} else {
		// filling in: read as the forms service, as form.submit does, so a
		// member needs no grant on the forms app's records
		service := args
		service.Principal = features.ServicePrincipalFor(pr.TenantID, "forms")
		r, _, err := data.Get(service, deps, EntityForm, p.Form)
		if err != nil || r == nil {
			return refused("There is no such form")
		}
		form = r
		var audience string
		_ = json.Unmarshal(r["audience"], &audience)
		if audience != "public" && pr.Kind != features.PrincipalService && (pr.Kind != features.PrincipalUser || pr.Guest) {
			return refused("Only signed-in members may fill in this form")
		}
		if records.IsNull(r["published"]) || json.Unmarshal(r["published"], &def) != nil || def.Entity == "" {
			return refused("This form is not accepting answers yet")
		}
	}
	v := FillView{Mode: "form", Form: p.Form, Entity: def.Entity, Title: def.Title, Pages: def.Pages, Fields: []FillField{}}
	_ = json.Unmarshal(form["description"], &v.Description)
	conf := ConfirmationOf(form["confirmation"])
	v.SubmitText = SubmitTextOf(form["submitText"])
	v.Confirmation, v.Next, v.Draft = conf.Message, conf.Next(), p.Draft
	if v.Pages == nil {
		v.Pages = []Page{}
	}
	// the target fields, read as the service: the types are the
	// publisher's to write, and a member may not read them
	types := typesOf(features.ServiceArgs{Ctx: args.Ctx, Principal: features.ServicePrincipalFor(pr.TenantID, "forms")}, deps)
	entityOf := map[string]string{Primary: def.Entity}
	for _, t := range def.Targets {
		entityOf[t.ID] = t.Entity
	}
	for _, f := range def.Fields {
		// a hidden field takes its value from a link or its default
		if f.Kind == KindHidden || f.Kind == KindPageBreak {
			continue
		}
		ff := FillField{ID: f.ID, Page: f.Page, Kind: f.Kind, Label: f.Label, Help: f.Help, Required: f.Required, Condition: f.Condition, Default: f.Default}
		if Holds(f.Kind) {
			ed := records.Field{ID: f.ID, Name: labelOf(f), Type: f.Kind, Required: f.Required, Description: f.Help}
			if f.Target != nil {
				if e, ok := types(entityOf[f.Target.Record]); ok {
					if tf, ok := fieldOf(e, f.Target.Field); ok {
						ed.Relation, ed.Scale, ed.Currency, ed.Options, ed.Items, ed.Fields = tf.Relation, tf.Scale, tf.Currency, tf.Options, tf.Items, tf.Fields
					}
				}
			}
			if len(f.Options) > 0 {
				ed.Options = make([]records.Option, 0, len(f.Options))
				for _, o := range f.Options {
					name := o.Name
					if name == "" {
						name = o.ID
					}
					ed.Options = append(ed.Options, records.Option{ID: o.ID, Name: name})
				}
			}
			ff.Editor = &ed
		}
		v.Fields = append(v.Fields, ff)
	}
	return v
}

func fieldOf(e records.EntityType, id string) (records.Field, bool) {
	for _, f := range e.Fields {
		if f.ID == id {
			return f, true
		}
	}
	return records.Field{}, false
}

// fillable says whether a person types a field's value: not a removed
// field, a computed one or one only the system sets.
func fillable(f records.Field) bool {
	if f.Hidden || records.IsComputed(f) {
		return false
	}
	switch f.Type {
	case "rank", "principal", "connection":
		return false
	}
	return true
}

func fillEntity(args features.ServiceArgs, deps data.Deps, p FillParams) FillView {
	e, ps := data.Entity(args, deps.Projections, p.Entity)
	if ps != nil {
		return refused("There is no such record type")
	}
	res := records.Resource(args.Principal, p.Entity)
	if authz.Check(args.Context(), args.Principal, "record.create", res).Err("record.create", res) != nil {
		return refused("You may not add " + strings.ToLower(e.Name) + " records")
	}
	v := FillView{Mode: "entity", Entity: e.ID, Title: "New " + strings.ToLower(e.Name), Description: e.Description, Pages: []Page{}, Fields: []FillField{}}
	add := func(f records.Field) {
		ed := f
		v.Fields = append(v.Fields, FillField{ID: f.ID, Kind: f.Type, Label: f.Name, Help: f.Description, Required: f.Required, Default: f.Default, Editor: &ed})
	}
	if len(p.Fields) > 0 {
		for _, id := range p.Fields {
			if f, ok := fieldOf(e, id); ok && fillable(f) && !slices.ContainsFunc(v.Fields, func(x FillField) bool { return x.ID == id }) {
				add(f)
			}
		}
		return v
	}
	for _, f := range e.Fields {
		if fillable(f) {
			add(f)
		}
	}
	return v
}
