package story

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/manuscript/worldmap"
)

// The nodes of a story's map (forge 81b-5).
const (
	// DrawMapID draws land that fits what the books say of their places
	DrawMapID = "manuscript.drawMap"
	// CheckMapID checks changes to a map before a command keeps them
	CheckMapID = "manuscript.checkMapEdits"
)

// withMaps is the story a page is in, with its maps, read with Load for a
// person and ForAI for a model.
func withMaps(args features.ServiceArgs, d Deps, page string, load func(features.ServiceArgs, Deps, string) (*Story, error)) (*Story, error) {
	s, err := storyIn(args, d, "", page, "", load)
	if s == nil || err != nil {
		return nil, err
	}
	s.Maps, err = readMaps(args, d, s)
	s.Maps = slices.DeleteFunc(s.Maps, func(m Map) bool { return slices.Contains(s.offMaps, m.ID) })
	return s, err
}

// where is the first of the story's maps with all of these places on it,
// the whole world's before one inside it; nil when there is none.
func (s *Story) where(ids ...string) *worldmap.World {
	for _, m := range s.Maps {
		if !slices.ContainsFunc(ids, func(id string) bool { _, is := m.World.Places[id]; return !is }) {
			return m.World
		}
	}
	return nil
}

// dropped says whether the author wants a bearing left out on any map.
func (s *Story) dropped(key string) bool {
	return slices.ContainsFunc(s.Maps, func(m Map) bool { return m.World.Dropped[key] })
}

// whereabouts are two notices a map makes possible to see: sentences about
// where places are that cannot both be so, with a map or without one, and
// journeys that take another time than the map says.
func (s *Story) whereabouts(put func(n Notice, key string, who ...string)) {
	said := slices.DeleteFunc(s.Bearings(), func(b Said) bool { return s.dropped(b.Key) })
	if len(said) == 0 {
		return
	}
	speeds := worldmap.Fold(nil).Speeds
	if len(s.Maps) > 0 {
		speeds = s.Maps[0].World.Speeds
	}
	list := make([]worldmap.Bearing, len(said))
	at := map[string]Said{}
	for i, b := range said {
		list[i], at[b.Key] = b.Bearing, b
	}
	clash := map[string]bool{}
	for _, c := range worldmap.Clashes(list, speeds) {
		b := at[c.Key]
		clash[c.Key] = true
		n := Notice{Kind: "places", In: s.sceneRef(s.Scenes[b.Scene].ID), Says: []string{b.Quote}}
		for i, k := range c.With {
			o := at[k]
			n.Says = append(n.Says, o.Quote)
			if i == 0 {
				n.At = s.sceneRef(s.Scenes[o.Scene].ID)
			}
		}
		n.Message = "These cannot all be so: “" + strings.Join(n.Says, "”, “") + "”"
		if len(n.Says) == 2 {
			n.Message = "“" + n.Says[0] + "” cannot be so if “" + n.Says[1] + "”"
		}
		put(n, c.Key, b.Of, b.From)
	}
	for _, b := range said {
		if b.Days == 0 || clash[b.Key] {
			continue
		}
		w := s.where(b.Of, b.From)
		if w == nil {
			continue
		}
		m, on := w.Measure(b.Bearing)
		if !on || !m.Time {
			continue // a direction it has otherwise is for the map to say
		}
		put(Notice{Kind: "travel", In: s.sceneRef(s.Scenes[b.Scene].ID), Says: []string{b.Quote}, Message: fmt.Sprintf("“%s”: the map has it %s", b.Quote, tripText(m.Trip))}, b.Key, b.Of, b.From)
	}
}

func tripText(t worldmap.Trip) string {
	if !t.Can() {
		return "with no way there " + byNames[t.By]
	}
	return daily(t.Days) + " " + byNames[t.By]
}

// mostMapped is how many places of a scene a check is told the ways between.
const mostMapped = 6

