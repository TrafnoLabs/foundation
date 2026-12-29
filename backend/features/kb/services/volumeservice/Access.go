package volumeservice

import (
	"context"
	"path/filepath"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
)

// Resource is the access path of dir: the Volume holding it
// ("tenant:1/volume:<id>"), or the knowledge base's folders outside any
// Volume ("tenant:1/kb"). Grants on a Volume cover its files and folders.
func Resource(p features.Principal, root, dir string) string {
	for ; ; dir = filepath.Dir(dir) {
		if marker, err := ReadMarker(dir); err == nil {
			return authz.Tenant(p) + "/" + authz.Resource("volume", marker.ID)
		}
		if dir == root || dir == filepath.Dir(dir) {
			return authz.Tenant(p) + "/kb"
		}
	}
}

// Check checks read or write ("read"/"write") on dir: volume.<access> inside
// a Volume, kb.<access> outside one. It fails with authz.Status.
func Check(args features.ServiceArgs, root, dir, access string) *features.ServiceResponse {
	if access == "write" {
		if marker, ok := VolumeOf(root, dir); ok && marker.Mirror != nil {
			return args.Fail(authz.Status, Log.Code("volume_read_only").Errorf("this Library mirrors a git repository: change the repository instead"))
		} else if ok && marker.Managed != nil {
			return args.Fail(authz.Status, Log.Code("volume_read_only").Errorf("this Library is managed: only a deploy changes it"))
		}
	}
	if access == "read" && readsGlobal(args.Principal, root, dir) {
		return nil
	}
	res := Resource(args.Principal, root, dir)
	action := "kb." + access
	if filepath.Base(res) != "kb" {
		action = "volume." + access
	}
	if err := authz.Check(args.Context(), args.Principal, action, res).Err(action, res); err != nil {
		return args.Fail(authz.Status, err)
	}
	return nil
}

// May tells whether the principal has access ("read"/"write") to dir,
// without failing.
func May(args features.ServiceArgs, root, dir, access string) bool {
	if access == "write" && ReadOnly(root, dir) {
		return false
	}
	if access == "read" && readsGlobal(args.Principal, root, dir) {
		return true
	}
	res := Resource(args.Principal, root, dir)
	action := "kb." + access
	if filepath.Base(res) != "kb" {
		action = "volume." + access
	}
	return authz.Check(args.Context(), args.Principal, action, res).Allowed
}

// ClassOf is the data class of what dir's Volume holds (forge 64f-2):
// dataclass.Closed when it is closed to AI (forge 81c-1). A folder outside
// every Volume is dataclass.Default.
func ClassOf(root, dir string) dataclass.Class {
	marker, _ := VolumeOf(root, dir)
	if marker.Closed {
		return dataclass.Closed
	}
	return marker.Class.Or(dataclass.Default)
}

// Hold notes on ctx's run that it read something of dir's Volume, so that
// its model calls are held to that Volume's class: refused, for one closed
// to AI (forge 81c-1). What reads a Volume's text where a graph or a tool
// may pass it on calls this beside its read.
func Hold(ctx context.Context, root, dir string) { dataclass.Note(ctx, ClassOf(root, dir)) }

// ErrClosed is what a tool answers a model that asks for something in a
// Volume closed to AI (forge 81c-1), and what a person reads when they ask
// for an AI's work on it.
var ErrClosed = dataclass.ErrClosed

// ClosedToAI tells whether dir lies in a Volume closed to AI.
func ClosedToAI(root, dir string) bool { return ClassOf(root, dir) == dataclass.Closed }

// Mirrored tells whether dir lies in a Volume that mirrors a git
// repository (forge 24e), which no person may write.
func Mirrored(root, dir string) bool {
	for ; ; dir = filepath.Dir(dir) {
		if marker, err := ReadMarker(dir); err == nil {
			return marker.Mirror != nil
		}
		if dir == root || dir == filepath.Dir(dir) {
			return false
		}
	}
}

// VolumeOf reads the marker of the Volume holding dir.
func VolumeOf(root, dir string) (Marker, bool) {
	for ; ; dir = filepath.Dir(dir) {
		if marker, err := ReadMarker(dir); err == nil {
			return marker, true
		}
		if dir == root || dir == filepath.Dir(dir) {
			return Marker{}, false
		}
	}
}

// ReadOnly tells whether dir lies in a Volume no person may write: a
// repository mirror (forge 24e) or a managed Volume (forge 170j-6).
func ReadOnly(root, dir string) bool {
	marker, ok := VolumeOf(root, dir)
	return ok && (marker.Mirror != nil || marker.Managed != nil)
}
