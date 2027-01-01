package branches

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/diff"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// The app's draft projection and target type (apps/manifests, which this
// package does not import).
const (
	appProjector = "apps.app"
	appType      = "app"
)

func problem(code, path, message, fix string) []live.Problem {
	return []live.Problem{{Code: code, Path: path, Message: message, Fix: fix}}
}

// branchTarget is a branch record's target.
func branchTarget(app, name string) live.Target {
	return live.Target{Area: live.AreaDefinitions, Type: TargetType, ID: KeyOf(app, name)}
}

// newCommitID is a new commit's id: <app>-c<tsid>.
func newCommitID(app string) string { return fmt.Sprintf("%s-c%d", app, features.NewTSID()) }

// command is one branch command's decision.
type command struct {
	live.Decision
	o   Owner
	r   *reader
	rec Record
	has bool
}

// read reads a target's projected value through the decision.
func (c *command) read(projector string, t live.Target, v any) (bool, error) {
	raw, err := c.Read(projector, t)
	if err != nil || raw == nil {
		return false, err
	}
	return true, json.Unmarshal(raw, v)
}

// startMain makes main's record and first commit when it has none: the
// app's drafts as they are now. It returns main's head and the events.
func (c *command) startMain(app string) (string, []live.NewEvent, []live.Problem) {
	var mainRec Record
	has, err := c.read(Projector, branchTarget(app, live.Main), &mainRec)
	if err != nil {
		return "", nil, problem("", "", err.Error(), "")
	}
	if has && mainRec.Head != "" {
		return mainRec.Head, nil, nil
	}
	var draft json.RawMessage
	if ok, err := c.read(c.o.Projector, live.Target{Area: live.AreaDefinitions, Type: c.o.Type, ID: c.o.id(app)}, &draft); err != nil || !ok || !c.o.isApp() && diff.Definition(c.o.Type, draft) == nil {
		return "", nil, problem(c.o.ID+"_not_found", c.o.ID, fmt.Sprintf("there is no %s %q", c.o.ID, c.o.id(app)), fmt.Sprintf("make it first with %s.create", c.o.ID))
	}
	parts, err := c.r.Changes(c.Context(), c.Principal.TenantID, live.Branch{App: app}, "")
	if err != nil {
		return "", nil, problem("", "", err.Error(), "")
	}
	id := newCommitID(app)
	mt := branchTarget(app, live.Main)
	ct := live.Target{Area: live.AreaDefinitions, Type: CommitType, ID: id}
	var events []live.NewEvent
	if !has {
		events = append(events, live.NewEvent{Type: EventCreated, Target: &mt, Data: Record{App: app, Name: live.Main, Status: StatusOpen, Origin: OriginManual}})
	}
	events = append(events,
		live.NewEvent{Type: EventCreated, Target: &ct, Data: Commit{ID: id, App: app, Branch: live.Main, Parts: parts, Message: fmt.Sprintf("The %s as it was when branching began", c.o.ID)}},
		live.NewEvent{Type: EventCommitted, Target: &mt, Data: map[string]string{"commit": id}})
	return id, events, nil
}

// move takes what branch from changed since head to branch to, which is
// being made at head: from is as head has it afterwards.
func (c *command) move(from, to live.Branch, head string) ([]live.NewEvent, []live.Problem) {
	if c.o.Land == nil {
		return nil, problem("", "changes", fmt.Sprintf("%s's changes are not moved to a branch", aOr(c.o.ID)), "")
	}
	ctx, tenant := c.Context(), c.Principal.TenantID
	parts, err := c.r.Changes(ctx, tenant, from, head)
	if err != nil {
		return nil, problem("", "", err.Error(), "")
	}
	var events []live.NewEvent
	for _, p := range parts {
		pr, ok := c.r.projectorOf(p.Type)
		if !ok {
			return nil, problem("", "", fmt.Sprintf("%s is not a part", p.Type), "")
		}
		part := live.Target{Area: live.AreaDefinitions, Type: p.Type, ID: p.ID}
		was, now := part.OnBranch(from), part.OnBranch(to)
		// Read through the decision, so a change made meanwhile is not lost
		state, err := c.Read(pr.ID, was)
		if err != nil {
			return nil, problem("", "", err.Error(), "")
		}
		committed, err := c.r.state(ctx, tenant, head, p.Type, p.ID)
		if err != nil {
			return nil, problem("", "", err.Error(), "")
		}
		if state == nil || live.IsRemoved(state) {
			state = committed
		}
		back, err := c.o.Land(p.Type, committed, state)
		if err != nil {
			return nil, problem("", "", err.Error(), "")
		}
		events = append(events,
			live.NewEvent{Type: live.EventBranched, Target: &now, Data: live.Branched{State: state}},
			live.NewEvent{Type: live.EventBranched, Target: &was, Data: live.Branched{State: back}})
	}
	return events, nil
}

