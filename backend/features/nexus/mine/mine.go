// Package mine is the live query nexus.mine (forge 26m): every Nexus space a
// member has to do with, in their own tenant and in the global one, each
// once with how (they own it, help run it, are in it, wait to be let in or
// may join it), and their channels with unread counts. Messaging's home,
// side panel and Spaces page all read it, so they never disagree. It
// decides what a person may do with spaceaccess, as every command does.
package mine

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity/guest/home"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	"github.com/SgtFlame/foundation/backend/features/nexus/rowmenu"
	"github.com/SgtFlame/foundation/backend/features/nexus/spaceaccess"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// Query is the live query's name.
const Query = "nexus.mine"

// The sections a space is listed under, each under the first that is true.
const (
	Own     = "own"
	Manage  = "manage"
	Member  = "member"
	Waiting = "waiting"
	Join    = "join"
)

var sections = []string{Own, Manage, Member, Waiting, Join}

// Deps are what the query reads.
type Deps struct {
	Records data.Deps
	// Subscriptions opens the tenants' queries.
	Subscriptions *subscribe.Subscriptions
	// Member is what a member's request naming a tenant runs as
	// (liveservice.MemberArgs): in the global tenant its guest or a Global
	// spaces administrator, refused when they are neither.
	Member func(args features.ServiceArgs, tenant string) (features.ServiceArgs, *features.ServiceResponse)
	// Name is a tenant's name (identity), the heading of its spaces; nil
	// leaves it out.
	Name func(ctx context.Context, tenant uint64) string
	// Join joins args' member to a global space (nexus/global), for the
	// *Join global space* node.
	Join func(args features.ServiceArgs, space string) (role string, fail *features.ServiceResponse)
	// Bus sends the commands of the *Send in a space's tenant* node.
	Bus *bus.Bus
	// Refresh is how often roles and the global tenant's reach are looked
	// at again when nothing else changes (30 s by default).
	Refresh time.Duration
	// Settle is how long changes are gathered before one is sent (100 ms).
	Settle time.Duration
}

// Result is what the query gives.
type Result struct {
	// Global tells that the caller's own tenant is the global one, whose
	// spaces are then not marked as global
	Global bool    `json:"global"`
	Tenant string  `json:"tenant"` // the caller's tenant's name
	Spaces []Space `json:"spaces"`
	// Channels are nexus.channels' rows with {tenant, spaceName, spaceIcon,
	// unread, lastAt, menu}, archived ones left out
	Channels    []map[string]any `json:"channels"`
	Communities []any            `json:"communities"`
	Unread      int              `json:"unread"`
}

// Space is one space and how the caller stands to it.
type Space struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
	Private     bool   `json:"private"`
	Community   string `json:"community"`
	// Tenant is the global tenant's id for a global space, empty for one of
	// the caller's own tenant: what a workbench: link names
	Tenant string `json:"tenant"`
	// Section is own, manage, member, waiting or join
	Section string `json:"section"`
	// Role is the role held, or for one to join the role joining gives:
	// viewer, writer, moderator, owner or role:<id>; empty for none
	Role     string `json:"role"`
	RoleName string `json:"roleName"`
	Joined   bool   `json:"joined"`
	// Manage, Join, Leave and MakeChannels are what the server lets them do
	Manage       bool `json:"manage"`
	Join         bool `json:"join"`
	Leave        bool `json:"leave"`
	MakeChannels bool `json:"makeChannels"`
	// Can is what their role lets them do there, by space permission
	Can     map[string]bool `json:"can"`
	Library bool            `json:"library"`
	// Authors tells a space where authors share books (forge 81n-3), Write
	// the web page about writing there, and MarkAdult whether they are asked
	// to mark a book for adults
	Authors   bool   `json:"authors"`
	Write     string `json:"write"`
	MarkAdult bool   `json:"markAdult"`
	// Channel is the first of the caller's channels in it, which opening
	// the space opens
	Channel string `json:"channel"`
	Unread  int    `json:"unread"`
	// Menu is what a right-click offers on it (forge 26m-4)
	Menu []rowmenu.Item `json:"menu"`
}

