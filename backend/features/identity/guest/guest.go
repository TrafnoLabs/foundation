// Package guest is guests' own sign-in (forge 68b-1,
// documentation/MultiTenant.md › Changed in forge 68b-1): a person with a
// guest membership somewhere signs in on a guest host with a code mailed
// by the deployment's sender, into a guest session that has no tenant.
// Codes, locks and rate limits live in JetStream, so any process verifies
// a code another sent.
package guest

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/limits"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
	"github.com/nats-io/nats.go/jetstream"
	"gorm.io/gorm"
)

var log = logging.In("identity").Tags("guest")

// The guest session's cookies: HTTP-only, SameSite=Strict and host-only,
// so they never reach the workbench's host.
const (
	AccessCookie  = "axiom_guest_access"
	RefreshCookie = "axiom_guest_refresh"
	AccessPath    = "/api"
	RefreshPath   = "/api/v1/guest"
	// Path is where the guest routes are.
	Path = "/api/v1/guest/"
)

// The buckets, in the services account (a guest belongs to no one tenant).
const (
	keysBucket  = "identity_guest_keys"
	codesBucket = "identity_guest_codes"
	ratesBucket = "identity_guest_rates"
)

// ErrNoSender is Send's error when the deployment has no mail sender.
var ErrNoSender = errors.New("guest: the deployment has no mail sender")

// Limits are the codes' rules.
type Limits struct {
	CodeTTL time.Duration // 10 minutes
	Tries   int           // wrong codes before the lock, 5
	Lock    time.Duration // 1 hour
	// CodesPer10Min is how many codes one email gets in ten minutes, 3;
	// CodesPerHourPerIP how many one address asks for in an hour, 20.
	CodesPer10Min     float64
	CodesPerHourPerIP float64
}

func (l Limits) withDefaults() Limits {
	if l.CodeTTL == 0 {
		l.CodeTTL = 10 * time.Minute
	}
	if l.Tries == 0 {
		l.Tries = 5
	}
	if l.Lock == 0 {
		l.Lock = time.Hour
	}
	if l.CodesPer10Min == 0 {
		l.CodesPer10Min = 3
	}
	if l.CodesPerHourPerIP == 0 {
		l.CodesPerHourPerIP = 20
	}
	return l
}

// Message is a mail the deployment's sender sends.
type Message struct {
	To, Subject, Body string
	// ID, when it is given, is the mail's own: sent again with it, the
	// mail server gets it once.
	ID string
}

// Deps are what the routes need.
type Deps struct {
	// DB is the application database (users and memberships).
	DB     *gorm.DB
	Signer *identity.Signer
	// JetStream is the services account's.
	JetStream jetstream.JetStream
	// Send mails through the deployment's sender (identity.mail); it
	// returns ErrNoSender when none is set.
	Send func(ctx context.Context, m Message) error
	// Configured tells whether the deployment has a mail sender, without
	// sending.
	Configured func(ctx context.Context) bool
	// Brand is what the sign-in page shows.
	Brand  func(ctx context.Context) Brand
	Limits Limits
	// Purpose keeps a code for one thing from being used for another, such
	// as signUp for the sign-up page (forge 88k-2); empty for signing in and
	// joining a space. Letters only.
	Purpose string
	// Now is the clock (time.Now when nil), for tests.
	Now func() time.Time
}

func (d Deps) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

func (d Deps) sessions() identity.Sessions {
	return identity.Sessions{DB: d.DB, Signer: d.Signer, Now: d.Now}
}

// Server serves the guest routes.
type Server struct {
	Deps func() Deps
}

// Register adds the guest routes to router, the root router (they are
// under /api/v1/guest but outside the member session's groups).
func Register(router gin.IRouter, deps func() Deps) *Server {
	s := &Server{Deps: deps}
	router.GET(Path+"status", s.status)
	router.POST(Path+"code", s.code)
	router.POST(Path+"verify", s.verify)
	router.POST(Path+"refresh", s.refresh)
	router.POST(Path+"logout", s.logout)
	router.POST(Path+"login", s.login)
	router.POST(Path+"method", s.method)
	router.POST(Path+"account", s.saveAccount)
	router.POST(Path+"leave/code", s.leaveCode)
	router.POST(Path+"leave", s.leave)
	router.GET("/digest/:token", s.digestPage)
	router.POST("/digest/:token", s.digestPage)
	return s
}

