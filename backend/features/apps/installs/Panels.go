package installs

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/ui"
)

// PanelsQuery lists the installed apps' panels for a host (forge 40f).
const PanelsQuery = "app.panels"

// PanelRef is one panel a host shows: the page the browser opens for it.
type PanelRef struct {
	App   string `json:"app"`
	ID    string `json:"id"`
	Page  string `json:"page"` // <appId>/panel:<id>
	Title string `json:"title,omitempty"`
}

// panelsFor are the panels of the installed apps in installed for host that
// the principal of args may reach, by app then id.
func panelsFor(installed map[string]apps.Install, host string, may func(in apps.Install, p apps.Panel) bool) []PanelRef {
	out := []PanelRef{}
	for app, in := range installed {
		if !in.Installed() {
			continue
		}
		for _, p := range in.Version.Manifest.Panels {
			if p.Host == host && may(in, p) {
				out = append(out, PanelRef{App: app, ID: p.ID, Page: app + "/" + apps.PanelPage + p.ID, Title: p.Title})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b PanelRef) int {
		if c := strings.Compare(a.App, b.App); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

func contributePanels(reg *extensions.Registry, deps func() Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: PanelsQuery, Source: "apps"}, Title: "Panels for a host",
		Description: "The panels installed apps place in a host (forge 40f), such as mail:thread: [{app, id, page, title}], page being the UI page <appId>/panel:<id> to open with the host's params. Only the apps the reader may use (read one of their own entity types' records) are listed; replaced whole when an app is installed, upgraded or uninstalled.",
		Params:      json.RawMessage(`{"type":"object","properties":{"host":{"type":"string","description":"The host slot, <app>:<place>, such as mail:thread"}},"required":["host"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"host":"mail:thread"}`)},
		Action:      "ui.read",
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var a struct{ Host string }
			_ = json.Unmarshal(f.Params(), &a)
			d := deps()
			args := f.Args()
			entries, err := f.Store().Watch(f.Context(), args.Principal.TenantID, Projector, TargetType+".*")
			if err != nil {
				return err
			}
			installed := map[string]apps.Install{}
			sent, started := false, false
			send := func() {
				value := panelsFor(installed, a.Host, func(in apps.Install, p apps.Panel) bool { return mayPanel(args, d, in, p) })
				if !sent {
					sent = true
					f.Snapshot(value, live.Position{})
					return
				}
				raw, _ := json.Marshal(value)
				f.Change(live.Delta{Op: "replace", Value: raw}, live.Position{})
			}
			for {
				select {
				case <-f.Context().Done():
					return nil
				case e, ok := <-entries:
					if !ok {
						return nil
					}
					if e == nil {
						started = true
						send()
						continue
					}
					var in apps.Install
					if !e.Deleted && json.Unmarshal(e.Value.Value, &in) == nil {
						installed[e.Key[len(TargetType)+1:]] = in
					} else {
						delete(installed, e.Key[len(TargetType)+1:])
					}
					if started {
						send()
					}
				}
			}
		},
	})
}

// mayPanel is whether args' principal may see one of an install's panels:
// any one of its reach, else the app's own (reaches).
func mayPanel(args features.ServiceArgs, d Deps, in apps.Install, p apps.Panel) bool {
	reach := apps.PanelReach(in.Version, p)
	if len(reach) == 0 {
		return reaches(args, d, in.App) == nil
	}
	for _, r := range reach {
		res := authz.Tenant(args.Principal) + "/" + r.Resource
		if authz.Check(args.Context(), args.Principal, r.Action, res).Err(r.Action, res) == nil {
			return true
		}
	}
	return false
}

// panelReach is a panel's reach as the page's.
func panelReach(v apps.Version, p apps.Panel, installed map[string]apps.Install) []ui.Reach {
	var out []ui.Reach
	for _, r := range apps.PanelReach(v, p) {
		out = append(out, ui.Reach{Action: r.Action, Resource: r.Resource})
	}
	if len(out) == 0 {
		return reachOf(v, installed)
	}
	return out
}
