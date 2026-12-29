// Package docstools holds the docs library app's agent tools (forge
// 35a-3): docs.search, Volumes searched for pages only, as the run's
// retrieval options say and never as the model says, and docs.read, a page
// as its derived Markdown with its blocks. Making a page is the app's own
// createPage tool (docs.createPage), which also takes Markdown.
package docstools

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/fiction"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/retrieval/services/retrievalservice"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

const source = "docs"

// The tools' names.
const (
	SearchID  = "docs.search"
	ReadID    = "docs.read"
	SuggestID = "docs.suggest"
)

// Deps are what the tools call, made after the registry.
type Deps struct {
	Root      string // the knowledge base root
	Retrieval retrievalservice.Service
	Records   data.Deps
	Collab    collabservice.Service
	// Since forge 35f-1, for docs.comment: the bus it sends comments on
	Bus func() *bus.Bus
}

// WriterID is the ✍️ Writer chat mode's id and its graph's (forge 35b-5).
const WriterID = "docsWriter"

// WriterKinds are the editors the Writer is chosen in: a Volume's
// document file and the docs app's tabs; it is offered everywhere.
var WriterKinds = []string{"richtext", "app:docs:*"}

//go:embed writer.json
var writerJSON []byte

// Contribute registers docs.search, docs.read and docs.suggest, and the
// ✍️ Writer mode, an editable built-in graph answering with docs.suggest.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	contributeWriting(reg, deps)
	contributeContinuity(reg, deps)
	contributeScience(reg)      // forge 35f-4
	contributePoetry(reg)       // forge 35f-5
	contributeBind(reg, deps)   // forge 62m-1a
	contributeKeeper(reg, deps) // forge 62m-2a
	var writer cognition.Graph
	if err := json.Unmarshal(writerJSON, &writer); err != nil {
		panic("docstools: writer.json: " + err.Error()) // embedded, so a test catches it
	}
	cognition.Graphs.Register(reg, cognition.BuiltIn{Descriptor: extensions.Descriptor{ID: WriterID, Order: 700, Source: source}, Graph: writer, Editable: true})
	conversation.Modes.Register(reg, conversation.ModeEntry{Descriptor: extensions.Descriptor{ID: WriterID, Order: 700, Source: source},
		Label: "Writer", Icon: "✍️", GraphRef: WriterID, Focus: &conversation.Focus{Kinds: WriterKinds, OfferIn: []string{"*"}},
		Purpose: "Helps write and edit the open document: drafts, rewrites, shortens, summarizes or turns text into a table, as suggestions the person accepts or rejects in place."})

	tools.Tools.Register(reg, tools.Tool{
		Descriptor:  extensions.Descriptor{ID: SearchID, Order: 1200, Source: source},
		Title:       "Search Docs pages",
		Description: "Searches Docs pages (the documents of the docs app's page trees) by meaning and keywords, in the Libraries this conversation or agent may search. Returns the best passages, each with its page id, Library and lines and a [n] to cite it by; read a whole page with docs.read.",
		Input:       json.RawMessage(`{"type":"object","properties":{"query":{"type":"string","minLength":1,"description":"What to look for, in words likely to appear in the pages"},"count":{"type":"integer","minimum":1,"maximum":20,"description":"How many passages, 6 by default"},"book":{"type":"string","description":"To look inside one book, series or other writing project the person names: its title or its page's id. Only it is searched then. Fiction is left out of every search that does not name it"}},"required":["query"]}`),
		Effect:      tools.EffectRead,
		Run: func(call tools.Call) (tools.Result, error) {
			args, err := tools.Decode[struct {
				Query string
				Count int
				Book  string
			}](call)
			if err != nil {
				return tools.Result{}, err
			}
			d := deps()
			if d.Retrieval == nil {
				return tools.Result{}, errors.New("search is not available here")
			}
			req := SearchArgs(call, args.Query, args.Count)
			req.Book = args.Book
			resp := d.Retrieval.Retrieve(req)
			if resp.Common.Code >= 300 {
				return tools.Result{}, errors.New(resp.Common.Message)
			}
			var found []retrieval.Scored
			var pages []map[string]any
			for _, s := range resp.Segments {
				page, ok := PageOf(s.Location.Path)
				if !ok {
					continue
				}
				found = append(found, s)
				pages = append(pages, map[string]any{"page": page, "volume": strconv.FormatUint(s.Location.VolumeID, 10), "title": s.Title, "startLine": s.Location.StartLine, "endLine": s.Location.EndLine, "snippet": retrieval.Snippet(s.Text, 240)})
			}
			content := map[string]any{"query": args.Query, "found": len(found), "pages": pages}
			if note := retrieval.NoteOf(resp.Notes, found); note != "" {
				content["note"] = note
			}
			return tools.Result{Content: content, Segments: found, Summary: fmt.Sprintf("Found %d passages in Docs pages", len(found))}, nil
		},
	})
	tools.Tools.Register(reg, tools.Tool{
		Descriptor:  extensions.Descriptor{ID: ReadID, Order: 1210, Source: source},
		Title:       "Read a Docs page",
		Description: "Reads a Docs page by its id: its title and its document as Markdown, with each top-level block's id, type and lines (a citation's lines name blocks); the page is a passage to cite by its [n]. The caller must be able to read the page: through its Library, or a page role on it or an ancestor.",
		Input:       json.RawMessage(`{"type":"object","properties":{"page":{"type":"string","minLength":1,"description":"The page's id, as docs.search or the docs app's queries give it"}},"required":["page"]}`),
		Effect:      tools.EffectRead,
		Run: func(call tools.Call) (tools.Result, error) {
			args, err := tools.Decode[struct{ Page string }](call)
			if err != nil {
				return tools.Result{}, err
			}
			d := deps()
			page, err := Read(call.ServiceArgs, d, args.Page)
			if err != nil {
				return tools.Result{}, err
			}
			var cited []retrieval.Scored
			if seg, ok := PageSegment(d.Root, call.Principal, page); ok { // the page as a passage to cite (forge 35e)
				if retrieval.MarkFiction(call.Context(), call.Principal.TenantID, &seg, ""); seg.Fiction != "" { // forge 77g-8
					page["fiction"] = "This is from the story “" + seg.Fiction + "”. " + fiction.Told
				}
				cited = append(cited, seg)
			}
			return tools.Result{Content: page, Segments: cited, Summary: fmt.Sprintf("Read *%s*", strings.NewReplacer("*", `\*`, "_", `\_`).Replace(fmt.Sprint(page["title"])))}, nil
		},
	})
	tools.Tools.Register(reg, tools.Tool{
		Descriptor:  extensions.Descriptor{ID: SuggestID, Order: 1220, Source: source},
		Title:       "Suggest changes to a Docs page",
		Description: "Suggests changes to a Docs page as suggestions its people see in place and accept or reject: replacements of text and new blocks (tables too). Nothing changes until someone accepts, so it never asks first. Read the page with docs.read first and copy the text to find exactly. The caller must be able to edit or comment on the page.",
		Input:       json.RawMessage(suggestInput),
		Effect:      tools.EffectWrite,
		// A suggestion changes nothing until a person accepts it
		Asks: func(json.RawMessage) bool { return false },
		Run: func(call tools.Call) (tools.Result, error) {
			args, err := tools.Decode[struct {
				Page  string
				Edits []SuggestItem
			}](call)
			if err != nil {
				return tools.Result{}, err
			}
			resp, err := Suggest(call, deps(), args.Page, args.Edits)
			if err != nil {
				return tools.Result{}, err
			}
			n := len(args.Edits)
			return tools.Result{Content: map[string]any{"page": args.Page, "suggested": n, "live": resp.Live},
				Summary: fmt.Sprintf("Suggested %d %s", n, map[bool]string{true: "change", false: "changes"}[n == 1])}, nil
		},
	})
}