// Authenticate is a guest session's principal: the user with no tenant,
// marked a guest; anonymous without a valid guest token. Only the guest
// routes and the live connection (68d) accept it.
func Authenticate(r *http.Request, signer *identity.Signer) (features.Principal, error) {
	c, err := r.Cookie(AccessCookie)
	if err != nil || c.Value == "" {
		return features.AnonymousPrincipal(), identity.ErrNoSession
	}
	p, err := signer.VerifyGuest(c.Value)
	if err != nil {
		if !errors.Is(err, identity.ErrExpired) {
			err = identity.ErrNoSession
		}
		return features.AnonymousPrincipal(), err
	}
	return p, nil
}

func fail(c *gin.Context, status int, code, message string) {
	c.JSON(status, gin.H{"message": message, "errorCode": code})
}

// onHost refuses a request not made to a guest host.
func onHost(c *gin.Context) bool {
	if identity.OnGuestHost(c.Request) {
		return true
	}
	fail(c, http.StatusForbidden, "wrong_host", "guests sign in at the guest address; members sign in at the workbench")
	return false
}

// status tells the sign-in page whether this is a guest host, its brand,
// whether codes can be sent and who is signed in.
func (s *Server) status(c *gin.Context) {
	d := s.Deps()
	ctx := c.Request.Context()
	out := gin.H{"guestHost": identity.OnGuestHost(c.Request), "mail": d.Configured != nil && d.Configured(ctx)}
	if d.Brand != nil {
		out["brand"] = d.Brand(ctx)
	}
	if p, err := Authenticate(c.Request, d.Signer); err == nil {
		var u identity.User
		if d.DB.WithContext(ctx).First(&u, p.UserID).Error == nil {
			out["account"] = account(u)
			out["askMethod"] = askMethod(u, d.now())
		}
	} else if errors.Is(err, identity.ErrExpired) {
		out["expired"] = true
	}
	c.JSON(http.StatusOK, out)
}

func account(u identity.User) gin.H {
	return gin.H{"id": fmt.Sprint(u.ID), "name": u.DisplayName, "email": u.Email, "signInMethod": u.SignInMethod,
		"avatar": u.Avatar, "zone": u.Zone, "digest": identity.DigestOf(u), "digestDay": u.DigestDay}
}

// askMethod tells whether the guest client should ask how u wants to sign
// in (forge 68b-2): after their second sign-in by code, once, and again
// 30 days after *Ask me later*.
func askMethod(u identity.User, at time.Time) bool {
	return u.SignInMethod == "" && u.CodeSignIns >= 2 && (u.AskMethodAfter == nil || !at.Before(*u.AskMethodAfter))
}

type emailRequest struct {
	Email string `json:"email"`
	Code  string `json:"code"`
}

// emailKey is the codes' key for an address: its hash, so the bucket
// names nobody.
func emailKey(email string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return hex.EncodeToString(sum[:16])
}

// codeKey is emailKey for what the codes are for. Limits are not kept
// apart: they protect one mailbox.
func (d Deps) codeKey(email string) string {
	if d.Purpose == "" {
		return emailKey(email)
	}
	return d.Purpose + "." + emailKey(email)
}

// code is an email's code, as the codes bucket keeps it.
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

func mac(k []byte, parts ...string) string {
	h := hmac.New(sha256.New, k)
	h.Write([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(h.Sum(nil))
}

func kvOf(ctx context.Context, js jetstream.JetStream, bucket, about string, ttl time.Duration) (jetstream.KeyValue, error) {
	kv, err := js.KeyValue(ctx, bucket)
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		kv, err = js.CreateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: bucket, History: 1, TTL: ttl, Description: about}))
		if errors.Is(err, jetstream.ErrBucketExists) {
			kv, err = js.KeyValue(ctx, bucket)
		}
	}
	return kv, err
}

