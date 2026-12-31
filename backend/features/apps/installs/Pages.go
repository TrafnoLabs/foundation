package installs

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/ui"
	"github.com/SgtFlame/foundation/backend/features/ui/prefabs"
)

// Running apps in the workbench (forge 05d, documentation/Apps.md › Built
// in slice 34): an installed app is a ui.appSource. Its main tab,
// app:<appId>:main, is its frame around the page at the current route,
// with the app's own back and forward (forge iteration question 2); each
// editor kind, app:<appId>:<kind>, is its page alone, titled by the
// manifest's templates over the page's data. Pages render the prefab
// versions the installed version pins and run its copies of their graphs,
// and an app's own commands and queries keep their names inside it.

// Handlers of the main page, which the frame's and pages' events reach.
const (
	handlerNavigate = "app.navigate" // {route}
	handlerBack     = "app.back"
	handlerForward  = "app.forward"
)

// maxHistory bounds a tab's back and forward lists.
const maxHistory = 50

// The main page's view state.
const (
	stateRoute   = "route"
	stateBack    = "back"
	stateForward = "forward"
)

// frameProps are the props the runtime gives a frame, each only when the
// frame declares it: the page's title, the app's name, the nav items as
// mui.list items ({id: route, primary, icon}), the selected item's route,
// the route shown whether the navigation has it or not (forge 7s-5),
// the presence object of the page's subject, whether back and forward go
// anywhere, and the link to the app's documentation (forge 170j-8), which a
// frame that does not declare it has as the last of its nav items.
var frameProps = []string{"title", "appName", "nav", "selected", "route", "subject", "canBack", "canForward", "formFactor", "documentation"}

// frames are the app's frames: on a desktop or tablet, and on a phone
// (forge 87a-1), each with the props it declares; an empty id is none.
type frames struct {
	desk, phone           string
	deskProps, phoneProps map[string]bool
}

// framesOf resolves a manifest's frames, the phone's when its phone
// section names one (else the desktop frame is drawn on phones too).
func framesOf(args features.ServiceArgs, d Deps, m apps.Manifest, pins map[string]int, draft bool) frames {
	f := frames{}
	f.desk, f.deskProps = frameOf(args, d, m.Frame, pins, draft)
	f.phone, f.phoneProps = f.desk, f.deskProps
	if m.Phone != nil && m.Phone.Frame != "" {
		f.phone, f.phoneProps = frameOf(args, d, m.Phone.Frame, pins, draft)
	}
	return f
}

// documentation is the link that opens the app's documentation in the
// workbench (forge 170j-8), empty when the caller has none to read.
func documentation(args features.ServiceArgs, d Deps, app string) string {
	if d.Documentation == nil {
		return ""
	}
	file, ok := d.Documentation(args, app)
	if !ok {
		return ""
	}
	return "workbench:volumeFile/" + url.PathEscape(file)
}

func contributePages(reg *extensions.Registry, deps func() Deps) {
	ui.AppSources.Register(reg, ui.AppSource{
		Descriptor: extensions.Descriptor{ID: "apps", Source: "apps"},
		Apps: func(args features.ServiceArgs) ([]ui.App, []ui.EditorKind) {
			return appsOf(cacheOf(deps().Projections).installed(args.Principal.TenantID))
		},
		Page: func(args features.ServiceArgs, id string) (ui.Page, bool, error) {
			return pageOf(args, deps(), id)
		},
		Changed: func(ctx context.Context, tenant uint64) <-chan struct{} {
			out := make(chan struct{}, 1)
			entries, err := deps().Projections.Watch(ctx, tenant, Projector, TargetType+".*")
			if err != nil {
				close(out)
				return out
			}
			go func() {
				defer close(out)
				started := false
				for e := range entries {
					if e == nil {
						started = true
						continue
					}
					if started {
						select {
						case out <- struct{}{}:
						default:
						}
					}
				}
			}()
			return out
		},
	})
}

