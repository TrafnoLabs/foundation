package game

import (
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// Dialogues: what a person says when the
// player talks to them, files of the story's package (StoryPackage.go); definitions edited by
// ops come with the dialogue editor. A dialogue is nodes of the speaker's
// text, each with the player's choices, which lead to another node or end
// the talk.
type (
	Dialogue       = story.Dialogue
	DialogueNode   = story.DialogueNode
	DialogueChoice = story.DialogueChoice
)

// DialogueOf is the dialogue of that id.
func DialogueOf(id string) (*Dialogue, bool) {
	d, ok := storyPackage.Dialogues[id]
	return d, ok
}

func contributeDialogues(reg *extensions.Registry) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "game.dialogues", Source: source}, Title: "Dialogues",
		Description: "What people say when the player talks to them, by id: {id, title, description, speaker, start, nodes: {<id>: {text, choices: [{text, next?, end?}]}}, for? and when? (the dialogue it takes the place of, and while what holds), reaches? (the step its end reaches)}. Files of the story's package (game.package); they do not change while the server runs.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Action:      "game.read",
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			f.Snapshot(storyPackage.Dialogues, live.Position{})
			<-f.Context().Done()
			return nil
		},
	})
}