// CreateArgs are app.branch.create's arguments.
type CreateArgs struct {
	App   string `json:"app"`
	Name  string `json:"name"`
	From  string `json:"from,omitempty"` // a branch; main when left out
	Title string `json:"title,omitempty"`
	// Changes takes what was not committed on the branch it starts from
	// along: it is the new branch's then, and the other is as committed
	// (forge 393g; not for apps).
	Changes bool `json:"changes,omitempty"`
	// At is the commit it starts at, in place of the branch's last (forge
	// 393g; an app's since 97c-2).
	At           string `json:"at,omitempty"`
	Origin       string `json:"origin,omitempty"`
	Requirements string `json:"requirements,omitempty"`
	// Chat is the conversation it is made for (forge 393i; not for apps).
	Chat string `json:"chat,omitempty"`
}

// CommitArgs are app.commit's arguments.
type CommitArgs struct {
	App          string `json:"app"`
	Branch       string `json:"branch,omitempty"` // main when left out
	Message      string `json:"message"`
	ExpectedHead string `json:"expectedHead,omitempty"`
	// Merge is a landed merge into this branch (forge 19e): the commit
	// records its source's head as the second parent and closes it.
	Merge string `json:"merge,omitempty"`
}

// DiscardArgs are app.discard's arguments.
type DiscardArgs struct {
	App    string `json:"app"`
	Branch string `json:"branch,omitempty"`
	Type   string `json:"type"`
	ID     string `json:"id"`
}

type spec struct {
	id, title, description, args, example string
	events                                []string
	target                                func(raw json.RawMessage) string
	decide                                func(c *command) ([]live.NewEvent, []live.Problem)
}

// appBranchOf reads app and branch from arguments.
func appBranchOf(raw json.RawMessage) (string, string) {
	var a struct {
		App, Branch, Name string
	}
	_ = json.Unmarshal(raw, &a)
	name := a.Branch
	if name == "" {
		name = a.Name
	}
	return a.App, name
}

