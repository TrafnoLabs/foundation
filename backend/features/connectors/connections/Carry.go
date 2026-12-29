package connections

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/nats-io/nats.go/jetstream"
)

// A connection moves with what it is for to another tenant of the person
// who keeps it (forge 7t-1): it is made there under the same id, its
// secrets read and sealed again on the server, and the old one is deleted
// afterwards without signing it out at its service.

// Refused is a command's refusal, in words a person may read.
type Refused struct {
	Code    string
	Message string
}

func (r Refused) Error() string { return r.Message }

func refusedBy(res bus.Result) error {
	if res.Common.Code < 300 {
		return nil
	}
	if res.Common.Code >= 500 {
		return log.Errorf("%s", res.Common.Message)
	}
	r := Refused{Code: res.Common.ErrorCode, Message: res.Common.Message}
	if len(res.Problems) > 0 {
		r.Message = res.Problems[0].Message
		if c := res.Problems[0].Code; c != "" {
			r.Code = c
		}
	}
	return r
}

// Carry makes connection id of tenant from in to's tenant, as to's
// principal, who becomes its owner. Its event source is paused. settings,
// when given, changes the settings on their way: those that name an item of
// the old tenant's configuration come as that item. One that is there
// already is left as it is, but for a sign-in it lacks.
func Carry(ctx context.Context, d Deps, from uint64, to features.ServiceArgs, id string, settings func(typ string, s map[string]any) error) error {
	c, ok, err := Get(ctx, d.Projections, from, id)
	if err != nil {
		return err
	}
	if !ok {
		return Refused{Code: "connection_not_found", Message: "one of its connections is gone"}
	}
	have, ok, err := Get(ctx, d.Projections, to.Principal.TenantID, id)
	if err != nil {
		return err
	}
	if !ok {
		out := map[string]any{}
		for k, v := range c.Settings {
			out[k] = v
		}
		if err := resolveRefs(ctx, d, from, c.Type, out); err != nil {
			return err
		}
		if settings != nil {
			if err := settings(c.Type, out); err != nil {
				return err
			}
		}
		secrets := map[string]string{}
		for field, version := range c.Secrets {
			if slices.Contains(SystemSecrets, field) {
				continue
			}
			if secrets[field], err = secretValue(ctx, d, from, id, field, version); err != nil {
				return log.Wrapf(err, "the secret %s of connection %s cannot be read", field, id)
			}
		}
		opts := c.Options
		opts.Paused = true
		args := map[string]any{"type": c.Type, "name": c.Name, "owner": "me", "settings": out, "options": opts}
		if len(secrets) > 0 {
			args["secrets"] = secrets
		}
		if err := send(d, to, "connection.create", id, args); err != nil {
			return err
		}
		if have, _, err = Get(ctx, d.Projections, to.Principal.TenantID, id); err != nil {
			return err
		}
	}
	if _, signed := c.Secrets[OAuthSecret]; signed && have.Secrets[OAuthSecret] == "" {
		return CarrySignIn(ctx, d, from, to, id)
	}
	return nil
}

// CarrySignIn gives connection id of to's tenant the sign-in the one of the
// same id has in from, when that is the newer: a service may take back the
// old tokens when it gives new ones.
func CarrySignIn(ctx context.Context, d Deps, from uint64, to features.ServiceArgs, id string) error {
	src, ok, err := Get(ctx, d.Projections, from, id)
	if err != nil || !ok {
		return err
	}
	t, _, ok, err := ReadTokens(ctx, d, from, src)
	if err != nil || !ok {
		return err
	}
	dst, ok, err := Get(ctx, d.Projections, to.Principal.TenantID, id)
	if err != nil || !ok {
		return err
	}
	have, _, ok, err := ReadTokens(ctx, d, to.Principal.TenantID, dst)
	if err != nil {
		return err
	}
	if ok && !t.ExpiresAt.After(have.ExpiresAt) {
		return nil
	}
	raw, err := json.Marshal(t)
	if err != nil {
		return err
	}
	return send(d, to, "connection.setTokens", id, map[string]any{"secrets": map[string]string{OAuthSecret: string(raw)}, "account": src.Account})
}

// SetPaused stops or starts a connection's event source.
func SetPaused(d Deps, args features.ServiceArgs, id string, paused bool) error {
	c, ok, err := Get(args.Context(), d.Projections, args.Principal.TenantID, id)
	if err != nil || !ok || c.Options.Paused == paused {
		return err
	}
	c.Options.Paused = paused
	return send(d, args, "connection.update", id, map[string]any{"options": c.Options})
}

// Switch disables a connection or enables it again.
func Switch(d Deps, args features.ServiceArgs, id string, on bool) error {
	c, ok, err := Get(args.Context(), d.Projections, args.Principal.TenantID, id)
	if err != nil || !ok || (c.Status != StatusDisabled) == on {
		return err
	}
	if on {
		return send(d, args, "connection.enable", id, map[string]any{})
	}
	return send(d, args, "connection.disable", id, map[string]any{})
}

// Remove deletes a connection and with it its secrets. With moved, its
// sign-in goes on elsewhere, so it is not taken back at its service.
func Remove(d Deps, args features.ServiceArgs, id string, moved bool) error {
	ctx, tenant := args.Context(), args.Principal.TenantID
	_, ok, err := Get(ctx, d.Projections, tenant, id)
	if err != nil || !ok {
		return err
	}
	if moved {
		kv, err := secretsKV(ctx, d.Projections.JetStream(), tenant)
		if err != nil {
			return err
		}
		if _, err := kv.Put(ctx, movedKey(id), []byte("1")); err != nil {
			return log.Wrap(err)
		}
	}
	return send(d, args, "connection.delete", id, map[string]any{})
}

// movedKey marks a connection whose sign-in goes on in another tenant, in
// its secrets bucket; purgeSecrets removes it with the secrets.
func movedKey(connection string) string { return connection + "._moved" }

func hasMoved(ctx context.Context, d Deps, tenant uint64, connection string) (bool, error) {
	kv, err := secretsKV(ctx, d.Projections.JetStream(), tenant)
	if err != nil {
		return false, err
	}
	_, err = kv.Get(ctx, movedKey(connection))
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return false, nil
	}
	return err == nil, err
}

func send(d Deps, args features.ServiceArgs, command, target string, v map[string]any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return refusedBy(d.Bus.Execute(bus.Request{ServiceArgs: args, ID: "carry-" + strconv.FormatUint(features.NewTSID(), 10), Type: command, Target: target, Actor: live.ActorMove, Args: raw}))
}
