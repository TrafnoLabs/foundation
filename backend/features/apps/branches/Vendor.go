package branches

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/diff"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/nats-io/nats.go/jetstream"
)

// The versions of a packaged app as the deployment ships them (forge
// 97a-1, a vendor branch as version control has them): a branch of the
// app that only the server writes, one commit per package, which an
// update merges into main, so that what the tenant changed stays. Its
// first commit names the parts as the tenant had last taken them, on
// main's own targets at the sequences they were published at; the
// branch is made with it, once the tenant has changes of its own.

// VendorName is the branch the app's own versions are kept on.
const VendorName = "axiom"

// served tells whether only the server writes the branch.
func (r Record) served() bool { return r.Origin == OriginVendor || r.Origin == OriginUpdate }

func vendorOnly(name string) []live.Problem {
	if strings.HasPrefix(name, StagePrefix) {
		return problem("branch_vendor", "branch", fmt.Sprintf("the branch %s only shows the app as an update would leave it", name), "make a branch from main and change that")
	}
	return problem("branch_vendor", "branch", fmt.Sprintf("the branch %s holds the app as it is shipped, which only updates write", name), "make a branch from main and change that")
}

// VendorBranch is the app's vendor branch: its record when there is one,
// else the name it would have, which is another when the tenant had made
// a branch of that name before there were vendor branches.
func VendorBranch(ctx context.Context, p Projections, tenant uint64, app string) (Record, string, bool) {
	r := newReader(p.Registry(), func() Deps { return Deps{Projections: p} })
	return r.vendor(ctx, tenant, app)
}

func (r *reader) vendor(ctx context.Context, tenant uint64, app string) (Record, string, bool) {
	for i, name := 1, VendorName; ; i++ {
		rec, ok := r.record(ctx, tenant, app, name)
		if !ok {
			return Record{}, name, false
		}
		if rec.Origin == OriginVendor {
			return rec, name, true
		}
		name = fmt.Sprintf("%s-%d", VendorName, i+1)
	}
}

// ShippedPart is a part of a package as the tenant would have its draft.
type ShippedPart struct {
	Type  string          `json:"type"`
	ID    string          `json:"id"`
	State json.RawMessage `json:"state"`
}

// Key is the part's type and id, prefab.orderRow.
func (p ShippedPart) Key() string { return p.Type + "." + p.ID }

// putArgs are app.vendor.put's arguments.
type putArgs struct {
	App    string        `json:"app"`
	Branch string        `json:"branch"`
	Digest string        `json:"digest"`
	Base   []PartRef     `json:"base,omitempty"` // what the tenant had last taken, for a branch being made
	Parts  []ShippedPart `json:"parts"`
}

// commitVendorArgs are app.vendor.commit's arguments.
type commitVendorArgs struct {
	App     string `json:"app"`
	Branch  string `json:"branch"`
	Digest  string `json:"digest"`
	Message string `json:"message"`
	// Left are the places of the package the tenant left out of it
	Left []LeftPlace `json:"left,omitempty"`
}

// LeftPlace is a place of a package that a tenant left as it was (forge
// 97d-1), with a hash of what it would have taken there, so that another
// package's place is known to be the same or to have changed.
type LeftPlace struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	Path string `json:"path"`
	Hash string `json:"hash"`
}