// key is the deployment's key for the codes: made once, shared by every
// process.
func key(ctx context.Context, js jetstream.JetStream) ([]byte, error) {
	kv, err := kvOf(ctx, js, keysBucket, "Guest sign-in codes' key (forge 68b-1)", 0)
	if err != nil {
		return nil, err
	}
	if e, err := kv.Get(ctx, "codes"); err == nil {
		return e.Value(), nil
	} else if !errors.Is(err, jetstream.ErrKeyNotFound) {
		return nil, err
	}
	k := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, k); err != nil {
		return nil, err
	}
	if _, err := kv.Create(ctx, "codes", k); err != nil && !errors.Is(err, jetstream.ErrKeyExists) {
		return nil, err
	}
	e, err := kv.Get(ctx, "codes")
	if err != nil {
		return nil, err
	}
	return e.Value(), nil
}

// guestUser is the enabled user with this email who is a guest somewhere.
func guestUser(ctx context.Context, gdb *gorm.DB, email string) (identity.User, bool) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return identity.User{}, false
	}
	var users []identity.User
	if err := gdb.WithContext(ctx).Where("LOWER(email) = ? AND disabled = ?", email, false).Order("id").Find(&users).Error; err != nil {
		return identity.User{}, false
	}
	for _, u := range users {
		var n int64
		if gdb.WithContext(ctx).Model(&identity.Membership{}).Where("user_id = ? AND kind = ?", u.ID, identity.KindGuest).Count(&n).Error == nil && n > 0 {
			return u, true
		}
	}
	return identity.User{}, false
}

// Failure is why a code was not issued or not accepted: an HTTP status,
// an error code and a message for the person.
type Failure struct {
	Status        int
	Code, Message string
}

func (f *Failure) answer(c *gin.Context) { fail(c, f.Status, f.Code, f.Message) }

// Answer writes the failure as the guest routes do.
func (f *Failure) Answer(c *gin.Context) { f.answer(c) }

// IssueCode keeps a new six-digit code for the address, within the limits
// (per client address ip and per email), and mails message(code) when it
// gives one: a code is kept for every address so verifying answers the
// same for anyone, and only the caller decides whom it is sent to (forge
// 68c-2: joining a space mails anyone the invite lets in).
func IssueCode(ctx context.Context, d Deps, ip, email string, message func(code string) *Message) *Failure {
	d.Limits = d.Limits.withDefaults()
	if d.Configured == nil || !d.Configured(ctx) || d.Send == nil {
		return &Failure{http.StatusServiceUnavailable, "mail_not_configured", "guest sign-in is not set up yet: the deployment has no mail sender"}
	}
	at := d.now()
	rates, err := kvOf(ctx, d.JetStream, ratesBucket, "Guest sign-in rate limits (forge 68b-1)", 2*time.Hour)
	if err != nil {
		log.Error(ctx, log.Wrap(err), "cannot read the guest rate limits")
		return &Failure{http.StatusServiceUnavailable, "unavailable", "try again in a minute"}
	}
	if ok, _, err := limits.Take(ctx, rates, "ip."+emailKey(ip), d.Limits.CodesPerHourPerIP/3600, d.Limits.CodesPerHourPerIP, at); err == nil && !ok {
		return &Failure{http.StatusTooManyRequests, "too_many_codes", "too many codes were asked for from here; try again later"}
	}
	ek := emailKey(email)
	if ok, _, err := limits.Take(ctx, rates, "email."+ek, d.Limits.CodesPer10Min/600, d.Limits.CodesPer10Min, at); err == nil && !ok {
		return &Failure{http.StatusTooManyRequests, "too_many_codes", "several codes were sent a moment ago; use the latest one, or wait ten minutes"}
	}
	ek = d.codeKey(email)
	k, kerr := key(ctx, d.JetStream)
	codes, cerr := kvOf(ctx, d.JetStream, codesBucket, "Guest sign-in codes (forge 68b-1)", 2*time.Hour)
	if kerr != nil || cerr != nil {
		log.Error(ctx, log.Wrap(errors.Join(kerr, cerr)), "cannot keep a guest code")
		return &Failure{http.StatusServiceUnavailable, "unavailable", "try again in a minute"}
	}
	var held code
	rev := uint64(0)
	if e, err := codes.Get(ctx, ek); err == nil {
		rev = e.Revision()
		_ = json.Unmarshal(e.Value(), &held)
	}
	if held.Locked > at.Unix() {
		return &Failure{http.StatusTooManyRequests, "locked", "too many wrong codes were tried; try again in an hour"}
	}
	// wrong tries count across codes
	n := newCode()
	raw, _ := json.Marshal(code{Mac: mac(k, "code", ek, n), Exp: at.Add(d.Limits.CodeTTL).Unix(), Tries: held.Tries})
	if rev == 0 {
		_, err = codes.Create(ctx, ek, raw)
	} else {
		_, err = codes.Update(ctx, ek, raw, rev)
	}
	if err != nil {
		return &Failure{http.StatusConflict, "code_just_sent", "a code was just sent; use that one"}
	}
	if m := message(n); m != nil {
		// sent apart from the answer, so its time tells nothing either
		go func() {
			sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
			defer cancel()
			if err := d.Send(sctx, *m); err != nil {
				log.Error(sctx, log.Wrap(err), "cannot send a guest's code")
			}
		}()
	}
	return nil
}

