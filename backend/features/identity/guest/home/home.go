// Package home is guest.home (forge 68d-2): one live view of every tenant a
// guest is in, with their spaces, channels, unread counts and unread
// notifications, merged from each tenant's own queries run as the guest
// there and kept current.
package home

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/nexus/rowmenu"
)

var log = logging.In("guest").Tags("home")

// Query is the live query's name.
const Query = "guest.home"

// The queries it merges, each run in a tenant as the guest.
const (
	channelsQuery = "nexus.channels"
	unreadQuery   = "nexus.unread"
	countQuery    = "notifications.count"
	budgetsQuery  = "budget.plans" // forge 83d-1
)

// Deps are what the query reads.
type Deps struct {
	// Tenants lists the tenants a user is a guest of (identity.GuestTenants).
	Tenants func(ctx context.Context, user uint64) ([]identity.GuestTenant, error)
	// Subscriptions opens the tenants' queries.
	Subscriptions *subscribe.Subscriptions
	// Refresh is how often the tenants are read again when nothing else
	// changes (30 s by default); they are read again after every change
	// in a tenant too.
	Refresh time.Duration
	// Settle is how long changes are gathered before one is sent (100 ms).
	Settle time.Duration
}

// Result is what the query gives.
type Result struct {
	Tenants []Tenant `json:"tenants"`
	// Notifications is the unread notifications of every tenant together,
	// the guest client's bell.
	Notifications int `json:"notifications"`
	// Unread is the unread messages of every channel together.
	Unread int `json:"unread"`
	// Offered is, for a member's workbench (forge 68e-1), the global spaces
	// open to every Axiom member that they have not joined yet, each with
	// the role it gives; nexus.global.join joins one.
	Offered []Space `json:"offered,omitempty"`
}

// Tenant is one tenant the guest is in.
type Tenant struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Global        bool      `json:"global,omitempty"`
	Notifications int       `json:"notifications"`
	Unread        int       `json:"unread"`
	Spaces        []Space   `json:"spaces"`
	Channels      []Channel `json:"channels"` // outside any space: direct conversations
	// Communities group its spaces, drawn as one block each (forge 68j-1)
	Communities []Community `json:"communities,omitempty"`
	// Shared is what is shared with them by itself, outside any space
	// (forge 83d-1), by name: today the budgets
	Shared []Shared `json:"shared,omitempty"`
	Ready  bool     `json:"ready"` // its channels have answered
}

// Shared is one thing of an app shared with the guest.
type Shared struct {
	App     string `json:"app"` // budget
	ID      string `json:"id"`
	Name    string `json:"name"`
	Changes bool   `json:"changes,omitempty"` // they may change it, not only look
}

// Community is a named group of a tenant's spaces (forge 68j-1): those of
// the guest's spaces it holds, in its order.
type Community struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Icon        string   `json:"icon,omitempty"`
	Description string   `json:"description,omitempty"`
	Spaces      []string `json:"spaces"`
}

// Space is one space with the guest's role in it and its channels.
type Space struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Icon string `json:"icon,omitempty"`
	Role string `json:"role,omitempty"`
	// Library tells that the space attaches Volumes (forge 68s-3), shown
	// on its Library page
	Library bool `json:"library,omitempty"`
	// Authors tells a space where authors share books (forge 81n-3), and
	// Write is the web page Start writing opens
	Authors bool   `json:"authors,omitempty"`
	Write   string `json:"write,omitempty"`
	// Community is the community it is a cohort of (forge 68j-1)
	Community string    `json:"community,omitempty"`
	Unread    int       `json:"unread"`
	Channels  []Channel `json:"channels"`
	// Menu is what a right-click offers on it (forge 26m-4)
	Menu    []rowmenu.Item `json:"menu,omitempty"`
	actions []string
}

// Channel is one channel with its unread count.
type Channel struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind,omitempty"`
	Style  string `json:"style,omitempty"`
	Peer   string `json:"peer,omitempty"`
	Unread int    `json:"unread"`
	LastAt string `json:"lastAt,omitempty"`
	// Count is how many messages it has, what nexus.channel.markRead takes
	Count int `json:"count,omitempty"`
	// Move tells that the person may drag it to another place in its space
	Move bool `json:"move,omitempty"`
	// Menu is what a right-click offers on it (forge 26m-4)
	Menu []rowmenu.Item `json:"menu,omitempty"`
}

