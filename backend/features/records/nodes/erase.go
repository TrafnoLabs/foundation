package recordsnodes

import (
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// EraseID is the Erase deleted records node (forge 83b-1).
const EraseID = "records.eraseDeleted"

func contributeErase(reg *extensions.Registry, deps func() data.Deps) {
	node(reg, 688, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: EraseID}, Title: "Erase deleted records",
		Kinds:       []string{livenodes.KindAction, livenodes.KindTrigger},
		Effects:     true,
		External:    true, // a sandboxed run erases nothing
		Sample:      cognition.Values{"erased": 0.0},
		Description: "Removes for good every deleted record of one of the running app's own entity types: their whole history leaves the server, so nothing of what they held can be read or brought back. A deleted record otherwise stays in the history. For what a person asked to have gone, such as the lines of their bank account; delete the records first. Only the app itself runs it, for a type of its own that is not kept in a table and has no searchable fields. Running it again erases what was deleted since. With Files, every file a record ever held is deleted from the store as well, whoever uploaded it, as for somebody's contract; they otherwise stay.",
		Example:     "Erase deleted records of budgetTransaction, in the job that took a bank out of a budget",
		Examples:    cognition.ConfigExample(EraseID, `{"entity":"budgetTransaction"}`),
		Tags:        []string{"delete", "purge", "forget", "privacy", "history", "file"},
		Config:      json.RawMessage(`{"type":"object","properties":{` + entityConfig + `,"files":{"type":"boolean","title":"Files","description":"Delete the files the records held too, for good"}},"required":["entity"]}`),
		Pins: cognition.Pins{
			In:  []cognition.Pin{cognition.ExecPin(cognition.Then, "")},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""), cognition.DataPin("erased", "Erased", "number", "How many records were erased")},
		},
		Run: func(x *cognition.Exec, _ cognition.Values) (cognition.Values, string, error) {
			var c struct {
				Entity string
				Files  bool
			}
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			erase := data.EraseDeleted
			if c.Files {
				erase = data.EraseWithFiles
			}
			n, err := erase(x.ServiceArgs, deps(), c.Entity)
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"erased": float64(n)}, cognition.Then, nil
		},
	})
}
