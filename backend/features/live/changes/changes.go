// Package changes lets a client see what commands would do before they are
// sent, and then commit exactly that (forge 77b-1, documentation/Live.md ›
// Changed in forge 77b-1): change.preview decides them without committing
// and keeps the result for half an hour; change.apply commits a kept
// preview, only if deciding it again gives the same events from the same
// state.
package changes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/nats-io/nats.go/jetstream"
)

var log = logging.In("changes")

// Keep is how long a preview can be applied.
const Keep = 30 * time.Minute

// Error codes a caller may act on.
const (
	CodeStale      = "preview_stale"          // something moved since: preview again
	CodeEnded      = "preview_ended"          // no such preview of this account in this tenant
	CodeSummary    = "summary_changed"        // the summary is not the preview's, word for word
	CodeAreas      = "mixed_areas"            // commands of several areas cannot commit as one
	CodeSecret     = "carries_secrets"        // a command whose arguments may be secret
	CodeInternal   = "internal_command"       // one only the server sends
	CodeFinal      = "cannot_be_taken_back"   // not marked irreversible
	CodeRepeatable = "different_each_time"    // it decides something else each time
	CodeTooLarge   = "preview_too_large"      // too much to keep: split it
	CodeRoot       = "root_tenant"            // never the Infrastructure tenant
	maxShown       = 200                      // the changes an answer lists
	maxCommands    = 1000                     // the commands one preview takes
	finalWords     = "cannot be taken back"   // in the summary of an irreversible change
	outsideWords   = "may send something out" // in the summary when something may leave Axiom
)

// Deps are what previews need, made after the registry.
type Deps struct {
	Bus     *bus.Bus
	Records data.Deps
	Reg     *extensions.Registry
	// JetStream is a tenant's, for the kept previews.
	JetStream func(ctx context.Context, tenant uint64) (jetstream.JetStream, error)
	// TenantName names the tenant a summary begins with.
	TenantName func(ctx context.Context, tenant uint64) string
	// Areas are the areas whose things are kept elsewhere than in
	// projections, such as Chronicles (forge 77g-6), which say themselves
	// what a change is and how it is taken back.
	Areas map[live.Area]Area
}

// Area is an area whose things are not in projections.
type Area struct {
	Name string // what its commands change, in a sentence: Chronicles
	// Items are what a plan's events make, change and delete, or why they
	// cannot be made as one.
	Items func(args features.ServiceArgs, events []bus.PlannedEvent) ([]Item, []live.Problem)
	// Made waits until a commit's events, the last at seq, have been
	// written, and says what was not.
	Made func(args features.ServiceArgs, events []bus.PlannedEvent, seq uint64) error
	// Back are the commands that put back what a commit's events did, or
	// why they cannot be.
	Back func(args features.ServiceArgs, events []live.Event) ([]live.Op, []live.Problem, error)
}

// Command is one command to preview.
type Command struct {
	Command string          `json:"command"`
	Target  string          `json:"target,omitempty"`
	Args    json.RawMessage `json:"args,omitempty"`
}

// PreviewArgs are change.preview's.
type PreviewArgs struct {
	Title    string    `json:"title"`
	Commands []Command `json:"commands"`
	// Irreversible allows commands that nothing takes back, such as
	// publishing an app; without it they are refused.
	Irreversible bool `json:"irreversible,omitempty"`
	// Actor is who asks for the user, kept on the events (claude-code).
	Actor string `json:"actor,omitempty"`
}

// Preview is what the commands would do.
type Preview struct {
	// Status is ready (it can be applied), nothing (the commands change
	// nothing) or refused (Problems say why).
	Status  string    `json:"status"`
	ID      string    `json:"preview,omitempty"`
	Tenant  string    `json:"tenant"`
	Title   string    `json:"title,omitempty"`
	Summary string    `json:"summary,omitempty"`
	EndsAt  time.Time `json:"endsAt,omitzero"`
	Changes []Item    `json:"changes,omitempty"`
	// More is how many changes Changes leaves out; the summary counts them.
	More int `json:"more,omitempty"`
	// Follows is what starts by itself once it is applied.
	Follows []Follow `json:"follows,omitempty"`
	// TakesBack is the request it takes back, and Stays what that leaves
	// as it is (forge 77b-2).
	TakesBack string   `json:"takesBack,omitempty"`
	Stays     []string `json:"staysDone,omitempty"`
	// Final are the commands nothing takes back, and why.
	Final    []string       `json:"cannotBeTakenBack,omitempty"`
	Problems []live.Problem `json:"problems,omitempty"`
}

