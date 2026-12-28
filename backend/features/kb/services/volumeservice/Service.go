package volumeservice

import (
	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
)

// Service navigates the knowledge base root and turns folders into volumes.
type Service interface {
	ListFolder(args ListFolderArgs) ListFolderResponse
	MakeFolder(args MakeFolderArgs) MakeFolderResponse
	RemoveFolder(args RemoveFolderArgs) RemoveFolderResponse
	CreateVolume(args CreateVolumeArgs) CreateVolumeResponse
	CreateFile(args CreateFileArgs) CreateFileResponse
	// SetClass sets a Volume's data class (forge 64f-2), which the model
	// policy reads; it needs volume.classify.
	SetClass(args SetClassArgs) SetClassResponse
	// SetClosed closes a Volume to AI, or opens it again (forge 81c-1): what
	// a closed Volume holds is read by no model, not even one that makes
	// vectors for search, whatever the model policy says. It needs
	// volume.write, since it is for those who write there to say. Only Go
	// code calls it, for an app's own switch.
	SetClosed(args SetClosedArgs) SetClosedResponse
	// Deploy makes a managed Volume (forge 170j-6, Managed.go) hold
	// exactly the given files: the global tenant's when Global, else the
	// caller's tenant's. It needs volume.deploy on app (a Super
	// Administrator).
	Deploy(args DeployArgs) DeployResponse
	// ReadPicture reads a picture kept in a Volume (Pictures.go, forge
	// 170j-11), which its pages show, for whoever may read the Volume.
	ReadPicture(args ReadPictureArgs) ReadPictureResponse
}

// FileTypes are the content types CreateFile accepts: markdown (.md),
// document (.doc.json, a ProseMirror doc, forge 35a-1) and sheet
// (.sheet.json, a workbook, forge 80a-4; Documents.go).
var FileTypes = []string{"markdown", "document", "sheet"}

type ListFolderArgs struct {
	features.ServiceArgs
	Path kbservice.VolumePath
}

type FolderEntry struct {
	Name     string
	IsVolume bool
	Class    dataclass.Class // a Volume's data class; empty for a folder
	Closed   bool            // a Volume closed to AI (forge 81c-1)
}

type FileEntry struct {
	Name string // without the extension
	Type string // content type, e.g. "markdown"
}

type ListFolderResponse struct {
	Common   features.ServiceResponse
	IsVolume bool // whether the listed folder itself is a volume
	ReadOnly bool // whether it lies in a mirrored or managed Volume, which nobody changes here
	// Class is the data class of the Volume holding the listed folder
	Class   dataclass.Class
	Closed  bool // whether that Volume is closed to AI (forge 81c-1)
	Folders []FolderEntry
	Files   []FileEntry
}

type MakeFolderArgs struct {
	features.ServiceArgs
	Path kbservice.VolumePath
}

type MakeFolderResponse struct {
	Common features.ServiceResponse
}

type RemoveFolderArgs struct {
	features.ServiceArgs
	Path kbservice.VolumePath
}

type RemoveFolderResponse struct {
	Common features.ServiceResponse
}

type CreateVolumeArgs struct {
	features.ServiceArgs
	Path kbservice.VolumePath
}

type CreateVolumeResponse struct {
	Common   features.ServiceResponse
	VolumeID uint64
}

type CreateFileArgs struct {
	features.ServiceArgs
	Path kbservice.VolumePath // the folders down to the file's name, without its extension
	Type string               // one of FileTypes
	// Content is the new file's text; empty makes an empty file (an empty
	// document for a document, whose Content is a document file or a bare
	// ProseMirror doc).
	Content string
}

type CreateFileResponse struct {
	Common features.ServiceResponse
}

type SetClassArgs struct {
	features.ServiceArgs
	Path  kbservice.VolumePath // the Volume's folder
	Class dataclass.Class
}

type SetClassResponse struct {
	Common features.ServiceResponse
}

type SetClosedArgs struct {
	features.ServiceArgs
	VolumeID uint64 // in the caller's own tenant
	Closed   bool
}

type SetClosedResponse struct {
	Common  features.ServiceResponse
	Changed bool // false when it was so already
}

type DeployArgs struct {
	features.ServiceArgs
	Name   string // the Volume's folder under managed/
	Title  string
	Global bool // the global tenant's, read by every member of every tenant
	Class  dataclass.Class
	Files  []ManagedFile
	Apps   map[string]string   // the file documenting an application, by app id (forge 170j-8)
	Guides map[string][]string // the applications a guide is about, by its path without the extension (forge 170j-12)
	DryRun bool
	Add    bool // only adds Files, for pictures sent ahead (forge 170j-11)
}

type DeployResponse struct {
	Common    features.ServiceResponse
	VolumeID  uint64
	Version   string
	Written   []string
	Removed   []string
	Unchanged []string
}

type ReadPictureArgs struct {
	features.ServiceArgs
	Path string // from the caller's root, with '/', e.g. managed/axiom-docs/crm-board.jpg
}

type ReadPictureResponse struct {
	Common features.ServiceResponse
	Type   string // its content type, told from its bytes
	Data   []byte
}
