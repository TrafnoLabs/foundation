package volumeservice

import "github.com/SgtFlame/foundation/backend/features/events"

// FileOp is what happened to a volume file.
type FileOp int

const (
	FileCreated FileOp = iota
	FileChanged
	// FileAgain is a file nobody changed, but which what follows the files
	// must look at again: its Volume was closed to AI or opened (forge
	// 81c-1).
	FileAgain
	// FileMoved is a file under another name (FileEvent.From), with the bytes
	// it had; FileDeleted one that is gone (forge 84b-2).
	FileMoved
	FileDeleted
	// FileRead is a PDF or Word file whose text is kept now, or found to have
	// none (Kept.go, forge 84b-3).
	FileRead
)

// FileEvent tells subscribers (such as the index) that a volume file was
// created or written.
type FileEvent struct {
	Op   FileOp
	File string // absolute path
	// From is where a moved file was
	From string
	// By are the users whose edits a collaboration room's save holds
	// (forge 35b-4), when known
	By []uint64
	// Was is what the file held before a save, when whoever saved it knows
	// (forge 81d-1)
	Was []byte
}

// FileEvents carries FileEvents between the services that write volume files
// and those that react to them.
type FileEvents = *events.Bus[FileEvent]

func NewFileEvents() FileEvents {
	return events.NewBus[FileEvent]()
}
