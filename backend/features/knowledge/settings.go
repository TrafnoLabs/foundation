package knowledge

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	retrievalsettings "github.com/SgtFlame/foundation/backend/features/retrieval/settings"
)

// MostKept is the most passages a connection's settings may ask for.
const MostKept = 20

// Settings are how one connection searches when a search does not say (forge
// 77g-5): the same as chat's RAG Search settings, kept apart from them.
type Settings struct {
	Preset           string          `json:"preset"` // the one last chosen; "" is none
	LexicalSemantic  int             `json:"lexicalSemantic"`
	ChronicleLibrary int             `json:"chronicleLibrary"`
	TopK             int             `json:"topK"`
	Sources          map[string]bool `json:"sources"` // library, chronicle and records
}

// kept are the sources a connection's settings name, with whether one left
// out is searched. The guides are searched whatever they say.
var kept = map[string]bool{"library": true, "chronicle": true, "records": false}

// Check refuses settings no control could have made.
func (s Settings) Check() error {
	for name, dial := range map[string]int{"lexicalSemantic": s.LexicalSemantic, "chronicleLibrary": s.ChronicleLibrary} {
		if dial < -5 || dial > 5 {
			return fmt.Errorf("%s is from -5 to 5", name)
		}
	}
	if s.TopK < 1 || s.TopK > MostKept {
		return fmt.Errorf("the number of passages is from 1 to %d", MostKept)
	}
	if len(s.Preset) > 100 {
		return fmt.Errorf("the preset is not one of the person's")
	}
	for id := range s.Sources {
		if _, ok := kept[id]; !ok {
			return fmt.Errorf("a connection cannot be set to search %q: it may search %s", id, strings.Join(slices.Sorted(maps.Keys(kept)), ", "))
		}
	}
	return nil
}

// Searches tells whether these settings look in a source.
func (s Settings) Searches(id string) bool {
	if on, ok := s.Sources[id]; ok {
		return on
	}
	return kept[id]
}

// ParseSettings reads a connection's settings as they are stored: nil when
// there are none, or none that can be read, and it searches as the chat.
func ParseSettings(raw string) *Settings {
	var s Settings
	if raw == "" || json.Unmarshal([]byte(raw), &s) != nil || s.Check() != nil {
		return nil
	}
	return &s
}

// Choices are what a connection may be set to: how the person's chat
// searches, and their named settings.
type Choices struct {
	Chat    Settings                   `json:"chat"`
	Presets []retrievalsettings.Preset `json:"presets"`
}

// ChoicesOf are the caller's.
func ChoicesOf(args features.ServiceArgs, d Deps, reg *extensions.Registry) (Choices, error) {
	o, on, err := chatSettings(args, d, reg)
	if err != nil {
		return Choices{}, err
	}
	out := Choices{Chat: Settings{LexicalSemantic: o.LexicalSemantic, ChronicleLibrary: o.ChronicleLibrary, TopK: passages(o.TopK), Sources: map[string]bool{}}, Presets: []retrievalsettings.Preset{}}
	for id := range kept {
		out.Chat.Sources[id] = slices.Contains(on, id)
	}
	set, err := config.Read[retrievalsettings.Presets](d.Config, args, retrievalsettings.PresetsID)
	if err != nil {
		return Choices{}, log.Wrapf(err, "the presets cannot be read")
	}
	for _, p := range set.Presets {
		p.TopK = passages(p.TopK)
		out.Presets = append(out.Presets, p)
		if chat := out.Chat; out.Chat.Preset == "" && p.LexicalSemantic == chat.LexicalSemantic && p.ChronicleLibrary == chat.ChronicleLibrary && p.TopK == chat.TopK {
			out.Chat.Preset = p.ID
		}
	}
	return out, nil
}

// passages is how many a search gives for a setting.
func passages(topK int) int {
	if topK == 0 || topK > MostKept {
		return min(max(topK, 8), MostKept)
	}
	return topK
}
