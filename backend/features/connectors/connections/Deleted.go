package connections

import (
	"context"
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/live"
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
