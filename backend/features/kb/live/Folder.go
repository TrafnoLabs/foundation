package kblive

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// EveryFolder is how often kb.folder looks at a folder again: a folder is on
// disk, which no stream announces, and any process may write it.
var EveryFolder = 2 * time.Second

// ContributeFolder registers kb.folder, by which a folder shown in a browser
// is listed again when it changes (forge 84b-2).
func ContributeFolder(reg *extensions.Registry, root func() string) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "kb.folder", Source: "kb"}, Title: "Changes of a folder",
		Description: "Tells when a folder of the knowledge base changes: {state}, a text that is another one whenever a folder or file in it is added, renamed, removed, written or read; empty for a folder the person may not read or that is gone. List the folder again when it changes.",
		Params:      json.RawMessage(`{"type":"object","properties":{"path":{"type":"array","items":{"type":"string"},"description":"The folders from the knowledge base root down to this one, such as [\"handbook\",\"contracts\"]; empty for the root."}},"required":["path"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"path":["handbook"]}`)},
		Model:       live.ModelNever,
		Run: func(f live.Feed) error {
			var params struct {
				Path []string `json:"path"`
			}
			if err := json.Unmarshal(f.Params(), &params); err != nil {
				return err
			}
			look := func() string { return folderState(f.Args(), root(), params.Path) }
			last := look()
			f.Snapshot(map[string]any{"state": last}, live.Position{})
			tick := time.NewTicker(EveryFolder)
			defer tick.Stop()
			for {
				select {
				case <-f.Context().Done():
					return nil
				case <-tick.C:
					if v := look(); v != last {
						last = v
						raw, _ := json.Marshal(map[string]any{"state": v})
						f.Change(live.Delta{Op: "replace", Value: raw}, live.Position{})
					}
				}
			}
		},
	})
}

// folderState names what a folder holds now, or "" when args' principal may
// not read it.
func folderState(args features.ServiceArgs, base string, folders []string) string {
	if base == "" {
		return ""
	}
	root := volumeservice.Locate(base, args.Principal, strings.Join(folders, "/"))
	path := kbservice.NewVolumePath().Folder(folders...).Root(root)
	dir, err := path.Build()
	if err != nil || !volumeservice.May(args, root, dir, "read") {
		return ""
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	sum := sha256.New()
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") && e.Name() != volumeservice.MarkerFile && !volumeservice.IsState(e.Name()) {
			continue // sidecars and files on their way, but not how reading a file stands
		}
		if e.IsDir() {
			fmt.Fprintf(sum, "%s/%t\n", e.Name(), volumeservice.IsVolume(dir+"/"+e.Name()))
		} else if info, err := e.Info(); err == nil {
			fmt.Fprintf(sum, "%s %d %d\n", e.Name(), info.Size(), info.ModTime().UnixNano())
		}
	}
	return hex.EncodeToString(sum.Sum(nil))[:16]
}
