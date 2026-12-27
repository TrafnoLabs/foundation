package volumeservice

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
)

// Managed Volumes (forge 170j-6, documentation/MultiTenant.md › Changed
// in forge 170j-6) are read-only to everyone, as repository mirrors are,
// and written only by a deploy, which makes the Volume hold exactly the
// files it is given. The first is the Axiom Documentation, deployed into
// the global tenant.

// ManagedFolder is the folder of a tenant's root holding its managed
// Volumes.
const ManagedFolder = "managed"

// MaxManagedFile and MaxManagedFiles bound one deploy.
const (
	MaxManagedFile  = 2 << 20
	MaxManagedFiles = 2000
)

// ManagedFile is one file of a deploy: its path in the Volume (a markdown
// file, .md) and its text.
type ManagedFile struct {
	Path string
	Text string
}

// Deploy is what a deploy makes of a managed Volume.
type Deploy struct {
	Name   string // lower-case letters, digits, - and _: the Volume's folder under managed/
	Title  string
	Global bool
	Files  []ManagedFile
	// Apps names the file that documents an application, by app id (forge 170j-8).
	Apps map[string]string
	// Guides names the applications each guide is about, by its path without
	// the extension (forge 170j-12, Managed.Guides).
	Guides map[string][]string
	DryRun bool
}

// Deployed is what a deploy did (or, dry, would do), by path.
type Deployed struct {
	VolumeID  uint64
	Version   string
	Written   []string
	Removed   []string
	Unchanged []string
}

// ManagedDir is the folder of the managed Volume name in root.
func ManagedDir(root, name string) string { return filepath.Join(root, ManagedFolder, name) }

