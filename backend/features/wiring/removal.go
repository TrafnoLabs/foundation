package wiring

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/assignments"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/controlplane"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/leaving"
	"github.com/SgtFlame/foundation/backend/features/identity/removal"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/mailservice"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/nats-io/nats.go/jetstream"
)

// Removing deleted tenants (forge 88k-10): every process hears within
// seconds which were deleted, and one at a time removes what is due.
func init() {
	var reg *extensions.Registry
	Register(Feature{
		Name: "removal",
		Contribute: func(r *extensions.Registry, env *Env) error {
			reg = r
			removal.Contribute(r)
			removal.ContributeStores(r, func() removal.Stores { return *env.Storage })
			contributeRemovalParts(r, env)
			return nil
		},
		Start: func(ctx context.Context, env *Env) error {
			if env == nil || env.Identity == nil || env.Storage == nil {
				return nil
			}
			return startRemoval(ctx, reg, env)
		},
	})
}

func startRemoval(ctx context.Context, reg *extensions.Registry, env *Env) error {
	gdb := env.Identity.DB
	log := logging.In("identity").Tags("removal")
	// After a restore: whoever was deleted since the backup is not let in
	// again. What cannot be done is said, and the server starts: people wait
	if n, err := removal.ApplySince(ctx, gdb); err != nil {
		log.Error(ctx, err, "not everything deleted after the restored backup was deleted again: look at Administration › Tenants › Deleted and Administration › Users")
	} else if n > 0 {
		log.Info(ctx, "%d tenants and people deleted or brought back after the restored backup are so again", n)
	}
	// Before anything of a tenant runs
	if err := identity.HearRemovals(ctx, gdb); err != nil {
		return err
	}
	r := &removal.Remover{DB: gdb, Registry: reg, Forget: env.Forget, Tell: func(ctx context.Context, u identity.User) error {
		return leaving.Keeper{DB: gdb}.TellGone(ctx, u)
	}, Automatic: func(ctx context.Context) bool {
		if env.Config == nil {
			return false
		}
		s, err := config.Read[removal.Settings](env.Config, deploymentArgs(ctx), removal.SectionID)
		return err == nil && s.Automatic
	}}
	go func() {
		tick := time.NewTicker(5 * time.Second)
		defer tick.Stop()
		looked := false
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			if env.Work.Held() { // a restored server changes nothing outside yet
				if err := identity.HearRemovals(ctx, gdb); err != nil && ctx.Err() == nil {
					log.Warn(ctx, "the deleted tenants cannot be read: %v", err)
				}
				continue
			}
			if !looked {
				looked = true
				if n, err := removal.Leftovers(ctx, *env.Storage, time.Now().UTC()); err != nil {
					log.Warn(ctx, "cannot look for what earlier deleted tenants left: %v", err)
				} else if n > 0 {
					log.Info(ctx, "%d earlier deleted tenants still have data: Administration › Tenants › Deleted lists them", n)
				}
			}
			if err := r.Sweep(ctx); err != nil && ctx.Err() == nil {
				log.Warn(ctx, "removing deleted tenants: %v", err)
			}
		}
	}()
	return nil
}

// contributeRemovalParts contributes what of a tenant is kept outside the
// server's own stores, or in the root tenant's records.
func contributeRemovalParts(reg *extensions.Registry, env *Env) {
	part := func(order int, id, title string, end func(ctx context.Context, tenant uint64) error, quiet, remove bool) {
		p := removal.Part{Descriptor: extensions.Descriptor{ID: id, Order: order, Source: "identity"}, Title: title}
		if quiet {
			p.Quiet = end
		}
		if remove {
			p.Remove = end
		}
		removal.Parts.Register(reg, p)
	}
	root := func(ctx context.Context) foundation.ServiceArgs {
		return foundation.ServiceArgs{Ctx: ctx, Principal: foundation.ServicePrincipal(foundation.RootTenantID)}
	}
	// has tells whether the root tenant keeps records of a type at all
	has := func(ctx context.Context, entity string) bool {
		d := env.RecordDeps()
		if d.Projections == nil {
			return false
		}
		_, ps := data.Entity(root(ctx), d.Projections, entity)
		return ps == nil
	}
	part(10, "sources", "What watches its connections", func(ctx context.Context, t uint64) error {
		kv, err := env.Storage.JetStream.KeyValue(ctx, connectors.SourcesBucket)
		if err != nil {
			if err == jetstream.ErrBucketNotFound {
				return nil
			}
			return err
		}
		keys, err := kv.ListKeys(ctx)
		if err != nil {
			return err
		}
		for key := range keys.Keys() {
			if natsd.KeyOf(key, t) {
				if err := kv.Purge(ctx, key); err != nil {
					return err
				}
			}
		}
		return nil
	}, true, false)
	part(20, "workers", "The containers its agents work in", func(ctx context.Context, t uint64) error {
		if !has(ctx, controlplane.EntityInstance) {
			return nil
		}
		d := env.RecordDeps()
		p, _ := d.Projections.(*project.Projections)
		return assignments.StopWorkers(ctx, assignments.WorkerDeps{Projections: p, Data: d, Bus: d.Bus}, t)
	}, true, true)
	part(30, "mail", "Its mail on Axiom's servers", func(ctx context.Context, t uint64) error {
		if !has(ctx, mailservice.Entity) {
			return nil
		}
		return mailservice.End(root(ctx), env.MailService(), t)
	}, false, true)
	part(40, "bulkmail", "Its bulk mail", func(ctx context.Context, t uint64) error {
		if !has(ctx, "infraBulkMail") {
			return nil
		}
		return env.BulkMail().End(ctx, t)
	}, false, true)
	part(950, "account", "Its place in the message store", func(ctx context.Context, t uint64) error {
		if !has(ctx, controlplane.EntityNatsAcct) {
			return nil
		}
		d := env.RecordDeps()
		res, err := data.Find(root(ctx), d, data.Query{Entity: controlplane.EntityNatsAcct, Where: map[string]json.RawMessage{"tenant": json.RawMessage(strconv.Quote(strconv.FormatUint(t, 10)))}, Limit: 10})
		if err != nil {
			return err
		}
		for _, r := range res.Records {
			var id string
			_ = json.Unmarshal(r[data.MetaID], &id)
			raw, _ := json.Marshal(map[string]any{"entity": controlplane.EntityNatsAcct})
			got := d.Bus.Execute(bus.Request{ServiceArgs: root(ctx), ID: "removal-" + strconv.FormatUint(foundation.NewTSID(), 10), Type: "record.delete", Target: id, Args: raw, Actor: "removal"})
			if got.Common.Code >= 300 && got.Common.Code != 404 {
				return logging.In("identity").Code("account_kept").Errorf("cannot remove the account record %s: %s", id, got.Common.Message)
			}
		}
		return nil
	}, false, true)
}
