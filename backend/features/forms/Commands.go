package forms

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// The forms library app's entity types (forge 45a).
const (
	AppID            = "forms"
	EntityForm       = "formsForm"
	EntityField      = "formsField"
	EntityTarget     = "formsTarget"
	EntitySubmission = "formsSubmission"
)

// The commands.
const (
	PublishID     = "form.publish"
	UnpublishID   = "form.unpublish"
	RevertID      = "form.revert"
	RotateTokenID = "form.rotateToken"
	SubmitID      = "form.submit"
)

// SubmitAction is what sending form.submit needs on the tenant: every
// signed-in principal holds it (a self action), and the form decides who may
// submit (its audience: internal forms the tenant's signed-in members;
// public forms 45b's submitter principal too).
const SubmitAction = authz.SubmitAction

// ContributeAccess declares the form resource type.
func ContributeAccess(reg *extensions.Registry) {
	authz.ResourceTypes.Register(reg, authz.ResourceType{
		Descriptor: extensions.Descriptor{ID: "form", Source: "forms", Order: 96}, Title: "Forms", Parent: "tenant",
		Actions: []authz.Action{
			{Name: "submit", Title: "Submit forms you may fill in", Class: authz.ClassSelf, Apps: true, Agents: true},
		},
	})
}

// Contribute registers form.publish, form.unpublish, form.revert,
// form.rotateToken and form.submit: runtime pieces of the forms app that blueprints cannot be,
// since they check a definition against entity types, make a secret token
// and write as the form's publisher.
func Contribute(reg *extensions.Registry, deps func() data.Deps) {
	formArgs := func(extra string) json.RawMessage {
		return json.RawMessage(`{"type":"object","properties":{` + extra + `}}`)
	}
	onForm := func(id, title, desc string, decide func(live.Decision, data.Deps) ([]live.NewEvent, []live.Problem)) {
		live.Commands.Register(reg, live.Command{
			Descriptor: extensions.Descriptor{ID: id, Source: "forms"}, Title: title, Description: desc,
			Args:     formArgs(""),
			Examples: []json.RawMessage{json.RawMessage(`{}`)},
			Events:   []string{data.EventUpdated},
			Area:     live.AreaRecords, TargetType: EntityForm, Projection: data.Projector, Action: "record.update",
			Resource: func(p features.Principal, t live.Target) string { return records.Resource(p, EntityForm) },
			Decide:   func(d live.Decision) ([]live.NewEvent, []live.Problem) { return decide(d, deps()) },
		})
	}
	onForm(PublishID, "Publish a form",
		"Checks the target form (its fields and targets against the published entity types) and freezes the definition it serves; refused with the problems when it has any. Submissions then write as you, limited to the form's targets, so you need to be able to create and update those records. Makes the form's link token the first time.",
		decidePublish)
	onForm(UnpublishID, "Unpublish a form", "Stops the target form accepting submissions; its link keeps its token for when it is published again.", decideUnpublish)
	onForm(RotateTokenID, "Replace a form's link", "Gives the target form a new link token, so the old link stops working.", decideRotate)

	live.Commands.Register(reg, live.Command{
		Descriptor: extensions.Descriptor{ID: RevertID, Source: "forms"}, Title: "Go back to the published form",
		Description: "Drops the target form's unpublished changes: its title, record type, match, pages, fields (removed ones come back under their own ids, added ones go) and extra targets become what form.publish last froze, in one commit. What takes effect without publishing (the look, button text, confirmation, audience, spam protection) stays. With definition, the form becomes that definition instead, such as the one it held before going back. The public form does not change either way.",
		Args:        formArgs(`"definition":{"type":"object","description":"A definition to put back in place of the published one: {title, entity, match, pages, fields, targets} as forms.definition gives them"}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Events:      []string{data.EventCreated, data.EventUpdated, data.EventDeleted},
		Area:        live.AreaRecords, TargetType: EntityForm, Projection: data.Projector, Action: "record.update",
		Resource: func(p features.Principal, t live.Target) string { return records.Resource(p, EntityForm) },
		Decide:   func(d live.Decision) ([]live.NewEvent, []live.Problem) { return decideRevert(d, deps()) },
	})

	live.Commands.Register(reg, live.Command{
		Descriptor: extensions.Descriptor{ID: SubmitID, Source: "forms"}, Title: "Submit a form",
		Description: "Submits answers to a published form: answers to fields hidden by their conditions are dropped, the rest checked against the form, then mapped onto the form's records (made, or updated when matched) and kept as a submission, all in one commit. The records are written as the form's publisher, limited to the form's targets. For a type only its app makes, such as a support ticket, the submission keeps what was answered and the app makes the record from it. A refusal names each failing answer as answers.<field id>.",
		Args: json.RawMessage(`{"type":"object","properties":{` +
			`"form":{"type":"string","description":"The form's id"},` +
			`"answers":{"type":"object","description":"Answers by form field id"},` +
			`"query":{"type":"object","description":"The link's query string, which hidden fields read (such as utm_campaign)"},` +
			`"source":{"type":"object","description":"Where the submission came from: {referrer, ipHash, visitor?, page?, utm?} (visitor: the Go to market tracking id; page: the page the form was embedded on; utm: the campaign its link names, {source, medium, campaign, term, content})"}},"required":["form"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"form":"7349201","answers":{"email":"dana@example.com","name":"Dana"}}`)},
		Events:   []string{data.EventCreated, data.EventUpdated},
		Area:     live.AreaRecords, TargetType: EntitySubmission, Projection: data.Projector, Action: SubmitAction,
		Resource:  func(p features.Principal, t live.Target) string { return authz.SubmitResource(p) },
		NewTarget: func() string { return strconv.FormatUint(features.NewTSID(), 10) },
		Decide:    func(d live.Decision) ([]live.NewEvent, []live.Problem) { return decideSubmit(d, deps()) },
	})
}

func problem(path, msg, fix string) []live.Problem {
	return []live.Problem{{Path: path, Message: msg, Fix: fix}}
}

// typesOf finds published entity types for the check, as args sees them.
func typesOf(args features.ServiceArgs, deps data.Deps) Types {
	return func(id string) (records.EntityType, bool) {
		e, ps := data.Entity(args, deps.Projections, id)
		return e, ps == nil
	}
}

// Load reads a form's definition from its records: the form, its fields in
// rank order and its extra targets, as args may read them.
func Load(args features.ServiceArgs, deps data.Deps, form data.Record) (Definition, error) {
	var d Definition
	str := func(r data.Record, f string) string {
		var s string
		_ = json.Unmarshal(r[f], &s)
		return s
	}
	d.ID, d.Title, d.Entity, d.Match = str(form, "_id"), str(form, "title"), str(form, "entity"), str(form, "match")
	_ = json.Unmarshal(form["pages"], &d.Pages)
	of, _ := json.Marshal(d.ID)
	fields, err := data.Find(args, deps.For(args), data.Query{Entity: EntityField, Where: map[string]json.RawMessage{"form": of}, Sort: []data.Sort{{Field: "rank"}, {Field: "_createdAt"}}})
	if err != nil {
		return d, err
	}
	for _, r := range fields.Records {
		f := Field{ID: str(r, "_id"), Page: str(r, "page"), Kind: str(r, "kind"), Label: str(r, "label"), Help: str(r, "help"), FromQuery: str(r, "fromQuery")}
		_ = json.Unmarshal(r["required"], &f.Required)
		_ = json.Unmarshal(r["validation"], &f.Validation)
		_ = json.Unmarshal(r["options"], &f.Options)
		_ = json.Unmarshal(r["condition"], &f.Condition)
		_ = json.Unmarshal(r["target"], &f.Target)
		if len(r["default"]) > 0 && !records.IsNull(r["default"]) {
			f.Default = r["default"]
		}
		d.Fields = append(d.Fields, f)
	}
	targets, err := data.Find(args, deps.For(args), data.Query{Entity: EntityTarget, Where: map[string]json.RawMessage{"form": of}, Sort: []data.Sort{{Field: "_createdAt"}}})
	if err != nil {
		return d, err
	}
	for _, r := range targets.Records {
		d.Targets = append(d.Targets, Target{ID: str(r, "targetId"), Entity: str(r, "entity"), Match: str(r, "match"), Link: str(r, "link")})
	}
	return d, nil
}

func asProblems(ps []Problem) []live.Problem {
	out := make([]live.Problem, 0, len(ps))
	for _, p := range ps {
		out = append(out, live.Problem{Path: p.Path, Code: p.Code, Message: p.Message})
	}
	return out
}

// form reads the target form, refusing a missing one.
func formOf(d live.Decision) (data.Record, []live.Problem) {
	var r data.Record
	if len(d.State) == 0 || json.Unmarshal(d.State, &r) != nil || r["_id"] == nil {
		return nil, problem("target", "there is no such form", "list forms with forms.list")
	}
	return r, nil
}

func update(d live.Decision, deps data.Deps, set map[string]any) ([]live.NewEvent, []live.Problem) {
	args, _ := json.Marshal(map[string]any{"entity": EntityForm, "set": set})
	events, _, ps := data.Write(d, deps, "record.update", d.Target.ID, args)
	return events, ps
}

func decidePublish(d live.Decision, deps data.Deps) ([]live.NewEvent, []live.Problem) {
	form, ps := formOf(d)
	if ps != nil {
		return nil, ps
	}
	def, err := Load(d.ServiceArgs, deps, form)
	if err != nil {
		return nil, problem("", "the form's fields cannot be read: "+err.Error(), "")
	}
	types := typesOf(d.ServiceArgs, deps)
	if probs := slices.Concat(Check(def, types), CheckAudience(def, types, form), CheckSettings(form)); len(probs) > 0 {
		return nil, asProblems(probs)
	}
	// The publisher must be able to write what submissions will write
	if p := d.Principal; p.Kind == features.PrincipalUser {
		if msg := mayWrite(d.ServiceArgs, p, def); msg != "" {
			return nil, problem("entity", "you "+msg+", which this form writes as you", "ask for a role that may, or change the form's targets")
		}
	}
	set := map[string]any{"published": def, "publishedAt": time.Now().UTC().Format(time.RFC3339)}
	if d.Principal.Kind == features.PrincipalUser {
		set["publishedBy"] = strconv.FormatUint(d.Principal.UserID, 10)
	}
	if t, ok := form["token"]; !ok || records.IsNull(t) || string(t) == `""` {
		set["token"] = NewToken(d.Principal.TenantID)
	}
	return update(d, deps, set)
}

func targetEntities(def Definition) []string {
	var out []string
	for _, t := range def.Targets {
		out = append(out, t.Entity)
	}
	return out
}

func decideUnpublish(d live.Decision, deps data.Deps) ([]live.NewEvent, []live.Problem) {
	if _, ps := formOf(d); ps != nil {
		return nil, ps
	}
	return update(d, deps, map[string]any{"published": nil})
}

func decideRotate(d live.Decision, deps data.Deps) ([]live.NewEvent, []live.Problem) {
	if _, ps := formOf(d); ps != nil {
		return nil, ps
	}
	return update(d, deps, map[string]any{"token": NewToken(d.Principal.TenantID)})
}

// NewToken is a form's link token in tenant (forge 45b): the tenant, then
// 128 random bits in hex, "f<tenant>_<32 hex digits>", so a public link
// finds its tenant before its form.
func NewToken(tenant uint64) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "f" + strconv.FormatUint(tenant, 10) + "_" + hex.EncodeToString(b)
}

// TenantOfToken is the tenant a link token names, or false for a token
// that is not one.
func TenantOfToken(token string) (uint64, bool) {
	t, r, ok := strings.Cut(token, "_")
	if !ok || len(t) < 2 || t[0] != 'f' || len(r) != 32 {
		return 0, false
	}
	if _, err := hex.DecodeString(r); err != nil {
		return 0, false
	}
	id, err := strconv.ParseUint(t[1:], 10, 64)
	return id, err == nil && id != 0
}

type submitArgs struct {
	Form    string
	Answers map[string]json.RawMessage
	Query   map[string]string
	Source  json.RawMessage
}

func decideSubmit(d live.Decision, deps data.Deps) ([]live.NewEvent, []live.Problem) {
	var a submitArgs
	if err := json.Unmarshal(d.Args, &a); err != nil || !live.ValidToken(a.Form) {
		return nil, problem("args.form", "a form id is needed", "")
	}
	// A form's visitor (45b) submits only its own form, and only a public one
	if d.Principal.Kind == features.PrincipalSubmitter && d.Principal.Form != a.Form {
		return nil, []live.Problem{{Path: "args.form", Code: "forbidden", Message: "this link is for another form"}}
	}
	if why := authz.HeldFor(d.Context(), d.Principal, "forms"); why != "" {
		if d.Principal.Kind == features.PrincipalSubmitter {
			why = "this form is not taking answers now"
		}
		return nil, []live.Problem{{Code: authz.HeldCode, Message: why}}
	}
	// The form, read as the service (the submitter may not read it)
	service := d
	service.ServiceArgs.Principal = features.ServicePrincipalFor(d.Principal.TenantID, "forms")
	ft := live.Target{Area: live.AreaRecords, Type: EntityForm, ID: a.Form}
	var raw json.RawMessage
	if d.Read != nil {
		v, err := d.Read(data.Projector, ft)
		if err != nil {
			return nil, problem("", "the form cannot be read: "+err.Error(), "")
		}
		raw = v
	} else if deps.Projections != nil {
		v, ok, err := deps.Projections.Get(d.Context(), d.Principal.TenantID, data.Projector, ft.Key())
		if err != nil {
			return nil, problem("", "the form cannot be read: "+err.Error(), "")
		}
		if ok {
			raw = v.Value
		}
	}
	var form data.Record
	if len(raw) == 0 || json.Unmarshal(raw, &form) != nil || form["_id"] == nil {
		return nil, problem("args.form", "there is no such form", "")
	}
	var def Definition
	if records.IsNull(form["published"]) || json.Unmarshal(form["published"], &def) != nil || def.Entity == "" {
		return nil, []live.Problem{{Path: "args.form", Code: "form_unpublished", Message: "this form is not accepting submissions"}}
	}
	// Who may submit: an internal form, the tenant's signed-in members (not
	// guests); a public one, 45b's submitter principal too
	var audience string
	_ = json.Unmarshal(form["audience"], &audience)
	if audience != "public" && d.Principal.Kind != features.PrincipalService &&
		(d.Principal.Kind != features.PrincipalUser || d.Principal.Guest) {
		return nil, []live.Problem{{Path: "args.form", Code: "forbidden", Message: "only signed-in members may fill in this form"}}
	}
	var publisher string
	_ = json.Unmarshal(form["publishedBy"], &publisher)
	pubID, err := strconv.ParseUint(publisher, 10, 64)
	if err != nil || pubID == 0 {
		return nil, []live.Problem{{Path: "args.form", Code: "form_problem", Message: "this form has no publisher; publish it again"}}
	}
	as := features.Principal{Kind: features.PrincipalUser, UserID: pubID, TenantID: d.Principal.TenantID}
	asArgs := d.ServiceArgs
	asArgs.Principal = as
	types := typesOf(asArgs, deps)
	// The definition may have gone stale (a target type changed since)
	if probs := Check(def, types); len(probs) > 0 {
		return nil, []live.Problem{{Path: "args.form", Code: "form_problem", Message: "this form needs to be published again: " + probs[0].Message}}
	}
	values, kept, probs := Prepare(def, types, a.Answers, a.Query)
	if len(probs) > 0 {
		return nil, asProblems(probs)
	}
	if ps := checkFiles(d, deps, def, a.Form, kept); ps != nil {
		return nil, ps
	}
	// Writes as the publisher, confined by construction to the targets
	b := data.NewBatch(d, deps).As(as)
	refused := func(ps []live.Problem) []live.Problem {
		for i := range ps {
			if ps[i].Code == "forbidden" || ps[i].Code == "row_rule" {
				ps[i] = live.Problem{Path: "args.form", Code: "form_problem", Message: "this form's publisher can no longer write its records; publish it again"}
			}
		}
		return ps
	}
	type made struct {
		Entity string `json:"entity"`
		ID     string `json:"id"`
	}
	var out []made
	primary, _ := types(def.Entity)
	var pid string
	var taken *Taken
	var files []records.FileRef
	if intakeOf(primary) != nil {
		var ps []live.Problem
		if taken, files, ps = take(d, deps, as, def, primary, values[Primary], kept); ps != nil {
			return nil, ps
		}
		pid = taken.ID
	} else {
		var ps []live.Problem
		if pid, ps = b.Upsert(primary, def.Match, orEmpty(values[Primary])); ps != nil {
			return nil, refused(ps)
		}
	}
	out = append(out, made{def.Entity, pid})
	for _, t := range def.Targets {
		v := values[t.ID]
		if len(v) == 0 && t.Link == "" {
			continue
		}
		v = orEmpty(v)
		if t.Link != "" {
			v[t.Link], _ = json.Marshal(pid)
		}
		e, _ := types(t.Entity)
		id, ps := b.Upsert(e, t.Match, v)
		if ps != nil {
			return nil, refused(ps)
		}
		out = append(out, made{t.Entity, id})
	}
	// The submission itself, kept by the forms service
	sub := map[string]any{"form": a.Form, "answers": kept, "records": out}
	if d.Principal.Kind == features.PrincipalUser {
		sub["submitter"] = strconv.FormatUint(d.Principal.UserID, 10)
	}
	if len(a.Source) > 0 {
		sub["source"] = a.Source
	}
	if taken != nil {
		sub["taken"] = taken
		if len(files) > 0 {
			sub["files"] = files
		}
	}
	args, _ := json.Marshal(map[string]any{"entity": EntitySubmission, "values": sub})
	if _, ps := b.As(service.Principal).Write("record.create", d.Target.ID, args); ps != nil {
		return nil, ps
	}
	return b.Events, nil
}

func orEmpty(m map[string]json.RawMessage) map[string]json.RawMessage {
	if m == nil {
		return map[string]json.RawMessage{}
	}
	return m
}

// FormFiles are the tenant's files as a public form keeps them (forge
// 45b-2, records/files.Store): a visitor's upload is kept for one form.
type FormFiles interface {
	PutForForm(ctx context.Context, tenant, publisher uint64, form, name, contentType string, r io.Reader, max int64) (records.FileRef, error)
	FormOf(ctx context.Context, tenant uint64, id string) (form string, ok bool, err error)
}

// checkFiles refuses a file answer that was not uploaded for this form: a
// form's files are kept as its publisher's, so a file id alone must not
// let anyone set another upload of the publisher's on a record.
func checkFiles(d live.Decision, deps data.Deps, def Definition, form string, kept map[string]json.RawMessage) []live.Problem {
	for _, f := range def.Fields {
		a, ok := kept[f.ID]
		if !ok || f.Kind != KindFile {
			continue
		}
		var ref records.FileRef
		_ = json.Unmarshal(a, &ref)
		ff, _ := deps.Files.(FormFiles)
		if ff == nil {
			return []live.Problem{{Path: "answers." + f.ID, Code: "file_not_found", Message: labelOf(f) + ": files cannot be kept here"}}
		}
		got, ok, err := ff.FormOf(d.Context(), d.Principal.TenantID, ref.ID)
		if err != nil {
			return problem("", "the file cannot be read: "+err.Error(), "")
		}
		if !ok || got != form {
			return []live.Problem{{Path: "answers." + f.ID, Code: "file_not_found", Message: labelOf(f) + ": attach the file again"}}
		}
	}
	return nil
}
