// Package public is how people join a Nexus space by invite (forge 68c-2,
// documentation/Nexus.md › Changed in forge 68c-2): the join pages on the
// guest host, /join (type an open invite's code) and /join/<token>, and
// their API under /api/v1/guest/join/<token>. The person proves their
// address with the guest sign-in's emailed code, then the Nexus app joins
// them, as a guest of the inviting tenant unless they are its member, and
// the code starts their guest session too. The pages are plain; the guest
// client (forge 68g-1) draws its own from GET /api/v1/guest/join/<token>
// and GET /api/v1/guest/join?code=, and where it is served (68h) its
// /join routes take the place of these.
package public

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	formspublic "github.com/SgtFlame/foundation/backend/features/forms/public"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/guest"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/nexus/invites"
	"github.com/SgtFlame/foundation/backend/features/notifications"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/gin-gonic/gin"
)

var log = logging.In("nexus").Tags("join")

//go:embed templates/*.html
var templates embed.FS

var pages = template.Must(template.ParseFS(templates, "templates/*.html"))

// The Nexus app's records and command the join uses.
const (
	appID         = "nexus"
	entityInvite  = "nexusInvite"
	entitySpace   = "nexusSpace"
	entityMember  = "nexusSpaceMember"
	entityBlock   = "nexusBlock"
	joinCommand   = "nexus.invite.join"
	ratesBucket   = "nexus_join_rates"
	stampsBucket  = "nexus_join_stamps"
	defaultPerHr  = 60
	defaultGuests = 100
)

// Settings are the tenant's join settings (the Nexus app's).
type Settings struct {
	JoinsPerHour   int `json:"joinsPerHour"`
	GuestAllowance int `json:"guestAllowance"`
}

// Deps are what the join needs.
type Deps struct {
	Records data.Deps
	// Guest is the guest sign-in's deps: codes, sessions and the
	// services account.
	Guest guest.Deps
	// Tenants adds the guest (tenantservice.AddGuest) and takes them out
	// again when their join is refused.
	Tenants tenantservice.Service
	// Settings are the tenant's Nexus settings.
	Settings func(ctx context.Context, tenant uint64) Settings
	// TenantName names the inviting tenant on the page.
	TenantName func(ctx context.Context, tenant uint64) string
	// LeaveTenant takes a space guest out of the tenant (invites.Deps').
	LeaveTenant func(ctx context.Context, tenant, user uint64) (bool, error)
	// Topics reads the consent topics an invite asks about (forge 68u-1):
	// the Go to market app's, those still offered, in the order given;
	// nil or none without that app.
	Topics func(ctx context.Context, tenant uint64, ids []string) []Topic
	// Joined tells the Go to market app of a join that came from a landing
	// page's visitor or ticked consent topics (forge 68u-1), once the join
	// is made; nil for none.
	Joined func(ctx context.Context, j Joined)
	Now    func() time.Time
}

// Topic is a consent topic the join page asks about (forge 68u-1).
type Topic struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Text is the words the person sees beside the box (the topic's
	// consent text, else its description).
	Text string `json:"text,omitempty"`
}

// Joined is a join the Go to market app hears of (forge 68u-1): who
// joined which space by which invite, the landing page visitor and page
// the join link carried, and the consent topics they ticked.
type Joined struct {
	Tenant     uint64
	Invite     string
	Space      string
	SpaceName  string
	Membership string // <space>-<user>, the space membership's id
	User       uint64
	Email      string
	Name       string
	Visitor    string
	Page       string
	Status     string // joined or requested
	Member     bool   // a member of the tenant, not a guest
	Topics     []string
	Consents   []string
}

var (
	visitorRE = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)
	topicRE   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

// Visitor is a tracking visitor id as the landing page's snippet makes
// it, or empty.
func Visitor(s string) string {
	s = strings.TrimSpace(s)
	if visitorRE.MatchString(s) {
		return s
	}
	return ""
}

// Page is the http(s) address of the page a join link was on, without its
// query and fragment, or empty.
func Page(s string) string {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || len(s) > 2000 {
		return ""
	}
	u.RawQuery, u.Fragment, u.User = "", "", nil
	return u.String()
}

