package chronicle

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync/atomic"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/fiction"
	"gorm.io/gorm"
)

// Switches are what a workspace says of the memory its AI may use (forge
// 16e): entries switched on or off by id, and projects (story bibles) by
// scope, "project:<page>". Only what was said is here; the rest follows the
// hierarchy: an entry's own switch, else that of its nearest parent with
// one, else its project's, else on. Links between entries carry nothing.
type Switches struct {
	Entries  map[uint64]bool
	Projects map[string]bool
}

// AllOn tells whether the switches put nothing off.
func (s Switches) AllOn() bool {
	for _, on := range s.Entries {
		if !on {
			return false
		}
	}
	for _, on := range s.Projects {
		if !on {
			return false
		}
	}
	return true
}

// Rule is what the switches say of whole works (forge 16e-6): one switched
// on is given beside the rest, fiction or not, and one switched off never,
// though it is named. Of the rest nothing is said, so that fiction is given
// only where it is named or the work is done in it.
func (s Switches) Rule(r fiction.Rule) fiction.Rule {
	r.Also, r.Never = slices.Clone(r.Also), slices.Clone(r.Never)
	for scope, on := range s.Projects {
		if on {
			r.Also = append(r.Also, scope)
		} else {
			r.Never = append(r.Never, scope)
		}
	}
	return r
}

// anyOn tells whether an entry is switched on by itself.
func (s Switches) anyOn() bool {
	for _, on := range s.Entries {
		if on {
			return true
		}
	}
	return false
}

// Said is how what a workspace says is read: Of gives the switches of the
// one args' work was asked for in, and Off the entries some switches put off.
type Said struct {
	Of  func(args features.ServiceArgs) (Switches, error)
	Off func(args features.ServiceArgs, s Switches) (map[uint64]bool, error)
}

var said atomic.Pointer[Said]

// SetSaid sets how what a workspace says is read; with nil none says a thing.
func SetSaid(s *Said) { said.Store(s) }

// SaidIn are the switches of the workspace args' work was asked for in; none
// when it was asked for in no workspace. An error says that they cannot be
// told now: then give a model no work.
func SaidIn(args features.ServiceArgs) (Switches, error) {
	args = InWorkspace(args)
	s := said.Load()
	if s == nil || args.Meta.Workspace.ID == "" {
		return Switches{}, nil
	}
	return s.Of(args)
}

// SwitchedOnIn are the works among left, which are left out whole, that hold
// entries switched on by themselves in the workspace args' work was asked for
// in, with what stays off in them: the nearest switch wins, so somebody of a
// novel nobody chose may be used alone. None in most workspaces.
func SwitchedOnIn(args features.ServiceArgs, left []string) (off map[uint64]bool, some bool, err error) {
	args = InWorkspace(args)
	now, err := SaidIn(args)
	if err != nil || len(left) == 0 || !now.anyOn() {
		return nil, false, err
	}
	all := Switches{Entries: now.Entries, Projects: maps.Clone(now.Projects)}
	if all.Projects == nil {
		all.Projects = map[string]bool{}
	}
	for _, scope := range left {
		all.Projects[scope] = false
	}
	off, err = said.Load().Off(args, all)
	return off, err == nil, err
}

// Unchosen tells of an entry whether it is a novel's that args' work neither
// named nor is done in (r), and that its workspace did not choose (forge
// 16e-6): whatever gives a model entries that no search found, for what they
// are tied to or for their names alone, leaves those out. When it cannot be
// told, every story bible's is one.
func Unchosen(args features.ServiceArgs, r fiction.Rule) func(Entry) bool {
	now, err := SaidIn(args)
	works, failed := fiction.Works(args.Context(), args.Principal.TenantID)
	r = now.Rule(r)
	return func(e Entry) bool {
		switch {
		case !IsProject(e.Scope):
			return false
		case err != nil || failed != nil:
			return true
		case now.Entries[e.ID]:
			return false
		}
		w, ok := fiction.OfScope(works, e.Scope)
		return ok && r.LeavesOut(w, nil)
	}
}

// ErrBookOff is what is said of the text of a work that is off in the
// workspace: enough for a reply to tell the person why, and not its name.
var ErrBookOff = errors.New("this book is switched off in this workspace, so no AI is given any of it here; the person can switch it on in the Context view")

// PageOff refuses the page of a work switched off in the workspace args' work
// was asked for in: whatever gives a model the text of a page asks it, beside
// whether the page is closed to AI.
func PageOff(args features.ServiceArgs, page string) error {
	return workOff(args, func(ctx context.Context) (fiction.Work, bool) {
		return fiction.OfPage(ctx, args.Principal.TenantID, page)
	})
}

// FileOff is PageOff for a file of a Volume, by its path from the knowledge
// base root.
func FileOff(args features.ServiceArgs, volume uint64, path string) error {
	return workOff(args, func(ctx context.Context) (fiction.Work, bool) {
		return fiction.OfFile(ctx, args.Principal.TenantID, volume, path)
	})
}

func workOff(args features.ServiceArgs, of func(context.Context) (fiction.Work, bool)) error {
	now, err := SaidIn(args)
	if err != nil {
		return errors.New("which books are switched off in this workspace cannot be told now; try again in a moment")
	}
	never := now.Rule(fiction.Rule{}).Never
	if len(never) == 0 {
		return nil
	}
	if _, err := fiction.Works(args.Context(), args.Principal.TenantID); err != nil {
		return errors.New("which book this is of cannot be told now; try again in a moment")
	}
	if w, ok := of(args.Context()); ok && slices.Contains(never, w.Scope()) {
		return ErrBookOff
	}
	return nil
}