// code mails a six-digit code to the address when it belongs to a guest,
// and answers the same whether or not it does, so it tells nobody who is
// a guest.
func (s *Server) code(c *gin.Context) {
	if !onHost(c) {
		return
	}
	d := s.Deps()
	d.Limits = d.Limits.withDefaults()
	ctx := c.Request.Context()
	var req emailRequest
	if err := c.ShouldBindJSON(&req); err != nil || !strings.Contains(req.Email, "@") {
		fail(c, http.StatusBadRequest, "bad_email", "give an email address")
		return
	}
	f := IssueCode(ctx, d, ClientIP(c), req.Email, func(n string) *Message {
		u, ok := guestUser(ctx, d.DB, req.Email)
		if !ok {
			if u, until := closedGuest(ctx, d.DB, req.Email); until != nil {
				return backMessage(u, *until, n)
			}
			return nil
		}
		return &Message{To: u.Email, Subject: n + " is your sign-in code",
			Body: "Your code to sign in as a guest is " + n + ".\n\nIt works for ten minutes. If you did not ask for it, you can ignore this email."}
	})
	if f != nil {
		f.answer(c)
		return
	}
	c.JSON(http.StatusOK, gin.H{"sent": true, "expiresAt": d.now().Add(d.Limits.CodeTTL).UTC().Format(time.RFC3339)})
}

// CheckCode accepts the address's code once, or says why not; five wrong
// codes lock the address for an hour.
func CheckCode(ctx context.Context, d Deps, email, given string) *Failure {
	d.Limits = d.Limits.withDefaults()
	k, kerr := key(ctx, d.JetStream)
	codes, cerr := kvOf(ctx, d.JetStream, codesBucket, "Guest sign-in codes (forge 68b-1)", 2*time.Hour)
	if kerr != nil || cerr != nil {
		return &Failure{http.StatusServiceUnavailable, "unavailable", "try again in a minute"}
	}
	ek := d.codeKey(email)
	given = strings.TrimSpace(given)
	at := d.now()
	for try := 0; try < 5; try++ {
		e, err := codes.Get(ctx, ek)
		if err != nil {
			return &Failure{http.StatusBadRequest, "no_code", "ask for a code first"}
		}
		var held code
		_ = json.Unmarshal(e.Value(), &held)
		switch {
		case held.Locked > at.Unix():
			return &Failure{http.StatusTooManyRequests, "locked", "too many wrong codes were tried; try again in an hour"}
		case held.Mac == "" || at.Unix() >= held.Exp:
			return &Failure{http.StatusBadRequest, "code_expired", "that code has expired; ask for a new one"}
		case hmac.Equal([]byte(held.Mac), []byte(mac(k, "code", ek, given))):
			// used once
			if err := codes.Delete(ctx, ek, jetstream.LastRevision(e.Revision())); err != nil {
				continue
			}
			return nil
		}
		held.Tries++
		f := &Failure{http.StatusBadRequest, "bad_code", "that code is not right; check the latest email"}
		if held.Tries >= d.Limits.Tries {
			held = code{Locked: at.Add(d.Limits.Lock).Unix()}
			f = &Failure{http.StatusTooManyRequests, "locked", "too many wrong codes were tried; try again in an hour"}
		}
		raw, _ := json.Marshal(held)
		if _, err := codes.Update(ctx, ek, raw, e.Revision()); err != nil {
			continue
		}
		return f
	}
	return &Failure{http.StatusConflict, "conflict", "try again"}
}