// Contribute registers nexus.mine and the *Join global space* node.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	contributeJoin(reg, deps)
	contributeSend(reg, deps)
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: Query, Source: "nexus"}, Title: "My spaces and conversations",
		Description: "Every Nexus space the caller has to do with, in their own tenant and the global one (forge 26m), each once: {global, tenant (its name), spaces: [{id, name, description, icon, private, community, tenant (2 for a global space, else empty), section (own: they own it; manage: they may manage it or its people, joined or not; member; waiting: they asked to join; join: they may join it), role, roleName, joined, manage, join, leave, makeChannels, can (each space permission their role gives), library, authors (authors share books there, forge 81n-3), write (the web page about writing there), markAdult (books for adults are to be marked), channel (the first of their channels there), unread, menu}], channels: [nexus.channels' rows with tenant, spaceName, spaceIcon, unread, lastAt and menu, what a right-click offers (forge 26m-4)], communities, unread}. A private space is named only to those in it, waiting for it or able to manage it. For members; guests have guest.home.",
		Model:       live.ModelMay,
		Run:         func(f live.Feed) error { return run(f, deps()) },
	})
}

// side is one tenant as the caller sees it.
type side struct {
	args        features.ServiceArgs // the caller there
	global      bool                 // the global tenant, beside the caller's own
	cancel      context.CancelFunc
	unread      *home.Unreads
	channels    map[string]any // nexus.channels' answer; nil when refused
	answered    bool
	spaces      map[string]map[string]any // every space, as the tenant's service
	members     map[string]map[string]any // the caller's memberships
	owners      map[string]map[string]any // every owner's membership
	stopChannel context.CancelFunc
	reopenAt    time.Time // when nexus.channels is asked again
	retries     int
}

type view struct {
	f     live.Feed
	d     Deps
	me    string
	poke  chan struct{}
	mu    sync.Mutex
	name  string
	own   *side
	other *side // the global tenant; its args are empty when only joining is possible
}

func run(f live.Feed, d Deps) error {
	if d.Refresh <= 0 {
		d.Refresh = 30 * time.Second
	}
	if d.Settle <= 0 {
		d.Settle = 100 * time.Millisecond
	}
	p := f.Args().Principal
	if p.Kind != features.PrincipalUser || p.UserID == 0 || p.Guest || d.Subscriptions == nil {
		f.Snapshot(Result{Spaces: []Space{}, Channels: []map[string]any{}, Communities: []any{}}, nil)
		<-f.Context().Done()
		return nil
	}
	v := &view{f: f, d: d, me: strconv.FormatUint(p.UserID, 10), poke: make(chan struct{}, 1)}
	if d.Name != nil {
		v.name = d.Name(f.Context(), p.TenantID)
	}
	v.mu.Lock()
	v.own = v.open(f.Args(), p.TenantID, false)
	v.mu.Unlock()
	v.reach()
	defer func() {
		v.mu.Lock()
		defer v.mu.Unlock()
		for _, s := range []*side{v.own, v.other} {
			if s != nil {
				s.cancel()
			}
		}
	}()

	var last any
	sent := false
	tick := time.NewTicker(d.Refresh)
	defer tick.Stop()
	first := time.After(3 * time.Second) // answer without a tenant that does not
	settle := (<-chan time.Time)(nil)
	send := func(force bool) {
		if !sent && !force && !v.ready() {
			return
		}
		r := v.result()
		if sent && reflect.DeepEqual(r, last) {
			return
		}
		if sent {
			raw, _ := json.Marshal(r)
			f.Change(live.Delta{Op: "replace", Value: raw}, nil)
		} else {
			f.Snapshot(r, nil)
		}
		last, sent = r, true
	}
	for {
		select {
		case <-f.Context().Done():
			return nil
		case <-first:
			send(true)
		case <-tick.C:
			v.reach()
			send(true)
		case <-v.poke:
			if settle == nil {
				settle = time.After(d.Settle)
			}
		case <-settle:
			settle = nil
			v.reach()
			send(false)
		}
	}
}

func (v *view) changed() {
	select {
	case v.poke <- struct{}{}:
	default:
	}
}

