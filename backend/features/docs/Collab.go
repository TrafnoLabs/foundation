package docs

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// DocumentKind is the collaboration rooms' kind for a docs page (forge
// 35a-3): {page}. Its room is the page's file's room, so who opens the
// file and who opens the page edit one document, and the room lets in
// whom the page lets in: the Volume's grants, or a page role on the page
// or an ancestor (Member writes; Commenter suggests (35b-3); Guest reads).
const DocumentKind = "docsPage"

// CollabDeps are what the page document kind reads.
type CollabDeps struct {
	Root    string // the knowledge base root
	Records data.Deps
}

// ContributeCollab registers the page document kind.
func ContributeCollab(reg *extensions.Registry, deps func() CollabDeps) {
	collabservice.DocumentKinds.Register(reg, collabservice.DocumentKind{
		Descriptor:  extensions.Descriptor{ID: DocumentKind, Source: "docs"},
		Description: "A docs page's document: {page}; the same room as its Library file, open to whom the page is shared with",
		Open: func(args features.ServiceArgs, ref json.RawMessage) (collabservice.Document, *features.ServiceResponse) {
			return openPage(args, deps(), ref)
		},
	})
}

type pageDoc struct {
	deps   CollabDeps
	tenant uint64
	page   string
	volume string
	file   string // absolute
}

func openPage(args features.ServiceArgs, d CollabDeps, raw json.RawMessage) (collabservice.Document, *features.ServiceResponse) {
	var ref struct{ Page string }
	if err := json.Unmarshal(raw, &ref); err != nil || !validID(ref.Page) {
		return nil, args.Fail(http.StatusBadRequest, log.Code("bad_document").Errorf("a page document is {page}"))
	}
	page, failed := readPage(args, d, ref.Page)
	if failed != nil {
		return nil, failed
	}
	volume := fmt.Sprint(page["volume"])
	dir, err := VolumeDir(d.Root, args.Principal, volume)
	if err != nil {
		return nil, args.Fail(http.StatusNotFound, log.Code("page_not_found").Errorf("there is no page %s", ref.Page))
	}
	return &pageDoc{deps: d, tenant: args.Principal.TenantID, page: ref.Page, volume: volume, file: filepath.Join(dir, PagesFolder, ref.Page+".doc.json")}, nil
}

// readPage reads a page record as the docs service, so that whether the
// caller may see it is decided by MayPage, never by its absence alone.
func readPage(args features.ServiceArgs, d CollabDeps, id string) (map[string]any, *features.ServiceResponse) {
	if d.Records.Projections == nil {
		return nil, args.Fail(http.StatusServiceUnavailable, log.Code("pages_unavailable").Errorf("pages are not available here"))
	}
	svc := features.ServiceArgs{Ctx: args.Context(), Principal: features.ServicePrincipalFor(args.Principal.TenantID, "docs")}
	r, _, err := data.Get(svc, d.Records, EntityPage, id)
	if err != nil {
		return nil, args.Fail(http.StatusInternalServerError, err)
	}
	if r == nil {
		return nil, args.Fail(http.StatusNotFound, log.Code("page_not_found").Errorf("there is no page %s", id))
	}
	page := map[string]any{}
	for k, v := range r {
		var x any
		_ = json.Unmarshal(v, &x)
		page[k] = x
	}
	return page, nil
}

func (p *pageDoc) Key() string      { return fmt.Sprintf("docsPage:%d:%s", p.tenant, p.page) }
func (p *pageDoc) Name() string     { return "page " + p.page }
func (p *pageDoc) File() string     { return p.file }
func (p *pageDoc) FileType() string { return "document" }

// Access reads the page again on every join, so a move out of a shared
// subtree or a revoked role closes the door at once.
func (p *pageDoc) Access(args features.ServiceArgs) (bool, *features.ServiceResponse) {
	if args.Principal.TenantID != p.tenant {
		return false, args.Fail(http.StatusNotFound, log.Code("page_not_found").Errorf("there is no page %s", p.page))
	}
	page, failed := readPage(args, p.deps, p.page)
	if failed != nil {
		return false, failed
	}
	switch PageAccess(args.Context(), args.Principal, p.volume, page) {
	case "write":
		return false, nil
	case "comment", "read":
		return true, nil
	}
	return false, args.Fail(authz.Status, log.Code("forbidden").Errorf("you may not open page %s", p.page))
}

// SuggestOnly lets a Commenter suggest (35b-3): the room relays their
// edits and refuses a save of theirs that is more than suggestions.
func (p *pageDoc) SuggestOnly(args features.ServiceArgs) bool {
	if args.Principal.TenantID != p.tenant {
		return false
	}
	page, failed := readPage(args, p.deps, p.page)
	return failed == nil && PageAccess(args.Context(), args.Principal, p.volume, page) == "comment"
}

// Load and Save are the file's: the room reads and writes it itself.
func (p *pageDoc) Load(features.ServiceArgs) (string, error) {
	raw, err := os.ReadFile(p.file)
	return string(raw), err
}

func (p *pageDoc) Save(features.ServiceArgs, string) error {
	return log.Code("not_saved_here").Errorf("a page's room saves its file")
}
