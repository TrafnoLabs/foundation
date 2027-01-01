package wiring

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"

	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game/story"
)

// A player's own keys (forge 396): theirs in every game and on every
// computer, so a setting of the person and no record of a game.
func init() {
	Register(Feature{
		Name: "gamekeys",
		Contribute: func(reg *extensions.Registry, _ *Env) error {
			config.Sections.Register(reg, gameKeys)
			return nil
		},
	})
}

var gameKeys = config.Section{
	Descriptor:  extensions.Descriptor{ID: "game.keys", Order: 960, Source: "game"},
	Title:       "Keys in games",
	Description: "The keys you gave to what you do in a game, in place of those it comes with. The page Keys of a game that is played changes them, by pressing the key. Remove one here to have its own keys back.",
	Category:    []string{"Workbench", "Keys in games"},
	Scopes:      []string{"user"},
	Schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "keys": {
      "type": "array", "title": "Your keys", "key": "id",
      "items": {
        "type": "object",
        "properties": {
          "id": {"type": "string", "title": "What it does", "description": "Such as herbal, forward or view"},
          "keys": {"type": "array", "title": "Keys", "description": "At most two, by their place on the keyboard: KeyW, ArrowUp, Digit1, Space, Mouse3. None leaves it without a key", "items": {"type": "string"}}
        },
        "required": ["id", "keys"]
      }
    }
  }
}`),
	Defaults: json.RawMessage(`{"keys":[]}`),
	Version:  1,
	Check:    checkGameKeys,
}

var keyCode = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{0,23}$`)

func checkGameKeys(value map[string]any) (errs []config.FieldError) {
	list, _ := value["keys"].([]any)
	seen := map[string]bool{}
	for i, v := range list {
		own, _ := v.(map[string]any)
		id, _ := own["id"].(string)
		at := fmt.Sprintf("keys.%d", i)
		if !slices.Contains(story.Keys, id) {
			errs = append(errs, config.FieldError{Path: at + ".id", Message: fmt.Sprintf("There is nothing called %q to do in a game", id)})
		} else if seen[id] {
			errs = append(errs, config.FieldError{Path: at + ".id", Message: fmt.Sprintf("%q is here twice", id)})
		}
		seen[id] = true
		keys, _ := own["keys"].([]any)
		if len(keys) > 2 {
			errs = append(errs, config.FieldError{Path: at + ".keys", Message: "It has at most two keys"})
		}
		for j, k := range keys {
			if s, _ := k.(string); !keyCode.MatchString(s) {
				errs = append(errs, config.FieldError{Path: fmt.Sprintf("%s.keys.%d", at, j), Message: fmt.Sprintf("%q is not a key", s)})
			}
		}
	}
	return errs
}
