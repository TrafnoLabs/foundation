package game

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

// The story game's saves: a player's place in a story,
// known by its starting area. The cmd-game-reachStory blueprint emits
// reached {step, gives, spends, area, x, z} on the story's target (story.<areaId>);
// game.stories folds it per player, keyed <areaId>.<userId>, and the
// game.story query gives it back, so playing the story resumes where the
// player stopped. The steps themselves are played in the browser
// (frontend/engine/src/story); the server keeps which were reached. What
// they are, and what each gives and spends, is the story's package's
// (StoryPackage.go).

const (
	// StoryType is a story's target type on the game area, with its starting area's id as its id.
	StoryType = "story"
	// StoryLogProjector keeps a count per story, keyed story.<areaId>: the command's own state.
	StoryLogProjector = "game.storyLog"
	// StoriesProjector keeps each player's place in each story, keyed <areaId>.<userId>.
	StoriesProjector = "game.stories"
	// EventReached is a step of a story reached, or only the player's place: {step, area, x, z}.
	EventReached = "reached"
)

// StoryPlace is a player's place in one story.
type StoryPlace struct {
	Done map[string]bool `json:"done"`           // the steps reached
	Last string          `json:"last,omitempty"` // the last step reached
	Area string          `json:"area,omitempty"` // the area they were last in
	At   *[2]float64     `json:"at,omitempty"`   // where they stood in it, x and z in metres
	// What they gathered, by item, and where (so a herb is picked once)
	Items  map[string]int  `json:"items,omitempty"`
	Picked map[string]bool `json:"picked,omitempty"`
	// The character's Hum, Chill and Hunger when last saved
	Body *StoryBody `json:"body,omitempty"`
	// The story's clock when last saved
	Clock *StoryClock `json:"clock,omitempty"`
	// What the player told of a reading, one of its tells
	Told string `json:"told,omitempty"`
	// What they learned of the world
	Knows *Knows `json:"knows,omitempty"`
}

// StoryClock is the story's day (since its start) and hour.
type StoryClock struct {
	Day  int     `json:"day"`
	Hour float64 `json:"hour"`
}

// StoryBody is the story character's Hum (the pool the sky sets), the
// Chill spending it leaves, and Hunger.
type StoryBody struct {
	Hum    float64 `json:"hum"`
	Chill  float64 `json:"chill"`
	Hunger float64 `json:"hunger"`
}

func foldStory(f live.Fold) (json.RawMessage, error) {
	p := StoryPlace{}
	if f.State != nil {
		if err := json.Unmarshal(f.State, &p); err != nil {
			return nil, err
		}
	}
	var d struct {
		Step  string      `json:"step"`
		Item  string      `json:"item"`
		Spot  string      `json:"spot"`
		Use   string      `json:"use"`
		Body  *StoryBody  `json:"body"`
		Clock *StoryClock `json:"clock"`
		Told  string      `json:"told"`
		Area  string      `json:"area"`
		X     float64     `json:"x"`
		Z     float64     `json:"z"`
		// What the step gives and spends, as the command read them from the
		// story's package (393c-2)
		Gives  map[string]int `json:"gives"`
		Spends map[string]int `json:"spends"`
		Knows  *Learned       `json:"knows"`
	}
	if err := json.Unmarshal(f.Event.Data, &d); err != nil {
		return nil, err
	}
	if p.Done == nil {
		p.Done = map[string]bool{}
	}
	// what the step gives and spends, the first time it is reached. An event
	// from before it said so gives nothing
	if d.Step != "" && !p.Done[d.Step] && len(d.Gives)+len(d.Spends) > 0 {
		if p.Items == nil {
			p.Items = map[string]int{}
		}
		for item, n := range d.Spends {
			p.Items[item] = max(0, p.Items[item]-n)
		}
		for item, n := range d.Gives {
			p.Items[item] += n
		}
	}
	if d.Told != "" {
		p.Told = d.Told
	}
	if d.Step != "" {
		p.Done[d.Step] = true
		p.Last = d.Step
	}
	if d.Item != "" {
		// Each on its own: a step may give something before anything is
		// picked, and what was picked may all be used up
		if p.Items == nil {
			p.Items = map[string]int{}
		}
		if p.Picked == nil {
			p.Picked = map[string]bool{}
		}
		if !p.Picked[d.Spot] {
			p.Items[d.Item]++
			p.Picked[d.Spot] = true
		}
	}
	if d.Use != "" && p.Items[d.Use] > 0 {
		p.Items[d.Use]--
	}
	if d.Body != nil {
		p.Body = d.Body
	}
	if d.Clock != nil {
		p.Clock = d.Clock
	}
	p.Knows = p.Knows.with(d.Knows)
	p.Area = d.Area
	p.At = &[2]float64{d.X, d.Z}
	return json.Marshal(p)
}

// StoryOn is a story's id: its starting area's, and on a branch of the
// area's game (393h-1) that of the area's draft there. So a player's place
// on a branch is one of its own, and the game itself is played on as before.
func StoryOn(area, game, branch string) string {
	return live.BranchTargetID(area, branchOf(game, branch))
}

// PlayedAreaID is the node that reads an area as a story is played in it.
const PlayedAreaID = "game.playedArea"