// suggestInput is docs.suggest's input.
const suggestInput = `{"type":"object","properties":{
 "page":{"type":"string","minLength":1,"description":"The page's id, as docs.read, docs.search or the workbench subject gives it"},
 "edits":{"type":"array","minItems":1,"maxItems":50,"description":"The changes to suggest, in order. Each is either {find, replace}: text of one block exactly as docs.read shows it but without Markdown syntax (no ** or #), which must occur once in the page, suggested replaced by replace (empty to suggest removing it); or {after, markdown}: new blocks written in Markdown (paragraphs, headings, lists, quotes, code, tables), suggested added after the top-level block holding the text after (at the end of the page when after is empty)","items":{"type":"object","properties":{
  "find":{"type":"string","description":"Text of one block to replace, found exactly once"},
  "replace":{"type":"string","description":"What to put in its place; empty suggests removing it"},
  "after":{"type":"string","description":"Text of the block the new blocks follow; empty adds them at the end"},
  "markdown":{"type":"string","description":"The new blocks, in Markdown"}}}}},
 "required":["page","edits"]}`

// Suggest applies a docs.suggest call: the edits go into the page as the
// call's suggestions, through its room while it is open (forge 35b-5).
func Suggest(call tools.Call, d Deps, page string, edits []SuggestItem) (collabservice.SuggestDocResponse, error) {
	if d.Collab == nil {
		return collabservice.SuggestDocResponse{}, errors.New("documents cannot be edited here")
	}
	if err := openToAI(call, d, page); err != nil {
		return collabservice.SuggestDocResponse{}, err
	}
	if project, _, found, err := (docs.Deps{Root: d.Root, Records: d.Records}).WritingContext(call.ServiceArgs, page); err != nil {
		return collabservice.SuggestDocResponse{}, err
	} else if found {
		was, words := 0, 0
		for _, e := range edits {
			was += len(strings.Fields(e.Find))
			words += len(strings.Fields(e.Replace)) + len(strings.Fields(e.Markdown))
		}
		if err := project.MayAdd(was, words); err != nil {
			return collabservice.SuggestDocResponse{}, err
		}
	}
	by := SuggestedBy(call, d)
	var out []prosemirror.SuggestEdit
	for i, e := range edits {
		switch {
		case e.Markdown != "" && e.Find == "":
			blocks := prosemirror.SuggestedBlocks(e.Markdown, by.Edit(i))
			if len(blocks) == 0 {
				return collabservice.SuggestDocResponse{}, fmt.Errorf("edit %d: the markdown has no text to add", i+1)
			}
			out = append(out, prosemirror.SuggestEdit{After: e.After, Blocks: blocks})
		case e.Find != "" && e.Markdown == "" && e.After == "":
			out = append(out, prosemirror.SuggestEdit{Find: e.Find, Replace: e.Replace})
		default:
			return collabservice.SuggestDocResponse{}, fmt.Errorf("edit %d: give either find and replace, or after and markdown", i+1)
		}
	}
	ref, _ := json.Marshal(map[string]string{"page": page})
	resp := d.Collab.SuggestDoc(collabservice.SuggestDocArgs{ServiceArgs: call.ServiceArgs, Kind: docs.DocumentKind, Ref: ref, Edits: out, By: by})
	if resp.Common.Code >= 300 {
		return resp, errors.New(resp.Common.Message)
	}
	return resp, nil
}

