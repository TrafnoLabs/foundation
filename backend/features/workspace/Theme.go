package workspace

import (
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	uisettings "github.com/SgtFlame/foundation/backend/features/ui/settings"
)

// EventTheme is a workspace's theme changed: {theme}, all of it, or none.
const EventTheme = "theme"

// Theme is how a workspace looks (forge 82j), with the fields of the ui.theme
// setting. An empty one is left to that setting.
type Theme struct {
	App    string `json:"app,omitempty"`
	Layout string `json:"layout,omitempty"`
	Flow   string `json:"flow,omitempty"`
}

// contributeTheme registers workspace.theme, which like the menu's commands
// needs no version and leaves it as it is.
func contributeTheme(register func(live.Command, decide), missing func(live.Decision) []live.Problem) {
	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "workspace.theme"}, Title: "Choose a workspace's theme", NoTool: true,
		Description: "Chooses the theme a workspace of yours is seen in, so that it can be told from the others at a glance (forge 82j). Only what is named changes; an empty one is left to your own default again.",
		Args: json.RawMessage(`{"type":"object","properties":{
  "app":{"type":"string","description":"Pages, editors and dialogs: a theme's id, or system for light or dark as the computer is"},
  "layout":{"type":"string","description":"Tabs and borders: a theme's id, or match for the app's"},
  "flow":{"type":"string","description":"Blueprints and diagrams: a theme's id, or match for the app's"}}}`),
		Examples: []json.RawMessage{json.RawMessage(`{"app":"dark"}`), json.RawMessage(`{"app":"","layout":"","flow":""}`)},
		Events:   []string{EventTheme},
	}, func(d live.Decision, w Workspace, exists bool) ([]live.NewEvent, []live.Problem) {
		if !exists {
			return nil, missing(d)
		}
		var a map[string]string
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		var was Theme
		if w.Theme != nil {
			was = *w.Theme
		}
		theme := was
		for name, field := range map[string]*string{"app": &theme.App, "layout": &theme.Layout, "flow": &theme.Flow} {
			id, named := a[name]
			if !named {
				continue
			}
			if id != "" && !uisettings.IsThemeID(id) {
				return nil, problem("bad_theme", "args."+name, "that is not a theme's id", "")
			}
			*field = id
		}
		if theme == was {
			return nil, nil
		}
		if theme == (Theme{}) {
			return []live.NewEvent{{Type: EventTheme, Data: change{}}}, nil
		}
		return []live.NewEvent{{Type: EventTheme, Data: change{Theme: &theme}}}, nil
	})
}
