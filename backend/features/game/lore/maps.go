package gamelore

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// TakeMapCall makes a game's map of one of its story's, for a person to put
// in the game (forge 394g-1).
const TakeMapCall = "game.map.take"

// StateOut is a map of the story that the game does not have.
const StateOut = "out"

// StoryMap is a map of a story as its readers get it: whatever its author
// hides from them is nowhere in it.
type StoryMap struct {
	Entry  string // its entry in the story bible
	Title  string
	Of     string // the place it is of, by its entry; "" for the world
	Mark   string
	Places map[string][2]float64 // by their entries
	Value  story.Map             // its land, lines and regions, and what it measures
}

// MapItem is a map of the story, of the game, or the one that is in both.
type MapItem struct {
	Entry string `json:"entry,omitempty"`
	Title string `json:"title"`
	Of    string `json:"of,omitempty"` // in the story
	Part  string `json:"part,omitempty"`
	// State is own, same, changed, gone or hidden as of lore, or out.
	State string `json:"state"`
	Mark  string `json:"mark,omitempty"` // the story's now
	// Places are those the story's readers see on it.
	Places []MapPlace `json:"places"`
}

type MapPlace struct {
	Entry string `json:"entry"`
	Title string `json:"title"`
	Lore  string `json:"lore,omitempty"` // the game's lore part it is
}

// mapsOf puts a game's maps beside its story's.
func mapsOf(v View, theirs []StoryMap, mine []story.Map) []MapItem {
	out := []MapItem{}
	at := map[string]Entry{}
	for _, e := range v.Entries {
		at[e.ID] = e
	}
	left := slices.Clone(mine)
	for _, s := range theirs {
		it := MapItem{Entry: s.Entry, Title: s.Title, Of: s.Of, State: StateOut, Mark: s.Mark, Places: []MapPlace{}}
		for id := range s.Places {
			if e, is := at[id]; is {
				it.Places = append(it.Places, MapPlace{Entry: id, Title: e.Title, Lore: e.Part})
			}
		}
		slices.SortFunc(it.Places, func(a, b MapPlace) int { return strings.Compare(a.Title+a.Entry, b.Title+b.Entry) })
		if i := slices.IndexFunc(left, func(m story.Map) bool { return m.Entry == s.Entry }); i >= 0 {
			m := left[i]
			left = slices.Delete(left, i, i+1)
			if it.Part, it.State = m.ID, StateChanged; m.Seen == s.Mark {
				it.State = StateSame
			}
		}
		out = append(out, it)
	}
	for _, m := range left {
		it := MapItem{Title: m.Title, Part: m.ID, State: StateGone, Places: []MapPlace{}}
		switch {
		case m.Entry == "":
			it.State = StateOwn
		case v.Story == nil || !v.Story.Read:
			it.State = StateHidden
		}
		out = append(out, it)
	}
	return out
}

// taken is the game's map as it is with the story's now: its land, its lines
// and what it measures are the story's, its places are where the story has
// them, and all else stays as the game has it.
func taken(s StoryMap, was *story.Map, lore []story.Lore) (story.Map, error) {
	of := func(entry string) string {
		i := slices.IndexFunc(lore, func(l story.Lore) bool { return l.Entry == entry && entry != "" })
		if i < 0 {
			return ""
		}
		return lore[i].ID
	}
	m := s.Value
	m.Title, m.Entry, m.Seen, m.Pins = s.Title, s.Entry, s.Mark, map[string]*story.Pin{}
	if s.Of != "" {
		if m.Of = of(s.Of); m.Of == "" {
			return m, fmt.Errorf("it is a map of a place that is not in the game: put that in the game first")
		}
	}
	if was != nil {
		m.ID, m.Title, m.Style, m.Picture, m.Journeys, m.Horse, m.Stretch = was.ID, was.Title, was.Style, was.Picture, was.Journeys, was.Horse, was.Stretch
		for id, pin := range was.Pins {
			i := slices.IndexFunc(lore, func(l story.Lore) bool { return l.ID == id })
			if i < 0 {
				continue // what it was of is no longer in the game
			}
			if _, shown := s.Places[lore[i].Entry]; shown || lore[i].Entry == "" {
				m.Pins[id] = pin
			}
		}
	} else {
		m.Journeys = true
	}
	for entry, at := range s.Places {
		if id := of(entry); id != "" {
			m.Pins[id] = &story.Pin{At: at}
		}
	}
	return m, nil
}

