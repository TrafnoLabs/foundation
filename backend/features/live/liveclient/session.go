package liveclient

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/identity"
)

// Session is a signed-in session's two tokens, as something that keeps
// them for the client holds them (forge 77a-1).
type Session struct {
	Access  string `json:"access"`
	Refresh string `json:"refresh"`
	// RefreshExpires is when the sign-in ends unless it is used before.
	RefreshExpires time.Time `json:"refreshExpires,omitzero"`
}

// Tenant is the tenant the session is in, read from its access token.
func (s Session) Tenant() string { return claimsOf(s.Access).Tenant }

// Fresh reports whether the access token has at least a minute left.
func (s Session) Fresh() bool {
	return s.Access != "" && time.Until(time.Unix(claimsOf(s.Access).Expires, 0)) > renewBefore
}

// renewBefore is how long before its end an access token is renewed.
const renewBefore = time.Minute

type claims struct {
	Tenant  string `json:"tid"`
	Expires int64  `json:"exp"`
}

// claimsOf reads a token's claims without checking its signature, which
// only the server can; they decide nothing but when to ask for a new one.
func claimsOf(token string) claims {
	var c claims
	parts := strings.Split(token, ".")
	if len(parts) == 3 {
		if raw, err := base64.RawURLEncoding.DecodeString(parts[1]); err == nil {
			_ = json.Unmarshal(raw, &c)
		}
	}
	return c
}

// Keeper keeps a session outside the client, where several processes may
// share it. A refresh token is replaced each time it is used, and one used
// again later ends the whole session, so Renew must run renew alone among
// all who share the session, with the session as it is kept now, and keep
// what it gives before anyone else reads it.
type Keeper interface {
	Renew(ctx context.Context, renew func(Session) (Session, error)) error
}

// ErrSignedOut is a kept session that has ended: someone must sign in
// again.
var ErrSignedOut = errors.New("the sign-in has ended")

// ErrSecondStep is a right password for an account with two-factor sign-in,
// which a password alone does not sign in to (forge 88l-2).
var ErrSecondStep = errors.New("this account has two-factor sign-in, so a password is not enough: sign in once with forge login, which asks for the code, and use its --profile")

// ErrSetUpStep is an account that must set up two-factor sign-in, which is
// done in the browser.
var ErrSetUpStep = errors.New("this account must set up two-factor sign-in first: sign in to it in the browser")

// StatusError is a request the server refused.
type StatusError struct {
	Status    int
	ErrorCode string
	Message   string
}

func (e *StatusError) Error() string {
	if e.ErrorCode == "" {
		return e.Message
	}
	return fmt.Sprintf("%s (%d %s)", e.Message, e.Status, e.ErrorCode)
}

func unauthorized(err error) bool {
	var s *StatusError
	return errors.As(err, &s) && s.Status == http.StatusUnauthorized
}

// ensure has a session good for at least a minute: it signs in the first
// time and renews before the access token ends (forge 77a-1). used is the
// access token a request was refused with, which is not good whatever its
// time says; empty otherwise.
func (c *Client) ensure(ctx context.Context, used string) error {
	if c.Username == "" && c.Kept == nil {
		return nil // a single-user server
	}
	if c.Guest {
		return c.ensureGuest(ctx)
	}
	c.signing.Lock()
	defer c.signing.Unlock()
	good := func(s Session) bool { return s.Fresh() && s.Access != used }
	if good(c.session()) {
		return nil
	}
	if c.Kept == nil {
		return c.renewOwn(ctx)
	}
	return c.Kept.Renew(ctx, func(kept Session) (Session, error) {
		if !good(kept) {
			next, err := c.refresh(ctx, kept)
			if unauthorized(err) {
				return kept, ErrSignedOut
			}
			if err != nil {
				return kept, fmt.Errorf("renewing the sign-in: %w", err)
			}
			kept = next
		}
		c.use(kept)
		return kept, nil
	})
}

// renewOwn renews the session of a client that has the password: with its
// refresh token, else by signing in again, into the tenant it was in.
func (c *Client) renewOwn(ctx context.Context) error {
	was := c.session()
	if was.Refresh != "" {
		_, err := c.refresh(ctx, was)
		if err == nil {
			return nil
		}
		if !unauthorized(err) {
			return fmt.Errorf("renewing the sign-in: %w", err)
		}
	}
	if err := c.logIn(ctx); err != nil {
		return fmt.Errorf("signing in as %s: %w", c.Username, err)
	}
	if want, got := was.Tenant(), c.session().Tenant(); want != "" && want != got {
		if _, err := c.post(ctx, "/identity/switch-tenant", map[string]string{"tenantId": want}); err != nil {
			return fmt.Errorf("going back to the tenant: %w", err)
		}
	}
	return nil
}

