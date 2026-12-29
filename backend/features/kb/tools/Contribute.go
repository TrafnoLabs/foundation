// Package kbtools contributes the knowledge base's tools
// (documentation/Tools.md): kb.search and kb.read, which cite what
// they find like retrieval does, and kb.createNote and kb.edit, which ask
// first, and sheets.read and sheets.propose (Sheets.go). Paths are relative to the knowledge base root, with '/', as the
// citations name them ("veritas/notes.md").
package kbtools

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/fiction"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/retrieval/services/retrievalservice"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

// Deps are what the tools call; they are created after the registry, so
// Contribute takes a function returning them.
type Deps struct {
	Root      string // the knowledge base root, holding each tenant's (kbservice.RootFor)
	Retrieval retrievalservice.Service
	Volumes   volumeservice.Service
	Collab    collabservice.Service
}

// maxReadLines is the most lines kb.read returns at once.
const maxReadLines = 400

const source = "kb"

// register registers t; every tenant has its Volumes (forge 68s-1).
func register(reg *extensions.Registry, t tools.Tool) {
	tools.Tools.Register(reg, t)
}

// Contribute registers the kb tools.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	tools.Tools.Register(reg, tools.Tool{
		Descriptor:  extensions.Descriptor{ID: "kb.search", Order: 100, Source: source},
		Title:       "Search Libraries",
		Description: "Searches the user's Libraries (their knowledge base of notes, documents, spreadsheets, and PDF and Word files such as contracts, reports, papers and manuals) by meaning and keywords, and, where this conversation or agent allows, Chronicle memory. Returns the best passages, each with its source, path or memory entry, lines (and in a PDF the page) and a [n] to cite it by. Use it when the context you were given does not answer the question.",
		Input:       json.RawMessage(`{"type":"object","properties":{"query":{"type":"string","minLength":1,"description":"What to look for, in words likely to appear in the text"},"count":{"type":"integer","minimum":1,"maximum":20,"description":"How many passages, 6 by default"},"book":{"type":"string","description":"To look inside one book, series or other writing project the person names: its title or its page's id. Only it is searched then. Fiction is left out of every search that does not name it"}},"required":["query"]}`),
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
			req := searchArgs(call, args.Query, args.Count)
			req.Book = args.Book
			resp := deps().Retrieval.Retrieve(req)
			if resp.Common.Code >= 300 {
				return tools.Result{}, errors.New(resp.Common.Message)
			}
			content := map[string]any{"query": args.Query, "found": len(resp.Segments)}
			notes := resp.Notes
			if resp.VectorSkipped {
				notes = append([]string{"Matched by keywords only: the semantic search was unavailable."}, notes...)
			}
			if note := retrieval.NoteOf(notes, resp.Segments); note != "" {
				content["note"] = note
			}
			return tools.Result{Content: content, Segments: resp.Segments, Summary: fmt.Sprintf("Found %d %s for *%s*", len(resp.Segments), plural(len(resp.Segments), "passage", "passages"), markdownSafe(args.Query))}, nil
		},
	})

	register(reg, tools.Tool{
		Descriptor:  extensions.Descriptor{ID: "kb.read", Order: 110, Source: source},
		Title:       "Read a file",
		Description: fmt.Sprintf("Reads a markdown file, a document (.doc.json, read as its Markdown), a spreadsheet (.sheet.json, read as a table for each sheet, with its row numbers and column letters; sheets.read reads its formulas too), a PDF or a Word file (.docx) in the user's Libraries, or a range of its lines (at most %d at once) or of a PDF's pages. Read a long file in parts, as far as the question needs. A markdown file's text comes back exactly as stored, with a [n] to cite it by. Read a file before editing it.", maxReadLines),
		Input:       json.RawMessage(`{"type":"object","properties":{"path":{"type":"string","minLength":1,"description":"The file's path, as a search result or citation names it, e.g. veritas/notes.md"},"startLine":{"type":"integer","minimum":1,"description":"The first line, from 1"},"endLine":{"type":"integer","minimum":1,"description":"The last line, inclusive"},"pages":{"type":"string","pattern":"^ *[0-9]+ *(- *[0-9]+ *)?$","description":"In place of lines, the pages of a PDF to read: \"14\" or \"14-16\""}},"required":["path"]}`),
		Effect:      tools.EffectRead,
		Run: func(call tools.Call) (tools.Result, error) {
			args, err := tools.Decode[struct {
				Path               string
				StartLine, EndLine int
				Pages              string
			}](call)
			if err != nil {
				return tools.Result{}, err
			}
			d := deps()
			// A global managed Volume's file is read where the global tenant keeps it (forge 170j-6)
			root := volumeservice.Locate(d.Root, call.Principal, args.Path)
			_, rel, file, err := resolve(root, args.Path, "markdown", "document", "sheet", "pdf", "word")
			if err != nil {
				return tools.Result{}, err
			}
			if !volumeservice.May(call.ServiceArgs, root, filepath.Dir(file), "read") {
				return tools.Result{}, fmt.Errorf("you may not read %q", rel)
			}
			class := volumeservice.ClassOf(root, filepath.Dir(file))
			if class == dataclass.Closed {
				return tools.Result{}, volumeservice.ErrClosed
			}
			if err := fileOff(call.ServiceArgs, root, rel, file); err != nil {
				return tools.Result{}, err
			}
			content, err := volumeservice.ReadSource(file)
			if errors.Is(err, fs.ErrNotExist) {
				return tools.Result{}, fmt.Errorf("there is no file %q; search for it first", rel)
			}
			if unread := (*volumeservice.NotRead)(nil); errors.As(err, &unread) {
				return tools.Result{}, fmt.Errorf("%q has no text to read: %s", rel, unread)
			}
			if err != nil {
				return tools.Result{}, fmt.Errorf("cannot read %q", rel)
			}
			// A document is read as its derived Markdown (forge 35a-1),
			// whose lines its citations name
			_, typ, _ := kbservice.SplitFile(filepath.Base(file))
			body, err := volumeservice.TextOf(typ, content)
			if typ == "document" {
				body = prosemirror.BriefPictures(body)
			}
			if err != nil {
				return tools.Result{}, fmt.Errorf("%q is not a readable document", rel)
			}
			lines := strings.SplitAfter(body, "\n")
			if n := len(lines); n > 0 && lines[n-1] == "" {
				lines = lines[:n-1]
			}
			pages := volumeservice.PagesOf(typ, content)
			if args.Pages != "" {
				if args.StartLine, args.EndLine, err = linesOf(pages, args.Pages, len(lines)); err != nil {
					return tools.Result{}, fmt.Errorf("%q %w", rel, err)
				}
			}
			first, last := max(args.StartLine, 1), args.EndLine
			if last == 0 || last > len(lines) {
				last = len(lines)
			}
			if last-first+1 > maxReadLines {
				last = first + maxReadLines - 1
			}
			if first > len(lines) && len(lines) > 0 {
				return tools.Result{}, fmt.Errorf("%q has only %d lines", rel, len(lines))
			}
			text := ""
			if len(lines) > 0 {
				if typ == "pdf" || typ == "word" {
					last = within(lines, first, last)
				}
				text = strings.Join(lines[first-1:max(last, first-1)], "")
			}
			sum := sha256.Sum256([]byte(text))
			span := fmt.Sprintf("lines %d–%d", first, last)
			loc := retrieval.Location{Path: rel, StartLine: first, EndLine: last, Page: pages.At(first), PageEnd: pages.At(max(first, last))}
			if marker, ok := volumeservice.VolumeOf(root, filepath.Dir(file)); ok {
				loc.VolumeID = marker.ID
			}
			loc.Scan = volumeservice.ScansOf(typ, content).Has(loc.Page, loc.PageEnd)
			name := titleOf(rel) + " › " + span
			if p := loc.PageSpan(); p != "" {
				span, name = p, rel+", "+p
			}
			seg := retrieval.Scored{Segment: retrieval.Segment{
				SourceID: "library", ID: fmt.Sprintf("%s#L%d-%d", rel, first, last), Key: hex.EncodeToString(sum[:]),
				Title: name, Text: text, Location: loc, Class: class,
			}, Reason: "kb.read"}
			retrieval.MarkFiction(call.Context(), call.Principal.TenantID, &seg, "")
			out := map[string]any{"path": rel, "totalLines": len(lines), "startLine": first, "endLine": last}
			if seg.Fiction != "" {
				out["fiction"] = "This is from the story “" + seg.Fiction + "”. " + fiction.Told
			}
			total := len(lines)
			if len(pages) > 0 {
				total = len(pages)
				out["pages"], out["page"], out["pageEnd"] = total, loc.Page, loc.PageEnd
				if loc.Scan {
					out["scan"] = "An AI model read this from pictures of the pages, so a word or a number may be wrong."
				}
				if s, ok := volumeservice.ReadKept(file); ok && len(s.Unread) > 0 {
					out["note"] = "No text could be read on page " + volumeservice.PageList(s.Unread) + ": what is there is not known."
				}
			}
			if last < len(lines) {
				out["more"] = fmt.Sprintf("The file goes on to line %d; read from line %d for more.", len(lines), last+1)
			}
			return tools.Result{Content: out, Segments: []retrieval.Scored{seg}, Summary: fmt.Sprintf("Read *%s*, %s of %d", markdownSafe(titleOf(rel)), span, total)}, nil
		},
	})

	register(reg, tools.Tool{
		Descriptor:  extensions.Descriptor{ID: "kb.createNote", Order: 120, Source: source},
		Title:       "Create a note",
		Description: "Creates a new markdown file in one of the user's Libraries, with the given content. The folder must exist inside a Library, and the file must not. The user approves it first.",
		Input:       json.RawMessage(`{"type":"object","properties":{"path":{"type":"string","minLength":1,"description":"The new file's path: an existing folder inside a Library, then the name, e.g. veritas/meeting-notes.md. Names cannot contain dots."},"content":{"type":"string","description":"The file's markdown"}},"required":["path","content"]}`),
		Effect:      tools.EffectWrite,
		Run: func(call tools.Call) (tools.Result, error) {
			args, err := tools.Decode[struct{ Path, Content string }](call)
			if err != nil {
				return tools.Result{}, err
			}
			d := deps()
			root := kbservice.RootFor(d.Root, call.Principal)
			path, rel, file, err := resolve(root, args.Path)
			if err != nil {
				return tools.Result{}, err
			}
			if volumeservice.ClosedToAI(root, filepath.Dir(file)) {
				return tools.Result{}, volumeservice.ErrClosed
			}
			resp := d.Volumes.CreateFile(volumeservice.CreateFileArgs{ServiceArgs: call.ServiceArgs, Path: path, Type: "markdown", Content: args.Content})
			if resp.Common.Code >= 300 {
				return tools.Result{}, errors.New(resp.Common.Message)
			}
			return tools.Result{Content: map[string]any{"created": rel}, Summary: fmt.Sprintf("Created *%s*", markdownSafe(titleOf(rel)))}, nil
		},
	})

	register(reg, tools.Tool{
		Descriptor:  extensions.Descriptor{ID: "kb.edit", Order: 130, Source: source},
		Title:       "Edit a file",
		Description: "Edits a markdown file in the user's Libraries by replacing text. Each edit's find text must appear exactly once in the file, so copy it exactly from kb.read, with enough around it to be unique. Edits apply in order, each to the result of the ones before. If the user has the file open, they see the edit at once. The user approves it first.",
		Input:       json.RawMessage(`{"type":"object","properties":{"path":{"type":"string","minLength":1,"description":"The file's path, e.g. veritas/notes.md"},"edits":{"type":"array","minItems":1,"maxItems":20,"items":{"type":"object","properties":{"find":{"type":"string","minLength":1,"description":"The exact text to replace, unique in the file"},"replace":{"type":"string","description":"What replaces it; empty deletes it"}},"required":["find","replace"]}}},"required":["path","edits"]}`),
		Effect:      tools.EffectWrite,
		Run: func(call tools.Call) (tools.Result, error) {
			args, err := tools.Decode[struct {
				Path  string
				Edits []collabservice.Edit
			}](call)
			if err != nil {
				return tools.Result{}, err
			}
			d := deps()
			root := kbservice.RootFor(d.Root, call.Principal)
			path, rel, file, err := resolve(root, args.Path)
			if err != nil {
				return tools.Result{}, err
			}
			if volumeservice.ClosedToAI(root, filepath.Dir(file)) {
				return tools.Result{}, volumeservice.ErrClosed
			}
			if err := fileOff(call.ServiceArgs, root, rel, file); err != nil {
				return tools.Result{}, err
			}
			resp := d.Collab.EditFile(collabservice.EditFileArgs{ServiceArgs: call.ServiceArgs, Path: path, Type: "markdown", Edits: args.Edits})
			if resp.Common.Code >= 300 {
				return tools.Result{}, errors.New(resp.Common.Message)
			}
			summary := fmt.Sprintf("Edited *%s* (%d %s)", markdownSafe(titleOf(rel)), len(args.Edits), plural(len(args.Edits), "change", "changes"))
			if resp.Live {
				summary += " in the open editor"
			}
			return tools.Result{Content: map[string]any{"edited": rel, "edits": len(args.Edits), "live": resp.Live}, Summary: summary}, nil
		},
	})

	contributeSheets(reg, deps)
}