// contributeVendor registers the two commands that write a vendor branch.
// They are two because a commit names its parts at the sequences they are
// stored at: put stores them, commit freezes them.
func contributeVendor(reg *extensions.Registry, r *reader) {
	register := func(id, title, description, args, example string, events []string, decide func(c *command, app, name string) ([]live.NewEvent, []live.Problem)) {
		contributeServed(reg, r, OriginVendor, id, title, description, args, example, events, decide)
	}
	register("app.vendor.put", "Put a shipped version on its branch",
		"The server's own: makes the parts of a package the drafts of the app's vendor branch, making the branch, with base as its first commit, when there is none. app.vendor.commit commits them.",
		`{"type":"object","properties":{"app":{"type":"string","description":"The app's id"},"branch":{"type":"string","description":"The vendor branch"},"digest":{"type":"string","description":"The package's digest"},"base":{"type":"array","items":{"type":"object"},"description":"For a new branch: the parts as the tenant last took them, {type, id, target, seq}"},"parts":{"type":"array","items":{"type":"object"},"description":"Every part of the package, {type, id, state}, the manifest among them"}},"required":["app","branch","digest","parts"]}`,
		`{"app":"tasks","branch":"axiom","digest":"9f2c11aa","parts":[]}`,
		[]string{EventCreated, EventCommitted, EventShipping, live.EventBranched},
		func(c *command, app, name string) ([]live.NewEvent, []live.Problem) {
			a, err := decode[putArgs](c.Args)
			if err != nil {
				return nil, problem("", "", err.Error(), "")
			}
			var events []live.NewEvent
			at := map[string]PartRef{}
			if !c.has {
				id := newCommitID(app)
				ct := live.Target{Area: live.AreaDefinitions, Type: CommitType, ID: id}
				if a.Base == nil {
					a.Base = []PartRef{}
				}
				events = append(events,
					live.NewEvent{Type: EventCreated, Target: &ct, Data: Commit{ID: id, App: app, Branch: name, Parts: a.Base, Message: "The app as it was last taken"}},
					live.NewEvent{Type: EventCreated, Data: Record{App: app, Name: name, Title: "The app as it is shipped", Base: Base{Branch: live.Main, Commit: id}, Status: StatusOpen, Origin: OriginVendor, Head: id}})
				for _, p := range a.Base {
					at[p.Key()] = p
				}
			} else if at, err = c.r.partsAt(c.Context(), c.Principal.TenantID, c.rec.Head); err != nil {
				return nil, problem("", "", err.Error(), "")
			}
			b := live.Branch{App: app, Name: name}
			drafted, err := c.r.drafts(c.Context(), c.Principal.TenantID, b)
			if err != nil {
				return nil, problem("", "", err.Error(), "")
			}
			now := map[string]json.RawMessage{}
			for _, d := range drafted {
				now[d.Key()] = d.Value
			}
			shipped := map[string]bool{}
			put := func(typ, id string, state json.RawMessage) {
				t := live.Target{Area: live.AreaDefinitions, Type: typ, ID: id}.OnBranch(b)
				events = append(events, live.NewEvent{Type: live.EventBranched, Target: &t, Data: live.Branched{State: state}})
			}
			for _, p := range a.Parts {
				if !c.o.holds(c.r.reg, p.Type) || !live.ValidToken(p.ID) || diff.Definition(p.Type, p.State) == nil {
					return nil, problem("", "parts", fmt.Sprintf("%s %q is not a part of an app", p.Type, p.ID), "")
				}
				shipped[p.Key()] = true
				was, ok := now[p.Key()]
				if !ok {
					if ref, held := at[p.Key()]; held {
						if was, err = c.r.at(c.Context(), c.Principal.TenantID, live.Target{Area: live.AreaDefinitions, Type: p.Type, ID: ref.Target}, ref.Seq); err != nil {
							return nil, problem("", "", err.Error(), "")
						}
					}
				}
				if len(diff.Part(p.Type, p.ID, was, p.State)) > 0 {
					put(p.Type, p.ID, p.State)
				}
			}
			for _, k := range slices.Sorted(maps.Keys(at)) {
				if p := at[k]; !shipped[k] && !live.IsRemoved(now[k]) {
					put(p.Type, p.ID, live.Removed)
				}
			}
			for _, d := range drafted {
				if _, held := at[d.Key()]; !held && !shipped[d.Key()] && !d.Removed {
					put(d.Type, d.ID, live.Removed)
				}
			}
			if len(events) == 0 && c.rec.Shipping == a.Digest {
				return nil, nil
			}
			return append(events, live.NewEvent{Type: EventShipping, Data: map[string]string{"digest": a.Digest}}), nil
		})
	register("app.vendor.commit", "Commit a shipped version",
		"The server's own: commits what app.vendor.put made the vendor branch's drafts. The commit is named by the package's digest, and nothing is committed when the branch's head is that package, so several processes updating at once commit it once.",
		`{"type":"object","properties":{"app":{"type":"string","description":"The app's id"},"branch":{"type":"string","description":"The vendor branch"},"digest":{"type":"string","description":"The package's digest"},"message":{"type":"string","description":"What the commit is"},"left":{"type":"array","items":{"type":"object"},"description":"The places of the package the tenant left out of it, {type, id, path, hash}"}},"required":["app","branch","digest","message"]}`,
		`{"app":"tasks","branch":"axiom","digest":"9f2c11aa","message":"Tasks as Axiom ships it"}`,
		[]string{EventCreated, EventCommitted},
		func(c *command, app, name string) ([]live.NewEvent, []live.Problem) {
			a, err := decode[commitVendorArgs](c.Args)
			if err != nil {
				return nil, problem("", "", err.Error(), "")
			}
			if c.rec.Shipping != a.Digest {
				// Another process put another package there meanwhile
				return nil, problem("vendor_moved", "digest", "another version is being put on the branch", "put this one on it again")
			}
			if c.rec.Shipped == a.Digest {
				return nil, nil
			}
			parts, err := c.r.Changes(c.Context(), c.Principal.TenantID, live.Branch{App: app, Name: name}, c.rec.Head)
			if err != nil {
				return nil, problem("", "", err.Error(), "")
			}
			pd, err := c.r.Structured(c.Context(), c.Principal.TenantID, c.rec.Head, parts)
			if err != nil {
				return nil, problem("", "", err.Error(), "")
			}
			structured, _ := json.Marshal(pd)
			id := fmt.Sprintf("%s-c%s", app, a.Digest)
			if _, there := c.r.commit(c.Context(), c.Principal.TenantID, id); there { // shipped before, and taken back since
				id = fmt.Sprintf("%s-%d", id, c.rec.Commits+1)
			}
			ct := live.Target{Area: live.AreaDefinitions, Type: CommitType, ID: id}
			return []live.NewEvent{
				{Type: EventCreated, Target: &ct, Data: Commit{ID: id, App: app, Branch: name, Parent: c.rec.Head, Parts: parts, Message: a.Message, Structured: structured}},
				{Type: EventCommitted, Data: map[string]any{"commit": id, "shipped": a.Digest, "left": a.Left}},
			}, nil
		})
}

