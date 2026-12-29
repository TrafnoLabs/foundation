package push

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/nats-io/nats.go/jetstream"
)

// The buckets, in the services account: a person's browsers and settings
// are the same in every tenant they are in, as a guest or a member.
const (
	// SubscriptionsBucket holds <user>.<id>: one browser's subscription.
	SubscriptionsBucket = "push_subscriptions"
	// PrefsBucket holds <user>: their levels and quiet hours.
	PrefsBucket = "push_prefs"
	// SentBucket holds <user>.<subscription>.<tag>: a push sent to one
	// browser, created once, so a retry or a second process pushes once.
	SentBucket = "push_sent"
)

// The levels a person sets per scope (a space), Mentions and replies by
// default (Q16).
const (
	LevelAll      = "all"
	LevelMentions = "mentions"
	LevelNothing  = "nothing"
)

// DefaultScope is the key of a person's own default level, for every scope
// they have not set.
const DefaultScope = "*"

// Browser is a stored subscription.
type Browser struct {
	ID           string       `json:"id"`
	User         string       `json:"user"`
	Label        string       `json:"label,omitempty"`
	Subscription Subscription `json:"subscription"`
	Created      time.Time    `json:"created"`
}

// Prefs are a person's push settings.
type Prefs struct {
	// Levels by <tenant>/<scope>, and DefaultScope for every other.
	Levels map[string]string `json:"levels"`
	Quiet  *Quiet            `json:"quiet,omitempty"`
}

// Quiet are a person's quiet hours, in their browser's zone: from From to
// To (HH:MM, To may be the next day), nothing is pushed.
type Quiet struct {
	From string `json:"from"`
	To   string `json:"to"`
	Zone string `json:"zone"`
}

// LevelKey is where a scope's level is kept for a tenant.
func LevelKey(tenant uint64, scope string) string {
	if scope == DefaultScope {
		return DefaultScope
	}
	return strconv.FormatUint(tenant, 10) + "/" + scope
}

// Level is the person's level for a scope in a tenant.
func (p Prefs) Level(tenant uint64, scope string) string {
	if scope != "" {
		if l := p.Levels[LevelKey(tenant, scope)]; l != "" {
			return l
		}
	}
	if l := p.Levels[DefaultScope]; l != "" {
		return l
	}
	return LevelMentions
}

// Passes says whether a push of kind passes level: a channel's every
// message (kind message) only at All, anything else (a mention, a reply,
// a direct message) at Mentions and replies too.
func Passes(level, kind string) bool {
	switch level {
	case LevelAll:
		return true
	case LevelNothing:
		return false
	}
	return kind != "message"
}

// QuietAt says whether t falls in the quiet hours.
func (q *Quiet) QuietAt(t time.Time) bool {
	if q == nil {
		return false
	}
	from, ok1 := minutes(q.From)
	to, ok2 := minutes(q.To)
	if !ok1 || !ok2 || from == to {
		return false
	}
	loc := time.UTC
	if q.Zone != "" {
		if l, err := time.LoadLocation(q.Zone); err == nil {
			loc = l
		}
	}
	lt := t.In(loc)
	now := lt.Hour()*60 + lt.Minute()
	if from < to {
		return now >= from && now < to
	}
	return now >= from || now < to // past midnight
}

func minutes(hhmm string) (int, bool) {
	h, m, ok := strings.Cut(hhmm, ":")
	if !ok {
		return 0, false
	}
	hi, err1 := strconv.Atoi(h)
	mi, err2 := strconv.Atoi(m)
	if err1 != nil || err2 != nil || hi < 0 || hi > 23 || mi < 0 || mi > 59 {
		return 0, false
	}
	return hi*60 + mi, true
}

// SubscriptionID is a browser's id: from its endpoint, so subscribing
// again replaces it.
func SubscriptionID(endpoint string) string {
	sum := sha256.Sum256([]byte(endpoint))
	return hex.EncodeToString(sum[:])[:16]
}

// KnownServices are the push services browsers use, by host suffix: a
// subscription elsewhere is refused unless the webpush section allows
// its host, so the server never posts to an address a person made up.
var KnownServices = []string{
	"fcm.googleapis.com", "android.googleapis.com", // Chrome, Edge on Android
	".push.services.mozilla.com", // Firefox
	".push.apple.com",            // Safari
	".notify.windows.com",        // Edge on Windows
}

// Allowed says whether pushes may go to endpoint: https to a known push
// service, or (http or https) to a host the settings allow (a stand-in).
func Allowed(endpoint string, allowHosts []string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" || u.User != nil {
		return false
	}
	for _, h := range allowHosts {
		if h != "" && strings.EqualFold(u.Host, h) {
			return true
		}
	}
	if u.Scheme != "https" || u.Port() != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, k := range KnownServices {
		if strings.HasPrefix(k, ".") && strings.HasSuffix(host, k) || host == k {
			return true
		}
	}
	return false
}

// Store keeps subscriptions, settings and what was sent.
type Store struct {
	js   jetstream.JetStream
	subs jetstream.KeyValue
	pref jetstream.KeyValue
	sent jetstream.KeyValue
}

// Open opens (making when missing) the buckets.
func Open(ctx context.Context, js jetstream.JetStream) (*Store, error) {
	if js == nil {
		return nil, errors.New("there is no JetStream")
	}
	s := &Store{js: js}
	var err error
	if s.subs, err = kvOf(ctx, js, SubscriptionsBucket, "People's browsers subscribed to web push (forge 68l-1)", 0); err != nil {
		return nil, err
	}
	if s.pref, err = kvOf(ctx, js, PrefsBucket, "People's push levels and quiet hours (forge 68l-1)", 0); err != nil {
		return nil, err
	}
	if s.sent, err = kvOf(ctx, js, SentBucket, "Pushes sent, one key per browser and notification (forge 68l-1)", 7*24*time.Hour); err != nil {
		return nil, err
	}
	return s, nil
}

