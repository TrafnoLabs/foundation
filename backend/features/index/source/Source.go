// Package indexsource contributes the index's chunks to retrieval as the
// library source (documentation/ContextRetrieval.md): Volume text,
// on the Library side of the Chronicle ↔ Library dial.
package indexsource

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/fiction"
	"github.com/SgtFlame/foundation/backend/features/index/services/indexservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
)

// ID names the source in settings, round segments and feedback.
const ID = "library"

// Stores gives a tenant's store of chunks (forge 68s-1: each tenant's own).
type Stores func(ctx context.Context, tenant uint64) (indexservice.Store, error)

// Single keeps every tenant's chunks in one store (tests).
func Single(store indexservice.Store) Stores {
	return func(context.Context, uint64) (indexservice.Store, error) { return store, nil }
}

// Contribute registers the library source, searching the caller's
// tenant's store; base is the knowledge base directory holding each
// tenant's root, whose sidecars give each chunk's position, and guides says which of
// the documentation's guides a caller searches (nil: every one).
func Contribute(reg *extensions.Registry, stores Stores, base string, guides *volumeservice.Guides) {
	retrieval.Sources.Register(reg, retrieval.Source{
		Descriptor: extensions.Descriptor{ID: ID, Order: 200, Source: "index"},
		Title:      "Libraries",
		Axis:       retrieval.AxisLibrary,
		VectorSearch: func(ctx context.Context, vector []float32, k int, f retrieval.Filter) ([]retrieval.Segment, error) {
			return search(ctx, reg, stores, base, guides, k, f, func(store indexservice.Store, k int, filter indexservice.Filter) ([]indexservice.Match, error) {
				return store.VectorSearch(ctx, vector, k, filter)
			})
		},
		KeywordSearch: func(ctx context.Context, query string, k int, f retrieval.Filter) ([]retrieval.Segment, error) {
			return search(ctx, reg, stores, base, guides, k, f, func(store indexservice.Store, k int, filter indexservice.Filter) ([]indexservice.Match, error) {
				return store.KeywordSearch(ctx, query, k, filter)
			})
		},
	})
}

// search runs one search in the caller's tenant's store and, for a
// member of another tenant, in the global tenant's store narrowed to its
// global managed Volumes (forge 170j-6: the Axiom Documentation), taking
// the two rankings in turn up to k.
func search(ctx context.Context, reg *extensions.Registry, stores Stores, base string, guides *volumeservice.Guides, k int, f retrieval.Filter,
	run func(indexservice.Store, int, indexservice.Filter) ([]indexservice.Match, error)) ([]retrieval.Segment, error) {
	src, store, err := tenantOf(ctx, stores, base)
	if err != nil {
		return nil, err
	}
	except := f.ExceptVolumeIDs
	if !f.Closed {
		// What is closed to AI is not found for one (forge 81c-1)
		except = slices.Clone(except)
		for id := range volumeservice.ClosedVolumes(src.root) {
			except = append(except, id)
		}
	}
	matches, described, err := found(ctx, f, Files.All(reg), k, indexservice.Filter{VolumeIDs: f.VolumeIDs, ExceptVolumeIDs: except, ExceptPaths: f.ExceptPaths},
		func(k int, filter indexservice.Filter) ([]indexservice.Match, error) { return run(store, k, filter) })
	if err != nil {
		return nil, err
	}
	own := src.segments(matches, described)
	ids := globalIDs(ctx, base, src.tenant, f)
	if len(ids) == 0 {
		return own, nil
	}
	gstore, err := stores(ctx, features.GlobalTenantID)
	if err != nil {
		return own, nil // the documentation is extra: a failing store leaves the caller's own results
	}
	unsearched := slices.Clone(f.ExceptPaths)
	if p, _, ok := features.CallFrom(ctx); ok {
		// The guides of applications the caller has not got (forge 170j-12)
		unsearched = append(unsearched, guides.Unsearched(features.ServiceArgs{Ctx: ctx, Principal: p}, base)...)
	}
	gmatches, err := run(gstore, k, indexservice.Filter{VolumeIDs: ids, ExceptPaths: unsearched})
	if err != nil {
		return own, nil
	}
	global := source{root: kbservice.TenantRoot(base, features.GlobalTenantID), tenant: features.GlobalTenantID}.segments(gmatches, nil)
	out := make([]retrieval.Segment, 0, min(k, len(own)+len(global)))
	for i := 0; len(out) < k && (i < len(own) || i < len(global)); i++ {
		if i < len(own) {
			out = append(out, own[i])
		}
		if i < len(global) && len(out) < k {
			out = append(out, global[i])
		}
	}
	return out, nil
}

