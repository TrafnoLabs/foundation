package mailservice

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/domains"
	"github.com/SgtFlame/foundation/backend/features/mailfront/wire"
	"github.com/SgtFlame/foundation/backend/features/mailstore"
	"github.com/SgtFlame/foundation/backend/features/mailstore/pop3store"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
	"github.com/nats-io/nats.go/jetstream"
)

const (
	// MaxMessage is the largest message taken in or sent: 25 MB, and room
	// for the headers the mail server adds.
	MaxMessage = 25<<20 + 64<<10
	// A mailbox and an address it is tried from are locked for lockedFor
	// after wrongTries wrong passwords, and an address after wrongFrom of
	// any mailbox.
	lockedFor  = 15 * time.Minute
	wrongTries = 10
	wrongFrom  = 50
	// sizeFor is how long the size of a mailbox is remembered.
	sizeFor = time.Minute
	// mostOpen sessions one mailbox has in this process.
	mostOpen = 30
)

// recheck is how often a session's password is looked at again.
var recheck = 15 * time.Second

// Front answers the mail server that faces the internet (wire.Backend).
type Front struct {
	Deps func() Deps

	mu    sync.Mutex
	sizes map[string]sized
	open  map[string]int
}

type sized struct {
	bytes int64
	at    time.Time
}

func service(ctx context.Context) features.ServiceArgs {
	return features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(features.RootTenantID)}
}

// known are the addresses every domain must take mail for (RFC 2142):
// whoever gets mail for unknown addresses gets it, else the oldest mailbox.
var known = []string{"postmaster", "abuse"}

// route says which mailbox mail to an address goes to. maya+shop@ is maya@.
func (d Deps) route(ctx context.Context, address string) (Service, Mailbox, error) {
	address = clean(address)
	local, domain, _ := strings.Cut(address, "@")
	s, ok, err := d.read(service(ctx), domains.IDOf(domain))
	if err != nil {
		return s, Mailbox{}, err
	}
	if !ok || !s.Receiving || s.Domain != domain || local == "" {
		return s, Mailbox{}, wire.Refuse(wire.Unknown, "%s does not receive mail here", or(domain, "this address"))
	}
	if tenancy.Closed(s.tenant()) {
		// Its tenant was deleted, which may be undone (forge 88k-10):
		// the sender's server tries for some days, then tells them
		return s, Mailbox{}, wire.Refuse(wire.Later, "%s takes no mail now", domain)
	}
	base, _, _ := strings.Cut(local, "+")
	for _, a := range []string{address, base + "@" + domain} {
		if i := slices.IndexFunc(s.Mailboxes, func(m Mailbox) bool { return m.Has(a) }); i >= 0 {
			return s, s.Mailboxes[i], nil
		}
	}
	if i := slices.IndexFunc(s.Mailboxes, func(m Mailbox) bool { return m.ID == s.CatchAll }); i >= 0 {
		return s, s.Mailboxes[i], nil
	}
	if slices.Contains(known, base) && len(s.Mailboxes) > 0 {
		return s, s.Mailboxes[0], nil
	}
	return s, Mailbox{}, wire.Refuse(wire.Unknown, "there is no mailbox %s", address)
}

func (s Service) tenant() uint64 { t, _ := strconv.ParseUint(s.Tenant, 10, 64); return t }

