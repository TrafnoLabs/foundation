// Package programs lets a person connect a program, such as Claude, to work
// in Axiom as them (forge 077e-1, documentation/MultiTenant.md › Connected
// programs): an OAuth 2.1 authorization server for the few programs it knows,
// with PKCE, whose tokens are good only at the one address a feature offers
// programs (Offer). The person approves at /connect in the workbench.
package programs

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/knowledge"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

var log = logging.In("identity").Tags("programs")

// Scope is what a program asks for; what it may do is the person's choice.
const Scope = "axiom"

// ConnectPath is the workbench's page where a person approves a program.
const ConnectPath = "/connect"

// Resource is the address programs work at.
type Resource struct {
	Path string // such as /mcp
	Name string // for the programs' own lists
}

var offered atomic.Pointer[Resource]

// Offer says where programs work on this server; until a feature does, there
// is nothing to connect to and every route here answers 404.
func Offer(r Resource) { offered.Store(&r) }

// Deps are what the routes work with.
type Deps struct {
	Programs identity.Programs
	Enabled  func(ctx context.Context) bool
	// Knowledge tells whether a tenant lets its people's programs search
	// (KnowledgeID); nil is no.
	Knowledge func(ctx context.Context, tenant uint64) bool
	// PublicBase is the server's own address (serve --public-url), "" when
	// it was not told: then the one a request came to.
	PublicBase func() string
}

// ErrSearchOff is a tenant that lets no program search its knowledge, and
// ErrSearchNotAllowed a connection whose person has not let it.
var (
	ErrSearchOff        = errors.New("this tenant lets no program do so. Someone who administers it can allow it in Settings › AI › Connected programs")
	ErrSearchNotAllowed = errors.New("the person has not allowed it for this connection. They can in Account › Security")
)

// MaySearch is nil when a connection may search its person's Volumes and
// Chronicles in a tenant, as both stand now (forge 77g-2). Ask it at every
// search, with the connection as Bearer just gave it.
func (d Deps) MaySearch(ctx context.Context, p identity.ConnectedProgram, tenant uint64) error {
	if d.Knowledge == nil || !d.Knowledge(ctx, tenant) {
		return ErrSearchOff
	}
	if !p.Knowledge {
		return ErrSearchNotAllowed
	}
	return nil
}

// Base is the address people and programs reach the server at.
func (d Deps) Base(r *http.Request) string {
	if d.PublicBase != nil {
		if b := strings.TrimRight(d.PublicBase(), "/"); b != "" {
			return b
		}
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	host := r.Host
	if fwd, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Host"), ","); strings.TrimSpace(fwd) != "" {
		host = strings.TrimSpace(fwd)
	}
	return scheme + "://" + host
}

// Resource is the address programs work at, "" while they cannot: none is
// offered, they are turned off, or r came to a guests' host.
func (d Deps) Resource(r *http.Request) string {
	o := offered.Load()
	if o == nil || !d.Enabled(r.Context()) || identity.OnGuestHost(r) {
		return ""
	}
	return d.Base(r) + o.Path
}

const metadataPath = "/.well-known/oauth-protected-resource"

// Bearer is the connection a request's token is of. When there is none it
// has answered, telling the program where to sign in.
func (d Deps) Bearer(w http.ResponseWriter, r *http.Request) (identity.ConnectedProgram, bool) {
	resource := d.Resource(r)
	if resource == "" {
		http.NotFound(w, r)
		return identity.ConnectedProgram{}, false
	}
	challenge := `Bearer resource_metadata="` + d.Base(r) + metadataPath + offered.Load().Path + `", scope="` + Scope + `"`
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if token = strings.TrimSpace(token); !strings.EqualFold(scheme, "Bearer") || token == "" {
		w.Header().Set("WWW-Authenticate", challenge)
		http.Error(w, "connect this program to Axiom first", http.StatusUnauthorized)
		return identity.ConnectedProgram{}, false
	}
	p, _, err := d.Programs.Verify(r.Context(), token, resource)
	if errors.Is(err, identity.ErrBadGrant) {
		w.Header().Set("WWW-Authenticate", challenge+`, error="invalid_token"`)
		http.Error(w, "the token has expired, or the connection was taken away", http.StatusUnauthorized)
		return p, false
	}
	if err != nil {
		log.Error(r.Context(), err, "cannot check a program's token")
		http.Error(w, "the token cannot be checked now", http.StatusServiceUnavailable)
		return p, false
	}
	return p, true
}

