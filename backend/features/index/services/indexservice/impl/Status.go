package impl

import (
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/embedservice"
	"github.com/SgtFlame/foundation/backend/features/index/services/indexservice"
)

// Status is what this process, which does the indexing, is doing.
func (s *service) Status(args indexservice.StatusArgs) indexservice.StatusResponse {
	if s.embedder == nil || s.stores == nil {
		return indexservice.StatusResponse{Common: *args.Fail(http.StatusServiceUnavailable, errNotConfigured())}
	}
	if f := manage(args.ServiceArgs); f != nil {
		return indexservice.StatusResponse{Common: *f}
	}
	desc := s.embedder.Describe(embedservice.DescribeArgs{ServiceArgs: args.ServiceArgs})
	if f := failed(desc.Common); f != nil {
		return indexservice.StatusResponse{Common: *f}
	}
	running, problem := s.settling.status()
	waiting := s.queue.len()
	resp := indexservice.StatusResponse{Common: features.OK(), Model: desc.Model, Dimensions: desc.Dimensions}
	resp.Parts = append(resp.Parts, indexservice.PartStatus{ID: indexservice.PartVolumes, Running: running || waiting > 0, Waiting: waiting, Problem: problem})
	for _, p := range s.parts {
		resp.Parts = append(resp.Parts, p.status())
	}
	return resp
}
