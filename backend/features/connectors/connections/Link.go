package connections

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
)

// LinkProvider starts the provider of tokens a link gave (forge 83b-1), in
// place of an OAuth provider's id: link:<type>.
const LinkProvider = "link:"

// IsLink tells whether tokens of this provider came from a link.
func IsLink(provider string) bool { return strings.HasPrefix(provider, LinkProvider) }

// AskLink asks a connection's adapter to sign it in on a page of its
// service: cx.link. Only connectors/oauth, which checks who asks, and the
// cleaning up of a deleted connection call it.
func AskLink(ctx context.Context, d Deps, tenant uint64, c Connection, req connectors.LinkRequest) connectors.LinkReply {
	if d.Dispatcher == nil || d.Dispatcher.NC == nil {
		return connectors.LinkReply{Error: connectors.Errorf(connectors.CodeUnavailable, "no connector bus")}
	}
	raw, _ := json.Marshal(req)
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	m, err := d.Dispatcher.NC.RequestWithContext(ctx, connectors.LinkSubject(tenant, c.Type, c.ID), raw)
	if err != nil {
		return connectors.LinkReply{Error: connectors.Errorf(connectors.CodeUnavailable, "nothing signs connection %s in right now; try again", c.Name)}
	}
	var rep connectors.LinkReply
	if err := json.Unmarshal(m.Data, &rep); err != nil {
		return connectors.LinkReply{Error: connectors.Errorf(connectors.CodeUnavailable, "the service's answer is not readable")}
	}
	return rep
}
