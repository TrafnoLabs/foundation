package game

import (
	"embed"
	"encoding/json"
	"io/fs"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// The story's package (features/game/story): its steps, dialogues,
// captions and items as files, one folder to a game. One is built in; the
// server reads what may be reached and gathered from it, and gives it to
// the browser, whose engine holds no text of its own for it.

//go:embed packages
var packageFiles embed.FS

// StoryPackageID is the Story package node.
const StoryPackageID = "game.storyPackage"

var storyPackage = loadPackage("first-hour")

func loadPackage(id string) *story.Package {
	files, err := fs.Sub(packageFiles, "packages/"+id)
	if err != nil {
		panic(err)
	}
	p, err := story.Load(files)
	if err != nil {
		panic("game: packages/" + id + "/" + err.Error())
	}
	return p
}

func contributePackage(reg *extensions.Registry) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "game.package", Source: source}, Title: "The story's package",
		Description: "What the story game is made of, each by id: {id, title, description, format, lines: {<id>: {title, main?, steps (in order)}}, steps: {<id>: {title, how, ready? (when it can be reached; else once the one before it was), gives?, spends? ({<item>: n}, the first time), says?}}, scenes: {<id>: {kind: captions {lines, every (seconds), step (reached after the last)} or texts {texts: {<name>: text}}, when?}}, items: {<id>: {title, note?, color?, gathered?: {at, order}}}, dialogues}. ready and when read done.<step>, items.<item>, told, day, hour, night, dark, greater and lesser (how much of each moon is lit). It does not change while the server runs.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Action:      "game.read",
		Run: func(f live.Feed) error {
			f.Snapshot(storyPackage, live.Position{})
			<-f.Context().Done()
			return nil
		},
	})
	steps, items := plainList(storyPackage.StepIDs()), plainList(storyPackage.GatheredItems())
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: StoryPackageID, Source: source, Order: 980}, Title: "Story package", Category: "Game",
		Description: "The steps a player may reach in the story and the items they may gather, from the story's package: for a command that takes only those, such as saving a player's place.",
		Example:     "Story package, its steps into the expression that refuses a step the story does not have",
		Tags:        []string{"game", "story", "steps", "items"},
		Sample:      cognition.Values{"steps": steps, "items": items},
		Pins: cognition.Pins{Out: []cognition.Pin{
			cognition.DataPin("steps", "Steps", "json", "The steps' ids, the main line's in order and then the other lines'"),
			cognition.DataPin("items", "Items", "json", "The ids of the items that can be gathered"),
		}},
		Run: func(*cognition.Exec, cognition.Values) (cognition.Values, string, error) {
			return cognition.Values{"steps": steps, "items": items}, "", nil
		},
	})
}

func plainList(ids []string) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = id
	}
	return out
}