func kvOf(ctx context.Context, js jetstream.JetStream, bucket, about string, ttl time.Duration) (jetstream.KeyValue, error) {
	kv, err := js.KeyValue(ctx, bucket)
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		kv, err = js.CreateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: bucket, History: 1, TTL: ttl, Description: about}))
		if errors.Is(err, jetstream.ErrBucketExists) {
			kv, err = js.KeyValue(ctx, bucket)
		}
	}
	return kv, err
}

// Subscribe keeps a browser of user's.
func (s *Store) Subscribe(ctx context.Context, user, label string, sub Subscription) (Browser, error) {
	b := Browser{ID: SubscriptionID(sub.Endpoint), User: user, Label: label, Subscription: sub, Created: time.Now().UTC()}
	raw, _ := json.Marshal(b)
	_, err := s.subs.Put(ctx, user+"."+b.ID, raw)
	return b, err
}

// Unsubscribe drops one of user's browsers.
func (s *Store) Unsubscribe(ctx context.Context, user, id string) error {
	err := s.subs.Delete(ctx, user+"."+id)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return nil
	}
	return err
}

// Browsers are user's subscribed browsers.
func (s *Store) Browsers(ctx context.Context, user string) ([]Browser, error) {
	lister, err := s.subs.ListKeysFiltered(ctx, user+".*")
	if err != nil {
		if errors.Is(err, jetstream.ErrNoKeysFound) {
			return nil, nil
		}
		return nil, err
	}
	defer lister.Stop()
	var out []Browser
	for k := range lister.Keys() {
		e, err := s.subs.Get(ctx, k)
		if err != nil {
			continue
		}
		var b Browser
		if json.Unmarshal(e.Value(), &b) == nil {
			out = append(out, b)
		}
	}
	return out, nil
}

// Prefs are user's settings, the defaults while they have none.
func (s *Store) Prefs(ctx context.Context, user string) (Prefs, uint64, error) {
	e, err := s.pref.Get(ctx, user)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return Prefs{Levels: map[string]string{}}, 0, nil
	}
	if err != nil {
		return Prefs{}, 0, err
	}
	var p Prefs
	_ = json.Unmarshal(e.Value(), &p)
	if p.Levels == nil {
		p.Levels = map[string]string{}
	}
	return p, e.Revision(), nil
}

// UpdatePrefs changes user's settings with fn, by compare-and-set so two
// windows changing them at once both count.
func (s *Store) UpdatePrefs(ctx context.Context, user string, fn func(*Prefs)) (Prefs, error) {
	for try := 0; try < 5; try++ {
		p, rev, err := s.Prefs(ctx, user)
		if err != nil {
			return p, err
		}
		fn(&p)
		raw, _ := json.Marshal(p)
		if rev == 0 {
			_, err = s.pref.Create(ctx, user, raw)
		} else {
			_, err = s.pref.Update(ctx, user, raw, rev)
		}
		if err == nil {
			return p, nil
		}
		if !errors.Is(err, jetstream.ErrKeyExists) && !isWrongSeq(err) {
			return p, err
		}
	}
	return Prefs{}, errors.New("the push settings kept changing")
}

func isWrongSeq(err error) bool {
	var apiErr *jetstream.APIError
	return errors.As(err, &apiErr) && apiErr.ErrorCode == jetstream.JSErrCodeStreamWrongLastSequence
}

// claim records that a push tagged tag goes to browser b; false when it
// was sent (or is being sent) before.
func (s *Store) claim(ctx context.Context, b Browser, tag string) (bool, error) {
	_, err := s.sent.Create(ctx, b.User+"."+b.ID+"."+tag, []byte(time.Now().UTC().Format(time.RFC3339)))
	if errors.Is(err, jetstream.ErrKeyExists) {
		return false, nil
	}
	return err == nil, err
}

// unclaim lets a push that failed retryably be sent again.
func (s *Store) unclaim(ctx context.Context, b Browser, tag string) {
	_ = s.sent.Delete(ctx, b.User+"."+b.ID+"."+tag)
}

// Watch follows changes to user's browsers and settings: fn is called on
// each, until ctx ends.
func (s *Store) Watch(ctx context.Context, user string, fn func()) error {
	wSubs, err := s.subs.Watch(ctx, user+".*", jetstream.UpdatesOnly(), jetstream.MetaOnly())
	if err != nil {
		return err
	}
	defer wSubs.Stop()
	wPref, err := s.pref.Watch(ctx, user, jetstream.UpdatesOnly(), jetstream.MetaOnly())
	if err != nil {
		return err
	}
	defer wPref.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case e := <-wSubs.Updates():
			if e != nil {
				fn()
			}
		case e := <-wPref.Updates():
			if e != nil {
				fn()
			}
		}
	}
}

// Forget removes what is kept of a person's browsers and levels: their
// account was deleted (forge 88k-9b).
func Forget(ctx context.Context, js jetstream.JetStream, user uint64) error {
	id := strconv.FormatUint(user, 10)
	for _, bucket := range []string{SubscriptionsBucket, PrefsBucket, SentBucket} {
		kv, err := js.KeyValue(ctx, bucket)
		if errors.Is(err, jetstream.ErrBucketNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		keys, err := kv.ListKeysFiltered(ctx, id, id+".>")
		if err != nil {
			return err
		}
		for k := range keys.Keys() {
			if err := kv.Purge(ctx, k); err != nil {
				return err
			}
		}
	}
	return nil
}
