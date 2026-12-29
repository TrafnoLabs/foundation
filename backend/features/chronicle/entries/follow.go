package entries

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/changes"
	"github.com/SgtFlame/foundation/backend/features/live/project"
)

// Follower writes the changes into the database, as their person.
const Follower = "chronicle.entries"

// Follow starts the tenant's follower in this process.
func Follow(ctx context.Context, d Deps, p *project.Projections, tenant uint64) error {
	return p.Follow(ctx, tenant, live.AreaMemory, Follower, "Writes the Chronicles that commands made or changed.",
		[]string{live.StreamSubjects(tenant, live.AreaMemory)}, func(e live.Event) error { return write(p.Context(), d, e) })
}

// write brings an entry to what the event says. Written again it changes
// nothing, and it never overwrites what somebody changed in between.
func write(ctx context.Context, d Deps, e live.Event) error {
	var c change
	if err := json.Unmarshal(e.Data, &c); err != nil {
		return err
	}
	args := features.ServiceArgs{Ctx: ctx, Principal: features.Principal{Kind: features.PrincipalUser, UserID: e.UserID, TenantID: e.TenantID}}
	entry, now, missing, err := own(args, d, c.Entry)
	if err != nil {
		return err
	}
	done := func(r features.ServiceResponse, what string) error {
		switch {
		case r.Code < 300 || r.Code == http.StatusNotFound:
			return nil
		case r.Code >= 500 || r.Code == http.StatusConflict:
			return log.Errorf("cannot %s the entry: %s", what, r.Message)
		}
		// Refused now though it was accepted: trying again would not help
		log.With("entryId", c.Entry).Warn(ctx, "a change to a Chronicle was not made: %s", r.Message)
		return nil
	}
	switch {
	case c.New == nil:
		if missing || len(moved(c.Old, now)) > 0 {
			return nil
		}
		return done(d.Entries.Delete(chronicleservice.DeleteArgs{ServiceArgs: args, ID: entry.ID}).Common, "delete")
	case c.Old == nil:
		if missing {
			if r := d.Entries.Create(createArgs(args, id64(c.Entry), c.New, false)); r.Common.Code >= 300 {
				return done(r.Common, "make")
			}
		}
		return done(link(args, d, c.Entry, nil, c.New.Related), "relate")
	case missing:
		return nil
	}
	differs := diff(c.Old, c.New)
	content := common(differs, diff(c.New, now)) // what is not written yet
	content = slices.DeleteFunc(content, func(s string) bool { return s == "related" })
	if len(common(content, diff(c.Old, now))) > 0 {
		return nil // somebody changed it since
	}
	set := chronicleservice.ChangeArgs{ServiceArgs: args, ID: entry.ID}
	for _, part := range content {
		switch part {
		case "title":
			set.Title = &c.New.Title
		case "type":
			set.Type = &c.New.Type
		case "shortSummary":
			set.ShortSummary = &c.New.ShortSummary
		case "fullSummary":
			set.FullSummary = &c.New.FullSummary
		case "fields":
			set.Fields = fieldsTo(c.Old.Fields, c.New.Fields)
		case "parent":
			parent := id64(c.New.Parent)
			set.ParentID = &parent
		case "status":
			set.Accept = c.New.Status == chronicle.StatusActive
		}
	}
	if err := done(link(args, d, c.Entry, c.Old.Related, c.New.Related), "relate"); err != nil || len(content) == 0 {
		return err
	}
	return done(d.Entries.Change(set).Common, "change")
}

func link(args features.ServiceArgs, d Deps, entry string, from, to []string) features.ServiceResponse {
	set := func(other string, remove bool) features.ServiceResponse {
		return d.Entries.Link(chronicleservice.LinkArgs{ServiceArgs: args, FromID: id64(entry), ToID: id64(other), Kind: chronicle.LinkRelated, Remove: remove}).Common
	}
	for _, o := range to {
		if !slices.Contains(from, o) {
			if r := set(o, false); r.Code >= 300 && r.Code != http.StatusNotFound {
				return r
			}
		}
	}
	for _, o := range from {
		if !slices.Contains(to, o) {
			if r := set(o, true); r.Code >= 300 && r.Code != http.StatusNotFound {
				return r
			}
		}
	}
	return features.OK()
}

func common(a, b []string) []string {
	return slices.DeleteFunc(slices.Clone(a), func(s string) bool { return !slices.Contains(b, s) })
}