func specs() []spec {
	return []spec{{
		id: "app.branch.create", title: "Make an app branch", events: []string{EventCreated, EventCommitted, live.EventBranched},
		description: "Makes a branch of an app: a named overlay of drafts of the parts the app owns, starting as another branch's (main by default) last commit. Send app.* , prefab.*, bp.* and entity.* commands with the request's branch to change parts there, while main stays as it is; nothing is published from a branch. Making the first branch of an app commits main as it is.",
		args:        `{"type":"object","properties":{"app":{"type":"string","description":"The app's id"},"name":{"type":"string","description":"The branch's name: lower-case letters, digits and -, such as refund-limits"},"from":{"type":"string","description":"The branch it starts from, at its last commit; main when left out"},"at":{"type":"string","description":"A commit of the app to start at instead of the last one (app.history)"},"title":{"type":"string","description":"What the branch is for, in a few words"},"origin":{"type":"string","enum":["manual","builder","requirements","merge"],"description":"Who made it; manual when left out"},"requirements":{"type":"string","description":"The requirements branch it answers, <space>:<branch>"}},"required":["app","name"]}`,
		example:     `{"app":"tasks","name":"refund-limits","title":"Refund limits"}`,
		target: func(raw json.RawMessage) string {
			app, name := appBranchOf(raw)
			return KeyOf(app, name)
		},
		decide: func(c *command) ([]live.NewEvent, []live.Problem) {
			var a CreateArgs
			_ = json.Unmarshal(c.Args, &a)
			if !live.ValidBranchName(a.Name) {
				return nil, problem("", "name", fmt.Sprintf("%q is not a branch name", a.Name), "use lower-case letters, digits and -, not main")
			}
			if c.o.isApp() && a.Name == VendorName {
				return nil, problem("branch_reserved", "name", fmt.Sprintf("%s is the branch the app's own versions are kept on", VendorName), "choose another name")
			}
			if c.has {
				return nil, problem("branch_exists", "name", fmt.Sprintf("the %s has a branch %q already", c.o.who(a.App), a.Name), "choose another name")
			}
			from := a.From
			if from == "" {
				from = live.Main
			}
			var head string
			var events []live.NewEvent
			if from == live.Main {
				var problems []live.Problem
				if head, events, problems = c.startMain(a.App); problems != nil {
					return nil, problems
				}
			} else {
				var base Record
				if ok, err := c.read(Projector, branchTarget(a.App, from), &base); err != nil || !ok {
					return nil, problem("branch_not_found", "from", fmt.Sprintf("the %s has no branch %q", c.o.who(a.App), from), "")
				}
				head = base.Head
			}
			if a.At != "" {
				var at Commit
				if ok, err := c.read(CommitProjector, live.Target{Area: live.AreaDefinitions, Type: CommitType, ID: a.At}, &at); err != nil || !ok || at.App != a.App {
					return nil, problem("commit_not_found", "at", fmt.Sprintf("the %s has no commit %q", c.o.who(a.App), a.At), "")
				}
				if a.Changes && head != at.ID {
					return nil, problem("", "changes", "what was not committed goes along from the last commit alone", "leave at out")
				}
				head = at.ID
			}
			origin := a.Origin
			if origin == "" {
				origin = OriginManual
			}
			rec := Record{App: a.App, Name: a.Name, Title: a.Title, Base: Base{Branch: from, Commit: head}, Status: StatusOpen, Origin: origin, Requirements: a.Requirements, Chat: a.Chat, Head: head}
			if a.Changes && len(events) == 0 {
				moved, problems := c.move(live.Branch{App: a.App, Name: from}, live.Branch{App: a.App, Name: a.Name}, head)
				if problems != nil {
					return nil, problems
				}
				events = moved
				if c.o.Cleared != nil {
					if problems := c.o.Cleared(c.Decision, c.o.id(a.App), from); problems != nil {
						return nil, problems
					}
				}
			}
			return append(events, live.NewEvent{Type: EventCreated, Data: rec}), nil
		},
	}, {
		id: "app.branch.abandon", title: "Abandon an app branch", events: []string{EventAbandoned},
		description: "Abandons a branch: it can no longer be changed, and is kept, with its commits, for the history.",
		args:        `{"type":"object","properties":{"app":{"type":"string","description":"The app's id"},"branch":{"type":"string","description":"The branch's name"}},"required":["app","branch"]}`,
		example:     `{"app":"tasks","branch":"refund-limits"}`,
		target: func(raw json.RawMessage) string {
			app, name := appBranchOf(raw)
			return KeyOf(app, name)
		},
		decide: func(c *command) ([]live.NewEvent, []live.Problem) {
			switch {
			case !c.has:
				return nil, problem("branch_not_found", "branch", "there is no such branch", "")
			case c.rec.Name == live.Main:
				return nil, problem("", "branch", "main is never abandoned", "")
			case c.rec.Origin == OriginVendor:
				return nil, vendorOnly(c.rec.Name)
			case c.rec.Status != StatusOpen:
				return nil, problem("branch_closed", "branch", fmt.Sprintf("the branch is %s", c.rec.Status), "")
			}
			return []live.NewEvent{{Type: EventAbandoned, Data: map[string]any{}}}, nil
		},
	}, {
		id: "app.commit", title: "Commit an app branch", events: []string{EventCreated, EventCommitted, EventMergeDone, EventMerged},
		description: "Commits what a branch (main by default) changed since its last commit: an immutable record of those parts as they are now, linked to the last commit, which becomes the branch's head. expectedHead is the head the sender saw: when someone committed since, it is refused with app_head_moved, and the sender reviews and commits again.",
		args:        `{"type":"object","properties":{"app":{"type":"string","description":"The app's id"},"branch":{"type":"string","description":"The branch; main when left out"},"message":{"type":"string","description":"What the commit changes, in a sentence"},"expectedHead":{"type":"string","description":"The head commit the sender saw (app.branches)"},"merge":{"type":"string","description":"A landed merge into this branch (app.merge.complete): the commit records the source's head as its second parent and marks the source merged"}},"required":["app","message"]}`,
		example:     `{"app":"tasks","branch":"refund-limits","message":"Adds a refund limit to orders"}`,
		target: func(raw json.RawMessage) string {
			app, name := appBranchOf(raw)
			return KeyOf(app, name)
		},
		decide: func(c *command) ([]live.NewEvent, []live.Problem) {
			var a CommitArgs
			_ = json.Unmarshal(c.Args, &a)
			name := a.Branch
			if name == "" {
				name = live.Main
			}
			if strings.TrimSpace(a.Message) == "" {
				return nil, problem("", "message", "a commit needs a message", "say in a sentence what it changes")
			}
			var events []live.NewEvent
			rec := c.rec
			if !c.has {
				if name != live.Main {
					return nil, problem("branch_not_found", "branch", fmt.Sprintf("the %s has no branch %q", c.o.who(a.App), name), "")
				}
				var draft json.RawMessage
				if ok, err := c.read(c.o.Projector, live.Target{Area: live.AreaDefinitions, Type: c.o.Type, ID: c.o.id(a.App)}, &draft); err != nil || !ok || !c.o.isApp() && diff.Definition(c.o.Type, draft) == nil {
					return nil, problem(c.o.ID+"_not_found", c.o.ID, fmt.Sprintf("there is no %s %q", c.o.ID, c.o.id(a.App)), "")
				}
				rec = Record{App: a.App, Name: live.Main, Status: StatusOpen, Origin: OriginManual}
				events = append(events, live.NewEvent{Type: EventCreated, Data: rec})
			}
			if rec.Status != StatusOpen {
				return nil, problem("branch_closed", "branch", fmt.Sprintf("the branch is %s", rec.Status), "")
			}
			if rec.served() {
				return nil, vendorOnly(rec.Name)
			}
			if a.ExpectedHead != "" && a.ExpectedHead != rec.Head {
				return nil, problem(c.o.ID+"_head_moved", "expectedHead", fmt.Sprintf("the branch's head is %s now, not %s: someone committed since", rec.Head, a.ExpectedHead), "review what changed and commit again with the new head")
			}
			if c.o.Keeps != nil {
				if problems := c.o.Keeps(c.Decision, c.o.id(a.App), name, a.Merge); problems != nil {
					return nil, problems
				}
			}
			parts, err := c.r.Changes(c.Context(), c.Principal.TenantID, live.Branch{App: a.App, Name: name}, rec.Head)
			if err != nil {
				return nil, problem("", "", err.Error(), "")
			}
			// What an update landed is committed as that update, whoever
			// commits first (forge 97a-1)
			if a.Merge == "" && c.o.isApp() && name == live.Main {
				landed, err := c.r.landedUpdate(c.Context(), c.Principal.TenantID, a.App)
				if err != nil {
					return nil, problem("", "", err.Error(), "")
				}
				if landed != "" && c.Principal.Kind == features.PrincipalService {
					return nil, problem("app_uncommitted", "branch", "an update has just landed and is not committed yet", "commit it first")
				}
				a.Merge = landed
			}
			// A merge whose conflicts all went the branch's own way changes
			// nothing, and still joins the two histories (forge 393g)
			if len(parts) == 0 && a.Merge == "" {
				return nil, problem("nothing_to_commit", "branch", "the branch has no changes since its last commit", "")
			}
			// Each part's structured diff against the head, kept on the commit
			pd, err := c.r.Structured(c.Context(), c.Principal.TenantID, rec.Head, parts)
			if err != nil {
				return nil, problem("", "", err.Error(), "")
			}
			structured, _ := json.Marshal(pd)
			id := newCommitID(a.App)
			var mergeParent string
			var approvals []Approval
			var after []live.NewEvent
			if a.Merge != "" {
				var m Merge
				if ok, err := c.read(MergeProjector, mergeTarget(a.Merge), &m); err != nil || !ok || m.App != a.App || m.Target != name {
					return nil, problem("merge_not_found", "merge", fmt.Sprintf("there is no merge %q into %s", a.Merge, name), "")
				}
				if m.Status != MergeLanded {
					return nil, problem("merge_"+m.Status, "merge", fmt.Sprintf("the merge is %s, not landed", m.Status), fmt.Sprintf("land it with %s.merge.complete", c.o.ID))
				}
				mergeParent = m.SourceHead
				// The merge was approved for what it lands, so its commit is too
				approvals = m.Approvals
				mt := mergeTarget(m.ID)
				after = append(after, live.NewEvent{Type: EventMergeDone, Target: &mt, Data: map[string]string{"commit": id}})
				if m.Source != live.Main && !m.Vendor {
					st := branchTarget(a.App, m.Source)
					after = append(after, live.NewEvent{Type: EventMerged, Target: &st, Data: map[string]string{"app": a.App, "branch": m.Source, "into": name, "commit": id}})
				}
			}
			// Its semantic diff is a job, enqueued if the commit is stored; what
			// an update commits (forge 97a-1) costs the tenant no model call
			if c.o.isApp() && c.Principal.Kind != features.PrincipalService && c.r.semantic() {
				if err := c.r.deps().Outbox(c.ServiceArgs, live.AreaDefinitions); err != nil {
					return nil, problem("", "", err.Error(), "")
				}
				inputs, _ := json.Marshal(map[string]any{"commit": id, "app": a.App, "message": strings.TrimSpace(a.Message), "structured": pd})
				c.Enqueue(live.Job{ID: "app-diff-" + id, Graph: SemanticDiffGraph, Inputs: inputs, As: c.Principal.Ref()})
			}
			ct := live.Target{Area: live.AreaDefinitions, Type: CommitType, ID: id}
			made := Commit{ID: id, App: a.App, Branch: name, Parent: rec.Head, MergeParent: mergeParent, Parts: parts, Message: strings.TrimSpace(a.Message), Structured: structured, Approvals: approvals}
			if c.o.Committed != nil {
				if problems := c.o.Committed(c.Decision, c.o.id(a.App), made); problems != nil {
					return nil, problems
				}
			}
			return append(append(events,
				live.NewEvent{Type: EventCreated, Target: &ct, Data: made},
				live.NewEvent{Type: EventCommitted, Data: map[string]string{"commit": id}}), after...), nil
		},
	}, {
		id: "app.branch.revert", title: "Take a commit back on a branch", events: []string{live.EventBranched},
		description: "On a branch made from a commit of main (app.branch.create with at), puts every part that commit changed back as the commit before it had it, so that committing and merging the branch takes that one commit back and keeps what came after it. A part the commit made is left, unused, but for a copy of a shared prefab, which is that prefab again.",
		args:        `{"type":"object","properties":{"app":{"type":"string","description":"The app's id"},"branch":{"type":"string","description":"The branch, whose head is the commit"},"commit":{"type":"string","description":"The commit taken back"}},"required":["app","branch","commit"]}`,
		example:     `{"app":"tasks","branch":"back-1","commit":"tasks-c42"}`,
		target: func(raw json.RawMessage) string {
			app, name := appBranchOf(raw)
			return KeyOf(app, name)
		},
		decide: revert,
	}, {
		id: "app.discard", title: "Discard a part's changes", events: []string{live.EventBranched},
		description: "Discards what a branch (main by default) changed in one part since its last commit: the part goes back to its state at the head, or, on a branch, to its base's when the branch never committed it, and a part made since is removed.",
		args:        `{"type":"object","properties":{"app":{"type":"string","description":"The app's id"},"branch":{"type":"string","description":"The branch; main when left out"},"type":{"type":"string","description":"The part's type: app, prefab, graph, entity, or another kind of part the app owns"},"id":{"type":"string","description":"The part's id"}},"required":["app","type","id"]}`,
		example:     `{"app":"tasks","branch":"refund-limits","type":"prefab","id":"orderRow"}`,
		target: func(raw json.RawMessage) string {
			app, name := appBranchOf(raw)
			return KeyOf(app, name)
		},
		decide: func(c *command) ([]live.NewEvent, []live.Problem) {
			var a DiscardArgs
			_ = json.Unmarshal(c.Args, &a)
			name := a.Branch
			if name == "" {
				name = live.Main
			}
			if !c.has || c.rec.Head == "" {
				return nil, problem("nothing_to_discard", "branch", "the branch has no commit to go back to", "commit it first")
			}
			if c.rec.Status != StatusOpen {
				return nil, problem("branch_closed", "branch", fmt.Sprintf("the branch is %s", c.rec.Status), "")
			}
			if c.rec.served() {
				return nil, vendorOnly(c.rec.Name)
			}
			if !live.ValidToken(a.ID) {
				return nil, problem("", "id", fmt.Sprintf("%q is not a part id", a.ID), "")
			}
			b := live.Branch{App: a.App, Name: name}
			if !c.o.holds(c.r.reg, a.Type) {
				return nil, problem("", "type", fmt.Sprintf("the %s's branches hold no parts of type %q", c.o.ID, a.Type), "")
			}
			part := live.Target{Area: live.AreaDefinitions, Type: a.Type, ID: a.ID}
			draft := part.OnBranch(b)
			ref, ok, err := c.r.refAt(c.Context(), c.Principal.TenantID, c.rec.Head, a.Type, a.ID)
			if err != nil {
				return nil, problem("", "", err.Error(), "")
			}
			data := live.Branched{}
			if ok && !ref.Removed && ref.Target == draft.ID {
				v, err := c.r.at(c.Context(), c.Principal.TenantID, live.Target{Area: live.AreaDefinitions, Type: a.Type, ID: ref.Target}, ref.Seq)
				if err != nil {
					return nil, problem("", "", err.Error(), "")
				}
				data = live.Branched{From: ref.Seq, State: v}
			} else if b.IsMain() && !ok {
				return nil, problem("", "id", fmt.Sprintf("%s %s was made since the last commit", a.Type, a.ID), "delete it with its own command")
			}
			return []live.NewEvent{{Type: live.EventBranched, Target: &draft, Data: data}}, nil
		},
	}}
}

