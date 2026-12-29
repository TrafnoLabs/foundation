package connections

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/hooks"
	connectorsnodes "github.com/SgtFlame/foundation/backend/features/connectors/nodes"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/metrics"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
	"github.com/nats-io/nats.go/jetstream"
)

// Event sources, Foundation's side (forge 07c): cx_sources lists each
// connection on which an installed trigger listens (On connector event
// with its contract, unfiltered or filtered to it) and that is neither
// disabled, errored, paused nor unusable by the trigger's app. Every
// process computes the same list from the projections and writes only
// what differs, on each connection or install event and every minute, so
// no process leads and any may do it.

// listener is an installed trigger's On connector event.
type listener struct {
	app        string
	contract   string // id@version
	connection string // "" for every one
}

// listeners are the tenant's installed triggers on connector events.
func listeners(ctx context.Context, d Deps, tenant uint64) ([]listener, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	entries, err := d.Projections.Watch(ctx, tenant, installs.Projector, installs.TargetType+".*")
	if err != nil {
		return nil, err
	}
	var out []listener
	for e := range entries {
		if e == nil {
			break
		}
		var in apps.Install
		if e.Deleted || json.Unmarshal(e.Value.Value, &in) != nil || !in.Installed() {
			continue
		}
		for _, tr := range in.Version.Manifest.Triggers {
			_, g, ok := in.Version.Trigger(tr.ID)
			if !ok {
				continue
			}
			if l, ok := listenerOf(in.App, g); ok {
				out = append(out, l)
			}
		}
	}
	return out, nil
}

func listenerOf(app string, g cognition.Graph) (listener, bool) {
	for _, n := range g.Nodes {
		if n.Type != connectorsnodes.On {
			continue
		}
		var c connectorsnodes.OnConfig
		if json.Unmarshal(n.Config, &c) != nil || c.Contract == "" {
			return listener{}, false
		}
		return listener{app: app, contract: c.Contract, connection: c.Connection}, true
	}
	return listener{}, false
}

// revision is what restarts a running source when it changes: the
// connection's settings, secrets and options.
func revision(c Connection) uint64 {
	raw, _ := json.Marshal([]any{c.Type, c.Settings, c.Secrets, c.Options})
	sum := sha256.Sum256(raw)
	return binary.BigEndian.Uint64(sum[:8])
}