// ApplyArgs are change.apply's: nothing else, so a change is made only as
// it was previewed.
type ApplyArgs struct {
	Preview string `json:"preview"`
	Summary string `json:"summary"`
}

// Applied is a preview's commit.
type Applied struct {
	Request string `json:"request"` // the request its events carry
	Seq     uint64 `json:"seq,string"`
	Summary string `json:"summary"`
	Title   string `json:"title,omitempty"`
	// Already is set when it had been applied before: nothing was done
	// again.
	Already bool `json:"already,omitempty"`
}

func refused(tenant string, a PreviewArgs, problems ...live.Problem) Preview {
	for i := range problems {
		problems[i].Path = strings.Replace(problems[i].Path, "ops.", "commands.", 1)
	}
	return Preview{Status: "refused", Tenant: tenant, Title: a.Title, Problems: problems}
}

func at(i int, code, message, fix string) live.Problem {
	return live.Problem{Code: code, Path: fmt.Sprintf("commands.%d", i), Message: message, Fix: fix}
}

// check refuses what no preview may hold, before anything is decided: a
// command that keeps secrets would store them even in a trial.
func check(args features.ServiceArgs, deps Deps, a PreviewArgs) []live.Problem {
	if len(a.Commands) == 0 {
		return []live.Problem{{Path: "commands", Message: "name at least one command"}}
	}
	if len(a.Commands) > maxCommands {
		return []live.Problem{{Code: CodeTooLarge, Path: "commands", Message: fmt.Sprintf("a preview takes at most %d commands, not %d", maxCommands, len(a.Commands)), Fix: "split them into several previews"}}
	}
	var problems []live.Problem
	areas := map[live.Area][]string{}
	var order []live.Area
	for i, c := range a.Commands {
		cmd, ok := deps.Bus.CommandFor(args, c.Command)
		switch {
		case !ok:
			problems = append(problems, at(i, "unknown_command", fmt.Sprintf("there is no command %q in this tenant", c.Command), "change.commands lists them"))
			continue
		case cmd.Seal != nil:
			problems = append(problems, at(i, CodeSecret, fmt.Sprintf("%s may carry a secret, which must not pass through here", c.Command), "a person does this in Axiom"))
		case cmd.Internal || cmd.NoTool:
			problems = append(problems, at(i, CodeInternal, fmt.Sprintf("%s is not a command to send this way", c.Command), ""))
		}
		if _, ok := areas[cmd.Area]; !ok {
			order = append(order, cmd.Area)
		}
		areas[cmd.Area] = append(areas[cmd.Area], fmt.Sprint(i))
	}
	if len(order) > 1 && len(problems) == 0 {
		var parts []string
		for _, area := range order {
			parts = append(parts, fmt.Sprintf("%s (commands %s)", deps.areaName(area), strings.Join(areas[area], ", ")))
		}
		problems = append(problems, live.Problem{Code: CodeAreas, Path: "commands", Message: "these commands cannot be applied as one, since they change " + strings.Join(parts, " and "),
			Fix: "preview and apply each part by itself, definitions before the records that need them"})
	}
	return problems
}

func (d Deps) areaName(a live.Area) string {
	if own, ok := d.Areas[a]; ok {
		return own.Name
	}
	switch a {
	case live.AreaDefinitions:
		return "definitions"
	case live.AreaRecords:
		return "records"
	}
	if app, ok := strings.CutPrefix(string(a), "app_"); ok {
		return "the " + app + " app's own data"
	}
	return "the " + string(a) + " area"
}

func opsOf(a PreviewArgs) []live.Op {
	out := make([]live.Op, len(a.Commands))
	for i, c := range a.Commands {
		out[i] = live.Op{Command: c.Command, Target: c.Target, Args: c.Args}
	}
	return out
}

// barred refuses the Infrastructure tenant, whose records run the
// deployment.
func barred(args features.ServiceArgs) *features.ServiceResponse {
	if args.Principal.TenantID == features.RootTenantID {
		return args.Fail(http.StatusForbidden, log.Code(CodeRoot).New("the Infrastructure tenant is not changed this way; a person does it in Axiom"))
	}
	return nil
}