// appsOf are the installed apps and their editor kinds, by app id.
func appsOf(installed map[string]apps.Install) ([]ui.App, []ui.EditorKind) {
	var out []ui.App
	var kinds []ui.EditorKind
	for _, id := range slices.Sorted(maps.Keys(installed)) {
		m := installed[id].Version.Manifest
		out = append(out, ui.App{Descriptor: extensions.Descriptor{ID: id, Source: "apps"}, Title: m.Name, Description: m.Description, Icon: m.Icon,
			Reach: reachOf(installed[id].Version, installed), Version: installed[id].Version.Version, InstalledAt: installed[id].InstalledAt, UpdatedAt: installed[id].UpdatedAt})
		if m.HomeRoute() != "" {
			kinds = append(kinds, ui.EditorKind{Descriptor: extensions.Descriptor{ID: ui.KindID(id, "main"), Source: "apps"}, App: id, Kind: "main",
				Title: m.Name, Icon: m.Icon, Page: id + "/main"})
		}
		for _, k := range m.EditorKinds {
			title := k.Kind
			if p, _, ok := m.FindPage(k.Page); ok && p.Title != "" {
				title = p.Title
			}
			kinds = append(kinds, ui.EditorKind{Descriptor: extensions.Descriptor{ID: ui.KindID(id, k.Kind), Source: "apps"}, App: id, Kind: k.Kind,
				Title: title, Icon: firstOf(k.Icon, m.Icon), Page: id + "/" + k.Kind})
		}
	}
	return out, kinds
}

// reachOf is who may use an app: whoever may read one of its own entity
// types' records (its roles, the tenant's Owner and Administrators: the
// fence of forge 05c). An app that owns none, such as Messaging over the
// Nexus app, is for whoever may read records of the app it is built on,
// the first it requires that has some (forge 88c); where there is no such
// app, for whoever may read the app itself. A manifest that says who
// (reach) is taken at its word: Support is for its team, though every
// member may read the tickets they asked for (forge 60d-3).
func reachOf(v apps.Version, installed map[string]apps.Install) []ui.Reach {
	of := func(v apps.Version) []ui.Reach {
		var out []ui.Reach
		for _, e := range v.Owned {
			out = append(out, ui.Reach{Action: "record.read", Resource: apps.Path(v.App, e)})
		}
		return out
	}
	if v.Manifest.Reach != nil {
		var out []ui.Reach
		for _, r := range apps.ReachOf(v, v.Manifest.Reach) {
			out = append(out, ui.Reach{Action: r.Action, Resource: r.Resource})
		}
		if len(out) > 0 {
			return out
		}
	}
	out := of(v)
	for _, on := range v.Manifest.Requires.Apps {
		if len(out) > 0 {
			break
		}
		out = of(installed[on].Version)
	}
	if len(out) == 0 {
		out = append(out, ui.Reach{Action: "app.read", Resource: "app:" + v.App})
	}
	return out
}