// contributeServed registers a command only the server sends, which writes
// a branch of that origin.
func contributeServed(reg *extensions.Registry, r *reader, origin, id, title, description, args, example string, events []string, decide func(c *command, app, name string) ([]live.NewEvent, []live.Problem)) {
	live.Commands.Register(reg, live.Command{
		Descriptor: extensions.Descriptor{ID: id, Source: "apps"}, Title: title, Description: description,
		Args: json.RawMessage(args), Examples: []json.RawMessage{json.RawMessage(example)}, Events: events,
		Area: live.AreaDefinitions, TargetType: TargetType, Projection: Projector, Action: "app.write", NoBranch: true, Internal: true,
		NewTargetFor: func(_ features.ServiceArgs, raw json.RawMessage) string { return KeyOf(appBranchOf(raw)) },
		Resource: func(p features.Principal, t live.Target) string {
			app, _ := SplitKey(t.ID)
			return apps.Resource(p, app)
		},
		Decide: func(d live.Decision) ([]live.NewEvent, []live.Problem) {
			app, name := appBranchOf(d.Args)
			if d.Principal.Kind != features.PrincipalService {
				return nil, vendorOnly(name)
			}
			if !live.ValidToken(app) || !appOwner.has(reg, app) || !live.ValidBranchName(name) || d.Target.ID != KeyOf(app, name) {
				return nil, problem("", "app", fmt.Sprintf("%s of %q is not an app's branch", name, app), "")
			}
			c := &command{Decision: d, o: appOwner, r: r}
			if d.State != nil {
				if err := json.Unmarshal(d.State, &c.rec); err != nil {
					return nil, problem("", "", err.Error(), "")
				}
				c.has = true
			}
			if c.has && c.rec.Origin != origin {
				return nil, problem("branch_exists", "branch", fmt.Sprintf("the branch %s of %s is the tenant's own", name, app), "")
			}
			events, problems := decide(c, app, name)
			if problems == nil {
				d.NoUndo(app, "only updates write it")
			}
			return events, problems
		},
	})
}