type server struct{ deps func() Deps }

// Register maps the routes: what programs ask outside /api/v1, and what the
// workbench asks for the signed-in person.
func Register(router gin.IRouter, deps func() Deps) {
	s := server{deps}
	router.GET(metadataPath, s.resource)
	router.GET(metadataPath+"/*path", s.resource)
	router.GET("/.well-known/oauth-authorization-server", s.metadata)
	router.POST("/oauth/token", s.token)
	router.POST("/oauth/revoke", s.revoke)

	own := router.Group("/api/v1/identity/programs", rest.RequireUser())
	own.POST("/look", s.look)
	own.POST("/approve", s.approve)
	own.POST("/list", s.list)
	own.POST("/update", s.update)
	own.POST("/search", s.search)
	own.POST("/work", s.work)
	own.POST("/notes", s.notes)
	own.POST("/disconnect", s.disconnect)
}

func (s server) resource(c *gin.Context) {
	d := s.deps()
	at := d.Resource(c.Request)
	if path := c.Param("path"); at == "" || path != "" && path != offered.Load().Path {
		c.Status(http.StatusNotFound)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"resource": at, "resource_name": offered.Load().Name, "authorization_servers": []string{d.Base(c.Request)},
		"scopes_supported": []string{Scope, "offline_access"}, "bearer_methods_supported": []string{"header"},
	})
}

func (s server) metadata(c *gin.Context) {
	d := s.deps()
	if d.Resource(c.Request) == "" {
		c.Status(http.StatusNotFound)
		return
	}
	base := d.Base(c.Request)
	c.JSON(http.StatusOK, gin.H{
		"issuer": base, "authorization_endpoint": base + ConnectPath, "token_endpoint": base + "/oauth/token", "revocation_endpoint": base + "/oauth/revoke",
		"response_types_supported": []string{"code"}, "grant_types_supported": []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported": []string{"S256"}, "token_endpoint_auth_methods_supported": []string{"none"},
		"revocation_endpoint_auth_methods_supported": []string{"none"}, "scopes_supported": []string{Scope, "offline_access"},
		"client_id_metadata_document_supported": true, "authorization_response_iss_parameter_supported": true,
	})
}

func oauthError(c *gin.Context, status int, code, message string) {
	c.JSON(status, gin.H{"error": code, "error_description": message})
}

