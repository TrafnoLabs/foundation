package uisettings

import (
	"encoding/json"
	"regexp"

	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// ThemeID is the ui.theme section's ID: which themes a person sees the app
// in (forge 82a, documentation/Themes.md).
const ThemeID = "ui.theme"

const themeSchema = `{
  "type": "object",
  "properties": {
    "app": {"type": "string", "title": "App", "description": "Pages, editors and dialogs: a theme's id, or system for light or dark as the computer is."},
    "layout": {"type": "string", "title": "Tabs and borders", "description": "A theme's id, or match for the app's."},
    "flow": {"type": "string", "title": "Blueprints and diagrams", "description": "A theme's id, or match for the app's."}
  }
}`

// A shipped theme's id (morgan) or one somebody made (custom:123). Which
// themes exist is the browser's to know, which draws an unknown one as the
// default.
var themeID = regexp.MustCompile(`^[a-z0-9][a-z0-9:-]{0,63}$`)

// IsThemeID says whether id could name a theme.
func IsThemeID(id string) bool { return themeID.MatchString(id) }

func checkTheme(value map[string]any) []config.FieldError {
	var errs []config.FieldError
	for _, field := range []string{"app", "layout", "flow"} {
		if id, ok := value[field].(string); ok && !IsThemeID(id) {
			errs = append(errs, config.FieldError{Path: field, Message: "is not a theme's id"})
		}
	}
	return errs
}

func contributeTheme(reg *extensions.Registry) {
	config.Sections.Register(reg, config.Section{
		Descriptor:  extensions.Descriptor{ID: ThemeID, Order: 5, Source: "ui"},
		Title:       "Theme",
		Description: "How the app looks. Each of your workspaces can have a theme of its own. Tabs and blueprints follow the app's theme unless you choose another for them.",
		Category:    []string{"Appearance", "Theme"},
		Scopes:      []string{"tenant", "user"},
		Schema:      json.RawMessage(themeSchema),
		Defaults:    json.RawMessage(`{"app":"system","layout":"match","flow":"match"}`),
		Version:     1,
		Check:       checkTheme,
	})
}
