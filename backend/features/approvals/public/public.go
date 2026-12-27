// Package public serves review links at /r/<token> (forge 66c-2): the page
// a client's reviewer, a guest of the tenant (forge 66c-1), opens without
// an account to decide the approval requests naming them. The link alone
// shows nothing: a six-digit code goes to the guest's email (through the
// outgoing mail connection the link's sender chose), and the browser then
// holds a signed cookie for that link. Pages are rendered on the server
// and work without JavaScript; decisions are sent as
// approvals.request.decide by the guest's own principal, which holds only
// the approvals app's Client approver role. Keys, codes and rate limits
// live in the tenant's JetStream, so every process shares them.
package public

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/gin-gonic/gin"
	"github.com/nats-io/nats.go/jetstream"
)

var log = logging.In("approvals").Tags("public")

// Path is where review links are served; a link's address is Path + token.
const Path = "/r/"

const (
	entityLink     = "apprLink"
	entityRequest  = "apprRequest"
	entityDecision = "apprDecision"
	decideCommand  = "approvals.request.decide"
	cookieName     = "axiom_review"
)

// Limits are what a review link allows. The zero value is the defaults.
type Limits struct {
	// CodeTTL is how long an emailed code works (10 minutes).
	CodeTTL time.Duration
	// Tries is how many wrong codes lock the link (5), and Lock for how
	// long (1 hour).
	Tries int
	Lock  time.Duration
	// CodesPer10Min is how many codes one link may send in ten minutes (3).
	CodesPer10Min float64
	// Session is how long the browser's cookie lasts (30 days).
	Session time.Duration
	// Decided is how long decided requests stay listed (30 days).
	Decided time.Duration
}

func (l Limits) withDefaults() Limits {
	if l.CodeTTL <= 0 {
		l.CodeTTL = 10 * time.Minute
	}
	if l.Tries <= 0 {
		l.Tries = 5
	}
	if l.Lock <= 0 {
		l.Lock = time.Hour
	}
	if l.CodesPer10Min <= 0 {
		l.CodesPer10Min = 3
	}
	if l.Session <= 0 {
		l.Session = 30 * 24 * time.Hour
	}
	if l.Decided <= 0 {
		l.Decided = 30 * 24 * time.Hour
	}
	return l
}

// Deps are what the server reads and writes through.
type Deps struct {
	Records data.Deps
	// JetStream is a tenant's JetStream, where the signing key, codes and
	// rate limits are kept.
	JetStream func(ctx context.Context, tenant uint64) (jetstream.JetStream, error)
	// Send mails a code to a guest for a link; without it no code is sent
	// and the page says so.
	Send   func(ctx context.Context, l Link, to, code string) error
	Limits Limits
	// Now is the clock (time.Now when nil), for tests.
	Now func() time.Time
	// SignIn starts a hand-off sign-in of a tenant connection for the
	// browser holding nonce, coming back to returnTo (oauth.StartHandoff,
	// forge 66d-4a); without it connect requests are not offered.
	SignIn func(ctx context.Context, tenant uint64, connection, returnTo, nonce string) (string, error)
	// SignedIn tells whether a connection holds a sign-in now, and as whom.
	SignedIn func(ctx context.Context, tenant uint64, connection string) (account string, ok bool)
	// Guest is the guest session's principal (no tenant), for the routes a
	// guest reaches from a client's space (forge 66g-3); without it they
	// answer 404.
	Guest func(r *http.Request) (features.Principal, error)
	// Root is the knowledge base's root, where the posts' images and the
	// Docs pages asked about are (forge 66c-4); without it neither is shown.
	Root func() string
}

// Link is a review link as its record holds it.
type Link struct {
	Tenant     uint64
	ID         string
	Token      string
	Title      string
	Client     string
	Connection string
	From       string
	Guest      uint64
	By         uint64
	ExpiresAt  time.Time
}

// Server serves the review pages.
type Server struct {
	Deps func() Deps
}

// Register adds the review routes to router (outside /api/v1: no session).
func Register(router gin.IRouter, deps func() Deps) {
	s := &Server{Deps: deps}
	router.GET(Path+":token", s.get)
	router.POST(Path+":token", s.decide)
	router.POST(Path+":token/code", s.sendCode)
	router.POST(Path+":token/verify", s.verify)
	router.GET(Path+":token/connect/:request", s.connect)
	router.GET(Path+":token/s/:share", s.document)
	router.GET(Path+":token/s/:share/docx", s.word)
	router.GET(Path+":token/i/:request/:post/:image", s.image)
	router.GET(Path+":token/p/:request", s.askedPage)
	router.GET(MemberPath+":request/i/:post/:image", s.memberImage)
	registerSpace(router, s)
}

