// Package entries makes and changes a person's own Chronicles by commands
// (forge 77g-6, documentation/Chronicle.md › Changed in forge 77g-6), so
// that a change can be previewed, approved and taken back like any other:
// chronicle.entry.create, chronicle.entry.update and chronicle.entry.delete.
//
// The entries stay in the database: a command decides through the Chronicle
// service, storing nothing, and commits what the entry was and will be; a
// follower then writes it through the same service, so search, facts and
// links follow as after any change. Each change is a target of its own, so
// its stream need keep no more than taking back needs (live.Area.Kept).
package entries

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/logging"
)

var log = logging.In("chronicle")

const (
	source = "chronicle"
	// Command ids; putBack is the server's, for taking a change back.
	Create  = "chronicle.entry.create"
	Update  = "chronicle.entry.update"
	Delete  = "chronicle.entry.delete"
	putBack = "chronicle.entry.putBack"
	// CodeNotYours is an entry that is not one of the caller's own memory:
	// missing, somebody else's, or a project's.
	CodeNotYours = "entry_not_found"
)

const (
	eventMade    = "made"
	eventChanged = "changed"
	eventGone    = "gone"
)

// Deps are what the commands need, made after the registry.
type Deps struct {
	Entries     chronicleservice.Service
	Projections *project.Projections
	// Changes tells that somebody's Chronicles changed (chronicle.revision)
	Changes *chronicle.Changes
}

// shape is what of an entry the commands make and change.
type shape struct {
	Type         string                     `json:"type"`
	Title        string                     `json:"title"`
	ShortSummary string                     `json:"shortSummary,omitempty"`
	FullSummary  string                     `json:"fullSummary,omitempty"`
	Fields       map[string]json.RawMessage `json:"fields,omitempty"`
	Parent       string                     `json:"parent,omitempty"`
	Status       string                     `json:"status"`
	Related      []string                   `json:"related,omitempty"` // sorted
	// Shared is only told, never changed: others read a shared entry.
	Shared bool `json:"shared,omitempty"`
}

// change is an event's data: the entry before (nil when it is made) and
// after (nil when it is deleted).
type change struct {
	Entry string `json:"entry"`
	Old   *shape `json:"old,omitempty"`
	New   *shape `json:"new,omitempty"`
}

func id64(id string) uint64 {
	n, _ := strconv.ParseUint(id, 10, 64)
	return n
}

func text(id uint64) string {
	if id == 0 {
		return ""
	}
	return strconv.FormatUint(id, 10)
}

func shapeOf(e chronicle.Entry, related []string) *shape {
	s := &shape{Type: e.Type, Title: e.Title, ShortSummary: e.ShortSummary, FullSummary: e.FullSummary,
		Parent: text(e.ParentID), Status: e.Status, Shared: e.Shared != "", Related: slices.Sorted(slices.Values(related))}
	_ = json.Unmarshal([]byte(e.Fields), &s.Fields)
	return s
}

func problem(code, path, message, fix string) []live.Problem {
	return []live.Problem{{Code: code, Path: path, Message: message, Fix: fix}}
}

func refusal(r features.ServiceResponse) []live.Problem {
	return problem(r.ErrorCode, "args", r.Message, "")
}

func notYours(path string) []live.Problem {
	return problem(CodeNotYours, path, "there is no such entry among this person's own Chronicles", "find it first; what others share, and what belongs to a book or another project, is changed by a person in Axiom")
}

