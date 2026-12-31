package recordsnodes

import (
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// DropFilesID is the Drop files node (forge 63c-5a).
const DropFilesID = "records.dropFiles"

func contributeDropFiles(reg *extensions.Registry, deps func() data.Deps) {
	node(reg, 682, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: DropFilesID}, Title: "Drop files",
		Kinds:       []string{livenodes.KindAction, livenodes.KindTrigger},
		Effects:     true,
		External:    true, // the object store, which a sandboxed run leaves alone
		Sample:      cognition.Values{"dropped": 1.0},
		Description: "Deletes for good files that a record of one of the running app's own entity types held and holds no more, such as a deleted call's recording. Deleting a record leaves its files in the store, so an app that keeps something private drops them when the record is deleted or lets go of them. Only files the app itself kept: one a person uploaded is refused, and so is one the record still holds. Files already gone are no error.",
		Example:     "On record changed (deleted) of crmRecording, then Drop files of the old record's sound",
		Examples:    cognition.ConfigExample(DropFilesID, `{"entity":"crmRecording"}`),
		Tags:        []string{"file", "delete", "privacy", "forget", "recording"},
		Config:      json.RawMessage(`{"type":"object","properties":{` + entityConfig + `},"required":["entity"]}`),
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("id", "ID", "string", "The record that held them, deleted or not"),
				{ID: "files", Name: "Files", Type: "json", Optional: true, Description: "A file as a file field holds it, {id, …}, or a list of them; nothing is done without any"}},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""), cognition.DataPin("dropped", "Dropped", "number", "How many were deleted")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct{ Entity string }
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			list, ok := in["files"].([]any)
			if !ok {
				list = []any{in["files"]}
			}
			var ids []string
			for _, f := range list {
				m, _ := f.(map[string]any)
				if id, _ := m["id"].(string); id != "" {
					ids = append(ids, id)
				}
			}
			n := 0
			if len(ids) > 0 {
				id, _ := cognition.Get[string](in, "id")
				var err error
				if n, err = data.DropKept(x.ServiceArgs, deps(), c.Entity, id, ids); err != nil {
					return nil, "", err
				}
			}
			return cognition.Values{"dropped": float64(n)}, cognition.Then, nil
		},
	})
}