// pageOf resolves "<appId>/main" or "<appId>/<kind>" from the app's
// install; mine is false for an app that was never installed here.
func pageOf(args features.ServiceArgs, d Deps, id string) (ui.Page, bool, error) {
	app, name, ok := strings.Cut(id, "/")
	if !ok {
		return ui.Page{}, false, nil
	}
	if name == draftPage {
		return draftPageOf(args, d, live.Branch{App: app})
	}
	if branch, ok := strings.CutPrefix(name, draftPage+"@"); ok {
		// A branch's draft run, <appId>/draft@<branch> (forge 19b)
		if !live.ValidBranchName(branch) {
			return ui.Page{}, false, nil
		}
		return draftPageOf(args, d, live.Branch{App: app, Name: branch})
	}
	if branch, ok := strings.CutPrefix(name, previewPage+"@"); ok {
		if !live.ValidBranchName(branch) {
			return ui.Page{}, false, nil
		}
		return previewPageOf(args, d, live.Branch{App: app, Name: branch})
	}
	tenant := args.Principal.TenantID
	c := cacheOf(d.Projections)
	in, running := c.installed(tenant)[app]
	if !running {
		if _, known := Get(args.Context(), d.Projections, tenant, app); known {
			return ui.Page{}, true, fmt.Errorf("the app %s is not installed", app)
		}
		return ui.Page{}, false, nil
	}
	v := in.Version
	m := v.Manifest
	page := ui.Page{
		Descriptor: extensions.Descriptor{ID: id, Source: "apps"}, App: app, Title: m.Name, Description: m.Description,
		Reach: reachOf(v, c.installed(tenant)), Pins: v.Prefabs,
		Graph: func(id string) (any, bool) {
			g, ok := v.Graphs[id]
			return g, ok
		},
		AppCommands: map[string]string{}, AppQueries: map[string]string{},
		Stale: func() bool {
			cur, ok := c.installed(tenant)[app]
			return !ok || cur.Version.Version != v.Version
		},
		Upgraded: func() (<-chan struct{}, bool) {
			next := c.next(tenant)
			cur, ok := c.installed(tenant)[app]
			return next, ok && cur.Version.Version != v.Version
		},
	}
	for _, cmd := range m.Commands {
		page.AppCommands[cmd.Type] = apps.Scoped(app, cmd.Type)
	}
	for _, q := range m.Queries {
		page.AppQueries[q.Name] = apps.Scoped(app, q.Name)
	}
	if name == "main" {
		if m.HomeRoute() == "" {
			return ui.Page{}, true, fmt.Errorf("the app %s has no page without params to open on", app)
		}
		return mainPage(page, fixed(m), framesOf(args, d, v.Manifest, v.Prefabs, false), documentation(args, d, app)), true, nil
	}
	if id, ok := strings.CutPrefix(name, apps.PanelPage); ok {
		pn, ok := m.FindPanel(id)
		if !ok {
			return ui.Page{}, true, fmt.Errorf("the app %s has no panel %s since version %d", app, id, v.Version)
		}
		page.Reach = panelReach(v, pn, c.installed(tenant))
		return panelPage(page, pn), true, nil
	}
	i := slices.IndexFunc(m.EditorKinds, func(k apps.EditorKind) bool { return k.Kind == name })
	if i < 0 {
		return ui.Page{}, true, fmt.Errorf("the app %s has no editor kind %s since version %d", app, name, v.Version)
	}
	kp := kindPage(page, v, m.EditorKinds[i])
	// Guests open an editor kind whose page is marked for them (forge 68d-1)
	if j := slices.IndexFunc(m.Pages, func(p apps.Page) bool { return p.Route == m.EditorKinds[i].Page }); j >= 0 {
		kp.Guests = m.Pages[j].Guests
	}
	return kp, true, nil
}

// routeParams are the route's params from a page's params, as text, and
// the extra params an editor kind takes (forge 18f) when given.
func routeParams(route string, raw json.RawMessage, extra ...string) map[string]any {
	var given map[string]any
	_ = json.Unmarshal(raw, &given)
	names, _ := apps.RouteParams(route)
	names = append(names, extra...)
	out := map[string]any{}
	for _, n := range names {
		if v, ok := given[n]; ok && v != nil {
			out[n] = fmt.Sprint(v)
		}
	}
	return out
}

func asStrings(m map[string]any) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		out[k] = fmt.Sprint(v)
	}
	return out
}

// entityOf is the entity type of a page's record: the editor kind's
// subject type when the app uses that entity type, or when the app
// requires other apps whose types it shows (forge 30e: the taskboard app's
// task tab over the Tasks app's taskItem), else the route's :entity param
// (the Records app's pages).
func entityOf(m apps.Manifest, k *apps.EditorKind, params map[string]any) string {
	if k != nil && k.Subject != nil && (slices.Contains(m.Entities, k.Subject.Type) || (len(m.Requires.Apps)+len(m.Requires.OptionalApps) > 0 && k.Subject.Type != "")) {
		return k.Subject.Type
	}
	e, _ := params["entity"].(string)
	return e
}

// subjectOf is what a page at path shows: its record when it has one
// (presence record_<entity>.<id>, as the starter prefabs' presence bars
// have it), else the app's page.
func subjectOf(app, path, entity string, params map[string]any, label string) *ui.Subject {
	if id, _ := params["id"].(string); entity != "" && id != "" {
		return &ui.Subject{Type: "record", ID: entity + "." + id, Label: label, Object: "record_" + entity + "." + id, Route: path}
	}
	return &ui.Subject{Type: "appPage", ID: app + path, Label: label, Object: "app_" + app + "." + pathKey(path), Route: path}
}

