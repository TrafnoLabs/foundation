package recordsnodes

import (
	"encoding/json"
	"fmt"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
)

// CopyFilesID is the Copy files node (forge 7r-1).
const CopyFilesID = "records.copyFiles"

// maxCopiedFiles bounds one node's work.
const maxCopiedFiles = 50

func contributeCopyFiles(reg *extensions.Registry, deps func() data.Deps) {
	node(reg, 687, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: CopyFilesID}, Title: "Copy files",
		Kinds:       []string{livenodes.KindAction, livenodes.KindTrigger, uinodes.KindHandler},
		External:    true, // the object store, which a sandboxed run leaves alone
		Sample:      cognition.Values{"files": []any{}, "problems": []any{}},
		Description: "Copies files one record holds so that another record may hold them too: a file field takes only a file its writer uploaded, so a template's attachments are copied into the message made from it. The run's principal must read the record (its row rule included) and be able to write the entity type they go to. Set the references it gives with record.create or record.update. A file that is gone or too large is left out and named in problems.",
		Example:     "Copy files of the template's attachments for mailDraft, then Send command record.update {set: {attachments: files}}",
		Examples:    cognition.ConfigExample(CopyFilesID, `{"entity":"template","field":"attachments","to":"message"}`),
		Config:      json.RawMessage(`{"type":"object","properties":{` + entityConfig + `,"field":{"type":"string","title":"Field","description":"The field that holds them (a file, or a list of files)"},"to":{"type":"string","title":"To entity type","description":"The entity type of the record that will hold the copies"}},"required":["entity","field","to"]}`),
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("id", "ID", "string", "The id of the record that holds them"),
				cognition.DataPin("files", "Files", "json", "The files to copy: the references {id, …} as the field holds them")},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("files", "Copies", "json", "The copies' references, as a file field takes them"),
				cognition.DataPin("problems", "Problems", "json", "Why each file left out was not copied")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct{ Entity, Field, To string }
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			id, _ := cognition.Get[string](in, "id")
			list, _ := in["files"].([]any)
			var ids []string
			for _, f := range list {
				if ref, ok := f.(map[string]any); ok {
					if s, _ := ref["id"].(string); s != "" {
						ids = append(ids, s)
					}
				}
			}
			out := cognition.Values{"files": []any{}, "problems": []any{}}
			if id == "" || len(ids) == 0 {
				return out, cognition.Then, nil
			}
			if len(ids) > maxCopiedFiles {
				return nil, "", fmt.Errorf("%d files are more than the %d copied at once", len(ids), maxCopiedFiles)
			}
			copied, problems, err := data.CopyFiles(x.ServiceArgs, deps(), data.HeldBy{Entity: c.Entity, Record: id, Field: c.Field}, ids, c.To)
			if err != nil {
				return nil, "", err
			}
			files, why := make([]any, len(copied)), make([]any, len(problems))
			for i, ref := range copied {
				files[i] = plain(ref)
			}
			for i, p := range problems {
				why[i] = p
			}
			return cognition.Values{"files": files, "problems": why}, cognition.Then, nil
		},
	})
}
