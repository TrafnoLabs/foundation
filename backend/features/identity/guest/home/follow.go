package home

// What guest.home shares with a member's nexus.mine (forge 26m-1): one
// followed query, the unread counts of a set of channels, and which global
// spaces every Axiom member may join.

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
)

// Follow opens one query as args and calls fn with its value each time it
// changes (ok false when it failed, which stops it), until args' context
// ends.
func Follow(subs *subscribe.Subscriptions, args features.ServiceArgs, query string, params json.RawMessage, fn func(v any, ok bool)) {
	if subs == nil {
		return
	}
	s := &sink{fn: fn}
	if fail := subs.Open(subscribe.OpenArgs{ServiceArgs: args, Query: query, Params: params, Sink: s}); fail != nil {
		// the app may not be installed there, or the guest gone
		go fn(nil, false)
	}
}

// sink keeps one query's value.
type sink struct {
	mu    sync.Mutex
	value any
	fn    func(v any, ok bool)
}

func (s *sink) Snapshot(data any, _ live.Position) {
	raw, _ := json.Marshal(data)
	var v any
	_ = json.Unmarshal(raw, &v)
	s.mu.Lock()
	s.value = v
	s.mu.Unlock()
	s.fn(v, true)
}

func (s *sink) Change(d live.Delta, _ live.Position) {
	if d.Op == "reached" {
		return
	}
	s.mu.Lock()
	s.value = live.Apply(s.value, d)
	v := s.value
	s.mu.Unlock()
	s.fn(v, true)
}

func (s *sink) Failed(features.ServiceResponse) { s.fn(nil, false) }

// Unreads keeps nexus.unread open for each of one tenant's channels, as the
// person there.
type Unreads struct {
	Subscriptions *subscribe.Subscriptions
	Args          features.ServiceArgs
	Changed       func() // a count changed

	mu     sync.Mutex
	counts map[string]any
	opened map[string]*opened
}

type opened struct{ cancel context.CancelFunc }

// Follow opens the counts of channels not followed yet and closes those of
// channels no longer named.
func (u *Unreads) Follow(channels []string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.opened == nil {
		u.opened, u.counts = map[string]*opened{}, map[string]any{}
	}
	want := map[string]bool{}
	for _, id := range channels {
		want[id] = true
		if u.opened[id] != nil {
			continue
		}
		ctx, cancel := context.WithCancel(u.Args.Context())
		o := &opened{cancel: cancel}
		u.opened[id] = o
		args := u.Args
		args.Ctx = ctx
		params, _ := json.Marshal(map[string]string{"channel": id})
		Follow(u.Subscriptions, args, unreadQuery, params, func(v any, ok bool) {
			u.mu.Lock()
			if u.opened[id] != o { // closed meanwhile
				u.mu.Unlock()
				return
			}
			u.counts[id] = v
			if !ok { // opened again when the channels are next followed
				cancel()
				delete(u.opened, id)
			}
			u.mu.Unlock()
			u.Changed()
		})
	}
	for id, o := range u.opened {
		if !want[id] {
			o.cancel()
			delete(u.opened, id)
			delete(u.counts, id)
		}
	}
}

// Of is how many messages of a channel are unread, given how many the
// person has seen, and when the last one came.
func (u *Unreads) Of(channel string, seen int) (int, string) {
	u.mu.Lock()
	m, _ := u.counts[channel].(map[string]any)
	u.mu.Unlock()
	return max(0, number(m["count"])-seen), text(m["lastAt"])
}

// OfferedRole is the role any Axiom member gets by joining a global space
// (forge 68e-1), from its record: viewer or writer by its members audience,
// empty when it is archived or not open to them.
func OfferedRole(space map[string]any) string {
	role := ""
	if text(space["_id"]) == "" || space["archived"] == true {
		return role
	}
	auds, _ := space["audiences"].([]any)
	for _, a := range auds {
		am, _ := a.(map[string]any)
		if text(am["who"]) != "members" {
			continue
		}
		switch r := text(am["role"]); {
		case r == "viewer" && role == "":
			role = r
		case r == "writer" || r == "moderator":
			role = "writer" // an Axiom member joins as a writer at most
		}
	}
	return role
}