//go:embed templates/*.html
var files embed.FS

var pages = template.Must(template.New("").Funcs(templateFuncs).ParseFS(files, "templates/*.html"))

func now(d Deps) time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// TenantOfToken is the tenant a review token names, or false for a token
// that is not one: r<tenant>_ and 43 characters of base64url.
func TenantOfToken(token string) (uint64, bool) {
	t, r, ok := strings.Cut(token, "_")
	if !ok || len(t) < 2 || t[0] != 'r' || len(r) != 43 {
		return 0, false
	}
	if _, err := base64.RawURLEncoding.DecodeString(r); err != nil {
		return 0, false
	}
	id, err := strconv.ParseUint(t[1:], 10, 64)
	return id, err == nil && id != 0
}

func str(r data.Record, field string) string {
	var s string
	_ = json.Unmarshal(r[field], &s)
	return s
}

func uid(r data.Record, field string) uint64 {
	s := str(r, field)
	if s == "" {
		var n json.Number
		if json.Unmarshal(r[field], &n) == nil {
			s = n.String()
		}
	}
	id, _ := strconv.ParseUint(s, 10, 64)
	return id
}

// find reads the live review link a token names, as the approvals service;
// anything else (unknown, revoked, expired, not a guest's) is not found.
func find(ctx context.Context, d Deps, token string) (Link, bool) {
	tenant, ok := TenantOfToken(token)
	if !ok || authz.HeldWhy(tenant, "approvals") != "" {
		return Link{}, false
	}
	args := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipalFor(tenant, "approvals")}
	raw, _ := json.Marshal(token)
	res, err := data.Find(args, d.Records, data.Query{Entity: entityLink, Where: map[string]json.RawMessage{"token": raw}, Limit: 1})
	if err != nil || len(res.Records) == 0 {
		return Link{}, false
	}
	r := res.Records[0]
	var revoked bool
	_ = json.Unmarshal(r["revoked"], &revoked)
	exp, _ := time.Parse(time.RFC3339Nano, str(r, "expiresAt"))
	l := Link{Tenant: tenant, ID: str(r, "_id"), Token: token, Title: str(r, "title"), Client: str(r, "client"), Connection: str(r, "connection"),
		From: str(r, "from"), Guest: uid(r, "guest"), By: uid(r, "by"), ExpiresAt: exp}
	if revoked || l.Guest == 0 || (!exp.IsZero() && !now(d).Before(exp)) || str(r, "token") != token {
		return Link{}, false
	}
	return l, true
}

// guest is the link's guest as a principal; false when they are no longer
// a guest of the tenant (a member signs in instead).
func guest(ctx context.Context, l Link) (features.Principal, bool) {
	p := authz.MarkGuest(ctx, features.Principal{Kind: features.PrincipalUser, UserID: l.Guest, TenantID: l.Tenant})
	return p, p.Guest
}

// email is the guest's address: a guest's username is their email.
func email(d Deps, l Link) string {
	if d.Records.Users == nil {
		return ""
	}
	u := d.Records.Users(l.Tenant, []uint64{l.Guest})[l.Guest]
	if strings.Contains(u.Username, "@") {
		return u.Username
	}
	return ""
}

// masked shows enough of an address to recognize it: a••••@example.com.
func masked(addr string) string {
	name, domain, ok := strings.Cut(addr, "@")
	if !ok || name == "" {
		return ""
	}
	return name[:1] + "••••@" + domain
}

// Buckets, per tenant (the tenant id first among the names' numbers).
func keysBucket(tenant uint64) string  { return fmt.Sprintf("approvals_keys_%d", tenant) }
func codesBucket(tenant uint64) string { return fmt.Sprintf("approvals_codes_%d", tenant) }
func ratesBucket(tenant uint64) string { return fmt.Sprintf("approvals_rates_%d", tenant) }

func kvOf(ctx context.Context, d Deps, tenant uint64, bucket, about string, ttl time.Duration) (jetstream.KeyValue, error) {
	js, err := d.JetStream(ctx, tenant)
	if err != nil {
		return nil, err
	}
	kv, err := js.KeyValue(ctx, bucket)
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		kv, err = js.CreateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: bucket, History: 1, TTL: ttl, Description: about}))
		if errors.Is(err, jetstream.ErrBucketExists) {
			kv, err = js.KeyValue(ctx, bucket)
		}
	}
	return kv, err
}