// moved are the parts of its own that differ: accepting a proposed entry,
// or relating another to it, does not make it another.
func moved(a, b *shape) []string {
	return slices.DeleteFunc(diff(a, b), func(s string) bool { return s == "status" || s == "related" })
}

func changeOf(data json.RawMessage) change {
	var c change
	_ = json.Unmarshal(data, &c)
	return c
}

// Area is what change.preview, apply and takeBack ask of Chronicles.
func Area(deps func() Deps) changes.Area {
	return changes.Area{
		Name: "Chronicles",
		Items: func(args features.ServiceArgs, events []bus.PlannedEvent) ([]changes.Item, []live.Problem) {
			return items(args, deps(), events)
		},
		Made: func(args features.ServiceArgs, events []bus.PlannedEvent, seq uint64) error {
			return made(args, deps(), events, seq)
		},
		Back: func(args features.ServiceArgs, events []live.Event) ([]live.Op, []live.Problem, error) {
			return back(args, deps(), events)
		},
	}
}

var names = map[string]string{"title": "Title", "type": "Type", "shortSummary": "Short summary", "fullSummary": "Summary", "parent": "Under", "related": "Related to", "status": "Use"}

const maxShown = 2000

func shown(s string) string {
	if utf8.RuneCountInString(s) > maxShown {
		return string([]rune(s)[:maxShown]) + "…"
	}
	return s
}

func items(args features.ServiceArgs, d Deps, events []bus.PlannedEvent) ([]changes.Item, []live.Problem) {
	titles := map[string]string{}
	title := func(id string) string {
		if id == "" {
			return ""
		}
		if _, ok := titles[id]; !ok {
			titles[id] = id
			if e, _, missing, err := own(args, d, id); err == nil && !missing {
				titles[id] = e.Title + " (" + id + ")"
			}
		}
		return titles[id]
	}
	use := func(s *shape) string {
		if s.Status == chronicle.StatusActive {
			return "at once, in this person's chats"
		}
		return "once this person accepts it: it waits under Proposed in Axiom"
	}
	told := func(s *shape, part string) string {
		if s == nil {
			return ""
		}
		switch part {
		case "title":
			return s.Title
		case "type":
			return s.Type
		case "shortSummary":
			return shown(s.ShortSummary)
		case "fullSummary":
			return shown(s.FullSummary)
		case "parent":
			return title(s.Parent)
		case "related":
			var all []string
			for _, id := range s.Related {
				all = append(all, title(id))
			}
			return strings.Join(all, ", ")
		case "status":
			return use(s)
		}
		return ""
	}
	seen := map[string]int{}
	var out []changes.Item
	for _, e := range events {
		c := changeOf(e.Data)
		if _, twice := seen[c.Entry]; twice {
			return nil, []live.Problem{{Path: fmt.Sprintf("commands.%d", e.Op), Message: "one preview changes a Chronicle once", Fix: "put everything about it in one command"}}
		}
		seen[c.Entry] = e.Op
		it := changes.Item{Does: changes.Alters, Kind: "Chronicle", Named: true, Type: "chronicle", ID: c.Entry}
		from, to := c.Old, c.New
		switch {
		case to == nil:
			it.Does, it.Name = changes.Deletes, from.Title
		case from == nil:
			it.Does, it.Name = changes.Makes, to.Title
			it.Kind = "proposed Chronicle"
			if to.Status == chronicle.StatusActive {
				it.Kind = "active Chronicle"
			}
		default:
			it.Name = from.Title
		}
		if s := cmp.Or(from, to); s.Shared {
			it.Kind = "shared Chronicle" // others in the tenant read it
		}
		if to != nil {
			differs := []string{"title", "type", "shortSummary", "fullSummary", "fields", "parent", "related", "status"}
			if from != nil {
				differs = diff(from, to)
			}
			for _, part := range differs {
				if part == "fields" {
					var was map[string]json.RawMessage
					if from != nil {
						was = from.Fields
					}
					set := fieldsTo(was, to.Fields)
					for _, k := range sorted(set) {
						it.Fields = append(it.Fields, changes.Field{Field: k, Before: plain(was[k]), After: plain(to.Fields[k])})
					}
					continue
				}
				f := changes.Field{Field: names[part], Before: told(from, part), After: told(to, part)}
				if f.Before != "" || f.After != "" {
					it.Fields = append(it.Fields, f)
				}
			}
		}
		out = append(out, it)
	}
	return out, nil
}

