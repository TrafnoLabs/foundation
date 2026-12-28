package volumeservice

import (
	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
)

// Pages of a PDF that are only pictures, or whose letters mean nothing, read
// by an AI model that sees them (forge 84c-2): a person is told what it may
// cost and says yes, then each page is a job of its own (kb/scans).

// MaxScanPages is how many pages one yes is for at most.
const MaxScanPages = 500

// ScanQuote is what reading pages may cost.
type ScanQuote struct {
	Model string // the title of the model that will see them
	Most  string // as whoever pays counts it: "$0.42", "42 credits"
	// Refused is why it cannot be done at all, for a person, and Code which
	// reason it is; empty when it can.
	Refused, Code string
	// Short is that the credits left may not be enough for all of it.
	Short bool
}

// Scanner prices the reading of pages and has it done.
type Scanner interface {
	// Quote is what reading pages of a file of a data class may cost at most;
	// pictures is how many each page is shown in.
	Quote(args features.ServiceArgs, class dataclass.Class, pictures []int) (ScanQuote, error)
	// Read asks for each page of an ask to be read, as the person who made
	// it. volume is where the file with this hash is.
	Read(args features.ServiceArgs, volume uint64, ask ScanAsk, hash string) error
}

// ScanProgress is how the reading of a file's scanned pages goes, as a list
// shows it.
type ScanProgress struct {
	Active  bool
	Of      int // the pages asked for
	Done    int // those read
	Missed  []int
	Message string // why it stopped by itself, or why the last page was given up
}

type QuoteScanArgs struct {
	features.ServiceArgs
	Path kbservice.VolumePath // the file, without its extension
}

type QuoteScanResponse struct {
	Common features.ServiceResponse
	Quote  ScanQuote
	Pages  int // how many would be read
	Rest   int // how many more there are, past MaxScanPages
}

type StartScanArgs struct {
	features.ServiceArgs
	Path kbservice.VolumePath
	// Auto is for the Volume's rule rather than a person's press: it is held
	// to the rule, and asks once for each file.
	Auto bool
}

type StartScanResponse struct {
	Common  features.ServiceResponse
	Started bool // false when it was being read already
}

type StopScanArgs struct {
	features.ServiceArgs
	Path kbservice.VolumePath
}

type StopScanResponse struct {
	Common features.ServiceResponse
}

// TakeScanArgs are a page's job asking for the page.
type TakeScanArgs struct {
	features.ServiceArgs
	VolumeID uint64
	Ask      string
	Page     int
}

type TakeScanResponse struct {
	Common features.ServiceResponse
	Wanted bool // false when there is nothing to do: read already, stopped, or gone
	Name   string
	Pages  int
	Class  dataclass.Class
	// Pictures are the page, a JPEG each, from top to bottom or left to right.
	Pictures [][]byte
}

// KeepScanArgs are what came of it.
type KeepScanArgs struct {
	features.ServiceArgs
	VolumeID uint64
	Ask      string
	Page     int
	Text     string // the model's answer
	Model    string
	Error    string // or why there is none
}

type KeepScanResponse struct {
	Common features.ServiceResponse
	Kept   bool
	Missed string // why the answer was not kept
}

type SetScanRuleArgs struct {
	features.ServiceArgs
	Path  kbservice.VolumePath // the Volume's folder
	On    bool
	Pages int // at most, in a month
}

type SetScanRuleResponse struct {
	Common features.ServiceResponse
}
