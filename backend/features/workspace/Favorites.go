package workspace

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

const (
	// EventFavorites is a workspace's favorites changed: {favorites}, all of them.
	EventFavorites = "favorites"
	// EventMenu is how its main menu is shown changed: {menu}, all of it.
	EventMenu = "menu"
	// EventRecent is an entry of the menu's Apps section used: {recent}, all of them.
	EventRecent = "recent"
	// EventSeen is a new or updated app opened, or What's New put away: {seen}, all of it.
	EventSeen = "seen"
	// EventFiles is a file opened, renamed or deleted: {files}, all of them.
	EventFiles = "files"
	// MaxFiles is the most files a person's last opened are kept of.
	MaxFiles = 100
	// MaxSeen is the most apps a person's seen versions are kept of.
	MaxSeen = 500
	// MaxFavorites is the most favorites a workspace may have.
	MaxFavorites = 100
	// ShownRecent is how many of the last used apps the menu lists first.
	ShownRecent = 5
	// MaxRecent is the most a workspace remembers: the menu leaves out the
	// favorites, so ShownRecent are left were every favorite an app.
	MaxRecent = MaxFavorites + ShownRecent
)

// Favorite is one entry at the top of a workspace's main menu (forge 89b).
type Favorite struct {
	// Link is what it opens, and what tells two apart: command:<id> (a
	// workbench command), view:<id>[/<place>] (a side view), or a
	// workbench: link to a subject.
	Link string `json:"link"`
	// Title is what it was called when it was added.
	Title string `json:"title"`
	// Icon is an icon's name, for what has none of its own.
	Icon string `json:"icon,omitempty"`
}

// Menu is how a workspace's main menu is shown (forge 89a).
type Menu struct {
	// Collapsed is the menu narrowed to an icon per section.
	Collapsed bool `json:"collapsed,omitempty"`
	// Open holds the sections the person opened or closed, by name; the
	// others are as the menu starts them.
	Open map[string]bool `json:"open,omitempty"`
	// Release is the version of Axiom Open was chosen in (forge 89k): in
	// another one the menu starts folded again.
	Release string `json:"release,omitempty"`
}

func (f Favorite) problem() []live.Problem {
	_, rest, found := strings.Cut(f.Link, ":")
	known := strings.HasPrefix(f.Link, "command:") || strings.HasPrefix(f.Link, "view:") || strings.HasPrefix(f.Link, "workbench:")
	switch {
	case !found || !known || rest == "" || len(f.Link) > 500:
		return problem("bad_favorite", "args.link", "a favorite's link is command:<id>, view:<id>/<place> or a workbench: link, at most 500 bytes", "")
	case strings.TrimSpace(f.Title) == "" || utf8.RuneCountInString(f.Title) > 200 || len(f.Icon) > 60:
		return problem("bad_favorite", "args.title", "a favorite needs a title of at most 200 characters, and an icon's name of at most 60", "")
	}
	return nil
}

type decide = func(live.Decision, Workspace, bool) ([]live.NewEvent, []live.Problem)