// size is how much mail a mailbox keeps, at most a minute old but for what
// this process stored since.
func (f *Front) size(ctx context.Context, d Deps, tenant uint64, id string) (int64, error) {
	f.mu.Lock()
	got, ok := f.sizes[id]
	f.mu.Unlock()
	if ok && time.Since(got.at) < sizeFor {
		return got.bytes, nil
	}
	a, err := d.Store.Account(ctx, tenant, id)
	if err != nil {
		return 0, err
	}
	n, err := a.Size(ctx)
	if err != nil {
		return 0, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sizes == nil {
		f.sizes = map[string]sized{}
	}
	for k, v := range f.sizes {
		if time.Since(v.at) >= sizeFor {
			delete(f.sizes, k)
		}
	}
	f.sizes[id] = sized{n, time.Now()}
	return n, nil
}

func (f *Front) grew(id string, by int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if v, ok := f.sizes[id]; ok {
		v.bytes += int64(by)
		f.sizes[id] = v
	}
}

func full(s Service, size int64) bool { return size >= int64(s.StorageMB)<<20 }

// Room refuses to put more into a mailbox on Axiom's servers that is full;
// an account that is no such mailbox has room.
func (f *Front) Room(ctx context.Context, tenant uint64, account string) error {
	d := f.Deps()
	if d.Store == nil || !d.here(service(ctx)) {
		return nil
	}
	s, m, ok, err := Find(service(ctx), d, tenant, account)
	if err != nil || !ok {
		return err
	}
	n, err := f.size(ctx, d, tenant, account)
	if err == nil && full(s, n) {
		err = refuse("mailbox_full", "%s is full: remove some mail first", m.Address)
	}
	return err
}

// Recipient says whether mail to an address is taken now.
func (f *Front) Recipient(ctx context.Context, address string) error {
	d := f.Deps()
	if d.Store == nil {
		return errors.New("there is no mail store here")
	}
	s, m, err := d.route(ctx, address)
	if err != nil {
		return err
	}
	n, err := f.size(ctx, d, s.tenant(), m.ID)
	if err == nil && full(s, n) {
		err = wire.Refuse(wire.Full, "the mailbox %s is full", clean(address))
	}
	return err
}

// Open begins a session: a message to deliver, or a mailbox's for who knows
// one of its passwords.
func (f *Front) Open(ctx context.Context, o wire.Opening) (wire.Handler, error) {
	d := f.Deps()
	if d.Store == nil {
		return nil, errors.New("there is no mail store here")
	}
	if o.Kind == wire.Deliver {
		return f.deliver, nil
	}
	var run func(context.Context, net.Conn, signed)
	switch {
	case o.Kind == wire.IMAP && d.IMAP != nil:
		run = f.imap
	case o.Kind == wire.POP3:
		run = f.pop3
	case o.Kind == wire.Submit && d.Submit != nil:
		run = f.submit
	default:
		return nil, wire.Refuse(wire.Refused, "this mail server does not offer that")
	}
	in, err := f.signIn(ctx, d, o)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.open == nil {
		f.open = map[string]int{}
	}
	if f.open[in.box.ID] >= mostOpen {
		return nil, wire.Refuse(wire.Later, "too many programs are connected to %s", in.box.Address)
	}
	f.open[in.box.ID]++
	return func(ctx context.Context, conn net.Conn) {
		defer func() {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.open[in.box.ID]--; f.open[in.box.ID] <= 0 {
				delete(f.open, in.box.ID)
			}
		}()
		ctx, stop := context.WithCancel(ctx)
		defer stop()
		go func() { // a password removed, or a mailbox turned off, ends it
			t := time.NewTicker(recheck)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					if _, err := f.still(ctx, in); err != nil && wire.Code(err) != wire.Later {
						_ = conn.Close()
						return
					}
				}
			}
		}()
		run(ctx, conn, in)
	}, nil
}

// signed is who signed in, with which password.
type signed struct {
	tenant   uint64
	service  string
	box      Mailbox
	password string
}

// lookup finds a mailbox by any of its addresses for signing in.
func (d Deps) lookup(ctx context.Context, name string) (Service, Mailbox, bool, error) {
	name = clean(name)
	s, ok, err := d.read(service(ctx), domains.IDOf(domainOf(name)))
	if err != nil || !ok {
		return s, Mailbox{}, false, err
	}
	i := slices.IndexFunc(s.Mailboxes, func(m Mailbox) bool { return m.Has(name) })
	if i < 0 {
		return s, Mailbox{}, false, nil
	}
	return s, s.Mailboxes[i], true, nil
}

// usable says whether a mailbox may be signed in to at all: it is on, and
// the person it is for is still here.
func (d Deps) usable(ctx context.Context, s Service, m Mailbox) bool {
	if !m.On || tenancy.Closed(s.tenant()) {
		return false
	}
	if m.Person == "" || d.Member == nil {
		return true
	}
	u, _ := strconv.ParseUint(m.Person, 10, 64)
	return d.Member(ctx, s.tenant(), u)
}

