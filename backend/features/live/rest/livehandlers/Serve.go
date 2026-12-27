package livehandlers

import (
	"context"
	"errors"
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/live/services/liveservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"
)

// Serve handles GET /api/v1/live, upgrading it to the live connection's
// WebSocket. The route needs a session (rest.RequireUser), so a browser
// whose session expired gets 401 session_expired, signs in again and
// reconnects.
func (lh *LiveHandler) Serve(c *gin.Context) {
	ws, err := websocket.Accept(c.Writer, c.Request, nil)
	if err != nil {
		return // Accept has already responded
	}
	ws.SetReadLimit(16 << 20)
	args := rest.Args(c)
	// The request's context ends with the upgrade's handler, so the
	// connection keeps its values but not its cancellation
	args.Ctx = context.WithoutCancel(args.Context())
	ctx, cancel := context.WithCancel(args.Ctx)
	defer cancel()
	args.Ctx = ctx
	resp := lh.service.Serve(liveservice.ServeArgs{ServiceArgs: args, Socket: socket{ws}})
	if resp.Common.Code >= 300 {
		ws.Close(websocket.StatusCode(4000+int(resp.Common.Code)), resp.Common.Message)
		return
	}
	ws.Close(websocket.StatusNormalClosure, "")
}

// socket adapts a WebSocket to liveservice.Socket.
type socket struct {
	ws *websocket.Conn
}

func (s socket) Read(ctx context.Context) (bool, []byte, error) {
	typ, msg, err := s.ws.Read(ctx)
	return typ == websocket.MessageBinary, msg, err
}

func (s socket) Write(ctx context.Context, binary bool, msg []byte) error {
	typ := websocket.MessageText
	if binary {
		typ = websocket.MessageBinary
	}
	return s.ws.Write(ctx, typ, msg)
}

// Ping is a WebSocket ping, which a browser answers by itself, also for a
// tab in the background whose timers it has slowed down.
func (s socket) Ping(ctx context.Context) error { return s.ws.Ping(ctx) }

// Guest handles a guest's live connection (forge 68d-1): GET
// /api/v1/guest/live on the guest host, signed in by the guest session
// authenticate reads. Each frame names the tenant it runs in, allowed
// where guests says the user is a guest.
func Guest(service func() liveservice.Service, authenticate func(*http.Request) (features.Principal, error), guests liveservice.Guests) gin.HandlerFunc {
	return func(c *gin.Context) {
		p, err := authenticate(c.Request)
		if err != nil || !p.Guest || p.UserID == 0 {
			code := "unauthenticated"
			if errors.Is(err, identity.ErrExpired) {
				code = "session_expired"
			}
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"errorCode": code, "message": "sign in as a guest first"})
			return
		}
		ws, err := websocket.Accept(c.Writer, c.Request, nil)
		if err != nil {
			return
		}
		ws.SetReadLimit(1 << 20)
		args := rest.Args(c)
		args.Principal = p
		args.Ctx = context.WithoutCancel(args.Context())
		ctx, cancel := context.WithCancel(args.Ctx)
		defer cancel()
		args.Ctx = ctx
		resp := service().Serve(liveservice.ServeArgs{ServiceArgs: args, Socket: socket{ws}, Guests: guests})
		if resp.Common.Code >= 300 {
			ws.Close(websocket.StatusCode(4000+int(resp.Common.Code)), resp.Common.Message)
			return
		}
		ws.Close(websocket.StatusNormalClosure, "")
	}
}