// Ticked keeps the consents that are the invite's topics, once each.
func Ticked(topics, consents []string) []string {
	out := []string{}
	for _, c := range consents {
		if slices.Contains(topics, c) && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

func (d Deps) topics(ctx context.Context, inv Invite) []Topic {
	if d.Topics == nil || len(inv.Topics) == 0 {
		return nil
	}
	return d.Topics(ctx, inv.Tenant, inv.Topics)
}

func (d Deps) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// Register adds the join pages and their API.
func Register(router gin.IRouter, deps func() Deps) {
	router.GET("/join", func(c *gin.Context) { codePage(c, deps()) })
	router.GET("/join/:token", func(c *gin.Context) { joinPage(c, deps()) })
	router.GET("/api/v1/guest/join", func(c *gin.Context) { lookup(c, deps()) })
	router.GET("/api/v1/guest/join/:token", func(c *gin.Context) { card(c, deps()) })
	router.POST("/api/v1/guest/join/:token/code", func(c *gin.Context) { askCode(c, deps()) })
	router.POST("/api/v1/guest/join/:token", func(c *gin.Context) { join(c, deps()) })
}

// Invite is an invite as the join reads it.
type Invite struct {
	ID, Space, Role, Kind, Email, Token, ExpiresAt string
	Domains, Topics                                []string
	MaxUses, Uses                                  int
	Approval, Revoked                              bool
	Tenant                                         uint64
}

// tenantOf reads the tenant from a token, i<tenant>_<secret>.
func tenantOf(token string) (uint64, bool) {
	rest, ok := strings.CutPrefix(token, "i")
	if !ok {
		return 0, false
	}
	t, secret, ok := strings.Cut(rest, "_")
	if !ok || len(secret) < 40 || len(token) > 80 {
		return 0, false
	}
	id, err := strconv.ParseUint(t, 10, 64)
	return id, err == nil && id != 0
}

func service(ctx context.Context, tenant uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(tenant)}
}

func field[T any](r data.Record, name string) T {
	var v T
	_ = json.Unmarshal(r[name], &v)
	return v
}

// findInvite reads the invite a token names, as the tenant's service.
func findInvite(ctx context.Context, d Deps, token string) (Invite, bool) {
	tenant, ok := tenantOf(token)
	if !ok || d.Records.Projections == nil {
		return Invite{}, false
	}
	raw, _ := json.Marshal(token)
	res, err := data.Find(service(ctx, tenant), d.Records, data.Query{Entity: entityInvite, Where: map[string]json.RawMessage{"token": raw}, Limit: 1})
	if err != nil || len(res.Records) == 0 {
		return Invite{}, false
	}
	r := res.Records[0]
	// the index matched; the token must match whole
	if !hmac.Equal([]byte(field[string](r, "token")), []byte(token)) {
		return Invite{}, false
	}
	return Invite{ID: field[string](r, "_id"), Space: field[string](r, "space"), Role: field[string](r, "role"), Kind: field[string](r, "kind"),
		Email: field[string](r, "email"), Token: token, ExpiresAt: field[string](r, "expiresAt"), Domains: field[[]string](r, "domains"),
		MaxUses: int(field[float64](r, "maxUses")), Uses: int(field[float64](r, "uses")), Approval: field[bool](r, "approval"),
		Revoked: field[bool](r, "revoked"), Topics: validTopics(field[[]string](r, "topics")), Tenant: tenant}, true
}

// problem is why an invite does not let this address in now; empty when
// it does (the join command checks again as it commits).
func (i Invite) problem(email string, now time.Time) string {
	switch {
	case i.Revoked:
		return "This invite was revoked."
	case i.ExpiresAt != "" && expired(i.ExpiresAt, now):
		return "This invite has expired."
	case i.Uses >= i.MaxUses && i.MaxUses > 0:
		return "This invite has been used up."
	}
	if email == "" {
		return ""
	}
	if i.Kind == "personal" && email != i.Email {
		return "This invite is for another email address."
	}
	if len(i.Domains) > 0 {
		_, dom, _ := strings.Cut(email, "@")
		for _, d := range i.Domains {
			if d == dom {
				return ""
			}
		}
		return "This invite is only for addresses at " + strings.Join(i.Domains, ", ") + "."
	}
	return ""
}

func expired(at string, now time.Time) bool {
	t, err := time.Parse(time.RFC3339, at)
	return err == nil && now.After(t)
}

func validTopics(ts []string) []string {
	out := []string{}
	for _, t := range ts {
		if topicRE.MatchString(t) && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

type spaceInfo struct {
	Name, Description, Icon string
}

func spaceOf(ctx context.Context, d Deps, tenant uint64, id string) (spaceInfo, bool) {
	r, _, err := data.Get(service(ctx, tenant), d.Records, entitySpace, id)
	if err != nil || len(r) == 0 || field[bool](r, "archived") {
		return spaceInfo{}, false
	}
	return spaceInfo{Name: field[string](r, "name"), Description: field[string](r, "description"), Icon: field[string](r, "icon")}, true
}

func blocked(ctx context.Context, d Deps, tenant uint64, email string) bool {
	raw, _ := json.Marshal(email)
	res, err := data.Find(service(ctx, tenant), d.Records, data.Query{Entity: entityBlock, Where: map[string]json.RawMessage{"email": raw}, Limit: 1})
	return err == nil && len(res.Records) > 0
}

func normalEmail(s string) (string, bool) {
	e := strings.ToLower(strings.TrimSpace(s))
	a, err := mail.ParseAddress(e)
	return e, err == nil && a.Address == e
}

func (d Deps) settings(ctx context.Context, tenant uint64) Settings {
	s := Settings{JoinsPerHour: defaultPerHr, GuestAllowance: defaultGuests}
	if d.Settings != nil {
		got := d.Settings(ctx, tenant)
		if got.JoinsPerHour > 0 {
			s.JoinsPerHour = got.JoinsPerHour
		}
		if got.GuestAllowance > 0 {
			s.GuestAllowance = got.GuestAllowance
		}
	}
	return s
}

type pageData struct {
	Token, Space, Description, Icon, Tenant, Problem, Code string
	Approval                                               bool
	Topics                                                 []Topic
}

// codePage asks for an open invite's code, or forwards a code to its
// invite's page.
func codePage(c *gin.Context, d Deps) {
	if toGuestHost(c) || !guest.OnHost(c) {
		return
	}
	ctx := c.Request.Context()
	code := invites.Normalize(c.Query("code"))
	if code == "" {
		render(c, http.StatusOK, "code.html", pageData{})
		return
	}
	t, ok, err := invites.Lookup(ctx, d.Guest.JetStream, code)
	if err == nil && ok {
		if r, _, err := data.Get(service(ctx, t.Tenant), d.Records, entityInvite, t.Invite); err == nil && len(r) > 0 && !field[bool](r, "revoked") {
			c.Redirect(http.StatusSeeOther, "/join/"+field[string](r, "token"))
			return
		}
	}
	render(c, http.StatusNotFound, "code.html", pageData{Code: code, Problem: "No invite has that code. Check it and try again."})
}

// joinPage shows the space and asks for the email address.
func joinPage(c *gin.Context, d Deps) {
	if toGuestHost(c) || !guest.OnHost(c) {
		return
	}
	ctx := c.Request.Context()
	inv, ok := findInvite(ctx, d, c.Param("token"))
	if !ok {
		render(c, http.StatusNotFound, "join.html", pageData{Problem: "This invite does not exist. Ask whoever invited you for a new one."})
		return
	}
	sp, ok := spaceOf(ctx, d, inv.Tenant, inv.Space)
	if !ok {
		render(c, http.StatusNotFound, "join.html", pageData{Problem: "This space is gone."})
		return
	}
	pd := pageData{Token: inv.Token, Space: sp.Name, Description: sp.Description, Icon: sp.Icon, Approval: inv.Approval, Problem: inv.problem("", d.now()), Topics: d.topics(ctx, inv)}
	if d.TenantName != nil {
		pd.Tenant = d.TenantName(ctx, inv.Tenant)
	}
	render(c, http.StatusOK, "join.html", pd)
}

// toGuestHost (forge 68h-1) sends an invite opened on another host, such as
// the workbench's, to the same address on the first guest host, reporting
// whether it did. Joining happens only on a guest host.
func toGuestHost(c *gin.Context) bool {
	if identity.OnGuestHost(c.Request) {
		return false
	}
	hosts := identity.GuestHosts(c.Request.Context())
	if len(hosts) == 0 {
		return false
	}
	c.Redirect(http.StatusFound, "https://"+hosts[0]+c.Request.URL.RequestURI())
	return true
}

// Card is what the guest client's join page shows of an invite (forge
// 68g-1): its space, the inviting tenant's name, whether a moderator
// approves, and what keeps anyone from joining now.
type Card struct {
	Token       string `json:"token"`
	Space       string `json:"space"`
	Description string `json:"description,omitempty"`
	Icon        string `json:"icon,omitempty"`
	Tenant      string `json:"tenant,omitempty"`
	Approval    bool   `json:"approval,omitempty"`
	Problem     string `json:"problem,omitempty"`
	// Topics are the consent topics to ask about, each unticked (forge
	// 68u-1).
	Topics []Topic `json:"topics,omitempty"`
}

// card answers GET /api/v1/guest/join/<token>: the join page's card, as
// JSON for the guest client (the plain page draws the same).
func card(c *gin.Context, d Deps) {
	if !guest.OnHost(c) {
		return
	}
	ctx := c.Request.Context()
	inv, ok := findInvite(ctx, d, c.Param("token"))
	if !ok {
		fail(c, http.StatusNotFound, "no_invite", "This invite does not exist. Ask whoever invited you for a new one.")
		return
	}
	sp, ok := spaceOf(ctx, d, inv.Tenant, inv.Space)
	if !ok {
		fail(c, http.StatusNotFound, "no_space", "This space is gone.")
		return
	}
	out := Card{Token: inv.Token, Space: sp.Name, Description: sp.Description, Icon: sp.Icon, Approval: inv.Approval, Problem: inv.problem("", d.now()), Topics: d.topics(ctx, inv)}
	if d.TenantName != nil {
		out.Tenant = d.TenantName(ctx, inv.Tenant)
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, out)
}

// lookup answers GET /api/v1/guest/join?code=<code>: the token of the open
// invite with that code, for the guest client's /join page.
func lookup(c *gin.Context, d Deps) {
	if !guest.OnHost(c) {
		return
	}
	ctx := c.Request.Context()
	code := invites.Normalize(c.Query("code"))
	if code != "" {
		t, ok, err := invites.Lookup(ctx, d.Guest.JetStream, code)
		if err == nil && ok {
			if r, _, err := data.Get(service(ctx, t.Tenant), d.Records, entityInvite, t.Invite); err == nil && len(r) > 0 && !field[bool](r, "revoked") {
				c.JSON(http.StatusOK, gin.H{"token": field[string](r, "token")})
				return
			}
		}
	}
	fail(c, http.StatusNotFound, "no_invite", "No invite has that code. Check it and try again.")
}

func render(c *gin.Context, status int, name string, pd pageData) {
	c.Header("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; form-action 'self'; frame-ancestors 'none'")
	c.Header("Cache-Control", "no-store")
	c.Status(status)
	c.Header("Content-Type", "text/html; charset=utf-8")
	if err := pages.ExecuteTemplate(c.Writer, name, pd); err != nil {
		log.Error(c.Request.Context(), log.Wrap(err), "cannot draw a join page")
	}
}

func fail(c *gin.Context, status int, code, message string) {
	c.AbortWithStatusJSON(status, gin.H{"errorCode": code, "message": message})
}

type codeRequest struct {
	Email    string `json:"email"`
	Stamp    string `json:"stamp"`
	Solution string `json:"solution"`
}

// askCode checks the invite lets the address in and mails it a code,
// within the tenant's joins an hour; while an invite is asked for fast
// (its bucket below half) the page first solves a challenge.
func askCode(c *gin.Context, d Deps) {
	if !guest.OnHost(c) {
		return
	}
	ctx := c.Request.Context()
	var req codeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "bad_email", "give your email address")
		return
	}
	email, ok := normalEmail(req.Email)
	if !ok {
		fail(c, http.StatusBadRequest, "bad_email", "give your email address")
		return
	}
	inv, ok := findInvite(ctx, d, c.Param("token"))
	if !ok {
		fail(c, http.StatusNotFound, "no_invite", "this invite does not exist")
		return
	}
	if p := inv.problem(email, d.now()); p != "" {
		fail(c, http.StatusForbidden, "invite_refused", p)
		return
	}
	sp, ok := spaceOf(ctx, d, inv.Tenant, inv.Space)
	if !ok {
		fail(c, http.StatusNotFound, "no_space", "this space is gone")
		return
	}
	// a blocked address is answered as any other, and mailed nothing
	quiet := blocked(ctx, d, inv.Tenant, email)
	st := d.settings(ctx, inv.Tenant)
	rates, err := guest.KV(ctx, d.Guest.JetStream, ratesBucket, "Joins to Nexus spaces an hour (forge 68c-2)", 2*time.Hour)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "try again in a minute")
		return
	}
	now := d.now()
	burst, rate := float64(st.JoinsPerHour), float64(st.JoinsPerHour)/3600
	if tokens, err := guest.Level(ctx, rates, fmt.Sprint("invite.", inv.Tenant, ".", inv.ID), rate, burst, now); err == nil {
		if diff := formspublic.DifficultyFor(tokens, burst); diff > 0 && !d.solved(ctx, req, inv, diff) {
			stamp, err := d.stamp(ctx, inv, diff)
			if err != nil {
				fail(c, http.StatusServiceUnavailable, "unavailable", "try again in a minute")
				return
			}
			c.AbortWithStatusJSON(http.StatusPreconditionRequired, gin.H{"errorCode": "challenge", "message": "solving a small puzzle first", "stamp": stamp, "difficulty": diff})
			return
		}
	}
	for _, id := range []string{fmt.Sprint("invite.", inv.Tenant, ".", inv.ID), fmt.Sprint("tenant.", inv.Tenant)} {
		if ok, _, err := guest.Take(ctx, rates, id, rate, burst, now); err == nil && !ok {
			fail(c, http.StatusTooManyRequests, "too_many_joins", "many people are joining right now; try again in a few minutes")
			return
		}
	}
	tenantName := ""
	if d.TenantName != nil {
		tenantName = d.TenantName(ctx, inv.Tenant)
	}
	where := sp.Name
	if tenantName != "" {
		where += " (" + tenantName + ")"
	}
	f := guest.IssueCode(ctx, d.Guest, guest.ClientIP(c), email, func(n string) *guest.Message {
		if quiet {
			return nil
		}
		return &guest.Message{To: email, Subject: n + " is your code to join " + where,
			Body: "Your code to join " + where + " is " + n + ".\n\nIt works for ten minutes. If you did not ask for it, you can ignore this email."}
	})
	if f != nil {
		f.Answer(c)
		return
	}
	c.JSON(http.StatusOK, gin.H{"sent": true})
}