// Contribute registers the branches' projectors, commands, queries and
// the live.branching hook; deps returns their dependencies once made.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	r := newReader(reg, deps)
	live.Projectors.Register(reg, live.Projector{
		Descriptor: extensions.Descriptor{ID: Projector, Source: "apps"}, Title: "App branches",
		Description: "Each app's branches, keyed appBranch.<app>_<name> (main once committed): {app, name, title, base: {branch, commit}, status, origin, requirements, head, commits, mergedInto, createdBy, createdAt, updatedAt}",
		Area:        live.AreaDefinitions, Types: []string{TargetType}, Fold: foldBranch,
	})
	live.Projectors.Register(reg, live.Projector{
		Descriptor: extensions.Descriptor{ID: CommitProjector, Source: "apps"}, Title: "App commits",
		Description: "Every commit of an app's branches, keyed appCommit.<app>-c<n>: {id, app, branch, parent, mergeParent, parts: [{type, id, target, seq, removed}], message, author, createdAt, structured, semantic, approvals}",
		Area:        live.AreaDefinitions, Types: []string{CommitType}, Fold: foldCommit,
	})
	live.Branchings.Register(reg, live.Branching{Descriptor: extensions.Descriptor{ID: "apps", Source: "apps"}, Base: r.Base, Bases: r.Bases, Check: r.Check})
	contributeOwner(reg, r, appOwner)
	contributeReview(reg)
	contributeMergeProjector(reg)
	contributeVendor(reg, r)
	contributeStage(reg, r)
}

