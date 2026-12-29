package push

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/metrics"
	"github.com/SgtFlame/foundation/backend/features/notifications"
	"github.com/nats-io/nats.go/jetstream"
)

var log = logging.In("notifications").Tags("push")

// The stream of pushes to send, in the services account: a work queue
// every process takes from with one shared consumer, so each push is sent
// by one, and sent again by another if that one stops.
const (
	Stream   = "PUSH"
	Subject  = "push.send"
	consumer = "push"
)

// MaxTries is how often a push a busy service refused is tried.
const MaxTries = 6

// Settings are what Deps reads from the webpush section each time.
type Settings struct {
	// Subject is the VAPID contact, a mailto: or https: address.
	Subject string
	// AllowHosts are hosts other than the known push services (a stand-in).
	AllowHosts []string
	// TTL is how long a push service keeps a push for an offline browser.
	TTL time.Duration
}

// Deps are what delivery needs.
type Deps struct {
	// JetStream is the services account's.
	JetStream func() jetstream.JetStream
	// Key is the deployment's VAPID key.
	Key func(ctx context.Context) (*Key, error)
	// Settings reads the webpush section.
	Settings func(ctx context.Context) Settings
	// Unread says whether a notification record is still there and
	// unread in a tenant; nil pushes without asking.
	Unread func(ctx context.Context, tenant uint64, record string) bool
	// Client posts the pushes; nil is http.DefaultClient's with a timeout.
	Client *http.Client
	// Now is the clock (tests); nil is time.Now.
	Now func() time.Time
}

func (d Deps) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

var defaultClient = &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (d Deps) client() *http.Client {
	if d.Client != nil {
		return d.Client
	}
	return defaultClient
}

func streamOf(ctx context.Context, js jetstream.JetStream) (jetstream.Stream, error) {
	st, err := js.Stream(ctx, Stream)
	if errors.Is(err, jetstream.ErrStreamNotFound) {
		st, err = js.CreateStream(ctx, natsd.Stream(jetstream.StreamConfig{
			Name: Stream, Description: "Pushes to people's browsers on their way",
			Subjects: []string{Subject + ".>"}, Retention: jetstream.WorkQueuePolicy,
			MaxAge: 24 * time.Hour, Duplicates: 10 * time.Minute,
		}))
		if errors.Is(err, jetstream.ErrStreamNameAlreadyInUse) {
			st, err = js.Stream(ctx, Stream)
		}
	}
	return st, err
}

