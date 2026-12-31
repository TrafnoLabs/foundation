// Package docsnodes holds the nodes the docs library app's graphs use to
// reach a Volume (forge 35a-2): Create page file, Remove page file and May
// use Volume. Writing files is a side effect, so the first two run in
// function, action, agent and trigger graphs, never in a command's
// decision; May use Volume is pure, for commands and queries to keep to a
// Volume's grants.
package docsnodes

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

const source = "docs"

// The nodes' ids.
const (
	CreatePageFileID = "docs.createPageFile"
	RemovePageFileID = "docs.removePageFile"
	MayUseVolumeID   = "docs.mayUseVolume"
	VisiblePagesID   = "docs.visiblePages"
	TemplatesID      = "docs.templates"
	// Reading a page's document (forge 66e-3)
	ReadPageID = "docs.readPage"
	// Versions (forge 35b-4)
	SnapshotPageID   = "docs.snapshotPage"
	RemoveSnapshotID = "docs.removeSnapshot"
	CopyPageID       = "docs.copyPage"
	RestoreVersionID = "docs.restoreVersion"
	VersionDiffID    = "docs.versionDiff"
	ThinVersionsID   = "docs.thinVersions"
)

// versionKinds are where the nodes reading and writing versions' documents
// run: graphs with effects, and a page's handlers.
var versionKinds = []string{cognition.KindFunction, cognition.KindAgent, livenodes.KindAction, livenodes.KindTrigger, "ui.handler"}

var effectKinds = []string{cognition.KindFunction, cognition.KindAgent, livenodes.KindAction, livenodes.KindTrigger}

var filePin = func(id, name, description string, optional bool) cognition.Pin {
	return cognition.Pin{ID: id, Name: name, Type: "json", Optional: optional, Description: description}
}

