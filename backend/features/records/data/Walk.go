package data

import (
	"context"
	"encoding/json"
	"io"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/records"
)

// Walk gives every record of an entity type the principal may read, one at
// a time and in no order, however many there are (forge 88k-11): what a
// Find past the scan limit leaves out. It ends with fn's first error. A type
// the principal may not read has none.
func Walk(args features.ServiceArgs, d Deps, entity string, fn func(e records.EntityType, r Record) error) error {
	if !authz.Check(args.Context(), args.Principal, "record.read", records.Resource(args.Principal, entity)).Allowed {
		return nil
	}
	p, err := prepare(args, d, Query{Entity: entity})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(args.Context())
	defer cancel()
	entries, err := d.Projections.Watch(ctx, args.Principal.TenantID, Projector, p.e.ID+".*")
	if err != nil {
		return err
	}
	for e := range entries {
		if e == nil {
			return nil
		}
		var r Record
		if e.Deleted || json.Unmarshal(e.Value.Value, &r) != nil || !p.match(r) {
			continue
		}
		if err := fn(p.e, r); err != nil {
			return err
		}
	}
	if err := args.Context().Err(); err != nil {
		return err
	}
	return log.Code("records_cut_off").Errorf("the records of %s ended before the last", entity)
}

// OpenHeld opens a file a record's field holds, for whoever may read the
// record, however large it is. problem says why there is none.
func OpenHeld(args features.ServiceArgs, d Deps, by HeldBy, file string) (ref records.FileRef, content io.ReadCloser, problem string, err error) {
	return openHeld(args, d, by.Entity, by.Record, by.Field, file, 1<<62)
}
