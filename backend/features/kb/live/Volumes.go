// Package kblive contributes the knowledge base's live queries: kb.volumes,
// the Volumes a person may read, which pickers (the agent editor's
// Knowledge card, forge 15a) choose from by id.
package kblive

import (
	"context"
	"encoding/json"
	"io/fs"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// Volume is one Volume as kb.volumes lists it.
type Volume struct {
	ID   string `json:"id"`   // its marker's id, as text
	Name string `json:"name"` // its folder's name
	Path string `json:"path"` // from the knowledge base root, with '/'
	// Global marks a global managed Volume (forge 170j-6), read from the
	// global tenant by every member.
	Global bool `json:"global,omitempty"`
	// Writes says the person may add files to it (forge 73d-1): never to a
	// repository's mirror or a managed Volume, whatever they hold.
	Writes bool `json:"writes,omitempty"`
}

// Global are the global managed Volumes p reads by being a member of
// another tenant (forge 170j-6), each named by its title; none for the
// global tenant's own principals, whose Readable already lists them.
func Global(base string, p features.Principal) []Volume {
	out := []Volume{}
	if p.TenantID == features.GlobalTenantID || !volumeservice.MayReadGlobal(p) {
		return out
	}
	for _, v := range volumeservice.GlobalVolumes(base) {
		name := v.Title
		if name == "" {
			name = v.Name
		}
		out = append(out, Volume{ID: strconv.FormatUint(v.ID, 10), Name: name, Path: volumeservice.ManagedFolder + "/" + v.Name, Global: true})
	}
	return out
}

// Every is how often kb.volumes looks again for Volumes made, removed or
// newly readable; a Volume is a folder on disk, which no stream announces.
var Every = 15 * time.Second

// Contribute registers kb.volumes over the knowledge base at root(), each
// tenant's own root under it.
func Contribute(reg *extensions.Registry, root func() string) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "kb.volumes", Source: "kb"}, Title: "Volumes",
		Description: "The Volumes (knowledge base folders of markdown files) the person may read by their own grants (not those a Nexus space lends them, forge 68s-3), by name, then the global managed Volumes every member reads, such as the Axiom Documentation (forge 170j-6, `global: true`): {volumes: [{id, name, path, global?, writes? (they may add files to it)}]}. Replaced whole when a Volume appears, goes or becomes readable.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			list := func() any {
				p := f.Args().Principal
				return map[string]any{"volumes": append(Readable(authz.WithoutVouchers(f.Context()), p, kbservice.RootFor(root(), p)), Global(root(), p)...)}
			}
			last := list()
			f.Snapshot(last, live.Position{})
			tick := time.NewTicker(Every)
			defer tick.Stop()
			for {
				select {
				case <-f.Context().Done():
					return nil
				case <-tick.C:
					if v := list(); !reflect.DeepEqual(v, last) {
						last = v
						raw, _ := json.Marshal(v)
						f.Change(live.Delta{Op: "replace", Value: raw}, live.Position{})
					}
				}
			}
		},
	})
}

// Readable are the Volumes under root (p's tenant's, kbservice.RootFor)
// that p may read (volume.read), by name.
func Readable(ctx context.Context, p features.Principal, root string) []Volume {
	out := []Volume{}
	if root == "" {
		return out
	}
	_ = filepath.WalkDir(root, func(dir string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if dir != root && strings.HasPrefix(d.Name(), ".") {
			return filepath.SkipDir
		}
		marker, err := volumeservice.ReadMarker(dir)
		if err != nil {
			return nil
		}
		if marker.Closed && dataclass.IsForModel(ctx) {
			return filepath.SkipDir // closed to AI (forge 77g-1)
		}
		res := authz.Tenant(p) + "/" + authz.Resource("volume", marker.ID)
		global := marker.Managed != nil && marker.Managed.Global && volumeservice.MayReadGlobal(p)
		if global || authz.Check(ctx, p, "volume.read", res).Allowed {
			out = append(out, Volume{ID: strconv.FormatUint(marker.ID, 10), Name: d.Name(), Path: volumeservice.Rel(root, dir), Writes: volumeservice.May(features.ServiceArgs{Ctx: ctx, Principal: p}, root, dir, "write")})
		}
		return filepath.SkipDir // Volumes do not nest
	})
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}
