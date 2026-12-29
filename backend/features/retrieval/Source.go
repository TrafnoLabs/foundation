// Package retrieval is the context retrieval engine's shared types
// (documentation/ContextRetrieval.md): the retrieval.source point,
// the segments sources return, what a round injected, and the feedback that
// grounds later retrievals. retrievalservice runs the pipeline.
package retrieval

import (
	"context"
	"fmt"

	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/fiction"
)

// Sources is the retrieval.source point: every place retrieval searches.
var Sources = extensions.NewPoint[Source](
	"retrieval.source",
	"Where retrieval searches for a chat round's context: Libraries (library), Chronicle memory (chronicle) and searchable records (records, when switched on)",
)

// Axis is the side of the Chronicle ↔ Library dial a source is on.
type Axis string

const (
	AxisChronicle Axis = "chronicle"
	AxisLibrary   Axis = "library"
)

// Source searches one kind of content both ways. Its searches get the
// call's context (features.CallFrom reads the principal back), and return
// at most k segments, best first. A source that fails is skipped for the
// retrieval, with a Told error said to whoever asked. One without a vector
// search is searched by words wherever the dial stands.
type Source struct {
	extensions.Descriptor
	Title string
	Axis  Axis
	// Optional sources are searched only when a retrieval names them, such
	// as records (off unless RAG Search's switch turns them on).
	Optional bool
	// InChat searches an optional source in chat's RAG Search unless its
	// switch is off (forge 18f: Blackboards, which chat reads like Volumes
	// and Chronicles, while agents search them only when their run names
	// them).
	InChat        bool
	VectorSearch  func(ctx context.Context, vector []float32, k int, filter Filter) ([]Segment, error)
	KeywordSearch func(ctx context.Context, query string, k int, filter Filter) ([]Segment, error)
}

// Told is a source's failure that the person ought to know of (forge 67c),
// such as a web search over the day's budget: retrieval goes on without the
// source and gives the text in its notes.
type Told struct{ Text string }

func (t *Told) Error() string { return t.Text }

// Filter narrows a search; the zero Filter searches everything.
type Filter struct {
	VolumeIDs       []uint64
	ExceptVolumeIDs []uint64 // never these Volumes (forge 16c: a workspace's unchecked ones)
	// ExceptPaths are Volume files, or folders ending in '/', never found
	// (forge 170j-12: the guides of applications that are not installed).
	ExceptPaths []string
	// Partitions and Collections narrow a source that has them (forge 18f:
	// Blackboards, whose partitions are branches and collections spaces);
	// a source without them ignores them. No partitions is the source's
	// default one (main); no collections is every one.
	Partitions  []string
	Collections []string
	// Closed also searches what is closed to AI (forge 81c-1), for a
	// person's own search whose results no model sees; without it a source
	// leaves such things out.
	Closed bool
	// Fiction says which invented works are searched (forge 77g-8), and
	// Works are the tenant's: a source of pages or story bibles leaves out
	// what Fiction.LeavesOut says and sets Segment.Fiction on the rest.
	Fiction fiction.Rule
	Works   []fiction.Work
	// WorksUnknown is that they could not be told now: a source then leaves
	// out what may be fiction.
	WorksUnknown bool
}

// Segment is one piece of content a source found.
type Segment struct {
	SourceID string
	ID       string // unique within the source, e.g. a chunk's path and ordinal
	Key      string // what feedback is counted against: a chunk's content hash, an entry or round ID
	Title    string // how a citation names it, e.g. "veritas/notes › Install"
	Text     string
	Location Location
	// Class is how sensitive the text is (forge 64f-2): a library chunk's
	// Volume's class; empty counts as dataclass.Default. A run that puts
	// the segment before a model holds it (dataclass.Note).
	Class dataclass.Class
	// Fiction is the title of the invented work the text is from (forge
	// 77g-8), empty for what is not; retrieval marks Title with it.
	Fiction string
}

// Location is where a citation opens: a Volume file's lines, or a Chronicle
// entry. For a library chunk the offsets and lines are exact while the file
// is unchanged since it was indexed.
type Location struct {
	EntryID   uint64 `json:"entryId,string,omitempty"` // a Chronicle entry
	VolumeID  uint64 `json:"volumeId,string,omitempty"`
	Path      string `json:"path,omitempty"` // relative to the knowledge base root, with '/' and the extension
	Start     int    `json:"start,omitempty"`
	End       int    `json:"end,omitempty"`
	StartLine int    `json:"startLine,omitempty"`
	EndLine   int    `json:"endLine,omitempty"`
	Heading   string `json:"heading,omitempty"`
	// Page and PageEnd are the pages of a PDF the passage is on, from 1
	// (forge 84b-3); 0 for a file without pages.
	Page    int `json:"page,omitempty"`
	PageEnd int `json:"pageEnd,omitempty"`
	// Scan is that an AI model read a page of it from its picture, so that
	// its words may not be quite the page's (forge 84c-2).
	Scan     bool   `json:"scan,omitempty"`
	Entity   string `json:"entity,omitempty"` // a record: its entity type and id
	RecordID string `json:"recordId,omitempty"`
	// Board and Version are a Blackboards section's board and version
	// (forge 18f), and Link the workbench: link a citation opens, at the
	// section, for a source whose content no other field locates.
	Board   string `json:"board,omitempty"`
	Version string `json:"version,omitempty"`
	Link    string `json:"link,omitempty"`
}

// PageSpan is how a citation names a passage's pages: "page 14" or "pages
// 14 to 15", and that a model read them from a scan; "" without pages.
func (l Location) PageSpan() string {
	if l.Page == 0 {
		return ""
	}
	span := fmt.Sprintf("page %d", l.Page)
	if l.PageEnd > l.Page {
		span = fmt.Sprintf("pages %d to %d", l.Page, l.PageEnd)
	}
	if l.Scan {
		span += ", read from a scan"
	}
	return span
}

// Scored is a segment as retrieval selected it, with every number that
// explains why: Score = RRF · AxisMult · Grounding.
type Scored struct {
	Segment
	Number      int      // its citation, [1]…[n]
	Keys        []string // every feedback key it covers, Key first: merged neighbours add theirs
	Also        []string // other paths holding the same text, cited once
	Score       float64
	RRF         float64
	AxisMult    float64
	Grounding   float64
	VectorRank  int // 1-based in its source; 0 when the vector search missed it
	KeywordRank int
	Pinned      bool
	Reason      string // why a pinned segment is in, e.g. "checked" or "stage 1"; empty for retrieval's own choice
	Tokens      int    // estimated
}

// Hold notes the classes of segments a run puts before a model on ctx's
// dataclass.Holder (forge 64f-2).
func Hold(ctx context.Context, segments []Scored) {
	for _, s := range segments {
		dataclass.Note(ctx, s.Class)
	}
}

// Higher is the more sensitive of two classes, empty counting as
// dataclass.Default: what a segment merged from both holds.
func Higher(a, b dataclass.Class) dataclass.Class {
	if a.Or(dataclass.Default).Rank() >= b.Or(dataclass.Default).Rank() {
		return a
	}
	return b
}
