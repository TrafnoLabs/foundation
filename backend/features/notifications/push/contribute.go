package push

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/notifications"
)

const source = "notifications"

// SectionID is the deployment's web push settings, app scope only.
const SectionID = "webpush"

// Section is the webpush section's value.
type Section struct {
	// VAPIDKey is the private key (base64url of the P-256 scalar), a
	// secret: in Vault when the server has one. Made on first use; never
	// change it, or every browser must subscribe again.
	VAPIDKey string `json:"vapidKey"`
	// Contact is the VAPID subject, a mailto: or https: address push
	// services may write to about this server's pushes.
	Contact string `json:"contact"`
	// AllowHosts are push hosts beyond the browsers' own services, such as
	// a stand-in push service (host:port) in a walk.
	AllowHosts []string `json:"allowHosts"`
	// TTLHours is how long a push service keeps a push for a browser that
	// is offline.
	TTLHours int `json:"ttlHours"`
}

// The calls and the query.
const (
	SettingsQuery = "push.settings"
	SubscribeCall = "push.subscribe"
	UnsubCall     = "push.unsubscribe"
	LevelCall     = "push.setLevel"
	QuietCall     = "push.setQuiet"
	TestCall      = "push.test"
)

// LiveDeps are what the calls and the query need.
type LiveDeps struct {
	Deps
	// Publish hands a push on (Publish on the services account).
	Publish func(ctx context.Context, p notifications.Push) error
}

// View is push.settings' result.
type View struct {
	// PublicKey is the applicationServerKey browsers subscribe with.
	PublicKey string `json:"publicKey"`
	// Browsers are the caller's subscribed browsers (no keys).
	Browsers []BrowserView     `json:"browsers"`
	Levels   map[string]string `json:"levels"`
	Quiet    *Quiet            `json:"quiet"`
}

// BrowserView is a browser as the person sees it.
type BrowserView struct {
	ID      string `json:"id"`
	Label   string `json:"label,omitempty"`
	Host    string `json:"host"`
	Created string `json:"created"`
}