// ManagedVersion is the hash of a deploy's files, whatever their order.
func ManagedVersion(files []ManagedFile) string {
	sorted := append([]ManagedFile(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	h := sha256.New()
	for _, f := range sorted {
		fmt.Fprintf(h, "%d:%s\n%d:", len(f.Path), f.Path, len(f.Text))
		h.Write([]byte(f.Text))
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// CheckDeploy refuses a deploy that names no Volume or holds a path that
// cannot be kept (dotted names, folders with a '.', not markdown), a file
// twice, or too much.
func CheckDeploy(d Deploy) error {
	if !mirrorName.MatchString(d.Name) {
		return fmt.Errorf("a managed Volume's name is lower-case letters, digits, - and _: %q", d.Name)
	}
	if len(d.Files) > MaxManagedFiles {
		return fmt.Errorf("a deploy holds at most %d files, not %d", MaxManagedFiles, len(d.Files))
	}
	seen := map[string]bool{}
	for _, f := range d.Files {
		if !Mirrorable(f.Path) || !strings.HasSuffix(f.Path, ".md") || strings.Contains(f.Path, "\\") {
			return fmt.Errorf("%q cannot be deployed: a managed Volume holds markdown files (.md) in folders without '.'", f.Path)
		}
		if len(f.Text) > MaxManagedFile {
			return fmt.Errorf("%q is over %d bytes", f.Path, MaxManagedFile)
		}
		if seen[f.Path] {
			return fmt.Errorf("%q is in the deploy twice", f.Path)
		}
		seen[f.Path] = true
	}
	for app, p := range d.Apps {
		if app == "" || !seen[p] {
			return fmt.Errorf("the documentation of the app %q is %q, which is not in the deploy", app, p)
		}
	}
	for guide, apps := range d.Guides {
		if !seen[guide+".md"] || len(apps) == 0 {
			return fmt.Errorf("the guide %q is about %q, but is not in the deploy, or is about no application", guide, apps)
		}
	}
	return nil
}

// DeployManaged makes the managed Volume d.Name in root hold exactly
// d.Files: changed files written atomically, unchanged ones skipped, the
// rest removed with their index sidecars, each change announced on events
// so the index follows. The caller checks access. Rerunning it changes
// nothing; a folder there that is no managed Volume of that name is
// refused.
func DeployManaged(root string, events FileEvents, d Deploy) (Deployed, error) {
	if err := CheckDeploy(d); err != nil {
		return Deployed{}, err
	}
	dir := ManagedDir(root, d.Name)
	out := Deployed{Version: ManagedVersion(d.Files)}
	marker, err := ReadMarker(dir)
	switch {
	case err == nil && (marker.Managed == nil || marker.Managed.Name != d.Name):
		return out, fmt.Errorf("the Volume %s/%s already holds something else", ManagedFolder, d.Name)
	case err == nil:
		out.VolumeID = marker.ID
	case errors.Is(err, fs.ErrNotExist):
		if _, serr := os.Stat(dir); serr == nil {
			return out, fmt.Errorf("the folder %s/%s is not a managed Volume", ManagedFolder, d.Name)
		}
		marker = Marker{ID: features.NewTSID(), Created: time.Now().UTC()}
	default:
		return out, err
	}

	keep := map[string]bool{}
	for _, f := range d.Files {
		keep[f.Path] = true
		file := filepath.Join(dir, filepath.FromSlash(f.Path))
		if old, err := os.ReadFile(file); err == nil && string(old) == f.Text {
			out.Unchanged = append(out.Unchanged, f.Path)
			continue
		}
		out.Written = append(out.Written, f.Path)
	}
	existing, err := managedFiles(dir)
	if err != nil {
		return out, err
	}
	for _, p := range existing {
		if !keep[p] {
			out.Removed = append(out.Removed, p)
		}
	}
	sort.Strings(out.Written)
	sort.Strings(out.Removed)
	sort.Strings(out.Unchanged)
	if d.DryRun {
		return out, nil
	}

	if out.VolumeID == 0 {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return out, err
		}
		out.VolumeID = marker.ID
	}
	for _, f := range d.Files {
		if !contains(out.Written, f.Path) {
			continue
		}
		file := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := writeAtomic(file, []byte(f.Text)); err != nil {
			return out, err
		}
		if events != nil {
			events.Publish(FileEvent{Op: FileChanged, File: file})
		}
	}
	for _, p := range out.Removed {
		file := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return out, err
		}
		_ = os.Remove(sidecarOf(file))
		for parent := filepath.Dir(file); parent != dir; parent = filepath.Dir(parent) {
			if os.Remove(parent) != nil {
				break
			}
		}
		if events != nil {
			events.Publish(FileEvent{Op: FileChanged, File: file})
		}
	}
	// The marker last: a deploy cut short is finished by the next, and
	// the Volume's version is only the new one once its files are.
	shipped := ""
	if marker.Managed != nil {
		shipped = marker.Managed.Shipped
	}
	marker.Managed = &Managed{Name: d.Name, Title: d.Title, Global: d.Global, Version: out.Version,
		DeployedAt: time.Now().UTC(), Files: len(d.Files), Apps: d.Apps, Guides: d.Guides, Shipped: shipped}
	data, _ := json.MarshalIndent(marker, "", "  ")
	return out, writeAtomic(filepath.Join(dir, MarkerFile), data)
}

// ShipManaged deploys what a release carries itself (forge 170j-8) into
// base: the global tenant's root when d.Global, else tenant's. A bundle
// already shipped is left alone, so a deploy made by hand since stays until
// a release carries something else. It reports whether it deployed.
func ShipManaged(base string, tenant uint64, events FileEvents, d Deploy, class dataclass.Class) (bool, error) {
	if d.Global {
		tenant = features.GlobalTenantID
	}
	root := kbservice.TenantRoot(base, tenant)
	stamp, err := json.Marshal([]any{ManagedVersion(d.Files), d.Title, d.Global, d.Apps, d.Guides, class})
	if err != nil {
		return false, err
	}
	sum := sha256.Sum256(stamp)
	shipped := hex.EncodeToString(sum[:8])
	if m, ok := ManagedOf(root, d.Name); ok && m.Managed.Shipped == shipped {
		return false, nil
	}
	d.DryRun = false
	if _, err := DeployManaged(root, events, d); err != nil {
		return false, err
	}
	if class == dataclass.Default {
		class = ""
	}
	marker, err := ReadMarker(ManagedDir(root, d.Name))
	if err != nil {
		return false, err
	}
	marker.Class, marker.Managed.Shipped = class, shipped
	data, _ := json.MarshalIndent(marker, "", "  ")
	return true, writeAtomic(filepath.Join(ManagedDir(root, d.Name), MarkerFile), data)
}

// RetireManaged removes a managed Volume a release put in place and no
// longer carries, its files announced as gone so the index forgets them.
// One made by a deploy alone is kept. It reports whether it removed one.
func RetireManaged(base string, tenant uint64, events FileEvents, name string) (bool, error) {
	root := kbservice.TenantRoot(base, tenant)
	if m, ok := ManagedOf(root, name); !ok || m.Managed.Shipped == "" {
		return false, nil
	}
	if _, err := DeployManaged(root, events, Deploy{Name: name}); err != nil {
		return false, err
	}
	return true, os.RemoveAll(ManagedDir(root, name))
}

// DocumentOf is the file that documents an application, as a path from the
// caller's root (managed/<name>/…, which Locate finds), for a caller who may
// read it: one of a managed Volume of the caller's tenant, else of a global
// one. False when no deployed Volume documents the app.
func DocumentOf(args features.ServiceArgs, base, app string) (string, bool) {
	if args.Principal.Guest {
		return "", false // guests have no workbench to open it in
	}
	own := kbservice.RootFor(base, args.Principal)
	roots := []string{own}
	if global := kbservice.TenantRoot(base, features.GlobalTenantID); global != own {
		roots = append(roots, global)
	}
	for i, root := range roots {
		entries, err := os.ReadDir(filepath.Join(root, ManagedFolder))
		if err != nil {
			continue
		}
		for _, e := range entries {
			m, ok := ManagedOf(root, e.Name())
			if !ok || m.Managed.Apps[app] == "" || (i > 0 && !m.Managed.Global) {
				continue
			}
			if May(args, root, ManagedDir(root, e.Name()), "read") {
				return ManagedFolder + "/" + e.Name() + "/" + m.Managed.Apps[app], true
			}
		}
	}
	return "", false
}

// ManagedOf reads the managed Volume name's marker in root.
func ManagedOf(root, name string) (Marker, bool) {
	marker, err := ReadMarker(ManagedDir(root, name))
	return marker, err == nil && marker.Managed != nil
}

// managedFiles lists the Volume's files, by path from its folder, leaving
// out dotted entries (its marker, the index sidecars).
func managedFiles(dir string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() && p != dir {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	return out, err
}

func writeAtomic(file string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".deploy-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), file)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

func contains(list []string, s string) bool {
	i := sort.SearchStrings(list, s)
	return i < len(list) && list[i] == s
}

// SetManagedClass sets the data class of the managed Volume name in root
// (empty is the default), rewriting its marker only when it changes.
func SetManagedClass(root, name string, class dataclass.Class) error {
	marker, ok := ManagedOf(root, name)
	if !ok {
		return fmt.Errorf("there is no managed Volume %s/%s", ManagedFolder, name)
	}
	if marker.Class == class {
		return nil
	}
	marker.Class = class
	data, _ := json.MarshalIndent(marker, "", "  ")
	return writeAtomic(filepath.Join(ManagedDir(root, name), MarkerFile), data)
}