type joinRequest struct {
	Email string `json:"email"`
	Code  string `json:"code"`
	Name  string `json:"name"`
	// Visitor and Page are the landing page visitor and page the join link
	// carried (?axv= and ?axp=, forge 68u-1).
	Visitor string `json:"visitor"`
	Page    string `json:"page"`
	// Consents are the topics the person ticked (forge 68u-1).
	Consents []string `json:"consents"`
}

// join checks the code, adds the person as a guest of the tenant (unless
// they are its member), has the Nexus app join them to the space, and
// starts their guest session.
func join(c *gin.Context, d Deps) {
	if !guest.OnHost(c) {
		return
	}
	ctx := c.Request.Context()
	var req joinRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "bad_code", "give your email address and its code")
		return
	}
	email, ok := normalEmail(req.Email)
	if !ok {
		fail(c, http.StatusBadRequest, "bad_email", "give your email address")
		return
	}
	inv, ok := findInvite(ctx, d, c.Param("token"))
	if !ok {
		fail(c, http.StatusNotFound, "no_invite", "this invite does not exist")
		return
	}
	if f := guest.CheckCode(ctx, d.Guest, email, req.Code); f != nil {
		f.Answer(c)
		return
	}
	if p := inv.problem(email, d.now()); p != "" {
		fail(c, http.StatusForbidden, "invite_refused", p)
		return
	}
	if blocked(ctx, d, inv.Tenant, email) {
		fail(c, http.StatusForbidden, "invite_refused", "This address may not join.")
		return
	}
	if d.Tenants == nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "try again in a minute")
		return
	}
	st := d.settings(ctx, inv.Tenant)
	name := strings.TrimSpace(req.Name)
	if len(name) > 80 {
		name = name[:80]
	}
	allowance := st.GuestAllowance
	if inv.Tenant == features.GlobalTenantID {
		allowance = 0 // global spaces have no allowance
	}
	added := d.Tenants.AddGuest(tenantservice.AddGuestArgs{ServiceArgs: service(ctx, inv.Tenant), TenantID: inv.Tenant, Email: email, Name: name, Space: true, Allowance: allowance})
	if added.Common.Code >= 300 {
		if added.Common.ErrorCode == "space_full" {
			d.full(ctx, inv.Tenant, allowance)
		}
		if added.Common.ErrorCode == "trial_guests" {
			// how to lift it is the owner's to know, not a stranger's
			fail(c, int(added.Common.Code), "space_full", "This space is full")
			return
		}
		fail(c, int(added.Common.Code), added.Common.ErrorCode, added.Common.Message)
		return
	}
	user := added.UserID
	args, _ := json.Marshal(map[string]any{"user": strconv.FormatUint(user, 10), "email": email})
	res := d.Records.Bus.Execute(bus.Request{ServiceArgs: features.ServiceArgs{Ctx: ctx, Principal: features.AppPrincipal(inv.Tenant, appID)},
		ID: fmt.Sprintf("join-%s-%d", inv.ID, user), Type: joinCommand, Target: inv.ID, Args: args})
	if res.Common.Code >= 300 {
		msg := res.Common.Message
		for _, p := range res.Problems {
			msg = p.Message
		}
		if !added.Member {
			d.leaveIfNowhere(ctx, inv.Tenant, user)
		}
		fail(c, http.StatusForbidden, "invite_refused", msg)
		return
	}
	status := "joined"
	if r, _, err := data.Get(service(ctx, inv.Tenant), d.Records, entityMember, inv.Space+"-"+strconv.FormatUint(user, 10)); err == nil && field[string](r, "status") == "requested" {
		status = "requested"
	}
	d.joined(ctx, inv, req, email, name, user, status, added.Member)
	out := gin.H{"status": status, "space": inv.Space, "tenant": strconv.FormatUint(inv.Tenant, 10), "member": added.Member}
	if added.Member {
		// a member uses the workbench; no guest session
		c.JSON(http.StatusOK, out)
		return
	}
	u, ok := guest.GuestUser(ctx, d.Guest.DB, email)
	if !ok {
		fail(c, http.StatusServiceUnavailable, "unavailable", "try again in a minute")
		return
	}
	guest.SignedIn(c, d.Guest, u, out)
}

