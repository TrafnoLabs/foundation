package shared

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/mailbulk"
	"github.com/SgtFlame/foundation/backend/features/mailbulk/ses"
)

// TypeID is the connector type: a tenant's connection of it has no
// settings, since the account is the deployment's.
const TypeID = "mail.shared"

// The tags of a message that say whose it is when something happens to it.
const (
	tagTenant     = "axiomTenant"
	tagConnection = "axiomConnection"
)

// Type is mail.shared.
func Type() connectors.Type {
	return connectors.Type{
		ID: TypeID, Contracts: []string{mailbulk.ContractRef}, Source: connectors.SourceBuiltin, Settings: json.RawMessage(`{"type":"object","properties":{}}`),
		Meta: connectors.Meta{Title: "Axiom's bulk mail", Description: "Marketing email through Axiom's own servers, for tenants whose plan has it: implements mail.bulk@1 without an account anywhere else. Each tenant sends only from domains it shows to be its own, up to its monthly limit, and is paused by itself when too many addresses bounce or too many people complain. Not for cold outreach.", Tags: []string{"email", "bulk", "marketing", "axiom"}},
	}
}

// Impl is the adapter implementation; deps is read late.
func Impl(deps func() Deps) adapter.Impl {
	return adapter.Impl{Type: TypeID, Open: func(_ adapter.Context, conn adapter.Connection) (adapter.Session, error) {
		return &session{conn: conn, deps: deps, done: map[string]any{}}, nil
	}}
}

type session struct {
	conn adapter.Connection
	deps func() Deps

	mu   sync.Mutex
	done map[string]any // by a batch's key, for one asked again
}

func (*session) Close() error { return nil }

// Watch gives nothing: what happens to a message comes through the
// deployment's own address (Receive), to whoever sent it.
func (*session) Watch(ctx adapter.Context, _ json.RawMessage, _ func(adapter.Event) error) error {
	<-ctx.Done()
	return nil
}

func (s *session) Call(ctx adapter.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	out, err := s.call(ctx, op, args)
	if err == nil {
		return json.Marshal(out)
	}
	var ce *connectors.Error
	if errors.As(err, &ce) {
		return nil, ce
	}
	log.With("bulkTenant", s.conn.Tenant).Error(ctx, err, "bulk mail failed")
	return nil, connectors.Errorf(connectors.CodeUnavailable, "Axiom's bulk mail did not answer: try again")
}

func (s *session) call(ctx adapter.Context, op string, args json.RawMessage) (any, error) {
	d := s.deps()
	switch op {
	case "check":
		if err := d.mayUse(ctx, s.conn.Tenant); err != nil {
			return nil, err
		}
		_, err := d.approved(ctx)
		return map[string]any{"ok": err == nil}, err
	case "identity.status":
		var in struct{ Domain string }
		_ = json.Unmarshal(args, &in)
		domain, err := mailbulk.CleanDomain(in.Domain)
		if err != nil {
			return nil, err
		}
		return d.Status(ctx, s.conn.Tenant, domain)
	case "send":
		var in mailbulk.Send
		if err := json.Unmarshal(args, &in); err != nil {
			return nil, connectors.Errorf(connectors.CodeInvalid, "the arguments cannot be read: %v", err)
		}
		if err := mailbulk.CheckSend(in); err != nil {
			return nil, err
		}
		s.mu.Lock()
		out, ok := s.done[in.Key]
		s.mu.Unlock()
		if ok {
			return out, nil
		}
		res, err := d.send(ctx, s.conn, in)
		if err != nil {
			return nil, err
		}
		out = map[string]any{"results": res}
		s.mu.Lock()
		s.done[in.Key] = out
		s.mu.Unlock()
		return out, nil
	}
	return nil, connectors.Errorf(connectors.CodeNotSupported, "%s has no operation %s", TypeID, op)
}

