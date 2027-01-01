package mailmove

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// Look is what the person sees before they move an account.
type Look struct {
	Address string `json:"address"`
	// Problem is why it cannot be moved now, whichever the tenant.
	Problem  string  `json:"problem,omitempty"`
	Tenants  []Place `json:"tenants"`
	Messages int     `json:"messages"`
	// Alone tells that Axiom may hold the only copy of its mail: a POP3
	// service forgets what was fetched, and a mailbox kept here has no
	// other.
	Alone bool `json:"alone,omitempty"`
	// Stays is why it cannot be removed now.
	Stays string `json:"stays,omitempty"`
	// Others are how many other people use the account and will lose it.
	Others int `json:"others"`
}

// Place is a tenant it could go to.
type Place struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Problem string `json:"problem,omitempty"` // why it cannot go there
}

// why is a refusal in words for the person; every other error is the
// server's.
func why(format string, a ...any) error {
	msg := fmt.Sprintf(format, a...)
	return log.Code("cannot_move").With("status", http.StatusConflict).Public(msg).New(msg)
}

func isWhy(err error) (string, bool) { return publicOf(err, "cannot_move") }

// subject is an account a person may move, as it is now.
type subject struct {
	id     string
	record data.Record
	conns  []connections.Connection
	gone   bool // it names a connection that is not there any more
}

func (s subject) address() string { return text(s.record, "address") }

// subject finds the account, and refuses who may not move it.
func (d Deps) subject(args features.ServiceArgs, id string) (subject, error) {
	ctx, p := args.Context(), args.Principal
	if p.Kind != features.PrincipalUser || p.UserID == 0 || p.Guest || p.WithinTenant {
		return subject{}, log.Code("not_a_person").With("status", http.StatusForbidden).New("only a person moves a mail account")
	}
	r, _, err := data.Get(args, d.Records, accountType, id)
	if err != nil {
		return subject{}, err
	}
	if r == nil {
		return subject{}, log.Code("account_not_found").With("status", http.StatusNotFound).New("there is no such mail account")
	}
	s := subject{id: id, record: r}
	me := strconv.FormatUint(p.UserID, 10)
	owner := text(r, "owner")
	switch {
	case text(r, "kind") == "shared" || owner == "":
		if !authz.IsOwner(ctx, p) {
			return s, log.Code("not_yours").With("status", http.StatusForbidden).Public("Only the tenant's Owner may move an account people share.").New("a shared account, moved by no owner")
		}
	case owner != me:
		return s, log.Code("not_yours").With("status", http.StatusForbidden).Public("Only the person whose account it is may move it.").New("another person's account")
	}
	for _, f := range connectionFields {
		cid := text(r, f)
		if cid == "" || slices.ContainsFunc(s.conns, func(c connections.Connection) bool { return c.ID == cid }) {
			continue
		}
		c, ok, err := connections.Get(ctx, d.Connections.Projections, p.TenantID, cid)
		if err != nil {
			return s, err
		}
		if !ok {
			s.gone = true
			continue
		}
		s.conns = append(s.conns, c)
	}
	return s, nil
}

// blocked is why the account cannot be moved now, wherever it goes.
func (d Deps) blocked(args features.ServiceArgs, s subject) error {
	ctx, tenant := args.Context(), args.Principal.TenantID
	tenants, err := d.Tenants(ctx, args.Principal.UserID)
	if err != nil {
		return err
	}
	for _, t := range tenants {
		if t.ID == tenant && t.KeepsIn {
			return why("Copying out of %s is turned off, and that holds for a mail account too. Its Owner decides that.", t.Name)
		}
	}
	if yes(s.record, "support") {
		return why("Its mail makes support tickets, which stay here. Switch that off in the account's settings first.")
	}
	if s.gone {
		return why("One of its connections is gone. Choose another in the account's settings first.")
	}
	for _, c := range s.conns {
		if c.Type == axiomMailType {
			return why("Its mailbox is on Axiom's servers, in a domain of this tenant, so it cannot leave it.")
		}
		if err := connections.CheckAccess(args, c, "manage"); err != nil {
			return why("You may not manage its connection “%s”. Ask who looks after this tenant's mail.", c.Name)
		}
		if connections.Usable(c) != "" {
			return why("Its connection “%s” does not work now. Put it right first, so that it works after the move.", c.Name)
		}
	}
	if what, err := d.alsoUsed(ctx, tenant, s); err != nil {
		return err
	} else if what != "" {
		return why("%s uses one of its connections too. Give that one of its own first.", what)
	}
	return d.waiting(ctx, tenant, s.id)
}