// SuggestItem is one of docs.suggest's edits.
type SuggestItem struct {
	Find     string `json:"find"`
	Replace  string `json:"replace"`
	After    string `json:"after"`
	Markdown string `json:"markdown"`
}

// SuggestedBy is whose a call's suggestions are: the agent's own for an
// agent's run (agent:<id>, its name), else the user's; their id is the
// chat round's or the run's, so one round's suggestions are one change.
func SuggestedBy(call tools.Call, d Deps) prosemirror.SuggestedBy {
	p := call.Principal
	by := prosemirror.SuggestedBy{Time: time.Now().UnixMilli()}
	switch {
	case p.Kind == features.PrincipalAgent:
		by.Author = fmt.Sprintf("agent:%d", p.AgentID)
		if a, ok, _ := authz.FindAgent(call.Context(), p.TenantID, p.AgentID); ok {
			by.Name = a.Name
		}
	case p.UserID != 0:
		by.Author = strconv.FormatUint(p.UserID, 10)
		if d.Records.Users != nil {
			if u, ok := d.Records.Users(p.TenantID, []uint64{p.UserID})[p.UserID]; ok {
				by.Name = u.DisplayName
				if by.Name == "" {
					by.Name = u.Username
				}
			}
		}
	case p.App != "":
		by.Author, by.Name = "app:"+p.App, p.App
	}
	m := call.Meta
	switch {
	case m.RoundID != 0:
		by.ID = fmt.Sprintf("round-%d", m.RoundID)
	case m.RunID != 0:
		by.ID = fmt.Sprintf("run-%d", m.RunID)
	default:
		by.ID = strconv.FormatUint(features.NewTSID(), 10)
	}
	return by
}

