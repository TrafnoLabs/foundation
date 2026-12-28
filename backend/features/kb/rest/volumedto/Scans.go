package volumedto

import (
	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/rest/kbdto"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// Scanned pages read by an AI model (forge 84c-2): volumeservice/Scans.go
// says what each thing is.

// ScanRequest names a PDF, without its extension.
type ScanRequest struct {
	Path kbdto.VolumePath `json:"path"`
}

func (r ScanRequest) ToQuoteArgs(args features.ServiceArgs) volumeservice.QuoteScanArgs {
	return volumeservice.QuoteScanArgs{ServiceArgs: args, Path: r.Path.ToVolumePath()}
}

func (r ScanRequest) ToStartArgs(args features.ServiceArgs) volumeservice.StartScanArgs {
	return volumeservice.StartScanArgs{ServiceArgs: args, Path: r.Path.ToVolumePath()}
}

func (r ScanRequest) ToStopArgs(args features.ServiceArgs) volumeservice.StopScanArgs {
	return volumeservice.StopScanArgs{ServiceArgs: args, Path: r.Path.ToVolumePath()}
}

type QuoteScanResponse struct {
	rest.Status
	Pages   int    `json:"pages"`
	Rest    int    `json:"rest,omitempty"`
	Model   string `json:"model,omitempty"`
	Most    string `json:"most,omitempty"`
	Refused string `json:"refused,omitempty"`
	Short   bool   `json:"short,omitempty"`
}

func QuoteScanResponseFrom(r volumeservice.QuoteScanResponse) QuoteScanResponse {
	return QuoteScanResponse{Status: rest.StatusFrom(r.Common), Pages: r.Pages, Rest: r.Rest,
		Model: r.Quote.Model, Most: r.Quote.Most, Refused: r.Quote.Refused, Short: r.Quote.Short}
}

type StartScanResponse struct {
	rest.Status
	Started bool `json:"started"`
}

func StartScanResponseFrom(r volumeservice.StartScanResponse) StartScanResponse {
	return StartScanResponse{Status: rest.StatusFrom(r.Common), Started: r.Started}
}

// ScanRule is a Volume's, and how many pages it had read this month.
type ScanRule struct {
	Pages int `json:"pages"`
	Read  int `json:"read"`
}

type SetScanRuleRequest struct {
	Path  kbdto.VolumePath `json:"path"` // the Volume's folder
	On    bool             `json:"on"`
	Pages int              `json:"pages,omitempty"`
}

func (r SetScanRuleRequest) ToArgs(args features.ServiceArgs) volumeservice.SetScanRuleArgs {
	return volumeservice.SetScanRuleArgs{ServiceArgs: args, Path: r.Path.ToVolumePath(), On: r.On, Pages: r.Pages}
}
