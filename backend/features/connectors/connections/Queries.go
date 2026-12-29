package connections

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/hooks"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/nats-io/nats.go/jetstream"
)

// ContributeAccess declares the connection resource type: a user's own
// connection is theirs (Owned, fenced from tenant grants by their user
// segment), a tenant connection is the grants'.
func ContributeAccess(reg *extensions.Registry) {
	authz.ResourceTypes.Register(reg, authz.ResourceType{
		Descriptor: extensions.Descriptor{ID: "connection", Source: "connectors", Order: 96}, Title: "Connections", Parent: "tenant",
		Owned: true, Fence: "user",
		Actions: []authz.Action{
			{Name: "read", Title: "See connections: their type, settings without secrets and status", Class: authz.ClassRead},
			{Name: "use", Title: "Call a connection, and let a trigger run on its events", Class: authz.ClassExecute},
			{Name: "manage", Title: "Create, change and delete the tenant's connections", Class: authz.ClassAdmin},
		},
	})
	// A connector type's access group (forge 07f): tenant connections of
	// its types live under tenant:<t>/connectors:<group>, where a role
	// scoped to it reaches them and no others. It has no actions of its own.
	authz.ResourceTypes.Register(reg, authz.ResourceType{
		Descriptor: extensions.Descriptor{ID: "connectors", Source: "connectors", Order: 97}, Title: "Connector groups", Parent: "tenant",
		Actions: []authz.Action{},
	})
}

// list reads every connection of the tenant.
func list(ctx context.Context, d Deps, tenant uint64) ([]Connection, error) {
	return All(ctx, d.Projections, tenant)
}

// All reads every connection of the tenant, by name, with no access
// check: callers check (List) or limit what they give (scripted's
// Connections of type).
func All(ctx context.Context, store live.Store, tenant uint64) ([]Connection, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	entries, err := store.Watch(ctx, tenant, Projector, TargetType+".*")
	if err != nil {
		return nil, err
	}
	var out []Connection
	for e := range entries {
		if e == nil {
			break
		}
		if e.Deleted {
			continue
		}
		var c Connection
		if json.Unmarshal(e.Value.Value, &c) == nil {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Name < out[j].Name || (out[i].Name == out[j].Name && out[i].ID < out[j].ID)
	})
	return out, nil
}

// List is the connections the principal may read, of a type or of types
// implementing a contract when given.
func List(args features.ServiceArgs, d Deps, typ, contract string) ([]View, error) {
	all, err := list(args.Context(), d, args.Principal.TenantID)
	if err != nil {
		return nil, err
	}
	implements := map[string]bool{}
	out := []View{}
	for _, c := range all {
		if typ != "" && c.Type != typ {
			continue
		}
		if contract != "" {
			ok, seen := implements[c.Type]
			if !seen {
				if t, found, _ := d.Registry.Type(args.Context(), args.Principal.TenantID, c.Type); found {
					ok = slices.Contains(t.Type.Contracts, contract)
				}
				implements[c.Type] = ok
			}
			if !ok {
				continue
			}
		}
		if CheckAccess(args, c, "read") != nil {
			continue
		}
		out = append(out, ViewOf(c))
	}
	return out, nil
}

// rerun sends read's value, then again each time the connections change
// (and every few seconds, for what lives outside the projection), when it
// differs.
func rerun(f live.Feed, d Deps, every time.Duration, read func(ctx context.Context) (any, error)) error {
	ctx := f.Context()
	updates, err := d.Projections.Updates(ctx, f.Args().Principal.TenantID, Projector, TargetType+".*")
	if err != nil {
		return err
	}
	v, err := read(ctx)
	if err != nil {
		return err
	}
	last, _ := json.Marshal(v)
	f.Snapshot(json.RawMessage(last), live.Position{})
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-updates:
		case <-tick.C:
		}
		v, err := read(ctx)
		if err != nil {
			continue
		}
		raw, _ := json.Marshal(v)
		if bytes.Equal(raw, last) {
			continue
		}
		last = raw
		f.Change(live.Delta{Op: "replace", Value: raw}, live.Position{})
	}
}

// SourceView is an event source as the Jobs view lists it.
type SourceView struct {
	Connection string            `json:"connection"`
	Name       string            `json:"name"`
	Type       string            `json:"type"`
	Contracts  []string          `json:"contracts"`
	Online     bool              `json:"online"` // an adapter serves its type
	Holder     *connectors.Lease `json:"holder,omitempty"`
	Cursor     *time.Time        `json:"cursorAt,omitempty"`
	LastEvent  string            `json:"lastEvent,omitempty"`
}

