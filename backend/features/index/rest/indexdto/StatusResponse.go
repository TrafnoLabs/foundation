package indexdto

import (
	"github.com/SgtFlame/foundation/backend/features/index/services/indexservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

type StatusResponse struct {
	rest.Status
	Model      string       `json:"model"`
	Dimensions int          `json:"dimensions"`
	Parts      []PartStatus `json:"parts"`
}

type PartStatus struct {
	ID      string `json:"id"`
	Running bool   `json:"running"`
	Waiting int    `json:"waiting"`
	Problem string `json:"problem,omitempty"`
}

// StatusResponseFrom converts the service's StatusResponse; its code is
// carried by the HTTP status rather than the body.
func StatusResponseFrom(resp indexservice.StatusResponse) StatusResponse {
	out := StatusResponse{Status: rest.StatusFrom(resp.Common), Model: resp.Model, Dimensions: resp.Dimensions, Parts: make([]PartStatus, 0, len(resp.Parts))}
	for _, p := range resp.Parts {
		out.Parts = append(out.Parts, PartStatus{ID: p.ID, Running: p.Running, Waiting: p.Waiting, Problem: p.Problem})
	}
	return out
}
