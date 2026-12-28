package shared

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/mailbulk/ses"
	"github.com/gin-gonic/gin"
)

// Path is where Amazon tells of what happens to the messages, outside
// /api/v1 as the connections' own hooks are.
const Path = "/hooks/bulk-mail"

const maxBody = 256 << 10 // SNS's own limit

// Register serves Path.
func Register(router gin.IRouter, deps func() Deps) {
	router.POST(Path, func(c *gin.Context) {
		body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, maxBody))
		if err != nil {
			c.Status(http.StatusRequestEntityTooLarge)
			return
		}
		err = Receive(c.Request.Context(), deps(), body)
		var ce *connectors.Error
		switch {
		case err == nil:
			c.Status(http.StatusOK)
		case errors.As(err, &ce) && !ce.Retryable():
			log.Debug(c.Request.Context(), "a bulk mail notice was refused: %v", err)
			c.Status(http.StatusForbidden)
		default: // SNS sends it again
			log.Error(c.Request.Context(), err, "a bulk mail notice could not be taken in")
			c.Status(http.StatusServiceUnavailable)
		}
	})
}

// Receive takes in one notice from Amazon: it is given to the connection
// that sent the message, and a bounce or a complaint is counted. The same
// notice again changes nothing.
func Receive(ctx context.Context, d Deps, body []byte) error {
	if d.Relay == nil || !d.Here(ctx) {
		return connectors.Errorf(connectors.CodeInvalid, "there is no bulk mail here")
	}
	r, ok, err := d.Relay(ctx)
	if err != nil {
		return err
	}
	st, serr := ses.SettingsOf(r.Settings)
	if !ok || serr != nil || st.TopicArn == "" {
		return connectors.Errorf(connectors.CodeInvalid, "there is no bulk mail here")
	}
	m, err := d.SES.Accept(calling(ctx), st.TopicArn, body)
	if err != nil || m == nil {
		return err
	}
	tags := ses.TagsOf(*m)
	tenant, err := strconv.ParseUint(tags[tagTenant], 10, 64)
	if err != nil || tags[tagConnection] == "" {
		return nil // sent by somebody else with the account
	}
	events, err := ses.EventsOf(tags[tagConnection], *m)
	if err != nil {
		return err
	}
	for _, e := range events {
		if d.Emit != nil {
			if err := d.Emit(ctx, tenant, tags[tagConnection], e); err != nil {
				return err
			}
		}
		var p struct{ Type string }
		_ = json.Unmarshal(e.Payload, &p)
		if e.Name == "complained" || e.Name == "bounced" && p.Type == "permanent" {
			if err := d.cameBack(ctx, tenant, e.ID, e.Name == "complained"); err != nil {
				return err
			}
		}
	}
	return nil
}
