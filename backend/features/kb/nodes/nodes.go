// Package kbnodes is the collaboration rooms' Cognition nodes (forge 18c):
// Edit text together changes a record's markdown field through its room,
// so everyone who has it open sees the change as they type; Restore
// document (forge 170j-7) puts a whole rich-text document in place of a
// room's, as everyone editing it sees at once.
package kbnodes

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
)

const source = "kb"

// EditID is Edit text together's node type id.
const EditID = "collab.edit"

// RestoreID is Restore document's node type id.
const RestoreID = "collab.restore"

// SettleID is Settle document's node type id.
const SettleID = "collab.settle"

// recordKind is the records' document kind (records/data.DocumentKind),
// named here so this package need not import records.
const recordKind = "record"

// Contribute registers the node; collab gives the service once it exists.
func Contribute(reg *extensions.Registry, collab func() collabservice.Service) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: EditID, Source: source, Order: 475}, Title: "Edit text together", Category: "Text",
		Description: "Changes a record's markdown field as the run's principal, who must be able to change the record: while someone has the field open in doc.markdown, the room's writer applies the edits to the shared text, so everyone sees them at once and their typing is kept; otherwise the field is saved with record.update. Each edit is {find, replace}, find occurring exactly once, or {start, end, replace}, a range of the field's saved text in characters (end exclusive, as Anchor resolve gives it), with find the text expected there. With Each, the edits that can apply do and the others are reported; without it, one that cannot apply fails them all.",
		Example:     "Apply a suggestion: Anchor resolve finds its quote in the draft, then Edit text together replaces that range with the suggested text",
		Tags:        []string{"collaboration", "edit", "markdown", "replace", "yjs", "text"},
		Kinds:       []string{livenodes.KindAction, livenodes.KindTrigger, uinodes.KindHandler, cognition.KindFunction, cognition.KindAgent},
		Effects:     true, External: true,
		Config: json.RawMessage(`{"type":"object","properties":{"entity":{"type":"string","title":"Entity","description":"The entity type; the Entity pin wins"},"field":{"type":"string","title":"Field","description":"The markdown field; the Field pin wins"},"each":{"type":"boolean","title":"Each","description":"Apply the edits that can apply and report the others"}}}`),
		Sample: cognition.Values{"applied": []any{true}, "problems": []any{""}, "live": false},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				cognition.ExecPin(cognition.Then, ""),
				{ID: "entity", Name: "Entity", Type: "string", Optional: true, Description: "The entity type, in place of its config's"},
				cognition.DataPin("id", "Record", "string", "The record's id"),
				{ID: "field", Name: "Field", Type: "string", Optional: true, Description: "The markdown field, in place of its config's"},
				cognition.DataPin("edits", "Edits", "json", "[{find, replace}] or [{start, end, find?, replace}], in order, each against the text the ones before left"),
				{ID: "each", Name: "Each", Type: "bool", Optional: true, Description: "In place of its config's"},
			},
			Out: []cognition.Pin{
				cognition.ExecPin(cognition.Then, ""), cognition.ExecPin("failed", "Failed"),
				cognition.DataPin("applied", "Applied", "json", "Per edit, whether it applied"),
				cognition.DataPin("problems", "Problems", "json", "Per edit, why it did not apply (empty when it did)"),
				cognition.DataPin("live", "Live", "bool", "Whether it went to an open room rather than straight to the field"),
				cognition.DataPin("error", "Error", "string", "Why it failed"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct {
				Entity, Field string
				Each          bool
			}
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			entity, _ := cognition.Get[string](in, "entity")
			if entity == "" {
				entity = c.Entity
			}
			field, _ := cognition.Get[string](in, "field")
			if field == "" {
				field = c.Field
			}
			id, _ := cognition.Get[string](in, "id")
			each := c.Each
			if v, ok := in["each"].(bool); ok {
				each = v
			}
			var edits []collabservice.Edit
			raw, err := json.Marshal(in["edits"])
			if err == nil {
				err = json.Unmarshal(raw, &edits)
			}
			if err != nil {
				return cognition.Values{"error": "the edits are not a list of {find, replace} or {start, end, replace}"}, "failed", nil
			}
			svc := collab()
			if svc == nil {
				return cognition.Values{"error": "text cannot be edited together here"}, "failed", nil
			}
			ref, _ := json.Marshal(map[string]string{"entity": entity, "id": id, "field": field})
			resp := svc.EditDoc(collabservice.EditDocArgs{ServiceArgs: x.ServiceArgs, Kind: recordKind, Ref: ref, Edits: edits, Each: each})
			if resp.Common.Code >= http.StatusMultipleChoices {
				return cognition.Values{"error": resp.Common.Message}, "failed", nil
			}
			applied := make([]any, len(resp.Applied))
			problems := make([]any, len(resp.Problems))
			for i := range resp.Applied {
				applied[i] = resp.Applied[i]
				problems[i] = resp.Problems[i]
			}
			return cognition.Values{"applied": applied, "problems": problems, "live": resp.Live}, cognition.Then, nil
		},
	})
	contributeRestore(reg, collab)
	contributeSettle(reg, collab)
}

