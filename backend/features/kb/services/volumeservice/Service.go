package volumeservice

import (
	"io"
	"time"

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

	// What a person adds as it is, a PDF or a Word file (forge 84b-2,
	// Uploads.go). Each needs volume.write in the folder, but ReadFile and
	// FileSpace.

	// UploadPiece keeps one piece of a file on its way into a folder.
	//svc:local
	UploadPiece(args UploadPieceArgs) UploadPieceResponse
	// AddFile puts an upload's pieces into a folder as one file, once its
	// bytes are what its name says. A name that is taken is refused (409
	// file_exists) unless Taken says what to do; the pieces are then kept, so
	// the answer costs no second upload.
	AddFile(args AddFileArgs) AddFileResponse
	// RenameFile gives an added file another name in its folder.
	RenameFile(args RenameFileArgs) RenameFileResponse
	// DeleteFile removes an added file for good.
	DeleteFile(args DeleteFileArgs) DeleteFileResponse
	// ReadAgain has an added file read again, such as one that could not be
	// (forge 84b-3).
	ReadAgain(args ReadAgainArgs) ReadAgainResponse
	// ReadFile opens an added file for whoever may read its Volume.
	//svc:local
	ReadFile(args ReadFileArgs) ReadFileResponse

	// A PDF by its pages, for whoever may read its Volume (Pages.go, forge
	// 84c-1). None of these gives the file itself to a browser.

	// OpenPages is what a viewer needs before it shows a page.
	OpenPages(args OpenPagesArgs) OpenPagesResponse
	// ReadPage is a page's words and where they stand.
	ReadPage(args ReadPageArgs) ReadPageResponse
	// DrawPage is the picture of a page.
	DrawPage(args DrawPageArgs) DrawPageResponse
	// FindInPages is where words are.
	FindInPages(args FindInPagesArgs) FindInPagesResponse
	// ReadDocument is what a Word file holds, to read.
	ReadDocument(args ReadDocumentArgs) ReadDocumentResponse
	// MarkPassage is where a cited passage is, and the sentence of it that
	// says what was claimed.
	MarkPassage(args MarkPassageArgs) MarkPassageResponse

	// The scanned pages of a PDF, read by an AI model (Scans.go, forge
	// 84c-2). Each needs volume.write.

	// QuoteScan is what reading a file's scanned pages may cost at most.
	QuoteScan(args QuoteScanArgs) QuoteScanResponse
	// StartScan has them read, and StopScan read no more of them; what was
	// read stays.
	StartScan(args StartScanArgs) StartScanResponse
	StopScan(args StopScanArgs) StopScanResponse
	// SetScanRule has a Volume's scans read as they arrive, up to a number of
	// pages in a month, at the caller's cost.
	SetScanRule(args SetScanRuleArgs) SetScanRuleResponse
	// TakeScan gives a page's job the page's pictures, and KeepScan keeps what
	// the model read.
	TakeScan(args TakeScanArgs) TakeScanResponse
	KeepScan(args KeepScanArgs) KeepScanResponse

	// FileSpace is how much the added files of the caller's tenant take
	// together, and how large one may be.
	FileSpace(args FileSpaceArgs) FileSpaceResponse
}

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
	Name     string // without the extension
	Type     string // content type, e.g. "markdown"
	Size     int64
	Modified time.Time
	// Reading is how reading a PDF or Word file stands (forge 84b-3), nil for
	// other files
	Reading *KeptState
	// Scan is how a model reads its scanned pages, nil when nobody asked
	Scan *ScanProgress
}

type ListFolderResponse struct {
	Common   features.ServiceResponse
	IsVolume bool // whether the listed folder itself is a volume
	ReadOnly bool // whether it lies in a mirrored or managed Volume, which nobody changes here
	Writes   bool // whether the caller may add to it and change what it holds
	// Class is the data class of the Volume holding the listed folder
	Class  dataclass.Class
	Closed bool // whether that Volume is closed to AI (forge 81c-1)
	// ScanRule is that Volume's (forge 84c-2), and ScanPages how many pages it
	// had read this month
	ScanRule  *ScanRule
	ScanPages int
	Folders   []FolderEntry
	Files     []FileEntry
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
	Type string               // one of FileTypes that can be made here (FileType.Make)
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

// UploadPieceArgs are the piece at Index, from 0, of an upload whose id the
// sender made. Every piece but the last is PieceSize bytes.
type UploadPieceArgs struct {
	features.ServiceArgs
	Path    kbservice.VolumePath // the folder the file goes into
	Upload  string
	Index   int
	Content io.Reader
}

type UploadPieceResponse struct {
	Common features.ServiceResponse
}

// What AddFile does when the name is taken.
const (
	TakenAsk     = ""         // refuse, for the person to be asked
	TakenReplace = "replace"  // take the other's place
	TakenBoth    = "keepBoth" // keep both, this one as "Name 2"
)

type AddFileArgs struct {
	features.ServiceArgs
	Path   kbservice.VolumePath // the folder
	Name   string               // the file's name with its extension, as its person has it (CleanName)
	Upload string
	Size   int64
	Taken  string
}

type AddFileResponse struct {
	Common features.ServiceResponse
	File   FileEntry // under the name it was given
}

type RenameFileArgs struct {
	features.ServiceArgs
	Path kbservice.VolumePath // the file, without its extension
	Type string
	Name string // its new name, without the extension
}

type RenameFileResponse struct {
	Common features.ServiceResponse
	File   FileEntry
}

type DeleteFileArgs struct {
	features.ServiceArgs
	Path kbservice.VolumePath
	Type string
}

type DeleteFileResponse struct {
	Common features.ServiceResponse
}

type ReadAgainArgs struct {
	features.ServiceArgs
	Path kbservice.VolumePath // the file, without its extension
	Type string
}

type ReadAgainResponse struct {
	Common features.ServiceResponse
}

type ReadFileArgs struct {
	features.ServiceArgs
	Path kbservice.VolumePath
	Type string
}

type ReadFileResponse struct {
	Common  features.ServiceResponse
	Name    string // with its extension
	Entry   FileEntry
	Content io.ReadSeekCloser // the caller closes it
}

type FileSpaceArgs struct {
	features.ServiceArgs
}

type FileSpaceResponse struct {
	Common  features.ServiceResponse
	Files   int
	Bytes   int64
	MaxFile int64 // the largest file taken, in bytes
}