// Contribute registers the nodes; deps returns the Volumes once made.
func Contribute(reg *extensions.Registry, deps func() docs.Deps) {
	contributeVersions(reg, deps)
	contributeFiles(reg, deps)
	contributeRead(reg, deps)
	contributeSplit(reg, deps)
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: CreatePageFileID, Source: source, Order: 1200}, Title: "Create page file", Category: "Docs",
		Description: "Makes a page's document file, pages/<page>.doc.json in a Library, as the run's principal (who needs volume.write on it): empty, or a copy of a template page's document. Run it before the page's record is made, so a page never names a file that does not exist.",
		Example:     "Create page file in the args' volume for a New id, copying the template's file, then send docs.page.add",
		Tags:        []string{"docs", "page", "volume", "file", "document"},
		Kinds:       effectKinds, Effects: true, External: true,
		Sample: cognition.Values{"file": map[string]any{"volumeId": "7340032000", "path": "pages/7340032001.doc.json"}, "problems": []any{}, "words": 0},
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("volume", "Library", "string", "The Library's id"),
				cognition.DataPin("page", "Page", "string", "The new page's id"),
				filePin("from", "From", "A template page's file {volumeId, path} to copy, read as the run's principal", true),
				{ID: "template", Name: "Built-in template", Type: "string", Optional: true, Description: "A built-in template's id (builtin:sop, builtin:meeting-notes, builtin:project-brief, builtin:policy) when from is unconnected"},
				{ID: "document", Name: "Document", Type: "json", Optional: true, Description: "A document file {format: 1, doc} or a bare ProseMirror doc (Read Word document's document) used when neither from nor template gives one"},
				{ID: "markdown", Name: "Markdown", Type: "string", Optional: true, Description: "Markdown read into the document when neither from, template nor document gives one; an empty document when nothing does"},
				filePin("parent", "Parent", "The parent page's record: who holds Member on it or an ancestor may make its subpages' files without volume.write", true),
				{ID: "written", Name: "Write bound values", Type: "bool", Optional: true, Description: "Run each bound table's and figure's binding once as the run's principal and keep its values in the file, so the page holds its numbers before anyone opens it"},
				{ID: "suggest", Name: "Suggestions", Type: "json", Optional: true, Description: "Text the page starts with as the run's suggestions, which its people accept or reject: [{section, markdown}] fills the body of the section whose top-level heading reads section, [{after, markdown}] adds blocks after the block holding that text (at the end when empty); an item that cannot be placed is left out and named in problems"},
				{ID: "suggestedBy", Name: "Suggested by", Type: "string", Optional: true, Description: "The name the suggestions show, such as Report writer; the run's person's when empty"}},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				filePin("file", "File", "The new file {volumeId, path}, for the page's file field", false),
				{ID: "problems", Name: "Problems", Type: "json", Description: "With Write bound values, the bound blocks whose binding failed and why; empty otherwise"},
				{ID: "words", Name: "Words", Type: "number", Description: "How many words the document starts with, for docs.page.add"}},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			volume, _ := cognition.Get[string](in, "volume")
			page, _ := cognition.Get[string](in, "page")
			template, _ := cognition.Get[string](in, "template")
			markdown, _ := cognition.Get[string](in, "markdown")
			d := deps()
			var content []byte
			if from, ok := fileOf(in["from"]); ok {
				raw, err := d.ReadPageFile(x.ServiceArgs, from)
				if err != nil {
					return nil, "", err
				}
				content = raw
			} else if template != "" {
				_, raw, ok := docs.BuiltinTemplate(template)
				if !ok {
					return nil, "", fmt.Errorf("there is no built-in template %q", template)
				}
				content = raw
			} else if doc := in["document"]; doc != nil && !isEmpty(doc) {
				raw, err := json.Marshal(doc)
				if err != nil {
					return nil, "", err
				}
				if content, err = prosemirror.Envelope(raw); err != nil {
					return nil, "", fmt.Errorf("the document is not a document file: %v", err)
				}
			} else if markdown != "" {
				content = docs.MarkdownDocument(markdown)
			}
			var problems []string
			if written, _ := cognition.Get[bool](in, "written"); written && content != nil {
				if doc, err := prosemirror.Parse(content); err == nil {
					doc, problems = docs.WriteBound(x.ServiceArgs, d.Records, doc)
					if raw, err := json.Marshal(prosemirror.File{Format: prosemirror.Format, Doc: doc}); err == nil {
						content = raw
					}
				}
			}
			if items := suggestionsOf(in["suggest"]); len(items) > 0 && content != nil {
				if doc, err := prosemirror.Parse(content); err == nil {
					name, _ := cognition.Get[string](in, "suggestedBy")
					by := suggestedBy(x, d, name, page)
					for i, it := range items {
						blocks := prosemirror.SuggestedBlocks(it.Markdown, by.Edit(i))
						if len(blocks) == 0 {
							continue
						}
						next, err := prosemirror.Suggest(doc, []prosemirror.SuggestEdit{{Section: it.Section, After: it.After, Blocks: blocks}}, by.Edit(i))
						if err != nil {
							problems = append(problems, fmt.Sprintf("suggestion %d: %v", i+1, err))
							continue
						}
						doc = next
					}
					if raw, err := json.Marshal(prosemirror.File{Format: prosemirror.Format, Doc: doc}); err == nil {
						content = raw
					}
				}
			}
			if problems == nil {
				problems = []string{}
			}
			args := x.ServiceArgs
			// A Member of the parent page makes its subpage's file as the docs
			// service: the page command still decides whether the page is added
			if parent := recordOf(in["parent"]); parent != nil && !docs.MayUse(x.Context(), x.Principal, volume, "write") &&
				docs.MayPage(x.Context(), x.Principal, volume, parent, "write") {
				args = features.ServiceArgs{Ctx: x.Context(), Principal: features.ServicePrincipalFor(x.Principal.TenantID, "docs"), Meta: x.Meta}
			}
			f, err := d.CreatePageFile(args, volume, page, content)
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"file": map[string]any{"volumeId": f.VolumeID, "path": f.Path}, "problems": problems, "words": wordsIn(content)}, cognition.Then, nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: RemovePageFileID, Source: source, Order: 1210}, Title: "Remove page file", Category: "Docs",
		Description: "Deletes a page's document file (pages/<page>.doc.json; no other file) for good, as the run's principal, who needs volume.write, or the docs app's own trigger (the purge of old trash); or many pages' files at once. A file already gone is no error.",
		Example:     "Remove page file of the pages trashed more than trashDays ago, given as files, then send docs.page.purge",
		Tags:        []string{"docs", "page", "volume", "file", "purge", "delete"},
		Kinds:       effectKinds, Effects: true, External: true,
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""), filePin("file", "File", "The page's file {volumeId, path}; not needed with files", true),
				filePin("files", "Files", "Many pages' files, a list of {volumeId, path}, in one node; one that is empty is passed over", true)},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, "")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			many, isMany := in["files"].([]any)
			if !isMany {
				many = []any{in["file"]}
			}
			for _, v := range many {
				if isMany && v == nil {
					continue
				}
				f, ok := fileOf(v)
				if !ok {
					return nil, "", fmt.Errorf("give the page's file {volumeId, path}")
				}
				if err := deps().RemovePageFile(x.ServiceArgs, f); err != nil {
					return nil, "", err
				}
			}
			return cognition.Values{}, cognition.Then, nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: MayUseVolumeID, Source: source, Order: 1220}, Title: "May use Library", Category: "Docs",
		Description: "Whether the run's principal may read, comment on or change a Library's pages: through volume.read or volume.write on the Library, the floor of its pages' access, or, given a page, through a page role (Member changes, Commenter comments, Guest reads) held on the page or one of its ancestors. A page command refuses without write.",
		Example:     "May use Library write on the page's Library with the page's record, then Reject when it is false",
		Tags:        []string{"docs", "volume", "access", "rbac", "permission"},
		Volatile:    true,
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.DataPin("volume", "Library", "string", "The Library's id"),
				{ID: "access", Name: "Access", Type: "string", Optional: true, Description: "read, comment or write; read when empty"},
				{ID: "page", Name: "Page", Type: "json", Optional: true, Description: "A page's record ({_id, volume, ancestors}): a page role on it or an ancestor counts too; the Library's grants alone when unconnected or empty"}},
			Out: []cognition.Pin{cognition.DataPin("allowed", "Allowed", "bool", "Whether the principal holds it"),
				cognition.DataPin("closed", "Closed to AI", "bool", "Whether the Library is closed to AI; false when no Library is given")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			volume, _ := cognition.Get[string](in, "volume")
			access, _ := cognition.Get[string](in, "access")
			if access == "" {
				access = "read"
			}
			return cognition.Values{"allowed": docs.MayPage(x.Context(), x.Principal, volume, recordOf(in["page"]), access), "closed": volume != "" && deps().VolumeClosed(x.Principal, volume)}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: VisiblePagesID, Source: source, Order: 1230}, Title: "Visible pages", Category: "Docs",
		Description: "Keeps the pages the run's principal may read: all of them with volume.read on the Library, else those with a page role (Member, Commenter or Guest) held on the page or one of its ancestors. With own, only the pages whose role is held on the page itself, the tops of what is shared with them (the Shared list).",
		Example:     "Visible pages of a level's records before Return, so a guest sees only the subpages shared with them",
		Tags:        []string{"docs", "page", "access", "sharing", "filter"},
		Volatile:    true,
		Pins: cognition.Pins{
			In: []cognition.Pin{{ID: "records", Name: "Pages", Type: "json", Description: "Page records, each with _id, volume and ancestors"},
				{ID: "volume", Name: "Library", Type: "string", Optional: true, Description: "Their Library, whose grants let every page through; each page's own when empty"},
				{ID: "own", Name: "Own", Type: "bool", Optional: true, Description: "Only pages shared with the principal themselves, not through an ancestor, and not through the Library"}},
			Out: []cognition.Pin{{ID: "records", Name: "Pages", Type: "json", Description: "The pages kept, in their order, each with access (write, comment or read)"}},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			volume, _ := cognition.Get[string](in, "volume")
			own, _ := cognition.Get[bool](in, "own")
			list, _ := in["records"].([]any)
			if list == nil {
				raw, _ := json.Marshal(in["records"])
				_ = json.Unmarshal(raw, &list)
			}
			out := []any{}
			for _, v := range list {
				page := recordOf(v)
				if page == nil {
					continue
				}
				vol := volume
				if vol == "" {
					vol = fmt.Sprint(page["volume"])
				}
				var access string
				if own {
					access = docs.SharedAccess(x.Context(), x.Principal, page)
				} else {
					access = docs.PageAccess(x.Context(), x.Principal, vol, page)
				}
				if access == "" {
					continue
				}
				kept := make(map[string]any, len(page)+1)
				for k, v := range page {
					kept[k] = v
				}
				kept["access"] = access
				out = append(out, kept)
			}
			return cognition.Values{"records": out}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: TemplatesID, Source: source, Order: 1240}, Title: "Built-in templates", Category: "Docs",
		Description: "The built-in page templates: SOP, Meeting notes, Project brief and Policy, each {id: builtin:<name>, title, icon, description}; createPage takes the id as its template.",
		Example:     "Built-in templates joined with a Library's template pages for the template gallery",
		Tags:        []string{"docs", "template", "page"},
		Pins: cognition.Pins{
			Out: []cognition.Pin{{ID: "templates", Name: "Templates", Type: "json", Description: "[{id, title, icon, description, kind}], kind a technical template's page kind"}},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			out := make([]any, 0, len(docs.Templates))
			for _, t := range docs.Templates {
				out = append(out, map[string]any{"id": t.ID, "title": t.Title, "icon": t.Icon, "description": t.Description, "kind": t.Kind, "builtin": true})
			}
			return cognition.Values{"templates": out}, "", nil
		},
	})
}

