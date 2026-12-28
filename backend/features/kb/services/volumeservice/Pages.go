package volumeservice

import (
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
)

// A PDF of a Volume by its pages (forge 84c-1), and a Word file as a document
// (84c-3): what the viewer in the workbench shows. Pages are counted from 1, and places on a page are left,
// top, right and bottom in ten-thousandths of it, as it is shown.

// PagesOutline is a line of a file's own list of contents.
type PagesOutline struct {
	Title string
	Level int // 1 the highest
	Page  int
}

type OpenPagesArgs struct {
	features.ServiceArgs
	Path kbservice.VolumePath // the file, without its extension
}

type OpenPagesResponse struct {
	Common  features.ServiceResponse
	Version string // changes with the file; what is asked for later may name another
	Title   string // the document's own, often empty
	// Sizes are how wide and high each page is, in points
	Sizes   [][2]int
	Outline []PagesOutline
	Unread  []int // the pages no text could be read on
	Scans   []int // those an AI model read from their picture (forge 84c-2)
}

// PageLine is a line of a page. A word is its first character's index in
// Text, in characters, then its place; it ends at the next space.
type PageLine struct {
	Text  string
	Words [][5]int
}

type ReadPageArgs struct {
	features.ServiceArgs
	Path kbservice.VolumePath
	Page int
}

type ReadPageResponse struct {
	Common  features.ServiceResponse
	Version string
	Lines   []PageLine
}

// PageWidths are how wide, in pixels, the pictures of pages are made; one
// asked for is the next wider.
var PageWidths = []int{800, 1400, 2200}

type DrawPageArgs struct {
	features.ServiceArgs
	Path  kbservice.VolumePath
	Page  int
	Width int
}

type DrawPageResponse struct {
	Common      features.ServiceResponse
	Version     string
	ContentType string
	Picture     []byte
}

// Mark is a place on a page.
type Mark struct {
	Page int
	Box  [4]int
}

type FindInPagesArgs struct {
	features.ServiceArgs
	Path  kbservice.VolumePath
	Query string
}

type FindInPagesResponse struct {
	Common  features.ServiceResponse
	Version string
	Found   [][]Mark // each place's marks, one a line
	More    bool     // there are more places than were looked for
}

type ReadDocumentArgs struct {
	features.ServiceArgs
	Path kbservice.VolumePath // the Word file, without its extension
}

type ReadDocumentResponse struct {
	Common  features.ServiceResponse
	Version string
	Title   string          // the document's own, often empty
	Doc     json.RawMessage // a ProseMirror doc, without changes only suggested in it
	Tracked bool            // the file holds such changes
}

type MarkPassageArgs struct {
	features.ServiceArgs
	Path kbservice.VolumePath
	Type string // pdf or word
	// StartLine and EndLine are the passage's lines in the file's text, as a
	// citation has them
	StartLine, EndLine int
	// Starts is how the passage begins. Where the lines hold something else,
	// the file having been replaced, it is looked for, and nothing is marked
	// when it is gone.
	Starts string
	// Claim is what the passage was cited for, "" when that is not known
	Claim string
}

type MarkPassageResponse struct {
	Common   features.ServiceResponse
	Version  string
	Page     int    // to open at, 0 when nothing was found
	Passage  []Mark // the whole passage
	Sentence []Mark // the sentence of it that says what was claimed; empty when unsure
	// Of a Word file: the blocks of its document the passage is in, from 0,
	// none when it was not found, and that sentence's words
	Blocks []int
	Says   string
}