// Contribute registers guest.home.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor:  extensions.Descriptor{ID: Query, Source: "guest"},
		Title:       "Guest home",
		Description: "Every tenant the caller is a guest of (forge 68d-2), each with its Nexus spaces (the caller's role), channels and direct conversations with unread counts, and its unread notifications, summed across tenants ({tenants: [{id, name, notifications, unread, spaces: [{id, name, icon, role, unread, channels}], channels, shared: [{app, id, name, changes}] (what is shared by itself, such as a budget), ready}], notifications, unread}); kept current, a tenant dropped as soon as the caller is no longer a guest there. On a member's session (forge 68e-1) it shows only the global tenant, plus offered: the global spaces open to every Axiom member they have not joined ([{id, name, icon, role}], joined with nexus.global.join). The guest client's tenant rail and bell.",
		Guests:      true,
		Tenantless:  true,
		Model:       live.ModelNever,
		Run: func(f live.Feed) error {
			p := f.Args().Principal
			if p.Kind != features.PrincipalUser || p.UserID == 0 {
				f.Snapshot(Result{Tenants: []Tenant{}}, nil)
				<-f.Context().Done()
				return nil
			}
			return run(f, deps())
		},
	})
}

// home is one open guest.home.
type home struct {
	f    live.Feed
	d    Deps
	user uint64

	mu      sync.Mutex
	tenants map[uint64]*tenant
	order   []identity.GuestTenant
	poke    chan struct{} // something changed
	reread  chan struct{} // read the tenants again
	// member is set when a member's workbench asks (forge 68e-1): only the
	// global tenant is shown, with the global spaces they may join
	member  bool
	globals any // records.list of the global tenant's spaces, for offered
	// retries counts the quick rereads of a tenant that showed nothing,
	// by tenant (forge 68g-3)
	retries map[uint64]int
}

// quickRetries is how many times a tenant showing nothing is read again
// a moment later, before the slow Refresh: a join's roles reach the rules
// a second or two after the membership that lists the tenant.
const quickRetries = 5

// empty tells that nothing is there for the guest.
func (t *tenant) empty() bool {
	return len(spacesOf(t.channels)) == 0 && len(channelsOf(t.channels)) == 0 && len(budgetsOf(t.budgets)) == 0
}

// tenant is one tenant's open queries and what they last said.
type tenant struct {
	info     identity.GuestTenant
	cancel   context.CancelFunc
	args     features.ServiceArgs
	channels any       // nexus.channels' result
	retryAt  time.Time // when an empty answer is read again
	ready    bool
	count    any // notifications.count's
	budgets  any // budget.plans'
	unread   *Unreads
}

func run(f live.Feed, d Deps) error {
	if d.Refresh <= 0 {
		d.Refresh = 30 * time.Second
	}
	if d.Settle <= 0 {
		d.Settle = 100 * time.Millisecond
	}
	p := f.Args().Principal
	h := &home{f: f, d: d, user: p.UserID, tenants: map[uint64]*tenant{}, retries: map[uint64]int{},
		poke: make(chan struct{}, 1), reread: make(chan struct{}, 1), member: !p.Guest && p.TenantID != 0}
	defer h.closeAll()
	if h.member {
		h.followGlobals()
	}
	if err := h.readTenants(); err != nil {
		return err
	}
	var last any
	sent := false
	send := func() {
		r := h.result()
		if sent && reflect.DeepEqual(r, last) {
			return
		}
		if !sent {
			f.Snapshot(r, nil)
		} else {
			raw, _ := json.Marshal(r)
			f.Change(live.Delta{Op: "replace", Value: raw}, nil)
		}
		last, sent = r, true
	}
	send()
	tick := time.NewTicker(d.Refresh)
	defer tick.Stop()
	var settle <-chan time.Time
	for {
		select {
		case <-f.Context().Done():
			return nil
		case <-tick.C:
			if err := h.readTenants(); err != nil {
				log.Warn(f.Context(), "reading a guest's tenants: %v", err)
			}
			send()
		case <-h.reread:
			if err := h.readTenants(); err != nil {
				log.Warn(f.Context(), "reading a guest's tenants: %v", err)
			}
			if settle == nil {
				settle = time.After(d.Settle)
			}
		case <-h.poke:
			if settle == nil {
				settle = time.After(d.Settle)
			}
		case <-settle:
			settle = nil
			send()
		}
	}
}

// signal asks the loop to read the tenants again and send.
func (h *home) signal() {
	select {
	case h.reread <- struct{}{}:
	default:
	}
}

func (h *home) changed() {
	select {
	case h.poke <- struct{}{}:
	default:
	}
}

