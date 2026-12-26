package docsnodes

import (
	"encoding/json"
	"fmt"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// Splitting a page and joining two (forge 81a-1). Each node does one step,
// so a graph decides their order: the new page is made before the old one
// is cut, and what fails halfway leaves text twice, never lost.
const (
	SplitDocumentID   = "docs.splitDocument"
	JoinDocumentsID   = "docs.joinDocuments"
	ReplaceDocumentID = "docs.replaceDocument"
	MoveCommentsID    = "docs.moveComments"
)

func contributeSplit(reg *extensions.Registry, deps func() docs.Deps) {
	errorPin := cognition.DataPin("error", "Error", "string", "Why not, in plain words; empty when it worked")
	sampleDoc := map[string]any{"format": 1, "doc": map[string]any{"type": "doc", "content": []any{}}}

	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: SplitDocumentID, Source: source, Order: 1320}, Title: "Split document", Category: "Docs",
		Description: "Cuts a page's document as it is saved now in two at a place, as the run's principal, who must be able to change the page, and gives both halves; the page itself is not changed (Replace document does that). The place is a top-level block and an offset in its content; an offset is only possible in a paragraph or a heading. Refused when the text before the place is not what the caller saw.",
		Example:     "Split document at the cursor, Create page file with the tail, add its page, then Replace document with the head, expecting its hash",
		Tags:        []string{"docs", "page", "split", "divide", "scene"},
		Kinds:       effectKinds, Effects: true, External: true,
		Sample: cognition.Values{"head": sampleDoc, "tail": sampleDoc, "seam": "", "hash": "9f2c0d6e4a1b", "threads": []any{}, "headWords": 0, "tailWords": 0, "ok": true, "error": ""},
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("page", "Page", "string", "The page's id"),
				cognition.DataPin("block", "Block", "number", "The top-level block the place is in or before, from 0"),
				{ID: "offset", Name: "Offset", Type: "number", Optional: true, Description: "How far into the block, as the editor counts it (UTF-16 units, an inline object one); 0 or empty for before the block"},
				{ID: "before", Name: "Text before", Type: "string", Optional: true, Description: "The text just before the place in its block, as the caller sees it; the split is refused when it is not there"}},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("head", "Head", "json", "The document file up to the place"),
				cognition.DataPin("tail", "Tail", "json", "The document file after it"),
				cognition.DataPin("seam", "Seam", "string", "The text on both sides when a block was cut in two, for Join documents to make it one again; empty when the cut is between blocks"),
				cognition.DataPin("hash", "Hash", "string", "The hash of the page's file that was cut, for Replace document to expect"),
				cognition.DataPin("threads", "Threads", "json", "The ids of the comment threads whose quote is in the tail alone, for Move comments"),
				cognition.DataPin("headWords", "Head's words", "number", "How many words the head holds"),
				cognition.DataPin("tailWords", "Tail's words", "number", "How many words the tail holds"),
				cognition.DataPin("ok", "OK", "bool", "Whether it could be cut there"), errorPin},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			out := cognition.Values{"head": nil, "tail": nil, "seam": "", "hash": "", "threads": []any{}, "headWords": 0, "tailWords": 0, "ok": false, "error": ""}
			fail := func(err error) (cognition.Values, string, error) {
				out["error"] = err.Error()
				return out, cognition.Then, nil
			}
			page, _ := cognition.Get[string](in, "page")
			before, _ := cognition.Get[string](in, "before")
			block, okBlock := whole(in["block"])
			offset, _ := whole(in["offset"])
			if !okBlock {
				return fail(fmt.Errorf("say where to split the page"))
			}
			d := deps()
			raw, hash, _, err := d.Document(x.ServiceArgs, page, "write")
			if err != nil {
				return fail(err)
			}
			head, tail, mid, err := docs.SplitDocument(raw, docs.Cut{Block: block, Offset: offset, Before: before})
			if err != nil {
				return fail(err)
			}
			threads, err := d.CommentsIn(x.ServiceArgs, page, head, tail)
			if err != nil {
				return nil, "", err
			}
			ids := []any{}
			for _, t := range threads {
				ids = append(ids, t)
			}
			if mid {
				out["seam"] = docs.Seam(head, tail)
			}
			out["head"], out["tail"], out["hash"], out["threads"] = value(head), value(tail), hash, ids
			out["headWords"], out["tailWords"], out["ok"] = wordsIn(head), wordsIn(tail), true
			return out, cognition.Then, nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: JoinDocumentsID, Source: source, Order: 1330}, Title: "Join documents", Category: "Docs",
		Description: "Puts one page's document after another's, as they are saved now, as the run's principal, who must be able to change both; neither page is changed (Replace document does that). Refused while someone's typing in either is not saved yet. The first page's setup, headers and footers are kept.",
		Example:     "Join documents of a scene and the next, Replace document of the first with the result, Move comments, then docs.page.trash the second",
		Tags:        []string{"docs", "page", "join", "merge", "combine", "scene"},
		Kinds:       effectKinds, Effects: true, External: true,
		Sample: cognition.Values{"document": sampleDoc, "hash": "9f2c0d6e4a1b", "words": 0, "added": 0, "ok": true, "error": ""},
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("page", "Page", "string", "The first page's id"),
				cognition.DataPin("next", "Next", "string", "The id of the page whose document goes after it"),
				{ID: "seam", Name: "Seam", Type: "string", Optional: true, Description: "The seam Split document gave when the two were one page: while their text still meets there, the paragraph it cut becomes one again"}},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("document", "Document", "json", "Both, as one document file"),
				cognition.DataPin("hash", "Hash", "string", "The hash of the first page's file, for Replace document to expect"),
				cognition.DataPin("words", "Words", "number", "How many words the document holds"),
				cognition.DataPin("added", "Added", "number", "How many of them came from the next page"),
				cognition.DataPin("ok", "OK", "bool", "Whether they could be joined"), errorPin},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			out := cognition.Values{"document": nil, "hash": "", "words": 0, "added": 0, "ok": false, "error": ""}
			fail := func(err error) (cognition.Values, string, error) {
				out["error"] = err.Error()
				return out, cognition.Then, nil
			}
			page, _ := cognition.Get[string](in, "page")
			next, _ := cognition.Get[string](in, "next")
			seam, _ := cognition.Get[string](in, "seam")
			if page == next {
				return fail(fmt.Errorf("a page cannot be joined to itself"))
			}
			d := deps()
			a, hash, _, err := d.Document(x.ServiceArgs, page, "write")
			if err != nil {
				return fail(err)
			}
			b, nextHash, _, err := d.Document(x.ServiceArgs, next, "write")
			if err != nil {
				return fail(err)
			}
			if err := d.Unchanged(x.ServiceArgs, next, nextHash); err != nil {
				return fail(err)
			}
			doc, err := docs.JoinDocuments(a, b, docs.Fits(seam, a, b))
			if err != nil {
				return fail(err)
			}
			out["document"], out["hash"], out["words"], out["added"], out["ok"] = value(doc), hash, wordsIn(doc), wordsIn(b), true
			return out, cognition.Then, nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ReplaceDocumentID, Source: source, Order: 1340}, Title: "Replace document", Category: "Docs",
		Description: "Puts a document in place of a page's, as the run's principal, who must be able to change the page: through its room while someone has it open, so everyone sees it at once, else in its file. It is refused, and nothing changed, when the page is no longer at the version expected or someone's typing in it is not saved yet. Keep a version first (Snapshot page).",
		Example:     "Replace document with Split document's head, expecting its hash",
		Tags:        []string{"docs", "page", "replace", "document", "collaboration"},
		Kinds:       effectKinds, Effects: true, External: true,
		Sample: cognition.Values{"live": false, "ok": true, "error": ""},
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("page", "Page", "string", "The page's id"),
				cognition.DataPin("document", "Document", "json", "The document file {format: 1, doc}"),
				cognition.DataPin("expect", "Expect", "string", "The hash of the page's file the document was made from")},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("live", "Live", "bool", "Whether it went through an open room rather than the file"),
				cognition.DataPin("ok", "OK", "bool", "Whether it was replaced"), errorPin},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			page, _ := cognition.Get[string](in, "page")
			expect, _ := cognition.Get[string](in, "expect")
			raw, err := json.Marshal(in["document"])
			if err != nil {
				return nil, "", err
			}
			if expect == "" || in["document"] == nil {
				return nil, "", fmt.Errorf("Replace document needs a document and the hash it expects")
			}
			live, err := deps().Replace(x.ServiceArgs, page, raw, expect)
			if err != nil {
				return cognition.Values{"live": false, "ok": false, "error": err.Error()}, cognition.Then, nil
			}
			return cognition.Values{"live": live, "ok": true, "error": ""}, cognition.Then, nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: MoveCommentsID, Source: source, Order: 1350}, Title: "Move comments", Category: "Docs",
		Description: "Moves comment threads with their replies from one page to another, as the run's principal, who must be able to change both, when the text they are on moved there. A moved thread finds its text by its quote. Moving one already moved changes nothing.",
		Example:     "Move comments of Split document's threads to the new page",
		Tags:        []string{"docs", "comment", "thread", "move"},
		Kinds:       effectKinds, Effects: true,
		Sample: cognition.Values{"moved": 1},
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("from", "From", "string", "The page they are on"),
				cognition.DataPin("to", "To", "string", "The page they go to"),
				{ID: "threads", Name: "Threads", Type: "json", Optional: true, Description: "The ids of the threads to move; all of the page's when unconnected"}},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("moved", "Moved", "number", "How many comments moved, replies counted")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			from, _ := cognition.Get[string](in, "from")
			to, _ := cognition.Get[string](in, "to")
			var threads []string
			if in["threads"] != nil {
				threads = []string{}
				raw, _ := json.Marshal(in["threads"])
				if err := json.Unmarshal(raw, &threads); err != nil {
					return nil, "", fmt.Errorf("threads is a list of comment ids")
				}
			}
			n, err := deps().MoveComments(x.ServiceArgs, from, to, threads)
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"moved": n}, cognition.Then, nil
		},
	})
}

// value is JSON as a pin's value.
func value(raw []byte) any {
	var v any
	_ = json.Unmarshal(raw, &v)
	return v
}

// whole is a pin's whole number, not negative; false when it has none.
func whole(v any) (int, bool) {
	raw, err := json.Marshal(v)
	if err != nil || v == nil {
		return 0, false
	}
	var f float64
	if json.Unmarshal(raw, &f) != nil || f < 0 || f != float64(int(f)) {
		return 0, false
	}
	return int(f), true
}