// Switched tells which entries of a tenant's memory, the global ones
// included, are off in the workspace args' work was asked for in
// (features.Meta.Workspace).
type Switched func(args features.ServiceArgs) (map[uint64]bool, error)

var switched atomic.Pointer[Switched]

// SetSwitched sets what tells which entries are off; with nil none is.
func SetSwitched(fn Switched) {
	if fn == nil {
		switched.Store(nil)
		return
	}
	switched.Store(&fn)
}

// SwitchedOff are the entries no model is given in the workspace args' work
// was asked for in, by id; none when it was asked for in no workspace. An
// error says that it cannot be told now: then give a model no entry.
func SwitchedOff(args features.ServiceArgs) (map[uint64]bool, error) {
	args = InWorkspace(args)
	fn := switched.Load()
	if fn == nil || args.Meta.Workspace.ID == "" {
		return nil, nil
	}
	return (*fn)(args)
}

// InWorkspace is args, with the caller's Default workspace for a program
// they connected (forge 77g): its model's work is asked for in no window,
// and what they switched off there is kept from it too.
func InWorkspace(args features.ServiceArgs) features.ServiceArgs {
	if args.Meta.Workspace.ID == "" && args.Principal.Kind == features.PrincipalUser && args.Principal.UserID != 0 && dataclass.IsForModel(args.Context()) {
		args.Meta.Workspace = features.WorkspaceRef{UserID: args.Principal.UserID, ID: features.DefaultWorkspace}
	}
	return args
}

// ErrSwitchedOff is what is said of an entry that is off in the workspace:
// enough for a reply to tell the person why, and not its name.
var ErrSwitchedOff = errors.New("this Chronicle is switched off in this workspace, so it cannot be used here; the person can switch it on in the Context view")

// WatchSwitches tells, until the context ends, when what is said in the
// workspace args' work was asked for in changes.
type WatchSwitches func(args features.ServiceArgs, changed func()) error

var watched atomic.Pointer[WatchSwitches]

// SetWatchSwitches sets what follows a workspace's switches.
func SetWatchSwitches(fn WatchSwitches) { watched.Store(&fn) }

// OnSwitched calls changed whenever the switches of the workspace args' work
// was asked for in change, for a page that shows what a model would be
// given there.
func OnSwitched(args features.ServiceArgs, changed func()) error {
	fn := watched.Load()
	if fn == nil || *fn == nil || args.Meta.Workspace.ID == "" {
		return nil
	}
	return (*fn)(args, changed)
}

// ActiveOnly are entries without those switched off in the workspace args'
// work was asked for in: what goes before a model there. It is asked beside
// OpenToAI, after who may read the entries is settled: it only ever takes
// entries away.
func ActiveOnly(args features.ServiceArgs, entries []Entry) ([]Entry, error) {
	off, err := SwitchedOff(args)
	if err != nil {
		return nil, err
	}
	if len(off) == 0 {
		return entries, nil
	}
	return slices.DeleteFunc(slices.Clone(entries), func(e Entry) bool { return off[e.ID] }), nil
}

// maxIn is how many ids one query names, under what SQLite and PostgreSQL
// take.
const maxIn = 1000

// OffIn are the entries the switches put off in a tenant's memory and the
// global tenant's, by id, sorted: whoever they belong to, since it tells
// nothing of them but that.
func OffIn(ctx context.Context, gdb *gorm.DB, tenant uint64, s Switches) ([]uint64, error) {
	if s.AllOn() {
		return nil, nil
	}
	type row struct {
		ID       uint64
		ParentID uint64
		Scope    string
	}
	loaded := map[uint64]row{}
	var next []uint64 // whose children are still to be read
	load := func(where string, of any) error {
		var rows []row
		if err := gdb.WithContext(ctx).Model(&Entry{}).Select("id", "parent_id", "scope").
			Where("tenant_id IN ?", []uint64{tenant, features.GlobalTenantID}).Where(where, of).Find(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			if _, has := loaded[r.ID]; !has {
				loaded[r.ID] = r
				next = append(next, r.ID)
			}
		}
		return nil
	}
	chunks := func(where string, ids []uint64) error {
		for part := range slices.Chunk(ids, maxIn) {
			if err := load(where, part); err != nil {
				return err
			}
		}
		return nil
	}

	// What a switch names, and everything under it
	var named []uint64
	for id := range s.Entries {
		named = append(named, id)
	}
	if err := chunks("id IN ?", named); err != nil {
		return nil, err
	}
	var scopes []string
	for scope, on := range s.Projects {
		if !on {
			scopes = append(scopes, scope)
		}
	}
	if len(scopes) > 0 {
		if err := load("scope IN ?", scopes); err != nil {
			return nil, err
		}
	}
	for len(next) > 0 {
		under := next
		next = nil
		if err := chunks("parent_id IN ?", under); err != nil {
			return nil, err
		}
	}

	var out []uint64
	for id, e := range loaded {
		on, said := true, false
		seen := map[uint64]bool{}
		for at := id; at != 0 && !seen[at]; at = loaded[at].ParentID {
			seen[at] = true
			if on, said = s.Entries[at]; said {
				break
			}
		}
		if !said {
			if on, said = s.Projects[e.Scope]; !said {
				on = true
			}
		}
		if !on {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out, nil
}
