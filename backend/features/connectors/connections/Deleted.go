package connections

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

// A deleted connection is cleaned up at its service before its secrets
// are forgotten (forge 26a-1 and 26b-2's leftovers): the follower marks it
// deleting, so cx.resolve still answers for it from its last state while
// its adapter removes the hook it registered, then revokes its OAuth
// tokens at the provider, then purges its secrets (the mark with them).
// Each step is tried once: a service that cannot be reached keeps a hook
// or a token the connection can no longer use, which is logged.

// deletingKey marks a connection being cleaned up in its secrets bucket;
// purgeSecrets removes it with the secrets.
func deletingKey(connection string) string { return connection + "._deleting" }

// TokenRevoker revokes a deleted connection's tokens at their provider
// (connectors/oauth.Tokens, when it is Deps.Tokens).
type TokenRevoker interface {
	Revoke(ctx context.Context, d Deps, tenant uint64, c Connection, t Tokens) error
}

// lastState folds a connection's events up to its deletion: the state it
// had when it was deleted.
func lastState(ctx context.Context, d Deps, tenant uint64, id string) (Connection, bool, error) {
	var state, last json.RawMessage
	var failed error
	err := d.Projections.History(ctx, tenant, live.Target{Area: live.AreaDefinitions, Type: TargetType, ID: id}, func(e live.Event) bool {
		if e.Type == EventDeleted {
			last, state = state, nil
			return true
		}
		next, err := fold(live.Fold{Key: TargetType + "." + id, State: state, Event: e})
		if err != nil {
			failed = err
			return false
		}
		state = next
		return true
	})
	if err == nil {
		err = failed
	}
	if err != nil || state != nil || last == nil {
		return Connection{}, false, err // gone for good, or not deleted
	}
	var c Connection
	if err := json.Unmarshal(last, &c); err != nil {
		return Connection{}, false, err
	}
	return c, true, nil
}

// deleting reads a connection being cleaned up, for cx.resolve.
func deleting(ctx context.Context, d Deps, tenant uint64, id string) (Connection, bool) {
	kv, err := secretsKV(ctx, d.Projections.JetStream(), tenant)
	if err != nil {
		return Connection{}, false
	}
	if _, err := kv.Get(ctx, deletingKey(id)); err != nil {
		return Connection{}, false
	}
	c, ok, err := lastState(ctx, d, tenant, id)
	return c, ok && err == nil
}

// cleanUp removes a deleted connection's hook at its service and revokes
// its tokens, before its secrets are purged.
func cleanUp(ctx context.Context, d Deps, tenant uint64, id string) error {
	c, ok, err := lastState(ctx, d, tenant, id)
	if err != nil || !ok {
		return err
	}
	kv, err := secretsKV(ctx, d.Projections.JetStream(), tenant)
	if err != nil {
		return err
	}
	if _, err := kv.Put(ctx, deletingKey(id), []byte("1")); err != nil {
		return err
	}
	l := log.With("connection", id)
	if c.Hook != nil && c.Hook.Registered {
		if kept := readHook(ctx, d, tenant, c); kept.Registration != nil {
			rep := askRegister(ctx, d, tenant, c, connectors.RegisterRequest{Op: connectors.HookUnregister, Registration: kept.Registration})
			if rep.Error != nil && rep.Error.Code != connectors.CodeNotFound {
				l.Warn(ctx, "the hook of deleted connection %s was not removed at its service: %s", id, rep.Error.Message)
			}
		}
	}
	moved, err := hasMoved(ctx, d, tenant, id) // its sign-in goes on in another tenant (forge 7t-1)
	if err != nil {
		return err
	}
	if r, ok := d.Tokens.(TokenRevoker); ok && !moved {
		if t, _, has, err := ReadTokens(ctx, d, tenant, c); err == nil && has {
			if IsLink(t.Provider) { // the service forgets it (forge 83b-1)
				if rep := AskLink(ctx, d, tenant, c, connectors.LinkRequest{Op: connectors.LinkUnlink}); rep.Error != nil && rep.Error.Code != connectors.CodeNotFound {
					l.Warn(ctx, "the sign-in of deleted connection %s was not taken back at its service: %s", id, rep.Error.Message)
				}
			} else if err := r.Revoke(ctx, d, tenant, c, t); err != nil {
				l.Warn(ctx, "the sign-in of deleted connection %s was not revoked at its provider: %s", id, err.Error())
			}
		}
	}
	return nil
}

// Forget deletes every connection a person has of their own and erases what
// the tenant kept of it (forge 88k-9b): their account was deleted. It may be
// run again, and finds what an earlier run left. Before the last trace goes,
// also is given their ids, for what else names them.
func Forget(ctx context.Context, d Deps, tenant, user uint64, also func(ids []string) error) error {
	ids, there, err := ofPerson(ctx, d, tenant, user)
	if err != nil || len(ids) == 0 {
		return err
	}
	for _, id := range there {
		rep := d.Bus.Execute(bus.Request{ServiceArgs: features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(tenant)}, ID: "leaving-" + strconv.FormatUint(features.NewTSID(), 10),
			Type: "connection.delete", Target: id, Args: json.RawMessage(`{}`), Actor: "removal"})
		if rep.Common.Code >= 300 && rep.Common.Code != http.StatusNotFound {
			return log.With("connection", id).Errorf("the connection cannot be deleted: %s", rep.Common.Message)
		}
	}
	// The follower ends it at its service first, with its last secrets
	waited, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if err := d.Projections.Passed(waited, tenant, live.AreaDefinitions); err != nil {
		return err
	}
	if err := also(ids); err != nil {
		return err
	}
	return d.Projections.EraseTargets(ctx, tenant, Projector, TargetType, ids, false)
}

// Kept are the connections of a person's own a tenant still knows of.
func Kept(ctx context.Context, d Deps, tenant, user uint64) ([]string, error) {
	ids, _, err := ofPerson(ctx, d, tenant, user)
	return ids, err
}

func ofPerson(ctx context.Context, d Deps, tenant, user uint64) (ids, there []string, err error) {
	err = d.Projections.Known(ctx, tenant, live.AreaDefinitions, TargetType, EventCreated, func(id string, e live.Event) error {
		var c Connection
		if json.Unmarshal(e.Data, &c) != nil || UserOf(c.Owner) != user {
			return nil
		}
		ids = append(ids, id)
		_, ok, err := d.Projections.Get(ctx, tenant, Projector, TargetType+"."+id)
		if ok {
			there = append(there, id)
		}
		return err
	})
	return ids, there, err
}
