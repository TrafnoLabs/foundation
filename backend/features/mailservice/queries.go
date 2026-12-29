package mailservice

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// The live queries.
const (
	Query        = "mail.service"
	TenantsQuery = "mail.tenants"
)

// Named is a tenant by name.
type Named struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Domain is a service as its tenant sees it.
type Domain struct {
	Domain       string `json:"domain"`
	Sending      bool   `json:"sending"`
	Receiving    bool   `json:"receiving"`
	State        string `json:"state"`
	Note         string `json:"note,omitempty"`
	MailboxLimit int    `json:"mailboxLimit"`
	StorageMB    int    `json:"storageMB"`
	HourlyLimit  int    `json:"hourlyLimit"`
	// Most is how many people one message may go to, and MostLater one of a
	// letter to a group, which leaves room for other mail (forge 7r-5).
	Most      int `json:"most"`
	MostLater int `json:"mostLater"`
	Mailboxes int `json:"mailboxes"`
	// Unknown is the mailbox mail for addresses nobody has goes to.
	Unknown string `json:"unknown,omitempty"`
}

// View is what the caller may see of their tenant's mail: its domains, and
// every mailbox for a mail administrator, their own for anybody else.
type View struct {
	Manager   bool     `json:"manager"`
	Domains   []Domain `json:"domains"`
	Mailboxes []Shown  `json:"mailboxes"`
	// Mine are the caller's own, which they may connect.
	Mine []Shown `json:"mine"`
	// Host is the mail server's name, for a phone or a mail program.
	Host string `json:"host,omitempty"`
}

// Look works out the caller's view.
func Look(args features.ServiceArgs, d Deps) (View, error) {
	st := d.settings(args.Context())
	v := View{Manager: MayManage(args) == nil, Domains: []Domain{}, Mailboxes: []Shown{}, Mine: []Shown{}, Host: st.Host}
	all, err := Of(args, d, args.Principal.TenantID)
	if err != nil {
		return v, err
	}
	me := strconv.FormatUint(args.Principal.UserID, 10)
	for _, s := range all {
		unknown := ""
		if i := slices.IndexFunc(s.Mailboxes, func(m Mailbox) bool { return m.ID == s.CatchAll }); i >= 0 {
			unknown = s.Mailboxes[i].Address
		}
		v.Domains = append(v.Domains, Domain{Unknown: unknown, Domain: s.Domain, Sending: s.Sending, Receiving: s.Receiving, State: s.State, Note: s.Note,
			MailboxLimit: s.MailboxLimit, StorageMB: s.StorageMB, HourlyLimit: s.HourlyLimit, Most: most(st, s), MostLater: mostLater(st, s), Mailboxes: len(s.Mailboxes)})
		for _, m := range s.Mailboxes {
			x := stateOf(s, m)
			if u, err := strconv.ParseUint(m.Person, 10, 64); err == nil && d.Person != nil {
				x.PersonName = d.Person(args.Context(), u)
			}
			x.Passwords = d.PasswordsOf(args.Context(), s, m.ID)
			mine := args.Principal.Kind == features.PrincipalUser && m.Person == me
			if mine {
				v.Mine = append(v.Mine, x)
			}
			if mine || v.Manager {
				v.Mailboxes = append(v.Mailboxes, x)
			}
		}
	}
	return v, nil
}

// rootFeed is a subscription whose changes are followed in the
// Infrastructure tenant, where the services are kept.
type rootFeed struct{ live.Feed }

func (f rootFeed) Args() features.ServiceArgs { return root(f.Feed.Args()) }

func contributeQueries(reg *extensions.Registry, deps func() Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: Query, Source: source}, Title: "Mail on Axiom's servers",
		Description: "The caller's tenant's mail on Axiom's own servers: {manager (whether they may make mailboxes), domains: [{domain, sending, receiving, state (new, preparing, ready, problem, off), note, mailboxLimit, storageMB, hourlyLimit, most (people one message may go to), mostLater (the same for one of a letter to a group), mailboxes, unknown (the mailbox that gets mail for addresses nobody has)}], mailboxes: [{id, address, aliases, name, person (a user's id, absent for a shared one), personName, on, madeAt, domain, state (ready, waiting, off, problem), note, passwords: [{id, name, createdAt, usedAt}] (its device passwords, never what they are)}], mine, host (the mail server for phones and mail programs)}. mailboxes are all for a mail administrator and the caller's own for others; mine are the caller's own. No domains when a super administrator turned it on for none.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			d := deps()
			args := f.Args()
			look := func() (map[string]json.RawMessage, error) {
				v, err := Look(args, d)
				if err != nil {
					return nil, err
				}
				raw, _ := json.Marshal(v)
				out := map[string]json.RawMessage{}
				return out, json.Unmarshal(raw, &out)
			}
			if !d.here(args) || args.Principal.Guest {
				f.Snapshot(View{Domains: []Domain{}, Mailboxes: []Shown{}, Mine: []Shown{}}, nil)
				<-f.Context().Done()
				return nil
			}
			return data.RerunKeys(rootFeed{f}, d.Records, []string{Entity}, look)
		},
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: TenantsQuery, Source: source}, Title: "Tenants mail can be turned on for",
		Description: "Every tenant, for a super administrator choosing whose domain it is: {tenants: [{id, name}]} by name. Empty for anybody else.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			d := deps()
			var changed <-chan struct{}
			if d.TenantsChanged != nil {
				c, err := d.TenantsChanged(f.Context())
				if err != nil {
					return err
				}
				changed = c
			}
			for {
				out := []Named{}
				if d.Tenants != nil && May(f.Args()) == nil {
					l, err := d.Tenants(f.Context())
					if err != nil {
						return log.Wrap(err)
					}
					out = append(out, l...)
				}
				f.Snapshot(map[string]any{"tenants": out}, nil)
				select {
				case <-f.Context().Done():
					return nil
				case <-changed:
				}
			}
		},
	})
}

// tenantOf reads a tenant said by id or by its exact name.
func (d Deps) tenantOf(ctx context.Context, s string) (uint64, error) {
	if id, err := strconv.ParseUint(s, 10, 64); err == nil {
		return id, nil
	}
	if d.Tenants != nil && s != "" {
		l, err := d.Tenants(ctx)
		if err != nil {
			return 0, log.Wrap(err)
		}
		found := uint64(0)
		for _, t := range l {
			if t.Name == s {
				if found != 0 {
					return 0, refuse("which_tenant", "two tenants are called %s: say its id", s)
				}
				found, _ = strconv.ParseUint(t.ID, 10, 64)
			}
		}
		if found != 0 {
			return found, nil
		}
	}
	return 0, refuse("tenant_not_found", "there is no tenant %q", s)
}
