package connections

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"slices"
	"strconv"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/nats-io/nats.go/jetstream"
)

// Secrets never travel in a command's arguments past the bus's Seal: a
// value sent in connection.create or connection.update is put in the
// SecretStore under a new version and replaced by {"$ref": <version>},
// which is what is decided, committed and logged. The SecretStore's
// placeholder (sealed ciphertext, or a Vault version) is kept in KV
// cx_secrets_<tenant> at <connection>.<field>.<version>, so any process
// can resolve it. Older versions stay, so undoing an update restores the
// secret it replaced; deleting the connection purges them.

// refKey is the reference a sealed secret takes in arguments and events.
const refKey = "$ref"

func secretRef(tenant uint64, connection, field, version string) config.SecretRef {
	return config.SecretRef{Scope: "tenant/" + strconv.FormatUint(tenant, 10), Section: "connections/" + connection, Path: field + "/" + version}
}

func secretsKV(ctx context.Context, js jetstream.JetStream, tenant uint64) (jetstream.KeyValue, error) {
	return connectors.KV(ctx, js, natsd.KV(jetstream.KeyValueConfig{Bucket: connectors.SecretsBucket(tenant), History: 1,
		Description: "Connection secrets' SecretStore placeholders: <connection>.<field>.<version>, never values (forge 07c)"}))
}

// secretArg is one secret in arguments: a value to seal, a reference to
// keep (an undo's), "" to keep the current one, or nil to clear it.
type secretArg struct {
	value   string
	ref     string
	clear   bool
	present bool
}

func readSecretArgs(raw json.RawMessage) (map[string]secretArg, error) {
	out := map[string]secretArg{}
	if len(raw) == 0 || string(raw) == "null" {
		return out, nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("secrets must be an object of field → value")
	}
	for k, v := range m {
		if !live.ValidToken(k) {
			return nil, fmt.Errorf("%q is not a secret field", k)
		}
		var s string
		var ref map[string]string
		switch {
		case string(v) == "null":
			out[k] = secretArg{clear: true, present: true}
		case json.Unmarshal(v, &s) == nil:
			if s != "" {
				out[k] = secretArg{value: s, present: true}
			}
		case json.Unmarshal(v, &ref) == nil && ref[refKey] != "":
			if !live.ValidToken(ref[refKey]) {
				return nil, fmt.Errorf("secrets.%s names no version", k)
			}
			out[k] = secretArg{ref: ref[refKey], present: true}
		default:
			return nil, fmt.Errorf("secrets.%s must be a string", k)
		}
	}
	return out, nil
}

// seal is the commands' Seal: secret values go to the SecretStore and the
// arguments keep their references. The caller's access is checked first,
// so a refused command stores nothing. given says that a person gives the
// secrets, who then needs a second step of their own (forge 88l-4).
func seal(deps func() Deps, create, given bool) func(s live.Sealing) (json.RawMessage, *live.Problem) {
	return func(s live.Sealing) (json.RawMessage, *live.Problem) {
		var a map[string]json.RawMessage
		if err := json.Unmarshal(s.Args, &a); err != nil {
			return nil, &live.Problem{Path: "args", Message: err.Error()}
		}
		if create && given && len(a["secretsFrom"]) > 0 { // another connection's own keys (forge 83b-1)
			more, p := secretsFrom(s, deps(), a)
			if p != nil {
				return nil, p
			}
			a["secrets"] = more
			delete(a, "secretsFrom")
			s.Args, _ = json.Marshal(a)
		}
		raw, ok := a["secrets"]
		if !ok {
			return s.Args, nil
		}
		secrets, err := readSecretArgs(raw)
		if err != nil {
			return nil, &live.Problem{Path: "secrets", Message: err.Error()}
		}
		d := deps()
		ctx, tenant := s.Context(), s.Principal.TenantID
		if create {
			owner := OwnerTenant
			var o struct{ Owner, Type string }
			_ = json.Unmarshal(s.Args, &o)
			if o.Owner != OwnerTenant {
				owner = OwnerOf(s.Principal)
			}
			group := ""
			if d.Registry != nil && owner == OwnerTenant {
				if t, ok, _ := d.Registry.Type(ctx, tenant, o.Type); ok {
					group = t.Type.Group
				}
			}
			if err := Check(s.ServiceArgs, Connection{ID: s.Target.ID, Owner: owner, Group: group}, "manage"); err != nil && owner == OwnerTenant {
				return nil, &live.Problem{Code: "forbidden", Message: err.Error()}
			}
		} else {
			c, ok, err := Get(ctx, d.Projections, tenant, s.Target.ID)
			if err != nil {
				return nil, &live.Problem{Message: err.Error()}
			}
			if !ok {
				return nil, &live.Problem{Code: "connection_not_found", Message: fmt.Sprintf("there is no connection %s", s.Target.ID)}
			}
			if err := CheckAccess(s.ServiceArgs, c, "manage"); err != nil {
				return nil, &live.Problem{Code: "forbidden", Message: err.Error()}
			}
		}
		if given {
			if p := mayKeep(s.ServiceArgs, len(secrets) > 0); p != nil {
				return nil, p
			}
		}
		out := map[string]any{}
		for field, sa := range secrets {
			switch {
			case sa.clear:
				out[field] = nil
			case sa.ref != "":
				out[field] = map[string]string{refKey: sa.ref}
			case s.Dry:
				out[field] = map[string]string{refKey: "dry"}
			default:
				version := strconv.FormatUint(features.NewTSID(), 10)
				if err := putSecret(ctx, d, tenant, s.Target.ID, field, version, sa.value); err != nil {
					log.With("connection", s.Target.ID).Error(ctx, err, "a connection secret could not be stored")
					return nil, &live.Problem{Code: "secret_not_stored", Path: "secrets." + field, Message: "the secret could not be stored; try again"}
				}
				out[field] = map[string]string{refKey: version}
			}
		}
		a["secrets"], _ = json.Marshal(out)
		sealed, _ := json.Marshal(a)
		return sealed, nil
	}
}