// stays is why the account cannot be removed now. One that does not work
// any more may be: that is when people want it gone.
func (d Deps) stays(args features.ServiceArgs, s subject) error {
	if yes(s.record, "support") {
		return why("Its mail makes support tickets. Switch that off in the account's settings first.")
	}
	return d.waiting(args.Context(), args.Principal.TenantID, s.id)
}

// alone tells whether Axiom may hold the only copy of the account's mail.
func (s subject) alone() bool {
	if text(s.record, "pop3") != "" || yes(s.record, "pop3Store") {
		return true
	}
	for _, c := range s.conns {
		if v, _ := c.Settings["security"].(string); v == "local" {
			return true
		}
	}
	return false
}

// waiting is why the account cannot be taken away at this moment.
func (d Deps) waiting(ctx context.Context, tenant uint64, account string) error {
	for _, w := range []struct {
		typ  string
		busy func(r data.Record) bool
		why  string
	}{
		{draftType, func(r data.Record) bool { return slices.Contains([]string{"queued", "sending"}, text(r, "status")) }, "A message is waiting to be sent. Let it go, or take it back, first."},
		{letterType, func(r data.Record) bool { return slices.Contains([]string{"queued", "sending"}, text(r, "status")) }, "A message to a group is being sent. Let it finish, or stop it, first."},
		{folderType, func(r data.Record) bool { return text(r, "pending") != "" && text(r, "problem") == "" }, "A folder is being changed. Try again in a moment."},
	} {
		recs, err := d.ofAccount(ctx, tenant, w.typ, account)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(recs, w.busy) {
			return why("%s", w.why)
		}
	}
	return nil
}

// alsoUsed names what else in the tenant holds one of the account's
// connections, empty for nothing.
func (d Deps) alsoUsed(ctx context.Context, tenant uint64, s subject) (string, error) {
	types, err := data.PublishedTypes(ctx, d.Records, tenant)
	if err != nil {
		return "", err
	}
	for _, e := range types {
		var fields []string
		for _, f := range e.Fields {
			if item, _ := records.ItemOf(f); f.Type == "connection" || item.Type == "connection" {
				fields = append(fields, f.ID)
			}
		}
		if len(fields) == 0 {
			continue
		}
		recs, err := data.RecordsOf(d.Records, tenant, e.ID)
		if err != nil {
			return "", err
		}
		for _, r := range recs {
			if e.ID == accountType && text(r, data.MetaID) == s.id {
				continue
			}
			for _, f := range fields {
				for _, c := range s.conns {
					if strings.Contains(string(r[f]), strconv.Quote(c.ID)) {
						if e.ID == accountType {
							return "The account " + text(r, "address"), nil
						}
						return "Something else here (" + e.Name + ")", nil
					}
				}
			}
		}
	}
	return "", nil
}

