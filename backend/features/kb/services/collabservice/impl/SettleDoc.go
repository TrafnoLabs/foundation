package impl

import (
	"net/http"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
)

const (
	settleWithin = 5 * time.Second
	settleAtMost = 30 * time.Second
	settleEvery  = 50 * time.Millisecond
)

// SettleDoc waits until the room of a document holds nothing unsaved
// (forge 97c-2). A document nobody has open is settled as it is. Updates
// that arrive meanwhile are waited for too, so somebody who types on is
// answered with Settled false rather than with a text cut in the middle.
func (s *service) SettleDoc(args collabservice.SettleDocArgs) collabservice.SettleDocResponse {
	sa := args.ServiceArgs
	fail := func(f *features.ServiceResponse) collabservice.SettleDocResponse {
		return collabservice.SettleDocResponse{Common: *f}
	}
	var kind collabservice.DocumentKind
	ok := false
	if s.kinds != nil {
		kind, ok = s.kinds(args.Kind)
	}
	if !ok {
		return fail(sa.Fail(http.StatusBadRequest, log.Code("unknown_document_kind").Errorf("there is no document kind %q", args.Kind)))
	}
	d, failed := kind.Open(sa, args.Ref)
	if failed != nil {
		return fail(failed)
	}
	if _, failed = d.Access(sa); failed != nil {
		return fail(failed)
	}
	key := otherDoc{d: d}.key()
	if fd, isFile := d.(collabservice.FileDocument); isFile {
		key = fd.File()
	}
	within := args.Within
	if within <= 0 {
		within = settleWithin
	}
	end := time.Now().Add(min(within, settleAtMost))
	tick := time.NewTicker(settleEvery)
	defer tick.Stop()
	for {
		s.mu.Lock()
		r := s.byPath[key]
		s.mu.Unlock()
		if r == nil || r.settled() {
			return collabservice.SettleDocResponse{Common: features.OK(), Settled: true}
		}
		if time.Now().After(end) {
			return collabservice.SettleDocResponse{Common: features.OK()}
		}
		select {
		case <-tick.C:
		case <-sa.Context().Done():
			return fail(sa.Fail(http.StatusGatewayTimeout, log.Code("settle_ended").Wrap(sa.Context().Err())))
		}
	}
}