func putSecret(ctx context.Context, d Deps, tenant uint64, connection, field, version, value string) error {
	if d.Secrets == nil {
		return errors.New("there is no secret store")
	}
	stored, err := d.Secrets.Put(ctx, secretRef(tenant, connection, field, version), value)
	if err != nil {
		return err
	}
	kv, err := secretsKV(ctx, d.Projections.JetStream(), tenant)
	if err != nil {
		return err
	}
	raw, _ := json.Marshal(stored)
	_, err = kv.Put(ctx, connection+"."+field+"."+version, raw)
	return err
}

// hasSecret reports whether a version of a secret is stored.
func hasSecret(ctx context.Context, d Deps, tenant uint64, connection, field, version string) bool {
	if version == "dry" {
		return true
	}
	kv, err := secretsKV(ctx, d.Projections.JetStream(), tenant)
	if err != nil {
		return false
	}
	_, err = kv.Get(ctx, connection+"."+field+"."+version)
	return err == nil
}

// secretValue reads a secret's value.
func secretValue(ctx context.Context, d Deps, tenant uint64, connection, field, version string) (string, error) {
	kv, err := secretsKV(ctx, d.Projections.JetStream(), tenant)
	if err != nil {
		return "", err
	}
	e, err := kv.Get(ctx, connection+"."+field+"."+version)
	if err != nil {
		return "", err
	}
	var stored map[string]any
	if err := json.Unmarshal(e.Value(), &stored); err != nil {
		return "", err
	}
	return d.Secrets.Get(ctx, secretRef(tenant, connection, field, version), stored)
}

// purgeSecrets forgets every version of a deleted connection's secrets.
func purgeSecrets(ctx context.Context, d Deps, tenant uint64, connection string) error {
	kv, err := secretsKV(ctx, d.Projections.JetStream(), tenant)
	if err != nil {
		return err
	}
	keys, err := kv.ListKeysFiltered(ctx, connection+".>")
	if err != nil {
		return err
	}
	for k := range keys.Keys() {
		rest := k[len(connection)+1:]
		if i := lastDot(rest); i > 0 && d.Secrets != nil {
			field, version := rest[:i], rest[i+1:]
			if err := d.Secrets.Delete(ctx, secretRef(tenant, connection, field, version)); err != nil {
				return err
			}
		}
		if err := kv.Purge(ctx, k); err != nil {
			return err
		}
	}
	return nil
}

func lastDot(s string) int {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == '.' {
			return i
		}
	}
	return -1
}