// stageArgs are app.update.stage's arguments.
type stageArgs struct {
	App    string        `json:"app"`
	Branch string        `json:"branch"`
	Title  string        `json:"title"`
	Parts  []ShippedPart `json:"parts"`
	Work   bool          `json:"work,omitempty"` // a new branch a change is made on over them (forge 97d-2)
}

// StagePrefix begins the name of every branch that only shows an update.
const StagePrefix = "update-"

// contributeStage registers what shows an application as an update would
// leave it (forge 97d-1): a branch of drafts nobody works on, for a draft
// run beside the application as it is. It is never committed or merged.
func contributeStage(reg *extensions.Registry, r *reader) {
	contributeServed(reg, r, OriginUpdate, "app.update.stage", "Show an update on a branch",
		"The server's own: makes the parts given, all there would be after an update, the drafts of a branch that is only looked at, making the branch when there is none. What an earlier one put there and this one has not is taken off it.",
		`{"type":"object","properties":{"app":{"type":"string","description":"The app's id"},"branch":{"type":"string","description":"The branch, whose name begins with update-"},"title":{"type":"string","description":"What it shows"},"parts":{"type":"array","items":{"type":"object"},"description":"Every part the app would have, {type, id, state}, the manifest among them"},"work":{"type":"boolean","description":"Make a new branch that a change is made on, over the update that is not in yet; refused with branch_exists when there is one"}},"required":["app","branch","title","parts"]}`,
		`{"app":"tasks","branch":"update-9f2c11aa","title":"Tasks after the update","parts":[]}`,
		[]string{EventCreated, live.EventBranched},
		func(c *command, app, name string) ([]live.NewEvent, []live.Problem) {
			a, err := decode[stageArgs](c.Args)
			if err != nil {
				return nil, problem("", "", err.Error(), "")
			}
			if !strings.HasPrefix(name, StagePrefix) {
				return nil, problem("", "branch", fmt.Sprintf("%q does not begin with %s", name, StagePrefix), "")
			}
			if c.has && a.Work {
				return nil, problem("branch_exists", "branch", fmt.Sprintf("the app %s has a branch %q already", app, name), "")
			}
			if c.has && c.rec.Status != StatusOpen {
				return nil, problem("branch_closed", "branch", fmt.Sprintf("the branch %s of %s is %s", name, app, c.rec.Status), "")
			}
			origin := OriginUpdate
			if a.Work {
				origin = OriginRequirements
			}
			var events []live.NewEvent
			if !c.has {
				var main Record
				if _, err := c.read(Projector, branchTarget(app, live.Main), &main); err != nil {
					return nil, problem("", "", err.Error(), "")
				}
				events = append(events, live.NewEvent{Type: EventCreated, Data: Record{App: app, Name: name, Title: a.Title, Base: Base{Branch: live.Main, Commit: main.Head}, Status: StatusOpen, Origin: origin, Head: main.Head}})
			}
			b := live.Branch{App: app, Name: name}
			drafted, err := c.r.drafts(c.Context(), c.Principal.TenantID, b)
			if err != nil {
				return nil, problem("", "", err.Error(), "")
			}
			mine, err := c.r.drafts(c.Context(), c.Principal.TenantID, live.Branch{App: app})
			if err != nil {
				return nil, problem("", "", err.Error(), "")
			}
			now := map[string]Draft{}
			for _, d := range drafted {
				now[d.Key()] = d
			}
			wanted := map[string]bool{}
			put := func(typ, id string, state json.RawMessage) {
				t := live.Target{Area: live.AreaDefinitions, Type: typ, ID: id}.OnBranch(b)
				events = append(events, live.NewEvent{Type: live.EventBranched, Target: &t, Data: live.Branched{State: state}})
			}
			for _, p := range a.Parts {
				if !c.o.holds(c.r.reg, p.Type) || !live.ValidToken(p.ID) || diff.Definition(p.Type, p.State) == nil {
					return nil, problem("", "parts", fmt.Sprintf("%s %q is not a part of an app", p.Type, p.ID), "")
				}
				wanted[p.Key()] = true
				if was, ok := now[p.Key()]; !ok || was.Removed || len(diff.Part(p.Type, p.ID, was.Value, p.State)) > 0 {
					put(p.Type, p.ID, p.State)
				}
			}
			for _, d := range slices.Concat(drafted, mine) {
				if was, ok := now[d.Key()]; !wanted[d.Key()] && !(ok && was.Removed) {
					wanted[d.Key()] = true
					put(d.Type, d.ID, live.Removed)
				}
			}
			return events, nil
		})
}