// joined tells the Go to market app of a join that came from a landing
// page or ticked consents (forge 68u-1); a join with neither is not its
// business.
func (d Deps) joined(ctx context.Context, inv Invite, req joinRequest, email, name string, user uint64, status string, member bool) {
	if d.Joined == nil {
		return
	}
	j := Joined{Tenant: inv.Tenant, Invite: inv.ID, Space: inv.Space, Membership: inv.Space + "-" + strconv.FormatUint(user, 10), User: user,
		Email: email, Name: name, Visitor: Visitor(req.Visitor), Page: Page(req.Page), Status: status, Member: member,
		Topics: inv.Topics, Consents: Ticked(inv.Topics, req.Consents)}
	if j.Visitor == "" && len(j.Consents) == 0 {
		return
	}
	if sp, ok := spaceOf(ctx, d, inv.Tenant, inv.Space); ok {
		j.SpaceName = sp.Name
	}
	d.Joined(ctx, j)
}

// full tells the tenant's Owners, once a day, that a join was refused
// because the space guests allowance is reached.
func (d Deps) full(ctx context.Context, tenant uint64, allowance int) {
	owners := authz.Owners(tenant)
	if len(owners) == 0 {
		return
	}
	to := make([]string, len(owners))
	for i, o := range owners {
		to[i] = strconv.FormatUint(o, 10)
	}
	_, f := notifications.Notify(features.ServiceArgs{Ctx: ctx, Principal: features.AppPrincipal(tenant, appID)}, d.Records, notifications.Notification{
		Recipients: to, Kind: "space", Title: "Your spaces are full",
		Body: fmt.Sprintf("Someone could not join a space: this tenant has its %d space guests. Remove guests who left, or raise the allowance in the Nexus app's settings.", allowance),
		Key:  "nexus:guests:full:" + d.now().UTC().Format("2006-01-02")})
	if f != nil {
		log.Info(ctx, "cannot tell the Owners the spaces are full: %s", f.Message)
	}
}

