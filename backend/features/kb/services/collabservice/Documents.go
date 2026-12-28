package collabservice

import (
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// Document is text a room edits other than a volume file (forge 07l): a
// record's markdown field. Its kind, a DocumentKind another feature
// contributes, opens it. The room seeds the shared text from Load and the
// writer's saves go through Save, as the writer's principal.
type Document interface {
	// Key names the document: everyone opening the same one shares a room.
	Key() string
	// Name is how logs and errors name it.
	Name() string
	// Load is its text now, read as args' principal.
	Load(args features.ServiceArgs) (string, error)
	// Save stores text as args' principal.
	Save(args features.ServiceArgs, text string) error
	// Access reports whether args' principal may read it (nil) or not
	// (the failure), and whether they may only read it.
	Access(args features.ServiceArgs) (readOnly bool, failed *features.ServiceResponse)
}

// FileDocument is a Document that is a Volume file opened another way,
// such as a docs page (forge 35a-3): it shares the file's room, so people
// opening the file and people opening the page edit one document, and the
// room lets in whoever either way lets in. Load and Save are not used:
// the room reads and writes the file.
type FileDocument interface {
	Document
	// File is the file's absolute path, and FileType its Volume file type
	// (markdown or document).
	File() string
	FileType() string
}

// Suggester is a Document some may only suggest in (forge 35b-3: a docs
// page's Commenter). Such a connection's edits are relayed, and a save
// holding only their edits since the last one must differ from the file by
// suggestions alone (prosemirror.SuggestionsOnly), else it is refused, the
// room is reset and they are dropped. The server stays CRDT-blind: a save
// that also holds a writer's edits is not checked. Only document files
// (ProseMirror) take suggestions; for others it is read-only.
type Suggester interface {
	// SuggestOnly reports whether args' principal, whom Access lets only
	// read, may suggest.
	SuggestOnly(args features.ServiceArgs) bool
}

// ForGuests is a Document a guest may be let into (forge 83d-1), when its
// Access lets them. Every other document, and every file, is closed to
// guests whatever they read.
type ForGuests interface {
	Guests() bool
}

// DocumentKind opens documents of one kind from a reference, e.g.
// {"entity": "note", "id": "…", "field": "body"} for kind "record".
type DocumentKind struct {
	extensions.Descriptor // ID is the kind
	Description           string
	Open                  func(args features.ServiceArgs, ref json.RawMessage) (Document, *features.ServiceResponse)
}

// DocumentKinds is the collab.document point.
var DocumentKinds = extensions.NewPoint[DocumentKind]("collab.document", "Kinds of text other than volume files that collaboration rooms edit, such as a record's markdown field")

// OpenDocArgs opens the room of a document of a kind.
type OpenDocArgs struct {
	features.ServiceArgs
	Kind string
	Ref  json.RawMessage
}
