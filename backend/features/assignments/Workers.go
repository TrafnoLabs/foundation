package assignments

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/controlplane"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
)

// WorkerDeps are what placing workers needs (forge 49i-2): every tenant's
// assignments and the root tenant's desired state, read through data and
// changed through the bus.
type WorkerDeps struct {
	Projections *project.Projections
	Data        data.Deps
	Bus         *bus.Bus
}

// Worker states an assignment's worker field reports.
const (
	WorkerWaiting  = "waiting"  // no pool has room yet
	WorkerStarting = "starting" // its container is desired, its daemon not up yet
	WorkerUp       = "up"
	WorkerDown     = "down"
	WorkerRemoved  = "removed"
	WorkerRefused  = "refused" // no pool serves its tenant
)

// WorkerPrefix starts the ids of the instances (and units) placed workers
// run in: asgw-<tenant>-<assignment>.
const WorkerPrefix = "asgw-"

// WorkerInstance is the id of the infraInstance a placed assignment's
// worker runs in; its unit is the same with -u.
func WorkerInstance(tenant uint64, assignment string) string {
	return WorkerPrefix + strconv.FormatUint(tenant, 10) + "-" + assignment
}

// parseWorker reads a worker instance's tenant and assignment from its id.
func parseWorker(id string) (uint64, string, bool) {
	rest, ok := strings.CutPrefix(id, WorkerPrefix)
	if !ok {
		return 0, "", false
	}
	t, a, ok := strings.Cut(rest, "-")
	if !ok {
		return 0, "", false
	}
	tenant, err := strconv.ParseUint(t, 10, 64)
	return tenant, a, err == nil && a != ""
}

// StartWorkers runs the placed workers' followers in this process (forge
// 49i-2), where the control plane runs (serve --control-plane); every
// process runs them, sharing their consumers, and each step is idempotent:
// assignments.workers follows each tenant's assignments and gives each
// placed one that is still going a container on a worker pool that serves
// its tenant (an infraInstance and a serve unit taking only its queue, in
// the root tenant), and takes it away when the assignment ends;
// assignments.workerHealth follows those instances and reports their
// health onto the assignment; and a sweep every period places the ones
// waiting for room and serves tenants made since.
func StartWorkers(ctx context.Context, deps func() WorkerDeps, tenants func() ([]uint64, error), period time.Duration) error {
	if period <= 0 {
		period = 30 * time.Second
	}
	d := deps()
	root := strconv.FormatUint(features.RootTenantID, 10)
	err := d.Projections.Follow(ctx, features.RootTenantID, live.AreaRecords, "assignments.workerHealth", "Follows the health of assignments' workers.",
		[]string{"evt." + root + ".rec." + controlplane.EntityInstance + ".>"}, func(e live.Event) error {
			tenant, id, ok := parseWorker(e.Target.ID)
			if !ok {
				return nil
			}
			return PlaceWorker(ctx, deps(), tenant, id)
		})
	if err != nil {
		return log.Wrap(err)
	}
	served := map[uint64]bool{}
	serve := func() {
		ids, err := tenants()
		if err != nil {
			log.Error(ctx, err, "assignments: cannot list the tenants to place workers for")
			return
		}
		for _, t := range ids {
			if t == features.RootTenantID {
				continue
			}
			if !served[t] {
				err := d.Projections.Follow(ctx, t, live.AreaRecords, "assignments.workers", "Makes and removes assignments' workers.",
					[]string{fmt.Sprintf("evt.%d.rec.%s.>", t, EntityAssignment)}, func(e live.Event) error {
						return PlaceWorker(ctx, deps(), t, e.Target.ID)
					})
				if err != nil {
					log.Error(ctx, err, "assignments: cannot follow tenant %d's assignments", t)
					continue
				}
				served[t] = true
			}
			sweepWaiting(ctx, deps(), t)
		}
	}
	serve()
	go func() {
		tick := time.NewTicker(period)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				serve()
			}
		}
	}()
	return nil
}

