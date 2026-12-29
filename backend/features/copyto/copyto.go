// Package copyto copies one thing from a tenant of a person's into another of
// theirs (forge 79c-3): a page, a task, an idea, an event or a file, by the
// person's own press and never by a tool, an agent or a job.
//
// What arrives is a copy, not a link: it is read as the person where it is,
// cleaned of everything that names what lies around it, and written as the
// person where it goes, through the commands of the app that keeps it there.
// Neither side holds, logs or shows where the other is.
package copyto

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/samber/oops"
	"gorm.io/gorm"
)

const source = "copyto"

// The calls a person's browser makes.
const (
	LookCall = "copyTo.look"
	CopyCall = "copyTo.copy"
	RuleCall = "copyTo.rule"
)

var log = logging.In("identity").Tags("copyto")

// Deps are what copying needs from the server.
type Deps struct {
	DB   *gorm.DB  // the application database: tenants and who is in them
	Docs docs.Deps // the Volumes, the pages, the records and their files
	// Base is this server's own address, so that an address of a page of it is
	// known for one; empty when nobody set it.
	Base func(ctx context.Context) string
}

// Place is where a copy may go in a tenant.
type Place struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Closed tells that nothing there is read by an AI model
	Closed bool `json:"closed,omitempty"`
}

// Target is a tenant a copy may go to.
type Target struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Personal bool   `json:"personal,omitempty"`
	// Problem is why nothing can be copied there now, in words for the person
	Problem string  `json:"problem,omitempty"`
	Places  []Place `json:"places"` // empty when there is nothing to choose
}

// Look is what a person sees before anything goes.
type Look struct {
	Kind   string   `json:"kind"`
	Title  string   `json:"title"`
	Goes   []string `json:"goes"`
	Stays  []string `json:"stays"`
	Closed bool     `json:"closed,omitempty"` // the original is closed to AI
	Where  string   `json:"where,omitempty"`  // what a place is called: Volume, Project…

	Tenants []Target `json:"tenants"`
}

// Copied is a copy that was made.
type Copied struct {
	Tenant string `json:"tenant"`
	Link   string `json:"link"` // the workbench link that opens it there
	// Left names what could not be copied after all, such as a file that is gone
	Left []string `json:"left,omitempty"`
}

// side is the person in one of their tenants.
type side struct {
	features.ServiceArgs
	Deps
}

func (s side) records() data.Deps { return s.Docs.Records }

// thing is what was read, cleaned, and ready to be written elsewhere.
type thing struct {
	title       string
	goes, stays []string
	closed      bool
	is          any // the kind's own
}

// kind is one kind of thing that can be copied.
type kind struct {
	app   string // the app that keeps it, installed there too; "" for a file
	name  string // the app's name
	where string // what a place is called; "" when there is none to choose
	none  string // said when there is no place to put one
	read  func(s side, id string) (*thing, error)
	// places are where the person may put one
	places func(s side) ([]Place, error)
	write  func(from, to side, place string, th *thing) (link string, left []string, err error)
}

var kinds = map[string]kind{
	"page":  {app: "docs", name: "Docs", where: "Library", none: "There is no Library there that you may add a page to. Make one first.", read: readPage, places: volumes, write: writePage},
	"task":  {app: "tasks", name: "Tasks", where: "Project", none: "There is no project there that you may add a task to. Make one first.", read: readTask, places: projects, write: writeTask},
	"idea":  {app: "ideas", name: "Ideas", read: readIdea, places: ideas, write: writeIdea},
	"event": {app: "calendar", name: "Calendar", where: "Calendar", none: "There is no calendar there that you may add an event to. Make one first.", read: readEvent, places: calendars, write: writeEvent},
	"file":  {where: "Folder", none: "There is no Library there that you may add a file to. Make one first.", read: readFile, places: folders, write: writeFile},
}

func refuse(code, words string) error { return log.Code(code).Public(words).Errorf("%s", words) }

func num(n uint64) string { return strconv.FormatUint(n, 10) }

// from is the person where the thing is, which must be a tenant of theirs
// that lets copies out, and the tenants they are in beside it.
func (d Deps) from(args features.ServiceArgs) (side, []identity.DayTenant, error) {
	here := args.Principal.TenantID
	all, err := identity.DayTenants(args.Context(), d.DB, args.Principal.UserID)
	if err != nil {
		return side{}, nil, err
	}
	i := slices.IndexFunc(all, func(t identity.DayTenant) bool { return t.ID == here })
	if i < 0 {
		return side{}, nil, refuse("not_yours", "Only somebody who belongs to this tenant copies from it")
	}
	if !all[i].Personal() && all[i].KeepsIn {
		return side{}, nil, refuse("copying_forbidden", "Copying out of "+all[i].Name+" is turned off. Its Owner decides that")
	}
	return side{ServiceArgs: args, Deps: d}, slices.Delete(all, i, i+1), nil
}

