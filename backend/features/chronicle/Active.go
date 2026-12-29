package chronicle

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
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