// logIn signs in with the password, and with the second step where the
// account has one and somebody can answer it.
func (c *Client) logIn(ctx context.Context) error {
	raw, err := c.post(ctx, "/identity/login", map[string]string{"username": c.Username, "password": c.Password})
	if err != nil {
		return err
	}
	var in struct{ Step *Step }
	if err := json.Unmarshal(raw, &in); err != nil || in.Step == nil {
		return err
	}
	if in.Step.SetUp {
		return ErrSetUpStep
	}
	if c.SecondStep == nil {
		return ErrSecondStep
	}
	for wrong := error(nil); ; {
		method, code, err := c.SecondStep(ctx, *in.Step, wrong)
		if err != nil {
			return err
		}
		_, err = c.post(ctx, "/identity/step", map[string]string{"id": in.Step.ID, "method": method, "code": code})
		var refused *StatusError
		if errors.As(err, &refused) && refused.ErrorCode == "wrong_code" {
			wrong = err
			continue // the server ends the step after a few
		}
		return err
	}
}

// Step is a sign-in's second step, as the server asks it (forge 88l-2).
type Step struct {
	ID      string
	Methods []string // identity.FactorApp, FactorRecovery
	SetUp   bool
}

func (c *Client) ensureGuest(ctx context.Context) error {
	c.signing.Lock()
	defer c.signing.Unlock()
	if c.signedIn {
		return nil
	}
	if _, err := c.post(ctx, "/guest/login", map[string]string{"email": c.Username, "password": c.Password}); err != nil {
		return fmt.Errorf("signing in as %s: %w", c.Username, err)
	}
	c.signedIn = true
	return nil
}

// refresh exchanges s's refresh token and gives the session after it.
func (c *Client) refresh(ctx context.Context, s Session) (Session, error) {
	if s.Refresh == "" {
		return s, &StatusError{Status: http.StatusUnauthorized, Message: "there is no sign-in"}
	}
	c.use(s)
	if _, err := c.post(ctx, "/identity/refresh", map[string]any{}); err != nil {
		return s, err
	}
	next := c.session()
	if next.Refresh == s.Refresh {
		next.RefreshExpires = s.RefreshExpires // the grace period's answer
	} else {
		next.RefreshExpires = time.Now().Add(identity.RefreshLifetime).UTC().Truncate(time.Second)
	}
	return next, nil
}

func (c *Client) address(path string) *url.URL {
	u, err := url.Parse(c.Server + path)
	if err != nil {
		return &url.URL{}
	}
	return u
}

// session is the session the client's cookies hold.
func (c *Client) session() Session {
	var s Session
	for _, ck := range c.http.Jar.Cookies(c.address(identity.RefreshPath + "/refresh")) {
		switch ck.Name {
		case identity.AccessCookie:
			s.Access = ck.Value
		case identity.RefreshCookie:
			s.Refresh = ck.Value
		}
	}
	return s
}

// use makes s the client's session.
func (c *Client) use(s Session) {
	secure := strings.HasPrefix(c.Server, "https://")
	c.http.Jar.SetCookies(c.address("/"), []*http.Cookie{
		{Name: identity.AccessCookie, Value: s.Access, Path: identity.AccessPath, HttpOnly: true, Secure: secure},
		{Name: identity.RefreshCookie, Value: s.Refresh, Path: identity.RefreshPath, HttpOnly: true, Secure: secure},
	})
}

// Login signs in with the client's username and password, into tenant when
// one is given, and gives the session for something to keep.
func (c *Client) Login(ctx context.Context, tenant string) (Session, error) {
	if err := c.ensure(ctx, ""); err != nil {
		return Session{}, err
	}
	if tenant != "" && c.session().Tenant() != tenant {
		if _, err := c.Post(ctx, "/identity/switch-tenant", map[string]string{"tenantId": tenant}); err != nil {
			return Session{}, err
		}
	}
	s := c.session()
	s.RefreshExpires = time.Now().Add(identity.RefreshLifetime).UTC().Truncate(time.Second)
	return s, nil
}

// InTenant gives a new session in another of the account's tenants,
// leaving the client in its own (forge 77a-2): the server ends the session
// a switch is asked with by its refresh token, which is not sent here.
func (c *Client) InTenant(ctx context.Context, tenant string) (Session, error) {
	if err := c.ensure(ctx, ""); err != nil {
		return Session{}, err
	}
	other := New(c.Server, "", "")
	other.use(Session{Access: c.session().Access})
	if _, err := other.post(ctx, "/identity/switch-tenant", map[string]string{"tenantId": tenant}); err != nil {
		return Session{}, err
	}
	s := other.session()
	s.RefreshExpires = time.Now().Add(identity.RefreshLifetime).UTC().Truncate(time.Second)
	return s, nil
}

// SignOut ends a kept session on its server.
func SignOut(ctx context.Context, server string, s Session) error {
	c := New(server, "", "")
	c.use(s)
	_, err := c.post(ctx, "/identity/logout", map[string]any{})
	return err
}