// searchArgs is how kb.search runs (forge 15a): the model gives only the
// query and how many; the sources, dials, Top-K and Volumes come from the
// options on the call's context (a chat round's RAG Search settings, an
// agent run's record), never from the model. Without options it searches
// the Volumes alone with the dials at 0, as it always has. The options'
// Top-K, when set, wins over the model's count.
func searchArgs(call tools.Call, query string, count int) retrievalservice.RetrieveArgs {
	out := retrievalservice.RetrieveArgs{ServiceArgs: call.ServiceArgs, Query: query, TopK: count, Sources: []string{"library"}}
	if o, ok := retrieval.OptionsFrom(call.Context()); ok {
		out.Sources, out.LexicalSemantic, out.ChronicleLibrary, out.VolumeIDs = o.Sources, o.LexicalSemantic, o.ChronicleLibrary, o.VolumeIDs
		out.Partitions, out.Collections = o.Partitions, o.Collections // forge 18f: Blackboards' branches and spaces
		if o.TopK > 0 {
			out.TopK = o.TopK
		}
	}
	// A workspace's unchecked Volumes are never searched (forge 16c)
	out.ExceptVolumeIDs = retrieval.ScopeFrom(call.Context()).ExceptVolumeIDs
	out.Fiction = retrieval.FictionFrom(call.Context()) // forge 77g-8
	if out.TopK == 0 {
		out.TopK = 6
	}
	return out
}

