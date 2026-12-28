package mailservice

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/domains"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/samber/oops"
)

// Receiving (forge 23h): a domain's MX record names the deployment's one
// mail server, which asks Front (front.go) about each address, and people's
// phones and mail programs sign in to it with device passwords.

const (
	// ByReceiving needs a domain's MX record, and byHost the mail server's
	// address record, for domains.SetNeeds.
	ByReceiving = "mail-in"
	byHost      = "mail-host"
	// keepRemoved is how long a removed mailbox's mail is kept.
	keepRemoved = 30 * 24 * time.Hour
	// mostPasswords a mailbox has.
	mostPasswords = 20
)

// mayReceive refuses to have mail sent here before it could be kept safe.
func (d Deps) mayReceive(ctx context.Context, force bool) error {
	if d.settings(ctx).Host == "" {
		return refuse("no_mail_server", "this Axiom has no mail server that receives yet: set one up first (scripts/mail-server.sh), which fills in Settings > System > Mail > Mail servers")
	}
	if !force && (d.Drilled == nil || !d.Drilled(ctx)) {
		return refuse("no_restore_tried", "no backup was brought back yet, and mail that is lost cannot be made again: run a restore drill first, or say that it may go on without one")
	}
	return nil
}

// prepareReceiving has the domain hold its MX record, and the mail server's
// domain its address, and says how far they are. Turned off, the MX record
// goes.
func (d Deps) prepareReceiving(args features.ServiceArgs, cur Service) (found, error) {
	f := found{state: Preparing, after: soon}
	st := d.settings(args.Context())
	if !cur.Receiving || st.Host == "" {
		_, err := domains.SetNeeds(root(args), d.Domains, cur.Domain, ByReceiving, nil)
		if cur.Receiving {
			f.state, f.after, f.note = Problem, whileWrong, "This Axiom has no mail server that receives yet."
		}
		return f, err
	}
	host := clean(st.Host)
	if err := d.pointHost(args, host, st.Address); err != nil {
		return f, err
	}
	mx := domains.Need{Name: "@", Type: "MX", Values: []string{"10 " + host}}
	dom, err := domains.SetNeeds(root(args), d.Domains, cur.Domain, ByReceiving, []domains.Need{mx})
	if err != nil {
		return f, err
	}
	i := slices.IndexFunc(dom.Records, func(r domains.Found) bool {
		return r.By == ByReceiving && r.Type == "MX" && slices.Equal(r.Values, mx.Values)
	})
	switch {
	case i >= 0 && dom.Records[i].State == domains.Blocked:
		f.state, f.after = Problem, whileWaits
		f.note = "Mail for " + cur.Domain + " still goes elsewhere: its MX record was made by hand. Take it over on the domain's page once that mail may come here."
	case dom.State != domains.Live:
		f.after, f.note = whileWaits, or(dom.Note, "The domain's name servers are being looked up.")
	case i < 0 || dom.Records[i].State != domains.Right:
		f.note = "The record that sends its mail here is being written."
	default:
		f.state, f.after, f.note = Ready, whileReady, ""
	}
	return f, nil
}

// pointHost has the domain the mail server's name is in, when Axiom looks
// after it, hold the server's address.
func (d Deps) pointHost(args features.ServiceArgs, host, address string) error {
	if a, err := netip.ParseAddr(address); err != nil || !a.Is4() {
		return nil
	}
	labels := strings.Split(host, ".")
	for i := 1; i < len(labels)-1; i++ {
		dom := strings.Join(labels[i:], ".")
		_, err := domains.Get(root(args), d.Domains, dom)
		if err == nil {
			_, err = domains.SetNeeds(root(args), d.Domains, dom, byHost, []domains.Need{{Name: strings.Join(labels[:i], "."), Type: "A", Values: []string{address}}})
			return err
		}
		if o, ok := oops.AsOops(err); !ok || o.Code() != "domain_not_found" {
			return err
		}
	}
	return nil
}

// SetUnknown says where mail for a domain's addresses that do not exist
// goes: to one of its mailboxes, or, for an empty address, back.
func SetUnknown(args features.ServiceArgs, d Deps, domain, address string) (Service, error) {
	if err := MayManage(args); err != nil {
		return Service{}, err
	}
	s, err := d.mine(args, domain)
	if err != nil {
		return s, err
	}
	return d.change(args, s.ID, func(cur Service) (map[string]any, error) {
		id := ""
		if clean(address) != "" {
			i, err := at(cur, address)
			if err != nil {
				return nil, err
			}
			id = cur.Mailboxes[i].ID
		}
		if id == cur.CatchAll {
			return nil, nil
		}
		return map[string]any{"catchAll": id}, nil
	})
}