func (f *Front) signIn(ctx context.Context, d Deps, o wire.Opening) (signed, error) {
	kv, err := d.bucket(ctx, triesBucket)
	if err != nil {
		return signed{}, err
	}
	from := token("from", o.IP)
	keys := map[string]int{token("box", clean(o.Name), o.IP): wrongTries, from: wrongFrom}
	for k, most := range keys {
		if n, _, err := tries(ctx, kv, k); err != nil {
			return signed{}, err
		} else if n >= most {
			return signed{}, wire.Refuse(wire.Locked, "too many wrong passwords: try again in a quarter of an hour")
		}
	}
	s, m, ok, err := d.lookup(ctx, o.Name)
	if err != nil {
		return signed{}, err
	}
	// The hash is worked out for a name that does not exist too, and the
	// answer is the same
	p, right := matching(s.Passwords[m.ID], o.Password)
	if !ok || !right || !d.usable(ctx, s, m) {
		for k := range keys {
			if err := another(ctx, kv, k); err != nil {
				return signed{}, err
			}
		}
		return signed{}, wire.Refuse(wire.Denied, "the name or the password is wrong: use one made for this device in Axiom")
	}
	d.noteUsed(ctx, p.ID)
	return signed{tenant: s.tenant(), service: s.ID, box: m, password: p.ID}, nil
}

// still says whether a session may go on, with the mailbox as it is now.
func (f *Front) still(ctx context.Context, in signed) (signed, error) {
	d := f.Deps()
	s, ok, err := d.read(service(ctx), in.service)
	if err != nil {
		return in, err
	}
	i := slices.IndexFunc(s.Mailboxes, func(m Mailbox) bool { return m.ID == in.box.ID })
	if !ok || i < 0 || s.tenant() != in.tenant || !d.usable(ctx, s, s.Mailboxes[i]) ||
		!slices.ContainsFunc(s.Passwords[in.box.ID], func(p Password) bool { return p.ID == in.password }) {
		return in, wire.Refuse(wire.Denied, "this password no longer works")
	}
	in.box = s.Mailboxes[i]
	return in, nil
}

func token(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(h[:16])
}

func tries(ctx context.Context, kv jetstream.KeyValue, key string) (int, uint64, error) {
	e, err := kv.Get(ctx, key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, err
	}
	n, _ := strconv.Atoi(string(e.Value()))
	return n, e.Revision(), nil
}

// another counts a wrong password.
func another(ctx context.Context, kv jetstream.KeyValue, key string) error {
	for range 20 {
		n, rev, err := tries(ctx, kv, key)
		if err != nil {
			return err
		}
		v := []byte(strconv.Itoa(n + 1))
		if rev == 0 {
			_, err = kv.Create(ctx, key, v)
		} else {
			_, err = kv.Update(ctx, key, v, rev)
		}
		if err == nil || !moved(err) {
			return err
		}
	}
	return errors.New("wrong passwords come faster than they are counted")
}

// noteUsed writes down about when a password was used.
func (d Deps) noteUsed(ctx context.Context, id string) {
	kv, err := d.bucket(ctx, usedBucket)
	if err == nil {
		now := d.now().Truncate(time.Hour).Format(time.RFC3339)
		if e, gerr := kv.Get(ctx, id); gerr != nil || string(e.Value()) != now {
			_, err = kv.Put(ctx, id, []byte(now))
		}
	}
	if err != nil {
		log.Warn(ctx, "when a mail password was used is not written down: %v", err)
	}
}

// PasswordsOf are a mailbox's device passwords for showing: no hash, and
// when each was last used.
func (d Deps) PasswordsOf(ctx context.Context, s Service, mailbox string) []Password {
	out := []Password{}
	kv, err := d.bucket(ctx, usedBucket)
	for _, p := range s.Passwords[mailbox] {
		p.Hash = ""
		if err == nil {
			if e, gerr := kv.Get(ctx, p.ID); gerr == nil {
				if t, perr := time.Parse(time.RFC3339, string(e.Value())); perr == nil {
					p.UsedAt = &t
				}
			}
		}
		out = append(out, p)
	}
	return out
}

// deliver takes in one message for people here.
func (f *Front) deliver(ctx context.Context, conn net.Conn) {
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Minute))
	e, raw, err := wire.Receive(conn, MaxMessage)
	if err != nil {
		return // the mail server broke off: whoever sent it tries again
	}
	_ = wire.Answer(ctx, conn, f.Deliver(ctx, e, raw))
}