func (d Deps) tenant(args features.ServiceArgs) string {
	if args.Principal.TenantID == features.GlobalTenantID {
		return "Axiom's global space, seen by every tenant" // forge 77b-3
	}
	if d.TenantName != nil {
		if n := oneLine(d.TenantName(args.Context(), args.Principal.TenantID), 60); n != "" {
			return n
		}
	}
	return fmt.Sprintf("tenant %d", args.Principal.TenantID)
}

// Show decides the commands and keeps what they would do.
func Show(args features.ServiceArgs, deps Deps, a PreviewArgs) (Preview, *features.ServiceResponse) {
	if fail := barred(args); fail != nil {
		return Preview{}, fail
	}
	tenant := deps.tenant(args)
	if problems := check(args, deps, a); len(problems) > 0 {
		return refused(tenant, a, problems...), nil
	}
	list := opsOf(a)
	// An app's command that makes something takes its new id as the target,
	// which a person's page makes; here it is made for a command naming none
	fresh := map[int]bool{}
	for i := range list {
		if cmd, _ := deps.Bus.CommandFor(args, list[i].Command); list[i].Target == "" && cmd.NewTarget == nil && cmd.NewTargetFor == nil {
			list[i].Target, fresh[i] = strconv.FormatUint(features.NewTSID(), 10), true
		}
	}
	return prepare(args, deps, a, list, fresh, nil)
}

// taking is what a preview takes back, nil when it takes back nothing.
type taking struct {
	of    record // the change
	app   string // the app and branch its definitions were changed for
	on    string
	stays []string
}

// prepare works out what the ops would do, and keeps it. fresh are those
// whose target was made for them.
func prepare(args features.ServiceArgs, deps Deps, a PreviewArgs, list []live.Op, fresh map[int]bool, back *taking) (Preview, *features.ServiceResponse) {
	tenant := deps.tenant(args)
	started := time.Now()
	id := newID()
	kept := kept{User: args.Principal.UserID, Title: a.Title, Actor: a.Actor, At: started}
	if back != nil {
		kept.TakesBack, kept.App, kept.Branch = back.of.Request, back.app, back.on
	}
	r := kept.request(args, "chg-"+id)
	if noteOps(args, deps, list) {
		return Preview{}, live.ClosedToAI(args)
	}
	plan, res := deps.Bus.Plan(r, list) // it names the targets of commands that make theirs
	if res.Common.Code >= 300 {
		if len(res.Problems) > 0 {
			var i int
			if _, err := fmt.Sscanf(res.Problems[0].Path, "ops.%d", &i); err == nil && fresh[i] {
				res.Problems = append(res.Problems, at(i, "", fmt.Sprintf("%s was taken to make something new, since it names no target", list[i].Command), "if it changes something that exists, give that thing's id as target"))
			}
			return refused(tenant, a, res.Problems...), nil
		}
		return Preview{}, &res.Common
	}
	if notePlan(args, deps, plan) {
		return Preview{}, live.ClosedToAI(args)
	}
	if len(plan.Events) == 0 {
		return Preview{Status: "nothing", Tenant: tenant, Title: a.Title, Summary: fmt.Sprintf("In %s: changes nothing", tenant)}, nil
	}
	p := Preview{Status: "ready", ID: id, Tenant: tenant, Title: a.Title}
	for _, e := range plan.Events {
		if e.Logged != nil && e.Logged.Irreversible != "" {
			p.Final = append(p.Final, fmt.Sprintf("%s: %s", e.Command, e.Logged.Irreversible))
			if !a.Irreversible {
				return refused(tenant, a, at(e.Op, CodeFinal, fmt.Sprintf("%s cannot be taken back: %s", e.Command, e.Logged.Irreversible), "if the person wants that, preview again with irreversible: true")), nil
			}
		}
	}
	// A second trial shows what differs each time, such as a random token:
	// that part cannot be held to
	again, res := deps.Bus.Plan(r, list)
	if res.Common.Code >= 300 {
		return refused(tenant, a, live.Problem{Code: CodeStale, Message: "it changed while it was being worked out", Fix: "preview it again"}), nil
	}
	kept.Ops, kept.Events, kept.Read, kept.Until = list, plan.Events, moved(plan.Read), time.Now()
	loose, ok := kept.loosen(again.Events)
	if !ok {
		return refused(tenant, a, live.Problem{Code: CodeRepeatable, Message: "these commands decide something else each time, so they cannot be held to a preview", Fix: "a person does this in Axiom"}), nil
	}
	kept.Loose = loose
	d := &describer{args: args, deps: deps, plan: plan, ops: list, back: back != nil}
	items := d.items()
	if own, ok := deps.Areas[plan.Area]; ok {
		var problems []live.Problem
		if items, problems = own.Items(args, plan.Events); len(problems) > 0 {
			return refused(tenant, a, problems...), nil
		}
	}
	p.Follows = d.follows()
	kept.Final = p.Final
	for _, f := range p.Follows {
		for _, o := range f.Outside {
			if s := f.Title + ": " + o; !slices.Contains(kept.Outside, s) {
				kept.Outside = append(kept.Outside, s)
			}
		}
	}
	p.Summary = summarize(tenant, items, p.Follows, len(p.Final) > 0)
	if back != nil {
		p.TakesBack, p.Stays = back.of.Request, back.stays
		pointing := d.pointing(items)
		p.Stays = append(p.Stays, pointing...)
		p.Summary = fmt.Sprintf("In %s: takes back \"%s\": %s", tenant, strings.ReplaceAll(back.of.name(), `"`, "'"), strings.TrimPrefix(p.Summary, "In "+tenant+": "))
		if len(pointing) > 0 {
			p.Summary += "; leaves " + strings.Join(pointing, ", ")
		}
	}
	if len(items) > maxShown {
		p.More = len(items) - maxShown
		items = items[:maxShown]
	}
	p.Changes = items
	kept.Summary = p.Summary
	if notePlan(args, deps, plan) { // what describing it read
		return Preview{}, live.ClosedToAI(args)
	}
	if err := deps.put(args, id, kept); err != nil {
		if errors.Is(err, errTooLarge) {
			return refused(tenant, a, live.Problem{Code: CodeTooLarge, Message: "that is too much for one preview", Fix: "split it into several"}), nil
		}
		return Preview{}, args.Fail(http.StatusInternalServerError, log.Wrapf(err, "cannot keep the preview"))
	}
	p.EndsAt = time.Now().Add(Keep).UTC().Truncate(time.Second)
	return p, nil
}