// readTenants opens the queries of tenants the guest joined and closes
// those of tenants they left.
func (h *home) readTenants() error {
	list, err := h.d.Tenants(h.f.Context(), h.user)
	if err != nil {
		return err
	}
	if h.member {
		// a member's workbench shows only the global tenant (forge 68e-1),
		// never the tenants where they are a guest
		list = slices.DeleteFunc(slices.Clone(list), func(t identity.GuestTenant) bool { return t.ID != features.GlobalTenantID })
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	keep := map[uint64]bool{}
	for _, t := range list {
		keep[t.ID] = true
		switch old := h.tenants[t.ID]; {
		case old == nil:
			h.open(t)
		case old.ready && old.empty() && !time.Now().Before(old.retryAt):
			// a guest is a guest somewhere for a space: a tenant showing
			// none was read (or refused) before the roles of a join reached
			// its rules, which reruns nothing, so it is read again (forge
			// 68g-1); so is a member's global tenant after they join a
			// global space from the Spaces side view (forge 68g-3)
			old.cancel()
			delete(h.tenants, t.ID)
			h.open(t)
		default:
			old.info = t
		}
	}
	for id, t := range h.tenants {
		if !keep[id] {
			t.cancel()
			delete(h.tenants, id)
		}
	}
	h.order = list
	return nil
}

// open starts a tenant's queries, as the guest there; h.mu is held.
func (h *home) open(info identity.GuestTenant) {
	ctx, cancel := context.WithCancel(h.f.Context())
	args := h.f.Args()
	args.Ctx = ctx
	args.Principal = features.Principal{Kind: features.PrincipalUser, UserID: h.user, TenantID: info.ID, Guest: true}
	t := &tenant{info: info, cancel: cancel, args: args,
		unread: &Unreads{Subscriptions: h.d.Subscriptions, Args: args, Changed: h.changed}}
	h.tenants[info.ID] = t
	Follow(h.d.Subscriptions, args, channelsQuery, nil, func(v any, ok bool) {
		h.mu.Lock()
		t.channels, t.ready = v, true
		if !ok {
			t.channels = nil
		}
		if t.empty() {
			// read again a moment later, a few times, then at Refresh
			// (never at once: the signal below would spin on it)
			wait := h.d.Refresh / 2
			if h.retries[info.ID] < quickRetries {
				h.retries[info.ID]++
				wait = 2 * time.Second
				time.AfterFunc(wait, h.signal)
			}
			t.retryAt = time.Now().Add(wait)
		} else {
			delete(h.retries, info.ID)
		}
		ids := []string{}
		for _, c := range channelsOf(t.channels) {
			ids = append(ids, c.ID)
		}
		t.unread.Follow(ids)
		h.mu.Unlock()
		h.signal() // a change in the guest's channels may be a space left
	})
	if !h.member {
		Follow(h.d.Subscriptions, args, budgetsQuery, nil, func(v any, ok bool) {
			h.mu.Lock()
			if !ok {
				v = nil // no budgets there, or none for them
			}
			t.budgets = v
			h.mu.Unlock()
			h.signal() // one that went may be the last thing there
		})
	}
	Follow(h.d.Subscriptions, args, countQuery, nil, func(v any, _ bool) {
		h.mu.Lock()
		t.count = v
		h.mu.Unlock()
		h.changed()
	})
}

func (h *home) closeAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, t := range h.tenants {
		t.cancel()
	}
}

// result builds what the query gives from every tenant's last answers.
func (h *home) result() Result {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := Result{Tenants: []Tenant{}}
	for _, info := range h.order {
		t := h.tenants[info.ID]
		if t == nil {
			continue
		}
		out := Tenant{ID: strconv.FormatUint(info.ID, 10), Name: info.Name, Global: info.ID == features.GlobalTenantID,
			Notifications: countOf(t.count), Spaces: []Space{}, Channels: []Channel{}, Ready: t.ready}
		spaces := map[string]*Space{}
		var order []string
		for _, s := range spacesOf(t.channels) {
			s := s
			s.Channels = []Channel{}
			s.Menu = rowmenu.Space(s.actions, s.Library, false) // a space's settings are Messaging's own page
			spaces[s.ID] = &s
			order = append(order, s.ID)
		}
		rows := slices.DeleteFunc(channelsOf(t.channels), func(c channelRow) bool { return c.Archived })
		count, at := map[string]int{}, map[string]int{}
		for _, c := range rows {
			count[c.Space]++
		}
		for _, c := range rows {
			at[c.Space]++
			ch := Channel{ID: c.ID, Name: c.Name, Kind: c.Kind, Style: c.Style, Peer: c.PeerName}
			ch.Unread, ch.LastAt = t.unread.Of(c.ID, c.Seen)
			ch.Count, ch.Move = c.Seen+ch.Unread, slices.Contains(c.Actions, "move")
			ch.Menu = rowmenu.Channel(c.Actions, ch.Unread, at[c.Space] > 1, at[c.Space] < count[c.Space])
			out.Unread += ch.Unread
			if s := spaces[c.Space]; s != nil {
				s.Channels = append(s.Channels, ch)
				s.Unread += ch.Unread
				continue
			}
			out.Channels = append(out.Channels, ch)
		}
		for _, id := range order {
			out.Spaces = append(out.Spaces, *spaces[id])
		}
		out.Communities = communitiesOf(t.channels)
		out.Shared = budgetsOf(t.budgets)
		r.Notifications += out.Notifications
		r.Unread += out.Unread
		r.Tenants = append(r.Tenants, out)
	}
	sort.SliceStable(r.Tenants, func(i, j int) bool { return r.Tenants[i].Global && !r.Tenants[j].Global })
	if h.member {
		r.Offered = h.offered()
	}
	return r
}