// reach follows the global tenant as whoever the caller is there now: its
// guest, a Global spaces administrator, or nobody yet, who may still join.
func (v *view) reach() {
	args := v.f.Args()
	if args.Principal.TenantID == features.GlobalTenantID {
		return
	}
	in := features.ServiceArgs{Ctx: args.Ctx, Meta: args.Meta}
	if v.d.Member != nil {
		if a, fail := v.d.Member(args, strconv.FormatUint(features.GlobalTenantID, 10)); fail == nil && a.Principal.TenantID == features.GlobalTenantID {
			in = a
		}
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.other != nil && reflect.DeepEqual(v.other.args.Principal, in.Principal) {
		return
	}
	if v.other != nil {
		v.other.cancel()
	}
	v.other = v.open(in, features.GlobalTenantID, true)
}

// open follows one tenant; v.mu is held.
func (v *view) open(args features.ServiceArgs, tenant uint64, global bool) *side {
	ctx, cancel := context.WithCancel(v.f.Context())
	args.Ctx = ctx
	s := &side{args: args, global: global, cancel: cancel}
	s.unread = &home.Unreads{Subscriptions: v.d.Subscriptions, Args: args, Changed: v.changed}
	svc := args
	svc.Principal = features.ServicePrincipal(tenant)
	list := func(into *map[string]map[string]any, entity string, where map[string]any) {
		params, _ := json.Marshal(map[string]any{"entity": entity, "where": where})
		home.Follow(v.d.Subscriptions, svc, "records.list", params, func(a any, _ bool) {
			rows := map[string]map[string]any{}
			decode(a, &rows)
			byID := make(map[string]map[string]any, len(rows))
			for _, r := range rows {
				byID[text(r["_id"])] = r
			}
			v.mu.Lock()
			*into = byID
			v.mu.Unlock()
			v.changed()
		})
	}
	list(&s.spaces, "nexusSpace", map[string]any{})
	list(&s.members, "nexusSpaceMember", map[string]any{"user": v.me})
	list(&s.owners, "nexusSpaceMember", map[string]any{"role": spaceaccess.Owner})
	if args.Principal.UserID == 0 {
		s.answered = true // nobody there yet: only what they may join
		return s
	}
	v.ask(s)
	return s
}

// ask opens a tenant's nexus.channels as the caller there; v.mu is held.
func (v *view) ask(s *side) {
	if s.stopChannel != nil {
		s.stopChannel()
	}
	ctx, cancel := context.WithCancel(s.args.Context())
	s.stopChannel = cancel
	s.reopenAt = time.Time{}
	args := s.args
	args.Ctx = ctx
	home.Follow(v.d.Subscriptions, args, "nexus.channels", nil, func(a any, ok bool) {
		v.mu.Lock()
		if ctx.Err() == nil {
			s.answered = true
			s.channels = nil
			if ok {
				s.channels, _ = a.(map[string]any)
			}
			var ids []string
			for _, c := range objects(s.channels["channels"]) {
				if c["archived"] != true {
					ids = append(ids, text(c["id"]))
				}
			}
			s.unread.Follow(ids)
		}
		v.mu.Unlock()
		v.changed()
	})
}

func (v *view) ready() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, s := range []*side{v.own, v.other} {
		if s != nil && (!s.answered || s.spaces == nil || s.members == nil || s.owners == nil) {
			return false
		}
	}
	return true
}