// Settings are a connection's settings with its secrets in place, for an
// adapter opening a session: never for a client, a log or a tool.
func Settings(ctx context.Context, d Deps, tenant uint64, c Connection) (json.RawMessage, error) {
	out := map[string]any{}
	for k, v := range c.Settings {
		out[k] = v
	}
	if _, ok := c.Secrets[OAuthSecret]; ok {
		var t Tokens
		var err error
		if d.Tokens != nil {
			t, err = d.Tokens.Access(ctx, d, tenant, c)
		} else {
			t, _, _, err = ReadTokens(ctx, d, tenant, c)
		}
		if err != nil {
			return nil, err
		}
		for k, v := range accessSettings(t) {
			out[k] = v
		}
	}
	for field, version := range c.Secrets {
		if field == OAuthSecret {
			continue // never the refresh token (forge 26a-1)
		}
		if field == HookSecret { // only the service's signing secret (forge 26b-2)
			if k := readHook(ctx, d, tenant, c); k.Secret != "" {
				out["hookSecret"] = k.Secret
			}
			continue
		}
		v, err := secretValue(ctx, d, tenant, c.ID, field, version)
		if err != nil {
			return nil, log.Wrapf(err, "the secret %s of connection %s cannot be read", field, c.ID)
		}
		out[field] = v
	}
	if c.Hook != nil && c.Hook.URL != "" { // for a bot's install link or package (forge 26j-3d)
		out["hookUrl"] = c.Hook.URL
	}
	if err := resolveRefs(ctx, d, tenant, c.Type, out); err != nil {
		return nil, err
	}
	return json.Marshal(out)
}

// mayKeep refuses a person who gives a connection a secret, or changes one
// that has any, without a second step of their own (forge 88l-4).
func mayKeep(args features.ServiceArgs, asked bool) *live.Problem {
	if !asked {
		return nil
	}
	err := identity.MayKeepSecrets(args.Context(), args.Principal)
	if err == nil {
		return nil
	}
	if !identity.NeedsStep(err) {
		log.Error(args.Context(), err, "whether a connection's secret may be kept is unknown")
		return &live.Problem{Message: "that could not be checked; try again"}
	}
	return &live.Problem{Code: identity.NeedsSecondStep, Path: "secrets", Message: identity.NeedsSecondStepText}
}

// secretsFrom are a create's secrets with those of the connection it names
// under them: the keys a person gave once, for the second bank or account
// at the same service (forge 83b-1). It must be theirs to manage and of
// the same type, and what the server keeps for it (a sign-in, a hook) is
// never copied.
func secretsFrom(s live.Sealing, d Deps, a map[string]json.RawMessage) (json.RawMessage, *live.Problem) {
	bad := func(format string, args ...any) *live.Problem {
		return &live.Problem{Path: "secretsFrom", Message: fmt.Sprintf(format, args...)}
	}
	var id, typ string
	if json.Unmarshal(a["secretsFrom"], &id) != nil || id == "" {
		return nil, bad("must name a connection")
	}
	_ = json.Unmarshal(a["type"], &typ)
	ctx, tenant := s.Context(), s.Principal.TenantID
	c, ok, err := Get(ctx, d.Projections, tenant, id)
	if err != nil {
		return nil, bad("connection %s cannot be read", id)
	}
	if !ok || CheckAccess(s.ServiceArgs, c, "manage") != nil {
		return nil, bad("there is no connection %s of yours", id)
	}
	if c.Type != typ {
		return nil, bad("connection %s is of another type", c.Name)
	}
	// Before anything is read: the values never leave this function but to
	// be sealed again
	if p := mayKeep(s.ServiceArgs, true); p != nil {
		return nil, p
	}
	given := map[string]json.RawMessage{}
	if raw := a["secrets"]; len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &given); err != nil {
			return nil, &live.Problem{Path: "secrets", Message: "secrets must be an object of field → value"}
		}
	}
	for field, version := range c.Secrets {
		if _, ok := given[field]; ok || slices.Contains(SystemSecrets, field) {
			continue
		}
		v, err := secretValue(ctx, d, tenant, c.ID, field, version)
		if err != nil {
			log.With("connection", c.ID).Error(ctx, err, "a connection's secret could not be read to be copied")
			return nil, bad("the keys of connection %s cannot be read", c.Name)
		}
		given[field], _ = json.Marshal(v)
	}
	out, _ := json.Marshal(given)
	return out, nil
}
