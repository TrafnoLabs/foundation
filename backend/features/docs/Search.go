package docs

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	indexsource "github.com/SgtFlame/foundation/backend/features/index/source"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// ContributeSearch has the library source cite passages of pages as pages
// (forge 84a-1): by their title, opening the page's tab. A page in the
// trash is not found, and one shared with someone who may not read its
// Volume is.
func ContributeSearch(reg *extensions.Registry, deps func() Deps) {
	indexsource.Files.Register(reg, indexsource.FileOwner{
		Descriptor: extensions.Descriptor{ID: "docs", Order: 100, Source: "docs"},
		Cite: func(ctx context.Context, p features.Principal, files []indexsource.File) map[string]indexsource.Described {
			return deps().describe(ctx, p, files)
		},
		Shared: func(ctx context.Context, p features.Principal, volumes []uint64) []indexsource.File {
			return deps().sharedFiles(ctx, p, volumes)
		},
	})
}

// PageLink is the workbench link that opens a page.
func PageLink(id string) string { return "workbench:docsPage/" + id }

// PageTitle is a page record's title as it is shown.
func PageTitle(page map[string]any) string {
	if t, _ := page["title"].(string); strings.TrimSpace(t) != "" {
		return strings.TrimSpace(t)
	}
	return "Untitled"
}

// PageOfPath is the page whose document a library path (relative to the
// tenant's root) is.
func PageOfPath(p string) (string, bool) {
	dir, file := path.Split(p)
	if path.Base(strings.TrimSuffix(dir, "/")) != PagesFolder {
		return "", false
	}
	return PageIDOf(PagesFolder + "/" + file)
}

// describe tells how passages of page files are cited. Who may read them
// was decided before.
func (d Deps) describe(ctx context.Context, p features.Principal, files []indexsource.File) map[string]indexsource.Described {
	byID := map[string]indexsource.File{}
	var ids []string
	for _, f := range files {
		if id, ok := PageOfPath(f.Path); ok {
			if _, twice := byID[id]; !twice {
				ids = append(ids, id)
			}
			byID[id] = f
		}
	}
	if len(ids) == 0 {
		return nil
	}
	out := map[string]indexsource.Described{}
	for _, page := range d.findPages(ctx, p, oneOf("_id", ids), []string{"title", "volume", "ancestors", "trashedAt"}) {
		id := fmt.Sprint(page["_id"])
		f, ok := byID[id]
		if !ok || fmt.Sprint(page["volume"]) != strconv.FormatUint(f.VolumeID, 10) {
			continue // a file of the same name somewhere else
		}
		out[f.Path] = indexsource.Described{Hidden: page["trashedAt"] != nil, Title: PageTitle(page), Entity: EntityPage, RecordID: id, Link: PageLink(id), Above: idsOf(page["ancestors"])}
	}
	return out
}

// sharedFiles are the files of the pages in volumes that p may read by a
// page role.
func (d Deps) sharedFiles(ctx context.Context, p features.Principal, volumes []uint64) []indexsource.File {
	// Only the pages roles are held on and those under them are read, however
	// many the Volumes hold
	held, all := authz.HeldRecords(ctx, p, EntityPage, RolesFor("read"))
	if !all && len(held) == 0 {
		return nil
	}
	ids := make([]string, len(volumes))
	for i, v := range volumes {
		ids[i] = strconv.FormatUint(v, 10)
	}
	filter := oneOf("volume", ids)
	if !all {
		under := []data.Filter{oneOf("_id", held)}
		for _, id := range held {
			raw, _ := json.Marshal(id)
			under = append(under, data.Filter{Field: "ancestors", Op: "contains", Value: raw})
		}
		filter = data.Filter{And: []data.Filter{filter, {Or: under}}}
	}
	dirs := map[string]string{}
	var out []indexsource.File
	for _, page := range d.findPages(ctx, p, filter, []string{"volume", "ancestors", "trashedAt"}) {
		volume := fmt.Sprint(page["volume"])
		if page["trashedAt"] != nil || !MayPage(ctx, p, volume, page, "read") {
			continue
		}
		dir, seen := dirs[volume]
		if !seen {
			if abs, err := VolumeDir(d.Root, p, volume); err == nil {
				if rel, err := filepath.Rel(kbservice.RootFor(d.Root, p), abs); err == nil {
					dir = filepath.ToSlash(rel)
				}
			}
			dirs[volume] = dir
		}
		if dir == "" {
			continue
		}
		id, _ := strconv.ParseUint(volume, 10, 64)
		out = append(out, indexsource.File{VolumeID: id, Path: path.Join(dir, PageFile(volume, fmt.Sprint(page["_id"])).Path)})
	}
	return out
}

func idsOf(v any) []string {
	list, _ := v.([]any)
	out := make([]string, len(list))
	for i, x := range list {
		out[i] = fmt.Sprint(x)
	}
	return out
}

func oneOf(field string, values []string) data.Filter {
	raw, _ := json.Marshal(values)
	return data.Filter{Field: field, Op: "in", Value: raw}
}

// findPages are the tenant's pages a filter matches, read as the docs service; none when they cannot be read, such as with Docs not
// installed.
func (d Deps) findPages(ctx context.Context, p features.Principal, filter data.Filter, fields []string) []map[string]any {
	if d.Records.Projections == nil {
		return nil
	}
	svc := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipalFor(p.TenantID, "docs")}
	res, err := data.Find(svc, d.Records, data.Query{Entity: EntityPage, Filter: &filter, Fields: fields})
	if err != nil {
		return nil
	}
	raw, _ := json.Marshal(res.Records)
	var out []map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}