// Contribute registers the webpush section, push.settings and the calls.
func Contribute(reg *extensions.Registry, deps func() LiveDeps) {
	config.Sections.Register(reg, config.Section{
		Descriptor:  extensions.Descriptor{ID: SectionID, Order: 125, Source: source},
		Title:       "Web push",
		Description: "How the server pushes notifications to people's browsers and phones (forge 68l-1): its VAPID key (made on first use and kept as a secret; changing it makes every browser subscribe again), the contact push services may write to, and how long a push waits for an offline browser.",
		Category:    []string{"System", "Guests"},
		Scopes:      []string{"app"},
		Schema:      json.RawMessage(sectionSchema),
		Defaults:    json.RawMessage(`{"vapidKey": "", "contact": "", "allowHosts": [], "ttlHours": 12}`),
		Version:     1,
	})

	user := func(args features.ServiceArgs) (string, *features.ServiceResponse) {
		p := args.Principal
		if p.Kind != features.PrincipalUser || p.UserID == 0 {
			return "", args.Fail(http.StatusForbidden, log.Code("not_a_user").New("only people get pushes"))
		}
		return strconv.FormatUint(p.UserID, 10), nil
	}
	open := func(args features.ServiceArgs) (*Store, *features.ServiceResponse) {
		d := deps()
		if d.JetStream == nil || d.JetStream() == nil {
			return nil, args.Fail(http.StatusServiceUnavailable, log.Code("push_unavailable").New("push is not set up on this server"))
		}
		s, err := Open(args.Context(), d.JetStream())
		if err != nil {
			return nil, args.Fail(http.StatusServiceUnavailable, log.Code("push_unavailable").Wrap(err))
		}
		return s, nil
	}

	live.Queries.Register(reg, live.Query{
		Descriptor:  extensions.Descriptor{ID: SettingsQuery, Source: source},
		Title:       "Push settings",
		Description: "The caller's web push settings, the same in every tenant they are in (forge 68l-1): publicKey (the server's VAPID key, the applicationServerKey to subscribe with), browsers ([{id, label, host, created}], no keys), levels ({\"<tenant>/<scope>\": all|mentions|nothing, \"*\": their default}; mentions when unset) and quiet ({from, to, zone} or null). Kept current.",
		Guests:      true,
		Tenantless:  true,
		Model:       live.ModelNever,
		Run: func(f live.Feed) error {
			args := f.Args()
			u, fail := user(args)
			if fail != nil {
				return errors.New(fail.Message)
			}
			s, fail := open(args)
			if fail != nil {
				return errors.New(fail.Message)
			}
			d := deps()
			view := func() View {
				v := View{Browsers: []BrowserView{}, Levels: map[string]string{}}
				if k, err := d.Key(f.Context()); err == nil {
					v.PublicKey = k.Public()
				}
				bs, _ := s.Browsers(f.Context(), u)
				sort.Slice(bs, func(i, j int) bool { return bs[i].Created.Before(bs[j].Created) })
				for _, b := range bs {
					v.Browsers = append(v.Browsers, BrowserView{ID: b.ID, Label: b.Label, Host: hostOf(b.Subscription.Endpoint), Created: b.Created.Format(time.RFC3339)})
				}
				if p, _, err := s.Prefs(f.Context(), u); err == nil {
					v.Levels, v.Quiet = p.Levels, p.Quiet
				}
				return v
			}
			f.Snapshot(view(), nil)
			return s.Watch(f.Context(), u, func() {
				raw, _ := json.Marshal(view())
				f.Change(live.Delta{Op: "replace", Value: raw}, nil)
			})
		},
	})

	call := func(id, title, about string, run func(c live.CallRun, s *Store, u string) *features.ServiceResponse) {
		live.Calls.Register(reg, live.Call{
			Descriptor: extensions.Descriptor{ID: id, Source: source}, Title: title, Description: about, Guests: true,
			Run: func(c live.CallRun) *features.ServiceResponse {
				u, fail := user(c.ServiceArgs)
				if fail != nil {
					return fail
				}
				s, fail := open(c.ServiceArgs)
				if fail != nil {
					return fail
				}
				return run(c, s, u)
			},
		})
	}

	call(SubscribeCall, "Subscribe this browser to pushes", "Keeps this browser's push subscription {subscription: PushSubscription.toJSON(), label?} for the caller, in every tenant they are in; ends with subscribed {id}. Only a browser's own push service (or a host the webpush section allows) is taken.", func(c live.CallRun, s *Store, u string) *features.ServiceResponse {
		var a struct {
			Subscription Subscription `json:"subscription"`
			Label        string       `json:"label"`
		}
		if err := json.Unmarshal(c.Args, &a); err != nil {
			return c.Fail(http.StatusBadRequest, log.Code("bad_subscription").Public("the subscription is not JSON").Wrap(err))
		}
		if err := a.Subscription.Check(); err != nil {
			return c.Fail(http.StatusBadRequest, log.Code("bad_subscription").Public(err.Error()).Wrap(err))
		}
		set := Settings{}
		if d := deps(); d.Settings != nil {
			set = d.Settings(c.Context())
		}
		if !Allowed(a.Subscription.Endpoint, set.AllowHosts) {
			return c.Fail(http.StatusBadRequest, log.Code("unknown_push_service").Public("that is not a browser's push service").Errorf("push endpoint host %q refused", hostOf(a.Subscription.Endpoint)))
		}
		b, err := s.Subscribe(c.Context(), u, short(a.Label, 60), a.Subscription)
		if err != nil {
			return c.Fail(http.StatusInternalServerError, log.Wrap(err))
		}
		c.Emit("subscribed", map[string]any{"id": b.ID})
		return nil
	})
	call(UnsubCall, "Unsubscribe a browser", "Drops one of the caller's browsers {id} (from push.settings) or {endpoint} (this browser's), so it gets no more pushes.", func(c live.CallRun, s *Store, u string) *features.ServiceResponse {
		var a struct{ ID, Endpoint string }
		_ = json.Unmarshal(c.Args, &a)
		if a.ID == "" && a.Endpoint != "" {
			a.ID = SubscriptionID(a.Endpoint)
		}
		if a.ID == "" {
			return c.Fail(http.StatusBadRequest, log.Code("bad_subscription").New("give the browser's id or endpoint"))
		}
		if err := s.Unsubscribe(c.Context(), u, a.ID); err != nil {
			return c.Fail(http.StatusInternalServerError, log.Wrap(err))
		}
		return nil
	})
	call(LevelCall, "Set a push level", "Sets what the caller's browsers get from a scope in the frame's tenant {scope, level}: level all (every message), mentions (mentions, replies and direct messages; the default) or nothing, or null to go back to their default; scope * sets their default everywhere.", func(c live.CallRun, s *Store, u string) *features.ServiceResponse {
		var a struct {
			Scope string  `json:"scope"`
			Level *string `json:"level"`
		}
		_ = json.Unmarshal(c.Args, &a)
		if strings.TrimSpace(a.Scope) == "" {
			return c.Fail(http.StatusBadRequest, log.Code("bad_level").New("a level is for a scope, or * for every one"))
		}
		if a.Level != nil && *a.Level != LevelAll && *a.Level != LevelMentions && *a.Level != LevelNothing {
			return c.Fail(http.StatusBadRequest, log.Code("bad_level").Public("a level is all, mentions or nothing").Errorf("level %q", *a.Level))
		}
		k := LevelKey(c.Principal.TenantID, a.Scope)
		if _, err := s.UpdatePrefs(c.Context(), u, func(p *Prefs) {
			if a.Level == nil {
				delete(p.Levels, k)
			} else {
				p.Levels[k] = *a.Level
			}
		}); err != nil {
			return c.Fail(http.StatusInternalServerError, log.Wrap(err))
		}
		return nil
	})
	call(QuietCall, "Set quiet hours", "Sets the caller's quiet hours {from: \"22:00\", to: \"07:00\", zone: \"Europe/Paris\"} (the browser's zone), when nothing is pushed; {} turns them off.", func(c live.CallRun, s *Store, u string) *features.ServiceResponse {
		var q Quiet
		_ = json.Unmarshal(c.Args, &q)
		var set *Quiet
		if q.From != "" || q.To != "" {
			_, ok1 := minutes(q.From)
			_, ok2 := minutes(q.To)
			if !ok1 || !ok2 {
				return c.Fail(http.StatusBadRequest, log.Code("bad_quiet").New("quiet hours are from and to as HH:MM"))
			}
			if q.Zone != "" {
				if _, err := time.LoadLocation(q.Zone); err != nil {
					return c.Fail(http.StatusBadRequest, log.Code("bad_quiet").Public("unknown time zone").Wrap(err))
				}
			}
			set = &q
		}
		if _, err := s.UpdatePrefs(c.Context(), u, func(p *Prefs) { p.Quiet = set }); err != nil {
			return c.Fail(http.StatusInternalServerError, log.Wrap(err))
		}
		return nil
	})
	call(TestCall, "Send a test push", "Pushes \"Notifications are on\" to every browser of the caller's, whatever their levels and quiet hours, to show pushes arrive.", func(c live.CallRun, s *Store, u string) *features.ServiceResponse {
		d := deps()
		if d.Publish == nil {
			return c.Fail(http.StatusServiceUnavailable, log.Code("push_unavailable").New("push is not set up on this server"))
		}
		p := notifications.Push{Tenant: c.Principal.TenantID, Kind: "test", Title: "Notifications are on", Body: "This is how you will hear about mentions, replies and messages.",
			To: []notifications.PushTarget{{User: u}}}
		if err := d.Publish(c.Context(), p); err != nil {
			return c.Fail(http.StatusInternalServerError, log.Wrap(err))
		}
		return nil
	})
}

func hostOf(endpoint string) string {
	rest, _ := strings.CutPrefix(endpoint, "https://")
	rest, _ = strings.CutPrefix(rest, "http://")
	h, _, _ := strings.Cut(rest, "/")
	return h
}

const sectionSchema = `{
  "type": "object",
  "properties": {
    "vapidKey": {"type": "secret", "title": "VAPID private key", "description": "Made on first use. Changing it makes every browser subscribe again"},
    "contact": {"type": "string", "title": "Contact", "description": "A mailto: or https: address push services may write to; empty uses the deployment mail sender's address"},
    "allowHosts": {"type": "array", "title": "Other push hosts", "description": "host:port of push services beyond the browsers' own, such as a stand-in for tests", "items": {"type": "string"}},
    "ttlHours": {"type": "integer", "title": "Keep for offline browsers (hours)", "minimum": 0, "maximum": 672}
  }
}`