// verify checks a code: right, and the address a guest's, it starts the
// guest session; wrong five times, it locks the address for an hour.
func (s *Server) verify(c *gin.Context) {
	if !onHost(c) {
		return
	}
	d := s.Deps()
	ctx := c.Request.Context()
	var req emailRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "bad_code", "give the email address and its code")
		return
	}
	if f := CheckCode(ctx, d, req.Email, req.Code); f != nil {
		f.answer(c)
		return
	}
	u, ok := guestUser(ctx, d.DB, req.Email)
	if !ok {
		if gone, until := closedGuest(ctx, d.DB, req.Email); until != nil { // its mail said so
			if err := d.keeper().Undo(rest.Args(c), gone.ID); err == nil {
				gone.Disabled = false
				SignedIn(c, d, gone, gin.H{"broughtBack": true})
				return
			}
		}
		// a code for an address that is no guest's was never sent
		fail(c, http.StatusBadRequest, "bad_code", "that code is not right; check the latest email")
		return
	}
	SignedIn(c, d, u)
}

// SignedIn counts a sign-in by code for u and starts u's guest session,
// answering with it (forge 68c-2: a join's code is the sign-in too).
func SignedIn(c *gin.Context, d Deps, u identity.User, extra ...gin.H) {
	ctx := c.Request.Context()
	if err := d.DB.WithContext(ctx).Model(&identity.User{}).Where("id = ?", u.ID).
		Update("code_sign_ins", gorm.Expr("code_sign_ins + 1")).Error; err != nil {
		log.Error(ctx, log.Wrap(err), "cannot count a guest's sign-in")
	}
	u.CodeSignIns++
	(&Server{}).start(c, d, u, extra...)
}

// Take takes one from the token bucket id in kv, refilled at rate a second
// up to burst; false when it is empty (shared by the guest pages, forge
// 68c-2). Tokens left are given for a page that shows a challenge when
// they run low.
func Take(ctx context.Context, kv jetstream.KeyValue, id string, rate, burst float64, now time.Time) (bool, float64, error) {
	ok, _, err := limits.Take(ctx, kv, id, rate, burst, now)
	if err != nil || !ok {
		return ok, 0, err
	}
	left, _ := limits.Level(ctx, kv, id, rate, burst, now)
	return ok, left, nil
}

// KV is one of the services account's buckets for the guest pages,
// made on first use.
func KV(ctx context.Context, js jetstream.JetStream, bucket, about string, ttl time.Duration) (jetstream.KeyValue, error) {
	return kvOf(ctx, js, bucket, about, ttl)
}

// Key is the guest pages' signing key, kept in the services account.
func Key(ctx context.Context, js jetstream.JetStream) ([]byte, error) { return key(ctx, js) }

// GuestUser is the guest with this email, if any.
func GuestUser(ctx context.Context, gdb *gorm.DB, email string) (identity.User, bool) {
	return guestUser(ctx, gdb, email)
}

// ClientIP is the request's client address, as the guest routes count it.
func ClientIP(c *gin.Context) string { return rest.Visitor(c) }

// OnHost answers 403 wrong_host and reports false off the guest hosts.
func OnHost(c *gin.Context) bool { return onHost(c) }

