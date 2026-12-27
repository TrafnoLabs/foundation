package game

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game/story"
)

// What is dug, refined and made (story/Making.go), for the blueprints that
// decide it: the nodes here count a pack's materials, whatever they are.

const (
	// PackHoldsID is the What a pack holds node.
	PackHoldsID = "game.packHolds"
	// BillID is the Bill node.
	BillID = "game.bill"
	// PackChangeID is the Pack change node.
	PackChangeID = "game.packChange"
)

// blockPrefix is how a finished block is named among materials: block:log.
const blockPrefix = "block:"

func plainMaterials(all map[string]*story.Material) map[string]any {
	out := map[string]any{}
	for id, m := range all {
		v := map[string]any{"title": m.Title, "name": named(m.Title), "many": m.Several(), "kind": m.Kind, "room": m.Room(), "order": m.Order, "most": m.Most, "how": m.How}
		if m.Fuel != nil {
			v["fuel"] = map[string]any{"takes": m.Fuel.Takes, "rate": m.Fuel.Rate}
		}
		if m.Fits != nil {
			v["fits"] = map[string]any{"thrust": m.Fits.Thrust, "most": m.Fits.Most, "jump": m.Fits.Jump}
		}
		out[id] = v
	}
	return out
}

func plainRecipes(all map[string]*story.Recipe) map[string]any {
	out := map[string]any{}
	for id, r := range all {
		out[id] = map[string]any{"id": id, "title": r.Title, "name": named(r.Title), "at": r.At, "order": r.Order, "takes": plainAmounts(r.Takes), "gives": plainAmounts(r.Gives),
			"tool": r.Tool, "seconds": r.Seconds, "load": r.Load, "plain": r.Plain, "manual": r.Manual, "after": r.After}
	}
	return out
}

func plainTools(all map[string]*story.Tool) map[string]any {
	out := map[string]any{}
	for id, t := range all {
		out[id] = map[string]any{"title": t.Title, "name": named(t.Title), "guards": t.Guards}
	}
	return out
}

// named is a thing with its article: a hand drill, an ore scanner.
func named(title string) string {
	if title != "" && strings.ContainsRune("aeiouAEIOU", rune(title[0])) {
		return "an " + title
	}
	return "a " + title
}

// material is what the nodes read of a material, as the Story package node
// gives it.
type material struct {
	Name  string  `json:"name"`
	Many  string  `json:"many"`
	Kind  string  `json:"kind"`
	Room  bool    `json:"room"`
	Order float64 `json:"order"`
}

func materialsIn(in cognition.Values) (map[string]material, error) {
	out := map[string]material{}
	return out, asJSON(in["materials"], &out)
}