// VendorBefore is what a vendor branch held before its head, as the parts of
// a package, and the commit it was; "" when there is none.
func VendorBefore(ctx context.Context, p Projections, tenant uint64, vendor Record) ([]ShippedPart, string, error) {
	r := newReader(p.Registry(), func() Deps { return Deps{Projections: p} })
	head, ok := r.commit(ctx, tenant, vendor.Head)
	if !ok || head.Parent == "" {
		return nil, "", nil
	}
	parts, err := r.partsAt(ctx, tenant, head.Parent)
	if err != nil {
		return nil, "", err
	}
	out := []ShippedPart{}
	for _, k := range slices.Sorted(maps.Keys(parts)) {
		ref := parts[k]
		state, err := r.at(ctx, tenant, live.Target{Area: live.AreaDefinitions, Type: ref.Type, ID: ref.Target}, ref.Seq)
		if err != nil {
			return nil, "", err
		}
		if diff.Definition(ref.Type, state) != nil {
			out = append(out, ShippedPart{Type: ref.Type, ID: ref.ID, State: state})
		}
	}
	return out, head.Parent, nil
}

// BackDigest begins the digest of a package that takes an update back.
const BackDigest = "back-"

// Undoing is what taking an app's last update back is worked out from: the
// app's parts as the update left them, by key, and as they were before it.
// Nil when main never merged it.
func Undoing(ctx context.Context, p Projections, tenant uint64, a App) (map[string]Draft, []ShippedPart, error) {
	r := newReader(p.Registry(), func() Deps { return Deps{Projections: p} })
	was, before, err := r.merged(ctx, tenant, a.Vendor.Head, a.Main.Head)
	if err != nil || was == "" {
		return nil, nil, err
	}
	left, there := map[string]Draft{}, []ShippedPart{}
	for _, commit := range []string{was, before} {
		parts, err := r.partsAt(ctx, tenant, commit)
		if err != nil {
			return nil, nil, err
		}
		for _, k := range slices.Sorted(maps.Keys(parts)) {
			ref := parts[k]
			state, err := r.at(ctx, tenant, live.Target{Area: live.AreaDefinitions, Type: ref.Type, ID: ref.Target}, ref.Seq)
			if err != nil {
				return nil, nil, err
			}
			if commit == was {
				left[k] = Draft{PartRef: ref, Value: state}
			} else if diff.Definition(ref.Type, state) != nil {
				there = append(there, ShippedPart{Type: ref.Type, ID: ref.ID, State: state})
			}
		}
	}
	return left, there, nil
}

// Taken is an app as its tenant last took it from the deployment.
type Taken struct {
	// Parts are the parts then, by key, with their states.
	Parts map[string]Draft
	// Unknown are the parts there now that cannot be told: none was
	// published by the server.
	Unknown []string
}

