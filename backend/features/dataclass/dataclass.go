// Package dataclass is how sensitive the data a piece of work has read is
// (forge 64f-2): every Volume has a class, a retrieval segment carries its
// Volume's, and a run's Holder collects the classes of what it put before
// a model, so the model policy (ai.policy) can keep, say, material
// non-public information away from a model in a vendor's cloud.
//
// The classes are ordered: public < internal < confidential < mnpi. A run
// holds a Set of them; a model call is checked against each it holds.
package dataclass

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
)

// Class is one data class, by name.
type Class string

const (
	Public       Class = "public"
	Internal     Class = "internal"
	Confidential Class = "confidential"
	MNPI         Class = "mnpi" // material non-public information

	// Closed is what a person closed to AI altogether (forge 81c-1), such
	// as their book: no model reads it, whatever the model policy says, not
	// even one of the firm's own. It is not a choice among the classes: a
	// Volume is closed and opened (volumeservice.SetClosed) and keeps the
	// class it has.
	Closed Class = "closed"
)

// Default is the class of a Volume that names none.
const Default = Internal

// All are the classes to choose from, least sensitive first.
var All = []Class{Public, Internal, Confidential, MNPI}

// ranked are all the classes a run may hold, least sensitive first.
var ranked = append(slices.Clone(All), Closed)

// Valid is whether c is a class one may choose, which Closed is not.
func (c Class) Valid() bool { return slices.Contains(All, c) }

// Rank is c's place in the order (0 for public), -1 for no class.
func (c Class) Rank() int { return slices.Index(ranked, c) }

// Or is c, or def when c is empty.
func (c Class) Or(def Class) Class {
	if c == "" {
		return def
	}
	return c
}

// Set is a set of classes, as bits by rank, so a features.Meta holding one
// stays comparable. Its JSON is the list of names.
type Set uint8

// Of is the set of classes; empty and unknown names are left out.
func Of(classes ...Class) Set {
	var s Set
	for _, c := range classes {
		if r := c.Rank(); r >= 0 {
			s |= 1 << r
		}
	}
	return s
}

// Has is whether s holds c.
func (s Set) Has(c Class) bool { r := c.Rank(); return r >= 0 && s&(1<<r) != 0 }

// Classes are s's classes, least sensitive first.
func (s Set) Classes() []Class {
	var out []Class
	for _, c := range ranked {
		if s.Has(c) {
			out = append(out, c)
		}
	}
	return out
}

// Highest is s's most sensitive class, empty for none.
func (s Set) Highest() Class {
	cs := s.Classes()
	if len(cs) == 0 {
		return ""
	}
	return cs[len(cs)-1]
}

// String is the names joined by commas.
func (s Set) String() string {
	names := make([]string, 0, len(ranked))
	for _, c := range s.Classes() {
		names = append(names, string(c))
	}
	return strings.Join(names, ",")
}

func (s Set) MarshalJSON() ([]byte, error) {
	cs := s.Classes()
	if cs == nil {
		cs = []Class{}
	}
	return json.Marshal(cs)
}

func (s *Set) UnmarshalJSON(b []byte) error {
	var cs []Class
	if err := json.Unmarshal(b, &cs); err != nil {
		return err
	}
	*s = Of(cs...)
	return nil
}

// Holder collects the classes of what a run has read. It is shared by
// everything the run does, so a tool's result raises what later model
// calls of the run hold.
type Holder struct {
	mu  sync.Mutex
	set Set
}

// Add adds classes to h; a nil Holder ignores them.
func (h *Holder) Add(s Set) {
	if h == nil || s == 0 {
		return
	}
	h.mu.Lock()
	h.set |= s
	h.mu.Unlock()
}

// Set is what h holds.
func (h *Holder) Set() Set {
	if h == nil {
		return 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.set
}

// ErrClosed is what a model is answered in place of anything that is closed
// to AI (forge 81c-1), and what a person reads when they ask for its work.
var ErrClosed = errors.New("this is closed to AI: the people who write here have turned AI off, so it can be neither read nor changed by one. Say so, and work without it")

type modelKey struct{}

// How a run's reads are for a model.
const (
	reads = iota + 1
	decides
)

// ForModel is ctx for work whose answer goes to a model outside Axiom, such
// as a connected program's (forge 77g-1): what is closed to AI is left out
// of what it reads (records/data), and what notes that it is closed is not
// answered at all (live/subscribe, liveservice). Only the server marks a
// connection; no client says it of itself, or leaves it out.
func ForModel(ctx context.Context) context.Context { return context.WithValue(ctx, modelKey{}, reads) }

// Deciding is ctx, when it is for a model, for deciding commands: a command
// must see every record it needs to decide right, so what is closed is not
// left out but noted, and the whole is refused. Any other ctx is itself.
func Deciding(ctx context.Context) context.Context {
	if !IsForModel(ctx) {
		return ctx
	}
	return context.WithValue(ctx, modelKey{}, decides)
}

// Unmarked is ctx for the server's own reading on the way to such an
// answer, such as telling what is closed.
func Unmarked(ctx context.Context) context.Context {
	if !IsForModel(ctx) {
		return ctx
	}
	return context.WithValue(ctx, modelKey{}, 0)
}

func model(ctx context.Context) int {
	if ctx == nil {
		return 0
	}
	n, _ := ctx.Value(modelKey{}).(int)
	return n
}

// IsForModel tells whether what ctx's work answers goes to a model outside.
func IsForModel(ctx context.Context) bool { return model(ctx) != 0 }

// LeavesOut tells whether reads on ctx leave out what is closed to AI.
func LeavesOut(ctx context.Context) bool { return model(ctx) == reads }

type holderKey struct{}

// With is ctx carrying a new, empty Holder.
func With(ctx context.Context) (context.Context, *Holder) {
	h := &Holder{}
	return context.WithValue(ctx, holderKey{}, h), h
}

// Ensure is ctx carrying a Holder: its own if it has one, else a new one.
// A run (a chat round, a graph run) ensures one when it starts.
func Ensure(ctx context.Context) context.Context {
	if From(ctx) != nil {
		return ctx
	}
	ctx, _ = With(ctx)
	return ctx
}

// From is ctx's Holder, nil when it has none.
func From(ctx context.Context) *Holder {
	if ctx == nil {
		return nil
	}
	h, _ := ctx.Value(holderKey{}).(*Holder)
	return h
}

// Held is what ctx's Holder holds.
func Held(ctx context.Context) Set { return From(ctx).Set() }

type aroundKey struct{}

// Around is ctx knowing also what the work around it has read (forge 67c):
// a tool runs with a Holder of its own, and a chat round reads replies
// written from what earlier rounds read. HeldAll gives both; Held, which the
// model policy checks, only what the Holder holds.
func Around(ctx context.Context, s Set) context.Context {
	return context.WithValue(ctx, aroundKey{}, s|around(ctx))
}

func around(ctx context.Context) Set {
	s, _ := ctx.Value(aroundKey{}).(Set)
	return s
}

// HeldAll is what ctx's Holder holds and what the work around it has read:
// what words written here may come from. What sends words out of the tenant
// checks it.
func HeldAll(ctx context.Context) Set {
	if ctx == nil {
		return 0
	}
	return Held(ctx) | around(ctx)
}

// Note adds classes to ctx's Holder, if it has one. An empty class counts
// as Default: what names no class is internal.
func Note(ctx context.Context, classes ...Class) {
	h := From(ctx)
	if h == nil {
		return
	}
	for _, c := range classes {
		h.Add(Of(c.Or(Default)))
	}
}