// mayUse refuses a tenant that has no bulk mail.
func (d Deps) mayUse(ctx context.Context, tenant uint64) error {
	if !d.Here(ctx) {
		return connectors.Errorf(connectors.CodeInvalid, "Axiom's bulk mail is not set up on this server")
	}
	if trial.In(tenant) {
		return connectors.Errorf(connectors.CodeInvalid, "Axiom's bulk mail begins when the free trial ends. A bulk mail provider of your own that you connect works now. %s", trial.Lift)
	}
	a, err := d.Read(ctx, tenant)
	if err != nil {
		return err
	}
	ok, err := d.allowed(ctx, tenant, a)
	if err != nil {
		return err
	}
	if !ok {
		return connectors.Errorf(connectors.CodeInvalid, "your plan does not have Axiom's bulk mail: connect a bulk mail provider of your own, or ask whoever runs this Axiom")
	}
	return nil
}

func pausedError(why string) error {
	return connectors.Errorf(connectors.CodeInvalid, "your marketing email is paused, because %s. Ask whoever runs this Axiom", why)
}

func (d Deps) send(ctx adapter.Context, conn adapter.Connection, in mailbulk.Send) ([]mailbulk.Result, error) {
	tenant, domain := conn.Tenant, mailbulk.DomainOf(in.From)
	if err := d.mayUse(ctx, tenant); err != nil {
		return nil, err
	}
	a, err := d.Read(ctx, tenant)
	if err != nil {
		return nil, err
	}
	if a.Paused {
		return nil, pausedError(a.PausedWhy)
	}
	if !mailbulk.ValidAddress(in.From) {
		return nil, connectors.Errorf(connectors.CodeInvalid, "from is an address like news@example.com")
	}
	own, err := d.domain(ctx, domain)
	if err != nil {
		return nil, err
	}
	if own.Tenant != text(tenant) {
		if id, err := d.Status(ctx, tenant, domain); err != nil {
			return nil, err
		} else if !id.Verified {
			return nil, connectors.Errorf(connectors.CodeInvalid, "%s is not ready to send from: publish its DNS records first", domain)
		}
	}
	if len(in.Recipients) > 1 {
		for _, r := range in.Recipients {
			if !slices.ContainsFunc(slices.Collect(maps.Keys(r.Headers)), func(k string) bool { return strings.EqualFold(k, "List-Unsubscribe") }) {
				return nil, connectors.Errorf(connectors.CodeInvalid, "marketing email needs a way to unsubscribe: every recipient needs a List-Unsubscribe header")
			}
		}
	}
	ok, err := d.approved(ctx)
	if err != nil {
		return nil, err
	}
	if !ok && len(in.Recipients) > 1 {
		return nil, connectors.Errorf(connectors.CodeInvalid, "Axiom's bulk mail is not open yet: Amazon has not approved it")
	}
	x, err := d.open(ctx)
	if err != nil {
		return nil, err
	}
	limit, err := d.monthly(ctx, a)
	if err != nil {
		return nil, err
	}
	want := len(in.Recipients)
	granted, at, err := d.take(ctx, tenant, want, limit)
	if err != nil {
		return nil, err
	}
	out := []mailbulk.Result{}
	if granted > 0 {
		some := in
		some.Recipients = in.Recipients[:granted]
		out, err = x.Send(ctx, some, ses.As{Tenant: sesTenant(text(tenant)), Tags: map[string]string{tagTenant: text(tenant), tagConnection: conn.ID}})
		accepted := 0
		for _, r := range out {
			if r.Status == mailbulk.Accepted {
				accepted++
			}
		}
		// Also when the caller has gone
		kept := context.WithoutCancel(ctx)
		if e := d.giveBack(kept, tenant, granted-accepted, at); e != nil {
			log.Error(kept, e, "cannot give back %d emails to tenant %d", granted-accepted, tenant)
		}
		if accepted > 0 && d.Count != nil {
			d.Count(ctx.Args, "send", int64(accepted))
		}
		if errors.Is(err, ses.ErrStopped) {
			const why = "Amazon, which carries it, stopped it for its bounces or complaints"
			if err := d.pause(kept, tenant, ByAmazon, why); err != nil {
				return nil, err
			}
			return nil, pausedError(why)
		}
		if err != nil {
			return nil, err
		}
	}
	for _, r := range in.Recipients[granted:] {
		out = append(out, mailbulk.Result{Key: r.Key, Status: mailbulk.Deferred, Reason: "this month's emails are used up"})
	}
	return out, nil
}