// fits is why the account cannot go to a tenant.
func (d Deps) fits(args features.ServiceArgs, s subject, t Tenant) error {
	if t.Asks {
		return why("It asks for two-factor sign-in. Set that up in Account › Security first.")
	}
	ctx, to := args.Context(), t.ID
	there := person(ctx, to, args.Principal.UserID)
	if _, ok := installs.Running(ctx, d.Records.Projections, to, App); !ok {
		return why("Mail is not installed there.")
	}
	if !authz.Check(ctx, there.Principal, "record.create", records.Resource(there.Principal, accountType)).Allowed {
		return why("You may not add mail accounts there.")
	}
	if missing, err := d.missing(ctx, args.Principal.TenantID, to); err != nil {
		return err
	} else if missing != "" {
		return why("Mail there is older than here. Update it there first.")
	}
	recs, err := data.RecordsOf(d.Records, to, accountType)
	if err != nil {
		return err
	}
	for _, r := range recs {
		if text(r, data.MetaID) == s.id || strings.EqualFold(text(r, "address"), s.address()) {
			return why("It has an account for %s already.", s.address())
		}
	}
	for _, c := range s.conns {
		if _, ok, err := connections.Get(ctx, d.Connections.Projections, to, c.ID); err != nil {
			return err
		} else if ok {
			return why("It has one of the account's connections already.")
		}
		same, provider, err := d.sameApp(args, c.ID, there)
		if err != nil {
			return err
		}
		if !same {
			return why("It signs in to %s in another way than this tenant, so the account's sign-in would not work there.", provider)
		}
	}
	return nil
}

// Inspect looks at an account a person thinks of moving.
func Inspect(args features.ServiceArgs, d Deps, account string) (Look, error) {
	ctx, tenant := args.Context(), args.Principal.TenantID
	s, err := d.subject(args, account)
	if err != nil {
		return Look{}, err
	}
	out := Look{Address: s.address(), Tenants: []Place{}, Others: s.others(args.Principal.UserID)}
	if err := d.blocked(args, s); err != nil {
		msg, ok := isWhy(err)
		if !ok {
			return out, err
		}
		out.Problem = msg
	}
	if err := d.stays(args, s); err != nil {
		msg, ok := isWhy(err)
		if !ok {
			return out, err
		}
		out.Stays = msg
	}
	out.Alone = s.alone()
	if out.Messages, err = d.count(ctx, tenant, messageType, account); err != nil {
		return out, err
	}
	tenants, err := d.Tenants(ctx, args.Principal.UserID)
	if err != nil {
		return out, err
	}
	for _, t := range tenants {
		if t.ID == tenant {
			continue
		}
		p := Place{ID: strconv.FormatUint(t.ID, 10), Name: t.Name}
		if err := d.fits(args, s, t); err != nil {
			msg, ok := isWhy(err)
			if !ok {
				return out, err
			}
			p.Problem = msg
		}
		out.Tenants = append(out.Tenants, p)
	}
	return out, nil
}

// others are how many other people the account is shared with.
func (s subject) others(me uint64) int {
	var members []string
	_ = json.Unmarshal(s.record["members"], &members)
	for _, f := range []string{"owner", "primaryOwner"} {
		if u := text(s.record, f); u != "" && !slices.Contains(members, u) {
			members = append(members, u)
		}
	}
	mine := strconv.FormatUint(me, 10)
	return len(slices.DeleteFunc(members, func(u string) bool { return u == mine }))
}

// Start begins to move the account, once everything is looked at again;
// address is what the person typed to confirm it.
func Start(args features.ServiceArgs, d Deps, account string, to uint64, address string) error {
	ctx, p := args.Context(), args.Principal
	s, err := d.subject(args, account)
	if err != nil {
		return err
	}
	if !strings.EqualFold(strings.TrimSpace(address), s.address()) {
		return log.Code("not_confirmed").With("status", http.StatusBadRequest).New("type the account's address to confirm the move")
	}
	if d.held() {
		return why("This server was restored from a backup and its work is on hold. Try again once an administrator has let it go on.")
	}
	tenants, err := d.Tenants(ctx, p.UserID)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(tenants, func(t Tenant) bool { return t.ID == to })
	if to == p.TenantID || i < 0 {
		return log.Code("tenant_not_found").With("status", http.StatusNotFound).New("you are not a member of that tenant")
	}
	if err := identity.MayKeepSecrets(ctx, p); err != nil {
		return err
	}
	if err := d.blocked(args, s); err != nil {
		return err
	}
	if err := d.fits(args, s, tenants[i]); err != nil {
		return err
	}
	return d.begin(ctx, s, Move{Account: account, Address: s.address(), User: p.UserID, From: p.TenantID, To: to, Phase: PhasePrepare}, s.conns)
}