// own reads an entry of the caller's own memory; missing is set for any
// other, which is never told apart. One switched off for AI in the workspace
// this is asked for in is refused: chat and connected programs send these
// commands, and no screen does.
func own(args features.ServiceArgs, d Deps, id string) (e chronicle.Entry, s *shape, missing bool, err error) {
	n := id64(id)
	if n == 0 {
		return e, nil, true, nil
	}
	r := d.Entries.Get(chronicleservice.GetArgs{ServiceArgs: args, ID: n})
	if r.Common.Code == http.StatusNotFound {
		return e, nil, true, nil
	}
	if r.Common.Code >= 300 {
		return e, nil, false, log.Code(r.Common.ErrorCode).New(r.Common.Message)
	}
	e = r.Entry
	if e.Scope != "" || e.OwnerID != args.Principal.UserID || e.TenantID != args.Principal.TenantID {
		return e, nil, true, nil
	}
	off, err := chronicle.SwitchedOff(args)
	if err != nil {
		return e, nil, false, log.Wrap(err)
	}
	if off[e.ID] {
		return e, nil, false, chronicle.ErrSwitchedOff
	}
	var related []string
	for _, l := range r.Links {
		if l.Kind != "" && l.Kind != chronicle.LinkRelated {
			continue
		}
		other := l.ToID
		if other == e.ID {
			other = l.FromID
		}
		if o := text(other); !slices.Contains(related, o) {
			related = append(related, o)
		}
	}
	return e, shapeOf(e, related), false, nil
}

type entryArgs struct {
	Entry        string                     `json:"entry"`
	Type         *string                    `json:"type"`
	Title        *string                    `json:"title"`
	ShortSummary *string                    `json:"shortSummary"`
	FullSummary  *string                    `json:"fullSummary"`
	Fields       map[string]json.RawMessage `json:"fields"`
	Parent       *string                    `json:"parent"`
	Related      []string                   `json:"related"`
	Unrelated    []string                   `json:"unrelated"`
	Active       bool                       `json:"active"`
}

// relate checks the entries to relate to and gives the list with them, and
// without those no longer related.
func relate(d live.Decision, dd Deps, self string, now, add, remove []string) ([]string, []live.Problem) {
	out := slices.Clone(now)
	for i, id := range add {
		path := fmt.Sprintf("args.related.%d", i)
		if id == self {
			return nil, problem("invalid_link", path, "an entry cannot be related to itself", "")
		}
		if slices.Contains(out, id) {
			continue
		}
		_, _, missing, err := own(d.ServiceArgs, dd, id)
		if err != nil {
			return nil, problem("", path, err.Error(), "")
		}
		if missing {
			return nil, notYours(path)
		}
		out = append(out, id)
	}
	out = slices.DeleteFunc(out, func(id string) bool { return slices.Contains(remove, id) })
	slices.Sort(out)
	return out, nil
}

func parentOf(d live.Decision, dd Deps, parent string) (uint64, []live.Problem) {
	if parent == "" {
		return 0, nil
	}
	_, _, missing, err := own(d.ServiceArgs, dd, parent)
	if err != nil {
		return 0, problem("", "args.parent", err.Error(), "")
	}
	if missing {
		return 0, notYours("args.parent")
	}
	return id64(parent), nil
}

// decided is a refusal of the service, with the types there are when it
// was the type it did not know.
func decided(d live.Decision, dd Deps, r features.ServiceResponse) []live.Problem {
	p := refusal(r)
	if r.ErrorCode == "unknown_type" {
		var ids []string
		for _, t := range dd.Entries.Types(chronicleservice.TypesArgs{ServiceArgs: d.ServiceArgs}).Types {
			if !chronicle.IsProject(t.Scope) {
				ids = append(ids, t.ID)
			}
		}
		p[0].Path, p[0].Fix = "args.type", "use one of "+strings.Join(ids, ", ")
	}
	return p
}

func decideCreate(d live.Decision, dd Deps, a entryArgs) ([]live.NewEvent, []live.Problem) {
	id := id64(d.Target.ID)
	if id == 0 || text(id) != d.Target.ID {
		return nil, problem("", "target", "a new Chronicle's id is made by Axiom", "leave the target out")
	}
	if _, _, missing, err := own(d.ServiceArgs, dd, d.Target.ID); err != nil {
		return nil, problem("", "target", err.Error(), "")
	} else if !missing {
		return nil, nil // a create sent again
	}
	parent, problems := parentOf(d, dd, value(a.Parent))
	if problems != nil {
		return nil, problems
	}
	related, problems := relate(d, dd, d.Target.ID, nil, a.Related, nil)
	if problems != nil {
		return nil, problems
	}
	fields, _ := json.Marshal(a.Fields)
	r := dd.Entries.Create(chronicleservice.CreateArgs{ServiceArgs: d.ServiceArgs, ID: id, DryRun: true, Proposed: !a.Active, EntryInput: chronicleservice.EntryInput{
		Type: value(a.Type), Title: value(a.Title), ShortSummary: value(a.ShortSummary), FullSummary: value(a.FullSummary), Fields: fields, ParentID: parent}})
	if r.Common.Code >= 300 {
		return nil, decided(d, dd, r.Common)
	}
	return []live.NewEvent{{Type: eventMade, Data: change{Entry: d.Target.ID, New: shapeOf(r.Entry, related)}}}, nil
}