// mapped is how long it takes between the places of a scene, and from where
// the scene before it was, by the author's map.
func (s *Story) mapped(i int, order []string) []string {
	if len(s.Maps) == 0 {
		return nil
	}
	w, places := s.Maps[0].World, s.places()
	var ids []string
	add := func(id string) {
		if id != "" && len(ids) < mostMapped && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	add(s.placeOf(w, places, i))
	for _, id := range order {
		if _, is := places[id]; is {
			add(on(w, places, id))
		}
	}
	for j := i - 1; j >= 0 && s.Scenes[j].Book == s.Scenes[i].Book; j-- {
		if id := s.placeOf(w, places, j); id != "" {
			add(id)
			break
		}
	}
	slices.Sort(ids)
	var out []string
	for n, a := range ids {
		for _, b := range ids[n+1:] {
			key := [2]string{a, b}
			if s.trips == nil {
				s.trips = map[[2]string]string{}
			}
			if s.trips[key] == "" {
				var ways []string
				for _, by := range []string{worldmap.Foot, worldmap.Horse, worldmap.Ship} {
					if t := w.Travel(w.Places[a], w.Places[b], by); t.Can() {
						ways = append(ways, tripText(t))
					}
				}
				s.trips[key] = s.ref(a).Title + " to " + s.ref(b).Title + ": " + cmp.Or(strings.Join(ways, ", "), "no way there")
			}
			out = append(out, s.trips[key])
		}
	}
	return out
}

// mostEdits is how much one change to a map holds.
const mostEdits = 200

func contributeMap(reg *extensions.Registry, deps func() Deps) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: CheckMapID, Source: manuscript.AppID, Order: 1425}, Title: "Check map edits", Category: "Writing",
		Description: "Checks changes to a story's map before a command keeps them: that each is of a known kind and has what it needs, on the map. Says in plain words what is wrong with the first that is not right.",
		Example:     "Check map edits on what a page sends, before manuscript.map.edit keeps them",
		Tags:        []string{"book", "map", "world building"},
		Pins: cognition.Pins{In: []cognition.Pin{
			cognition.DataPin("edits", "Edits", "json", "[{kind: brush, line, region, place, remove, lift, reader, bearing, drop, set or draw, …}]"),
		}, Out: []cognition.Pin{
			cognition.DataPin("edits", "Edits", "json", "The same, with nothing else in them"),
			cognition.DataPin("problem", "Problem", "string", "What is wrong; empty when nothing is"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var edits []worldmap.Edit
			raw, err := json.Marshal(in["edits"])
			if err == nil {
				err = json.Unmarshal(raw, &edits)
			}
			wrong := func(why string) (cognition.Values, string, error) {
				return cognition.Values{"edits": []any{}, "problem": why}, "", nil
			}
			switch {
			case err != nil:
				return wrong("these are not changes to a map")
			case len(edits) == 0:
				return wrong("there is nothing to change")
			case len(edits) > mostEdits:
				return wrong("that is more than one change holds")
			}
			for i := range edits {
				edits[i].ID = "" // what the change it is in says
				if why := edits[i].Check(); why != "" {
					return wrong(why)
				}
			}
			out, err := asJSON(edits)
			return cognition.Values{"edits": out, "problem": ""}, "", err
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: DrawMapID, Source: manuscript.AppID, Order: 1426}, Title: "Draw map", Category: "Writing",
		Description: "Draws a map of a story's world, as the run's principal, that fits what its books say of where places are: land, coast, rivers and hills out of a seed, without a model, and the places of its story bible put on it. Or puts places on a map as it is. Gives the changes to send; it keeps nothing itself.",
		Example:     "Draw map of an island for a book with no map yet, then manuscript.map.make with its edits",
		Tags:        []string{"book", "map", "world building", "story bible", "places"},
		Pins: cognition.Pins{In: []cognition.Pin{
			cognition.DataPin("project", "Project", "string", "The writing project's page id"),
			{ID: "map", Name: "Map", Type: "string", Optional: true, Description: "The map to draw again or put places on; a new one when empty"},
			{ID: "place", Name: "Place", Type: "string", Optional: true, Description: "For a new map, the place it is a map of, by entry id; the whole world when empty"},
			{ID: "shape", Name: "Shape", Type: "string", Optional: true, Description: strings.Join(worldmap.Shapes, ", ") + "; coast when empty"},
			{ID: "seed", Name: "Seed", Type: "number", Optional: true, Description: "Another gives other land"},
			{ID: "keep", Name: "Keep", Type: "json", Optional: true, Description: "Parts to leave as they are: [{at: [x, y], radius}]"},
			{ID: "put", Name: "Put on", Type: "json", Optional: true, Description: "Places to put on the map as it is, by entry id, in place of drawing it"},
		}, Out: []cognition.Pin{
			cognition.DataPin("edits", "Edits", "json", "The changes that make it"),
			cognition.DataPin("title", "Title", "string", "What a new map is called"),
			cognition.DataPin("problem", "Problem", "string", "Why there is none; empty when there is"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			str := func(pin string) string { s, _ := cognition.Get[string](in, pin); return s }
			seed, _ := cognition.Get[float64](in, "seed")
			var keep []worldmap.Circle
			var put []string
			for pin, to := range map[string]any{"keep": &keep, "put": &put} {
				if raw, err := json.Marshal(in[pin]); err == nil {
					_ = json.Unmarshal(raw, to)
				}
			}
			none := func(why string) (cognition.Values, string, error) {
				return cognition.Values{"edits": []any{}, "title": "", "problem": why}, "", nil
			}
			shape := cmp.Or(str("shape"), worldmap.ShapeCoast)
			if !slices.Contains(worldmap.Shapes, shape) {
				return none("there is no shape " + shape)
			}
			d := deps()
			s, err := storyOf(x.ServiceArgs, d, "", str("project"), "")
			if err != nil {
				return nil, "", err
			}
			if s == nil {
				return none("there is no such story")
			}
			m := Map{Place: str("place"), World: fold(nil)}
			if id := str("map"); id != "" {
				list, err := readMaps(x.ServiceArgs, d, s, id)
				if err != nil {
					return nil, "", err
				}
				at := slices.IndexFunc(list, func(m Map) bool { return m.ID == id })
				if at < 0 {
					return none("there is no such map")
				}
				m = list[at]
			}
			title := s.Title
			if m.Place != "" {
				if at, is := s.entry[m.Place]; !is || s.View.Entries[at].Type != typePlace {
					return none("there is no such place")
				}
				title = s.ref(m.Place).Title
			}
			var edits []worldmap.Edit
			if len(put) > 0 {
				places := s.places()
				var sites []worldmap.Site
				for _, id := range put {
					p, is := places[id]
					if _, has := m.World.Places[id]; is && !has && len(sites) < mostEdits {
						sites = append(sites, worldmap.Site{ID: id, Want: p.want})
					}
				}
				if len(sites) == 0 {
					return none("they are on it already")
				}
				at := m.World.Settle(sites, s.believed(m.World), uint32(int64(seed)))
				for _, x := range sites {
					p := at[x.ID]
					edits = append(edits, worldmap.Edit{Kind: worldmap.EditPlace, Of: []string{x.ID}, At: &p})
				}
			} else {
				edits = worldmap.Draw(s.drawing(m, shape, uint32(int64(seed)), keep))
			}
			out, err := asJSON(edits)
			return cognition.Values{"edits": out, "title": title, "problem": ""}, "", err
		},
	})
}