// form reads a program's form, answering itself when there is none to read.
func (s server) form(c *gin.Context) (Deps, bool) {
	c.Header("Cache-Control", "no-store")
	d := s.deps()
	if d.Resource(c.Request) == "" {
		c.Status(http.StatusNotFound)
		return d, false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	if err := c.Request.ParseForm(); err != nil {
		oauthError(c, http.StatusBadRequest, "invalid_request", "the form cannot be read")
		return d, false
	}
	return d, true
}

func (s server) token(c *gin.Context) {
	d, ok := s.form(c)
	if !ok {
		return
	}
	ctx, f := c.Request.Context(), c.Request.PostForm
	var t identity.ProgramTokens
	var err error
	switch f.Get("grant_type") {
	case "authorization_code":
		t, err = d.Programs.Exchange(ctx, f.Get("client_id"), f.Get("code"), f.Get("code_verifier"), f.Get("redirect_uri"), f.Get("resource"))
	case "refresh_token":
		t, err = d.Programs.Refresh(ctx, f.Get("client_id"), f.Get("refresh_token"), f.Get("resource"))
	default:
		oauthError(c, http.StatusBadRequest, "unsupported_grant_type", "only authorization_code and refresh_token are supported")
		return
	}
	if errors.Is(err, identity.ErrBadGrant) {
		oauthError(c, http.StatusBadRequest, "invalid_grant", "it was used, has expired or was taken away: connect the program again")
		return
	}
	if err != nil {
		log.Error(ctx, err, "cannot give a program its tokens")
		oauthError(c, http.StatusServiceUnavailable, "temporarily_unavailable", "try again in a minute")
		return
	}
	c.JSON(http.StatusOK, gin.H{"access_token": t.Access, "token_type": "Bearer", "expires_in": int(time.Until(t.Expires).Seconds()),
		"refresh_token": t.Refresh, "scope": Scope})
}

func (s server) revoke(c *gin.Context) {
	d, ok := s.form(c)
	if !ok {
		return
	}
	f := c.Request.PostForm
	if err := d.Programs.DisconnectToken(c.Request.Context(), f.Get("client_id"), f.Get("token")); err != nil {
		log.Error(c.Request.Context(), err, "cannot end a program's connection")
		oauthError(c, http.StatusServiceUnavailable, "temporarily_unavailable", "try again in a minute")
		return
	}
	c.Status(http.StatusOK) // whatever the token was (RFC 7009)
}

// ask is what a program sent the person to /connect with.
type ask struct {
	ClientID            string `json:"clientId"`
	RedirectURI         string `json:"redirectUri"`
	ResponseType        string `json:"responseType"`
	State               string `json:"state"`
	CodeChallenge       string `json:"codeChallenge"`
	CodeChallengeMethod string `json:"codeChallengeMethod"`
	Resource            string `json:"resource"`
}

func refuse(c *gin.Context, status uint16, code, message string) {
	c.JSON(int(status), rest.StatusFrom(*rest.Args(c).Fail(status, log.Code(code).Public(message).New(message))))
}

// check answers itself when a program's ask is not one to put to a person.
// A wrong one is never sent back to the address it names.
func (s server) check(c *gin.Context, a ask) (Deps, Known, bool) {
	d := s.deps()
	at := d.Resource(c.Request)
	if at == "" {
		refuse(c, http.StatusNotFound, "programs_off", "Connecting programs is turned off here. Someone who administers this Axiom can turn it on in Settings › System › Sign-in › Connected programs.")
		return d, Known{}, false
	}
	k, ok := find(a.ClientID)
	if !ok || !k.sendsTo(a.RedirectURI) {
		refuse(c, http.StatusBadRequest, "unknown_program", "Axiom does not know the program that sent you here, so it was not connected.")
		return d, k, false
	}
	if a.ResponseType != "code" || a.CodeChallengeMethod != "S256" || len(a.CodeChallenge) != 43 || a.Resource != "" && a.Resource != at {
		refuse(c, http.StatusBadRequest, "bad_ask", k.Name+" asked in a way Axiom does not understand, so it was not connected. Try connecting it again from there.")
		return d, k, false
	}
	return d, k, true
}

type tenantDTO struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Knowledge says whether programs may search there
	Knowledge bool `json:"knowledge"`
}

func (d Deps) knowledge(ctx context.Context, tenant uint64) bool {
	return d.Knowledge != nil && d.Knowledge(ctx, tenant)
}

// tenants are those a person's programs may work in, each saying whether
// programs may search there. A connection reaches all of them, not only the
// one it starts in.
func (d Deps) tenants(ctx context.Context, user uint64) ([]tenantDTO, error) {
	list, err := d.Programs.Tenants(ctx, user)
	out := []tenantDTO{}
	for _, t := range list {
		out = append(out, tenantDTO{strconv.FormatUint(t.ID, 10), t.Name, d.knowledge(ctx, t.ID)})
	}
	return out, err
}

func (s server) look(c *gin.Context) {
	var a ask
	args, ok := rest.Bind(c, &a)
	if !ok {
		return
	}
	d, k, ok := s.check(c, a)
	if !ok {
		return
	}
	tenants, err := d.tenants(c.Request.Context(), args.Principal.UserID)
	if err != nil {
		s.failed(c, err)
		return
	}
	wide, err := wideRoles(args.Principal.UserID)
	if err != nil {
		s.failed(c, err)
		return
	}
	to, _ := url.Parse(a.RedirectURI)
	c.JSON(http.StatusOK, gin.H{"name": k.Name, "where": k.Where, "sendsTo": to.Host, "tenants": tenants, "wideRoles": wide})
}