// Sources are the tenant's event sources with who runs each.
func Sources(ctx context.Context, d Deps, tenant uint64) ([]SourceView, error) {
	js := d.Projections.JetStream()
	skv, err := connectors.SourcesKV(ctx, js)
	if err != nil {
		return nil, err
	}
	lkv, err := connectors.LeasesKV(ctx, js)
	if err != nil {
		return nil, err
	}
	ckv, err := connectors.CursorsKV(ctx, js)
	if err != nil {
		return nil, err
	}
	out := []SourceView{}
	keys, err := skv.ListKeysFiltered(ctx, connectors.SourceKey(tenant, "*"))
	if err != nil {
		return nil, err
	}
	for k := range keys.Keys() {
		e, err := skv.Get(ctx, k)
		if err != nil {
			continue
		}
		var src connectors.Source
		if json.Unmarshal(e.Value(), &src) != nil {
			continue
		}
		v := SourceView{Connection: src.Connection, Type: src.Type, Contracts: src.Contracts}
		if c, ok, _ := Get(ctx, d.Projections, tenant, src.Connection); ok {
			v.Name = c.Name
		}
		if t, ok, _ := d.Registry.Type(ctx, tenant, src.Type); ok {
			v.Online = t.Online
		}
		if le, err := lkv.Get(ctx, k); err == nil {
			var l connectors.Lease
			if json.Unmarshal(le.Value(), &l) == nil {
				v.Holder = &l
			}
		}
		if ce, err := ckv.Get(ctx, k); err == nil {
			var c connectors.Cursor
			if json.Unmarshal(ce.Value(), &c) == nil {
				v.Cursor, v.LastEvent = &c.At, c.LastEvent
			}
		} else if !errors.Is(err, jetstream.ErrKeyNotFound) {
			return nil, err
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func contributeQueries(reg *extensions.Registry, deps func() Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "connections.list", Source: "connectors"}, Title: "Connections",
		Description: "The connections you may read: {connections: [{id, name, type, owner (tenant or user:<id>), settings, secrets {<field>: {set}}, status (ok, error, disabled), lastError, checkedAt, options {pollInterval, since, paused}}]}, of one connector type or of the types implementing a contract when given. Secrets are never shown.",
		Params: json.RawMessage(`{"type":"object","properties":{
  "type":{"type":"string","description":"Only connections of this connector type"},
  "contract":{"type":"string","description":"Only connections whose type implements this contract, id@version"}}}`),
		Examples: []json.RawMessage{json.RawMessage(`{"contract":"mail.mailbox@1"}`)},
		Action:   "connection.read",
		Model:    live.ModelMay,
		Run: func(f live.Feed) error {
			var p struct{ Type, Contract string }
			if len(f.Params()) > 0 {
				_ = json.Unmarshal(f.Params(), &p)
			}
			d := deps()
			return rerun(f, d, 5*time.Second, func(ctx context.Context) (any, error) {
				args := f.Args()
				args.Ctx = ctx
				views, err := List(args, d, p.Type, p.Contract)
				return map[string]any{"connections": views}, err
			})
		},
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "connections.describe", Source: "connectors"}, Title: "Describe a connection",
		Description: "One connection: {connection: {id, name, type, owner, settings, secrets {<field>: {set}}, status, lastError, checkedAt, options}} (null once deleted), with its type's metadata as type (a type with a link has link {title, note?, leaving?, code?}: connection.signIn opens a page of its service, or takes the code {title, note?, page?} that the service gives its person) and, to those who manage it, its OAuth provider as oauth {provider, title, appPage? (where an account lets the registered app reach more)} when its type signs in with one, and its callback hook as hook {id, path} once a trigger listens to its callback events. Secrets are never shown.",
		Params:      json.RawMessage(`{"type":"object","properties":{"id":{"type":"string","description":"The connection's id"}},"required":["id"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"id":"123"}`)},
		Action:      "connection.read",
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p struct{ ID string }
			_ = json.Unmarshal(f.Params(), &p)
			d := deps()
			return rerun(f, d, 10*time.Second, func(ctx context.Context) (any, error) {
				args := f.Args()
				args.Ctx = ctx
				c, ok, err := Get(ctx, d.Projections, args.Principal.TenantID, p.ID)
				if err != nil {
					return nil, err
				}
				if !ok {
					return map[string]any{"connection": nil}, nil
				}
				if err := CheckAccess(args, c, "read"); err != nil {
					return nil, err
				}
				out := map[string]any{"connection": ViewOf(c)}
				if t, ok, _ := d.Registry.Type(ctx, args.Principal.TenantID, c.Type); ok {
					out["type"] = t
					if t.Type.OAuth != nil && d.Extensions != nil { // Sign in with … (forge 26a-1)
						settings, _ := json.Marshal(c.Settings)
						if ch, ok := t.Type.OAuth.For(settings); ok { // the connection's choice (forge 26a-2)
							if p, ok := connectors.OAuthProviderOf(d.Extensions, ch.Provider); ok {
								sign := map[string]any{"provider": p.ID, "title": p.Title}
								if d.Tokens != nil { // where it is let into more (forge 393e)
									if page := d.Tokens.AppPage(ctx, d, args.Principal.TenantID, p.ID); page != "" {
										sign["appPage"] = page
									}
								}
								out["oauth"] = sign
							}
						}
					}
				}
				if CheckAccess(args, c, "manage") == nil { // its hook, to those who manage it (forge 26b-1)
					if h, ok, _ := hooks.Of(ctx, d.Projections.JetStream(), args.Principal.TenantID, c.ID); ok {
						out["hook"] = map[string]any{"id": h.ID, "path": hooks.Path + h.ID}
					}
				}
				return out, nil
			})
		},
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "connectors.signInGuide", Source: "connectors"}, Title: "How to register with a provider",
		Description: "The page of the documentation that says how an administrator registers Axiom with an OAuth provider, so connections can sign in with it: {guide: {title, text (Markdown)}}, or {guide: null} when this server has none.",
		Params:      json.RawMessage(`{"type":"object","properties":{"provider":{"type":"string","description":"The provider's id, such as google"}},"required":["provider"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"provider":"google"}`)},
		Action:      "connection.read",
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p struct{ Provider string }
			_ = json.Unmarshal(f.Params(), &p)
			out := map[string]any{"guide": nil}
			if d := deps(); d.Extensions != nil {
				if g, ok := connectors.SignInGuideOf(f.Args(), d.Extensions, p.Provider); ok {
					out["guide"] = g
				}
			}
			raw, _ := json.Marshal(out)
			f.Snapshot(json.RawMessage(raw), live.Position{}) // it changes only with a release
			<-f.Context().Done()
			return nil
		},
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "connectors.sources", Source: "connectors"}, Title: "Event sources",
		Description: "The tenant's connector event sources (connections whose events an installed trigger listens to): {sources: [{connection, name, type, contracts, online (an adapter serves its type), holder {adapter, instance, host, since, lastError, lastErrorAt}, cursorAt, lastEvent}]}.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Action:      "job.manage",
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			d := deps()
			return rerun(f, d, 2*time.Second, func(ctx context.Context) (any, error) {
				s, err := Sources(ctx, d, f.Args().Principal.TenantID)
				return map[string]any{"sources": s}, err
			})
		},
	})
	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: "connection.test", Source: "connectors"}, Title: "Test a connection",
		Description: "Signs in to a connection's service and does nothing (its contract's check operation), recording its status. Ends with one result event {ok, error {code, message}}.",
		Run: func(c live.CallRun) *features.ServiceResponse {
			var a struct{ ID string }
			if err := json.Unmarshal(c.Args, &a); err != nil || a.ID == "" {
				return c.Fail(http.StatusBadRequest, log.Code("invalid_args").Errorf("connection.test needs an id"))
			}
			res, err := Test(c.ServiceArgs, deps(), a.ID)
			if err != nil {
				return c.Fail(http.StatusForbidden, err)
			}
			c.Emit("result", res)
			return nil
		},
	})
	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: "connection.secretCall", Source: "connectors"}, Title: "Send a secret to a connection",
		Description: "Sends an operation whose args hold a secret, such as unlocking a git.ssh connection's key with its passphrase (git.key@1 unlock), to a connection the caller may use. The browser sends it with {secret: true}; the args are kept nowhere. Args {connection, contract, operation, args}; ends with one result event {result} or {error {code, message, detail}}.",
		Run: func(c live.CallRun) *features.ServiceResponse {
			var a struct {
				Connection, Contract, Operation string
				Args                            json.RawMessage
			}
			if err := json.Unmarshal(c.Args, &a); err != nil || a.Connection == "" || a.Contract == "" || a.Operation == "" {
				return c.Fail(http.StatusBadRequest, log.Code("invalid_args").Errorf("connection.secretCall needs a connection, a contract and an operation"))
			}
			res, err := SecretCall(c.ServiceArgs, deps(), a.Connection, a.Contract, a.Operation, a.Args)
			var ce *connectors.Error
			switch {
			case errors.As(err, &ce):
				c.Emit("result", map[string]any{"error": ce})
			case err != nil:
				return c.Fail(http.StatusForbidden, err)
			default:
				c.Emit("result", map[string]any{"result": res})
			}
			return nil
		},
	})
	tools.Tools.Register(reg, tools.Tool{
		Descriptor: extensions.Descriptor{ID: "connection.test", Source: "connectors"}, Title: "Test a connection", Effect: tools.EffectExternal,
		Description: "Signs in to a connection's service and does nothing, to see whether its settings work; records its status. Gives {ok, error {code, message}}.",
		Input:       json.RawMessage(`{"type":"object","properties":{"id":{"type":"string","description":"The connection's id (connections.list)"}},"required":["id"]}`),
		Run: func(call tools.Call) (tools.Result, error) {
			a, err := tools.Decode[struct {
				ID string `json:"id"`
			}](call)
			if err != nil {
				return tools.Result{}, err
			}
			res, err := Test(call.ServiceArgs, deps(), a.ID)
			if err != nil {
				return tools.Result{}, err
			}
			summary := "The connection works."
			if !res.OK {
				summary = "The connection failed: " + strings.TrimSpace(res.Error.Code+" "+res.Error.Message)
			}
			raw, _ := json.Marshal(res)
			var content map[string]any
			_ = json.Unmarshal(raw, &content)
			return tools.Result{Content: content, Summary: summary}, nil
		},
	})
}