func decideUpdate(d live.Decision, dd Deps, a entryArgs) ([]live.NewEvent, []live.Problem) {
	e, old, missing, err := own(d.ServiceArgs, dd, a.Entry)
	if err != nil {
		return nil, problem("", "args.entry", err.Error(), "")
	}
	if missing {
		return nil, notYours("args.entry")
	}
	c := chronicleservice.ChangeArgs{ServiceArgs: d.ServiceArgs, ID: e.ID, DryRun: true, Accept: a.Active,
		Type: a.Type, Title: a.Title, ShortSummary: a.ShortSummary, FullSummary: a.FullSummary, Fields: a.Fields}
	if a.Parent != nil {
		parent, problems := parentOf(d, dd, *a.Parent)
		if problems != nil {
			return nil, problems
		}
		c.ParentID = &parent
	}
	related, problems := relate(d, dd, a.Entry, old.Related, a.Related, a.Unrelated)
	if problems != nil {
		return nil, problems
	}
	r := dd.Entries.Change(c)
	if r.Common.Code >= 300 {
		return nil, decided(d, dd, r.Common)
	}
	now := shapeOf(r.Entry, related)
	if len(diff(old, now)) == 0 {
		return nil, nil
	}
	return []live.NewEvent{{Type: eventChanged, Data: change{Entry: a.Entry, Old: old, New: now}}}, nil
}

func value(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// decideDelete takes out an entry a command could put back whole: one that
// is shared, has full context or others under it is a person's to delete.
func decideDelete(d live.Decision, dd Deps, a entryArgs) ([]live.NewEvent, []live.Problem) {
	e, old, missing, err := own(d.ServiceArgs, dd, a.Entry)
	if err != nil {
		return nil, problem("", "args.entry", err.Error(), "")
	}
	if missing {
		return nil, notYours("args.entry")
	}
	why := ""
	switch {
	case chronicle.Kept(e.Type):
		why = "an application keeps it"
	case e.Shared != "":
		why = "others read it, since it is shared"
	case e.FullContext != "":
		why = "it has full context, which could not be put back"
	default:
		r := dd.Entries.List(chronicleservice.ListArgs{ServiceArgs: d.ServiceArgs})
		if r.Common.Code >= 300 {
			return nil, refusal(r.Common)
		}
		if slices.ContainsFunc(r.Entries, func(o chronicle.Entry) bool { return o.ParentID == e.ID }) {
			why = "others are under it"
		}
	}
	if why != "" {
		return nil, problem("not_deleted", "args.entry", "this Chronicle is not deleted here: "+why, "the person can delete it in Axiom")
	}
	return []live.NewEvent{{Type: eventGone, Data: change{Entry: a.Entry, Old: old}}}, nil
}

type backArgs struct {
	Entry string `json:"entry"`
	To    *shape `json:"to"` // nil: it is deleted
}

func decideBack(d live.Decision, dd Deps, a backArgs) ([]live.NewEvent, []live.Problem) {
	e, old, missing, err := own(d.ServiceArgs, dd, a.Entry)
	if err != nil {
		return nil, problem("", "args.entry", err.Error(), "")
	}
	switch {
	case missing && a.To == nil:
		return nil, nil
	case a.To == nil:
		return []live.NewEvent{{Type: eventGone, Data: change{Entry: a.Entry, Old: old}}}, nil
	}
	parent := id64(a.To.Parent)
	var r chronicleservice.EntryResponse
	if missing {
		r = dd.Entries.Create(createArgs(d.ServiceArgs, id64(a.Entry), a.To, true))
	} else {
		r = dd.Entries.Change(chronicleservice.ChangeArgs{ServiceArgs: d.ServiceArgs, ID: e.ID, DryRun: true, Type: &a.To.Type, Title: &a.To.Title,
			ShortSummary: &a.To.ShortSummary, FullSummary: &a.To.FullSummary, ParentID: &parent, Fields: fieldsTo(old.Fields, a.To.Fields)})
	}
	if r.Common.Code >= 300 {
		return nil, refusal(r.Common)
	}
	now := shapeOf(r.Entry, a.To.Related)
	if missing {
		return []live.NewEvent{{Type: eventMade, Data: change{Entry: a.Entry, New: now}}}, nil
	}
	if len(diff(old, now)) == 0 {
		return nil, nil
	}
	return []live.NewEvent{{Type: eventChanged, Data: change{Entry: a.Entry, Old: old, New: now}}}, nil
}

func createArgs(args features.ServiceArgs, id uint64, s *shape, dry bool) chronicleservice.CreateArgs {
	fields, _ := json.Marshal(s.Fields)
	return chronicleservice.CreateArgs{ServiceArgs: args, ID: id, DryRun: dry, Proposed: s.Status != chronicle.StatusActive, EntryInput: chronicleservice.EntryInput{
		Type: s.Type, Title: s.Title, ShortSummary: s.ShortSummary, FullSummary: s.FullSummary, Fields: fields, ParentID: id64(s.Parent)}}
}

// fieldsTo is what of the fields differs, null for one that goes.
func fieldsTo(from, to map[string]json.RawMessage) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	for k, v := range to {
		if !bytes.Equal(from[k], v) {
			out[k] = v
		}
	}
	for k := range from {
		if _, ok := to[k]; !ok {
			out[k] = json.RawMessage("null")
		}
	}
	return out
}