// SearchArgs are docs.search's retrieval: the Volumes alone, narrowed by
// the run's options (forge 15a) and the workspace's scope (16c), never by
// the model's arguments.
func SearchArgs(call tools.Call, query string, count int) retrievalservice.RetrieveArgs {
	out := retrievalservice.RetrieveArgs{ServiceArgs: call.ServiceArgs, Query: query, TopK: count, Sources: []string{"library"}}
	if o, ok := retrieval.OptionsFrom(call.Context()); ok {
		out.LexicalSemantic, out.VolumeIDs = o.LexicalSemantic, o.VolumeIDs
		if len(o.Sources) > 0 && !slices.Contains(o.Sources, "library") {
			out.Sources = []string{"none"} // the run searches no Volumes
		}
		if o.TopK > 0 && count == 0 {
			out.TopK = o.TopK
		}
	}
	out.ExceptVolumeIDs = retrieval.ScopeFrom(call.Context()).ExceptVolumeIDs
	out.Fiction = retrieval.FictionFrom(call.Context()) // forge 77g-8
	if out.TopK == 0 {
		out.TopK = 6
	}
	// Pages are a part of what a Volume holds: ask for more, keep the pages
	out.TopK = min(out.TopK*3, 50)
	return out
}

// PageOf is the page whose document a library path (relative to the
// knowledge base root) is.
func PageOf(p string) (string, bool) { return docs.PageOfPath(p) }

// PageSegment is a page docs.read gave as one passage to cite (forge
// 35e): its derived Markdown, at its document file's lines, opening the
// page's tab (workbench:docsPage/<id>) rather than the file.
func PageSegment(root string, p features.Principal, page map[string]any) (retrieval.Scored, bool) {
	id, _ := page["page"].(string)
	text, _ := page["markdown"].(string)
	volume := fmt.Sprint(page["volume"])
	dir, err := docs.VolumeDir(root, p, volume)
	if err != nil || id == "" || strings.TrimSpace(text) == "" {
		return retrieval.Scored{}, false
	}
	rel, err := filepath.Rel(root, filepath.Join(dir, docs.PagesFolder, id+".doc.json"))
	if err != nil {
		return retrieval.Scored{}, false
	}
	rel = filepath.ToSlash(rel)
	vid, _ := strconv.ParseUint(volume, 10, 64)
	lines := strings.Count(strings.TrimRight(text, "\n"), "\n") + 1
	sum := sha256.Sum256([]byte(text))
	title := docs.PageTitle(page)
	return retrieval.Scored{Segment: retrieval.Segment{
		SourceID: "library", ID: rel + "#page", Key: hex.EncodeToString(sum[:16]), Title: title, Text: text,
		Location: retrieval.Location{VolumeID: vid, Path: rel, StartLine: 1, EndLine: lines, Entity: docs.EntityPage, RecordID: id, Link: docs.PageLink(id)},
		Class:    volumeservice.ClassOf(dir, dir),
	}, Reason: ReadID}, true
}