// contributeMenu registers workspace.favorite, workspace.menu and workspace.used. Each takes
// one change rather than the whole and a version, and its event leaves the
// version as it is, so it never undoes another window's and never makes a
// save of the layout or context stale.
func contributeMenu(register func(live.Command, decide), missing func(live.Decision) []live.Problem) {
	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "workspace.favorite"}, Title: "Change a workspace's favorites", NoTool: true,
		Description: "Adds a favorite to the top of a workspace's main menu, removes one, or moves one to a place in the list, 0 the top. Favorites are told apart by link: adding one already there, or removing or moving one that is not, changes nothing.",
		Args: json.RawMessage(`{"type":"object","properties":{
  "action":{"type":"string","enum":["add","remove","move"],"description":"What to do with the favorite"},
  "link":{"type":"string","description":"command:<id>, view:<id>/<place>, or a workbench: link to a subject"},
  "title":{"type":"string","description":"add: what it is called"},
  "icon":{"type":"string","description":"add: an icon's name"},
  "position":{"type":"integer","minimum":0,"description":"move: its place in the list, from 0 at the top"}},"required":["action","link"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"action":"add","link":"command:open-chat","title":"Chat"}`), json.RawMessage(`{"action":"move","link":"command:open-chat","position":0}`)},
		Events:   []string{EventFavorites},
	}, func(d live.Decision, w Workspace, exists bool) ([]live.NewEvent, []live.Problem) {
		if !exists {
			return nil, missing(d)
		}
		var a struct {
			Favorite
			Action   string `json:"action"`
			Position int    `json:"position"`
		}
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		list := slices.Clone(w.Favorites)
		at := slices.IndexFunc(list, func(f Favorite) bool { return f.Link == a.Link })
		switch a.Action {
		case "add":
			if at >= 0 {
				return nil, nil
			}
			if p := a.Favorite.problem(); p != nil {
				return nil, p
			}
			if len(list) >= MaxFavorites {
				return nil, problem("too_many_favorites", "args", fmt.Sprintf("a workspace may have at most %d favorites", MaxFavorites), "remove one first")
			}
			list = append(list, a.Favorite)
		case "remove":
			if at < 0 {
				return nil, nil
			}
			list = slices.Delete(list, at, at+1)
		case "move":
			to := min(max(a.Position, 0), len(list)-1)
			if at < 0 || at == to {
				return nil, nil
			}
			f := list[at]
			list = slices.Insert(slices.Delete(list, at, at+1), to, f)
		default:
			return nil, problem("", "args.action", "the action is add, remove or move", "")
		}
		return []live.NewEvent{{Type: EventFavorites, Data: change{Favorites: &list}}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "workspace.menu"}, Title: "Save how a workspace's main menu is shown", NoTool: true,
		Description: "Collapses or expands the main menu in a workspace, and opens or closes its sections. Only what is named changes, but in another release than the one kept, what was opened before is forgotten.",
		Args: json.RawMessage(`{"type":"object","properties":{
  "collapsed":{"type":"boolean","description":"Narrowed to an icon per section"},
  "open":{"type":"object","additionalProperties":{"type":"boolean"},"description":"Sections by name, true open and false closed"},
  "release":{"type":"string","maxLength":60,"description":"The version of Axiom the page runs, e.g. 0.5.3"}}}`),
		Examples: []json.RawMessage{json.RawMessage(`{"collapsed":true}`), json.RawMessage(`{"open":{"Forge":true}}`)},
		Events:   []string{EventMenu},
	}, func(d live.Decision, w Workspace, exists bool) ([]live.NewEvent, []live.Problem) {
		if !exists {
			return nil, missing(d)
		}
		var a struct {
			Collapsed *bool           `json:"collapsed"`
			Open      map[string]bool `json:"open"`
			Release   string          `json:"release"`
		}
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		var was, menu Menu
		if w.Menu != nil {
			was = *w.Menu
		}
		menu = Menu{Collapsed: was.Collapsed, Open: map[string]bool{}, Release: was.Release}
		if a.Release == "" || a.Release == was.Release {
			maps.Copy(menu.Open, was.Open)
		} else {
			menu.Release = a.Release
		}
		if a.Collapsed != nil {
			menu.Collapsed = *a.Collapsed
		}
		for name, open := range a.Open {
			if name == "" || len(name) > 100 {
				return nil, problem("", "args.open", "a section's name is 1 to 100 bytes", "")
			}
			menu.Open[name] = open
		}
		if len(menu.Open) > 100 {
			return nil, problem("", "args.open", "a menu may have at most 100 sections", "")
		}
		if w.Menu != nil && menu.Collapsed == was.Collapsed && menu.Release == was.Release && maps.Equal(menu.Open, was.Open) {
			return nil, nil
		}
		return []live.NewEvent{{Type: EventMenu, Data: change{Menu: &menu}}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "workspace.used"}, Title: "Remember an app was used in a workspace", NoTool: true,
		Description: "Puts an entry of the main menu's Apps section first among the workspace's last used ones, which the menu lists above the others. One already first changes nothing.",
		Args: json.RawMessage(`{"type":"object","properties":{
  "link":{"type":"string","description":"command:<id> or view:<id>, as a favorite's link"}},"required":["link"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"link":"command:open-app-tasks"}`)},
		Events:   []string{EventRecent},
	}, func(d live.Decision, w Workspace, exists bool) ([]live.NewEvent, []live.Problem) {
		if !exists {
			return nil, missing(d)
		}
		var a struct {
			Link string `json:"link"`
		}
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		kind, rest, _ := strings.Cut(a.Link, ":")
		if (kind != "command" && kind != "view") || rest == "" || len(a.Link) > 500 {
			return nil, problem("bad_link", "args.link", "a menu entry's link is command:<id> or view:<id>, at most 500 bytes", "")
		}
		if len(w.Recent) > 0 && w.Recent[0] == a.Link {
			return nil, nil
		}
		recent := []string{a.Link}
		for _, link := range w.Recent {
			if link != a.Link && len(recent) < MaxRecent {
				recent = append(recent, link)
			}
		}
		return []live.NewEvent{{Type: EventRecent, Data: change{Recent: recent}}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "workspace.seen"}, Title: "Remember which new or updated apps were seen", NoTool: true,
		Description: "Remembers the version of each app the person has seen, so that What's New in the main menu leaves it out until the next one. It is kept on the Default workspace, for all of the person's workspaces; an older version than the one kept changes nothing.",
		Args: json.RawMessage(`{"type":"object","properties":{
  "apps":{"type":"object","additionalProperties":{"type":"integer","minimum":1},"description":"The version seen of each app, by the app's id"}},"required":["apps"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"apps":{"sales":12}}`)},
		Events:   []string{EventSeen},
	}, func(d live.Decision, w Workspace, exists bool) ([]live.NewEvent, []live.Problem) {
		if !exists {
			return nil, missing(d)
		}
		if !w.IsDefault {
			return nil, problem("", "target", "what a person has seen is kept on their "+DefaultName+" workspace", "send it to "+DefaultID)
		}
		var a struct {
			Apps map[string]int `json:"apps"`
		}
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		seen := map[string]int{}
		maps.Copy(seen, w.Seen)
		for app, version := range a.Apps {
			if app == "" || len(app) > 100 {
				return nil, problem("", "args.apps", "an app's id is 1 to 100 bytes", "")
			}
			seen[app] = max(seen[app], version)
		}
		if len(seen) > MaxSeen {
			return nil, problem("", "args.apps", fmt.Sprintf("at most %d apps are remembered", MaxSeen), "")
		}
		if maps.Equal(seen, w.Seen) {
			return nil, nil
		}
		return []live.NewEvent{{Type: EventSeen, Data: change{Seen: seen}}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "workspace.file"}, Title: "Remember a file was opened", NoTool: true,
		Description: "Puts a file first among those the person opened last, which Files lists above the others; with was, in place of its old name, and with gone, takes it out. It is kept on the Default workspace, for all of the person's workspaces.",
		Args: json.RawMessage(`{"type":"object","properties":{
  "path":{"type":"string","maxLength":2000,"description":"The file's path from the knowledge base root, with its extension"},
  "was":{"type":"string","maxLength":2000,"description":"Its path before it was renamed: it keeps its place"},
  "gone":{"type":"boolean","description":"It was deleted"}},"required":["path"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"path":"home/Budget.sheet.json"}`), json.RawMessage(`{"path":"home/Costs.sheet.json","was":"home/Budget.sheet.json"}`)},
		Events:   []string{EventFiles},
	}, func(d live.Decision, w Workspace, exists bool) ([]live.NewEvent, []live.Problem) {
		if !exists {
			return nil, missing(d)
		}
		if !w.IsDefault {
			return nil, problem("", "target", "the files a person opened are kept on their "+DefaultName+" workspace", "send it to "+DefaultID)
		}
		var a struct {
			Path string `json:"path"`
			Was  string `json:"was"`
			Gone bool   `json:"gone"`
		}
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		if a.Path == "" || len(a.Path) > 2000 {
			return nil, problem("bad_path", "args.path", "a file's path is 1 to 2000 bytes", "")
		}
		var files []string
		switch at := slices.Index(w.Files, a.Was); {
		case a.Was != "" && (at < 0 || a.Was == a.Path):
			return nil, nil // it was not among them, or is where it was
		case a.Was != "":
			files = slices.DeleteFunc(slices.Clone(w.Files), func(p string) bool { return p == a.Path })
			files[slices.Index(files, a.Was)] = a.Path
		default:
			files = slices.DeleteFunc(slices.Clone(w.Files), func(p string) bool { return p == a.Path })
			if !a.Gone {
				files = slices.Insert(files, 0, a.Path)
			}
			files = files[:min(len(files), MaxFiles)]
		}
		if slices.Equal(files, w.Files) {
			return nil, nil
		}
		return []live.NewEvent{{Type: EventFiles, Data: change{Files: files}}}, nil
	})
}