// spoken is a subject under the name its app gives the chat in place of its
// record's id (apps.Subject.ID), or while there is none its page's route.
func spoken(sub *ui.Subject, app, route, entity, id string) *ui.Subject {
	if sub.ID = entity + "." + id; entity == "" || id == "" {
		sub.Type, sub.ID = "appPage", app+route
	}
	return sub
}

var unsafe = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// pathKey is a path as a token: /task/123 is task_123, / is home.
func pathKey(path string) string {
	if k := strings.Trim(unsafe.ReplaceAllString(path, "_"), "_"); k != "" {
		return k
	}
	return "home"
}

var placeholder = regexp.MustCompile(`\{([A-Za-z0-9_.]+)\}`)

// fill fills a template's {dotted.path}s from data; empty when it has
// placeholders and none of them has a value yet.
func fill(template string, data map[string]any) string {
	found, filled := false, false
	out := placeholder.ReplaceAllStringFunc(template, func(m string) string {
		found = true
		var v any = data
		for seg := range strings.SplitSeq(m[1:len(m)-1], ".") {
			o, _ := v.(map[string]any)
			v = o[seg]
		}
		if v == nil {
			return ""
		}
		filled = true
		switch v.(type) {
		case map[string]any, []any:
			// A list or an object (a meeting's attendees, forge 28m) as JSON,
			// which a model reads better than Go's %v
			if raw, err := json.Marshal(v); err == nil {
				return string(raw)
			}
		}
		return fmt.Sprint(v)
	})
	if found && !filled {
		return ""
	}
	return strings.TrimSpace(out)
}

// kindPage is an editor kind's tab: its page's prefab alone, with the
// route's params as props. The page holds the record its params name (as
// record, its _title from the entity type's title field) for the title
// and subject templates, which also read params and the prefab's own
// props and queries by name (record is always the page's).
func kindPage(page ui.Page, v apps.Version, k apps.EditorKind) ui.Page {
	m := v.Manifest
	pg, _, _ := m.FindPage(k.Page)
	out := ui.AppPage(func(r *ui.Render) *ui.Node {
		return &ui.Node{Type: ui.PrefabPrefix + pg.Prefab, Key: "root", Props: routeParams(k.Page, r.Params(), k.Params...), Src: pagePlace(r, pg)}
	})
	out.Descriptor, out.App, out.Description = page.Descriptor, page.App, page.Description
	out.Reach, out.Pins, out.Graph, out.AppCommands, out.AppQueries, out.Stale, out.Upgraded = page.Reach, page.Pins, page.Graph, page.AppCommands, page.AppQueries, page.Stale, page.Upgraded
	out.Title = firstOf(pg.Title, k.Kind)
	out.Queries = func(raw json.RawMessage) map[string]ui.QueryRef {
		params := routeParams(k.Page, raw)
		entity, id := entityOf(m, &k, params), params["id"]
		if entity == "" || id == nil {
			return nil
		}
		return map[string]ui.QueryRef{
			"record": {Query: "records.get", Params: map[string]any{"entity": entity, "id": id}},
			// a guest reads no type definitions: their titles come from the record alone
			"__entity": {Query: "entity.describe", Params: map[string]any{"id": entity, "published": true}, Members: true},
		}
	}
	out.Heading = func(r *ui.Render) (string, *ui.Subject) {
		// The kind's extra params reach its templates too (forge 26j-1)
		params := routeParams(k.Page, r.Params(), k.Params...)
		data := map[string]any{"params": params}
		if inst := r.Instance("root"); inst != nil {
			maps.Copy(data, inst)
		}
		// The page's record wins over a query of the prefab's named record
		if rec, ok := r.Query("record").(map[string]any); ok {
			rec = maps.Clone(rec)
			if field, _ := r.Query("__entity", "entity.titleField").(string); field != "" && rec[field] != nil {
				rec["_title"] = rec[field]
			}
			data["record"] = rec
		}
		// Every template also reads the page prefab's own state (forge 7p-6):
		// a title its record alone cannot give, such as the other person's
		// name (forge 099-070)
		if st, ok := r.State("instances.root").(map[string]any); ok {
			data["state"] = st
		}
		title := firstOf(fill(k.Title, data), out.Title)
		label := title
		if k.Subject != nil && k.Subject.Label != "" {
			label = firstOf(fill(k.Subject.Label, data), title)
		}
		sub := subjectOf(page.App, apps.FillRoute(k.Page, asStrings(params)), entityOf(m, &k, params), params, label)
		if k.Subject != nil && k.Subject.ID != "" {
			sub = spoken(sub, page.App, k.Page, k.Subject.Type, fill(k.Subject.ID, data))
		}
		if k.Subject != nil && len(k.Subject.Details) > 0 {
			for name, tmpl := range k.Subject.Details {
				if v := fill(tmpl, data); v != "" {
					if sub.Details == nil {
						sub.Details = map[string]string{}
					}
					sub.Details[name] = v
				}
			}
		}
		return title, sub
	}
	return out
}

