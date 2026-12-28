package adapter

import (
	"context"
	"encoding/json"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/metrics"
	"github.com/nats-io/nats.go"
)

// Linker signs a connection in on a page its service makes for one person
// (forge 83b-1), for a type with a Link. The connection's settings hold
// accessToken when it was signed in before: a start then renews that
// sign-in, and its finish gives a token the service takes.
type Linker interface {
	// Start asks the service for a page. back is where the service sends the
	// browser when the person is done, and person names them to the service
	// without saying who they are. The session is what Finish needs.
	Start(ctx Context, conn Connection, back, person string) (page string, session json.RawMessage, err error)
	// Finish asks the service how it went: the token, and the account in
	// words a person knows (the bank's name). It is a notFound error while
	// the person has not finished. A finish may be asked twice and spends
	// what the service gives only once, so Foundation asks again only when
	// the first failed.
	Finish(ctx Context, conn Connection, session json.RawMessage) (token, account string, err error)
	// Unlink tells the service to forget the sign-in, before the
	// connection's secrets are.
	Unlink(ctx Context, conn Connection) error
}

func (s *server) linkSubjects() map[string][]string {
	out := map[string][]string{}
	for id, im := range s.impls {
		if im.Link == nil && im.Claim == nil {
			continue
		}
		if len(s.o.Tenants) == 0 {
			out[id] = []string{connectors.LinkSubjects(id)}
			continue
		}
		for _, t := range s.o.Tenants {
			out[id] = append(out[id], connectors.TenantLinkSubjects(t, id))
		}
	}
	return out
}

// link answers a sign-in's request from the bus, beside the calls.
func (s *server) link(m *nats.Msg) {
	s.wg.Add(1)
	s.sem <- struct{}{}
	go func() {
		defer func() { <-s.sem; s.wg.Done() }()
		raw, _ := json.Marshal(s.handleLink(m))
		_ = m.Respond(raw)
	}()
}

func (s *server) handleLink(m *nats.Msg) (rep connectors.LinkReply) {
	fail := func(code, format string, a ...any) connectors.LinkReply {
		return connectors.LinkReply{Error: connectors.Errorf(code, format, a...)}
	}
	tenant, typ, connection, err := connectors.ParseLinkSubject(m.Subject)
	if err != nil {
		return fail(connectors.CodeInvalid, "%v", err)
	}
	im, ok := s.impls[typ]
	if !ok || im.Link == nil && im.Claim == nil {
		return fail(connectors.CodeNotSupported, "%s signs nobody in", typ)
	}
	var req connectors.LinkRequest
	if err := json.Unmarshal(m.Data, &req); err != nil {
		return fail(connectors.CodeInvalid, "the request is not readable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	b := log.With("type", typ, "connection", connection)
	ctx = logging.WithContext(ctx, b)
	x := Context{Context: ctx, Args: features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(tenant)}, Connection: connection, Log: b, books: s.books}
	defer func() {
		if r := recover(); r != nil {
			metrics.Panicked(x, "connector", typ+" Linker", r)
			rep = fail(connectors.CodeUnavailable, "%s failed", typ)
		}
	}()
	conn, err := s.resolve(x, tenant, typ, connection)
	if err != nil {
		return connectors.LinkReply{Error: connectors.AsError(err)}
	}
	if (req.Op == connectors.LinkClaim) != (im.Link == nil) {
		if req.Op == connectors.LinkUnlink { // the service has nothing to forget it by
			return rep
		}
		return fail(connectors.CodeNotSupported, "%s signs in another way", typ)
	}
	switch req.Op {
	case connectors.LinkStart:
		rep.URL, rep.Session, err = im.Link.Start(x, conn, req.Return, req.Person)
	case connectors.LinkFinish:
		rep.Token, rep.Account, err = im.Link.Finish(x, conn, req.Session)
	case connectors.LinkClaim:
		rep.Token, rep.Account, err = im.Claim(x, conn, req.Code)
	case connectors.LinkUnlink:
		err = im.Link.Unlink(x, conn)
	default:
		return fail(connectors.CodeInvalid, "%q is not a link op", req.Op)
	}
	if err != nil {
		return connectors.LinkReply{Error: connectors.AsError(err)}
	}
	return rep
}
