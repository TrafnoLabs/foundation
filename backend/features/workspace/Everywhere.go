package workspace

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// EverywhereQuery is the live query over every tenant a person belongs to.
const EverywhereQuery = "workspace.everywhere"

// Everywhere is what workspace.everywhere gives.
type Everywhere struct {
	Tenants []TenantWorkspaces `json:"tenants"`
}

// TenantWorkspaces is one tenant with the caller's own workspaces there, in
// the menu's order: only what a menu shows, never a layout or a context.
type TenantWorkspaces struct {
	ID         string        `json:"id"`
	Name       string        `json:"name"`
	Personal   bool          `json:"personal,omitempty"` // a person's own (forge 79a-1)
	Workspaces []NamedChoice `json:"workspaces"`
}

// NamedChoice is a workspace as a menu names it.
type NamedChoice struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	IsDefault bool   `json:"isDefault,omitempty"`
}

func contributeEverywhere(reg *extensions.Registry, deps func() Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor:  extensions.Descriptor{ID: EverywhereQuery, Source: source},
		Title:       "Your workspaces in every tenant",
		Description: "The tenants you belong to, by name, each with your own workspaces there (forge 89j): {tenants: [{id, name, personal, workspaces: [{id, name, isDefault}]}]}. Reading it makes nothing: a tenant you have not opened yet shows the Default it will have. The menu that switches tenant and workspace reads it while it is open.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Action:      "workspace.read",
		Resource:    func(p features.Principal, _ json.RawMessage) string { return Resource(p) },
		Model:       live.ModelNever,
		Run:         func(f live.Feed) error { return runEverywhere(f, deps()) },
	})
}

// choices are workspaces as the menu lists them, with the Default a tenant
// not opened yet will have.
func choices(byID map[string]Workspace) []NamedChoice {
	all := make([]Workspace, 0, len(byID)+1)
	for _, w := range byID {
		all = append(all, w)
	}
	if _, ok := byID[DefaultID]; !ok {
		all = append(all, Workspace{ID: DefaultID, Name: DefaultName, IsDefault: true})
	}
	out := make([]NamedChoice, 0, len(all))
	for _, w := range sorted(all) {
		out = append(out, NamedChoice{ID: w.ID, Name: w.Name, IsDefault: w.IsDefault})
	}
	return out
}

// runEverywhere follows the caller's workspaces in each of their tenants.
// The tenants are the caller's memberships, read when it opens; in each,
// only the pattern ws_<userId>.* is watched, as workspace.list does.
func runEverywhere(f live.Feed, d Deps) error {
	p := f.Args().Principal
	if p.Kind != features.PrincipalUser || p.UserID == 0 {
		return fmt.Errorf("only people have workspaces")
	}
	var tenants []identity.Tenant
	if d.Tenants != nil {
		var err error
		if tenants, err = d.Tenants(f.Context(), p.UserID); err != nil {
			return err
		}
	}
	prefix := TypeOf(p.UserID) + "."
	var mu sync.Mutex
	kept := make([]map[string]Workspace, len(tenants))
	read := make([]bool, len(tenants))
	unread, last := len(tenants), ""
	// send is called with mu held
	send := func() {
		if unread > 0 {
			return
		}
		r := Everywhere{Tenants: make([]TenantWorkspaces, len(tenants))}
		for i, t := range tenants {
			r.Tenants[i] = TenantWorkspaces{ID: strconv.FormatUint(t.ID, 10), Name: t.Name, Personal: t.Personal(), Workspaces: choices(kept[i])}
		}
		raw, _ := json.Marshal(r)
		switch said := string(raw); {
		case said == last: // a layout was saved: nothing a menu shows
			return
		case last == "":
			f.Snapshot(json.RawMessage(raw), live.Position{})
			last = said
		default:
			f.Change(live.Delta{Op: "replace", Value: raw}, live.Position{})
			last = said
		}
	}
	done := func(i int) { // tenant i has been read, or cannot be
		if !read[i] {
			read[i] = true
			unread--
		}
		send()
	}
	mu.Lock()
	send() // with no tenant there is nothing to wait for
	mu.Unlock()
	var wg sync.WaitGroup
	for i, t := range tenants {
		kept[i] = map[string]Workspace{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			follow(f.Context(), d.Store, t.ID, prefix, func(id string, w *Workspace) {
				mu.Lock()
				defer mu.Unlock()
				if w == nil {
					delete(kept[i], id)
				} else {
					kept[i][id] = *w
				}
				if read[i] {
					send()
				}
			}, func() {
				mu.Lock()
				defer mu.Unlock()
				done(i)
			})
		}()
	}
	wg.Wait()
	<-f.Context().Done()
	return nil
}

// follow calls change for each workspace under prefix in tenant and each
// change to one (nil when it is gone), and ready once all have been read. A
// tenant that cannot be read is ready with none, so it hides no other.
func follow(ctx context.Context, store live.Store, tenant uint64, prefix string, change func(id string, w *Workspace), ready func()) {
	entries, err := store.Watch(ctx, tenant, Projector, prefix+"*")
	if err != nil {
		log.Warn(ctx, "cannot read a tenant's workspaces: %v", err)
		ready()
		return
	}
	for e := range entries {
		if e == nil {
			ready()
			continue
		}
		var w Workspace
		if e.Deleted || json.Unmarshal(e.Value.Value, &w) != nil {
			change(strings.TrimPrefix(e.Key, prefix), nil)
			continue
		}
		change(w.ID, &w)
	}
}