// panelPage is an app's panel (forge 40f): its prefab, given the params the
// host passes as the props it declares, in its own app's context.
func panelPage(page ui.Page, pn apps.Panel) ui.Page {
	out := ui.HostedPage(func(r *ui.Render) *ui.Node {
		props := map[string]any{}
		_ = json.Unmarshal(r.Params(), &props)
		return &ui.Node{Type: ui.PrefabPrefix + pn.Prefab, Key: "root", Props: props}
	})
	out.Descriptor, out.App, out.Description = page.Descriptor, page.App, firstOf(pn.Description, page.Description)
	out.Reach, out.Pins, out.Graph, out.AppCommands, out.AppQueries, out.Stale, out.Upgraded = page.Reach, page.Pins, page.Graph, page.AppCommands, page.AppQueries, page.Stale, page.Upgraded
	out.Title = firstOf(pn.Title, page.Title)
	return out
}

// pagePlace is where the page's own nodes and its frame's say they are
// while the app is inspected (forge 97c-1).
func pagePlace(r *ui.Render, pg apps.Page) string {
	if !r.Inspecting() {
		return ""
	}
	return ui.PagePlace + pg.Route
}

// framePlace is where what the frame draws around a page says it is: the
// page, then the prefab the page draws as a whole, so that its title leads
// to what the page is for even where only the prefab was described
func framePlace(r *ui.Render, pg, drawn apps.Page) string {
	if at := pagePlace(r, pg); at != "" {
		return at + " " + drawn.Prefab + ":"
	}
	return ""
}

// manifestOf is the manifest a main page follows: an installed version's,
// which never changes, or a draft run's, read again as it changes. render
// reads it while rendering, so a change renders the page again; handle
// reads it for a handler.
type manifestOf struct {
	render func(r *ui.Render) apps.Manifest
	handle func(h *ui.Handle) apps.Manifest
	suffix string // after the app's name in the tab's title
}

func fixed(m apps.Manifest) manifestOf {
	return manifestOf{render: func(*ui.Render) apps.Manifest { return m }, handle: func(*ui.Handle) apps.Manifest { return m }}
}

