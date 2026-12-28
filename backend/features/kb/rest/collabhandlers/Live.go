package collabhandlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"sync"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/kb/rest/collabdto"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// JoinFrame → collab.join: joins the file's room on a channel the browser
// chose; the room's y-websocket messages then travel as binary frames on
// that channel. LeaveFrame → collab.leave leaves it.
type JoinFrame struct {
	Channel uint32 `json:"channel"`
	FileID  uint64 `json:"fileId,string"`
}

type LeaveFrame struct {
	Channel uint32 `json:"channel"`
}

// ClosedFrame ← collab.closed: the room ended the channel. Code is 4000 +
// the HTTP status of a failure (4404: the room was dropped, open the file
// again), or 1000.
type ClosedFrame struct {
	Type    string `json:"type"` // collab.closed
	Channel uint32 `json:"channel"`
	Code    int    `json:"code"`
	Message string `json:"message,omitempty"`
}

// ContributeLive carries collaboration rooms over the live connection, each
// on its own channel, given the service once made. It replaces the room's
// own WebSocket (001-ServerUI question 8).
func ContributeLive(reg *extensions.Registry, service func() collabservice.Service) {
	live.Extensions.Register(reg, live.Extension{
		Descriptor: extensions.Descriptor{ID: "collab", Source: "kb"},
		Frames:     []string{"collab.join", "collab.leave"},
		// A guest joins the rooms of documents open to guests alone (forge
		// 83d-1, collabservice.ForGuests), in the tenant the document is in
		Guests: true,
		Attach: func(c live.Conn) live.ConnHandler {
			return &collabConn{c: c, service: service(), rooms: map[uint32]context.CancelFunc{}}
		},
	})
	// Opening a document's room over the live connection, for guests, whose
	// session reaches none of the members' REST routes (forge 83d-1).
	live.Calls.Register(reg, live.Call{
		Descriptor:  extensions.Descriptor{ID: OpenDocCall, Source: "kb"},
		Title:       "Open a document together",
		Description: "Opens the collaboration room of a document that is no file, such as a record's spreadsheet field: {kind, ref}. Ends with one opened event {fileId, readOnly, suggestOnly}; the room is joined with collab.join.",
		Guests:      true,
		Run: func(c live.CallRun) *features.ServiceResponse {
			var req collabdto.OpenDocRequest
			if err := json.Unmarshal(c.Args, &req); err != nil {
				return c.Fail(http.StatusBadRequest, errors.New("name the document"))
			}
			resp := service().OpenDoc(req.ToArgs(c.ServiceArgs))
			if resp.Common.Code >= 300 {
				return &resp.Common
			}
			c.Emit("opened", collabdto.OpenFileResponseFrom(resp))
			return nil
		},
	})
}

// OpenDocCall is the live call that opens a document's room.
const OpenDocCall = "collab.openDoc"

type collabConn struct {
	c       live.Conn
	service collabservice.Service
	mu      sync.Mutex
	rooms   map[uint32]context.CancelFunc
}

func (cc *collabConn) Handle(frameType string, raw json.RawMessage) {
	switch frameType {
	case "collab.join":
		var f JoinFrame
		if json.Unmarshal(raw, &f) != nil {
			return
		}
		cc.join(f)
	case "collab.leave":
		var f LeaveFrame
		if json.Unmarshal(raw, &f) == nil {
			cc.leave(f.Channel)
		}
	}
}

func (cc *collabConn) join(f JoinFrame) {
	args := cc.c.Args()
	ctx, cancel := context.WithCancel(args.Context())
	cc.mu.Lock()
	if old := cc.rooms[f.Channel]; old != nil {
		old()
	}
	cc.rooms[f.Channel] = cancel
	cc.mu.Unlock()
	ch := &channel{c: cc.c, id: f.Channel, in: make(chan []byte, 256)}
	cc.c.OnBinary(f.Channel, func(payload []byte) {
		msg := append([]byte(nil), payload...)
		select {
		case ch.in <- msg:
		default:
			cancel() // a client sending faster than the room reads is dropped
		}
	})
	args.Ctx = ctx
	go func() {
		defer func() {
			cc.c.CloseChannel(f.Channel)
			cc.mu.Lock()
			delete(cc.rooms, f.Channel)
			cc.mu.Unlock()
			cancel()
		}()
		resp := cc.service.Collaborate(collabservice.CollaborateArgs{ServiceArgs: args, FileID: f.FileID, Conn: ch, ArgsFor: func(tenant uint64) (features.ServiceArgs, *features.ServiceResponse) {
			as, refused := cc.c.ArgsFor(strconv.FormatUint(tenant, 10))
			if refused == nil {
				as.Ctx = ctx
			}
			return as, refused
		}})
		code, message := 1000, ""
		if resp.Common.Code >= 300 {
			code, message = 4000+int(resp.Common.Code), resp.Common.Message
		}
		if cc.c.Args().Context().Err() == nil {
			cc.c.Send(ClosedFrame{Type: "collab.closed", Channel: f.Channel, Code: code, Message: message})
		}
	}()
}

func (cc *collabConn) leave(channel uint32) {
	cc.mu.Lock()
	defer cc.mu.Unlock()
	if cancel := cc.rooms[channel]; cancel != nil {
		cancel()
	}
}

func (cc *collabConn) Close() {
	cc.mu.Lock()
	defer cc.mu.Unlock()
	for _, cancel := range cc.rooms {
		cancel()
	}
}

// channel adapts one live channel to collabservice.Conn.
type channel struct {
	c  live.Conn
	id uint32
	in chan []byte
}

// Read gives what the browser sent, in order. What had arrived when the
// channel was left is given before it ends: the last save of whoever closes
// a document is sent just before they leave it (forge 97c-2).
func (ch *channel) Read(ctx context.Context) ([]byte, error) {
	select {
	case b := <-ch.in:
		return b, nil
	default:
	}
	select {
	case b := <-ch.in:
		return b, nil
	case <-ctx.Done():
	}
	select {
	case b := <-ch.in:
		return b, nil
	default:
		return nil, errors.New("channel " + strconv.FormatUint(uint64(ch.id), 10) + " closed")
	}
}

func (ch *channel) Write(ctx context.Context, msg []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	ch.c.SendBinary(ch.id, msg)
	return nil
}