// Read is a page for docs.read, as args' principal may read it.
func Read(args features.ServiceArgs, d Deps, id string) (map[string]any, error) {
	page, doc, err := PageDoc(args, d, id)
	if err != nil {
		return nil, err
	}
	volume, access := fmt.Sprint(page["volume"]), fmt.Sprint(page["_access"])
	delete(page, "_access")
	derived := prosemirror.Derive(doc)
	out := map[string]any{"page": id, "title": page["title"], "volume": volume, "parent": page["parent"], "access": access,
		"markdown": prosemirror.BriefPictures(derived.Markdown), "blocks": derived.Blocks}
	if k, _ := page["docKind"].(string); k != "" { // a technical page's kind (forge 35f-2)
		out["docKind"] = k
	}
	if f, _ := page["poemForm"].(string); f != "" { // a poem's form (forge 35f-5)
		out["poemForm"] = f
	}
	return out, nil
}

// readPage is a page's record, with its access for args' principal under
// _access, and its document file, as args' principal may read them.
func readPage(args features.ServiceArgs, d Deps, id string) (map[string]any, []byte, error) {
	if d.Records.Projections == nil {
		return nil, nil, errors.New("pages are not available here")
	}
	// The record is read as the docs service, then the caller's access to
	// the page decided as every docs query decides it
	svc := features.ServiceArgs{Ctx: args.Context(), Principal: features.ServicePrincipalFor(args.Principal.TenantID, "docs")}
	r, _, err := data.Get(svc, d.Records, docs.EntityPage, id)
	if err != nil || r == nil {
		return nil, nil, fmt.Errorf("there is no page %q", id)
	}
	page := map[string]any{}
	for k, v := range r {
		var x any
		_ = json.Unmarshal(v, &x)
		page[k] = x
	}
	volume := fmt.Sprint(page["volume"])
	access := docs.PageAccess(args.Context(), args.Principal, volume, page)
	if access == "" {
		return nil, nil, fmt.Errorf("there is no page %q", id) // never says a hidden page exists
	}
	if page["trashedAt"] != nil {
		return nil, nil, fmt.Errorf("page %q is in the trash", id)
	}
	dir, err := docs.VolumeDir(d.Root, args.Principal, volume)
	if err != nil {
		return nil, nil, fmt.Errorf("the page's Library cannot be read")
	}
	if volumeservice.ClosedToAI(dir, dir) {
		return nil, nil, volumeservice.ErrClosed
	}
	if err := chronicle.PageOff(args, id); err != nil { // forge 16e-6
		return nil, nil, err
	}
	volumeservice.Hold(args.Context(), dir, dir)
	raw, err := os.ReadFile(filepath.Join(dir, docs.PagesFolder, id+".doc.json"))
	if err != nil {
		return nil, nil, fmt.Errorf("the page's document cannot be read")
	}
	page["_access"] = access
	return page, raw, nil
}

// openToAI refuses a page closed to AI (forge 81c-1), or of a book switched
// off in the workspace (forge 16e-6), for a tool that
// changes a page without reading it.
func openToAI(call tools.Call, d Deps, page string) error {
	closed, err := (docs.Deps{Root: d.Root, Records: d.Records}).Closed(call.Context(), call.Principal.TenantID, page)
	if err != nil {
		return errors.New("the page cannot be read now")
	}
	if closed {
		return volumeservice.ErrClosed
	}
	return chronicle.PageOff(call.ServiceArgs, page)
}
