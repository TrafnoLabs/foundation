package changes

import (
	"cmp"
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
	"github.com/SgtFlame/foundation/backend/features/apps/ops"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/nats-io/nats.go/jetstream"
)

// Remember is how long an applied change is listed and can be taken back.
const Remember = 30 * 24 * time.Hour

// Error codes of taking back.
const (
	CodeUnknown   = "change_not_found"   // no such change of this account in this tenant
	CodeTaken     = "already_taken_back" // it has been
	CodeSince     = "changed_since"      // someone changed the same thing since
	CodeNoBack    = "nothing_to_take_back"
	maxListed     = 200
	maxNamed      = 20 // the things a refusal names
	maxPointersOf = 50 // the deleted records whose pointers are looked for
)

// record is an applied change as the tenant's KV holds it, under
// <userId>.<preview>.
type record struct {
	User    uint64      `json:"user,string"`
	Request string      `json:"request"`
	Title   string      `json:"title,omitempty"`
	Actor   string      `json:"actor,omitempty"`
	Summary string      `json:"summary"`
	At      time.Time   `json:"at"`
	Mark    live.Target `json:"mark"`  // a target it changes, and its
	After   uint64      `json:"after"` // position before
	// Seq is its last event's sequence; 0 until it is known to have been
	// committed.
	Seq     uint64   `json:"seq,string,omitempty"`
	Final   []string `json:"final,omitempty"`
	Outside []string `json:"outside,omitempty"`
	Undoes  string   `json:"undoes,omitempty"` // the request it took back
}

func (r record) name() string { return oneLine(cmp.Or(r.Title, r.Request), 60) }

func (k kept) record(request string, seq uint64) record {
	mark := k.mark()
	return record{User: k.User, Request: request, Title: k.Title, Actor: k.Actor, Summary: k.Summary, At: time.Now().UTC(),
		Mark: mark, After: k.Read[mark.Key()], Seq: seq, Final: k.Final, Outside: k.Outside, Undoes: k.TakesBack}
}

func (d Deps) made(ctx context.Context, tenant uint64) (jetstream.KeyValue, error) {
	js, err := d.JetStream(ctx, tenant)
	if err != nil {
		return nil, err
	}
	return connectors.KV(ctx, js, natsd.KV(jetstream.KeyValueConfig{Bucket: fmt.Sprintf("changes_made_%d", tenant), History: 1, TTL: Remember,
		Description: "Changes applied from previews: <account>.<preview> → what was changed and where it was committed, for 30 days (forge 77b-2)"}))
}

func (d Deps) note(args features.ServiceArgs, id string, r record) error {
	kv, err := d.made(args.Context(), args.Principal.TenantID)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = kv.Put(args.Context(), key(args, id), raw)
	return err
}

