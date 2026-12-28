package updates

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	livetools "github.com/SgtFlame/foundation/backend/features/live/tools"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/SgtFlame/foundation/backend/features/ui"
	"github.com/SgtFlame/foundation/backend/features/ui/prefabs"
)

// AdoptArgs ask for an app's own copy of a prefab of the tenant's library.
type AdoptArgs struct {
	App    string `json:"app"`
	Prefab string `json:"prefab"`
	Branch string `json:"branch"` // of the app; main when empty
}

// Adopted is what it made.
type Adopted struct {
	Prefab  string   `json:"prefab"`  // the copy's id
	Uses    []string `json:"uses"`    // what uses it now: the app's prefabs, and the app itself, by id
	Request string   `json:"request"` // what undoes it
}

// Adopt gives an app its own copy of a shared prefab and has everything of
// the app that used the shared one use the copy (forge 97a-1): the prefabs
// of the tenant's library are every app's, so an app changes a copy. It is
// one request of definition commands, undone as one, on a branch or main.
// The copy names the version it was made of, from which an update merges
// what a later one brings.
func Adopt(args features.ServiceArgs, d Deps, a AdoptArgs, request, actor string) (Adopted, *features.ServiceResponse) {
	refuse := func(status uint16, code, format string, v ...any) (Adopted, *features.ServiceResponse) {
		return Adopted{}, args.Fail(status, log.Code(code).Errorf(format, v...))
	}
	branch := live.Branch{App: a.App, Name: a.Branch}
	if !live.ValidToken(a.App) || !live.ValidToken(a.Prefab) || !branch.IsMain() && !live.ValidBranchName(a.Branch) {
		return refuse(http.StatusBadRequest, "invalid_args", "name the app and the prefab")
	}
	tenant := args.Principal.TenantID
	var store live.Store = d.Projections
	if branch.IsMain() {
		branch.Name = ""
	} else {
		store = live.OnBranch(d.Projections, d.Projections.Registry(), branch)
	}
	app, ok := manifests.GetDraft(args.Context(), store, tenant, a.App)
	if !ok {
		return refuse(http.StatusNotFound, "app_not_found", "there is no application %q", a.App)
	}
	var of ui.Prefab
	v, ok, err := d.Projections.Get(args.Context(), tenant, prefabs.PublishedProjector, prefabs.TargetType+"."+a.Prefab)
	if err != nil {
		return Adopted{}, args.Fail(http.StatusInternalServerError, err)
	}
	if !ok || json.Unmarshal(v.Value, &of) != nil {
		return refuse(http.StatusNotFound, "prefab_not_found", "there is no published prefab %q", a.Prefab)
	}
	of.ID = a.Prefab
	if of.Owner != "" {
		return refuse(http.StatusConflict, "not_shared", "%s is %s's: only a prefab of the tenant's library is copied into an app", a.Prefab, of.Owner)
	}

	out := Adopted{Prefab: a.App + "_" + a.Prefab, Uses: []string{}}
	owner := apps.Owner(a.App)
	var ops []live.Op
	op := func(command, target string, args any) {
		raw, _ := json.Marshal(args)
		ops = append(ops, live.Op{Command: command, Target: target, Args: raw})
	}
	all, err := draftsOf(args.Context(), store, tenant)
	if err != nil {
		return Adopted{}, args.Fail(http.StatusInternalServerError, err)
	}
	if there, ok := all[out.Prefab]; ok {
		if there.Prefab.Owner != owner || there.Prefab.From == nil || there.Prefab.From.Prefab != a.Prefab {
			return refuse(http.StatusConflict, "name_taken", "there is a prefab %q already, which is no copy of %s", out.Prefab, a.Prefab)
		}
		if there.Deleted {
			op("prefab.restore", out.Prefab, map[string]any{})
		}
	} else {
		state, err := branches.AsCopy(of, out.Prefab, owner)
		if err != nil {
			return Adopted{}, args.Fail(http.StatusInternalServerError, err)
		}
		var copied prefabs.Draft
		if err := json.Unmarshal(state, &copied); err != nil {
			return Adopted{}, args.Fail(http.StatusInternalServerError, err)
		}
		op("prefab.import", out.Prefab, map[string]any{"prefab": copied.Prefab})
	}
	instance := "prefab." + out.Prefab
	for _, id := range slices.Sorted(maps.Keys(all)) {
		p := all[id]
		if p.Prefab.Owner != owner || p.Deleted || id == out.Prefab {
			continue
		}
		uses := false
		ui.WalkTemplate(p.Prefab.Template, func(path []string, n *ui.Node) {
			if named, _, _ := strings.Cut(n.Type, "@"); named == "prefab."+a.Prefab {
				uses = true
				op("prefab.updateNode", id, map[string]any{"path": strings.Join(path, "/"), "type": instance})
			}
		})
		if uses {
			out.Uses = append(out.Uses, id)
		}
	}
	before := len(ops)
	m := app.Manifest
	if m.Frame == "prefab."+a.Prefab || m.Frame == "" && a.Prefab == apps.DefaultFrame {
		op("app.setInfo", a.App, map[string]any{"frame": instance})
	}
	for _, p := range m.Pages {
		if p.Prefab == a.Prefab {
			op("app.updatePage", a.App, map[string]any{"route": p.Route, "prefab": out.Prefab})
		}
	}
	for _, p := range m.Panels {
		if p.Prefab == a.Prefab {
			op("app.updatePanel", a.App, map[string]any{"id": p.ID, "prefab": out.Prefab})
		}
	}
	if m.Phone != nil {
		phone, changed := *m.Phone, false
		phone.Pages = slices.Clone(phone.Pages)
		if phone.Frame == "prefab."+a.Prefab {
			phone.Frame, changed = instance, true
		}
		for i := range phone.Pages {
			if phone.Pages[i].Prefab == a.Prefab {
				phone.Pages[i].Prefab, changed = out.Prefab, true
			}
		}
		if changed {
			op("app.setPhone", a.App, map[string]any{"phone": phone})
		}
	}
	if len(ops) > before {
		out.Uses = append(out.Uses, a.App)
	}
	if len(ops) == 0 {
		return out, nil
	}
	if request == "" {
		request = fmt.Sprintf("adopt-%d", features.NewTSID())
	}
	t := d.Bus.Transact(bus.Request{ServiceArgs: args, ID: fmt.Sprintf("adopt-%d", features.NewTSID()), RequestID: request, App: a.App, Actor: actor, Branch: branch.Name}, ops, false)
	if t.Common.Code >= 300 {
		resp := t.Common
		if len(t.Problems) > 0 {
			resp.Message = strings.TrimSpace(t.Problems[0].Message + ". " + t.Problems[0].Fix)
		}
		return Adopted{}, &resp
	}
	out.Request = t.RequestID
	return out, nil
}