// globalIDs is the global managed Volumes the call's principal reads by
// being a member, narrowed by the filter; none for the global tenant
// itself (whose own search already holds them) or for a guest.
func globalIDs(ctx context.Context, base string, tenant uint64, f retrieval.Filter) []uint64 {
	if tenant == features.GlobalTenantID {
		return nil
	}
	if p, _, ok := features.CallFrom(ctx); ok && !volumeservice.MayReadGlobal(p) {
		return nil
	}
	var ids []uint64
	for _, id := range volumeservice.GlobalIDs(base) {
		if len(f.VolumeIDs) > 0 && !slices.Contains(f.VolumeIDs, id) {
			continue
		}
		if slices.Contains(f.ExceptVolumeIDs, id) {
			continue
		}
		ids = append(ids, id)
	}
	return ids
}

// tenantOf is the call's tenant's root and store; a call naming no
// principal is the default tenant's.
func tenantOf(ctx context.Context, stores Stores, base string) (source, indexservice.Store, error) {
	p, _, _ := features.CallFrom(ctx)
	tenant := p.TenantID
	if tenant == 0 {
		tenant = features.LocalTenantID
	}
	store, err := stores(ctx, tenant)
	return source{root: kbservice.TenantRoot(base, tenant), tenant: tenant}, store, err
}

// rounds is how often a search is run again without what may not be found.
const rounds = 5

// found runs a search for what the call's principal may find, and tells how
// the files that are a feature's own are cited. What may not be found (a
// Volume they may not read, a page in the trash) is taken out of the filter
// and the search run again, so that it never leaves the results short
// (forge 84a-1). So is what is of a work of fiction the search leaves out
// (forge 77g-8).
func found(ctx context.Context, f retrieval.Filter, owners []FileOwner, k int, filter indexservice.Filter,
	run func(int, indexservice.Filter) ([]indexservice.Match, error)) ([]indexservice.Match, map[string]Described, error) {
	p, _, ok := features.CallFrom(ctx)
	if !ok {
		matches, err := run(k, filter)
		return matches, nil, err
	}
	filter.ExceptVolumeIDs, filter.ExceptPaths = slices.Clone(filter.ExceptVolumeIDs), slices.Clone(filter.ExceptPaths)
	may := map[uint64]bool{}
	shared := map[string]bool{}
	described := map[string]Described{}
	asked := map[string]bool{}
	for round, ask := 1, k; ; round, ask = round+1, ask*4 { // asking for more each time, for a large trash
		matches, err := run(ask, filter)
		if err != nil {
			return nil, nil, err
		}
		whole := len(matches) >= ask // there may be more behind what is taken out
		var unread []uint64
		for _, m := range matches {
			if _, seen := may[m.VolumeID]; !seen {
				res := authz.Tenant(p) + "/" + authz.Resource("volume", m.VolumeID)
				may[m.VolumeID] = authz.Check(ctx, p, "volume.read", res).Allowed
				if !may[m.VolumeID] {
					unread = append(unread, m.VolumeID)
				}
			}
		}
		added := false
		if len(unread) > 0 {
			filter.ExceptVolumeIDs = append(filter.ExceptVolumeIDs, unread...)
			for _, o := range owners {
				if o.Shared == nil {
					continue
				}
				for _, file := range o.Shared(ctx, p, unread) {
					if !shared[file.Path] && slices.Contains(unread, file.VolumeID) { // never of one left out for another reason
						shared[file.Path], added = true, true
						filter.AlsoPaths = append(filter.AlsoPaths, file.Path)
					}
				}
			}
		}
		out := make([]indexservice.Match, 0, len(matches))
		var files []File
		for _, m := range matches {
			if !may[m.VolumeID] && !shared[m.Path] {
				continue
			}
			out = append(out, m)
			if !asked[m.Path] {
				asked[m.Path] = true
				files = append(files, File{VolumeID: m.VolumeID, Path: m.Path})
			}
		}
		if len(files) > 0 {
			for _, o := range owners {
				for path, d := range o.Cite(ctx, p, files) {
					w, _ := fiction.Of(f.Works, d.RecordID, d.Above)
					if w.Fiction {
						d.Fiction = w.Title
					}
					d.Hidden = d.Hidden || f.Fiction.LeavesOut(w, f.VolumeIDs) || (f.WorksUnknown && !f.Fiction.All)
					described[path] = d
					if d.Hidden {
						filter.ExceptPaths = append(filter.ExceptPaths, path)
					}
				}
			}
		}
		for _, file := range files { // what is no page
			if d, page := described[file.Path]; page && d.RecordID != "" {
				continue
			}
			w, _ := fiction.InVolume(f.Works, file.VolumeID)
			if f.Fiction.LeavesOut(w, f.VolumeIDs) {
				described[file.Path] = Described{Hidden: true}
				filter.ExceptPaths = append(filter.ExceptPaths, file.Path)
			} else if w.Fiction {
				d := described[file.Path]
				d.Fiction = w.Title
				described[file.Path] = d
			}
		}
		out = slices.DeleteFunc(out, func(m indexservice.Match) bool { return described[m.Path].Hidden })
		if round == rounds || (!added && (len(out) >= k || !whole)) {
			return out[:min(len(out), k)], described, nil
		}
	}
}

