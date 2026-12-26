package docs

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

// Splitting a page in two and joining two pages again (forge 81a-1). A
// cursor is a place in a document: a top-level block and the offset in its
// content, counted as ProseMirror counts it (UTF-16 units of text, one for
// an inline atom). What a document file keeps beside its doc (page setup,
// headers and footers) goes with both halves, and the first page's stays
// when two are joined.

// Cut is where a document is split: before block Block when Offset is 0,
// else inside it. Before, when given, is the text just before the place
// as the caller saw it; the split is refused when the document holds
// something else there, since it changed meanwhile.
type Cut struct {
	Block  int
	Offset int
	Before string
}

// SplitDocument splits a document file at a place and tells whether the
// place was inside a block, which JoinDocuments then puts together again.
func SplitDocument(raw []byte, at Cut) (head, tail []byte, mid bool, err error) {
	doc, err := prosemirror.Parse(raw)
	if err != nil {
		return nil, nil, false, err
	}
	if at.Block < 0 || at.Block > len(doc.Content) || at.Offset < 0 || at.Block == len(doc.Content) && at.Offset > 0 {
		return nil, nil, false, errors.New("there is no such place in the page: it may have changed, try again")
	}
	first := slices.Clone(doc.Content[:at.Block])
	rest := slices.Clone(doc.Content[at.Block:])
	if at.Offset > 0 {
		block := rest[0]
		if !textblock(block) {
			return nil, nil, false, fmt.Errorf("a page can be split inside a paragraph or a heading, or between blocks, not inside a %s", block.Type)
		}
		a, b, ok := cutInline(block.Content, at.Offset)
		if !ok {
			return nil, nil, false, errors.New("there is no such place in the page: it may have changed, try again")
		}
		if at.Before != "" && !strings.HasSuffix(inlineText(a), at.Before) {
			return nil, nil, false, errors.New("the page changed where it is to be split: try again")
		}
		one, two := block, block
		one.Content, two.Content = a, b
		if len(b) == 0 { // the end of the block: between blocks after all
			rest = rest[1:]
		} else {
			// one block id cannot name two blocks
			two.Attrs = without(block.Attrs, "id", "blockId")
			rest[0] = two
			mid = true
		}
		first = append(first, one)
	}
	if head, err = withContent(raw, doc, first); err != nil {
		return nil, nil, false, err
	}
	if tail, err = withContent(raw, doc, rest); err != nil {
		return nil, nil, false, err
	}
	return head, tail, mid, nil
}

// JoinDocuments puts b's blocks after a's, in a's file. With mid the last
// block of a and the first of b become one again when they are of one
// type, which undoes a split inside a block exactly.
func JoinDocuments(a, b []byte, mid bool) ([]byte, error) {
	x, err := prosemirror.Parse(a)
	if err != nil {
		return nil, err
	}
	y, err := prosemirror.Parse(b)
	if err != nil {
		return nil, err
	}
	blocks, more := slices.Clone(x.Content), slices.Clone(y.Content)
	if k := len(blocks); mid && k > 0 && len(more) > 0 && textblock(blocks[k-1]) && textblock(more[0]) && blocks[k-1].Type == more[0].Type {
		one := blocks[k-1]
		one.Content = joinInline(one.Content, more[0].Content)
		blocks[k-1], more = one, more[1:]
	}
	if !mid {
		// the empty paragraph a page made empty starts with is not a line
		// of the book
		if len(blocks) == 1 && emptyParagraph(blocks[0]) && len(more) > 0 {
			blocks = nil
		} else if len(more) == 1 && emptyParagraph(more[0]) && len(blocks) > 0 {
			more = nil
		}
	}
	return withContent(a, x, append(blocks, more...))
}

func emptyParagraph(n prosemirror.Node) bool { return n.Type == "paragraph" && len(n.Content) == 0 }

func textblock(n prosemirror.Node) bool { return n.Type == "paragraph" || n.Type == "heading" }

// withContent is a document file with other blocks, an empty paragraph
// for none, everything it keeps beside its doc as it was.
func withContent(raw []byte, doc prosemirror.Node, blocks []prosemirror.Node) ([]byte, error) {
	if len(blocks) == 0 {
		blocks = []prosemirror.Node{{Type: "paragraph"}}
	}
	doc.Content = blocks
	d, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	file := map[string]json.RawMessage{}
	var probe struct {
		Format *int `json:"format"`
	}
	if json.Unmarshal(raw, &probe) == nil && probe.Format != nil {
		if err := json.Unmarshal(raw, &file); err != nil {
			return nil, err
		}
	}
	file["format"], file["doc"] = json.RawMessage(fmt.Sprint(prosemirror.Format)), d
	return json.Marshal(file)
}

