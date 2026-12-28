package oauth

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/nats-io/nats.go/jetstream"
)

// Signing in on a page the service makes (forge 83b-1): the same call, the
// same callback and the same kept tokens as OAuth, for a type with a Link.
// A sign-in that was finished at the service and never came back here (the
// window was closed first) is taken up by the next start, since a service
// may count each one: Plaid's trial gives ten.

// LinkPrefix starts the state of a sign-in with a link.
const LinkPrefix = "l"

// MaxCode is the longest code a person may bring.
const MaxCode = 4096

// LinkTTL is how long the service is asked how a sign-in went.
const LinkTTL = 6 * time.Hour

// link is a sign-in with a link on its way, by its connection.
type link struct {
	State   string          `json:"state"`
	User    uint64          `json:"user,string"`
	Session json.RawMessage `json:"session"`
	Return  string          `json:"return,omitempty"`
}

func linksKV(ctx context.Context, js jetstream.JetStream, tenant uint64) (jetstream.KeyValue, error) {
	return connectors.KV(ctx, js, natsd.KV(jetstream.KeyValueConfig{Bucket: fmt.Sprintf("cx_link_%d", tenant), History: 1, TTL: LinkTTL,
		Description: "Sign-ins on a page of a service on their way: <connection> → the person, the state and what the service is asked with, single use (forge 83b-1)"}))
}

// linkOf is a connection that signs in with a link, which args' principal
// may manage; ok is false for one that signs in another way.
func linkOf(args features.ServiceArgs, cd connections.Deps, id string) (connections.Connection, bool, error) {
	c, ok, err := connections.Get(args.Context(), cd.Projections, args.Principal.TenantID, id)
	if err != nil || !ok {
		return c, false, err // lookup says what is wrong
	}
	t, ok, err := cd.Registry.Type(args.Context(), args.Principal.TenantID, c.Type)
	if err != nil || !ok || t.Type.Link == nil {
		return c, false, err
	}
	return c, true, connections.CheckAccess(args, c, "manage")
}

// startLink begins a sign-in with a link: the page to open. When the last
// one was finished at the service and not here, it is finished instead,
// and the page is this site's own, which says so.
func (d Deps) startLink(args features.ServiceArgs, cd connections.Deps, c connections.Connection, returnTo string) (string, error) {
	ctx, tenant := args.Context(), args.Principal.TenantID
	base := strings.TrimRight(d.PublicBase, "/")
	if base == "" {
		return "", log.Code("oauth_no_redirect").Errorf("the server has no public URL to send you back to")
	}
	if returnTo != "" && (!strings.HasPrefix(returnTo, "/") || strings.HasPrefix(returnTo, "//")) {
		returnTo = ""
	}
	kv, err := linksKV(ctx, cd.Projections.JetStream(), tenant)
	if err != nil {
		return "", log.Wrap(err)
	}
	if e, err := kv.Get(ctx, c.ID); err == nil {
		var was link
		if json.Unmarshal(e.Value(), &was) == nil && was.User == args.Principal.UserID {
			if rep := connections.AskLink(ctx, cd, tenant, c, connectors.LinkRequest{Op: connectors.LinkFinish, Session: was.Session}); rep.Error == nil {
				if err := keepLink(args, cd, c, rep); err != nil {
					return "", err
				}
				_ = kv.Delete(ctx, c.ID)
				return base + CallbackPath + "?state=" + LinkPrefix + "done_" + c.ID, nil
			}
		}
	}
	key := LinkPrefix + c.ID + "_" + stateKey()
	rep := connections.AskLink(ctx, cd, tenant, c, connectors.LinkRequest{Op: connectors.LinkStart, Return: base + CallbackPath + "?state=" + key,
		Person: digest(fmt.Sprintf("%d/%d/%s", tenant, args.Principal.UserID, c.ID))})
	if rep.Error != nil {
		return "", linkFailed(rep.Error)
	}
	raw, _ := json.Marshal(link{State: digest(key), User: args.Principal.UserID, Session: rep.Session, Return: returnTo})
	if _, err := kv.Put(ctx, c.ID, raw); err != nil {
		return "", log.Wrap(err)
	}
	return rep.URL, nil
}

