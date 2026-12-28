package textnodes

import (
	"encoding/json"
	"fmt"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/text"
)

// RewordID is the Reword node (forge 97c-2).
const RewordID = "text.reword"

func contributeReword(reg *extensions.Registry) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: RewordID, Source: source, Order: 473}, Title: "Reword", Category: "Text",
		Description: "Says one sentence of a Markdown text another way: Rewording {headingPath, before, after} changes before to after, adds after to the end of its section when before is empty, and removes before when after is empty. The sentence is found only as it is written, so one somebody else changed meanwhile is not found and the text is left as it is. Gives the new text, the same as one edit for Edit text together, and the rewording that takes it back.",
		Example:     "Reword a requirements board when a person uses a change to one of its sentences, keeping Undo to take it back",
		Tags:        []string{"markdown", "sentence", "replace", "requirement", "undo", "text"},
		Sample:      cognition.Values{"found": true, "text": "- A card shows a priority only when it has one.", "edits": []any{map[string]any{"start": 2, "end": 28, "find": "A card shows its priority.", "replace": "A card shows a priority only when it has one."}}, "undo": map[string]any{"headingPath": []any{}, "before": "A card shows a priority only when it has one.", "after": "A card shows its priority."}},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "text", Name: "Text", Type: "string", Optional: true, Description: "The Markdown text"},
				{ID: "rewording", Name: "Rewording", Type: "json", Optional: true, Description: "{headingPath, before, after}, or the Undo of an earlier one"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("found", "Found", "bool", "Whether the sentence, or the section to add to, was found"),
				cognition.DataPin("text", "Text", "string", "The text with it done; as it was when not found"),
				cognition.DataPin("edits", "Edits", "json", "The same as a list of one edit, {start, end, find, replace}; empty when not found"),
				cognition.DataPin("undo", "Undo", "json", "The rewording that takes it back"),
			},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			s, _ := cognition.Get[string](in, "text")
			var w text.Rewording
			raw, err := json.Marshal(in["rewording"])
			if err == nil {
				err = json.Unmarshal(raw, &w)
			}
			if err != nil {
				return nil, "", fmt.Errorf("the rewording is not {headingPath, before, after}")
			}
			r := text.Reword(s, w)
			edits := []any{}
			if r.Found {
				edits = append(edits, map[string]any{"start": r.Start, "end": r.End, "find": r.Find, "replace": r.Replace})
			}
			var undo any
			raw, _ = json.Marshal(r.Undo)
			_ = json.Unmarshal(raw, &undo)
			return cognition.Values{"found": r.Found, "text": r.Text, "edits": edits, "undo": undo}, "", nil
		},
	})
}