// mainPage is the app's own tab: its frame (none when empty, with the
// props it declares) around the page at the current route (the view
// state's route), which navigation changes with the tab's own history.
// On a phone (forge 87a-1) the manifest's phone section picks the home,
// the bottom tabs, each page's prefab or variant and the frame. docs is the
// link to the app's documentation, empty for none.
func mainPage(page ui.Page, src manifestOf, fr frames, docs string) ui.Page {
	// The page at a route; an unknown one (a page an upgrade removed) is home
	at := func(m apps.Manifest, route string, phone bool) (apps.Page, string, map[string]any) {
		pg, params, ok := m.FindPage(route)
		if !ok {
			route = m.HomeRoute()
			if phone {
				route = m.PhoneHome()
			}
			pg, params, _ = m.FindPage(route)
		}
		props := map[string]any{}
		for k, v := range params {
			props[k] = v
		}
		return pg, route, props
	}
	titleAt := func(m apps.Manifest, pg apps.Page, props map[string]any) string {
		if pg.Title != "" {
			return pg.Title
		}
		if k, ok := m.KindFor(pg.Route); ok {
			if t := fill(k.Title, map[string]any{"params": props}); t != "" {
				return t
			}
		}
		return m.Name
	}
	subjectAt := func(m apps.Manifest, pg apps.Page, route string, props map[string]any) *ui.Subject {
		var k *apps.EditorKind
		if kind, ok := m.KindFor(pg.Route); ok {
			k = &kind
		}
		sub := subjectOf(page.App, route, entityOf(m, k, props), props, m.Name+" › "+titleAt(m, pg, props))
		if k != nil && k.Subject != nil && k.Subject.ID != "" {
			// The app's own tab does not hold the record, so it names none
			sub = spoken(sub, page.App, pg.Route, "", "")
		}
		return sub
	}
	out := ui.AppPage(func(r *ui.Render) *ui.Node {
		m := src.render(r)
		formFactor := r.FormFactor()
		phone := formFactor == ui.FormPhone
		route, _ := r.State(stateRoute).(string)
		pg, route, props := at(m, route, phone)
		if pg.Prefab == "" {
			return ui.ErrorNode("root", []ui.Problem{{Message: fmt.Sprintf("%s has no page without params to open on", m.Name), Fix: "add one with app.addPage"}})
		}
		frame, declared, nav, variant := fr.desk, fr.deskProps, m.Nav, ""
		drawn := pg
		if phone {
			frame, declared, nav = fr.phone, fr.phoneProps, m.PhoneNav()
			drawn, variant = m.OnPhone(pg)
		}
		content := &ui.Node{Type: ui.PrefabPrefix + drawn.Prefab, Key: "page_" + pathKey(route), Props: props, Variant: variant, Src: pagePlace(r, pg),
			On: map[string]ui.On{"navigate": {Handler: handlerNavigate}}}
		if frame == "" {
			content.Key = "root"
			return content
		}
		back, _ := r.State(stateBack).([]any)
		forward, _ := r.State(stateForward).([]any)
		items := []any{}
		selected := ""
		for _, n := range nav {
			items = append(items, map[string]any{"id": n.Route, "primary": n.Title, "icon": n.Icon})
			if n.Route == route {
				selected = n.Route
			}
		}
		// The app's documentation, called Help (forge 89n), under its pages
		// (forge 170j-8). A phone's
		// few bottom tabs are the app's own
		if docs != "" && !phone && !declared["documentation"] {
			items = append(items, map[string]any{"id": docs, "primary": "Help", "icon": "menu_book"})
		}
		if formFactor == "" {
			formFactor = ui.FormDesktop
		}
		all := map[string]any{"title": titleAt(m, pg, props), "appName": m.Name, "nav": items, "selected": selected, "route": route,
			"subject": subjectAt(m, pg, route, props).Object, "canBack": len(back) > 0, "canForward": len(forward) > 0, "formFactor": formFactor, "documentation": docs}
		given := map[string]any{}
		for _, p := range frameProps {
			if declared[p] {
				given[p] = all[p]
			}
		}
		return &ui.Node{Type: ui.PrefabPrefix + frame, Key: "root", Props: given, Src: framePlace(r, pg, drawn),
			On:    map[string]ui.On{"navigate": {Handler: handlerNavigate}, "back": {Handler: handlerBack}, "forward": {Handler: handlerForward}},
			Slots: map[string][]*ui.Node{apps.FrameSlot: {content}}}
	})
	out.Descriptor, out.App, out.Description, out.Title = page.Descriptor, page.App, page.Description, page.Title
	out.Reach, out.Pins, out.Graph, out.AppCommands, out.AppQueries, out.Stale, out.Upgraded = page.Reach, page.Pins, page.Graph, page.AppCommands, page.AppQueries, page.Stale, page.Upgraded
	out.Drafts, out.Branch, out.Queries = page.Drafts, page.Branch, page.Queries
	out.Framed = fr.desk != ""
	out.OnOpen = func(h *ui.Handle) error {
		var p struct{ Route string }
		_ = json.Unmarshal(h.Params, &p)
		_, route, _ := at(src.handle(h), p.Route, h.FormFactor() == ui.FormPhone)
		h.Set(stateRoute, route)
		return nil
	}
	navigate := func(h *ui.Handle, route string) error {
		if docs != "" && route == docs {
			h.Do(ui.Action{Type: "openLink", URL: docs})
			return nil
		}
		m := src.handle(h)
		if _, _, ok := m.FindPage(route); !ok {
			h.Toast("warning", fmt.Sprintf("%s has no page at %s", m.Name, route))
			return nil
		}
		cur, _ := h.State(stateRoute).(string)
		if route == cur {
			return nil
		}
		back, _ := h.State(stateBack).([]any)
		h.Set(stateBack, push(back, cur))
		h.Set(stateForward, []any{})
		h.Set(stateRoute, route)
		return nil
	}
	out.Navigate = navigate
	// step moves one route along the history: from one list to the other
	step := func(from, to string) func(h *ui.Handle) error {
		return func(h *ui.Handle) error {
			list, _ := h.State(from).([]any)
			if len(list) == 0 {
				return nil
			}
			cur, _ := h.State(stateRoute).(string)
			other, _ := h.State(to).([]any)
			h.Set(to, push(other, cur))
			h.Set(from, slices.Clone(list[:len(list)-1]))
			h.Set(stateRoute, list[len(list)-1])
			return nil
		}
	}
	out.Handlers = map[string]func(h *ui.Handle) error{
		handlerNavigate: func(h *ui.Handle) error { return navigate(h, h.String("route")) },
		handlerBack:     step(stateBack, stateForward),
		handlerForward:  step(stateForward, stateBack),
	}
	out.Heading = func(r *ui.Render) (string, *ui.Subject) {
		m := src.render(r)
		route, _ := r.State(stateRoute).(string)
		pg, route, props := at(m, route, r.FormFactor() == ui.FormPhone)
		return m.Name + src.suffix, subjectAt(m, pg, route, props)
	}
	return out
}