// leaveIfNowhere takes a guest just added back out when the join was
// refused and they are in no space of the tenant.
func (d Deps) leaveIfNowhere(ctx context.Context, tenant, user uint64) {
	if d.LeaveTenant == nil {
		return
	}
	raw, _ := json.Marshal(strconv.FormatUint(user, 10))
	res, err := data.Find(service(ctx, tenant), d.Records, data.Query{Entity: entityMember, Where: map[string]json.RawMessage{"user": raw}, Limit: 1})
	if err != nil || len(res.Records) > 0 {
		return
	}
	if _, err := d.LeaveTenant(ctx, tenant, user); err != nil {
		log.Error(ctx, log.Wrap(err), "cannot take a refused joiner out of the tenant")
	}
}

// stamp signs a challenge for the invite: <invite>.<expiry>.<nonce>.<mac>.
func (d Deps) stamp(ctx context.Context, inv Invite, diff int) (string, error) {
	k, err := guest.Key(ctx, d.Guest.JetStream)
	if err != nil {
		return "", err
	}
	n := make([]byte, 12)
	_, _ = rand.Read(n)
	body := fmt.Sprintf("%d-%s.%d.%d.%s", inv.Tenant, inv.ID, diff, d.now().Add(10*time.Minute).Unix(), base64.RawURLEncoding.EncodeToString(n))
	return body + "." + sign(k, body), nil
}

