package game

import (
	"encoding/json"
	"fmt"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// The story game's saves (forge 375 S6): a player's place in a story,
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
	// S7: what they gathered, by item, and where (so a herb is picked once)
	Items  map[string]int  `json:"items,omitempty"`
	Picked map[string]bool `json:"picked,omitempty"`
	// S8: the character's Hum, Chill and Hunger when last saved
	Body *StoryBody `json:"body,omitempty"`
	// S9: the story's clock when last saved
	Clock *StoryClock `json:"clock,omitempty"`
	// S10: what the player told of a reading, one of its tells
	Told string `json:"told,omitempty"`
}

// StoryClock is the story's day (since its start) and hour (S9).
type StoryClock struct {
	Day  int     `json:"day"`
	Hour float64 `json:"hour"`
}

// StoryBody is the story character's Hum (the pool the sky sets), the
// Chill spending it leaves, and Hunger (S8, the design's rules 2 and 3).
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
	}
	if err := json.Unmarshal(f.Event.Data, &d); err != nil {
		return nil, err
	}
	if p.Done == nil {
		p.Done = map[string]bool{}
	}
	// what the step gives and spends, the first time it is reached. An event
	// from before it said so was of the built-in story
	if step := storyPackage.Steps[d.Step]; step != nil && d.Gives == nil && d.Spends == nil {
		d.Gives, d.Spends = step.Gives, step.Spends
	}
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
	p.Area = d.Area
	p.At = &[2]float64{d.X, d.Z}
	return json.Marshal(p)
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
		Description: "Each player's place in each story, keyed <areaId>.<userId>: {done: {<step>: true}, last, area, at: [x, z], items: {<item>: n}, picked: {<spot>: true}, body: {hum, chill, hunger}, clock: {day, hour}, told}, folded from the steps they reach and the places they save",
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
		Description: fmt.Sprintf("The caller's place in a story known by its starting area: {done: {<step>: true}, last (the last step reached), area (the area they were last in), at: [x, z] (where they stood in it), items: {<herb>: n} and picked: {<spot>: true} (what they gathered, S7, less what they cooked), body: {hum, chill, hunger} (S8), clock: {day, hour} (S9), told (S10: what the player told Wenlan after his reading)}, then each change as they play. A step gives and spends the items its file in the story's package names, the first time it is reached (game.package {game} for an area of a game). The built-in story's steps are %v.", storyPackage.StepIDs()),
		Params:      json.RawMessage(`{"type":"object","properties":{"story":{"type":"string","description":"The story's starting area's id"}},"required":["story"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"story":"a123"}`)},
		Action:      "game.read",
		Resource:    func(p features.Principal, _ json.RawMessage) string { return Resource(p) },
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