// contributeVersions registers the version nodes (forge 35b-4).
func contributeVersions(reg *extensions.Registry, deps func() docs.Deps) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: SnapshotPageID, Source: source, Order: 1250}, Title: "Snapshot page", Category: "Docs",
		Description: "Keeps a copy of a page's document as it is saved now in the tenant's file bucket, as the run's principal, who must be able to change the page (or the docs app's own trigger), and gives the copy's id and the document's hash, for a docsVersion record (docs.version.add) to name.",
		Example:     "Snapshot page when a page's hash changed and its last version is older than versionMinutes, then send docs.version.add",
		Tags:        []string{"docs", "page", "version", "history", "snapshot"},
		Kinds:       versionKinds, Effects: true, External: true,
		Sample: cognition.Values{"snapshot": "7340032100", "hash": "9f2c0d6e4a1b"},
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""), cognition.DataPin("page", "Page", "string", "The page's id")},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("snapshot", "Snapshot", "string", "The kept copy's id in the file bucket"),
				cognition.DataPin("hash", "Hash", "string", "The SHA-256 of the document file kept, in hex")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			page, _ := cognition.Get[string](in, "page")
			id, hash, err := deps().Snapshot(x.ServiceArgs, page)
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"snapshot": id, "hash": hash}, cognition.Then, nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: CopyPageID, Source: source, Order: 1255}, Title: "Copy page to a file", Category: "Docs",
		Description: "Keeps a page's document as it is now as a file for a record's file field, as the run's principal, who must be able to read the page. Suggestions nobody has accepted are left out. For something that shows a page as it was at a moment, such as a public article: later edits do not reach the copy.",
		Example:     "On Publish: Copy page to a file, then send the command that puts the file, its text and hash on the article",
		Tags:        []string{"docs", "page", "copy", "publish", "file"},
		Kinds:       []string{cognition.KindFunction, cognition.KindAgent, livenodes.KindAction, livenodes.KindTrigger, "ui.handler"}, Effects: true, External: true,
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""), cognition.DataPin("page", "Page", "string", "The page's id")},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("file", "File", "json", "The copy {id, name, size, contentType}, for a file field"),
				cognition.DataPin("title", "Title", "string", "The page's title"),
				cognition.DataPin("text", "Text", "string", "Its words, without any formatting"),
				cognition.DataPin("hash", "Hash", "string", "The page's hash when it was copied: another on the page means that it has changed since"),
				cognition.DataPin("suggestions", "Has suggestions", "bool", "Whether suggestions were left out")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			page, _ := cognition.Get[string](in, "page")
			c, err := deps().CopyPage(x.ServiceArgs, page)
			if err != nil {
				return nil, "", err
			}
			raw, _ := json.Marshal(c.File)
			var file map[string]any
			_ = json.Unmarshal(raw, &file)
			return cognition.Values{"file": file, "title": c.Title, "text": c.Text, "hash": c.Hash, "suggestions": c.Suggestions}, cognition.Then, nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: RemoveSnapshotID, Source: source, Order: 1260}, Title: "Remove snapshot", Category: "Docs",
		Description: "Deletes a version's kept copy of a page's document from the file bucket (a version thinned away), as the run's principal, who must be able to change the page, or the docs app's own trigger; one already gone is no error.",
		Example:     "Remove snapshot for each version Thin versions drops, then Delete record",
		Tags:        []string{"docs", "version", "history", "snapshot", "delete"},
		Kinds:       versionKinds, Effects: true, External: true,
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""), cognition.DataPin("page", "Page", "string", "The page's id"),
				cognition.DataPin("snapshot", "Snapshot", "string", "The copy's id, a version's snapshot")},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, "")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			page, _ := cognition.Get[string](in, "page")
			snapshot, _ := cognition.Get[string](in, "snapshot")
			if err := deps().RemoveSnapshot(x.ServiceArgs, page, snapshot); err != nil {
				return nil, "", err
			}
			return cognition.Values{}, cognition.Then, nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: RestoreVersionID, Source: source, Order: 1270}, Title: "Restore version", Category: "Docs",
		Description: "Puts a page's version back as its document, as the run's principal, who must be able to change the page: through the page's room while someone has it open, as one change everyone sees at once (later edits stay theirs), else in its file. Keep the page as it is first (Snapshot page and docs.version.add) so the restore can be undone by restoring that.",
		Example:     "On a version's Restore button: Snapshot page, send docs.version.add named Before restoring, then Restore version",
		Tags:        []string{"docs", "version", "history", "restore", "collaboration"},
		Kinds:       versionKinds, Effects: true, External: true,
		Sample: cognition.Values{"live": true},
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""), cognition.DataPin("version", "Version", "string", "The docsVersion record's id")},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("live", "Live", "bool", "Whether it went through an open room rather than the file")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			version, _ := cognition.Get[string](in, "version")
			live, err := deps().Restore(x.ServiceArgs, version)
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"live": live}, cognition.Then, nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: VersionDiffID, Source: source, Order: 1280}, Title: "Version diff", Category: "Docs",
		Description: "Compares a page's version with the page as it is saved now, as Text diff does by lines over both documents' derived Markdown (suggestions rejected), for whoever may read the page.",
		Example:     "On a version's Compare button, Version diff into the page's state, shown as removed and added lines",
		Tags:        []string{"docs", "version", "history", "diff", "compare"},
		Kinds:       versionKinds, External: true, Volatile: true,
		Sample: cognition.Values{"hunks": []any{map[string]any{"op": "replace", "before": "Old line\n", "after": "New line\n"}}, "before": "Old line\n", "after": "New line\n"},
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.DataPin("version", "Version", "string", "The docsVersion record's id")},
			Out: []cognition.Pin{{ID: "hunks", Name: "Hunks", Type: "json", Description: "The changes from the version to now, as Text diff's hunks [{op, before, after, aLines, bLines, …}]"},
				cognition.DataPin("before", "Before", "string", "The version's derived Markdown"),
				cognition.DataPin("after", "After", "string", "The page's derived Markdown now")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			version, _ := cognition.Get[string](in, "version")
			d, err := deps().Diff(x.ServiceArgs, version)
			if err != nil {
				return nil, "", err
			}
			var hunks any
			raw, _ := json.Marshal(d.Hunks)
			_ = json.Unmarshal(raw, &hunks)
			return cognition.Values{"hunks": hunks, "before": d.Before, "after": d.After}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ThinVersionsID, Source: source, Order: 1290}, Title: "Thin versions", Category: "Docs",
		Description: "The unnamed versions of a page to drop as they age: every version of the last day stays, then the newest of each hour for a week, of each day for ninety days and of each week after; named versions and the newest always stay. Pure.",
		Example:     "Thin versions over a page's versions after keeping a new one, then Remove snapshot and Delete record for each id",
		Tags:        []string{"docs", "version", "history", "retention"},
		Pins: cognition.Pins{
			In: []cognition.Pin{{ID: "versions", Name: "Versions", Type: "json", Description: "The page's versions [{_id, _createdAt (or at), name, snapshot}]"},
				cognition.DataPin("now", "Now", "string", "The time to age them from (RFC 3339)")},
			Out: []cognition.Pin{{ID: "drop", Name: "Drop", Type: "json", Description: "The versions to drop [{_id, snapshot}]"}},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			nowText, _ := cognition.Get[string](in, "now")
			now, err := time.Parse(time.RFC3339, nowText)
			if err != nil {
				now = time.Now().UTC()
			}
			var list []map[string]any
			raw, _ := json.Marshal(in["versions"])
			_ = json.Unmarshal(raw, &list)
			kept := make([]docs.Kept, 0, len(list))
			snapshots := map[string]any{}
			for _, v := range list {
				id := fmt.Sprint(v["_id"])
				when := v["at"]
				if when == nil {
					when = v["_createdAt"]
				}
				at, _ := time.Parse(time.RFC3339, fmt.Sprint(when))
				name, _ := v["name"].(string)
				kept = append(kept, docs.Kept{ID: id, At: at, Named: name != ""})
				snapshots[id] = v["snapshot"]
			}
			drop := []any{}
			for _, id := range docs.Thin(kept, now) {
				drop = append(drop, map[string]any{"_id": id, "snapshot": snapshots[id]})
			}
			return cognition.Values{"drop": drop}, "", nil
		},
	})
}