// wideRoles names the roles a person holds over the whole deployment, which
// a program gets only when they say so.
func wideRoles(user uint64) ([]string, error) {
	out := []string{}
	pol := authz.Installed()
	if pol == nil {
		return out, nil
	}
	roles, err := pol.Roles()
	if err != nil {
		return out, err
	}
	grants, err := pol.GrantsOf(user)
	for _, g := range grants {
		if name := roles[g.RoleID].Name; len(authz.Split(g.Resource)) == 0 && name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out, err
}

func (s server) failed(c *gin.Context, err error) {
	c.JSON(http.StatusInternalServerError, rest.StatusFrom(*rest.Args(c).Fail(http.StatusInternalServerError, log.Wrap(err))))
}

func (s server) approve(c *gin.Context) {
	var req struct {
		ask
		Allow    bool   `json:"allow"`
		TenantID uint64 `json:"tenantId,string"`
		Changes  bool   `json:"changes"`
		// Knowledge lets it search their Volumes and Chronicles, WideRoles
		// work with their roles over the whole deployment
		Knowledge bool `json:"knowledge"`
		WideRoles bool `json:"wideRoles"`
	}
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	d, k, ok := s.check(c, req.ask)
	if !ok {
		return
	}
	to, _ := url.Parse(req.RedirectURI)
	q := url.Values{"iss": {d.Base(c.Request)}}
	if req.State != "" {
		q.Set("state", req.State)
	}
	if req.Allow {
		ctx := c.Request.Context()
		tenants, err := d.tenants(ctx, args.Principal.UserID)
		if err != nil {
			s.failed(c, err)
			return
		}
		// Any tenant of theirs will do: MaySearch asks the one it searches
		maySearch := req.Knowledge && slices.ContainsFunc(tenants, func(t tenantDTO) bool { return t.Knowledge })
		code, err := d.Programs.Approve(ctx, identity.ProgramGrant{UserID: args.Principal.UserID, TenantID: req.TenantID, Client: k.Client, Name: k.Name,
			Resource: d.Resource(c.Request), Changes: req.Changes, WithinTenant: !req.WideRoles,
			Knowledge: maySearch, Challenge: req.CodeChallenge, RedirectURI: req.RedirectURI,
			Since: args.Principal.Since})
		if errors.Is(err, identity.ErrTenantAsksProgram) {
			refuse(c, http.StatusForbidden, identity.NeedsSecondStep, "That tenant asks for two-factor sign-in. Set it up first, in Account › Security.")
			return
		}
		if errors.Is(err, identity.ErrTenantNotForPrograms) {
			refuse(c, http.StatusForbidden, "tenant_not_for_programs", "This account cannot connect a program to that tenant.")
			return
		}
		if err != nil {
			s.failed(c, err)
			return
		}
		log.With("userId", args.Principal.UserID, "tenantId", req.TenantID, "program", k.Name, "changes", req.Changes, "knowledge", maySearch, "wideRoles", req.WideRoles).Info(ctx, "%s was connected", k.Name)
		q.Set("code", code)
	} else {
		q.Set("error", "access_denied")
	}
	to.RawQuery = q.Encode()
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"redirect": to.String()})
}

type programDTO struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	TenantID  string `json:"tenantId"`
	Changes   bool   `json:"changes"`
	Knowledge bool   `json:"knowledge"`
	// Search is how it searches; nil is as the person's chat
	Search *knowledge.Settings `json:"search"`
	// Work is where it keeps its own work without asking; nil is nowhere
	Work *Work `json:"work"`
	// Notes is where it keeps its notes without asking; nil is nowhere
	Notes        *Notes     `json:"notes"`
	WithinTenant bool       `json:"withinTenant"`
	ConnectedAt  time.Time  `json:"connectedAt"`
	LastUsedAt   *time.Time `json:"lastUsedAt,omitempty"`
}

func (s server) list(c *gin.Context) {
	d, args := s.deps(), rest.Args(c)
	rows, err := d.Programs.List(c.Request.Context(), args.Principal.UserID)
	if err != nil {
		s.failed(c, err)
		return
	}
	tenants, err := d.tenants(c.Request.Context(), args.Principal.UserID)
	if err != nil {
		s.failed(c, err)
		return
	}
	out := []programDTO{}
	for _, p := range rows {
		out = append(out, programDTO{ID: strconv.FormatUint(p.ID, 10), Name: p.Name, TenantID: strconv.FormatUint(p.TenantID, 10), Changes: p.Changes,
			Knowledge: p.Knowledge, Search: knowledge.ParseSettings(p.Search), Work: ParseWork(p.Work), Notes: ParseNotes(p.Notes), WithinTenant: p.WithinTenant, ConnectedAt: p.CreatedAt, LastUsedAt: p.LastUsedAt})
	}
	o := offered.Load()
	resp := gin.H{"programs": out, "tenants": tenants, "enabled": o != nil && d.Enabled(c.Request.Context())}
	if at := d.Resource(c.Request); at != "" {
		resp["address"] = at
	}
	c.JSON(http.StatusOK, resp)
}