// takenOf is what the tenant last took: the commit the vendor branch and
// main share, or, before the first merge, the parts as the server last
// published them.
func (r *reader) takenOf(ctx context.Context, tenant uint64, app string, now []Draft) (Taken, error) {
	out := Taken{Parts: map[string]Draft{}}
	if v, _, ok := r.vendor(ctx, tenant, app); ok {
		m := Merge{App: app, Source: v.Name, SourceHead: v.Head, Vendor: true}
		if main, ok := r.record(ctx, tenant, app, live.Main); ok {
			m.TargetHead = main.Head
		}
		base, err := r.baseOf(ctx, tenant, &m)
		if err != nil {
			return out, err
		}
		parts, err := r.partsAt(ctx, tenant, base)
		if err != nil {
			return out, err
		}
		for k, p := range parts {
			state, err := r.at(ctx, tenant, live.Target{Area: live.AreaDefinitions, Type: p.Type, ID: p.Target}, p.Seq)
			if err != nil {
				return out, err
			}
			out.Parts[k] = Draft{PartRef: p, Value: state}
		}
		return out, nil
	}
	for _, d := range now {
		t := live.Target{Area: live.AreaDefinitions, Type: d.Type, ID: d.ID}
		seq, err := r.lastServed(ctx, tenant, t)
		if err != nil {
			return out, err
		}
		if seq == 0 {
			out.Unknown = append(out.Unknown, d.Key())
			continue
		}
		state, err := r.at(ctx, tenant, t, seq)
		if err != nil {
			return out, err
		}
		out.Parts[d.Key()] = Draft{PartRef: PartRef{Type: d.Type, ID: d.ID, Target: d.Target, Seq: seq}, Value: state}
	}
	return out, nil
}

// served tells whether the server published a part of type typ with the
// event. A part of a feature's own kind (diff.Declare) is not published:
// what the server itself last did to it is what it put there.
func served(typ string, e live.Event) bool {
	return (e.Type == EventServed || diff.Declared(typ)) && e.UserID == 0 && e.AgentID == 0
}

// EventServed is the event a part's publishing leaves on its target.
const EventServed = "published"

// lastServed is the sequence at which the server last published a part, 0
// for never: its last event, for one nobody changed, else its history's.
func (r *reader) lastServed(ctx context.Context, tenant uint64, t live.Target) (uint64, error) {
	p := r.deps().Projections
	stream, err := p.Stream(ctx, tenant, t.Area)
	if err != nil {
		return 0, err
	}
	msg, err := stream.GetLastMsgForSubject(ctx, t.Subjects(tenant))
	if errors.Is(err, jetstream.ErrMsgNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var last live.Event
	if err := json.Unmarshal(msg.Data, &last); err == nil && served(t.Type, last) {
		return msg.Sequence, nil
	}
	var seq uint64
	err = p.History(ctx, tenant, t, func(e live.Event) bool {
		if served(t.Type, e) {
			seq = e.Seq
		}
		return true
	})
	return seq, err
}

// App is an app in a tenant as an update finds it (forge 97a-1).
type App struct {
	Main      Record // zero for an app never committed
	Vendor    Record
	VendorAs  string // its vendor branch's name
	Now       []Draft
	Taken     Taken
	Own       []PartDiff // what the tenant changed since it took the app
	Committed bool       // main has commits
}

// Changed tells whether the tenant has something of its own an update must
// keep: a change, commits, or parts nobody can tell the origin of.
func (a App) Changed() bool {
	return a.Committed || len(a.Own) > 0 || len(a.Taken.Unknown) > 0
}

// AppOf reads an app for an update.
func AppOf(ctx context.Context, p Projections, tenant uint64, app string) (App, error) {
	r := newReader(p.Registry(), func() Deps { return Deps{Projections: p} })
	out := App{}
	var ok bool
	if out.Main, ok = r.record(ctx, tenant, app, live.Main); ok {
		out.Committed = out.Main.Head != ""
	}
	out.Vendor, out.VendorAs, _ = r.vendor(ctx, tenant, app)
	all, err := r.drafts(ctx, tenant, live.Branch{App: app})
	if err != nil {
		return out, err
	}
	// The entity types a running app made for its users' records (forge
	// 35c-1) are part of no version
	out.Now = slices.DeleteFunc(all, func(d Draft) bool {
		return d.Type == "entity" && diff.Definition(d.Type, d.Value)["userDefined"] == true
	})
	if out.Taken, err = r.takenOf(ctx, tenant, app, out.Now); err != nil {
		return out, err
	}
	for _, d := range out.Now {
		base, err := r.copyBase(ctx, tenant, d.Type, d.Value)
		if err != nil {
			return out, err
		}
		if base != nil { // of no commit, so no reference to one
			out.Taken.Parts[d.Key()] = Draft{PartRef: PartRef{Type: d.Type, ID: d.ID}, Value: base}
			out.Taken.Unknown = slices.DeleteFunc(out.Taken.Unknown, func(k string) bool { return k == d.Key() })
		}
	}
	now := map[string]json.RawMessage{}
	keys := map[string]PartRef{}
	for _, d := range out.Now {
		now[d.Key()], keys[d.Key()] = d.Value, d.PartRef
	}
	for k, d := range out.Taken.Parts {
		keys[k] = d.PartRef
	}
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		p := keys[k]
		if changes := diff.Part(p.Type, p.ID, out.Taken.Parts[k].Value, now[k]); len(changes) > 0 {
			out.Own = append(out.Own, PartDiff{Type: p.Type, ID: p.ID, Changes: changes})
		}
	}
	return out, nil
}