func sign(k []byte, body string) string {
	m := hmac.New(sha256.New, k)
	m.Write([]byte("join-stamp:" + body))
	return hex.EncodeToString(m.Sum(nil))
}

// solved reports whether the request carries a fresh stamp for this
// invite, used once, and a solution of its difficulty.
func (d Deps) solved(ctx context.Context, req codeRequest, inv Invite, diff int) bool {
	parts := strings.Split(req.Stamp, ".")
	if len(parts) != 5 {
		return false
	}
	body := strings.Join(parts[:4], ".")
	k, err := guest.Key(ctx, d.Guest.JetStream)
	if err != nil || !hmac.Equal([]byte(sign(k, body)), []byte(parts[4])) {
		return false
	}
	given, _ := strconv.Atoi(parts[1])
	exp, _ := strconv.ParseInt(parts[2], 10, 64)
	if parts[0] != fmt.Sprintf("%d-%s", inv.Tenant, inv.ID) || given < diff || d.now().Unix() > exp {
		return false
	}
	if !formspublic.Solves(req.Stamp, given, req.Solution) {
		return false
	}
	used, err := guest.KV(ctx, d.Guest.JetStream, stampsBucket, "Join challenges already solved (forge 68c-2)", 15*time.Minute)
	if err != nil {
		return false
	}
	_, err = used.Create(ctx, parts[3], []byte("1"))
	return err == nil
}