// draftsOf are a tenant's prefab drafts as a store has them, by id.
func draftsOf(ctx context.Context, store live.Store, tenant uint64) (map[string]prefabs.Draft, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	entries, err := store.Watch(ctx, tenant, prefabs.DraftProjector, prefabs.TargetType+".*")
	if err != nil {
		return nil, err
	}
	out := map[string]prefabs.Draft{}
	for e := range entries {
		if e == nil {
			break
		}
		id := strings.TrimPrefix(e.Key, prefabs.TargetType+".")
		var d prefabs.Draft
		if e.Deleted || live.IsBranchID(id) || live.IsRemoved(e.Value.Value) || json.Unmarshal(e.Value.Value, &d) != nil {
			continue
		}
		out[id] = d
	}
	return out, nil
}

// Contribute registers app.adopt as a live call, which the Prefab Editor
// makes, and as a tool.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	const title = "Copy a shared prefab into an app"
	const description = "Gives an app its own copy of a prefab of the tenant's library, and makes the app's prefabs and pages that used the shared one use the copy, on one of the app's branches or its main. Use it to change how a shared part (a page header, an app frame, a record table) looks or works in one app: the shared one is every app's, so a branch of an app refuses to change it. Gives the copy's id, which prefab.* commands then change; ops.undo takes it all back by the request given."
	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: "app.adopt", Source: "apps"}, Title: title, Description: description + " Ends with one result event.",
		Run: func(c live.CallRun) *features.ServiceResponse {
			var a AdoptArgs
			if err := json.Unmarshal(c.Args, &a); err != nil {
				return c.Fail(http.StatusBadRequest, log.Code("invalid_args").New(err.Error()))
			}
			res, fail := Adopt(c.ServiceArgs, deps(), a, "", "")
			if fail != nil {
				return fail
			}
			c.Emit("result", res)
			return nil
		},
	})
	tools.Tools.Register(reg, tools.Tool{
		Descriptor: extensions.Descriptor{ID: "app.adopt", Source: "apps"}, Title: title, Effect: tools.EffectWrite,
		Asks:        func(json.RawMessage) bool { return false }, // drafts, undone by request, as forge.apply's
		Description: description,
		Input:       json.RawMessage(`{"type":"object","properties":{"app":{"type":"string","description":"The app the copy is for (app.list)"},"prefab":{"type":"string","description":"The shared prefab's id, such as pageHeader (prefab.list)"},"branch":{"type":"string","description":"The app's branch it is made on (app.branches); main when left out"}},"required":["app","prefab"]}`),
		Run: func(call tools.Call) (tools.Result, error) {
			a, err := tools.Decode[AdoptArgs](call)
			if err != nil {
				return tools.Result{}, err
			}
			res, fail := Adopt(call.ServiceArgs, deps(), a, livetools.RequestOf(call), livetools.ActorOf(call))
			if fail != nil {
				return tools.Result{}, fmt.Errorf("%s", fail.Message)
			}
			return tools.Result{Content: map[string]any{"prefab": res.Prefab, "uses": res.Uses, "request": res.Request},
				Summary: fmt.Sprintf("%s has its own copy of %s: %s", a.App, a.Prefab, res.Prefab)}, nil
		},
	})
}
