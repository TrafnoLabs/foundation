package collabservice

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
	"github.com/SgtFlame/foundation/backend/features/text/sheet"
)

// Service lets several users edit one volume file together. Clients sync a Yjs
// document over the y-websocket protocol; the service relays it without
// decoding the CRDT, and one elected client (the writer) seeds and saves it.
type Service interface {
	OpenFile(args OpenFileArgs) OpenFileResponse
	// RenameFile gives a file made here another name in its folder, and
	// DeleteFile removes it for good (forge 89n). Its room, when it is open,
	// goes on under the new name or is closed: they are this service's, whose
	// rooms save the file. An added file's are volumeservice's.
	RenameFile(args RenameFileArgs) RenameFileResponse
	DeleteFile(args DeleteFileArgs) DeleteFileResponse
	// SaveText gives a markdown file another text whole, when it is still as
	// it was last seen (forge 77h-4: a document a program keeps). Open, its
	// writer does it, so that everyone there sees it.
	SaveText(args SaveTextArgs) SaveTextResponse
	// OpenDoc returns the room of a document of a kind (Documents.go): a
	// record's markdown field. Its FileID is joined as a file's is.
	OpenDoc(args OpenDocArgs) OpenFileResponse
	//svc:local
	Collaborate(args CollaborateArgs) CollaborateResponse
	// EditFile is Go-only (the kb.edit tool calls it), so it has no route.
	EditFile(args EditFileArgs) EditFileResponse
	// ProposeCells puts changes to a workbook's cells beside what they hold
	// (forge 80b-3), for a person to take or leave. Go-only (the
	// sheets.propose tool).
	ProposeCells(args ProposeCellsArgs) ProposeCellsResponse
	// EditDoc applies edits to a document of a kind (forge 18c: a
	// record's markdown field), through its room's writer while it is
	// open, else to the document. Go-only (the Edit text together node).
	EditDoc(args EditDocArgs) EditDocResponse
	// SuggestDoc applies edits to a rich-text document of a kind as
	// suggestions (forge 35b-5: a docs page), through its room's writer
	// while it is open, else to its file. Go-only (the docs.suggest tool).
	SuggestDoc(args SuggestDocArgs) SuggestDocResponse
	// RestoreDoc replaces a rich-text document of a kind with an earlier
	// one (forge 35b-4: restoring a docs page's version), through its
	// room's writer while it is open, so everyone sees it at once, else in
	// its file; a rich-text document of another kind (forge 170j-7) by its
	// own Save when no room is open. Go-only (the Restore version and
	// Restore document nodes).
	RestoreDoc(args RestoreDocArgs) RestoreDocResponse
	// SettleDoc waits until what people wrote in a document's room so far
	// is saved (forge 97c-2: Build it pressed right after typing), so that
	// the document is read as they see it. Go-only (the Settle document
	// node).
	SettleDoc(args SettleDocArgs) SettleDocResponse
}

// Conn is one client's message stream, independent of the transport.
type Conn interface {
	Read(ctx context.Context) ([]byte, error)
	Write(ctx context.Context, msg []byte) error
}

type OpenFileArgs struct {
	features.ServiceArgs
	Path kbservice.VolumePath // the folders down to the file's name, without its extension
	Type string               // content type, e.g. "markdown"
}

type OpenFileResponse struct {
	Common features.ServiceResponse
	FileID uint64 // the collaboration room; every user opening the same file gets the same ID
	// ReadOnly is set when the principal may read the Volume but not write
	// it: the room drops their edits, so the editor opens read-only.
	ReadOnly bool
	// SuggestOnly is set, with ReadOnly, when the principal may suggest
	// (forge 35b-3, Documents.go › Suggester): the editor opens in
	// suggesting mode and cannot leave it.
	SuggestOnly bool
}

// RenameFileArgs and DeleteFileArgs name a file as OpenFileArgs do. The
// principal must be able to write its Volume.
type RenameFileArgs struct {
	features.ServiceArgs
	Path kbservice.VolumePath
	Type string
	Name string // cleaned as an added file's (volumeservice.CleanBase)
}

type RenameFileResponse struct {
	Common features.ServiceResponse
	Name   string // the name it was given, without its extension
}

// SaveTextArgs is a file's new text, and the version (TextVersion) of the one
// it replaces.
type SaveTextArgs struct {
	features.ServiceArgs
	Path kbservice.VolumePath
	Text string
	Was  string
}

// SaveTextResponse says with Saved whether the file holds the text. When it
// was not as last seen, it is left alone and Version is what it holds.
type SaveTextResponse struct {
	Common  features.ServiceResponse
	Saved   bool
	Version string
	Live    bool // through the editor that has it open
}