// Claim signs a connection in with the code its person brought from the
// service (forge 83b-3), and gives the account in words. The code is kept
// nowhere: only what the service gives for it is.
func Claim(args features.ServiceArgs, d Deps, id, code string) (string, error) {
	cd := d.Connections()
	c, ok, err := linkOf(args, cd, id)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", log.Code("oauth_not_supported").Errorf("this connection takes no code")
	}
	if args.Principal.Kind != features.PrincipalUser {
		return "", log.Code("oauth_person_only").Errorf("only a person signs in")
	}
	if err := identity.MayKeepSecrets(args.Context(), args.Principal); err != nil {
		return "", err
	}
	if code = strings.TrimSpace(code); code == "" || len(code) > MaxCode {
		return "", log.Code("invalid_args").Errorf("paste the whole code the service gave you, and nothing else")
	}
	// Two presses trade it once: the second finds the sign-in at work
	release, err := connectors.Lock(args.Context(), cd.Projections.JetStream(), args.Principal.TenantID, "link."+id, "claim-"+stateKey())
	if err != nil {
		return "", log.Wrap(err)
	}
	defer release()
	rep := connections.AskLink(args.Context(), cd, args.Principal.TenantID, c, connectors.LinkRequest{Op: connectors.LinkClaim, Code: code})
	if rep.Error != nil {
		return "", linkFailed(rep.Error)
	}
	return rep.Account, keepLink(args, cd, c, rep)
}

// finishLink takes a person back from the service's page: the state must
// be their own, and it is spent once the service gave the sign-in.
func finishLink(args features.ServiceArgs, d Deps, key string) (Done, error) {
	ctx, cd, tenant := args.Context(), d.Connections(), args.Principal.TenantID
	unknown := func() error {
		return log.Code("oauth_state_unknown").Errorf("this sign-in is unknown, finished or expired: start it again")
	}
	rest := strings.TrimPrefix(key, LinkPrefix)
	if id, ok := strings.CutPrefix(rest, "done_"); ok { // startLink finished it
		c, ok, err := linkOf(args, cd, id)
		if err != nil || !ok {
			return Done{}, unknown()
		}
		return Done{Connection: id, Account: c.Account}, nil
	}
	id, _, ok := strings.Cut(rest, "_")
	if !ok || args.Principal.Kind != features.PrincipalUser {
		return Done{}, unknown()
	}
	kv, err := linksKV(ctx, cd.Projections.JetStream(), tenant)
	if err != nil {
		return Done{}, log.Wrap(err)
	}
	e, err := kv.Get(ctx, id)
	if err != nil {
		return Done{}, unknown()
	}
	var st link
	if err := json.Unmarshal(e.Value(), &st); err != nil || st.State != digest(key) {
		return Done{}, unknown()
	}
	if st.User != args.Principal.UserID {
		return Done{}, log.Code("oauth_state_other").Errorf("someone else started this sign-in")
	}
	done := Done{Connection: id, Return: st.Return}
	c, ok, err := linkOf(args, cd, id)
	if err != nil {
		return done, err
	}
	if !ok {
		return done, unknown()
	}
	// Locked, so that a page loaded twice asks the service once
	release, err := connectors.Lock(ctx, cd.Projections.JetStream(), tenant, "link."+id, "link-"+stateKey())
	if err != nil {
		return done, log.Wrap(err)
	}
	defer release()
	if now, err := kv.Get(ctx, id); err != nil || now.Revision() != e.Revision() {
		return done, unknown()
	}
	rep := connections.AskLink(ctx, cd, tenant, c, connectors.LinkRequest{Op: connectors.LinkFinish, Session: st.Session})
	if rep.Error != nil {
		return done, linkFailed(rep.Error)
	}
	if err := keepLink(args, cd, c, rep); err != nil {
		return done, err
	}
	if err := kv.Delete(ctx, id, jetstream.LastRevision(e.Revision())); err != nil {
		log.With("connection", id).Warn(ctx, "a finished sign-in could not be spent; it runs out by itself")
	}
	done.Account = rep.Account
	return done, nil
}

func keepLink(args features.ServiceArgs, cd connections.Deps, c connections.Connection, rep connectors.LinkReply) error {
	if rep.Token == "" {
		return log.Code("oauth_exchange_failed").Errorf("the service gave no sign-in")
	}
	_, err := keep(args, cd, c.ID, connections.Tokens{AccessToken: rep.Token, Provider: connections.LinkProvider + c.Type}, &rep.Account)
	return err
}

// linkFailed is an adapter's refusal as a sign-in's: its message, which
// names nothing private.
func linkFailed(e *connectors.Error) error {
	if e.Code == connectors.CodeNotFound {
		return log.Code("oauth_denied").Errorf("the sign-in was not finished")
	}
	return log.Code("oauth_exchange_failed").Public(e.Message).Errorf("%s: %s", e.Code, e.Message)
}