func sorted(m map[string]json.RawMessage) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func plain(v json.RawMessage) string {
	var s string
	if json.Unmarshal(v, &s) == nil {
		return shown(s)
	}
	return shown(string(v))
}

// made waits for the follower, and says when an entry was changed in the
// moment between, so that it was left as it is.
func made(args features.ServiceArgs, d Deps, events []bus.PlannedEvent, seq uint64) error {
	if err := Follow(d.Projections.Context(), d, d.Projections, args.Principal.TenantID); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(args.Context(), 15*time.Second)
	defer cancel()
	if err := d.Projections.Followed(ctx, args.Principal.TenantID, live.AreaMemory, Follower, seq); err != nil {
		log.Warn(args.Context(), "a change to a Chronicle is not written yet: %v", err)
		return nil // it will be
	}
	for _, e := range events {
		c := changeOf(e.Data)
		_, now, missing, err := own(args, d, c.Entry)
		if err != nil {
			return err
		}
		switch {
		case c.New == nil && missing, c.Old == nil && !missing && len(moved(c.New, now)) == 0:
			continue
		case c.New != nil && c.Old != nil && !missing && len(common(diff(c.Old, c.New), diff(c.New, now))) == 0:
			continue
		}
		return log.Code(changes.CodeSince).New("somebody changed that Chronicle in Axiom at the same moment, so it was left as they have it. Read it, and preview the change again")
	}
	return nil
}

// back puts each entry back as it was, where it is still as the change
// left it.
func back(args features.ServiceArgs, d Deps, events []live.Event) ([]live.Op, []live.Problem, error) {
	var ops []live.Op
	var problems []live.Problem
	since := func(name, why string) {
		problems = append(problems, live.Problem{Code: changes.CodeSince, Path: "chronicle", Message: fmt.Sprintf("the Chronicle %q %s", name, why), Fix: "leave it as it is now, or change it with a new preview"})
	}
	var all []chronicle.Entry
	for _, e := range slices.Backward(events) {
		c := changeOf(e.Data)
		entry, now, missing, err := own(args, d, c.Entry)
		if err != nil {
			return nil, nil, err
		}
		to := c.Old
		switch {
		case c.New == nil: // it was deleted
			if !missing {
				since(c.Old.Title, "is there again")
				continue
			}
		case missing:
			since(c.New.Title, "is no longer among this person's own")
			continue
		case c.Old == nil:
			if entry.FullContext != "" || entry.Shared != "" || len(moved(c.New, now)) > 0 {
				since(now.Title, "was changed since")
				continue
			}
			if all == nil {
				r := d.Entries.List(chronicleservice.ListArgs{ServiceArgs: args})
				if r.Common.Code >= 300 {
					return nil, nil, log.New(r.Common.Message)
				}
				all = r.Entries
			}
			if slices.ContainsFunc(all, func(o chronicle.Entry) bool { return o.ParentID == entry.ID }) {
				since(now.Title, "has others under it now")
				continue
			}
		default:
			differs := diff(c.Old, c.New)
			if len(common(differs, diff(c.New, now))) > 0 {
				since(now.Title, "was changed since")
				continue
			}
			if slices.Equal(differs, []string{"status"}) {
				problems = append(problems, live.Problem{Code: changes.CodeNoBack, Path: "chronicle", Message: fmt.Sprintf("the Chronicle %q was only accepted, which is not taken back", now.Title), Fix: "a person deletes it in Axiom"})
				continue
			}
			// Only what the change changed goes back
			put := *now
			for _, part := range differs {
				switch part {
				case "title":
					put.Title = c.Old.Title
				case "type":
					put.Type = c.Old.Type
				case "shortSummary":
					put.ShortSummary = c.Old.ShortSummary
				case "fullSummary":
					put.FullSummary = c.Old.FullSummary
				case "fields":
					put.Fields = c.Old.Fields
				case "parent":
					put.Parent = c.Old.Parent
				case "related":
					put.Related = c.Old.Related
				}
			}
			to = &put
		}
		ops = append(ops, live.Op{Command: putBack, Target: text(features.NewTSID()), Args: must(backArgs{Entry: c.Entry, To: to})})
	}
	return ops, problems, nil
}

func must(v any) json.RawMessage {
	raw, _ := json.Marshal(v)
	return raw
}