// Apply commits a kept preview. A second apply, from this process or
// another, answers with the first one's commit.
func Apply(args features.ServiceArgs, deps Deps, a ApplyArgs) (Applied, *features.ServiceResponse) {
	if fail := barred(args); fail != nil {
		return Applied{}, fail
	}
	k, ok, err := deps.get(args, a.Preview)
	if err != nil {
		return Applied{}, args.Fail(http.StatusInternalServerError, log.Wrapf(err, "cannot read the preview"))
	}
	if !ok {
		return Applied{}, args.Fail(http.StatusNotFound, log.Code(CodeEnded).New("there is no such preview of yours in this tenant; one lasts 30 minutes. Preview the change again"))
	}
	if a.Summary != k.Summary {
		return Applied{}, args.Fail(http.StatusUnprocessableEntity, log.Code(CodeSummary).New("the summary is not the preview's. Give the preview's summary word for word, so that the person approving sees what it does"))
	}
	request := "chg-" + a.Preview
	if k.Applied != 0 {
		return Applied{Request: request, Seq: k.Applied, Summary: k.Summary, Title: k.Title, Already: true}, nil
	}
	done := func(seq uint64, already bool) (Applied, *features.ServiceResponse) {
		if err := deps.note(args, a.Preview, k.record(request, seq)); err != nil {
			log.Warn(args.Context(), "cannot note that the change was made: %v", err) // the list looks on the stream
		}
		k.Applied = seq
		if err := deps.put(args, a.Preview, k); err != nil {
			// The stream has it all the same: a second apply finds it there
			log.Warn(args.Context(), "cannot note that the preview was applied: %v", err)
		}
		if fail := deps.written(args, k, seq); fail != nil {
			return Applied{}, fail
		}
		return Applied{Request: request, Seq: seq, Summary: k.Summary, Title: k.Title, Already: already}, nil
	}
	if noteOps(args, deps, k.Ops) {
		return Applied{}, live.ClosedToAI(args) // closed since the preview
	}
	// Noted before it is done, so that it can be taken back whatever
	// happens to this process meanwhile
	if err := deps.keepSent(args, a.Preview, k); err != nil {
		return Applied{}, args.Fail(http.StatusInternalServerError, log.Wrapf(err, "cannot note the change's commands"))
	}
	if err := deps.note(args, a.Preview, k.record(request, 0)); err != nil {
		return Applied{}, args.Fail(http.StatusInternalServerError, log.Wrapf(err, "cannot note the change"))
	}
	list := append([]live.Op{}, k.Ops...)
	now := time.Now()
	res := deps.Bus.TransactIf(k.request(args, request), list, func(p bus.Plan) *live.Problem {
		if notePlan(args, deps, p) {
			return &live.Problem{Code: live.CodeClosedToAI, Message: dataclass.ErrClosed.Error()}
		}
		if why := k.differs(p, now); why != "" {
			return &live.Problem{Code: CodeStale, Message: "nothing was changed: " + why + " since the preview", Fix: "preview it again"}
		}
		return nil
	})
	if res.Common.Code < 300 {
		return done(res.Seq, false)
	}
	// Another try of the same preview may have won: its request is on the
	// subjects of a target it changes
	mark := k.mark()
	if seq, found, err := deps.Bus.FindCommit(args.Context(), args.Principal.TenantID, mark, k.Read[mark.Key()], request); err == nil && found {
		return done(seq, true)
	}
	if len(res.Problems) == 0 {
		return Applied{}, &res.Common
	}
	p := res.Problems[0]
	if p.Code != CodeStale {
		// What was accepted then is refused now: it moved
		p = live.Problem{Code: CodeStale, Message: "nothing was changed: it is refused now, " + p.Message}
	}
	return Applied{}, args.Fail(http.StatusConflict, log.Code(CodeStale).Errorf("%s. Preview it again", strings.TrimSuffix(p.Message, ".")))
}