func contributeMaps(reg *extensions.Registry, deps func() Deps) {
	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: TakeMapCall, Source: "game"}, Title: "Take a story's map",
		Description: "Makes a game's map part of a map of the story its world is from, as the story's readers get that map: {game, branch?, entry (the map's entry in the story bible, from game.lore's maps), add?: [{id, entry}] (lore parts put in the game together with the map, by the entries they are of)}. Taken again, the land and the places are the story's as it is now, and what the game says of its map stays. Changes nothing: ends with one result event {id, value} to put in the game with game.putPart.",
		Run: func(c live.CallRun) *features.ServiceResponse {
			var a struct {
				Game, Branch, Entry string
				Add                 []struct{ ID, Entry string }
			}
			if err := json.Unmarshal(c.Args, &a); err != nil {
				return c.Fail(http.StatusBadRequest, log.Code("invalid_args").Wrap(err))
			}
			if d := authz.Check(c.Context(), c.Principal, "game.write", game.Resource(c.Principal)); !d.Allowed {
				return c.Fail(authz.Status, d.Err("game.write", game.Resource(c.Principal)))
			}
			d := deps()
			if !live.ValidToken(a.Game) || a.Branch != "" && a.Branch != live.Main && !live.ValidBranchName(a.Branch) || d.Store == nil || d.Maps == nil {
				return c.Fail(http.StatusBadRequest, log.Code("invalid_args").Errorf("there is no such game or branch"))
			}
			w, err := game.ReadGame(c.Context(), game.OnBranch(d.Store, a.Game, a.Branch), c.Principal.TenantID, a.Game)
			if err != nil {
				return c.Fail(http.StatusInternalServerError, log.Wrap(err))
			}
			var link Link
			v, linked, err := d.Store.Get(c.Context(), c.Principal.TenantID, Projector, Type+"."+a.Game)
			if err != nil {
				return c.Fail(http.StatusInternalServerError, log.Wrap(err))
			}
			if linked {
				_ = json.Unmarshal(v.Value, &link)
			}
			none := log.Code("map_not_found").Errorf("there is no such map in the story of this game, or you may not read it")
			if w == nil || link.Project == "" || d.Bible(c.ServiceArgs, link.Project).Common.Code != http.StatusOK {
				return c.Fail(http.StatusNotFound, none)
			}
			theirs, err := d.Maps(c.ServiceArgs, link.Project)
			if err != nil {
				return c.Fail(http.StatusInternalServerError, log.Wrap(err))
			}
			i := slices.IndexFunc(theirs, func(m StoryMap) bool { return m.Entry == a.Entry })
			if i < 0 {
				return c.Fail(http.StatusNotFound, none)
			}
			t := toldOf(w)
			var was *story.Map
			ids := map[string]bool{}
			for _, m := range t.maps {
				if ids[m.ID] = true; m.Entry == a.Entry {
					was = &m
				}
			}
			for _, l := range a.Add {
				if live.ValidToken(l.ID) && l.Entry != "" {
					t.lore = append(t.lore, story.Lore{ID: l.ID, Entry: l.Entry})
				}
			}
			m, err := taken(theirs[i], was, t.lore)
			if err != nil {
				return c.Fail(http.StatusConflict, log.Code("map_of_nothing").Wrap(err))
			}
			if m.ID == "" {
				base := m.Of
				if base == "" {
					base = "world"
				}
				m.ID = base
				for n := 2; ids[m.ID]; n++ {
					m.ID = base + "-" + strconv.Itoa(n)
				}
			}
			c.Emit("result", map[string]any{"id": m.ID, "value": m})
			return nil
		},
	})
}
