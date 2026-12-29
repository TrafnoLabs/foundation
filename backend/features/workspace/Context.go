package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strconv"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// Kinds of item a workspace's context lists (forge 16c). Kinds are open:
// a later source (Blackboards, channels, Docs folders) adds its own.
const (
	KindVolume = "volume"
	// KindChronicle are the entries a workspace always uses, whatever a
	// message is about.
	KindChronicle = "chronicle"
	// KindChronicleActive are the switches of the entries and story bibles
	// its AI may use at all (forge 16e): an entry's id or a project's
	// scope, "project:<page>". A switch covers what is under it, so one is
	// kept as it was set, on too; what has none is on. Off beats always
	// used.
	KindChronicleActive = "chronicleActive"
)

// Context is a workspace's active knowledge (forge 16c question 10): per
// kind, the items whose check differs from the kind's default, by id.
// Every item the person can read is listed in every workspace; a Volume is
// checked unless set false here, a Chronicle entry unchecked unless set
// true, so Default and a new workspace search what chat searched before.
type Context map[string]map[string]bool

// CheckedByDefault says whether a kind's items are checked when a
// workspace says nothing of them: Volumes are and memory may be used, no
// entry is always used, and unknown kinds are not checked.
func CheckedByDefault(kind string) bool { return kind == KindVolume || kind == KindChronicleActive }

// ParseContext reads a workspace's stored context; nothing, or something
// that is not one, is the defaults.
func ParseContext(raw json.RawMessage) Context {
	c := Context{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &c)
	}
	return c
}

// Checked says whether an item is checked in the context.
func (c Context) Checked(kind, id string) bool {
	if v, ok := c[kind][id]; ok {
		return v
	}
	return CheckedByDefault(kind)
}

// Differing are the ids of kind whose check is not the default (the
// unchecked Volumes, the checked entries), sorted.
func (c Context) Differing(kind string) []string {
	def := CheckedByDefault(kind)
	var out []string
	for id, on := range c[kind] {
		if on != def {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// IDs are Differing as numbers, leaving out any that is not one.
func (c Context) IDs(kind string) []uint64 {
	var out []uint64
	for _, id := range c.Differing(kind) {
		if n, err := strconv.ParseUint(id, 10, 64); err == nil && n != 0 {
			out = append(out, n)
		}
	}
	return out
}

// Switches are what the context says of the memory AI may use (forge 16e).
func (c Context) Switches() chronicle.Switches {
	s := chronicle.Switches{Entries: map[uint64]bool{}, Projects: map[string]bool{}}
	for id, on := range c[KindChronicleActive] {
		if chronicle.IsProject(id) {
			s.Projects[id] = on
		} else if n, err := strconv.ParseUint(id, 10, 64); err == nil && n != 0 {
			s.Entries[n] = on
		}
	}
	return s
}

// SwitchesOf reads the switches of the workspace work was asked for in, as
// they are now: a deleted one's are its person's Default's, where its chats
// are too, and a Default never made has none.
func SwitchesOf(ctx context.Context, store live.Store, tenant uint64, ref features.WorkspaceRef) (chronicle.Switches, error) {
	if ref.UserID == 0 || ref.ID == "" {
		return chronicle.Switches{}, nil
	}
	if store == nil {
		return chronicle.Switches{}, errors.New("the workspaces cannot be read yet")
	}
	for _, id := range []string{ref.ID, DefaultID} {
		if w, ok, err := read(ctx, store, tenant, ref.UserID, id); err != nil || ok {
			return ParseContext(w.Context).Switches(), err
		}
	}
	return chronicle.Switches{}, nil
}

// WatchSwitches calls changed whenever the switches of the workspace ref
// names are others than they were, until ctx ends. A workspace is saved
// often, for its layout alone too, which changes nothing here.
func WatchSwitches(ctx context.Context, store watcher, tenant uint64, ref features.WorkspaceRef, changed func()) error {
	if ref.UserID == 0 || ref.ID == "" {
		return nil
	}
	updates, err := store.Updates(ctx, tenant, Projector, TypeOf(ref.UserID)+".*")
	if err != nil {
		return err
	}
	last, _ := SwitchesOf(ctx, store, tenant, ref)
	go func() {
		for range updates {
			now, err := SwitchesOf(ctx, store, tenant, ref)
			if err != nil || reflect.DeepEqual(now, last) {
				continue
			}
			last = now
			changed()
		}
	}()
	return nil
}

type watcher interface {
	live.Store
	Updates(ctx context.Context, tenant uint64, projector, pattern string) (<-chan *live.Entry, error)
}

// Get reads one of args' principal's workspaces, from their own only:
// false when they have none by that id (another person's id is none).
func Get(args features.ServiceArgs, store live.Store, id string) (Workspace, bool) {
	p := args.Principal
	if store == nil || p.Kind != features.PrincipalUser || p.UserID == 0 || !live.ValidToken(id) {
		return Workspace{}, false
	}
	w, ok, err := read(args.Context(), store, p.TenantID, p.UserID, id)
	return w, ok && err == nil
}

func read(ctx context.Context, store live.Store, tenant, user uint64, id string) (Workspace, bool, error) {
	var w Workspace
	if !live.ValidToken(id) {
		return w, false, nil
	}
	v, ok, err := store.Get(ctx, tenant, Projector, TypeOf(user)+"."+id)
	if err != nil || !ok {
		return w, false, err
	}
	if err := json.Unmarshal(v.Value, &w); err != nil || w.ID == "" {
		return Workspace{}, false, err
	}
	return w, true, nil
}

// KnowledgeReader is how a chat round reads the workspace it was sent from
// (forge 16c, conversationimpl.WithWorkspaces): from the caller's own
// workspaces only, read when the round starts, deps late-bound since the
// conversation service is made before the projections.
func KnowledgeReader(deps func() Deps) conversation.WorkspaceReader {
	return func(args features.ServiceArgs, id string) (conversation.WorkspaceKnowledge, bool) {
		w, ok := Get(args, deps().Store, id)
		if !ok {
			return conversation.WorkspaceKnowledge{}, false
		}
		c := ParseContext(w.Context)
		return conversation.WorkspaceKnowledge{ID: w.ID, Name: w.Name, ExceptVolumeIDs: c.IDs(KindVolume), CheckedEntries: c.Differing(KindChronicle)}, true
	}
}

// IDLister is how the chat lists the caller's workspaces (forge 16d,
// conversationimpl.WithWorkspaceList): the ids of their own, read from the
// projection on every call, so a deleted workspace's conversations are
// Default's in every process at once. Agents, apps and services have none.
func IDLister(deps func() Deps) conversation.WorkspaceList {
	return func(args features.ServiceArgs) ([]string, error) {
		p := args.Principal
		if p.Kind != features.PrincipalUser || p.UserID == 0 {
			return nil, nil
		}
		all, err := All(args.Context(), deps().Store, p.TenantID, p.UserID)
		if err != nil {
			return nil, err
		}
		ids := make([]string, len(all))
		for i, w := range all {
			ids[i] = w.ID
		}
		return ids, nil
	}
}