// Remove begins to take the account out of Axiom with everything in it,
// for good; address is what the person typed to confirm it. A connection
// that something else uses too, or that the person may not manage, stays.
func Remove(args features.ServiceArgs, d Deps, account, address string) error {
	ctx, p := args.Context(), args.Principal
	s, err := d.subject(args, account)
	if err != nil {
		return err
	}
	if !strings.EqualFold(strings.TrimSpace(address), s.address()) {
		return log.Code("not_confirmed").With("status", http.StatusBadRequest).New("type the account's address to confirm that it is removed")
	}
	if d.held() {
		return why("This server was restored from a backup and its work is on hold. Try again once an administrator has let it go on.")
	}
	if err := d.stays(args, s); err != nil {
		return err
	}
	var own []connections.Connection
	for _, c := range s.conns {
		what, err := d.alsoUsed(ctx, p.TenantID, subject{id: s.id, conns: []connections.Connection{c}})
		if err != nil {
			return err
		}
		if what == "" && connections.CheckAccess(args, c, "manage") == nil {
			own = append(own, c)
		}
	}
	return d.begin(ctx, s, Move{Account: account, Address: s.address(), User: p.UserID, From: p.TenantID, Phase: PhaseStop}, own)
}

// begin writes down a move or a removal, for whichever process works on
// them.
func (d Deps) begin(ctx context.Context, s subject, next Move, conns []connections.Connection) error {
	kv, err := open(ctx, d.JetStream)
	if err != nil {
		return err
	}
	// Whoever began it: an account moves once at a time
	moves, _, err := all(ctx, d.JetStream, kv, "")
	if err != nil {
		return err
	}
	for _, m := range moves {
		if m.Account == s.id && m.Phase != PhaseDone && (m.From == next.From || m.To == next.From) {
			return busy(m)
		}
	}
	_, err = change(ctx, kv, key(next.User, s.id), func(m *Move) error {
		if !m.Started.IsZero() && m.Phase != PhaseDone {
			return busy(*m)
		}
		*m = next
		m.Started = now()
		for _, c := range conns {
			m.Conns = append(m.Conns, Conn{ID: c.ID, Type: c.Type, Paused: c.Options.Paused, Off: c.Status == connections.StatusDisabled})
		}
		return nil
	})
	return err
}

func busy(m Move) error {
	if m.Outcome != "" {
		return why("What an earlier move left behind is still being removed. Try again in a few minutes.")
	}
	if m.To == 0 {
		return why("It is being removed already.")
	}
	return why("It is being moved already.")
}

// Stop stops a move of the caller's own that has not taken place yet.
func Stop(args features.ServiceArgs, d Deps, account string) error {
	ctx, p := args.Context(), args.Principal
	if p.Kind != features.PrincipalUser || p.UserID == 0 {
		return log.Code("not_a_person").With("status", http.StatusForbidden).New("only a person stops a move")
	}
	kv, err := open(ctx, d.JetStream)
	if err != nil {
		return err
	}
	_, err = change(ctx, kv, key(p.UserID, account), func(m *Move) error {
		if m.Started.IsZero() {
			return log.Code("move_not_found").With("status", http.StatusNotFound).New("the account is not being moved")
		}
		if m.Cancel && m.Outcome == "" {
			return nil
		}
		if !m.Stoppable() {
			if m.To == 0 {
				return why("It is too late to stop it.")
			}
			return why("It is too late to stop it: the account is in the other tenant already.")
		}
		m.Cancel = true
		return nil
	})
	return err
}