// resolve turns a path relative to the root ("veritas/notes.md", the
// extension optional) into a volume path, its normalized form, the file,
// which must lie inside a volume, and its type, which must be one of
// types (markdown when none are given; a path without an extension is
// markdown).
func resolve(root, p string, types ...string) (kbservice.VolumePath, string, string, error) {
	if len(types) == 0 {
		types = []string{"markdown"}
	}
	p = strings.Trim(strings.TrimSpace(filepath.ToSlash(p)), "/")
	segments := strings.Split(p, "/")
	base, typ, ok := kbservice.SplitFile(segments[len(segments)-1])
	if !ok {
		p += ".md"
		segments = strings.Split(p, "/")
		base, typ, ok = kbservice.SplitFile(segments[len(segments)-1])
	}
	if !ok || len(segments) < 2 {
		return kbservice.VolumePath{}, "", "", fmt.Errorf("%q is not a markdown file's path inside a Library, such as veritas/notes.md (names cannot contain dots)", p)
	}
	if !slices.Contains(types, typ) {
		return kbservice.VolumePath{}, "", "", fmt.Errorf("%q is a %s file; this tool takes only %s files", p, typ, strings.Join(types, " and "))
	}
	typed := kbservice.NewVolumePath().Folder(append(segments[:len(segments)-1:len(segments)-1], base)...).Type(typ).Root(root)
	file, err := typed.Build()
	if err != nil {
		return kbservice.VolumePath{}, "", "", fmt.Errorf("%q is not a valid path", p)
	}
	if !volumeservice.InsideVolume(root, filepath.Dir(file)) {
		return kbservice.VolumePath{}, "", "", fmt.Errorf("%q is not inside a Library", p)
	}
	// The volume path without its type: the services set it
	bare := kbservice.NewVolumePath().Folder(append(segments[:len(segments)-1:len(segments)-1], base)...)
	return *bare, p, file, nil
}