// start begins u's guest session and answers with it.
func (s *Server) start(c *gin.Context, d Deps, u identity.User, extra ...gin.H) {
	ctx := c.Request.Context()
	sess, err := d.sessions().StartGuest(ctx, u)
	if err != nil {
		log.Error(ctx, log.Wrap(err), "cannot start a guest session")
		fail(c, http.StatusServiceUnavailable, "unavailable", "try again in a minute")
		return
	}
	setSession(c, sess)
	out := gin.H{"expiresAt": sess.AccessExpires.UTC().Format(time.RFC3339), "account": account(u), "askMethod": askMethod(u, d.now())}
	for _, e := range extra {
		for k, v := range e {
			out[k] = v
		}
	}
	c.JSON(http.StatusOK, out)
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// login signs a guest in with their password (forge 68b-2). Ten wrong
// passwords an hour for one address are refused; an email code always
// works instead, so there is no reset of its own.
func (s *Server) login(c *gin.Context) {
	if !onHost(c) {
		return
	}
	d := s.Deps()
	d.Limits = d.Limits.withDefaults()
	ctx := c.Request.Context()
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Email == "" || req.Password == "" {
		fail(c, http.StatusBadRequest, "bad_login", "give the email address and password")
		return
	}
	rates, err := kvOf(ctx, d.JetStream, ratesBucket, "Guest sign-in rate limits (forge 68b-1)", 2*time.Hour)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "try again in a minute")
		return
	}
	if ok, _, err := limits.Take(ctx, rates, "login."+emailKey(req.Email), 10.0/3600, 10, d.now()); err == nil && !ok {
		fail(c, http.StatusTooManyRequests, "too_many_tries", "too many wrong passwords; sign in with an email code instead")
		return
	}
	u, ok := guestUser(ctx, d.DB, req.Email)
	if !ok {
		identity.VerifyNobody(req.Password)
		fail(c, http.StatusUnauthorized, "bad_login", "that email and password do not match; sign in with an email code instead")
		return
	}
	if !identity.VerifyPassword(u.PasswordHash, req.Password) {
		fail(c, http.StatusUnauthorized, "bad_login", "that email and password do not match; sign in with an email code instead")
		return
	}
	s.start(c, d, u)
}

type methodRequest struct {
	Method   string `json:"method"`
	Password string `json:"password"`
}

// method answers the client's question after the second sign-in by code
// (forge 68b-2): password (with the password; the account's, so the same
// person's member sign-in uses it too), code, or later (asked again in 30
// days). Setting a password ends the person's other sessions.
func (s *Server) method(c *gin.Context) {
	if !onHost(c) {
		return
	}
	d := s.Deps()
	ctx := c.Request.Context()
	p, err := Authenticate(c.Request, d.Signer)
	if err != nil {
		status, code := http.StatusUnauthorized, "unauthenticated"
		if errors.Is(err, identity.ErrExpired) {
			code = "session_expired"
		}
		fail(c, status, code, "sign in first")
		return
	}
	var req methodRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "bad_method", "method is password, code or later")
		return
	}
	var u identity.User
	if err := d.DB.WithContext(ctx).First(&u, p.UserID).Error; err != nil {
		fail(c, http.StatusUnauthorized, "unauthenticated", "sign in first")
		return
	}
	switch req.Method {
	case identity.SignInCode:
		err = d.DB.WithContext(ctx).Model(&u).Updates(map[string]any{"sign_in_method": identity.SignInCode, "ask_method_after": nil}).Error
	case "later":
		after := d.now().Add(30 * 24 * time.Hour)
		err = d.DB.WithContext(ctx).Model(&u).Update("ask_method_after", after).Error
	case identity.SignInPassword:
		// With two-factor sign-in the password changes where that was given
		if methods, merr := identity.MethodsOf(d.DB.WithContext(ctx), u.ID); merr != nil || len(methods) > 0 {
			if merr != nil {
				fail(c, http.StatusServiceUnavailable, "unavailable", "try again in a minute")
				return
			}
			fail(c, http.StatusConflict, "second_step_on", "Your account has two-factor sign-in. Change its password in Axiom, in Account › Security")
			return
		}
		if perr := identity.CheckPassword(req.Password); perr != nil {
			fail(c, http.StatusBadRequest, "weak_password", perr.Error())
			return
		}
		hash, herr := identity.HashPassword(req.Password)
		if herr != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "try again in a minute")
			return
		}
		err = d.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := tx.Model(&u).Updates(map[string]any{"password_hash": hash, "sign_in_method": identity.SignInPassword,
				"ask_method_after": nil, "policy_version": gorm.Expr("policy_version + 1")}).Error; err != nil {
				return err
			}
			return d.sessions().SignOutEverywhere(tx, u.ID)
		})
		if err == nil {
			if err = d.DB.WithContext(ctx).First(&u, u.ID).Error; err == nil {
				s.start(c, d, u) // a new session in place of the ended ones
				return
			}
		}
	default:
		fail(c, http.StatusBadRequest, "bad_method", "method is password, code or later")
		return
	}
	if err != nil {
		log.Error(ctx, log.Wrap(err), "cannot keep a guest's sign-in method")
		fail(c, http.StatusServiceUnavailable, "unavailable", "try again in a minute")
		return
	}
	_ = d.DB.WithContext(ctx).First(&u, u.ID).Error
	c.JSON(http.StatusOK, gin.H{"account": account(u), "askMethod": askMethod(u, d.now())})
}