// sweepWaiting places a tenant's placed assignments that wait for room.
func sweepWaiting(ctx context.Context, d WorkerDeps, tenant uint64) {
	res, err := data.Find(tenantArgs(ctx, tenant), d.Data, data.Query{Entity: EntityAssignment, Where: map[string]json.RawMessage{"placement": json.RawMessage(`"container"`)}})
	if err != nil {
		return // the app is not installed there, or not yet
	}
	for _, r := range res.Records {
		var w struct {
			State string `json:"state"`
		}
		_ = json.Unmarshal(r["worker"], &w)
		// One of a tenant that was brought back lost its worker when it
		// was deleted (StopWorkers)
		if w.State != WorkerWaiting && (w.State == WorkerRemoved || tenancy.OpenSince(tenant).IsZero()) {
			continue
		}
		if err := PlaceWorker(ctx, d, tenant, str(r[data.MetaID])); err != nil {
			log.Error(ctx, err, "assignments: cannot place a waiting worker")
		}
	}
}

// settle waits, a few seconds at most, until a tenant's records are
// folded as far as its stream went.
func settle(ctx context.Context, d WorkerDeps, tenant uint64) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_ = d.Projections.Settle(ctx, tenant, data.Projector)
}

func tenantArgs(ctx context.Context, tenant uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(tenant)}
}

func str(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return strings.Trim(string(raw), `"`)
	}
	return s
}

// PlaceWorker makes the root tenant's desired state match one assignment
// of a tenant: a placed one still going gets its worker's container and
// serve unit on a pool that serves the tenant and has room, an ended one
// loses them; and reports the worker's state onto the assignment.
func PlaceWorker(ctx context.Context, d WorkerDeps, tenant uint64, id string) error {
	// Read what the event that woke it wrote, in both tenants
	settle(ctx, d, tenant)
	settle(ctx, d, features.RootTenantID)
	targs := tenantArgs(ctx, tenant)
	a, _, err := data.Get(targs, d.Data, EntityAssignment, id)
	if err != nil || a == nil {
		return nil // gone, or the app is not there
	}
	queue := str(a["queue"])
	if queue == "" {
		return nil
	}
	rargs := controlplane.RootArgs(features.ServiceArgs{Ctx: ctx})
	instID := WorkerInstance(tenant, id)
	unitID := instID + "-u"
	inst, _, _ := data.Get(rargs, d.Data, controlplane.EntityInstance, instID)
	unit, _, _ := data.Get(rargs, d.Data, controlplane.EntityUnit, unitID)
	status := str(a["status"])
	ended := status == StatusDone || status == StatusFailed || status == StatusCancelled
	if ended {
		if unit != nil {
			if err := rootSend(ctx, d, "record.delete", unitID, map[string]any{"entity": controlplane.EntityUnit}); err != nil {
				return err
			}
		}
		if inst != nil && str(inst["status"]) != "absent" {
			if err := rootSend(ctx, d, "record.update", instID, map[string]any{"entity": controlplane.EntityInstance, "set": map[string]any{"status": "absent"}}); err != nil {
				return err
			}
		}
		if inst != nil {
			return report(ctx, d, tenant, a, map[string]any{"state": WorkerRemoved, "instance": instID, "host": str(inst["host"]), "pool": poolOn(ctx, d, tenant, str(inst["host"]))})
		}
		return nil
	}
	if inst != nil && str(inst["status"]) != "absent" && unit != nil {
		state := WorkerStarting
		switch str(inst["health"]) {
		case "up":
			state = WorkerUp
		case "down":
			state = WorkerDown
		}
		return report(ctx, d, tenant, a, map[string]any{"state": state, "instance": instID, "host": str(inst["host"]), "pool": poolOn(ctx, d, tenant, str(inst["host"]))})
	}
	pool, problem, err := choosePool(ctx, d, tenant, inst != nil)
	if err != nil {
		return err
	}
	if pool == nil {
		state := WorkerWaiting
		if problem == "" {
			state, problem = WorkerRefused, "no worker pool serves this tenant"
		}
		return report(ctx, d, tenant, a, map[string]any{"state": state, "problem": problem})
	}
	host, profile := str(pool["host"]), str(pool["profile"])
	if inst == nil {
		err := rootSend(ctx, d, "record.create", instID, map[string]any{"entity": controlplane.EntityInstance, "values": map[string]any{
			"name": instID, "host": host, "profile": profile, "kind": "container", "status": "running"}})
		if err != nil {
			return err
		}
	} else if str(inst["status"]) == "absent" {
		err := rootSend(ctx, d, "record.update", instID, map[string]any{"entity": controlplane.EntityInstance, "set": map[string]any{"host": host, "profile": profile, "status": "running"}})
		if err != nil {
			return err
		}
	}
	if unit == nil {
		cfg := map[string]any{}
		_ = json.Unmarshal(pool["flags"], &cfg)
		cfg["jobs-queues"] = queue
		values := map[string]any{"instance": instID, "name": instID, "kind": "serve", "config": cfg, "status": "running"}
		for _, k := range []string{"serviceSet", "package", "version", "channel"} {
			if v := str(pool[k]); v != "" && v != "null" {
				values[k] = v
			}
		}
		if err := rootSend(ctx, d, "record.create", unitID, map[string]any{"entity": controlplane.EntityUnit, "values": values}); err != nil {
			return err
		}
	}
	return report(ctx, d, tenant, a, map[string]any{"state": WorkerStarting, "instance": instID, "host": host, "pool": str(pool["name"])})
}

