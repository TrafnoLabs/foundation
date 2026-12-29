package jobs

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition/rest/cognitiondto"
	"github.com/SgtFlame/foundation/backend/features/cognition/services/cognitionservice"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// ListParams are jobs.list's params.
type ListParams struct {
	App    string `json:"app,omitempty"`
	Status string `json:"status,omitempty"`
	Graph  string `json:"graph,omitempty"`
}

const listParams = `{"type":"object","properties":{
  "app":{"type":"string","description":"Only the jobs of this app (its triggers' and its graphs')"},
  "status":{"type":"string","enum":["queued","running","retrying","dead","done","canceled"],"description":"Only jobs in this status"},
  "graph":{"type":"string","description":"Only the jobs running this graph"}}}`

// visibility decides which jobs a subscriber sees: their own, every job
// with job.manage or job.readAll, and an app's jobs run as the app when they may read the
// app (its sync state, its last error).
type visibility struct {
	p      features.Principal
	all    bool
	apps   map[string]bool
	params ListParams
	since  time.Time // finished jobs before it are not listed
	check  func(app string) bool
}

func (v *visibility) sees(j Job) bool {
	switch {
	case v.params.App != "" && j.App != v.params.App:
		return false
	case v.params.Status != "" && j.Status != v.params.Status:
		return false
	case v.params.Graph != "" && j.Graph != v.params.Graph:
		return false
	case (j.Status == StatusDone || j.Status == StatusCanceled) && j.FinishedAt.Before(v.since):
		return false
	case v.all || j.As == v.p.Ref():
		return true
	case j.As.Kind == features.PrincipalApp && j.App != "":
		seen, ok := v.apps[j.App]
		if !ok {
			seen = v.check(j.App)
			v.apps[j.App] = seen
		}
		return seen
	}
	return false
}

// visibilityOf is what the subscriber of a jobs query may see.
func visibilityOf(args features.ServiceArgs, d Deps, params ListParams) *visibility {
	s := Defaults
	if d.Config != nil {
		if read, err := config.Read[Settings](d.Config, args, SettingsID); err == nil {
			s = settingsOf(read)
		}
	}
	return &visibility{p: args.Principal, params: params, apps: map[string]bool{}, since: time.Now().Add(-time.Duration(s.DoneHours) * time.Hour),
		all: authz.Check(args.Context(), args.Principal, "job.manage", Resource(args.Principal)).Allowed ||
			authz.Check(args.Context(), args.Principal, "job.readAll", Resource(args.Principal)).Allowed,
		check: func(app string) bool {
			return authz.Check(args.Context(), args.Principal, "app.read", apps.Resource(args.Principal, app)).Allowed
		}}
}

func contributeQueries(reg *extensions.Registry, deps func() Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "jobs.list", Source: "jobs"}, Title: "Background jobs",
		Description: "The tenant's background jobs the user may see (their own; an app's jobs when they may read the app; every one with job.manage or job.readAll), keyed job.<id>, each {id, graph, app, trigger, queue, key, as, status (queued, running, retrying, dead, done, canceled), attempts, runAt, enqueuedAt, startedAt, finishedAt, retryAt, error, runs: [{attempt, runId, status, error, failedNode, startedAt, finishedAt}]}; done and canceled jobs for the jobs section's doneHours. A job that is not the user's own comes without its inputs, withheld true, unless they hold job.manage. Changes as jobs run.",
		Params:      json.RawMessage(listParams), Examples: []json.RawMessage{json.RawMessage(`{"status":"dead"}`)},
		Action: "job.read",
		Model:  live.ModelMay,
		Run: func(f live.Feed) error {
			var params ListParams
			if raw := f.Params(); len(raw) > 0 {
				if err := json.Unmarshal(raw, &params); err != nil {
					return err
				}
			}
			return list(f, visibilityOf(f.Args(), deps(), params))
		},
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "jobs.trace", Source: "jobs"}, Title: "A job run's trace",
		Description: "The Cognition trace of one attempt of a background job the user may see (as jobs.list decides): {run: {id, graphId, status, error, failedNode, startedAt, durationMs, steps}, steps: [{seq, nodeId, nodeType, inputs, outputs, execPin, durationMs, error}]}. Whoever sees someone else's job without job.manage gets no inputs and outputs, and withheld is true. A trace does not change once its run ends.",
		Params:      json.RawMessage(`{"type":"object","properties":{"id":{"type":"string","description":"The job's id"},"runId":{"type":"string","description":"The attempt's run id, from the job's runs"}},"required":["id","runId"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"id":"sync-42","runId":"114032675894073755"}`)},
		Action:      "job.read",
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p struct {
				ID    string `json:"id"`
				RunID uint64 `json:"runId,string"`
			}
			if err := json.Unmarshal(f.Params(), &p); err != nil {
				return err
			}
			args := f.Args()
			v, ok, err := f.Store().Get(args.Context(), args.Principal.TenantID, Projector, TargetType+"."+p.ID)
			var j Job
			if err != nil || !ok || json.Unmarshal(v.Value, &j) != nil {
				return log.Code("job_not_found").Errorf("there is no job %s", p.ID)
			}
			vis := visibilityOf(args, deps(), ListParams{})
			vis.since = time.Time{}
			if !vis.sees(j) || !slices.ContainsFunc(j.Runs, func(r Run) bool { return r.RunID == p.RunID }) {
				return log.Code("job_not_found").Errorf("there is no run %d of a job %s you may see", p.RunID, p.ID)
			}
			d := deps()
			if d.Engine == nil {
				return log.Errorf("there is no engine")
			}
			// Traces are kept by the cognition data service (forge 21d-2)
			t := d.Engine.Traces()
			if t == nil {
				return log.Code("run_not_found").Errorf("traces are not kept here")
			}
			run, steps, found, err := t.Get(args.Context(), args.Principal.TenantID, p.RunID)
			if err != nil {
				return log.Wrap(err)
			}
			if !found {
				return log.Code("run_not_found").Errorf("the trace of run %d is not kept; it may have expired", p.RunID)
			}
			whole := opens(args, j) && mayTell(args, j.Runs, p.RunID)
			if !whole { // someone who only sees how others' jobs went (forge 77b-4)
				run.Outputs = ""
				steps = slices.Clone(steps)
				words := readsAll(args) && mayTell(args, j.Runs, p.RunID)
				if !words {
					withhold(&run.Error)
				}
				for i := range steps {
					steps[i].Inputs, steps[i].Outputs = "", ""
					if !words {
						withhold(&steps[i].Error)
					}
				}
			}
			// As /cognition/trace gives it
			trace := cognitiondto.GetTraceResponseFrom(cognitionservice.GetTraceResponse{Common: features.OK(), Run: run, Steps: steps})
			f.Snapshot(map[string]any{"run": trace.Run, "steps": trace.Steps, "withheld": !whole}, live.Position{})
			<-f.Context().Done()
			return nil
		},
	})
}