// applied are the caller's changes here, oldest first. One whose process
// stopped between committing and noting it is looked for on the stream.
func (d Deps) applied(args features.ServiceArgs) ([]record, error) {
	ctx, cancel := context.WithCancel(args.Context())
	defer cancel()
	kv, err := d.made(ctx, args.Principal.TenantID)
	if err != nil {
		return nil, err
	}
	w, err := kv.Watch(ctx, fmt.Sprintf("%d.*", args.Principal.UserID), jetstream.IgnoreDeletes())
	if err != nil {
		return nil, err
	}
	defer func() { _ = w.Stop() }()
	var out []record
	for {
		var e jetstream.KeyValueEntry
		select {
		case e = <-w.Updates():
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if e == nil {
			break
		}
		var r record
		if json.Unmarshal(e.Value(), &r) != nil || r.User != args.Principal.UserID {
			continue
		}
		if r.Seq == 0 {
			seq, found, err := d.Bus.FindCommit(ctx, args.Principal.TenantID, r.Mark, r.After, r.Request)
			if err != nil {
				return nil, err
			}
			if !found {
				continue // it was refused, or is being applied now
			}
			r.Seq = seq
		}
		out = append(out, r)
	}
	slices.SortStableFunc(out, func(a, b record) int { return a.At.Compare(b.At) })
	return out, nil
}

// takenBy is the change that took back each of the changes, by request.
func takenBy(all []record) map[string]string {
	out := map[string]string{}
	for _, r := range all {
		if r.Undoes != "" {
			out[r.Undoes] = r.Request
		}
	}
	return out
}

// Change is one applied change, as change.list gives it.
type Change struct {
	Request string    `json:"request"`
	Title   string    `json:"title,omitempty"`
	Summary string    `json:"summary"`
	At      time.Time `json:"at"`
	// Changes is definitions, records, an app's own data or another area's.
	Changes string `json:"changes,omitempty"`
	// TakesBack is the change it took back, and TakenBackBy the one that
	// took it back.
	TakesBack   string `json:"takesBack,omitempty"`
	TakenBackBy string `json:"takenBackBy,omitempty"`
}

// MadeArgs are change.list's.
type MadeArgs struct {
	Limit int `json:"limit,omitempty"`
}

// Made lists what the caller applied, newest first.
func Made(args features.ServiceArgs, deps Deps, a MadeArgs) ([]Change, *features.ServiceResponse) {
	if fail := barred(args); fail != nil {
		return nil, fail
	}
	all, err := deps.applied(args)
	if err != nil {
		return nil, args.Fail(http.StatusInternalServerError, log.Wrapf(err, "cannot read the changes"))
	}
	by := takenBy(all)
	out := []Change{}
	for _, r := range slices.Backward(all) {
		if len(out) >= min(cmp.Or(max(a.Limit, 0), 20), maxListed) {
			break
		}
		// One that touched what is closed to AI is not told of (forge 77g-1)
		if closed, err := touchesClosed(args, deps, r); err != nil {
			return nil, args.Fail(http.StatusInternalServerError, log.Wrapf(err, "cannot read what a change touched"))
		} else if closed {
			continue
		}
		out = append(out, Change{Request: r.Request, Title: r.Title, Summary: r.Summary, At: r.At.Truncate(time.Second),
			Changes: deps.areaName(r.Mark.Area), TakesBack: r.Undoes, TakenBackBy: by[r.Request]})
	}
	return out, nil
}

// TakeBackArgs are change.takeBack's.
type TakeBackArgs struct {
	Request string `json:"request"`
	Actor   string `json:"actor,omitempty"`
}

// TakeBack previews putting back what a change of the caller's did.
func TakeBack(args features.ServiceArgs, deps Deps, a TakeBackArgs) (Preview, *features.ServiceResponse) {
	if fail := barred(args); fail != nil {
		return Preview{}, fail
	}
	broken := func(err error) (Preview, *features.ServiceResponse) {
		return Preview{}, args.Fail(http.StatusInternalServerError, log.Wrapf(err, "cannot work out how to take it back"))
	}
	all, err := deps.applied(args)
	if err != nil {
		return broken(err)
	}
	i := slices.IndexFunc(all, func(r record) bool { return r.Request == a.Request })
	if i < 0 {
		return Preview{}, args.Fail(http.StatusNotFound, log.Code(CodeUnknown).New("this account applied no such change in this tenant in the last 30 days; change.list lists them"))
	}
	r := all[i]
	if fail := noteChange(args, deps, r); fail != nil {
		return Preview{}, fail
	}
	pa := PreviewArgs{Title: oneLine(backTitle(r.name()), 80), Actor: a.Actor, Irreversible: true}
	no := func(p ...live.Problem) (Preview, *features.ServiceResponse) {
		return refused(deps.tenant(args), pa, p...), nil
	}
	if by := takenBy(all)[r.Request]; by != "" {
		return no(live.Problem{Code: CodeTaken, Message: "it has been taken back already, by " + by, Fix: "to have it again, take back " + by})
	}
	t := &taking{of: r}
	for _, o := range r.Outside {
		t.stays = append(t.stays, "what may have been sent out: "+o)
	}
	b := &backer{args: args, deps: deps, all: all, taking: t}
	var problems []live.Problem
	own, kept := deps.Areas[r.Mark.Area]
	switch {
	case kept:
		problems, err = b.own(own)
	case r.Mark.Area == live.AreaRecords:
		problems, err = b.records()
	case r.Mark.Area == live.AreaDefinitions:
		problems, err = b.definitions()
	default:
		problems = []live.Problem{{Code: CodeNoBack, Message: "a change to " + deps.areaName(r.Mark.Area) + " cannot be taken back this way", Fix: "use the app's own commands to put it right"}}
	}
	if err != nil {
		return broken(err)
	}
	if len(problems) > maxNamed {
		problems = append(problems[:maxNamed], live.Problem{Message: fmt.Sprintf("and %d more", len(problems)-maxNamed)})
	}
	if len(problems) > 0 {
		return no(problems...)
	}
	if len(b.ops) == 0 {
		return no(live.Problem{Code: CodeNoBack, Message: "nothing of it is left to take back"})
	}
	p, fail := prepare(args, deps, pa, b.ops, nil, t)
	if p.Status == "nothing" {
		return no(live.Problem{Code: CodeNoBack, Message: "nothing of it is left to take back"})
	}
	for i, x := range p.Problems {
		// Named by what is put back, since the caller sent no commands
		var n int
		if _, err := fmt.Sscanf(x.Path, "commands.%d", &n); err == nil && n < len(b.ops) && p.Status == "refused" {
			p.Problems[i].Path = b.ops[n].Target
			var e struct{ Entity string }
			if _ = json.Unmarshal(b.ops[n].Args, &e); e.Entity != "" {
				p.Problems[i].Path = e.Entity + "." + b.ops[n].Target
			}
		}
	}
	return p, fail
}

// backer works out the ops that take a change back.
type backer struct {
	args features.ServiceArgs
	deps Deps
	all  []record
	*taking
	ops []live.Op
}

// own puts back a change to what is kept outside the projections.
func (b *backer) own(a Area) ([]live.Problem, error) {
	events, err := b.deps.Bus.Commit(b.args.Context(), b.args.Principal.TenantID, b.of.Mark.Area, b.of.Seq)
	if err != nil {
		return nil, err
	}
	for _, e := range events {
		if e.RequestID != b.of.Request {
			return nil, log.Errorf("the events at %d are not of %s", b.of.Seq, b.of.Request)
		}
	}
	var problems []live.Problem
	b.ops, problems, err = a.Back(b.args, events)
	return problems, err
}

// records puts back each record the change touched, the last first.
func (b *backer) records() ([]live.Problem, error) {
	ctx, tenant := b.args.Context(), b.args.Principal.TenantID
	events, err := b.deps.Bus.Commit(ctx, tenant, live.AreaRecords, b.of.Seq)
	if err != nil {
		return nil, err
	}
	if err := b.deps.Records.Projections.Settle(ctx, tenant, data.Projector); err != nil {
		return nil, err
	}
	var order []live.Target
	by := map[live.Target][]live.Event{}
	for _, e := range events {
		if e.RequestID != b.of.Request {
			return nil, log.Errorf("the events at %d are not of %s", b.of.Seq, b.of.Request)
		}
		if strings.HasPrefix(e.Target.Type, "_") {
			continue // a number once given is not given again
		}
		if by[e.Target] == nil {
			order = append(order, e.Target)
		}
		by[e.Target] = append(by[e.Target], e)
	}
	gone := b.gone()
	d := &describer{args: b.args, deps: b.deps, types: map[string]*records.EntityType{}, named: map[string]string{}, apps: map[string]string{}}
	var problems []live.Problem
	for _, t := range slices.Backward(order) {
		var later []live.Event
		if err := b.deps.Bus.Since(ctx, tenant, t, b.of.Seq, func(e live.Event) bool {
			if !gone[e.RequestID] {
				later = append(later, e)
			}
			return true
		}); err != nil {
			return nil, err
		}
		v, _, err := b.deps.Records.Projections.Get(ctx, tenant, data.Projector, t.Key())
		if err != nil {
			return nil, err
		}
		now := recordOf(v.Value)
		want, since, err := data.WalkBack(now, by[t], later)
		if err != nil {
			return nil, err
		}
		if since != nil {
			problems = append(problems, b.since(d, t, now, by[t], *since))
			continue
		}
		if now == nil && want == nil {
			b.stays = append(b.stays, fmt.Sprintf("%s %s is gone already", d.kind(t.Type), t.ID))
			continue
		}
		back := data.PutBack{Entity: t.Type, Expect: now.Seq(), Exists: want != nil}
		if want != nil {
			back.Values = want.Values()
		}
		if now == nil {
			if back.Made, err = b.firstMade(t); err != nil {
				return nil, err
			}
		}
		raw, err := json.Marshal(back)
		if err != nil {
			return nil, err
		}
		b.ops = append(b.ops, live.Op{Command: data.PutBackCommand, Target: t.ID, Args: raw})
	}
	return problems, nil
}

// gone are the requests that no longer have an effect: the caller's
// changes taken back since, and what took them back.
func (b *backer) gone() map[string]bool {
	out, undone := map[string]bool{}, map[string]bool{}
	for _, r := range slices.Backward(b.all) {
		if r.Undoes != "" && !undone[r.Request] && r.Undoes != b.of.Request {
			undone[r.Undoes], out[r.Undoes], out[r.Request] = true, true, true
		}
	}
	return out
}

// firstMade is who first made a record that is gone, and when.
func (b *backer) firstMade(t live.Target) (*data.Made, error) {
	var out *data.Made
	err := b.deps.Bus.Since(b.args.Context(), b.args.Principal.TenantID, t, 0, func(e live.Event) bool {
		var c data.Change
		if e.Type != data.EventCreated || json.Unmarshal(e.Data, &c) != nil {
			return true
		}
		if out = c.Made; out == nil {
			out = &data.Made{At: e.Time, By: e.UserID}
		}
		return e.Seq < b.of.Seq
	})
	return out, err
}

func (d *describer) kind(entity string) string {
	if e := d.entity(entity); e != nil {
		return oneLine(e.Name, 60)
	}
	return entity
}

// since is a refusal naming what was changed, by whom and when.
func (b *backer) since(d *describer, t live.Target, now data.Record, events []live.Event, s data.Since) live.Problem {
	e := d.entity(t.Type)
	name, field := "", s.Field
	if e != nil {
		shown := now
		if shown == nil {
			var c data.Change
			_ = json.Unmarshal(events[len(events)-1].Data, &c)
			shown = c.Values
		}
		if d.readable(e, now) {
			name = d.title(e, shown)
		}
		if f, _, ok := e.FieldByID(s.Field); ok {
			field = f.Name
		}
	}
	what := d.kind(t.Type) + " " + cmp.Or(name, t.ID)
	if name != "" {
		what = fmt.Sprintf("%s %q (%s)", d.kind(t.Type), name, t.ID)
	}
	did := "was changed"
	switch {
	case s.Gone:
		did = "was deleted"
	case field != "":
		what = field + " of " + what
	case now == nil:
		did = "is gone"
	}
	p := live.Problem{Code: CodeSince, Path: t.Type + "." + t.ID, Message: fmt.Sprintf("%s %s since", what, did), Fix: "leave it as it is now, or change it with a new preview"}
	if s.Event != nil {
		p.Message += fmt.Sprintf(" by %s at %s", b.who(d, *s.Event), s.Event.Time.UTC().Format("2006-01-02 15:04 UTC"))
		if i := slices.IndexFunc(b.all, func(r record) bool { return r.Request == s.Event.RequestID }); i >= 0 {
			p.Message += fmt.Sprintf(", in the change %q", b.all[i].name())
			p.Fix = "take back " + b.all[i].Request + " first"
		}
	}
	return p
}

// who is who an event is from, in words.
func (b *backer) who(d *describer, e live.Event) string {
	switch {
	case e.UserID == b.args.Principal.UserID:
		return "this account"
	case e.UserID != 0:
		if b.deps.Records.Users != nil {
			u := b.deps.Records.Users(e.TenantID, []uint64{e.UserID})[e.UserID]
			if n := oneLine(cmp.Or(u.DisplayName, u.Username), 60); n != "" {
				return n
			}
		}
		return "account " + strconv.FormatUint(e.UserID, 10)
	case e.AgentID != 0:
		return "an agent"
	case strings.HasPrefix(e.Actor, "app:"):
		return "the " + d.app(e.Actor) + " app"
	}
	return "Axiom"
}

// definitions takes back a change to definitions as their undo does.
func (b *backer) definitions() ([]live.Problem, error) {
	var store ops.Store
	if s, ok := b.deps.Records.Projections.(ops.Store); ok {
		store = s
	} else {
		return nil, errors.New("the operation log cannot be read here")
	}
	entries, err := ops.Entries(b.args, store, "")
	if err != nil {
		return nil, err
	}
	reqs := ops.Requests(entries)
	p, err := ops.PlanUndo(reqs, b.of.Request, false, ops.TitlesOf(b.deps.Reg))
	if err != nil {
		return []live.Problem{{Code: CodeNoBack, Message: err.Error()}}, nil
	}
	d := &describer{args: b.args, deps: b.deps, apps: map[string]string{}}
	var problems []live.Problem
	for _, c := range p.Conflicts {
		pr := live.Problem{Code: CodeSince, Path: c.Item.Target, Fix: "leave it as it is now, or change it with a new preview",
			Message: fmt.Sprintf("%s was changed since by %s at %s", c.Item, b.who(d, live.Event{UserID: c.Principal, Actor: c.Actor, TenantID: b.args.Principal.TenantID}), c.Time.UTC().Format("2006-01-02 15:04 UTC"))}
		if i := slices.IndexFunc(b.all, func(r record) bool { return r.Request == c.Request }); i >= 0 {
			pr.Message += fmt.Sprintf(", in the change %q", b.all[i].name())
			pr.Fix = "take back " + b.all[i].Request + " first"
		}
		problems = append(problems, pr)
	}
	for _, s := range p.Skipped {
		if len(p.Conflicts) == 0 {
			b.stays = append(b.stays, fmt.Sprintf("%s of %s: %s", s.Command, s.Target, s.Why))
		}
	}
	b.ops, b.app, b.on = p.Ops, p.App, p.Branch
	if len(p.Ops) == 0 && len(problems) == 0 && len(p.Skipped) > 0 {
		problems = []live.Problem{{Code: CodeNoBack, Message: "none of it can be taken back: " + strings.Join(b.stays, "; ")}}
	}
	return problems, nil
}

// pointing counts, by kind, the records that point to one the ops delete
// and are not deleted with it: made since, they lose what they point to.
func (d *describer) pointing(items []Item) []string {
	var deleted []Item
	for _, it := range items {
		if it.Does == Deletes && d.entity(it.Type) != nil {
			deleted = append(deleted, it)
		}
	}
	if len(deleted) == 0 || len(deleted) > maxPointersOf {
		return nil
	}
	ctx, tenant := d.args.Context(), d.args.Principal.TenantID
	types, err := data.PublishedTypes(ctx, d.deps.Records, tenant)
	if err != nil {
		log.Warn(ctx, "cannot look for what points to the records: %v", err)
		return nil
	}
	goes := map[string]bool{}
	for _, it := range deleted {
		goes[it.Type+"."+it.ID] = true
	}
	as := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(tenant)}
	var out []string
	for _, t := range types {
		found := map[string]bool{}
		for _, f := range t.Visible() {
			if f.Relation == nil || records.IsComputed(f) {
				continue
			}
			var ids []Item
			for _, it := range deleted {
				if it.Type == f.Relation.Entity {
					ids = append(ids, it)
				}
			}
			for _, it := range ids {
				id, _ := json.Marshal(it.ID)
				op := "eq"
				if _, many := records.ItemOf(f); many {
					op = "contains"
				}
				res, err := data.Find(as, d.deps.Records, data.Query{Entity: t.ID, Filter: &data.Filter{Field: f.ID, Op: op, Value: id}, Limit: 1000, Fields: []string{f.ID}})
				if err != nil {
					log.Warn(ctx, "cannot look for what points to a record: %v", err)
					continue
				}
				for _, r := range res.Records {
					var rid string
					_ = json.Unmarshal(r[data.MetaID], &rid)
					if !goes[t.ID+"."+rid] {
						found[rid] = true
					}
				}
			}
		}
		if n := len(found); n > 0 {
			out = append(out, fmt.Sprintf("%d %s that pointed to what it deletes", n, counted(oneLine(t.Name, 60), n)))
		}
	}
	return out
}

// backTitle names the change that takes back the one named: taking back a
// taking back makes the first change again, so the titles do not pile up.
func backTitle(name string) string {
	const back, again = "Take back: ", "Make again: "
	if first, ok := strings.CutPrefix(name, back); ok {
		return again + first
	}
	if first, ok := strings.CutPrefix(name, again); ok {
		return back + first
	}
	return back + name
}
