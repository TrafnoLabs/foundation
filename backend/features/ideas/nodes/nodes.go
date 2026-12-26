// Package ideasnodes is the Ideas app's graph nodes (forge 73b-3).
package ideasnodes

import (
	"encoding/json"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/ideas/imports"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
)

const source = "ideas"

// ReadListID is Read idea list.
const ReadListID = "ideas.readList"

const maxThere = 200 // names of ideas they have already, for the page

// Contribute registers the node; deps returns what reading a file needs,
// once made.
func Contribute(reg *extensions.Registry, deps func() imports.Deps) {
	none := []any{}
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ReadListID, Source: source, Order: 1450}, Title: "Read idea list", Category: "Ideas",
		Description: "Reads a list someone already keeps as ideas, by rules and without a model: each line or bullet of a pasted text, a CSV's rows, or each Markdown file of a zip the run's principal uploaded. What is set in under a line is that idea's words, a heading over a list its tag. Sorts them into those that are new and those whose title the person has, and gives each an id made from its title and the person's salt, so that the same list read twice gives the same ids. Keeps nothing.",
		Example:     "Read idea list of an import's file, then keep Rows for its person to look over",
		Tags:        []string{"ideas", "import", "list", "csv", "markdown", "zip", "bullets"},
		Kinds:       []string{cognition.KindFunction, livenodes.KindAction}, Effects: true, External: true,
		Sample: cognition.Values{"rows": none, "batches": none, "there": none, "known": 0, "more": 0, "left": none, "ok": true, "error": ""},
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				{ID: "file", Name: "File", Type: "json", Optional: true, Description: "The uploaded file, {id, name}: .csv, .tsv, .md, .txt or a .zip of Markdown and text files"},
				{ID: "text", Name: "Text", Type: "string", Optional: true, Description: "The list itself, when there is no file"},
				cognition.DataPin("salt", "Salt", "string", "A secret only its person can read, always the same for them, that their ideas' ids are made with"),
				{ID: "have", Name: "Have", Type: "json", Optional: true, Description: "The titles of the ideas they have"},
				{ID: "out", Name: "Left out", Type: "json", Optional: true, Description: "Ids of rows the person does not want"}},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("rows", "Rows", "json", "The new ideas in few words, at most 1000: [{id, title, excerpt, tags}]"),
				cognition.DataPin("batches", "Batches", "json", "The new ideas whole, a few at a time: [[{id, title, body, kind, tags, links}]]"),
				cognition.DataPin("there", "There", "json", "Titles the person has already, at most 200"),
				cognition.DataPin("known", "Known", "number", "How many they have already"),
				cognition.DataPin("more", "More", "number", "New ones past the 1000, which another import brings in"),
				cognition.DataPin("left", "Left", "json", "What was not read: [{name, why}], at most 50"),
				cognition.DataPin("ok", "OK", "bool", "Whether it could be read"),
				cognition.DataPin("error", "Error", "string", "Why not, in plain words")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			out := cognition.Values{"rows": none, "batches": none, "there": none, "known": 0, "more": 0, "left": none, "ok": false, "error": ""}
			var file struct{ ID, Name string }
			var have, leave []string
			for pin, to := range map[string]any{"file": &file, "have": &have, "out": &leave} {
				if err := into(in[pin], to); err != nil {
					return nil, "", err
				}
			}
			text, _ := cognition.Get[string](in, "text")
			salt, _ := cognition.Get[string](in, "salt")
			if salt == "" {
				out["error"] = "ideas are named with a salt of their person's"
				return out, cognition.Then, nil
			}
			read, left, err := deps().Read(x.ServiceArgs, imports.Source{File: file.ID, Name: file.Name, Text: text})
			if why, ok := imports.Refused(err); ok {
				out["error"] = why
				return out, cognition.Then, nil
			}
			if err != nil {
				return nil, "", later{err}
			}
			p := imports.Look(salt, read, left, have, leave)
			out["rows"], out["batches"], out["left"] = plain(p.Rows()), plain(p.Batches()), plain(p.Left[:min(len(p.Left), imports.MaxLeft)])
			out["there"], out["known"], out["more"], out["ok"] = plain(p.There[:min(len(p.There), maxThere)]), len(p.There), p.More, true
			if len(read) == 0 {
				out["ok"], out["error"] = false, "there was no idea in it"
				if len(p.Left) > 0 {
					out["error"] = strings.TrimSpace(p.Left[0].Name + ": " + p.Left[0].Why)
				}
			}
			return out, cognition.Then, nil
		},
	})
}

// later is a failure that may pass, such as a storage that did not answer.
type later struct{ error }

func (e later) Retryable() bool { return true }
func (e later) Unwrap() error   { return e.error }

func into(v, to any) error {
	if v == nil {
		return nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, to)
}

// plain is v as graphs hold values.
func plain(v any) any {
	raw, _ := json.Marshal(v)
	var out any
	if _ = json.Unmarshal(raw, &out); out == nil {
		return []any{}
	}
	return out
}