// ContributeOwner gives something other than apps branches: o on the
// apps.branchOwner point, and the commands and queries it has words for.
func ContributeOwner(reg *extensions.Registry, o Owner, deps func() Deps) {
	Owners.Register(reg, o)
	contributeOwner(reg, newReader(reg, deps), o)
}

// contributeOwner registers the commands and queries of one kind of owner.
func contributeOwner(reg *extensions.Registry, r *reader, o Owner) {
	for _, s := range specs() {
		if !o.isApp() {
			text, ok := o.Commands[strings.TrimPrefix(s.id, "app.")]
			if !ok {
				continue
			}
			s.id = o.ID + strings.TrimPrefix(s.id, "app")
			s.title, s.description, s.args, s.example = text.Title, text.Description, text.Args, text.Example
		}
		live.Commands.Register(reg, live.Command{
			Descriptor: extensions.Descriptor{ID: s.id, Source: o.Source}, Title: s.title, Description: s.description,
			Args: json.RawMessage(s.args), Examples: []json.RawMessage{json.RawMessage(s.example)}, Events: s.events,
			Area: live.AreaDefinitions, TargetType: TargetType, Projection: Projector, Action: o.Write, NoBranch: true,
			NewTargetFor: func(_ features.ServiceArgs, raw json.RawMessage) string { return s.target(o.named(raw)) },
			Resource: func(p features.Principal, t live.Target) string {
				app, _ := SplitKey(t.ID)
				return o.resource(p, app)
			},
			Decide: func(d live.Decision) ([]live.NewEvent, []live.Problem) {
				d.Args = o.named(d.Args)
				app, name := appBranchOf(d.Args)
				if !live.ValidToken(app) || !o.has(reg, app) {
					return nil, problem("", o.ID, fmt.Sprintf("%q is not %s id", o.id(app), aOr(o.ID)), "")
				}
				if name == "" {
					name = live.Main
				}
				if d.Target.ID != KeyOf(app, name) {
					return nil, problem("", "target", fmt.Sprintf("the target is %s, not the branch %s of %s", d.Target.ID, name, app), "leave the target out")
				}
				c := &command{Decision: d, o: o, r: r}
				if d.State != nil {
					if err := json.Unmarshal(d.State, &c.rec); err != nil {
						return nil, problem("", "", err.Error(), "")
					}
					c.has = true
				}
				events, problems := s.decide(c)
				if problems != nil {
					return nil, problems
				}
				d.NoUndo(app, "branches and commits are kept for the history")
				return events, nil
			},
		})
	}
	contributeQueries(reg, r, o)
	contributeMerge(reg, r, o)
}