func without(attrs map[string]any, keys ...string) map[string]any {
	out := map[string]any{}
	for k, v := range attrs {
		if !slices.Contains(keys, k) {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// size is an inline node's size as ProseMirror counts it.
func size(n prosemirror.Node) int {
	if n.Type == "text" {
		return len(utf16.Encode([]rune(n.Text)))
	}
	if len(n.Content) == 0 {
		return 1
	}
	s := 2
	for _, c := range n.Content {
		s += size(c)
	}
	return s
}

// cutInline cuts a block's content at an offset; false past its end, or
// inside an atom or a character.
func cutInline(nodes []prosemirror.Node, at int) (a, b []prosemirror.Node, ok bool) {
	for i, n := range nodes {
		s := size(n)
		if at >= s {
			at -= s
			continue
		}
		a, b = slices.Clone(nodes[:i]), slices.Clone(nodes[i:])
		if at == 0 {
			return a, b, true
		}
		if n.Type != "text" {
			return nil, nil, false
		}
		units := utf16.Encode([]rune(n.Text))
		if utf16.IsSurrogate(rune(units[at])) && units[at] >= 0xDC00 {
			return nil, nil, false // between the two halves of one character
		}
		one, two := n, n
		one.Text, two.Text = string(utf16.Decode(units[:at])), string(utf16.Decode(units[at:]))
		b[0] = two
		return append(a, one), b, true
	}
	return slices.Clone(nodes), nil, at == 0
}

// joinInline puts two runs of inline nodes together, the text on both
// sides of the seam one node again when its marks are the same.
func joinInline(a, b []prosemirror.Node) []prosemirror.Node {
	out := slices.Clone(a)
	if k := len(out); k > 0 && len(b) > 0 && out[k-1].Type == "text" && b[0].Type == "text" {
		x, _ := json.Marshal(out[k-1].Marks)
		y, _ := json.Marshal(b[0].Marks)
		if string(x) == string(y) {
			out[k-1].Text += b[0].Text
			b = b[1:]
		}
	}
	return append(out, b...)
}

func inlineText(nodes []prosemirror.Node) string {
	var s strings.Builder
	for _, n := range nodes {
		if n.Type == "text" {
			s.WriteString(n.Text)
		} else {
			s.WriteString(inlineText(n.Content))
		}
	}
	return s.String()
}

// Document reads a page's document file as it is saved now, with its
// hash, as args' principal, who needs access ("read" or "write") to it.
func (d Deps) Document(args features.ServiceArgs, pageID, access string) (raw []byte, hash string, page map[string]any, err error) {
	page, file, err := d.pageAndFile(args, pageID, access)
	if err != nil {
		return nil, "", nil, err
	}
	if raw, err = os.ReadFile(file); err != nil {
		return nil, "", nil, fmt.Errorf("the page's document cannot be read")
	}
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:]), page, nil
}

// Replace puts a document in place of a page's, through its room while
// someone has it open, as args' principal, who must be able to change it.
// It is refused when the page is not at the version expect names any more
// (typing not yet saved counts), so nothing written meanwhile is lost.
func (d Deps) Replace(args features.ServiceArgs, pageID string, doc []byte, expect string) (live bool, err error) {
	if d.Collab == nil {
		return false, errors.New("pages cannot be edited here")
	}
	if _, _, err := d.pageAndFile(args, pageID, "write"); err != nil {
		return false, err
	}
	ref, _ := json.Marshal(map[string]string{"page": pageID})
	resp := d.Collab.RestoreDoc(collabservice.RestoreDocArgs{ServiceArgs: args, Kind: DocumentKind, Ref: ref, Doc: doc, Expect: expect})
	if resp.Common.Code >= 300 {
		return false, errors.New(resp.Common.Message)
	}
	return resp.Live, nil
}

// Unchanged is an error when a page is not at the version expect names any
// more, or someone's typing in it is not saved yet.
func (d Deps) Unchanged(args features.ServiceArgs, pageID, expect string) error {
	if d.Collab == nil {
		return nil // no rooms, so nothing unsaved; the caller has just read the file
	}
	ref, _ := json.Marshal(map[string]string{"page": pageID})
	resp := d.Collab.RestoreDoc(collabservice.RestoreDocArgs{ServiceArgs: args, Kind: DocumentKind, Ref: ref, Expect: expect})
	if resp.Common.Code >= 300 {
		return errors.New(resp.Common.Message)
	}
	return nil
}

// CommentsIn are the threads of a page whose quoted text is in one half of
// its split document and not in the other: those that go with the second
// page. A thread on the whole page, or whose quote is in both or neither,
// stays where it is.
func (d Deps) CommentsIn(args features.ServiceArgs, pageID string, head, tail []byte) ([]string, error) {
	a, err := prosemirror.Parse(head)
	if err != nil {
		return nil, err
	}
	b, err := prosemirror.Parse(tail)
	if err != nil {
		return nil, err
	}
	first, second := flat(prosemirror.PlainText(a)), flat(prosemirror.PlainText(b))
	list, err := d.comments(args, pageID)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, c := range list {
		if q := flat(c.Quote); c.Thread == "" && q != "" && strings.Contains(second, q) && !strings.Contains(first, q) {
			out = append(out, c.ID)
		}
	}
	return out, nil
}

// flat is text with every run of white space one space, as an editor's
// quote over several blocks has it.
func flat(s string) string { return strings.Join(strings.Fields(s), " ") }

type comment struct {
	ID, Thread, Quote string
}

// comments are a page's comments, read as the docs service: the caller's
// access to the page has been checked.
func (d Deps) comments(args features.ServiceArgs, pageID string) ([]comment, error) {
	svc := d.service(args)
	where, _ := json.Marshal(map[string]string{"page": pageID})
	var w map[string]json.RawMessage
	_ = json.Unmarshal(where, &w)
	res, err := data.Find(svc, d.Records, data.Query{Entity: EntityComment, Where: w, Limit: 2000})
	if err != nil {
		return nil, err
	}
	var out []comment
	for _, r := range res.Records {
		var c comment
		_ = json.Unmarshal(r["_id"], &c.ID)
		_ = json.Unmarshal(r["thread"], &c.Thread)
		_ = json.Unmarshal(r["quote"], &c.Quote)
		out = append(out, c)
	}
	return out, nil
}

func (d Deps) service(args features.ServiceArgs) features.ServiceArgs {
	return features.ServiceArgs{Ctx: args.Context(), Principal: features.ServicePrincipalFor(args.Principal.TenantID, "docs"), Meta: args.Meta}
}

// MoveComments moves threads, their replies with them, from one page to
// another, as args' principal, who must be able to change both. All of
// the page's threads move when threads is nil. A moved thread keeps its
// quote, which its text is found by, and loses its anchor, a place in the
// other document. Moving one already moved changes nothing.
func (d Deps) MoveComments(args features.ServiceArgs, from, to string, threads []string) (int, error) {
	if _, _, err := d.pageAndFile(args, from, "write"); err != nil {
		return 0, err
	}
	page, _, err := d.pageAndFile(args, to, "write")
	if err != nil {
		return 0, err
	}
	list, err := d.comments(args, from)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, c := range list {
		thread := c.Thread
		if thread == "" {
			thread = c.ID
		}
		if threads != nil && !slices.Contains(threads, thread) {
			continue
		}
		set := map[string]any{"page": to, "volume": fmt.Sprint(page["volume"]), "scope": PageIDs(page), "anchor": ""}
		raw, _ := json.Marshal(map[string]any{"entity": EntityComment, "set": set})
		res := d.execute(bus.Request{ServiceArgs: d.service(args), Type: "record.update", Target: c.ID, Args: raw})
		if res.Common.Code >= 300 {
			return n, errors.New(res.Common.Message)
		}
		n++
	}
	return n, nil
}

func (d Deps) execute(r bus.Request) bus.Result {
	if r.ID == "" {
		r.ID = fmt.Sprintf("docs-%d", features.NewTSID())
	}
	return d.Records.Bus.Execute(r)
}

// seamMark is between the two sides of a seam.
const seamMark = "\u2016"

// Seam remembers where SplitDocument cut a block in two: the text on both
// sides, at most 40 characters each. JoinDocuments makes the two halves one
// block again only while Fits says that they still meet there.
func Seam(head, tail []byte) string {
	before, after, ok := edges(head, tail)
	if !ok {
		return ""
	}
	b, a := []rune(before), []rune(after)
	return string(b[max(0, len(b)-40):]) + seamMark + string(a[:min(40, len(a))])
}

// Fits tells whether a's last block and b's first are still the halves of
// the block cut at the seam, so nothing was written between them since.
func Fits(seam string, a, b []byte) bool {
	left, right, ok := strings.Cut(seam, seamMark)
	if !ok {
		return false
	}
	before, after, ok := edges(a, b)
	return ok && strings.HasSuffix(before, left) && strings.HasPrefix(after, right)
}

// edges are the text of a's last block and of b's first, when both hold
// text and are of one type.
func edges(a, b []byte) (string, string, bool) {
	x, err := prosemirror.Parse(a)
	if err != nil {
		return "", "", false
	}
	y, err := prosemirror.Parse(b)
	if err != nil || len(x.Content) == 0 || len(y.Content) == 0 {
		return "", "", false
	}
	last, first := x.Content[len(x.Content)-1], y.Content[0]
	if !textblock(last) || last.Type != first.Type {
		return "", "", false
	}
	return inlineText(last.Content), inlineText(first.Content), true
}
