package impl

import (
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/services/recordservice"
	"github.com/samber/oops"
)

// Find reads one page of a query through the planner.
func (s *service) Find(args recordservice.FindArgs) recordservice.FindResponse {
	resource := records.Resource(args.Principal, args.Query.Entity)
	if err := authz.Check(args.Context(), args.Principal, "record.read", resource).Err("record.read", resource); err != nil {
		return recordservice.FindResponse{Common: *args.Fail(authz.Status, err)}
	}
	if args.ForModel {
		open, ok := data.OpenToAI(args.ServiceArgs, s.deps, args.Query.Entity, args.Query.Filter)
		if !ok {
			return recordservice.FindResponse{Common: *closedToAI(args.ServiceArgs)}
		}
		args.Query.Filter = open
	}
	res, err := data.Find(args.ServiceArgs, s.deps, args.Query)
	if err != nil {
		return recordservice.FindResponse{Common: *args.Fail(statusOf(err), err)}
	}
	if args.ForModel { // what is expanded from them
		res.Records = data.KeepOpen(args.ServiceArgs, s.deps, args.Query.Entity, res.Records)
	}
	return recordservice.FindResponse{Common: features.OK(), Result: res}
}

// closedToAI refuses a model records that all belong to a Volume closed to
// AI.
func closedToAI(args features.ServiceArgs) *features.ServiceResponse {
	return args.Fail(http.StatusForbidden, log.Code("closed_to_ai").Errorf("%s", volumeservice.ErrClosed.Error()))
}

// statusOf is a query error's HTTP status.
func statusOf(err error) uint16 {
	if o, ok := oops.AsOops(err); ok {
		switch o.Code() {
		case "entity_not_found":
			return http.StatusNotFound
		case "bad_filter", "bad_sort", "bad_cursor", "bad_expand", "bad_aggregate":
			return http.StatusBadRequest
		}
	}
	return http.StatusInternalServerError
}

// Aggregate computes an aggregation once.
func (s *service) Aggregate(args recordservice.AggregateArgs) recordservice.AggregateResponse {
	resource := records.Resource(args.Principal, args.Aggregation.Entity)
	if err := authz.Check(args.Context(), args.Principal, "record.read", resource).Err("record.read", resource); err != nil {
		return recordservice.AggregateResponse{Common: *args.Fail(authz.Status, err)}
	}
	if args.ForModel {
		open, ok := data.OpenToAI(args.ServiceArgs, s.deps, args.Aggregation.Entity, args.Aggregation.Filter)
		if !ok {
			return recordservice.AggregateResponse{Common: *closedToAI(args.ServiceArgs)}
		}
		args.Aggregation.Filter = open
	}
	sum, err := data.Summarize(args.ServiceArgs, s.deps, args.Aggregation)
	if err != nil {
		return recordservice.AggregateResponse{Common: *args.Fail(statusOf(err), err)}
	}
	return recordservice.AggregateResponse{Common: features.OK(), Summary: sum}
}
