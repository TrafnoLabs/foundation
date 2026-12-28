package pages

import (
	"encoding/json"
	"net/http"
	"os"
	"reflect"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice"
)

// Document is a Word file as a document to read (forge 84c-3), as its text
// was read: without the changes somebody only suggested in it.
type Document struct {
	Version string
	Title   string
	Doc     json.RawMessage // a ProseMirror doc
	Tracked bool            // it holds such changes

	content []prosemirror.Node
	lines   []string // of its text, as citations count them
	blocks  []prosemirror.Block
	// cited is that this is the text a citation's lines are of
	cited bool
}

// OpenDocument is what a Word file holds.
func (v *Viewer) OpenDocument(args features.ServiceArgs, file string) (*Document, *features.ServiceResponse) {
	return opened(v, &v.documents, args, file, v.readDocument)
}

func (v *Viewer) readDocument(args features.ServiceArgs, file string, state volumeservice.KeptState) (*Document, *features.ServiceResponse) {
	content, err := os.ReadFile(file)
	if err != nil {
		return nil, args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	resp := v.Parse().ParseDocx(parseservice.ParseDocxArgs{ServiceArgs: args, Content: content})
	if resp.Common.Code >= 300 {
		return nil, &resp.Common
	}
	whole, err := prosemirror.Parse(resp.File)
	if err != nil {
		return nil, args.Fail(http.StatusUnprocessableEntity, log.Code("unreadable_file").Errorf("what the file holds makes no document"))
	}
	hash, err := volumeservice.HashFile(file)
	if err != nil {
		return nil, args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	doc := prosemirror.RejectSuggestions(whole)
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	derived := prosemirror.Derive(doc)
	text := prosemirror.BriefPictures(derived.Markdown)
	d := &Document{Version: hash, Title: resp.Title, Doc: raw, Tracked: !reflect.DeepEqual(whole, doc), content: doc.Content, lines: strings.Split(text, "\n"), blocks: derived.Blocks}
	if state.HasText() && state.Hash == hash {
		if source, err := volumeservice.ReadSource(file); err == nil {
			kept, err := volumeservice.TextOf("word", source)
			d.cited = err == nil && kept == text
		}
	}
	return d, nil
}

// Passage are the blocks of the document, from 0, the lines from and to of
// the file's text are in, and the words of the sentence among them that says
// what claim does (volumeservice.MarkPassageArgs).
func (d *Document) Passage(from, to int, starts, claim string) (blocks []int, says string) {
	if !d.cited || from > to || from > len(d.lines) {
		return nil, ""
	}
	take := func(from, to int) (out []token) {
		for i := max(from, 1); i <= min(to, len(d.lines)); i++ {
			out = append(out, token{line: i, text: d.lines[i-1]})
		}
		return out
	}
	cited := placed(take(from, to), func() []token { return take(1, len(d.lines)) }, starts)
	if len(cited) == 0 {
		return nil, ""
	}
	var words []token
	line := 0
	for _, b := range d.blocks {
		if b.EndLine < cited[0].line || b.StartLine > cited[len(cited)-1].line {
			continue
		}
		blocks = append(blocks, b.Index)
		// A paragraph, an item or a row is a line of it, and ends a sentence
		text := prosemirror.PlainText(prosemirror.Node{Type: "doc", Content: d.content[b.Index : b.Index+1]})
		for _, l := range strings.Split(text, "\n") {
			for _, w := range strings.Fields(l) {
				words = append(words, token{line: line, text: w})
			}
			line++
		}
	}
	for i, t := range sentenceFor(words, func(token, token) bool { return true }, claim) {
		if i > 0 {
			says += " "
		}
		says += t.text
	}
	return blocks, says
}