// TextVersion names a file's text.
func TextVersion(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:16])
}

type DeleteFileArgs struct {
	features.ServiceArgs
	Path kbservice.VolumePath
	Type string
}

type DeleteFileResponse struct {
	Common features.ServiceResponse
}

type CollaborateArgs struct {
	features.ServiceArgs
	FileID uint64
	Conn   Conn
	// ArgsFor is what the connection runs as in another tenant (forge
	// 68f-2: a Global spaces administrator's member connection in the
	// global tenant), asked when the room's document was opened there;
	// nil keeps ServiceArgs
	ArgsFor func(tenant uint64) (features.ServiceArgs, *features.ServiceResponse)
}

// CollaborateResponse is returned once the connection ends.
type CollaborateResponse struct {
	Common features.ServiceResponse
}

// EditFileArgs applies find/replace edits to a file, in order. While the
// file is open the room's writer applies them to the shared document, so
// every editor sees them at once; otherwise the file itself is changed.
type EditFileArgs struct {
	features.ServiceArgs
	Path  kbservice.VolumePath // the folders down to the file's name, without its extension
	Type  string               // content type, e.g. "markdown"
	Edits []Edit
}

type EditFileResponse struct {
	Common features.ServiceResponse
	Live   bool // applied to the open document rather than the file
}

// ProposeCellsArgs proposes contents for a workbook's cells, by sheet id and
// sheet.ProposedKey. Version is the workbook's as it was read
// (sheet.File.Version): with rows or columns moved since, none is put in.
// The principal must be able to write the file.
type ProposeCellsArgs struct {
	features.ServiceArgs
	Path    kbservice.VolumePath // the folders down to the file's name, without its extension
	Version string
	Cells   map[string]map[string]sheet.Proposed
}

type ProposeCellsResponse struct {
	Common features.ServiceResponse
	Live   bool // put in the open workbook rather than its file
}

// EditDocArgs applies edits to a document of a kind: find/replace edits,
// or ranges of its saved text (Prepare). The principal must be able to
// write it. Each applies the edits that can apply and reports the others;
// without it one edit that cannot apply fails them all.
type EditDocArgs struct {
	features.ServiceArgs
	Kind  string
	Ref   json.RawMessage
	Edits []Edit
	Each  bool
}

type EditDocResponse struct {
	Common features.ServiceResponse
	Live   bool // applied to the open document rather than saved
	// Applied and Problems tell, per edit given, whether it applied and why not
	Applied  []bool
	Problems []string
}

// SuggestDocArgs suggests edits to a document of a kind that is a Volume
// document file (a FileDocument of type document): find/replace edits and
// blocks to add, all or none, as By's suggestions. The principal must be
// able to write it or to suggest in it.
type SuggestDocArgs struct {
	features.ServiceArgs
	Kind  string
	Ref   json.RawMessage
	Edits []prosemirror.SuggestEdit
	By    prosemirror.SuggestedBy
	// Direct applies the edits as plain changes, the suggestions accepted
	// at once (forge 62m-2a: a page keeper's edit), but only while nobody
	// has the document open and the caller may edit it; else they stay
	// suggestions, so nobody's text changes under their cursor.
	Direct bool
}

// RestoreDocArgs replaces a document's content with Doc, a document file
// or a bare ProseMirror doc; the principal must be able to write it.
type RestoreDocArgs struct {
	features.ServiceArgs
	Kind string
	Ref  json.RawMessage
	Doc  json.RawMessage
	// Expect, for a document file, is the SHA-256 (hex) of the file Doc was
	// made from (forge 81a-1: a page split in two). The document is left as
	// it is, 409 doc_changed, when its file is another by now or its room
	// holds changes not saved yet, so nobody's typing is lost.
	// With Expect and no Doc, only that is checked.
	Expect string
}

// SettleDocArgs names a document of a kind the principal may read, and how
// long to wait at most (5 seconds when 0, at most 30).
type SettleDocArgs struct {
	features.ServiceArgs
	Kind   string
	Ref    json.RawMessage
	Within time.Duration
}

type SettleDocResponse struct {
	Common  features.ServiceResponse
	Settled bool // false when it still holds something unsaved after Within
}

type RestoreDocResponse struct {
	Common features.ServiceResponse
	Live   bool // applied to the open document rather than its file
}

type SuggestDocResponse struct {
	Common features.ServiceResponse
	Live   bool // applied to the open document rather than its file
	Direct bool // applied as plain changes (Direct, when it could be)
}