// opens tells whether p may see what a job was given and what its steps
// handled: its own job, or anyone's when they manage jobs. Someone helping
// the tenant sees an app's when they were given a role of it too (forge
// 77b-4).
func opens(args features.ServiceArgs, j Job) bool {
	p := args.Principal
	return j.As == p.Ref() || authz.Check(args.Context(), p, "job.manage", Resource(p)).Allowed ||
		authz.Helping(p) && authz.HoldsAppRole(p, j.App)
}

// mayTell tells whether args' reader may be told what a job's run handled,
// or with no run named what any did: a model outside Axiom (forge 77g-1)
// only when the run is known to have read nothing that is closed to AI.
func mayTell(args features.ServiceArgs, runs []Run, runID uint64) bool {
	if !dataclass.IsForModel(args.Context()) {
		return true
	}
	runs = slices.DeleteFunc(slices.Clone(runs), func(r Run) bool { return runID != 0 && r.RunID != runID })
	return len(runs) > 0 && !slices.ContainsFunc(runs, func(r Run) bool { return !r.Open })
}

// WithheldError stands for a failure's own words, which may quote what the
// job handled, for a reader who sees only that it failed.
const WithheldError = "It failed. Someone who manages background jobs can see why."

func withhold(message *string) {
	if *message != "" {
		*message = WithheldError
	}
}

// forReader is the job's entry as the subscriber sees it: whole, or without
// its inputs (withheld), and without its errors' words unless they may see
// how everyone's jobs went (job.readAll).
func forReader(args features.ServiceArgs, j Job, raw json.RawMessage) (json.RawMessage, error) {
	open := mayTell(args, j.Runs, 0)
	if open && opens(args, j) {
		return raw, nil
	}
	j.Inputs, j.Withheld = nil, true
	if !open || !readsAll(args) {
		withhold(&j.Error)
		j.Runs = slices.Clone(j.Runs)
		for i := range j.Runs {
			withhold(&j.Runs[i].Error)
		}
	}
	return json.Marshal(j)
}

// readsAll tells whether p may see how everyone's jobs went.
func readsAll(args features.ServiceArgs) bool {
	return authz.Check(args.Context(), args.Principal, "job.readAll", Resource(args.Principal)).Allowed
}

// list sends the jobs v sees, then their changes; a job leaving what v
// sees is removed.
func list(f live.Feed, v *visibility) error {
	entries, err := f.Store().Watch(f.Context(), f.Args().Principal.TenantID, Projector, TargetType+".*")
	if err != nil {
		return err
	}
	initial := map[string]json.RawMessage{}
	shown := map[string]bool{}
	pos := live.Position{}
	started := false
	for e := range entries {
		if e == nil {
			started = true
			f.Snapshot(initial, pos)
			continue
		}
		pos = pos.Merge(e.Value.Position())
		var j Job
		visible := !e.Deleted && json.Unmarshal(e.Value.Value, &j) == nil && v.sees(j)
		value := e.Value.Value
		if visible {
			if value, err = forReader(f.Args(), j, value); err != nil {
				return log.Wrap(err)
			}
		}
		switch {
		case !started && visible:
			initial[e.Key], shown[e.Key] = value, true
		case !started:
			delete(initial, e.Key)
			delete(shown, e.Key)
		case visible:
			shown[e.Key] = true
			f.Change(live.Delta{Op: "upsert", Key: e.Key, Value: value}, pos)
		case shown[e.Key]:
			delete(shown, e.Key)
			f.Change(live.Delta{Op: "remove", Key: e.Key}, pos)
		default:
			f.Change(live.Reached, pos)
		}
	}
	return nil
}