// there is the person in another tenant of theirs, under a trace of its own:
// what is logged there says nothing of where the request came from.
func (d Deps) there(args features.ServiceArgs, tenant uint64) side {
	user := args.Principal.UserID
	who := logging.Trace(logging.NewTraceID()).User(num(user)).Tenant(num(tenant))
	return side{Deps: d, ServiceArgs: features.ServiceArgs{
		Ctx:       logging.WithContext(context.WithoutCancel(args.Context()), who),
		Principal: features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: tenant},
	}}
}

// placesIn are where a thing of kind k may go in t, or why nowhere.
func (k kind) placesIn(s side, t identity.DayTenant) (places []Place, problem string, err error) {
	if t.Asks {
		return nil, "It asks for two-factor sign-in. Set that up in Account › Security first.", nil
	}
	if k.app != "" {
		if _, ok := installs.Running(s.Context(), s.records().Projections, t.ID, k.app); !ok {
			return nil, k.name + " is not installed there.", nil
		}
	}
	if places, err = k.places(s); err != nil {
		return nil, "", err
	}
	if k.where != "" && len(places) == 0 {
		return nil, k.none, nil
	}
	return places, "", nil
}

// Look says what would go of a thing, what would stay, and where it may go.
func (d Deps) Look(args features.ServiceArgs, name, id string) (*Look, error) {
	k, ok := kinds[name]
	if !ok {
		return nil, refuse("bad_kind", "That is nothing that can be copied")
	}
	s, others, err := d.from(args)
	if err != nil {
		return nil, err
	}
	th, err := k.read(s, id)
	if err != nil {
		return nil, err
	}
	out := &Look{Kind: name, Title: th.title, Goes: append([]string{}, th.goes...), Stays: append([]string{}, th.stays...), Closed: th.closed, Where: k.where, Tenants: []Target{}}
	for _, t := range others {
		places, problem, err := k.placesIn(d.there(args, t.ID), t)
		if refusal(err) {
			// Such as an app held back from them there
			places, problem, err = nil, "You may not add one there.", nil
		}
		if err != nil {
			return nil, err
		}
		if places == nil || k.where == "" {
			places = []Place{}
		}
		out.Tenants = append(out.Tenants, Target{ID: num(t.ID), Name: t.Name, Personal: t.Personal(), Problem: problem, Places: places})
	}
	return out, nil
}

// Copy makes the copy. Everything is read and checked again: what was seen
// may have changed since.
func (d Deps) Copy(args features.ServiceArgs, name, id string, to uint64, place string) (*Copied, error) {
	k, ok := kinds[name]
	if !ok {
		return nil, refuse("bad_kind", "That is nothing that can be copied")
	}
	s, others, err := d.from(args)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(others, func(t identity.DayTenant) bool { return t.ID == to })
	if i < 0 {
		return nil, refuse("not_yours", "Copy into another tenant you belong to")
	}
	th, err := k.read(s, id)
	if err != nil {
		return nil, err
	}
	t := d.there(args, to)
	places, problem, err := k.placesIn(t, others[i])
	if err != nil {
		return nil, err
	}
	if problem != "" {
		return nil, refuse("no_place", problem)
	}
	if k.where != "" && !slices.ContainsFunc(places, func(p Place) bool { return p.ID == place }) {
		return nil, refuse("no_place", "You may not add one there. Choose another place")
	}
	link, left, err := k.write(s, t, place, th)
	if err != nil {
		return nil, err
	}
	return &Copied{Tenant: num(to), Link: link, Left: left}, nil
}

// Rule tells whether a business forbids copying out of it, and who may
// change that; forbid, when given, is what its Owner sets.
func (d Deps) Rule(args features.ServiceArgs, tenant uint64, forbid *bool) (forbids, owner bool, err error) {
	ctx, p := args.Context(), args.Principal
	p.TenantID = tenant
	owner = authz.IsOwner(ctx, p)
	resource := "tenant:" + num(tenant)
	if !owner && !authz.Check(ctx, args.Principal, "tenant.update", resource).Allowed {
		return false, false, refuse("not_yours", "Only its Owner and its administrators see that")
	}
	var t identity.Tenant
	if err := d.DB.WithContext(ctx).First(&t, tenant).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, false, refuse("tenant_not_found", "There is no such tenant")
		}
		return false, false, err
	}
	if t.Personal() {
		return false, false, refuse("personal_tenant", "What is in a personal tenant belongs to its people, who copy it as they like")
	}
	if forbid != nil && *forbid != t.KeepsIn {
		if !owner {
			return false, false, refuse("not_owner", "Only the tenant's Owner decides that")
		}
		if err := d.DB.WithContext(ctx).Model(&identity.Tenant{}).Where("id = ?", tenant).Update("keeps_in", *forbid).Error; err != nil {
			return false, false, err
		}
		t.KeepsIn = *forbid
		log.With("tenantId", tenant, "forbidden", *forbid).Info(ctx, "whether things may be copied out of the tenant changed")
	}
	return t.KeepsIn, owner, nil
}