// StopWorkers takes the workers of a tenant that was deleted off their
// hosts (forge 88k-10). It may run again; one brought back gets them anew.
func StopWorkers(ctx context.Context, d WorkerDeps, tenant uint64) error {
	prefix := WorkerInstance(tenant, "")
	args := controlplane.RootArgs(features.ServiceArgs{Ctx: ctx})
	for _, entity := range []string{controlplane.EntityUnit, controlplane.EntityInstance} {
		if _, ps := data.Entity(args, d.Data.Projections, entity); ps != nil {
			return nil // no infrastructure here
		}
		for cursor := ""; ; {
			res, err := data.Find(args, d.Data, data.Query{Entity: entity, Limit: 500, Cursor: cursor})
			if err != nil {
				return log.Wrap(err)
			}
			for _, r := range res.Records {
				id := str(r[data.MetaID])
				switch {
				case !strings.HasPrefix(id, prefix):
				case entity == controlplane.EntityUnit:
					err = rootSend(ctx, d, "record.delete", id, map[string]any{"entity": entity})
				case str(r["status"]) != "absent":
					err = rootSend(ctx, d, "record.update", id, map[string]any{"entity": entity, "set": map[string]any{"status": "absent"}})
				}
				if err != nil {
					return err
				}
			}
			if cursor = res.Next; cursor == "" {
				break
			}
		}
	}
	return nil
}

// choosePool is the first active pool by name that serves the tenant and
// has room; with none, a problem when pools serve it but are full, and no
// problem when none serves it.
func choosePool(ctx context.Context, d WorkerDeps, tenant uint64, counted bool) (map[string]json.RawMessage, string, error) {
	rargs := controlplane.RootArgs(features.ServiceArgs{Ctx: ctx})
	res, err := data.Find(rargs, d.Data, data.Query{Entity: controlplane.EntityWorkerPool})
	if err != nil {
		return nil, "", nil // the root tenant has no infrastructure app: no pools
	}
	var pools []map[string]json.RawMessage
	for _, p := range res.Records {
		var ts []uint64
		_ = json.Unmarshal(p["tenants"], &ts)
		if str(p["status"]) == "closed" || !slices.Contains(ts, tenant) || str(p["host"]) == "" {
			continue
		}
		pools = append(pools, p)
	}
	if len(pools) == 0 {
		return nil, "", nil
	}
	slices.SortFunc(pools, func(a, b map[string]json.RawMessage) int { return strings.Compare(str(a["name"]), str(b["name"])) })
	for _, p := range pools {
		insts, err := data.Find(rargs, d.Data, data.Query{Entity: controlplane.EntityInstance, Where: map[string]json.RawMessage{"host": p["host"]}})
		if err != nil {
			return nil, "", err
		}
		n := 0
		for _, i := range insts.Records {
			if strings.HasPrefix(str(i[data.MetaID]), WorkerPrefix) && str(i["status"]) != "absent" {
				n++
			}
		}
		most := 10
		if raw := p["maxWorkers"]; len(raw) > 0 && string(raw) != "null" {
			var f float64
			if json.Unmarshal(raw, &f) == nil {
				most = int(f)
			}
		}
		if n < most {
			return p, "", nil
		}
	}
	return nil, "every worker pool serving this tenant is full", nil
}

