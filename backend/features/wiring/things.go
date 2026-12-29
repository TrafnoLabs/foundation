package wiring

import (
	"path"
	"path/filepath"
	"strconv"
	"strings"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/dataclass/things"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// ClosedThings tells of each thing a person has open, or did something to,
// whether it is closed to AI: a Volume, folder or file by the Volume it is
// in, a memory entry by the project it belongs to, a record by its Volume,
// and an app's page by the pages its address names.
func ClosedThings(env *Env, args foundation.ServiceArgs, open []things.Thing) []bool {
	out := make([]bool, len(open))
	root := ""
	if base := env.Knowledge().Root; base != "" {
		root = kbservice.RootFor(base, args.Principal)
	}
	var refs []data.Ref
	var whose []int
	record := func(i int, entity, id string) {
		if entity != "" && id != "" {
			refs, whose = append(refs, data.Ref{Entity: entity, ID: id}), append(whose, i)
		}
	}
	for i, t := range open {
		switch t.Type {
		case "volume", "folder", "markdown", "document", "sheet", "file":
			if id, err := strconv.ParseUint(t.ID, 10, 64); t.Path == "" && t.Type == "volume" && err == nil {
				out[i] = root != "" && volumeservice.ClosedVolumes(root)[id]
				continue
			}
			at := t.Path
			if t.Type == "folder" {
				at = t.ID
			}
			at = strings.TrimSuffix(at, " (read-only)")
			out[i] = root != "" && at != "" && volumeservice.ClosedToAI(root, filepath.Join(root, filepath.FromSlash(path.Clean("/"+at))))
			// So is one of a book that is switched off in the workspace the
			// message was sent from (forge 16e-6)
			if !out[i] && at != "" && t.Type != "volume" && t.Type != "folder" {
				out[i] = chronicle.FileOff(args, 0, strings.TrimPrefix(path.Clean("/"+at), "/")) != nil
			}
		case "chronicle":
			out[i] = closedEntry(env, args, t.ID)
		case "record":
			entity, id, _ := strings.Cut(t.ID, ".")
			record(i, entity, id)
		case "appPage":
			for _, part := range strings.Split(t.ID, "/") {
				if _, err := strconv.ParseUint(part, 10, 64); err == nil {
					record(i, docs.EntityPage, part)
				}
			}
		default:
			record(i, t.Type, t.ID)
		}
	}
	for j, closed := range data.ClosedRefs(args, env.RecordDeps(), refs) {
		// A book's records, its pages among them, have its pages' ids
		if closed || chronicle.PageOff(args, refs[j].ID) != nil {
			out[whose[j]] = true
		}
	}
	return out
}

// closedEntry tells whether a memory entry is of a project closed to AI, or
// switched off in the workspace the message was sent from (forge 16e).
func closedEntry(env *Env, args foundation.ServiceArgs, id string) bool {
	n, err := strconv.ParseUint(id, 10, 64)
	if err != nil || env.Chronicle == nil {
		return false // a new entry has no id yet
	}
	r := env.Chronicle().Get(chronicleservice.GetArgs{ServiceArgs: args, ID: n})
	if r.Common.Code >= 400 {
		return r.Common.Code != 404
	}
	if chronicle.ClosedToAI(args.Context(), args.Principal.TenantID, r.Entry.Scope) {
		return true
	}
	off, err := chronicle.SwitchedOff(args)
	return err != nil || off[n]
}