// recordOf reads a record value as a map, nil when it is none.
func recordOf(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	if v == nil {
		return nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	return m
}

// wordsIn is how many words a document file holds.
func wordsIn(content []byte) int {
	doc, err := prosemirror.Parse(content)
	if err != nil {
		return 0
	}
	return docs.Words(doc)
}

// fileOf reads a volumeFile value.
func fileOf(v any) (docs.File, bool) {
	if v == nil {
		return docs.File{}, false
	}
	raw, _ := json.Marshal(v)
	var f docs.File
	if json.Unmarshal(raw, &f) != nil || f.VolumeID == "" || f.Path == "" {
		return docs.File{}, false
	}
	return f, true
}

// isEmpty is a value an unconnected or empty pin gives.
func isEmpty(v any) bool {
	switch x := v.(type) {
	case string:
		return x == ""
	case map[string]any:
		return len(x) == 0
	}
	return false
}

// suggestion is one item of Create page file's suggest pin.
type suggestion struct {
	Section  string `json:"section"`
	After    string `json:"after"`
	Markdown string `json:"markdown"`
}

func suggestionsOf(v any) []suggestion {
	if v == nil {
		return nil
	}
	raw, _ := json.Marshal(v)
	var out []suggestion
	_ = json.Unmarshal(raw, &out)
	return out
}

// suggestedBy is whose suggestions a page made by the run starts with: the
// run's person (or agent, or app) under the name given, else their own.
func suggestedBy(x *cognition.Exec, d docs.Deps, name, page string) prosemirror.SuggestedBy {
	p := x.Principal
	by := prosemirror.SuggestedBy{Time: time.Now().UnixMilli(), ID: "made-" + page, Name: name}
	switch {
	case p.Kind == features.PrincipalAgent:
		by.Author = fmt.Sprintf("agent:%d", p.AgentID)
	case p.UserID != 0:
		by.Author = fmt.Sprint(p.UserID)
		if by.Name == "" && d.Records.Users != nil {
			if u, ok := d.Records.Users(p.TenantID, []uint64{p.UserID})[p.UserID]; ok {
				by.Name = u.DisplayName
				if by.Name == "" {
					by.Name = u.Username
				}
			}
		}
	case p.App != "":
		by.Author = "app:" + p.App
		if by.Name == "" {
			by.Name = p.App
		}
	}
	return by
}

// contributeRead registers Read page document (forge 66e-3): a page's
// document as it is now, for a graph that freezes or sends it.
func contributeRead(reg *extensions.Registry, deps func() docs.Deps) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ReadPageID, Source: source, Order: 1205}, Title: "Read page document", Category: "Docs",
		Description: "Reads a page's document as it is now, as the run's principal (who must be able to read the page): the ProseMirror doc, its Markdown, and whether it holds suggestions nobody has accepted or rejected yet. For a graph that freezes a page to send it.",
		Example:     "Read page document of the report's page, refuse when it has suggestions, then share its doc",
		Tags:        []string{"docs", "page", "document", "read", "markdown"},
		Kinds:       versionKinds, Effects: true, External: true,
		Sample: cognition.Values{"doc": map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": "Hello"}}}}}, "markdown": "Hello\n", "suggestions": false},
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				filePin("page", "Page", "The page's record ({_id, volume, file, ancestors}), as Get record gives it", false)},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				filePin("doc", "Document", "The page's ProseMirror doc", false),
				cognition.DataPin("markdown", "Markdown", "string", "The document as Markdown, its suggestions rejected"),
				cognition.DataPin("suggestions", "Has suggestions", "bool", "Whether it holds suggestions nobody has accepted or rejected")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			page := recordOf(in["page"])
			if page == nil {
				return nil, "", fmt.Errorf("give the page's record")
			}
			f, ok := fileOf(page["file"])
			if !ok {
				return nil, "", fmt.Errorf("the page has no document file")
			}
			volume, _ := page["volume"].(string)
			if !docs.MayPage(x.Context(), x.Principal, volume, page, "read") {
				return nil, "", fmt.Errorf("you may not read this page")
			}
			args := x.ServiceArgs
			if !docs.MayUse(x.Context(), x.Principal, f.VolumeID, "read") {
				// a page role reads the file as the docs service, as Create page file writes
				args = features.ServiceArgs{Ctx: x.Context(), Principal: features.ServicePrincipalFor(x.Principal.TenantID, "docs"), Meta: x.Meta}
			}
			raw, err := deps().ReadPageFile(args, f)
			if err != nil {
				return nil, "", err
			}
			doc, err := prosemirror.Parse(raw)
			if err != nil {
				return nil, "", err
			}
			plain := prosemirror.RejectSuggestions(doc)
			a, _ := json.Marshal(doc)
			b, _ := json.Marshal(plain)
			var out map[string]any
			_ = json.Unmarshal(a, &out)
			return cognition.Values{"doc": out, "markdown": prosemirror.BriefPictures(prosemirror.Markdown(plain)), "suggestions": string(a) != string(b)}, cognition.Then, nil
		},
	})
}