// contributeSettle is Settle document (forge 97c-2): a press beside a text
// several people write in comes before the last words of it are saved.
func contributeSettle(reg *extensions.Registry, collab func() collabservice.Service) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: SettleID, Source: source, Order: 477}, Title: "Settle document", Category: "Text",
		Description: "Waits until what people wrote so far in a text they edit together is saved, so that reading the record after it gives the text as they see it. Give the entity type, the record's id and its field (markdown or rich text). Goes on at once when nobody has it open or everything is saved, and after Within seconds at the latest, with Settled false. Put it before reading a text somebody may have typed in the moment before.",
		Example:     "Build it is pressed beside the sentence somebody just typed: Settle document waits for its last words, then Get record reads the sentence",
		Examples:    cognition.ConfigExample(SettleID, `{"entity":"reqChangeText","field":"text","within":6}`),
		Tags:        []string{"collaboration", "wait", "save", "flush", "text", "yjs", "document"},
		Kinds:       []string{livenodes.KindAction, livenodes.KindTrigger, cognition.KindFunction, cognition.KindAgent},
		Effects:     true, External: true,
		Config: json.RawMessage(`{"type":"object","properties":{"entity":{"type":"string","title":"Entity","description":"The entity type"},"field":{"type":"string","title":"Field","description":"The text field"},"within":{"type":"number","title":"Within","minimum":0,"maximum":30,"default":5,"description":"How many seconds to wait at most"}},"required":["entity","field"]}`),
		Sample: cognition.Values{"settled": true},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("id", "Record", "string", "The record's id"),
			},
			Out: []cognition.Pin{
				cognition.ExecPin(cognition.Then, ""), cognition.ExecPin("failed", "Failed"),
				cognition.DataPin("settled", "Settled", "bool", "Whether everything written so far is saved"),
				cognition.DataPin("error", "Error", "string", "Why it failed"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct {
				Entity, Field string
				Within        float64
			}
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			id, _ := cognition.Get[string](in, "id")
			svc := collab()
			if svc == nil { // nothing is edited together here
				return cognition.Values{"settled": true}, cognition.Then, nil
			}
			ref, _ := json.Marshal(map[string]string{"entity": c.Entity, "id": id, "field": c.Field})
			resp := svc.SettleDoc(collabservice.SettleDocArgs{ServiceArgs: x.ServiceArgs, Kind: recordKind, Ref: ref, Within: time.Duration(c.Within * float64(time.Second))})
			if resp.Common.Code >= http.StatusMultipleChoices {
				return cognition.Values{"error": resp.Common.Message}, "failed", nil
			}
			return cognition.Values{"settled": resp.Settled}, cognition.Then, nil
		},
	})
}

func contributeRestore(reg *extensions.Registry, collab func() collabservice.Service) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: RestoreID, Source: source, Order: 476}, Title: "Restore document", Category: "Text",
		Description: "Puts a whole rich-text document in place of a collaboration room's document of a kind (Kind and Ref, as Collab.openDoc names it), as the run's principal, who must be able to change it: while someone has it open, the room's writer replaces it in one step, so everyone editing sees it at once and later typing stays theirs; otherwise the kind saves it as it saves the room. Give Document, a ProseMirror doc, or Markdown, made into one. Used to throw away unpublished changes (a Nexus lesson's working copy, kind nexusDoc, ref {lesson}) or to go back to an earlier version.",
		Example:     "Discard a lesson's changes: Get record reads the lesson, then Restore document puts its published body back in its room (kind nexusDoc, ref {lesson: id})",
		Tags:        []string{"collaboration", "restore", "discard", "rich text", "yjs", "document"},
		Kinds:       []string{livenodes.KindAction, uinodes.KindHandler, cognition.KindFunction},
		Effects:     true, External: true,
		Config: json.RawMessage(`{"type":"object","properties":{"kind":{"type":"string","title":"Kind","description":"The document kind (nexusDoc, docsPage, record); the Kind pin wins"}}}`),
		Sample: cognition.Values{"live": false},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				cognition.ExecPin(cognition.Then, ""),
				{ID: "kind", Name: "Kind", Type: "string", Optional: true, Description: "The document kind, in place of its config's"},
				cognition.DataPin("ref", "Ref", "json", "Which document of the kind, as its room is opened ({lesson: id} for a lesson's working copy)"),
				{ID: "doc", Name: "Document", Type: "json", Optional: true, Description: "The ProseMirror document to put in place, {type: doc, content}"},
				{ID: "markdown", Name: "Markdown", Type: "string", Optional: true, Description: "Markdown to put in place, when no Document is given"},
			},
			Out: []cognition.Pin{
				cognition.ExecPin(cognition.Then, ""), cognition.ExecPin("failed", "Failed"),
				cognition.DataPin("live", "Live", "bool", "Whether it went to an open room rather than straight to the document's own save"),
				cognition.DataPin("error", "Error", "string", "Why it failed"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct{ Kind string }
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			kind, _ := cognition.Get[string](in, "kind")
			if kind == "" {
				kind = c.Kind
			}
			if kind == "" {
				return cognition.Values{"error": "name the document's kind"}, "failed", nil
			}
			ref, err := json.Marshal(in["ref"])
			if err != nil || in["ref"] == nil {
				return cognition.Values{"error": "name the document with Ref"}, "failed", nil
			}
			var doc []byte
			if v := in["doc"]; v != nil {
				if doc, err = json.Marshal(v); err != nil {
					return cognition.Values{"error": "the document is not JSON"}, "failed", nil
				}
			} else {
				md, _ := cognition.Get[string](in, "markdown")
				n := prosemirror.FromMarkdown(strings.TrimSpace(md))
				doc, _ = json.Marshal(n)
			}
			svc := collab()
			if svc == nil {
				return cognition.Values{"error": "documents cannot be edited together here"}, "failed", nil
			}
			resp := svc.RestoreDoc(collabservice.RestoreDocArgs{ServiceArgs: x.ServiceArgs, Kind: kind, Ref: ref, Doc: doc})
			if resp.Common.Code >= http.StatusMultipleChoices {
				return cognition.Values{"error": resp.Common.Message}, "failed", nil
			}
			return cognition.Values{"live": resp.Live}, cognition.Then, nil
		},
	})
}