type source struct {
	root   string
	tenant uint64
}

// segments turns matches into segments, locating each chunk from its
// file's sidecar; positions are best effort. described says how the files
// that are a feature's own are cited.
func (s source) segments(matches []indexservice.Match, described map[string]Described) []retrieval.Segment {
	metas := map[string]indexservice.Meta{}
	classes := map[uint64]dataclass.Class{}
	out := make([]retrieval.Segment, 0, len(matches))
	for _, m := range matches {
		meta, ok := metas[m.Path]
		if !ok {
			meta, _ = indexservice.ReadMeta(filepath.Join(s.root, filepath.FromSlash(m.Path)))
			metas[m.Path] = meta
		}
		loc := retrieval.Location{VolumeID: m.VolumeID, Path: m.Path}
		if m.Ordinal < len(meta.Chunks) && meta.Chunks[m.Ordinal].Hash == m.Hash {
			c := meta.Chunks[m.Ordinal]
			loc.Start, loc.End, loc.StartLine, loc.EndLine, loc.Heading = c.Start, c.End, c.StartLine, c.EndLine, c.Heading
			loc.Page, loc.PageEnd, loc.Scan = c.Page, c.PageEnd, c.Scan
		}
		name := title(m.Path, loc)
		if d, ok := described[m.Path]; ok && d.RecordID != "" {
			name = headed(d.Title, loc.Heading)
			loc.Entity, loc.RecordID, loc.Link = d.Entity, d.RecordID, linkAt(d.Link, m.Text)
		}
		out = append(out, retrieval.Segment{
			SourceID: ID,
			ID:       m.Path + "#" + strconv.Itoa(m.Ordinal),
			Key:      m.Hash,
			Title:    name,
			Text:     m.Text,
			Location: loc,
			Class:    s.classOf(m.VolumeID, m.Path, classes),
			Fiction:  described[m.Path].Fiction,
		})
	}
	return out
}

// title is the file's folders and name without its extension, then its
// heading: "veritas/notes › Install". A PDF or Word file keeps its extension,
// as people know it, and a PDF is cited by its page: "legal/Lease.pdf, page 14".
func title(path string, loc retrieval.Location) string {
	dir, base := "", path
	if i := strings.LastIndex(path, "/"); i >= 0 {
		dir, base = path[:i+1], path[i+1:]
	}
	if span := loc.PageSpan(); span != "" {
		return path + ", " + span
	}
	if name, typ, ok := kbservice.SplitFile(base); ok {
		if t, _ := volumeservice.FileTypeOf(typ); !t.Upload {
			base = name
		}
	}
	return headed(dir+base, loc.Heading)
}

// headed is a file's name, then the heading a passage is under.
func headed(name, heading string) string {
	if heading == "" || heading == name {
		return name
	}
	return name + " › " + strings.ReplaceAll(heading, " > ", " › ")
}

// classOf is the data class of the Volume holding path (forge 64f-2),
// read once per Volume.
func (s source) classOf(volumeID uint64, path string, classes map[uint64]dataclass.Class) dataclass.Class {
	if c, ok := classes[volumeID]; ok {
		return c
	}
	c := volumeservice.ClassOf(s.root, filepath.Dir(filepath.Join(s.root, filepath.FromSlash(path))))
	classes[volumeID] = c
	return c
}