// followGlobals follows the global tenant's spaces, as its service
// principal, for the spaces a member may join (forge 68e-1).
func (h *home) followGlobals() {
	args := h.f.Args()
	args.Principal = features.ServicePrincipal(features.GlobalTenantID)
	params, _ := json.Marshal(map[string]string{"entity": "nexusSpace"})
	Follow(h.d.Subscriptions, args, "records.list", params, func(v any, ok bool) {
		h.mu.Lock()
		h.globals = v
		if !ok {
			h.globals = nil
		}
		h.mu.Unlock()
		h.changed()
	})
}

// roleOf is a person's role in a space as they read it: a built-in's name,
// or the tenant's name for a custom one (forge 68x-2).
func roleOf(space map[string]any) string {
	if role := text(space["role"]); !strings.HasPrefix(role, "role:") {
		return role
	}
	return text(space["roleName"])
}

// offered is the global spaces open to every Axiom member that the member
// is not in; h.mu is held.
func (h *home) offered() []Space {
	joined := map[string]bool{}
	if t := h.tenants[features.GlobalTenantID]; t != nil {
		for _, s := range spacesOf(t.channels) {
			joined[s.ID] = true
		}
	}
	var rows map[string]map[string]any
	decode(h.globals, &rows)
	out := []Space{}
	for _, m := range rows {
		id := text(m["_id"])
		if role := OfferedRole(m); role != "" && !joined[id] {
			out = append(out, Space{ID: id, Name: text(m["name"]), Icon: text(m["icon"]), Role: role, Channels: []Channel{}})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// The shapes read from nexus.channels.
type channelRow struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Style    string `json:"style"`
	Space    string `json:"space"`
	PeerName string `json:"peerName"`
	Seen     int    `json:"seen"`
	Archived bool
	Actions  []string
}

// budgetsOf is the budgets budget.plans gave.
func budgetsOf(v any) []Shared {
	var r struct {
		Plans []struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Changes bool   `json:"changes"`
		} `json:"plans"`
	}
	decode(v, &r)
	var out []Shared
	for _, p := range r.Plans {
		out = append(out, Shared{App: "budget", ID: p.ID, Name: p.Name, Changes: p.Changes})
	}
	return out
}

func decode(v any, into any) {
	raw, err := json.Marshal(v)
	if err == nil {
		_ = json.Unmarshal(raw, into)
	}
}

func channelsOf(v any) []channelRow {
	var r struct {
		Channels []json.RawMessage `json:"channels"`
	}
	decode(v, &r)
	out := make([]channelRow, 0, len(r.Channels))
	for _, raw := range r.Channels {
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		c := channelRow{ID: text(m["id"]), Name: text(m["name"]), Kind: text(m["kind"]), Style: text(m["style"]),
			Space: text(m["space"]), PeerName: text(m["peerName"]), Seen: number(m["seen"]), Archived: m["archived"] == true, Actions: rowmenu.Strings(m["actions"])}
		if c.ID != "" {
			out = append(out, c)
		}
	}
	return out
}

func spacesOf(v any) []Space {
	var r struct {
		Spaces []map[string]any `json:"spaces"`
	}
	decode(v, &r)
	out := make([]Space, 0, len(r.Spaces))
	for _, m := range r.Spaces {
		if id := text(m["id"]); id != "" {
			lib, _ := m["library"].(bool)
			out = append(out, Space{ID: id, Name: text(m["name"]), Icon: text(m["icon"]), Role: roleOf(m), Library: lib, Authors: m["authors"] == true, Write: text(m["write"]), Community: text(m["community"]), actions: rowmenu.Strings(m["actions"])})
		}
	}
	return out
}

// communitiesOf reads nexus.channels' communities (forge 68j-1).
func communitiesOf(v any) []Community {
	var r struct {
		Communities []Community `json:"communities"`
	}
	decode(v, &r)
	var out []Community
	for _, c := range r.Communities {
		if c.ID != "" && len(c.Spaces) > 0 {
			out = append(out, c)
		}
	}
	return out
}

// countOf reads notifications.count's {groups: [{values: {count}}]}.
func countOf(v any) int {
	var r struct {
		Groups []struct {
			Values map[string]any `json:"values"`
		} `json:"groups"`
	}
	decode(v, &r)
	if len(r.Groups) == 0 {
		return 0
	}
	return number(r.Groups[0].Values["count"])
}

func text(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case nil:
		return ""
	}
	raw, _ := json.Marshal(v)
	return string(raw)
}

func number(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(x)
		return n
	}
	return 0
}