// written waits until what a commit changes outside the projections has
// been written.
func (d Deps) written(args features.ServiceArgs, k kept, seq uint64) *features.ServiceResponse {
	own, ok := d.Areas[k.mark().Area]
	if !ok {
		return nil
	}
	if err := own.Made(args, k.Events, seq); err != nil {
		return args.Fail(http.StatusConflict, log.Wrap(err))
	}
	return nil
}

// call is a live call that answers with one result event.
func call[A, R any](reg *extensions.Registry, deps func() Deps, id, title, description string, run func(features.ServiceArgs, Deps, A) (R, *features.ServiceResponse)) {
	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: id, Source: "live"}, Title: title, Description: description + " Ends with one result event.", Model: live.ModelMay,
		Run: func(c live.CallRun) *features.ServiceResponse {
			var a A
			if err := json.Unmarshal(c.Args, &a); err != nil {
				return c.Fail(http.StatusBadRequest, log.Code("invalid_args").New(err.Error()))
			}
			args, held := deciding(c.ServiceArgs)
			res, fail := run(args, deps(), a)
			if closed := held(); closed != nil {
				return closed
			}
			if fail == nil {
				c.Emit("result", res)
			}
			return fail
		},
	})
}

// Contribute registers the calls.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	call(reg, deps, "change.commands", "Commands to preview",
		"Lists the commands change.preview takes in this tenant, the installed apps' among them, or, given a command, describes its arguments.", Commands)
	call(reg, deps, "change.preview", "Preview changes",
		"Decides commands in order as one request, committing nothing, and gives what they would make, change and delete by name, what would start by itself, a one-line summary, and an id that change.apply takes for 30 minutes.", Show)
	call(reg, deps, "change.list", "Changes made",
		"Lists the changes the caller applied from previews in the last 30 days in this tenant, newest first, and whether each has been taken back.", Made)
	call(reg, deps, "change.read", "A change's commands",
		"Gives one change the caller applied from a preview in the last 30 days, by its request id, with its commands and the ids of what each touched, for keeping it as a file. Refused to an account that is in the tenant only to help.", Read)
	call(reg, deps, "change.takeBack", "Take back a change",
		"Previews putting back what one of the caller's applied changes did, by its request id: change.apply then commits it like any preview. Refused, by name, where someone changed the same thing since.", TakeBack)
	call(reg, deps, "change.apply", "Apply a preview",
		"Commits a preview of the caller's as one request, exactly as previewed or not at all: given its id and its summary word for word. Refused when anything it read has moved since (preview_stale). Applying it again gives the first commit.", Apply)
}