// mayCreate tells whether the person may make such a record: the action and
// the row rules, as the record commands decide it.
func (s side) mayCreate(entity string, r map[string]any) bool {
	p := s.Principal
	if !authz.Check(s.Context(), p, "record.create", records.Resource(p, entity)).Allowed {
		return false
	}
	e, problems := data.Entity(s.ServiceArgs, s.records().Projections, entity)
	if problems != nil {
		return false
	}
	raw := map[string]json.RawMessage{}
	for k, v := range r {
		raw[k], _ = json.Marshal(v)
	}
	raw["_createdBy"] = json.RawMessage(num(p.UserID))
	rule, _ := e.RuleFor(s.Context(), p, "create")
	return records.Allows(rule, raw, p)
}

// refusal tells whether err is the person's to read rather than a fault.
func refusal(err error) bool {
	o, ok := oops.AsOops(err)
	return ok && o.Code() != nil && o.Code() != ""
}

const thingSchema = `"kind": {"type": "string", "enum": ["page", "task", "idea", "event", "file"], "description": "What sort of thing it is"},
	"id": {"type": "string", "description": "Its id; a file's is its path from the knowledge base root, with its extension"}`

// Contribute registers the calls. None is a tool, and none answers anybody but
// a person signed in: no agent, no app and no job copies between tenants.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	call := func(name, title, description, schema string, run func(c live.CallRun, d Deps) (any, error)) {
		input := json.RawMessage(schema)
		live.Calls.Register(reg, live.Call{Descriptor: extensions.Descriptor{ID: name, Source: source}, Title: title, Description: description,
			Run: func(c live.CallRun) *features.ServiceResponse {
				p := c.Principal
				if p.Kind != features.PrincipalUser || p.UserID == 0 || p.Guest {
					return c.Fail(http.StatusForbidden, log.Code("people_only").Errorf("only a person signed in may do this"))
				}
				if err := tools.CheckArgs(input, c.Args); err != nil {
					return c.Fail(http.StatusBadRequest, log.Code("invalid_args").Wrap(err))
				}
				d := deps()
				if d.DB == nil || d.Docs.Records.Projections == nil {
					return c.Fail(http.StatusServiceUnavailable, log.Errorf("this server is not ready"))
				}
				out, err := run(c, d)
				if refusal(err) {
					return c.Fail(http.StatusBadRequest, err)
				}
				if err != nil {
					return c.Fail(http.StatusInternalServerError, err)
				}
				c.Emit("result", out)
				return nil
			}})
	}
	call(LookCall, "What copying a thing takes along", "Ends with one result event {kind, title, goes, stays, closed, where, tenants: [{id, name, personal, problem, places: [{id, name, closed}]}]}: what of the thing would go into a copy, what stays, and the caller's other tenants with the places a copy may go. Nothing is copied.",
		`{"type": "object", "required": ["kind", "id"], "additionalProperties": false, "properties": {`+thingSchema+`}}`,
		func(c live.CallRun, d Deps) (any, error) {
			var a struct{ Kind, ID string }
			_ = json.Unmarshal(c.Args, &a)
			return d.Look(c.ServiceArgs, a.Kind, a.ID)
		})
	call(CopyCall, "Copy a thing to another tenant", "Copies one thing of the tenant the caller is in to a place ({place}, as copyTo.look gave it) in another tenant of theirs ({to}). Ends with one result event {tenant, link, left}: the link that opens the copy there, and what could not be copied.",
		`{"type": "object", "required": ["kind", "id", "to"], "additionalProperties": false, "properties": {`+thingSchema+`,
			"to": {"type": "string", "description": "The tenant's id"}, "place": {"type": "string", "description": "The place's id there; none for an idea"}}}`,
		func(c live.CallRun, d Deps) (any, error) {
			var a struct {
				Kind, ID, Place string
				To              uint64 `json:"to,string"`
			}
			if err := json.Unmarshal(c.Args, &a); err != nil {
				return nil, log.Code("invalid_args").Errorf("that is no tenant's id")
			}
			return d.Copy(c.ServiceArgs, a.Kind, a.ID, a.To, a.Place)
		})
	call(RuleCall, "Whether things may be copied out of a tenant", "Ends with one result event {forbidden, owner}: whether a business's people may copy things out of it, and whether the caller is its Owner, who alone changes that with {forbid}.",
		`{"type": "object", "required": ["tenant"], "additionalProperties": false, "properties": {
			"tenant": {"type": "string", "description": "The business's id"}, "forbid": {"type": "boolean", "description": "What to set; none only reads"}}}`,
		func(c live.CallRun, d Deps) (any, error) {
			var a struct {
				Tenant uint64 `json:"tenant,string"`
				Forbid *bool  `json:"forbid"`
			}
			if err := json.Unmarshal(c.Args, &a); err != nil {
				return nil, log.Code("invalid_args").Errorf("that is no tenant's id")
			}
			forbids, owner, err := d.Rule(c.ServiceArgs, a.Tenant, a.Forbid)
			return map[string]any{"forbidden": forbids, "owner": owner}, err
		})
}