// Publish puts p on the stream, once per tenant and key (a notification
// sent again within ten minutes is dropped by the stream; after that, the
// sent keys keep each browser's push to one).
func Publish(ctx context.Context, js jetstream.JetStream, p notifications.Push) error {
	if js == nil {
		return errors.New("there is no JetStream")
	}
	if _, err := streamOf(ctx, js); err != nil {
		return err
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	id := ""
	if p.Key != "" {
		var users []string
		for _, t := range p.To {
			users = append(users, t.User+":"+t.Record)
		}
		sum := sha256.Sum256([]byte(p.Key + "\x00" + strings.Join(users, ",")))
		id = "push-" + strconv.FormatUint(p.Tenant, 10) + "-" + hex.EncodeToString(sum[:12])
	}
	var opts []jetstream.PublishOpt
	if id != "" {
		opts = append(opts, jetstream.WithMsgID(id))
	}
	_, err = js.Publish(ctx, Subject+"."+strconv.FormatUint(p.Tenant, 10), raw, opts...)
	return err
}

// Serve sends the pushes on the stream until ctx ends. Every process runs
// it: the work queue gives each push to one.
func Serve(ctx context.Context, d Deps) error {
	js := d.JetStream()
	st, err := streamOf(ctx, js)
	if err != nil {
		return err
	}
	store, err := Open(ctx, js)
	if err != nil {
		return err
	}
	c, err := st.CreateOrUpdateConsumer(ctx, jetstream.ConsumerConfig{
		Durable: consumer, AckPolicy: jetstream.AckExplicitPolicy, AckWait: 2 * time.Minute,
		MaxDeliver: MaxTries, Description: "Sends pushes to browsers",
	})
	if err != nil {
		return err
	}
	cc, err := c.Consume(func(m jetstream.Msg) {
		var p notifications.Push
		if json.Unmarshal(m.Data(), &p) != nil {
			_ = m.Term()
			return
		}
		retry := Deliver(ctx, d, store, p)
		if !retry {
			_ = m.Ack()
			return
		}
		n := uint64(1)
		if md, err := m.Metadata(); err == nil {
			n = md.NumDelivered
		}
		_ = m.NakWithDelay(time.Duration(1<<min(n, 6)) * 2 * time.Second)
	})
	if err != nil {
		return err
	}
	<-ctx.Done()
	cc.Stop()
	return nil
}

// Payload is what a push carries to the browser: never a message whole,
// only a short line (the service worker shows it and opens Link).
type Payload struct {
	Title  string `json:"title"`
	Body   string `json:"body,omitempty"`
	Link   string `json:"link,omitempty"`
	Tenant string `json:"tenant"`
	Tag    string `json:"tag"`
	Kind   string `json:"kind,omitempty"`
	App    string `json:"app,omitempty"`
	Scope  string `json:"scope,omitempty"`
}

// short cuts s to n characters, on one line.
func short(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

// Tag is what keeps one push per browser: the notification record, else
// the key and recipient, else nothing (always pushed).
func Tag(p notifications.Push, t notifications.PushTarget) string {
	switch {
	case t.Record != "":
		return "r" + t.Record
	case p.Key != "":
		sum := sha256.Sum256([]byte(p.Key))
		return "k" + hex.EncodeToString(sum[:12])
	}
	return ""
}

var pushes = metrics.Counter("axiom_push_total", "Notifications pushed to browsers, by how their service answered (outcome: ok, gone, refused, retry).", "outcome")

// Deliver sends p to each recipient's browsers that its level, quiet hours
// and the notification's still being unread allow, each browser once. It
// says whether to try again later (a service was busy).
func Deliver(ctx context.Context, d Deps, store *Store, p notifications.Push) bool {
	key, err := d.Key(ctx)
	if err != nil {
		log.Warn(ctx, "no VAPID key, pushes wait: %v", err)
		return true
	}
	set := Settings{}
	if d.Settings != nil {
		set = d.Settings(ctx)
	}
	retry := false
	now := d.now()
	for _, t := range p.To {
		browsers, err := store.Browsers(ctx, t.User)
		if err != nil {
			log.Warn(ctx, "reading user %s's browsers: %v", t.User, err)
			retry = true
			continue
		}
		if len(browsers) == 0 {
			continue
		}
		if p.Kind != "test" {
			prefs, _, err := store.Prefs(ctx, t.User)
			if err != nil {
				retry = true
				continue
			}
			if !Passes(prefs.Level(p.Tenant, p.Scope), p.Kind) || prefs.Quiet.QuietAt(now) {
				continue
			}
			if t.Record != "" && d.Unread != nil && !d.Unread(ctx, p.Tenant, t.Record) {
				continue // read already, or dismissed
			}
		}
		tag := Tag(p, t)
		body, _ := json.Marshal(Payload{Title: short(p.Title, 100), Body: short(p.Body, 120), Link: p.Link,
			Tenant: strconv.FormatUint(p.Tenant, 10), Tag: tag, Kind: p.Kind, App: p.App, Scope: p.Scope})
		urgency := "normal"
		switch p.Kind {
		case "mention", "dm", "reply", "test":
			urgency = "high"
		}
		for _, b := range browsers {
			if !Allowed(b.Subscription.Endpoint, set.AllowHosts) {
				continue
			}
			if tag != "" {
				ok, err := store.claim(ctx, b, tag)
				if err != nil {
					retry = true
					continue
				}
				if !ok {
					continue // sent before
				}
			}
			err := Send(ctx, d.client(), key, b.Subscription, body, Options{TTL: set.TTL, Urgency: urgency, Subject: set.Subject})
			var se *StatusError
			switch {
			case err == nil:
				pushes.Inc("ok")
			case errors.Is(err, ErrGone):
				pushes.Inc("gone")
				log.Info(ctx, "dropping user %s's ended push subscription %s", t.User, b.ID)
				_ = store.Unsubscribe(ctx, t.User, b.ID)
			case errors.As(err, &se) && !se.Retryable():
				pushes.Inc("refused")
				log.Warn(ctx, "a push to user %s's browser %s was refused: %v", t.User, b.ID, err)
			default:
				pushes.Inc("retry")
				log.Warn(ctx, "pushing to user %s's browser %s: %v", t.User, b.ID, err)
				if tag != "" {
					store.unclaim(ctx, b, tag)
				}
				retry = true
			}
		}
	}
	return retry
}
