package impl

import (
	"context"
	"net/http"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
)

// Collaborate joins args.Conn to the file's room and relays its messages until
// the connection ends. An unknown FileID (the room was dropped, e.g. after a
// restart) is a 404: the client must open the file again.
func (s *service) Collaborate(args collabservice.CollaborateArgs) collabservice.CollaborateResponse {
	r := s.room(args.FileID)
	if r == nil {
		return collabservice.CollaborateResponse{Common: *args.Fail(http.StatusNotFound, errNotOpen())}
	}
	if r.tenant != 0 && r.tenant != args.Principal.TenantID && args.ArgsFor != nil {
		// A document opened in the global tenant, joined from a member's
		// own connection (forge 68f-2)
		as, refused := args.ArgsFor(r.tenant)
		if refused != nil {
			return collabservice.CollaborateResponse{Common: *refused}
		}
		args.ServiceArgs = as
	}
	if args.Principal.Guest && !r.guests {
		return collabservice.CollaborateResponse{Common: *notForGuests(args.ServiceArgs)}
	}
	readOnly, suggestOnly, failed := r.mayChange(args.ServiceArgs)
	if failed != nil {
		return collabservice.CollaborateResponse{Common: *failed}
	}

	ctx, cancel := context.WithCancel(args.Context())
	defer cancel()
	c := newClient(args.Conn, cancel)
	c.readOnly, c.suggestOnly, c.args = readOnly, suggestOnly, args.ServiceArgs
	go c.writeLoop(ctx)
	go r.keepLooking(ctx, c)

	if err := r.join(c); err != nil {
		r.leave(c)
		return collabservice.CollaborateResponse{Common: *args.Fail(http.StatusInternalServerError, err)}
	}
	defer r.leave(c)
	if s.room(args.FileID) != r {
		// The room was dropped while we were joining it
		return collabservice.CollaborateResponse{Common: *args.Fail(http.StatusNotFound, errNotOpen())}
	}

	for {
		msg, err := args.Conn.Read(ctx)
		if err != nil {
			if failed := c.closeWith.Load(); failed != nil {
				return collabservice.CollaborateResponse{Common: *failed}
			}
			return collabservice.CollaborateResponse{Common: features.OK()}
		}
		r.handle(c, msg)
	}
}

// lookAgain is how often a room asks whether those in it may still be there.
var lookAgain = 5 * time.Second

// keepLooking drops c once it may no longer read the document (forge 83c-1):
// somebody a thing was shared with, and is no more, gets nothing further of
// it however their browser behaves. One who may do more or less than when
// they joined opens it again.
func (r *room) keepLooking(ctx context.Context, c *client) {
	t := time.NewTicker(lookAgain)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		readOnly, suggestOnly, failed := r.mayChange(c.args)
		switch {
		case ctx.Err() != nil:
			return
		case failed != nil && failed.Code >= http.StatusInternalServerError:
			// it could not be told; ask again
		case failed != nil:
			c.drop(failed)
			return
		case readOnly != c.readOnly || suggestOnly != c.suggestOnly:
			c.drop(c.args.Fail(http.StatusNotFound, errNotOpen()))
			return
		}
	}
}

func notForGuests(args features.ServiceArgs) *features.ServiceResponse {
	return args.Fail(http.StatusForbidden, log.Code("not_for_guests").Public("guests cannot open this").New("a guest opened a document closed to guests"))
}

func errNotOpen() error {
	return log.Code("file_not_open").New("file is no longer open")
}