// Password is one a phone or a mail program signs in to a mailbox with. It
// is made here, at random, shown once and kept as its hash.
type Password struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Hash      string    `json:"hash,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	// UsedAt is about when it was last used, looked up for showing.
	UsedAt *time.Time `json:"usedAt,omitempty"`
}

func isMine(args features.ServiceArgs, m Mailbox) bool {
	return args.Principal.Kind == features.PrincipalUser && m.Person == strconv.FormatUint(args.Principal.UserID, 10)
}

// AddPassword makes a device password for a mailbox, and gives it, once. A
// person's mailbox gets them only from that person, so that nobody else can
// read it; a shared one's are the mail administrators' to make.
func AddPassword(args features.ServiceArgs, d Deps, address, name string) (Password, string, error) {
	none := Password{}
	s, err := d.mine(args, domainOf(address))
	if err != nil {
		return none, "", err
	}
	if err := identity.MayKeepSecrets(args.Context(), args.Principal); err != nil { // forge 88l-4
		return none, "", err
	}
	raw := make([]byte, 15)
	_, _ = rand.Read(raw)
	text := strings.ToLower(base32.StdEncoding.EncodeToString(raw))
	p := Password{ID: strconv.FormatUint(features.NewTSID(), 10), Name: short(or(strings.TrimSpace(name), "A device")), Hash: hashOf(text), CreatedAt: d.now()}
	_, err = d.change(args, s.ID, func(cur Service) (map[string]any, error) {
		i, err := at(cur, address)
		if err != nil {
			return nil, err
		}
		m := cur.Mailboxes[i]
		if m.Person == "" {
			if err := MayManage(args); err != nil {
				return nil, err
			}
		} else if !isMine(args, m) {
			return nil, refuse("not_your_mailbox", "only the person %s is for can make a password for it", m.Address)
		}
		if len(cur.Passwords[m.ID]) >= mostPasswords {
			return nil, refuse("too_many_passwords", "%s has %d passwords: remove one that is no longer used", m.Address, mostPasswords)
		}
		all := maps.Clone(cur.Passwords)
		if all == nil {
			all = map[string][]Password{}
		}
		all[m.ID] = append(slices.Clone(all[m.ID]), p)
		return map[string]any{"passwords": all}, nil
	})
	if err != nil {
		return none, "", err
	}
	parts := []string{}
	for len(text) > 0 {
		parts, text = append(parts, text[:4]), text[4:]
	}
	p.Hash = ""
	return p, strings.Join(parts, "-"), nil
}

func short(s string) string {
	if r := []rune(s); len(r) > 60 {
		return string(r[:60])
	}
	return s
}

// RemovePassword removes a device password, whose sessions end within
// moments: the mailbox's person may, and a mail administrator.
func RemovePassword(args features.ServiceArgs, d Deps, address, id string) error {
	s, err := d.mine(args, domainOf(address))
	if err != nil {
		return err
	}
	_, err = d.change(args, s.ID, func(cur Service) (map[string]any, error) {
		i, err := at(cur, address)
		if err != nil {
			return nil, err
		}
		m := cur.Mailboxes[i]
		if !isMine(args, m) {
			if err := MayManage(args); err != nil {
				return nil, err
			}
		}
		had := cur.Passwords[m.ID]
		left := slices.DeleteFunc(slices.Clone(had), func(p Password) bool { return p.ID == id })
		if len(left) == len(had) {
			return nil, refuse("password_not_found", "%s has no such password", m.Address)
		}
		all := maps.Clone(cur.Passwords)
		if all[m.ID] = left; len(left) == 0 {
			delete(all, m.ID)
		}
		return map[string]any{"passwords": all}, nil
	})
	return err
}

// hashOf is of what a person typed: they may leave out the dashes, and a
// phone may begin with a capital. It is 120 random bits, so nothing slower
// is gained by.
func hashOf(password string) string {
	password = strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' {
			return -1
		}
		return r
	}, strings.ToLower(password))
	h := sha256.Sum256([]byte("axiom mail " + password))
	return hex.EncodeToString(h[:])
}

func matching(list []Password, password string) (Password, bool) {
	h := []byte(hashOf(password))
	for _, p := range list {
		if len(p.Hash) == len(h) && subtle.ConstantTimeCompare([]byte(p.Hash), h) == 1 {
			return p, true
		}
	}
	return Password{}, false
}

// The buckets receiving keeps beside the records, all of the root tenant.
var (
	removedBucket   = bucketName("removed")   // mailbox id → whose mail is to go, and when it was removed
	usedBucket      = bucketName("used")      // password id → when it was last used
	triesBucket     = bucketName("tries")     // who gave a wrong password → how often
	deliveredBucket = bucketName("delivered") // mailbox and message → stored already
)

func bucketName(what string) string {
	return "mailservice_" + what + "_" + strconv.FormatUint(features.RootTenantID, 10)
}

var bucketConfigs = map[string]jetstream.KeyValueConfig{
	removedBucket:   {Description: "Mailboxes on Axiom's servers that were removed, whose mail is cleared after thirty days (forge 23h)"},
	usedBucket:      {Description: "When each device password of a mailbox was last used, to the hour (forge 23h)", TTL: 400 * 24 * time.Hour},
	triesBucket:     {Description: "Wrong passwords given to Axiom's mail server, by mailbox and address, for a quarter of an hour (forge 23h)", TTL: lockedFor},
	deliveredBucket: {Description: "Mail that arrived in the last three days, so that a message sent again is kept once (forge 23h)", TTL: 72 * time.Hour},
}

func (d Deps) bucket(ctx context.Context, name string) (jetstream.KeyValue, error) {
	if d.JetStream == nil {
		return nil, errors.New("there is no JetStream to keep mail's state in")
	}
	js, err := d.JetStream(ctx)
	if err != nil {
		return nil, err
	}
	kv, err := js.KeyValue(ctx, name)
	if err == nil {
		return kv, nil
	}
	c := bucketConfigs[name]
	c.Bucket, c.History = name, 1
	kv, err = js.CreateKeyValue(ctx, natsd.KV(c))
	if errors.Is(err, jetstream.ErrBucketExists) {
		return js.KeyValue(ctx, name)
	}
	return kv, err
}

type removed struct {
	Tenant  string    `json:"tenant"`
	Address string    `json:"address"`
	At      time.Time `json:"at"`
}

func (d Deps) noteRemoved(ctx context.Context, s Service, m Mailbox) error {
	kv, err := d.bucket(ctx, removedBucket)
	if err != nil {
		return log.Wrap(err)
	}
	raw, _ := json.Marshal(removed{Tenant: s.Tenant, Address: m.Address, At: d.now()})
	_, err = kv.Put(ctx, m.ID, raw)
	return log.Wrap(err)
}

// ClearOut removes the mail of mailboxes removed long enough ago, and every
// tenant's raw messages no folder holds. Two processes doing it at once do
// no harm; ClearDaily lets one.
func ClearOut(ctx context.Context, d Deps) error {
	if d.Store == nil {
		return nil
	}
	args := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(features.RootTenantID)}
	kv, err := d.bucket(ctx, removedBucket)
	if err != nil {
		return log.Wrap(err)
	}
	keys, err := kv.Keys(ctx)
	if err != nil && !errors.Is(err, jetstream.ErrNoKeysFound) {
		return log.Wrap(err)
	}
	for _, id := range keys {
		e, err := kv.Get(ctx, id)
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			continue
		}
		if err != nil {
			return log.Wrap(err)
		}
		var r removed
		tenant := uint64(0)
		if json.Unmarshal(e.Value(), &r) == nil {
			tenant, _ = strconv.ParseUint(r.Tenant, 10, 64)
		}
		if tenant == 0 || d.now().Sub(r.At) < keepRemoved {
			continue
		}
		// One whose removing did not go through is still there
		if _, _, there, err := Find(args, d, tenant, id); err != nil {
			return err
		} else if !there {
			a, err := d.Store.Account(ctx, tenant, id)
			if err != nil {
				return log.Wrap(err)
			}
			if err := a.Clear(ctx); err != nil {
				return log.Wrap(err)
			}
			log.Info(ctx, "the mail of the removed mailbox %s was cleared", r.Address)
		}
		if err := kv.Delete(ctx, id); err != nil {
			return log.Wrap(err)
		}
	}
	if d.Tenants == nil {
		return nil
	}
	all, err := d.Tenants(ctx)
	if err != nil {
		return log.Wrap(err)
	}
	for _, t := range all {
		id, err := strconv.ParseUint(t.ID, 10, 64)
		if err != nil {
			continue
		}
		if n, err := d.Store.Sweep(ctx, id); err != nil {
			return log.Wrap(err)
		} else if n > 0 {
			log.Info(ctx, "%d messages of tenant %d that no folder holds were cleared", n, id)
		}
	}
	return nil
}

// ClearDaily clears out once a day, in whichever process asks first.
func ClearDaily(ctx context.Context, d Deps) error {
	kv, err := d.bucket(ctx, usedBucket)
	if err != nil {
		return log.Wrap(err)
	}
	const key = "cleared"
	today := []byte(d.now().Format(time.DateOnly))
	e, err := kv.Get(ctx, key)
	rev := uint64(0)
	switch {
	case err == nil && string(e.Value()) == string(today):
		return nil
	case err == nil:
		rev, err = kv.Update(ctx, key, today, e.Revision())
	case errors.Is(err, jetstream.ErrKeyNotFound):
		rev, err = kv.Create(ctx, key, today)
	}
	if err != nil {
		if moved(err) {
			return nil // another process does
		}
		return log.Wrap(err)
	}
	if err := ClearOut(ctx, d); err != nil {
		_ = kv.Delete(context.WithoutCancel(ctx), key, jetstream.LastRevision(rev))
		return err
	}
	return nil
}

func moved(err error) bool {
	var ae *jetstream.APIError
	return errors.Is(err, jetstream.ErrKeyExists) || errors.As(err, &ae) && ae.ErrorCode == jetstream.JSErrCodeStreamWrongLastSequence
}