// poolOn is the name of the first pool by name on a host that serves the
// tenant, the one choosePool gave its worker.
func poolOn(ctx context.Context, d WorkerDeps, tenant uint64, host string) string {
	res, err := data.Find(controlplane.RootArgs(features.ServiceArgs{Ctx: ctx}), d.Data, data.Query{Entity: controlplane.EntityWorkerPool})
	if err != nil {
		return ""
	}
	var names []string
	for _, p := range res.Records {
		var ts []uint64
		_ = json.Unmarshal(p["tenants"], &ts)
		if str(p["host"]) == host && slices.Contains(ts, tenant) {
			names = append(names, str(p["name"]))
		}
	}
	slices.Sort(names)
	if len(names) == 0 {
		return ""
	}
	return names[0]
}

// rootSend sends a record command in the root tenant as its service
// principal, keyed by what it does so a retry commits once; a create of a
// record that exists is done.
func rootSend(ctx context.Context, d WorkerDeps, typ, target string, args map[string]any) error {
	raw, _ := json.Marshal(args)
	res := d.Bus.Execute(bus.Request{ServiceArgs: controlplane.RootArgs(features.ServiceArgs{Ctx: ctx}),
		ID: fmt.Sprintf("asgw-%s-%s-%d", strings.ReplaceAll(typ, ".", "-"), target, features.NewTSID()), Type: typ, Target: target, Args: raw, Actor: "assignments"})
	switch {
	case res.Common.Code < 300:
		return nil
	case typ == "record.create" && (res.Common.Code == 409 || len(res.Problems) > 0 && res.Problems[0].Path == "target" && strings.Contains(res.Problems[0].Message, "already")):
		return nil // made by another pass
	case typ == "record.delete" && res.Common.ErrorCode == "record_not_found":
		return nil
	}
	return log.Code("worker_refused").Errorf("%s %s: %s %+v", typ, target, res.Common.Message, res.Problems)
}

// report sends assignments.worker.set when the worker's state, host,
// instance or problem changed.
func report(ctx context.Context, d WorkerDeps, tenant uint64, a map[string]json.RawMessage, w map[string]any) error {
	var old map[string]any
	_ = json.Unmarshal(a["worker"], &old)
	same := old != nil
	for _, k := range []string{"state", "host", "instance", "problem", "pool"} {
		if fmt.Sprint(old[k]) != fmt.Sprint(orEmpty(w[k])) {
			same = false
		}
	}
	if same {
		return nil
	}
	id := str(a[data.MetaID])
	raw, _ := json.Marshal(map[string]any{"worker": w})
	res := d.Bus.Execute(bus.Request{ServiceArgs: tenantArgs(ctx, tenant), ID: fmt.Sprintf("asgw-report-%s-%d", id, features.NewTSID()),
		Type: AppID + ".worker.set", Target: id, Args: raw, Actor: "assignments"})
	if res.Common.Code >= 300 {
		return log.Code("worker_report_refused").Errorf("cannot report %s's worker: %s %+v", id, res.Common.Message, res.Problems)
	}
	return nil
}

func orEmpty(v any) any {
	if v == nil {
		return ""
	}
	return v
}