// asJSON reads a pin's value by its JSON; nothing given leaves out as it is.
func asJSON(v any, out any) error {
	if v == nil {
		return nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

// inOrder are the ids of amounts, by their materials' order and then by id.
func inOrder(amounts map[string]float64, of map[string]material) []string {
	return slices.SortedFunc(maps.Keys(amounts), func(a, b string) int {
		return cmp.Or(cmp.Compare(of[a].Order, of[b].Order), cmp.Compare(a, b))
	})
}

func number(v float64) string {
	return fmt.Sprint(math.Round(v*1000) / 1000)
}

// amount is so much of a material in words: 2 m³ of ore, a jump coil.
func amount(id string, n float64, of map[string]material) string {
	m, ok := of[id]
	switch {
	case !ok && strings.HasPrefix(id, blockPrefix):
		return number(n) + " finished " + strings.TrimPrefix(id, blockPrefix)
	case !ok:
		return number(n) + " " + id
	case m.Room:
		return number(n) + " m³ of " + m.Many
	case n == 1:
		return m.Name
	}
	return number(n) + " " + m.Many
}

func listed(words []string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

func contributeMaking(reg *extensions.Registry) {
	materials := cognition.Pin{ID: "materials", Name: "Materials", Type: "json", Description: "The game's materials, from the Story package node"}

	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: PackHoldsID, Source: source, Order: 981}, Title: "What a pack holds", Category: "Game",
		Description: "How much a player's pack holds of each material and finished block, {<material>: n, \"block:<type>\": n}, whatever the pack keeps it under, with the room it takes and what is left. No pack yet is an empty one.",
		Example:     "What a pack holds, into the expression that refuses a recipe the pack is short for",
		Tags:        []string{"game", "pack", "materials"},
		Sample:      cognition.Values{"holds": map[string]any{"clay": 1.5, "brick": 4.0}, "used": 1.5, "room": 2.5},
		Pins: cognition.Pins{In: []cognition.Pin{
			{ID: "pack", Name: "Pack", Type: "json", Optional: true, Description: "A player's pack, as game.packs keeps it"}, materials,
		}, Out: []cognition.Pin{
			cognition.DataPin("holds", "Holds", "json", "How much of each: m³ of what is measured, a count of the rest"),
			cognition.DataPin("used", "Used", "number", "The m³ taken"),
			cognition.DataPin("room", "Room", "number", "The m³ left"),
		}},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			of, err := materialsIn(in)
			if err != nil {
				return nil, "", err
			}
			var p Pack
			if err := asJSON(in["pack"], &p); err != nil {
				return nil, "", err
			}
			used, holds := 0.0, p.All()
			for id, n := range holds {
				if of[id].Room {
					used += n
				}
			}
			return cognition.Values{"holds": plainAmounts(holds), "used": used, "room": PackCapacity - used}, "", nil
		},
	})

	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: BillID, Source: source, Order: 982}, Title: "Bill", Category: "Game",
		Description: "Whether what is held pays for something: what it is short of, in the materials' order, and the whole bill and the shortage in words (1 m³ of iron and 2 circuit boards).",
		Example:     "Bill, a recipe's takes against what the pack holds; short's length refuses it",
		Tags:        []string{"game", "materials", "cost"},
		Sample:      cognition.Values{"short": []any{"brick"}, "line": "1 m³ of clay and 4 bricks", "shortLine": "bricks"},
		Pins: cognition.Pins{In: []cognition.Pin{
			{ID: "takes", Name: "Takes", Type: "json", Optional: true, Description: "What it costs, {<material>: n}"},
			{ID: "holds", Name: "Holds", Type: "json", Optional: true, Description: "What there is, {<material>: n}"}, materials,
		}, Out: []cognition.Pin{
			cognition.DataPin("short", "Short", "json", "The materials there is too little of"),
			cognition.DataPin("line", "Line", "string", "The bill in words"),
			cognition.DataPin("shortLine", "Short line", "string", "What there is too little of, in words"),
		}},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			of, err := materialsIn(in)
			if err != nil {
				return nil, "", err
			}
			takes, holds := map[string]float64{}, map[string]float64{}
			if err := asJSON(in["takes"], &takes); err != nil {
				return nil, "", err
			}
			if err := asJSON(in["holds"], &holds); err != nil {
				return nil, "", err
			}
			var short, line, missing []string
			for _, id := range inOrder(takes, of) {
				line = append(line, amount(id, takes[id], of))
				if holds[id] < takes[id]-0.00001 {
					short, missing = append(short, id), append(missing, cmp.Or(of[id].Many, strings.TrimPrefix(id, blockPrefix)))
				}
			}
			return cognition.Values{"short": plainList(short), "line": listed(line), "shortLine": listed(missing)}, "", nil
		},
	})

	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: PackChangeID, Source: source, Order: 983}, Title: "Pack change", Category: "Game",
		Description: "The change an event carries for a player's pack: what it gives less what it takes, each {<material>: n, \"block:<type>\": n}, laid out as the pack keeps them. Nothing given or taken is nothing.",
		Example:     "Pack change, a recipe's takes as its take, into the event's pack",
		Tags:        []string{"game", "pack", "materials"},
		Sample:      cognition.Values{"pack": map[string]any{"clay": -1.0, "parts": map[string]any{"brick": 4.0}}},
		Pins: cognition.Pins{In: []cognition.Pin{
			{ID: "take", Name: "Take", Type: "json", Optional: true, Description: "What the pack pays"},
			{ID: "give", Name: "Give", Type: "json", Optional: true, Description: "What the pack gets"}, materials,
		}, Out: []cognition.Pin{
			cognition.DataPin("pack", "Pack", "json", "The change, for the event's pack; null for none"),
		}},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			of, err := materialsIn(in)
			if err != nil {
				return nil, "", err
			}
			take, change := map[string]float64{}, map[string]float64{}
			if err := asJSON(in["take"], &take); err != nil {
				return nil, "", err
			}
			if err := asJSON(in["give"], &change); err != nil {
				return nil, "", err
			}
			for id, n := range take {
				change[id] -= n
			}
			out := map[string]any{}
			under := func(name, id string, n float64) {
				group, _ := out[name].(map[string]any)
				if group == nil {
					group = map[string]any{}
					out[name] = group
				}
				group[id] = n
			}
			for id, n := range change {
				if n = math.Round(n*1000) / 1000; n == 0 {
					continue
				}
				switch block, finished := strings.CutPrefix(id, blockPrefix); {
				case finished:
					under("blocks", block, n)
				case of[id].Kind == "vein":
					under("minerals", id, n)
				case of[id].Kind == "part":
					under("parts", id, n)
				default:
					out[id] = n
				}
			}
			if len(out) == 0 {
				return cognition.Values{"pack": nil}, "", nil
			}
			return cognition.Values{"pack": out}, "", nil
		},
	})
}