// key is the tenant's key for signing review cookies and codes: made
// once, shared by every process.
func key(ctx context.Context, d Deps, tenant uint64) ([]byte, error) {
	kv, err := kvOf(ctx, d, tenant, keysBucket(tenant), "Review links' signing key (forge 66c-2)", 0)
	if err != nil {
		return nil, err
	}
	if e, err := kv.Get(ctx, "signing"); err == nil {
		return e.Value(), nil
	} else if !errors.Is(err, jetstream.ErrKeyNotFound) {
		return nil, err
	}
	k := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, k); err != nil {
		return nil, err
	}
	if _, err := kv.Create(ctx, "signing", k); err != nil && !errors.Is(err, jetstream.ErrKeyExists) {
		return nil, err
	}
	e, err := kv.Get(ctx, "signing")
	if err != nil {
		return nil, err
	}
	return e.Value(), nil
}

func mac(k []byte, parts ...string) string {
	h := hmac.New(sha256.New, k)
	h.Write([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(h.Sum(nil))
}

// session tells whether the request holds a valid cookie for the link.
func session(c *gin.Context, k []byte, l Link, at time.Time) bool {
	v, err := c.Cookie(cookieName)
	if err != nil {
		return false
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 || parts[0] != l.ID {
		return false
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || at.Unix() >= exp {
		return false
	}
	want := mac(k, "session", l.ID, strconv.FormatUint(l.Guest, 10), parts[1])
	return hmac.Equal([]byte(parts[2]), []byte(want))
}

func setSession(c *gin.Context, k []byte, l Link, at time.Time, ttl time.Duration) {
	if !l.ExpiresAt.IsZero() && at.Add(ttl).After(l.ExpiresAt) {
		ttl = l.ExpiresAt.Sub(at)
	}
	exp := strconv.FormatInt(at.Add(ttl).Unix(), 10)
	v := l.ID + "." + exp + "." + mac(k, "session", l.ID, strconv.FormatUint(l.Guest, 10), exp)
	secure := c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https"
	http.SetCookie(c.Writer, &http.Cookie{Name: cookieName, Value: v, Path: Path + l.Token, MaxAge: int(ttl.Seconds()),
		HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode})
}

// code is a link's emailed code, as the codes bucket keeps it.
type code struct {
	Mac    string `json:"mac"`
	Exp    int64  `json:"exp"`
	Tries  int    `json:"tries"`
	Locked int64  `json:"locked,omitempty"`
}

func newCode() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(b[:])%1000000)
}

// view is what the page template draws.
type view struct {
	Title, Token, State, Email, Error, Message string
	Waiting, Decided                           []requestView
	// Connect are the requests to connect an account asked of the guest,
	// Connected those done (forge 66d-4a).
	Connect, Connected []connectView
	// Shared are the documents shared with the guest (forge 66e-3).
	Shared []shareView
	// Space is the way into the client's space (forge 66g-3): opening it
	// when Joined, else the personal invite's link.
	Space  string
	Joined bool
}

type connectView struct {
	ID, Title, Network, Account string
	connection                  string
}

type requestView struct {
	ID, Title, Shown, Status, Note string
	Version                        int64
	// Posts are the social posts asked about, one per network (forge
	// 66c-4), and Draft the content item's own text beside them; Page says
	// it is a Docs page, read on its own page.
	Posts []postView
	Draft string
	Page  bool
}

var statusNames = map[string]string{"waiting": "Waiting", "approved": "Approved", "changes": "Changes asked", "withdrawn": "Withdrawn", "stale": "Changed since asked"}

func render(c *gin.Context, status int, v view) {
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("X-Frame-Options", "DENY")
	c.Header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src 'self'; form-action 'self'; frame-ancestors 'none'")
	c.Status(status)
	if err := pages.ExecuteTemplate(c.Writer, "review.html", v); err != nil {
		log.Error(c.Request.Context(), log.Wrap(err), "cannot render the review page")
	}
}

func notFound(c *gin.Context) {
	render(c, http.StatusNotFound, view{Title: "Review", State: "gone"})
}

// open finds the link and its guest, or answers not found.
func (s *Server) open(c *gin.Context) (Deps, Link, features.Principal, bool) {
	d := s.Deps()
	d.Limits = d.Limits.withDefaults()
	l, ok := find(c.Request.Context(), d, c.Param("token"))
	if !ok {
		notFound(c)
		return d, l, features.Principal{}, false
	}
	p, ok := guest(c.Request.Context(), l)
	if !ok {
		notFound(c)
		return d, l, p, false
	}
	return d, l, p, true
}

func (s *Server) get(c *gin.Context) {
	d, l, p, ok := s.open(c)
	if !ok {
		return
	}
	s.page(c, d, l, p, http.StatusOK, "", c.Query("done"))
}

// page draws the link's page: the code forms without a session, else the
// requests naming the guest.
func (s *Server) page(c *gin.Context, d Deps, l Link, p features.Principal, status int, errText, done string) {
	ctx := c.Request.Context()
	k, err := key(ctx, d, l.Tenant)
	if err != nil {
		log.Error(ctx, log.Wrap(err), "cannot read the review key")
		render(c, http.StatusServiceUnavailable, view{Title: l.Title, State: "gone", Error: "This page cannot be shown right now. Try again in a minute."})
		return
	}
	v := view{Title: l.Title, Token: l.Token, Error: errText, Email: masked(email(d, l))}
	if !session(c, k, l, now(d)) {
		v.State = "code"
		render(c, status, v)
		return
	}
	v.State = "list"
	switch done {
	case "approve":
		v.Message = "Approved. Thank you."
	case "changes":
		v.Message = "Your request for changes was sent."
	case "all":
		v.Message = "Everything waiting was approved. Thank you."
	}
	switch c.Query("oauth") {
	case "":
	case "done":
		v.Message = "Connected. Thank you."
	default:
		v.Error = "The sign-in did not finish. Try Connect again."
	}
	v.Waiting, v.Decided = requests(ctx, d, l, p)
	v.Connect, v.Connected = connects(ctx, d, l, p)
	v.Shared = shares(ctx, d, l, p)
	v.Space, v.Joined = yourSpace(c, d, l, email(d, l))
	render(c, status, v)
}

// requests are the requests naming the guest, read as the guest (their
// role's row rule decides which), waiting first.
func requests(ctx context.Context, d Deps, l Link, p features.Principal) (waiting, decided []requestView) {
	args := features.ServiceArgs{Ctx: ctx, Principal: p}
	res, err := data.Find(args, d.Records, data.Query{Entity: entityRequest, Limit: 200,
		Sort: []data.Sort{{Field: "_createdAt", Desc: true}}})
	if err != nil {
		log.Error(ctx, log.Wrap(err), "cannot read a guest's requests")
		return nil, nil
	}
	since := now(d).Add(-d.Limits.Decided)
	g := strconv.FormatUint(l.Guest, 10)
	// the guest's own decisions, so a request they decided waits no more
	// for them while the app folds it, or while others still decide
	mine := map[string]string{}
	by, _ := json.Marshal(g)
	if ds, err := data.Find(args, d.Records, data.Query{Entity: entityDecision, Where: map[string]json.RawMessage{"by": by}, Limit: 500}); err == nil {
		for _, x := range ds.Records {
			var v float64
			_ = json.Unmarshal(x["version"], &v)
			mine[str(x, "request")+"@"+strconv.FormatInt(int64(v), 10)] = str(x, "verdict")
		}
	}
	for _, r := range res.Records {
		var approvers []string
		_ = json.Unmarshal(r["approvers"], &approvers)
		named := false
		for _, a := range approvers {
			named = named || a == g
		}
		if !named {
			continue
		}
		var version float64
		_ = json.Unmarshal(r["version"], &version)
		st := str(r, "status")
		rv := requestView{ID: str(r, "_id"), Title: str(r, "title"), Shown: str(r, "shown"), Status: statusNames[st], Note: str(r, "note"), Version: int64(version)}
		rv.Posts, rv.Draft, rv.Page = preview(r)
		if st == "waiting" {
			switch mine[rv.ID+"@"+strconv.FormatInt(rv.Version, 10)] {
			case "approve":
				rv.Status = "You approved it"
				decided = append(decided, rv)
			case "changes":
				rv.Status = "You asked for changes"
				decided = append(decided, rv)
			default:
				waiting = append(waiting, rv)
			}
			continue
		}
		at, _ := time.Parse(time.RFC3339Nano, str(r, "_updatedAt"))
		if at.After(since) {
			decided = append(decided, rv)
		}
	}
	return waiting, decided
}

// sendCode mails a new code to the guest, at most CodesPer10Min a link.
func (s *Server) sendCode(c *gin.Context) {
	d, l, p, ok := s.open(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	to := email(d, l)
	if to == "" || d.Send == nil {
		s.page(c, d, l, p, http.StatusServiceUnavailable, "A code cannot be sent for this link. Ask whoever sent it for a new one.", "")
		return
	}
	rates, err := kvOf(ctx, d, l.Tenant, ratesBucket(l.Tenant), "Review links' rate limits (forge 66c-2)", 20*time.Minute)
	if err == nil {
		var allowed bool
		allowed, _, err = take(ctx, rates, "code."+l.ID, d.Limits.CodesPer10Min/600, d.Limits.CodesPer10Min, now(d))
		if err == nil && !allowed {
			s.page(c, d, l, p, http.StatusTooManyRequests, "Several codes were sent a moment ago. Use the latest one, or wait ten minutes for another.", "")
			return
		}
	}
	k, kerr := key(ctx, d, l.Tenant)
	codes, cerr := kvOf(ctx, d, l.Tenant, codesBucket(l.Tenant), "Review links' emailed codes (forge 66c-2)", 2*time.Hour)
	if err != nil || kerr != nil || cerr != nil {
		log.Error(ctx, log.Wrap(errors.Join(err, kerr, cerr)), "cannot keep a review code")
		s.page(c, d, l, p, http.StatusServiceUnavailable, "A code cannot be sent right now. Try again in a minute.", "")
		return
	}
	var held code
	rev := uint64(0)
	if e, err := codes.Get(ctx, l.ID); err == nil {
		rev = e.Revision()
		_ = json.Unmarshal(e.Value(), &held)
	}
	at := now(d)
	if held.Locked > at.Unix() {
		s.page(c, d, l, p, http.StatusTooManyRequests, "Too many wrong codes were tried. This link is locked for an hour.", "")
		return
	}
	n := newCode()
	// wrong tries count across codes, so asking for new ones does not reset them
	raw, _ := json.Marshal(code{Mac: mac(k, "code", l.ID, n), Exp: at.Add(d.Limits.CodeTTL).Unix(), Tries: held.Tries})
	if rev == 0 {
		_, err = codes.Create(ctx, l.ID, raw)
	} else {
		_, err = codes.Update(ctx, l.ID, raw, rev)
	}
	if err != nil {
		s.page(c, d, l, p, http.StatusConflict, "A code was just sent. Use that one.", "")
		return
	}
	if err := d.Send(ctx, l, to, n); err != nil {
		log.With("linkId", l.ID).Error(ctx, log.Wrap(err), "cannot send a review code")
		s.page(c, d, l, p, http.StatusBadGateway, "The code could not be sent. Ask whoever sent this link to check their mail connection.", "")
		return
	}
	v := view{Title: l.Title, Token: l.Token, State: "code", Email: masked(to), Message: "We sent a six-digit code to " + masked(to) + ". It works for ten minutes."}
	render(c, http.StatusOK, v)
}

// verify checks a code: right, it starts a session; wrong five times, it
// locks the link for an hour.
func (s *Server) verify(c *gin.Context) {
	d, l, p, ok := s.open(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	k, kerr := key(ctx, d, l.Tenant)
	codes, cerr := kvOf(ctx, d, l.Tenant, codesBucket(l.Tenant), "Review links' emailed codes (forge 66c-2)", 2*time.Hour)
	if kerr != nil || cerr != nil {
		s.page(c, d, l, p, http.StatusServiceUnavailable, "The code cannot be checked right now. Try again in a minute.", "")
		return
	}
	given := strings.TrimSpace(c.PostForm("code"))
	at := now(d)
	for try := 0; try < 5; try++ {
		e, err := codes.Get(ctx, l.ID)
		if err != nil {
			s.page(c, d, l, p, http.StatusBadRequest, "Ask for a code first.", "")
			return
		}
		var held code
		_ = json.Unmarshal(e.Value(), &held)
		switch {
		case held.Locked > at.Unix():
			s.page(c, d, l, p, http.StatusTooManyRequests, "Too many wrong codes were tried. This link is locked for an hour.", "")
			return
		case held.Mac == "" || at.Unix() >= held.Exp:
			s.page(c, d, l, p, http.StatusBadRequest, "That code has expired. Ask for a new one.", "")
			return
		case hmac.Equal([]byte(held.Mac), []byte(mac(k, "code", l.ID, given))):
			// used once
			if err := codes.Delete(ctx, l.ID, jetstream.LastRevision(e.Revision())); err != nil {
				continue
			}
			setSession(c, k, l, at, d.Limits.Session)
			c.Redirect(http.StatusSeeOther, Path+l.Token)
			return
		}
		held.Tries++
		msg := "That code is not right. Check the latest email and try again."
		if held.Tries >= d.Limits.Tries {
			held = code{Locked: at.Add(d.Limits.Lock).Unix()}
			msg = "Too many wrong codes were tried. This link is locked for an hour."
		}
		raw, _ := json.Marshal(held)
		if _, err := codes.Update(ctx, l.ID, raw, e.Revision()); err != nil {
			continue
		}
		s.page(c, d, l, p, http.StatusBadRequest, msg, "")
		return
	}
	s.page(c, d, l, p, http.StatusConflict, "Try again.", "")
}

// decide sends the guest's decision on one request, or approves every
// waiting one.
func (s *Server) decide(c *gin.Context) {
	d, l, p, ok := s.open(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	k, err := key(ctx, d, l.Tenant)
	if err != nil || !session(c, k, l, now(d)) {
		s.page(c, d, l, p, http.StatusUnauthorized, "Ask for a code to continue.", "")
		return
	}
	args := features.ServiceArgs{Ctx: ctx, Principal: p}
	send := func(id string, version int64, verdict, comment string) bus.Result {
		raw, _ := json.Marshal(map[string]any{"verdict": verdict, "version": version, "comment": comment})
		return d.Records.Bus.Execute(bus.Request{ServiceArgs: args, ID: "review-" + l.ID + "-" + id + "-" + strconv.FormatInt(version, 10) + "-" + verdict, Type: decideCommand, Target: id, Args: raw})
	}
	if c.PostForm("all") != "" {
		waiting, _ := requests(ctx, d, l, p)
		sent := map[string]int64{}
		for _, r := range waiting {
			if res := send(r.ID, r.Version, "approve", ""); res.Common.Code >= 300 {
				log.With("request", r.ID).Info(ctx, "a review's approve-all left one: %s", res.Common.Message)
				continue
			}
			sent[r.ID] = r.Version
		}
		readBack(ctx, d, l, p, sent)
		c.Redirect(http.StatusSeeOther, Path+l.Token+"?done=all")
		return
	}
	id := c.PostForm("request")
	verdict := c.PostForm("verdict")
	comment := strings.TrimSpace(c.PostForm("comment"))
	version, _ := strconv.ParseInt(c.PostForm("version"), 10, 64)
	if id == "" || (verdict != "approve" && verdict != "changes") {
		s.page(c, d, l, p, http.StatusBadRequest, "Choose Approve or Ask for changes.", "")
		return
	}
	if verdict == "changes" && comment == "" {
		s.page(c, d, l, p, http.StatusBadRequest, "Say what should change.", "")
		return
	}
	if len(comment) > 4000 {
		comment = comment[:4000]
	}
	res := send(id, version, verdict, comment)
	if res.Common.Code >= 300 {
		log.With("request", id).With("code", res.Common.ErrorCode).Info(ctx, "a review's decision was refused: %s", res.Common.Message)
		msg := "This was already decided, or it changed since you opened the page."
		if res.Common.ErrorCode == "version_changed" {
			msg = "It changed since you opened the page. Read it again before deciding."
		}
		s.page(c, d, l, p, http.StatusConflict, msg, "")
		return
	}
	readBack(ctx, d, l, p, map[string]int64{id: version})
	c.Redirect(http.StatusSeeOther, Path+l.Token+"?done="+verdict)
}

// readBackFor is how long a decision waits to be read back before the page
// is shown anyway.
const readBackFor = 3 * time.Second

// readBack waits until the guest's requests no longer wait on the decisions
// just sent (request id → version), so the page the browser goes to next
// does not list them again: a decision is committed before the records'
// projection shows it (forge 099-019). It gives up after readBackFor; the
// decisions stand either way.
func readBack(ctx context.Context, d Deps, l Link, p features.Principal, sent map[string]int64) {
	if len(sent) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, readBackFor)
	defer cancel()
	for pause := 20 * time.Millisecond; ; pause = min(2*pause, 250*time.Millisecond) {
		waiting, _ := requests(ctx, d, l, p)
		if ctx.Err() != nil {
			log.With("linkId", l.ID).Info(ctx, "a review's decisions were not read back in %s", readBackFor)
			return
		}
		if !slices.ContainsFunc(waiting, func(r requestView) bool { v, ok := sent[r.ID]; return ok && v == r.Version }) {
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(pause):
		}
	}
}