// BaseRefs are the parts as the tenant last took them, for the vendor
// branch's first commit.
func (a App) BaseRefs() []PartRef {
	out := []PartRef{}
	for _, k := range slices.Sorted(maps.Keys(a.Taken.Parts)) {
		if ref := a.Taken.Parts[k].PartRef; ref.Target != "" {
			out = append(out, ref)
		}
	}
	return out
}

// Update works out taking shipped into the app without writing anything:
// each part it brings, merged with what the tenant changed, keeping the
// resolutions given by part key and path. It is what app.merge.request
// makes of the same package once committed.
func (a App) Update(shipped []ShippedPart, whole bool, keep map[string]map[string]diff.Resolution) ([]MergePart, error) {
	now := map[string]json.RawMessage{}
	for _, d := range a.Now {
		now[d.Key()] = d.Value
	}
	out := []MergePart{}
	for _, p := range shipped {
		k := p.Key()
		was := a.Taken.Parts[k].Value
		if !whole && was != nil && len(diff.Part(p.Type, p.ID, was, p.State)) == 0 {
			continue // as the tenant took it
		}
		both := !whole && len(diff.Part(p.Type, p.ID, was, now[k])) > 0
		part, err := mergePart(p.Type, p.ID, was, now[k], p.State, both, keep[k])
		if err != nil {
			return nil, err
		}
		if len(part.Changes)+len(part.Conflicts)+len(part.Settled) > 0 {
			out = append(out, part)
		}
	}
	return out, nil
}

// LandedUpdate is the vendor merge that landed on main and was not
// committed, "" for none: an update stopped between the two.
func LandedUpdate(ctx context.Context, p Projections, tenant uint64, app string) (string, error) {
	r := newReader(p.Registry(), func() Deps { return Deps{Projections: p} })
	return r.landedUpdate(ctx, tenant, app)
}

func (r *reader) landedUpdate(ctx context.Context, tenant uint64, app string) (string, error) {
	if _, _, ok := r.vendor(ctx, tenant, app); !ok {
		return "", nil
	}
	if err := r.deps().Projections.Settle(ctx, tenant, MergeProjector); err != nil {
		return "", err
	}
	all, err := r.mergesOf(ctx, tenant, app)
	if err != nil {
		return "", err
	}
	for _, m := range all.Merges {
		if m.Vendor && m.Status == MergeLanded {
			return m.ID, nil
		}
	}
	return "", nil
}

// LandedMerge is the merge of a branch that landed on main and was not
// committed, "" for none: a landing stopped between the two (forge 97c-2).
func LandedMerge(ctx context.Context, p Projections, tenant uint64, app, source string) (string, error) {
	r := newReader(p.Registry(), func() Deps { return Deps{Projections: p} })
	all, err := r.mergesOf(ctx, tenant, app)
	if err != nil {
		return "", err
	}
	for _, m := range all.Merges {
		if m.Source == source && m.Target == live.Main && m.Status == MergeLanded {
			return m.ID, nil
		}
	}
	return "", nil
}

// HeadOf is main's head commit, "" for an app never committed.
func HeadOf(ctx context.Context, p Projections, tenant uint64, app string) (string, error) {
	r := newReader(p.Registry(), func() Deps { return Deps{Projections: p} })
	if err := p.Settle(ctx, tenant, Projector); err != nil {
		return "", err
	}
	rec, _ := r.record(ctx, tenant, app, live.Main)
	return rec.Head, nil
}
