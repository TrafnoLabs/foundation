package volumehandlers

import (
	"github.com/SgtFlame/foundation/backend/features/kb/rest/volumedto"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// The handlers of a PDF's scanned pages, read by an AI model once a person
// has seen what it may cost (forge 84c-2).

// QuoteScan handles POST /api/v1/kb/files/scan/quote.
func (vh *VolumeHandler) QuoteScan(c *gin.Context) {
	var req volumedto.ScanRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := vh.service.QuoteScan(req.ToQuoteArgs(args))
	c.JSON(int(resp.Common.Code), volumedto.QuoteScanResponseFrom(resp))
}

// StartScan handles POST /api/v1/kb/files/scan/start.
func (vh *VolumeHandler) StartScan(c *gin.Context) {
	var req volumedto.ScanRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := vh.service.StartScan(req.ToStartArgs(args))
	c.JSON(int(resp.Common.Code), volumedto.StartScanResponseFrom(resp))
}

// StopScan handles POST /api/v1/kb/files/scan/stop.
func (vh *VolumeHandler) StopScan(c *gin.Context) {
	var req volumedto.ScanRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := vh.service.StopScan(req.ToStopArgs(args))
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}

// SetScanRule handles POST /api/v1/kb/volumes/scans.
func (vh *VolumeHandler) SetScanRule(c *gin.Context) {
	var req volumedto.SetScanRuleRequest
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	resp := vh.service.SetScanRule(req.ToArgs(args))
	c.JSON(int(resp.Common.Code), rest.StatusFrom(resp.Common))
}