// aOr is a noun with its article.
func aOr(noun string) string {
	if strings.ContainsAny(noun[:1], "aeiou") {
		return "an " + noun
	}
	return "a " + noun
}

// PartAt is a part's state at a commit, for the features that publish,
// diff and merge commits.
func PartAt(reg *extensions.Registry, deps func() Deps) func(args features.ServiceArgs, commit string, t live.Target) (live.Projected, bool, error) {
	r := newReader(reg, deps)
	return func(args features.ServiceArgs, commit string, t live.Target) (live.Projected, bool, error) {
		return r.PartAt(args.Context(), args.Principal.TenantID, commit, t)
	}
}

// ChangesOf is what a branch changed since its head, for tools and tests.
func ChangesOf(reg *extensions.Registry, deps func() Deps) func(args features.ServiceArgs, b live.Branch, head string) ([]PartRef, error) {
	r := newReader(reg, deps)
	return func(args features.ServiceArgs, b live.Branch, head string) ([]PartRef, error) {
		return r.Changes(args.Context(), args.Principal.TenantID, b, head)
	}
}

// DraftsOf are an app's parts as branch b has them drafted: on main, the
// manifest and every part the app owns.
func DraftsOf(reg *extensions.Registry, deps func() Deps) func(args features.ServiceArgs, b live.Branch) ([]Draft, error) {
	r := newReader(reg, deps)
	return func(args features.ServiceArgs, b live.Branch) ([]Draft, error) {
		return r.drafts(args.Context(), args.Principal.TenantID, b)
	}
}

// StatesOf are every part's state at a commit, for the features that write
// a commit elsewhere (forge 393g).
func StatesOf(reg *extensions.Registry, deps func() Deps) func(args features.ServiceArgs, commit string) ([]Draft, error) {
	r := newReader(reg, deps)
	return func(args features.ServiceArgs, commit string) ([]Draft, error) {
		ctx, tenant := args.Context(), args.Principal.TenantID
		parts, err := r.partsAt(ctx, tenant, commit)
		if err != nil {
			return nil, err
		}
		out := make([]Draft, 0, len(parts))
		for _, key := range slices.Sorted(maps.Keys(parts)) {
			p := parts[key]
			v, err := r.at(ctx, tenant, live.Target{Area: live.AreaDefinitions, Type: p.Type, ID: p.Target}, p.Seq)
			if err != nil {
				return nil, err
			}
			if v != nil {
				out = append(out, Draft{PartRef: p, Value: v})
			}
		}
		return out, nil
	}
}