// result builds what the query gives from both tenants' last answers.
func (v *view) result() Result {
	v.mu.Lock()
	defer v.mu.Unlock()
	r := Result{Global: v.f.Args().Principal.TenantID == features.GlobalTenantID, Tenant: v.name, Spaces: []Space{}, Channels: []map[string]any{}, Communities: []any{}}
	for _, s := range []*side{v.own, v.other} {
		if s != nil {
			v.add(&r, s)
		}
	}
	slices.SortStableFunc(r.Spaces, func(a, b Space) int {
		return cmp.Or(cmp.Compare(slices.Index(sections, a.Section), slices.Index(sections, b.Section)),
			cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	return r
}

// add puts one tenant's spaces and channels in r; v.mu is held.
func (v *view) add(r *Result, s *side) {
	tenant := ""
	if s.global {
		tenant = strconv.FormatUint(features.GlobalTenantID, 10)
	}
	ownersOf := map[string][]any{}
	for _, m := range s.owners {
		ownersOf[text(m["space"])] = append(ownersOf[text(m["space"])], m)
	}
	mine := map[string]map[string]any{}
	for _, m := range s.members {
		mine[text(m["space"])] = m
	}
	first, unread := map[string]string{}, map[string]int{}
	var shown []map[string]any
	count := map[string]int{} // the channels shown in each space
	for _, c := range objects(s.channels["channels"]) {
		if text(c["id"]) != "" && c["archived"] != true {
			shown = append(shown, c)
			count[text(c["space"])]++
		}
	}
	at := map[string]int{}
	for _, c := range shown {
		id, space := text(c["id"]), text(c["space"])
		n, lastAt := s.unread.Of(id, number(c["seen"]))
		row := maps.Clone(c)
		rec := s.spaces[space]
		row["tenant"], row["unread"], row["lastAt"], row["spaceName"], row["spaceIcon"] = tenant, n, lastAt, text(rec["name"]), text(rec["icon"])
		at[space]++
		row["menu"] = rowmenu.Channel(rowmenu.Strings(c["actions"]), n, at[space] > 1, at[space] < count[space])
		r.Channels = append(r.Channels, row)
		r.Unread += n
		unread[space] += n
		if first[space] == "" {
			first[space] = id
		}
	}
	for _, c := range objects(s.channels["communities"]) {
		row := maps.Clone(c)
		row["tenant"] = tenant
		r.Communities = append(r.Communities, row)
	}
	named, actions := map[string]bool{}, map[string][]string{}
	for _, c := range objects(s.channels["spaces"]) {
		named[text(c["id"])] = true
		actions[text(c["id"])] = rowmenu.Strings(c["actions"])
	}
	late := false
	for id, rec := range s.spaces {
		if rec["archived"] == true {
			continue
		}
		sp, ok := v.stand(s, rec, mine[id], spaceaccess.Owners(rec, ownersOf[id]))
		if !ok {
			continue
		}
		sp.Tenant, sp.Channel, sp.Unread = tenant, first[id], unread[id]
		sp.Menu = rowmenu.Space(actions[id], sp.Library, sp.Manage)
		r.Spaces = append(r.Spaces, sp)
		late = late || sp.Joined && !named[id]
	}
	v.again(s, late)
}

// again asks nexus.channels anew while it lacks a space the caller is in:
// the roles a join gives reach the rules a moment after the membership,
// which reruns nothing. A few times quickly, then at each Refresh.
func (v *view) again(s *side, late bool) {
	switch now := time.Now(); {
	case !late || !s.answered || s.args.Principal.UserID == 0:
		if !late {
			s.retries, s.reopenAt = 0, time.Time{}
		}
	case s.reopenAt.IsZero():
		wait := v.d.Refresh
		if s.retries < 5 {
			wait = min(wait, 2*time.Second)
			s.retries++
		}
		s.reopenAt = now.Add(wait)
		time.AfterFunc(wait+10*time.Millisecond, v.changed)
	case !now.Before(s.reopenAt):
		v.ask(s)
	}
}

// stand is how the caller stands to one space: false when it is not theirs
// to see.
func (v *view) stand(s *side, rec, member map[string]any, owners []string) (Space, bool) {
	ctx, p, id := s.args.Context(), s.args.Principal, text(rec["_id"])
	private, _ := rec["private"].(bool)
	volumes, _ := rec["volumes"].([]any)
	sp := Space{ID: id, Name: text(rec["name"]), Description: text(rec["description"]), Icon: text(rec["icon"]),
		Private: private, Community: text(rec["community"]), Library: len(volumes) > 0,
		Authors: rec["authors"] == true, MarkAdult: rec["markAdult"] == true}
	if sp.Authors {
		sp.Write = text(rec["writeLink"])
	}
	asked := member != nil && text(member["status"]) == "requested"
	if p.UserID != 0 {
		held := spaceaccess.Find(ctx, p, rec, member)
		can := spaceaccess.Can(ctx, p, id, held)
		manages := spaceaccess.Manages(can)
		sp.Role, sp.RoleName = held.Name, spaceaccess.Title(p.TenantID, held.Name)
		sp.Joined = member != nil && !asked
		sp.Can = can
		sp.MakeChannels = can["makeChannels"]
		sp.Manage = manages || spaceaccess.Rescues(ctx, v.d.Records, p, rec, owners)
		sp.Leave = sp.Joined && !(slices.Contains(owners, v.me) && len(owners) < 2)
		switch {
		case held.Name == spaceaccess.Owner:
			sp.Section = Own
		case manages, sp.Manage && !sp.Joined: // an administrator may manage where they only read
			sp.Section = Manage
		case asked:
			sp.Section = Waiting
		case sp.Joined:
			sp.Section = Member
		}
	}
	if !sp.Joined && !asked {
		given := sp.Role
		if s.global {
			given = home.OfferedRole(rec)
			sp.Join = given != ""
		} else if s.channels != nil && (!private || given != "") { // who may not read spaces joins none
			sp.Join = true
			if given == "" {
				given = spaceaccess.Writer
			}
		}
		if sp.Join && sp.Section == "" {
			sp.Section, sp.Role, sp.RoleName = Join, given, spaceaccess.Title(p.TenantID, given)
		}
	}
	return sp, sp.Section != ""
}

func objects(v any) []map[string]any {
	list, _ := v.([]any)
	out := make([]map[string]any, 0, len(list))
	for _, x := range list {
		if m, ok := x.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func decode(v any, into any) {
	if raw, err := json.Marshal(v); err == nil {
		_ = json.Unmarshal(raw, into)
	}
}

func text(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}

func number(v any) int {
	n, _ := v.(float64)
	return int(n)
}