// update changes what a connection may do: whether it may search. Letting it
// is for somebody who just proved who they are, where they have a second
// step; stopping it never waits for that.
func (s server) update(c *gin.Context) {
	var req struct {
		ID        uint64 `json:"id,string"`
		Knowledge bool   `json:"knowledge"`
	}
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	d, ctx := s.deps(), c.Request.Context()
	if req.Knowledge {
		sure, err := confirmed(c, d, args.Principal.UserID)
		if err != nil {
			s.failed(c, err)
			return
		}
		if !sure {
			refuse(c, http.StatusForbidden, "confirm_needed", "Confirm that it is you first")
			return
		}
	}
	done, err := d.Programs.AllowKnowledge(ctx, args.Principal.UserID, req.ID, req.Knowledge)
	if err != nil {
		s.failed(c, err)
		return
	}
	if !done {
		refuse(c, http.StatusNotFound, "program_not_found", "That program is not connected any more.")
		return
	}
	log.With("userId", args.Principal.UserID, "programId", req.ID, "knowledge", req.Knowledge).Info(ctx, "what a program may search was changed")
	c.JSON(http.StatusOK, rest.Status{})
}

// search keeps how a connection searches (forge 77g-5): poorer or better,
// never wider than what it may read, so nobody is asked who they are.
func (s server) search(c *gin.Context) {
	var req struct {
		ID     uint64              `json:"id,string"`
		Search *knowledge.Settings `json:"search"` // null is as the chat
	}
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	err := s.deps().KeepSearch(c.Request.Context(), args.Principal.UserID, req.ID, req.Search)
	if errors.Is(err, ErrNotConnected) {
		refuse(c, http.StatusNotFound, "program_not_found", "That program is not connected any more.")
		return
	}
	if err != nil {
		refuse(c, http.StatusBadRequest, "bad_search_settings", err.Error())
		return
	}
	c.JSON(http.StatusOK, rest.Status{})
}

// ErrNotConnected is a connection that is not the person's, or was ended.
var ErrNotConnected = errors.New("that program is not connected any more")

// KeepSearch keeps how one of a person's connections searches; nil is as
// their chat does.
func (d Deps) KeepSearch(ctx context.Context, user, id uint64, s *knowledge.Settings) error {
	raw := ""
	if s != nil {
		if err := s.Check(); err != nil {
			return err
		}
		b, err := json.Marshal(s)
		if err != nil {
			return err
		}
		raw = string(b)
	}
	done, err := d.Programs.SetSearch(ctx, user, id, raw)
	if err != nil {
		log.Error(ctx, err, "cannot keep how a program searches")
		return errors.New("that could not be kept now. Try again in a moment")
	}
	if !done {
		return ErrNotConnected
	}
	return nil
}

// confirmed tells whether a person proved who they are lately, or has no
// second step to prove it with.
func confirmed(c *gin.Context, d Deps, user uint64) (bool, error) {
	ctx := c.Request.Context()
	methods, err := identity.MethodsOf(d.Programs.DB.WithContext(ctx), user)
	if err != nil || len(methods) == 0 {
		return err == nil, err
	}
	token, _ := c.Cookie(identity.RefreshCookie)
	return identity.Sessions{DB: d.Programs.DB, Now: d.Programs.Now}.Confirmed(ctx, token, user)
}

func (s server) disconnect(c *gin.Context) {
	var req struct {
		ID uint64 `json:"id,string"`
	}
	args, ok := rest.Bind(c, &req)
	if !ok {
		return
	}
	done, err := s.deps().Programs.Disconnect(c.Request.Context(), args.Principal.UserID, req.ID)
	if err != nil {
		s.failed(c, err)
		return
	}
	if !done {
		refuse(c, http.StatusNotFound, "program_not_found", "That program is not connected any more.")
		return
	}
	log.With("userId", args.Principal.UserID, "programId", req.ID).Info(c.Request.Context(), "a program was disconnected")
	c.JSON(http.StatusOK, rest.Status{})
}
