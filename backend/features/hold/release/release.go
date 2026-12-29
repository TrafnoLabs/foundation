// Package release is how an administrator sees that a restored server's
// work is held and lets it run (forge 23d-7d): the work.hold query, which
// the workbench's banner follows, and the calls work.held, listing what
// would run at once, and work.release.
package release

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/hold"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/logging"
)

var log = logging.In("hold")

const (
	Query       = "work.hold"
	ListCall    = "work.held"
	ReleaseCall = "work.release"
	action      = "work.release"
	resource    = "app"
)

// Deps are what the query and calls need, made after the registry.
type Deps struct {
	Hold    *hold.Hold
	Jobs    jobs.Deps
	Tenants func(context.Context) ([]Tenant, error)
}

// Tenant is a tenant whose work is held.
type Tenant struct {
	ID   uint64
	Name string
}

// Result is the query's. Only who may release the work is told it is held.
type Result struct {
	Held  bool       `json:"held"`
	Since *time.Time `json:"since,omitempty"`
}

// Group is one tenant's held work.
type Group struct {
	Tenant    uint64        `json:"tenant,string"`
	Name      string        `json:"name"`
	Jobs      []jobs.Due    `json:"jobs"`
	Schedules []jobs.Missed `json:"schedules"`
}

// Listing is work.held's result.
type Listing struct {
	Since   time.Time `json:"since"`
	Tenants []Group   `json:"tenants"`
}

// Choice is what a release does with one tenant's work: every job due is
// in Run or Cancel, and Once holds the schedules (<app>/<trigger>) that run
// now, once, rather than at their next time.
type Choice struct {
	Tenant uint64   `json:"tenant,string"`
	Run    []string `json:"run"`
	Cancel []string `json:"cancel"`
	Once   []string `json:"once"`
}

// Contribute registers the resource type, query and calls.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	authz.ResourceTypes.Register(reg, authz.ResourceType{
		Descriptor: extensions.Descriptor{ID: "work", Source: "hold", Order: 95}, Title: "Work held after a restore", Parent: "app",
		Actions: []authz.Action{{Name: "release", Title: "See and release the work held after a restore", Class: authz.ClassAdmin, On: authz.OnApp}},
	})
	may := func(args features.ServiceArgs) *features.ServiceResponse {
		if err := authz.Check(args.Context(), args.Principal, action, resource).Err(action, resource); err != nil {
			return args.Fail(authz.Status, err)
		}
		return nil
	}
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: Query, Source: "hold"}, Title: "Whether work is held",
		Description: "Whether this server was restored from a backup and holds its jobs, triggers and event sources until an administrator releases them (forge 23d-7d): {held, since (when the backup was taken)}. Only who may release them is told; for everyone else held is false.",
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			ctx, h := f.Context(), deps().Hold
			st := h.State()
			if !st.Held() || may(f.Args()) != nil {
				f.Snapshot(Result{}, nil)
				<-ctx.Done()
				return nil
			}
			f.Snapshot(Result{Held: true, Since: &st.Since}, nil)
			if h.Wait(ctx) {
				raw, _ := json.Marshal(Result{})
				f.Change(live.Delta{Op: "replace", Value: raw}, nil)
				<-ctx.Done()
			}
			return nil
		},
	})
	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: ListCall, Source: "hold"}, Title: "List the work held",
		Description: "What would run at once if the held work were released, per tenant: {since, tenants: [{tenant, name, jobs: [{id, app, graph, trigger, status, at, enqueuedAt, attempts, about (its short inputs)}], schedules: [{app, trigger, times, last}]}]}. Ends with one result event.",
		Run: func(c live.CallRun) *features.ServiceResponse {
			if fail := may(c.ServiceArgs); fail != nil {
				return fail
			}
			out, err := List(c.Context(), deps())
			if err != nil {
				return c.Fail(http.StatusInternalServerError, log.Wrap(err))
			}
			c.Emit("result", out)
			return nil
		},
	})
	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: ReleaseCall, Source: "hold"}, Title: "Release the work held",
		Description: "Lets a restored server's work run: {tenants: [{tenant, run: [job ids], cancel: [job ids], once: [<app>/<trigger>]}]}. Every job due must be in run or cancel; a schedule not in once waits for its next time. When a job is undecided nothing changes, and the result says which: {released: false, held} with work.held's listing. Ends with one result event.",
		Run: func(c live.CallRun) *features.ServiceResponse {
			if fail := may(c.ServiceArgs); fail != nil {
				return fail
			}
			var a struct {
				Tenants []Choice `json:"tenants"`
			}
			if err := json.Unmarshal(c.Args, &a); err != nil {
				return c.Fail(http.StatusBadRequest, log.Code("invalid_args").Errorf("work.release takes {tenants}"))
			}
			left, err := Release(c.Context(), deps(), a.Tenants, c.Principal.String())
			if err != nil {
				return c.Fail(http.StatusInternalServerError, log.Wrap(err))
			}
			c.Emit("result", map[string]any{"released": left == nil, "held": left})
			return nil
		},
	})
}

// List is what a release would run at once.
func List(ctx context.Context, d Deps) (Listing, error) {
	out := Listing{Since: d.Hold.State().Since, Tenants: []Group{}}
	if !d.Hold.Held() {
		return out, nil
	}
	tenants, err := d.Tenants(ctx)
	if err != nil {
		return out, err
	}
	for _, t := range tenants {
		due, missed, err := jobs.HeldWork(ctx, d.Jobs, t.ID)
		if err != nil {
			return out, fmt.Errorf("tenant %d: %w", t.ID, err)
		}
		if len(due)+len(missed) > 0 {
			out.Tenants = append(out.Tenants, Group{Tenant: t.ID, Name: t.Name, Jobs: due, Schedules: missed})
		}
	}
	return out, nil
}

// Release settles every tenant's held work as chosen, then lets work run.
// A job due that no choice names leaves everything held, and the listing
// is returned.
func Release(ctx context.Context, d Deps, choices []Choice, by string) (*Listing, error) {
	if !d.Hold.Held() {
		return nil, nil
	}
	l, err := List(ctx, d)
	if err != nil {
		return nil, err
	}
	of := map[uint64]Choice{}
	for _, c := range choices {
		of[c.Tenant] = c
	}
	for _, g := range l.Tenants {
		c := of[g.Tenant]
		for _, j := range g.Jobs {
			if slices.Contains(c.Run, j.ID) == slices.Contains(c.Cancel, j.ID) {
				return &l, nil // undecided, or both
			}
		}
	}
	for _, g := range l.Tenants {
		c := of[g.Tenant]
		if err := jobs.SettleHeld(ctx, d.Jobs, g.Tenant, c.Cancel, c.Once); err != nil {
			return nil, err
		}
	}
	return nil, d.Hold.Release(ctx, by)
}