func contributePlayedArea(reg *extensions.Registry, deps func() Deps) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: PlayedAreaID, Source: source, Order: 981}, Title: "Played area", Category: "Game",
		Description: "An area as somebody playing a story is in it. A story is known by its starting area, or by that area on a branch of its game (<area>__b_game_<game>_<branch>), and then the area is read as the branch has it.",
		Example:     "Played area, the story the command names into it, giving where it starts and the branch played",
		Tags:        []string{"game", "story", "areas", "branches"},
		Sample:      cognition.Values{"value": map[string]any{"id": "a1", "name": "The mill", "width": 16, "depth": 12}, "exists": true, "branch": ""},
		Pins: cognition.Pins{In: []cognition.Pin{
			cognition.DataPin("story", "Story", "string", "The story's id: its starting area's, or that on a branch"),
			{ID: "area", Name: "Area", Type: "string", Optional: true, Description: "The area to read; left out or empty, the one the story starts in"},
		}, Out: []cognition.Pin{
			cognition.DataPin("value", "Value", "json", "The area; nothing when there is none, or on a branch when it is not that game's"),
			cognition.DataPin("exists", "Exists", "bool", "Whether there is such an area"),
			cognition.DataPin("branch", "Branch", "string", "The branch of the area's game that is played; empty for main"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			story, _ := cognition.Get[string](in, "story")
			area, _ := cognition.Get[string](in, "area")
			start, b := live.SplitBranchID(story)
			if area == "" {
				area = start
			}
			none := cognition.Values{"value": nil, "exists": false, "branch": b.Name}
			game, ofGame := strings.CutPrefix(b.App, ownerPrefix)
			if !live.ValidToken(area) || live.IsBranchID(area) || !b.IsMain() && (!ofGame || badBranch(b.Name) != nil) {
				return none, "", nil
			}
			store := deps().Store
			if st, ok := store.(interface {
				SettleOnce(ctx context.Context, tenant uint64, projector string, atMost time.Duration)
			}); ok {
				st.SettleOnce(x.Context(), x.Principal.TenantID, AreasProjector, 5*time.Second)
			}
			get := onBranch(store, game, b.Name).Get
			if dry := bus.DryOf(x.Context()); dry != nil && b.IsMain() {
				get = dry.Get // a sandboxed run's own events over the projection
			}
			v, ok, err := get(x.Context(), x.Principal.TenantID, AreasProjector, AreaType+"."+area)
			if err != nil {
				return nil, "", err
			}
			if !ok || v.Value == nil || live.IsRemoved(v.Value) || !b.IsMain() && !ownsPart(game, live.Target{Type: AreaType}, v.Value) {
				return none, "", nil
			}
			var value any
			if err := json.Unmarshal(v.Value, &value); err != nil {
				return nil, "", err
			}
			return cognition.Values{"value": value, "exists": true, "branch": b.Name}, "", nil
		},
	})
}

func contributeStories(reg *extensions.Registry) {
	live.Projectors.Register(reg, live.Projector{
		Descriptor: extensions.Descriptor{ID: StoryLogProjector, Source: source}, Title: "Story saves in brief",
		Description: "How many places were saved in each story, keyed story.<areaId>: {saves}",
		Area:        Area, Types: []string{StoryType},
		Fold: func(f live.Fold) (json.RawMessage, error) {
			var s struct {
				Saves int `json:"saves"`
			}
			if f.State != nil {
				if err := json.Unmarshal(f.State, &s); err != nil {
					return nil, err
				}
			}
			s.Saves++
			return json.Marshal(s)
		},
	})
	live.Projectors.Register(reg, live.Projector{
		Descriptor: extensions.Descriptor{ID: StoriesProjector, Source: source}, Title: "Players' places in stories",
		Description: "Each player's place in each story, keyed <areaId>.<userId>: {done: {<step>: true}, last, area, at: [x, z], items: {<item>: n}, picked: {<spot>: true}, body: {hum, chill, hunger}, clock: {day, hour}, told, knows}, folded from the steps they reach and the places they save",
		Area:        Area, Types: []string{StoryType},
		KeyOf: func(e live.Event) string {
			if e.UserID == 0 || e.Type != EventReached {
				return ""
			}
			return PackKey(e.Target.ID, e.UserID)
		},
		Fold: foldStory,
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "game.story", Source: source}, Title: "My place in a story",
		Description: fmt.Sprintf("The caller's place in a story known by its starting area: {done: {<step>: true}, last (the last step reached), area (the area they were last in), at: [x, z] (where they stood in it), items: {<herb>: n} and picked: {<spot>: true} (what they gathered, less what they cooked), body: {hum, chill, hunger}, clock: {day, hour}, told (what the player told somebody of a reading), knows: {lore, read, areas} (what they learned of the world, each {<id>: true}: the lore they may read of, what of it they have looked at, and the story's areas they have been in)}, then each change as they play. A step gives and spends the items its file in the story's package names, the first time it is reached (game.package {game} for an area of a game). The built-in story's steps are %v.", storyPackage.StepIDs()),
		Params:      json.RawMessage(`{"type":"object","properties":{"story":{"type":"string","description":"The story's starting area's id; <area>__b_game_<game>_<branch> for the caller's place on a branch of its game"}},"required":["story"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"story":"a123"}`)},
		Action:      "game.read",
		Resource:    func(p features.Principal, _ json.RawMessage) string { return Resource(p) },
		Model:       live.ModelMay,
		Run: live.ValueOf(StoriesProjector, func(f live.Feed) (string, error) {
			var p struct {
				Story string `json:"story"`
			}
			if err := json.Unmarshal(f.Params(), &p); err != nil || !live.ValidToken(p.Story) {
				return "", fmt.Errorf("game.story needs a story's starting area id")
			}
			return PackKey(p.Story, f.Args().Principal.UserID), nil
		}, json.RawMessage(`{"done":{}}`)),
	})
}