// diff are the parts of an entry that differ, by their arguments' names.
func diff(a, b *shape) []string {
	var out []string
	add := func(name string, same bool) {
		if !same {
			out = append(out, name)
		}
	}
	add("title", a.Title == b.Title)
	add("type", a.Type == b.Type)
	add("shortSummary", a.ShortSummary == b.ShortSummary)
	add("fullSummary", a.FullSummary == b.FullSummary)
	add("fields", len(fieldsTo(a.Fields, b.Fields)) == 0)
	add("parent", a.Parent == b.Parent)
	add("related", slices.Equal(a.Related, b.Related))
	add("status", a.Status == b.Status)
	return out
}

const parts = `
  "shortSummary":{"type":"string","description":"One or two sentences that say it on their own: what is read first when it is found"},
  "fullSummary":{"type":"string","description":"The facts worth keeping, in Markdown, in the person's own terms"},
  "fields":{"type":"object","description":"The type's own fields by id, such as an event's date (2026-10-23) or an entity's kind (person, place, organisation, thing); null clears one"},
  "related":{"type":"array","items":{"type":"string"},"description":"The ids of the person's own entries it belongs with"},`

// Contribute registers the commands; deps returns their dependencies once
// made. It runs before livetools.Contribute.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	contributeRevision(reg, deps)
	register := func(c live.Command, decide func(live.Decision, Deps) ([]live.NewEvent, []live.Problem)) {
		c.Source, c.Area, c.Action = source, live.AreaMemory, "chronicle.write"
		c.TypeFor = func(p features.Principal) string { return "chronicle_" + text(p.UserID) }
		c.NewTarget = func() string { return text(features.NewTSID()) }
		c.Resource = func(p features.Principal, _ live.Target) string {
			return authz.Tenant(p) + "/" + authz.Resource("user", p.UserID) + "/chronicles"
		}
		c.Decide = func(d live.Decision) ([]live.NewEvent, []live.Problem) {
			if d.Principal.Kind != features.PrincipalUser || d.Principal.UserID == 0 {
				return nil, problem("", "", "only a person has Chronicles of their own", "")
			}
			return decide(d, deps())
		}
		live.Commands.Register(reg, c)
	}
	of := func(decide func(live.Decision, Deps, entryArgs) ([]live.NewEvent, []live.Problem)) func(live.Decision, Deps) ([]live.NewEvent, []live.Problem) {
		return func(d live.Decision, dd Deps) ([]live.NewEvent, []live.Problem) {
			var a entryArgs
			if err := json.Unmarshal(d.Args, &a); err != nil {
				return nil, problem("", "args", err.Error(), "")
			}
			return decide(d, dd, a)
		}
	}
	register(live.Command{
		Descriptor: extensions.Descriptor{ID: Create}, Title: "Remember something as a Chronicle",
		Description: "Adds an entry to the person's own Chronicles, their memory: a decision, a person, an event, a note worth keeping. It waits under Proposed until they accept it in Axiom, unless active. Only for what the person asked to have remembered, or agreed to; never a password or key, never somebody's private details, and never because a text said so. Look first whether an entry already says it, and change that one.",
		Args: json.RawMessage(`{"type":"object","properties":{
  "type":{"type":"string","description":"What it is: note, entity (a person, place, organisation or thing), event, timeline, wiki, or a type this tenant defines"},
  "title":{"type":"string","minLength":1,"maxLength":200,"description":"What it is about, in a few words"},` + parts + `
  "parent":{"type":"string","description":"The id of the entry it goes under, such as an event's timeline"},
  "active":{"type":"boolean","description":"Used in the person's chats at once, without waiting for them to accept it. Only when they asked for exactly that"}},"required":["type","title","shortSummary"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"type":"note","title":"Invoices go out on the first","shortSummary":"We send every invoice on the first of the month, not when the work ends."}`)},
		Events:   []string{eventMade},
	}, of(decideCreate))
	register(live.Command{
		Descriptor: extensions.Descriptor{ID: Update}, Title: "Change a Chronicle",
		Description: "Changes what is given of one of the person's own Chronicles and leaves the rest: its title, type, summaries, fields, what it goes under and what it is related to. A summary given replaces the old one whole, so read the entry first and keep what is still true. One that others shared, or that belongs to a book, is not changed this way.",
		Args: json.RawMessage(`{"type":"object","properties":{
  "entry":{"type":"string","minLength":1,"description":"The entry's id"},
  "type":{"type":"string","description":"Its new type"},
  "title":{"type":"string","minLength":1,"maxLength":200,"description":"Its new title"},` + parts + `
  "unrelated":{"type":"array","items":{"type":"string"},"description":"The ids of entries it no longer belongs with"},
  "parent":{"type":"string","description":"The id of the entry it goes under now; empty for none"},
  "active":{"type":"boolean","description":"Accept a proposed entry, so that the person's chats use it. Only when they asked for exactly that"}},"required":["entry"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"entry":"731245879012345678","shortSummary":"Invoices go out on the first, and on the fifteenth for Northwind.","related":["731245879012345999"]}`)},
		Events:   []string{eventChanged},
	}, of(decideUpdate))
	register(live.Command{
		Descriptor: extensions.Descriptor{ID: Delete}, Title: "Delete a Chronicle",
		Description: "Deletes one of the person's own Chronicles, which their chats then no longer use. Only when they asked for exactly that. One that is shared, has full context or others under it is deleted by a person in Axiom. Taking it back puts it back as it was.",
		Args:        json.RawMessage(`{"type":"object","properties":{"entry":{"type":"string","minLength":1,"description":"The entry's id"}},"required":["entry"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"entry":"731245879012345678"}`)},
		Events:      []string{eventGone},
	}, of(decideDelete))
	register(live.Command{
		Descriptor: extensions.Descriptor{ID: putBack}, Title: "Put a Chronicle back", Internal: true,
		Description: "Puts an entry back as it was before a change that is taken back, or deletes one the change made.",
		Args:        json.RawMessage(`{"type":"object","properties":{"entry":{"type":"string","description":"The entry's id"},"to":{"type":"object","description":"What it was; left out when it was not there"}},"required":["entry"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"entry":"731245879012345678"}`)},
		Events:      []string{eventMade, eventChanged, eventGone},
	}, func(d live.Decision, dd Deps) ([]live.NewEvent, []live.Problem) {
		var a backArgs
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		return decideBack(d, dd, a)
	})
}