// refresh rotates the guest session's refresh token; a session whose
// person is no longer a guest anywhere ends.
func (s *Server) refresh(c *gin.Context) {
	if !onHost(c) {
		return
	}
	d := s.Deps()
	token := ""
	if ck, err := c.Request.Cookie(RefreshCookie); err == nil {
		token = ck.Value
	}
	sess, err := d.sessions().RotateGuest(c.Request.Context(), token)
	if err != nil {
		clearSession(c)
		if errors.Is(err, identity.ErrBadRefresh) || errors.Is(err, identity.ErrReused) {
			fail(c, http.StatusUnauthorized, "session_ended", "sign in again")
			return
		}
		log.Error(c.Request.Context(), log.Wrap(err), "cannot refresh a guest session")
		fail(c, http.StatusServiceUnavailable, "unavailable", "try again in a minute")
		return
	}
	setSession(c, sess)
	c.JSON(http.StatusOK, gin.H{"expiresAt": sess.AccessExpires.UTC().Format(time.RFC3339), "account": account(sess.User)})
}

// logout ends the guest session.
func (s *Server) logout(c *gin.Context) {
	d := s.Deps()
	if ck, err := c.Request.Cookie(RefreshCookie); err == nil && ck.Value != "" {
		if err := d.sessions().End(c.Request.Context(), ck.Value); err != nil {
			log.Error(c.Request.Context(), log.Wrap(err), "cannot end a guest session")
		}
	}
	clearSession(c)
	c.Status(http.StatusNoContent)
}

func setSession(c *gin.Context, s identity.Session) {
	setCookie(c, AccessCookie, s.Access, AccessPath, s.AccessExpires)
	if s.Refresh != "" {
		setCookie(c, RefreshCookie, s.Refresh, RefreshPath, s.RefreshExpires)
	}
}

func clearSession(c *gin.Context) {
	setCookie(c, AccessCookie, "", AccessPath, time.Unix(0, 0))
	setCookie(c, RefreshCookie, "", RefreshPath, time.Unix(0, 0))
}

// setCookie sets a host-only cookie (no Domain), so a guest's cookies
// never reach another host.
func setCookie(c *gin.Context, name, value, path string, expires time.Time) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name: name, Value: value, Path: path, Expires: expires,
		HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Secure: c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https",
	})
}

// Level is a bucket's tokens now, without taking one (forge 68c-2).
func Level(ctx context.Context, kv jetstream.KeyValue, id string, rate, burst float64, now time.Time) (float64, error) {
	return limits.Level(ctx, kv, id, rate, burst, now)
}