// push appends to a history list, dropping its oldest past maxHistory.
func push(list []any, route string) []any {
	out := append(slices.Clone(list), route)
	if len(out) > maxHistory {
		out = out[len(out)-maxHistory:]
	}
	return out
}

// frameOf is the app's frame and the props it declares: the manifest's
// (frame, prefab.<id>), at its pinned version or in its draft, else the
// default frame when the tenant has it published; empty for none (the
// page alone, under the tab's header).
func frameOf(args features.ServiceArgs, d Deps, frame string, pins map[string]int, draft bool) (string, map[string]bool) {
	id := strings.TrimPrefix(frame, ui.PrefabPrefix)
	if id == "" {
		id = apps.DefaultFrame
	}
	params := map[string]any{"id": id, "published": true}
	if pin, ok := pins[id]; ok {
		params = map[string]any{"id": id, "version": pin}
	} else if _, ok, err := d.Projections.Get(args.Context(), args.Principal.TenantID, prefabs.PublishedProjector, prefabs.TargetType+"."+id); (err != nil || !ok) && (!draft || frame == "") {
		return "", nil // the tenant has no such frame published
	} else if draft {
		params = map[string]any{"id": id}
	}
	if d.Nodes.Subscriptions == nil {
		return "", nil
	}
	raw, _ := json.Marshal(params)
	data, _, fail := d.Nodes.Subscriptions.Once(args, "prefab.describe", raw)
	if fail != nil {
		return "", nil
	}
	b, _ := json.Marshal(data)
	var view struct{ Prefab ui.Prefab }
	if json.Unmarshal(b, &view) != nil {
		return "", nil
	}
	if _, ok := view.Prefab.Slots[apps.FrameSlot]; !ok {
		return "", nil
	}
	declared := map[string]bool{}
	for p := range view.Prefab.Props {
		declared[p] = true
	}
	return id, declared
}