// Deliver stores a message for each mailbox it is for, once however often
// it comes. An error means that not everybody has it yet.
func (f *Front) Deliver(ctx context.Context, e wire.Envelope, raw []byte) error {
	d := f.Deps()
	kv, err := d.bucket(ctx, deliveredBucket)
	if err != nil {
		return err
	}
	done, nobody := map[string]bool{}, error(nil)
	for _, to := range e.To {
		s, m, err := d.route(ctx, to)
		if wire.Code(err) == wire.Unknown { // gone since it was asked about
			nobody = err
			continue
		}
		if err != nil {
			return err
		}
		if done[m.ID] {
			continue // its other address too
		}
		key := m.ID + "." + token(e.Key)
		if _, err := kv.Get(ctx, key); e.Key != "" && err == nil {
			done[m.ID] = true
			continue
		}
		a, err := d.Store.Account(ctx, s.tenant(), m.ID)
		if err != nil {
			return err
		}
		if err := a.Prepare(ctx); err != nil {
			return err
		}
		folder := "INBOX"
		if e.Junk {
			folder = "Junk"
		}
		_, _, err = a.Append(ctx, folder, raw, nil, time.Time{})
		if errors.Is(err, mailstore.ErrNoFolder) { // the person removed Junk
			_, _, err = a.Append(ctx, "INBOX", raw, nil, time.Time{})
		}
		if err != nil {
			return err
		}
		done[m.ID] = true
		if e.Key != "" {
			if _, err := kv.Put(ctx, key, nil); err != nil {
				log.Warn(ctx, "a message may be stored twice if it comes again: %v", err)
			}
		}
		f.grew(m.ID, len(raw))
		if d.Count != nil {
			d.Count(features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(s.tenant())}, "received", 1)
		}
	}
	if len(done) == 0 {
		return nobody
	}
	return nil
}

// submit sends what a signed-in person's program hands over, one message
// after another.
func (f *Front) submit(ctx context.Context, conn net.Conn, in signed) {
	for {
		e, raw, err := wire.Receive(conn, MaxMessage)
		if err != nil {
			return
		}
		now, err := f.still(ctx, in)
		if err == nil {
			err = f.Deps().Submit(ctx, now.tenant, now.box.ID, e, raw)
		}
		if wire.Answer(ctx, conn, err) != nil {
			return
		}
	}
}

func (f *Front) pop3(ctx context.Context, conn net.Conn, in signed) {
	a, err := f.Deps().Store.Account(ctx, in.tenant, in.box.ID)
	if err == nil {
		err = a.Prepare(ctx)
	}
	if err == nil {
		err = pop3store.Serve(ctx, conn, a)
	}
	if err != nil && ctx.Err() == nil {
		log.Warn(ctx, "a POP3 session ended: %v", err)
	}
}

// imap joins the person's program to Axiom's own IMAP server, signed in to
// their mailbox.
func (f *Front) imap(ctx context.Context, conn net.Conn, in signed) {
	inner, err := f.Deps().IMAP(ctx, in.tenant, in.box.ID)
	if err != nil {
		log.Warn(ctx, "an IMAP session did not begin: %v", err)
		return
	}
	defer inner.Close()
	r := bufio.NewReader(inner)
	_ = inner.SetDeadline(time.Now().Add(time.Minute))
	if err := begin(r, inner); err != nil {
		log.Warn(ctx, "an IMAP session did not begin: %v", err)
		return
	}
	_ = inner.SetDeadline(time.Time{})
	go func() {
		defer inner.Close()
		defer conn.Close()
		_, _ = io.Copy(inner, conn)
	}()
	_, _ = io.Copy(conn, r)
}

// begin signs in to the inner server, which asks for no password.
func begin(r *bufio.Reader, w io.Writer) error {
	if _, err := r.ReadString('\n'); err != nil {
		return err
	}
	if _, err := io.WriteString(w, "axiom LOGIN mailbox mailbox\r\n"); err != nil {
		return err
	}
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return err
		}
		if rest, ok := strings.CutPrefix(line, "axiom "); ok {
			if !strings.HasPrefix(rest, "OK") {
				return errors.New(strings.TrimSpace(rest))
			}
			return nil
		}
	}
}

var _ wire.Backend = (*Front)(nil)

// public is a service without its passwords' hashes, for showing.
func (s Service) public() Service {
	s.Passwords = nil
	return s
}