// maxReadBytes is the most of a PDF or Word file kb.read returns at once,
// whose paragraphs may be long.
const maxReadBytes = 60 << 10

// within is the last line from first on that maxReadBytes holds, at most last.
func within(lines []string, first, last int) int {
	size := 0
	for i := first; i <= last; i++ {
		if size += len(lines[i-1]); size > maxReadBytes && i > first {
			return i - 1
		}
	}
	return last
}

// linesOf is the lines, from 1, of the pages asked for ("14-16") in a file
// of so many lines.
func linesOf(pages volumeservice.Pages, asked string, lines int) (first, last int, err error) {
	if len(pages) == 0 {
		return 0, 0, errors.New("has no pages: read it by its lines")
	}
	from, to, isRange := strings.Cut(asked, "-")
	a, errA := strconv.Atoi(strings.TrimSpace(from))
	b := a
	var errB error
	if isRange {
		b, errB = strconv.Atoi(strings.TrimSpace(to))
	}
	if errA != nil || errB != nil || a < 1 || b < a {
		return 0, 0, fmt.Errorf("cannot be read by the pages %q: ask for one, or a range such as 14-16", asked)
	}
	if a > len(pages) {
		return 0, 0, fmt.Errorf("has only %d pages", len(pages))
	}
	last = lines
	if b < len(pages) {
		last = pages[b] - 1
	}
	if last < pages[a-1] {
		return 0, 0, fmt.Errorf("has no text that could be read on page %s", asked)
	}
	return pages[a-1], last, nil
}

// titleOf is a path without its extension.
func titleOf(rel string) string {
	dir, name := "", rel
	if i := strings.LastIndex(rel, "/"); i >= 0 {
		dir, name = rel[:i+1], rel[i+1:]
	}
	if base, _, ok := kbservice.SplitFile(name); ok {
		return dir + base
	}
	return rel
}

// markdownSafe keeps text from closing the emphasis it is shown in.
func markdownSafe(s string) string {
	return strings.NewReplacer("*", "", "`", "", "\n", " ").Replace(s)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// fileOff refuses a file of a book switched off in the workspace (forge
// 16e-6): a page of it, or what else is kept in a Volume of its own.
func fileOff(args features.ServiceArgs, root, rel, file string) error {
	volume := uint64(0)
	if marker, ok := volumeservice.VolumeOf(root, filepath.Dir(file)); ok {
		volume = marker.ID
	}
	return chronicle.FileOff(args, volume, rel)
}