// callbackEvents are the subscription names (else ids) of the events
// delivered by callback in the listened contracts, sorted, when t
// receives callbacks.
func callbackEvents(ctx context.Context, d Deps, tenant uint64, t connectors.Type, listened []string) ([]string, error) {
	if t.Receives == "" {
		return nil, nil
	}
	var out []string
	for _, ref := range listened {
		ci, ok, err := d.Registry.Contract(ctx, tenant, ref)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		for _, ev := range ci.Contract.Events {
			if slices.Contains(ev.Delivery, connectors.DeliveryCallback) {
				name := ev.Subscription
				if name == "" {
					name = ev.ID
				}
				out = append(out, name)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// Reconcile makes the tenant's cx_sources what its installs and
// connections say.
func Reconcile(ctx context.Context, d Deps, tenant uint64) error {
	var ls []listener
	var conns []Connection
	var err error
	if !tenancy.Closed(tenant) { // a suspended one is listened to again once it is lifted (forge 88k-5)
		if ls, err = listeners(ctx, d, tenant); err != nil {
			return err
		}
		if conns, err = list(ctx, d, tenant); err != nil {
			return err
		}
	}
	bad := 0
	for _, c := range conns {
		if c.Status == StatusError {
			bad++
		}
	}
	failing.Set(float64(bad), metrics.Tenant(tenant))
	want := map[string]connectors.Source{}
	held := map[string]map[string]bool{} // app → the connections its records hold (forge 07n)
	for _, c := range conns {
		if c.Status != StatusOK || c.Options.Paused {
			continue
		}
		t, ok, err := d.Registry.Type(ctx, tenant, c.Type)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		var contracts []string
		for _, l := range ls {
			if !slices.Contains(t.Type.Contracts, l.contract) || (l.connection != "" && l.connection != c.ID) || slices.Contains(contracts, l.contract) {
				continue
			}
			as := features.ServiceArgs{Ctx: ctx, Principal: features.AppPrincipal(tenant, l.app)}
			if CheckAccess(as, c, "use") != nil {
				h, ok := held[l.app]
				if !ok {
					if h, err = Held(ctx, d, tenant, l.app); err != nil {
						return err
					}
					held[l.app] = h
				}
				if !h[c.ID] {
					continue
				}
			}
			contracts = append(contracts, l.contract)
		}
		slices.Sort(contracts)
		if t.Type.Receives != "" {
			// its hook, registered for the callback events triggers listen to (forge 26b-1, 26b-2)
			events, err := callbackEvents(ctx, d, tenant, t.Type, contracts)
			if err != nil {
				return err
			}
			if err := syncHook(ctx, d, tenant, c, events); err != nil {
				log.With("connection", c.ID).Warn(ctx, "the hook of connection %s is not registered yet: %v", c.ID, err)
			}
		}
		if len(contracts) == 0 {
			continue
		}
		want[connectors.SourceKey(tenant, c.ID)] = connectors.Source{Tenant: tenant, Connection: c.ID, Type: c.Type, Contracts: contracts,
			PollInterval: c.Options.PollInterval, Since: c.Options.Since, Revision: revision(c)}
	}
	kv, err := connectors.SourcesKV(ctx, d.Projections.JetStream())
	if err != nil {
		return err
	}
	have := map[string]connectors.Source{}
	keys, err := kv.ListKeysFiltered(ctx, connectors.SourceKey(tenant, "*"))
	if err != nil {
		return err
	}
	for k := range keys.Keys() {
		if e, err := kv.Get(ctx, k); err == nil {
			var s connectors.Source
			if json.Unmarshal(e.Value(), &s) == nil {
				have[k] = s
			}
		}
	}
	for k := range have {
		if _, ok := want[k]; !ok {
			if err := kv.Delete(ctx, k); err != nil {
				return err
			}
		}
	}
	for k, s := range want {
		if old, ok := have[k]; ok {
			s.At = old.At
			a, _ := json.Marshal(old)
			b, _ := json.Marshal(s)
			if bytes.Equal(a, b) {
				continue
			}
		}
		s.At = time.Now().UTC()
		raw, _ := json.Marshal(s)
		if _, err := kv.Put(ctx, k, raw); err != nil {
			return err
		}
	}
	return nil
}

// Follower is the follower that keeps cx_sources and purges deleted
// connections' secrets.
const Follower = "connectors.sources"

// HoldersFollower makes the sources again when a record of a type with a
// connection field changes, since an app may use the connections its own
// records hold (forge 07n question 4).
const HoldersFollower = "connectors.holders"

// Start keeps each tenant's sources: a follower on connection and install
// events (one durable consumer shared by every process) and a pass every
// minute, until ctx ends. tenants lists the tenants to serve.
func Start(ctx context.Context, d func() Deps, tenants func() ([]uint64, error)) {
	served := map[uint64]bool{}
	var mu sync.Mutex
	serve := func(tenant uint64) {
		mu.Lock()
		defer mu.Unlock()
		if served[tenant] {
			return
		}
		subjects := []string{
			live.Target{Area: live.AreaDefinitions, Type: TargetType, ID: "*"}.Subjects(tenant),
			live.Target{Area: live.AreaDefinitions, Type: installs.TargetType, ID: "*"}.Subjects(tenant),
		}
		err := d().Projections.Follow(ctx, tenant, live.AreaDefinitions, Follower, "Keeps the list of connections that are listened to.", subjects, func(e live.Event) error {
			return followed(ctx, d(), tenant, e)
		})
		if err != nil {
			log.Error(ctx, err, "connections: cannot follow the connections of tenant %d", tenant)
			return
		}
		// Only changes from now on: the minute's pass covers what came before
		err = d().Projections.FollowNew(ctx, tenant, live.AreaRecords, HoldersFollower, "Watches which records hold a connection, for its event sources.", []string{fmt.Sprintf("evt.%d.%s.>", tenant, live.AreaRecords)}, func(e live.Event) error {
			return holderChanged(ctx, d(), tenant, e)
		})
		if err != nil {
			log.Error(ctx, err, "connections: cannot follow the records holding connections in tenant %d", tenant)
			return
		}
		served[tenant] = true
	}
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		ids, err := tenants()
		if err != nil && ctx.Err() == nil {
			log.Warn(ctx, "connections: cannot list the tenants: %v", err)
		}
		for _, t := range ids {
			serve(t)
			if err := Reconcile(ctx, d(), t); err != nil && ctx.Err() == nil {
				log.Warn(ctx, "connections: cannot keep the event sources of tenant %d: %v", t, err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// holderChanged makes the sources again after a change to a record of a
// type with a connection field, once the projection has it.
func holderChanged(ctx context.Context, d Deps, tenant uint64, e live.Event) error {
	types, err := data.PublishedTypes(ctx, data.Deps{Projections: d.Projections}, tenant)
	if err != nil {
		return err
	}
	holds := false
	for _, t := range types {
		if t.ID == e.Target.Type {
			holds = HoldsConnections(t)
		}
	}
	if !holds {
		return nil
	}
	if _, err := d.Projections.WaitFor(ctx, tenant, data.Projector, e.Target.Key(), e.Seq, 10*time.Second); err != nil {
		return err
	}
	return Reconcile(ctx, d, tenant)
}

// followed handles one connection or install event: once the projection
// has it, the sources are made again; a deleted connection's secrets are
// forgotten.
func followed(ctx context.Context, d Deps, tenant uint64, e live.Event) error {
	projector := Projector
	if e.Target.Type == installs.TargetType {
		projector = installs.Projector
	}
	if _, err := d.Projections.WaitFor(ctx, tenant, projector, e.Target.Key(), e.Seq, 10*time.Second); err != nil {
		return err
	}
	if e.Target.Type == TargetType && e.Type == EventDeleted {
		if err := cleanUp(ctx, d, tenant, e.Target.ID); err != nil {
			return err
		}
		if err := purgeSecrets(ctx, d, tenant, e.Target.ID); err != nil {
			return err
		}
		if err := hooks.Drop(ctx, d.Projections.JetStream(), tenant, e.Target.ID); err != nil {
			return err
		}
	}
	if e.Target.Type == installs.TargetType {
		if err := disableRemoved(ctx, d, tenant, e); err != nil {
			return err
		}
	}
	return Reconcile(ctx, d, tenant)
}

// disableRemoved disables the connections of scripted types an install
// event took away (forge 07d): all of an uninstalled app's, and those an
// upgrade's version no longer declares. Enabling one again is the user's
// choice once the type is back.
func disableRemoved(ctx context.Context, d Deps, tenant uint64, e live.Event) error {
	var removed []string
	in, ok := installs.Get(ctx, d.Projections, tenant, e.Target.ID)
	if !ok {
		return nil
	}
	switch e.Type {
	case installs.EventUninstalled:
		for _, k := range in.Version.Manifest.Connectors {
			removed = append(removed, k.TypeID(in.App))
		}
	case installs.EventUpgraded:
		var c struct {
			From int `json:"from"`
		}
		_ = json.Unmarshal(e.Data, &c)
		args := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(tenant)}
		old, ok := manifests.GetVersion(args, d.Projections, in.App, c.From)
		if !ok {
			return nil
		}
		for _, k := range old.Manifest.Connectors {
			if _, still := in.Version.Connector(k.Name); !still {
				removed = append(removed, k.TypeID(in.App))
			}
		}
	}
	if len(removed) == 0 {
		return nil
	}
	conns, err := list(ctx, d, tenant)
	if err != nil {
		return err
	}
	for _, c := range conns {
		if !slices.Contains(removed, c.Type) || c.Status == StatusDisabled {
			continue
		}
		args := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(tenant)}
		res := d.Bus.Execute(bus.Request{ServiceArgs: args, ID: fmt.Sprintf("removed-%d-%s", e.Seq, c.ID), Type: "connection.disable", Target: c.ID, Args: json.RawMessage(`{}`)})
		if res.Common.Code >= 300 {
			log.With("connection", c.ID).Warn(ctx, "connection %s of the removed type %s could not be disabled: %s", c.ID, c.Type, res.Common.Message)
		}
	}
	return nil
}

// ContributeTrigger registers On connector event as a trigger event: a
// trigger's durable consumer on CX_<tenant>, filtered by its contract,
// event and connection. A trigger filtered to a connection its app may
// not use is refused (it does not run, and says why); an unfiltered one
// skips the events of connections its app may not use.
func ContributeTrigger(reg *extensions.Registry, deps func() Deps) {
	livenodes.TriggerEvents.Register(reg, livenodes.TriggerEvent{
		Descriptor: extensions.Descriptor{ID: connectorsnodes.On, Source: "connectors"},
		Subjects: func(args features.ServiceArgs, _ string, config json.RawMessage) (live.Area, []string, error) {
			var c connectorsnodes.OnConfig
			if err := json.Unmarshal(config, &c); err != nil {
				return "", nil, fmt.Errorf("On connector event's config cannot be read: %v", err)
			}
			id, version, err := connectors.ParseRef(c.Contract)
			if err != nil || version == 0 {
				return "", nil, fmt.Errorf("On connector event needs a contract id@version, not %q", c.Contract)
			}
			if !live.ValidToken(connectors.Token(c.Event)) || c.Event == "" {
				return "", nil, fmt.Errorf("On connector event needs an event, not %q", c.Event)
			}
			if c.Connection != "" {
				conn, ok, err := Get(args.Context(), deps().Projections, args.Principal.TenantID, c.Connection)
				if err != nil {
					return "", nil, err
				}
				if !ok {
					return "", nil, fmt.Errorf("there is no connection %s", c.Connection)
				}
				if deps().CheckUse(args, conn) != nil {
					return "", nil, fmt.Errorf("the app may not use connection %s, so a trigger cannot start on its events", conn.Name)
				}
			}
			return connectors.EventArea, []string{connectors.EventSubjectsOf(args.Principal.TenantID, c.Connection, id, c.Event)}, nil
		},
		Stream: func(ctx context.Context, js jetstream.JetStream, tenant uint64) (jetstream.Stream, error) {
			return connectors.EventStream(ctx, js, tenant)
		},
		Accept: func(args features.ServiceArgs, config json.RawMessage, e live.Event) bool {
			c, ok, err := Get(args.Context(), deps().Projections, args.Principal.TenantID, e.Target.ID)
			if err != nil || !ok || deps().CheckUse(args, c) != nil {
				return false
			}
			_, ok = correlated(args, deps(), config, e)
			return ok
		},
		Inputs: func(args features.ServiceArgs, config json.RawMessage, e live.Event) (cognition.Values, error) {
			var payload map[string]any
			_ = json.Unmarshal(e.Data, &payload)
			var c connectorsnodes.OnConfig
			_ = json.Unmarshal(config, &c)
			out := cognition.Values{}
			for k, v := range payload {
				out[k] = v
			}
			out["connection"] = e.Target.ID
			out["event"] = map[string]any{"contract": c.Contract, "name": e.Type, "id": e.CommandID, "payload": payload, "at": e.Time}
			if c.Correlate != nil {
				rec, _ := correlated(args, deps(), config, e)
				out["record"] = rec
			}
			return out, nil
		},
	})
}

// correlated is the record a correlated trigger's event names (forge
// 26b-2): ok without correlate; else the record of its entity whose field
// holds the event's correlation key, read as the trigger's principal.
func correlated(args features.ServiceArgs, d Deps, config json.RawMessage, e live.Event) (map[string]any, bool) {
	var c connectorsnodes.OnConfig
	_ = json.Unmarshal(config, &c)
	if c.Correlate == nil {
		return nil, true
	}
	var payload map[string]any
	_ = json.Unmarshal(e.Data, &payload)
	key := connectorsnodes.CorrelationKey(payload, c.CorrelateKey)
	if key == nil || c.CorrelateKey == "" || d.Correlate == nil {
		return nil, false
	}
	rec, ok, err := d.Correlate(args, c.Correlate.Entity, c.Correlate.Field, key)
	if err != nil {
		log.With("connection", e.Target.ID).Warn(args.Context(), "the record correlated with event %s could not be read: %v", e.CommandID, err)
		return nil, false
	}
	return rec, ok
}

// failing is read by every process, so take the most of them, not the sum.
var failing = metrics.Gauge("axiom_connection_failing", "Connections to outside services that need attention, such as a sign-in that ended; every process tells the same number.", "tenant")
