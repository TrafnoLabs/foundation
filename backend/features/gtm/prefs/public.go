package gtmprefs

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/gin-gonic/gin"
)

var log = logging.In("gtm").Tags("prefs")

// App is the Go to market app's id, whose principal records the changes.
const App = "gtm"

// Deps are what the preference centre reads and writes through.
type Deps struct {
	Records   data.Deps
	JetStream JetStreamFor
	// Now is the clock (time.Now when nil), for tests.
	Now func() time.Time
}

func now(d Deps) time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// Server serves the preference centre.
type Server struct {
	Deps func() Deps
}

// Register adds the preference routes and the link redirector (forge 62c-1d) to router (outside /api/v1: no session).
func Register(router gin.IRouter, deps func() Deps) {
	s := &Server{Deps: deps}
	router.GET(Path+":token", s.get)
	router.POST(Path+":token", s.save)
	router.POST(Path+":token/unsubscribe", s.oneClick)
	router.GET(Path+":token/confirm/:topic", s.confirmPage)
	router.POST(Path+":token/confirm/:topic", s.confirm)
	router.GET(TrackPath+":token", s.track)
	router.HEAD(TrackPath+":token", s.track)
}

//go:embed templates/*.html
var files embed.FS

var pages = template.Must(template.New("").ParseFS(files, "templates/*.html"))

// contact is the person a token names, read as the app's service.
type contact struct {
	Tenant      uint64
	ID, Name    string
	Email       string
	token       string
	readAs      features.ServiceArgs
	writeAs     features.ServiceArgs
	topics      []topic
	suppression string // the id of the address's unsubscribed suppression, if any
	suppressed  bool   // suppressed for any reason, the domain too
}

type topic struct {
	ID, Name, Description, Shown string
	State                        string // granted, withdrawn, pending or ""
}

func str(r data.Record, field string) string {
	var s string
	_ = json.Unmarshal(r[field], &s)
	return s
}

func find(args features.ServiceArgs, d Deps, entity string, where map[string]any, limit int) []data.Record {
	q := data.Query{Entity: entity, Limit: limit}
	if len(where) > 0 {
		q.Where = map[string]json.RawMessage{}
		for k, v := range where {
			raw, _ := json.Marshal(v)
			q.Where[k] = raw
		}
	}
	res, err := data.Find(args, d.Records, q)
	if err != nil {
		log.Info(args.Context(), "cannot read %s: %v", entity, err)
		return nil
	}
	return res.Records
}

// open checks the token and reads its contact with their topics; it
// answers the request itself when it is refused.
func (s *Server) open(c *gin.Context) (Deps, *contact, bool) {
	d := s.Deps()
	ctx := c.Request.Context()
	token := c.Param("token")
	tenant, ok := TenantOf(token)
	if !ok {
		gone(c)
		return d, nil, false
	}
	k, err := Key(ctx, d.JetStream, tenant)
	if err != nil {
		log.Error(ctx, log.Wrap(err), "cannot read the preferences key")
		render(c, http.StatusServiceUnavailable, view{State: "gone", Error: "This page cannot be shown right now. Try again in a minute."})
		return d, nil, false
	}
	_, id, err := Parse(k, token, now(d))
	if err != nil {
		gone(c)
		return d, nil, false
	}
	read := features.ServiceArgs{Ctx: ctx, Principal: features.AppPrincipal(tenant, App)}
	people := find(read, d, "crmContact", map[string]any{"_id": id}, 1)
	if len(people) == 0 {
		gone(c)
		return d, nil, false
	}
	// A contact merged into another is that one now, so the link in an old
	// mail still speaks for the person (forge 40l)
	for range 10 {
		into := str(people[0], "mergedInto")
		if into == "" {
			break
		}
		kept := find(read, d, "crmContact", map[string]any{"_id": into}, 1)
		if len(kept) == 0 {
			break
		}
		people, id = kept, into
	}
	p := &contact{Tenant: tenant, ID: id, Name: str(people[0], "name"), Email: strings.ToLower(strings.TrimSpace(str(people[0], "email"))), token: token,
		readAs: read, writeAs: features.ServiceArgs{Ctx: authz.DespiteHolds(ctx), Principal: features.AppPrincipal(tenant, App)}}
	p.load(d)
	return d, p, true
}

// load reads the topics offered and the contact's latest consent for each.
func (p *contact) load(d Deps) {
	latest := map[string]data.Record{}
	for _, r := range find(p.readAs, d, "gtmConsent", map[string]any{"contact": p.ID}, 2000) {
		if b := str(r, "basis"); b != "" && b != "consent" {
			continue
		}
		t := str(r, "topic")
		if l, ok := latest[t]; !ok || str(r, "at")+str(r, "_id") > str(l, "at")+str(l, "_id") {
			latest[t] = r
		}
	}
	p.topics = nil
	for _, r := range find(p.readAs, d, "gtmTopic", nil, 200) {
		id := str(r, "_id")
		st := ""
		if l, ok := latest[id]; ok {
			st = str(l, "state")
		}
		if str(r, "status") == "retired" && st != "granted" && st != "pending" {
			continue
		}
		p.topics = append(p.topics, topic{ID: id, Name: str(r, "name"), Description: str(r, "description"), Shown: str(r, "shown"), State: st})
	}
	sort.Slice(p.topics, func(i, j int) bool { return strings.ToLower(p.topics[i].Name) < strings.ToLower(p.topics[j].Name) })
	p.suppression, p.suppressed = "", false
	if p.Email == "" {
		return
	}
	values := []string{p.Email}
	if _, domain, ok := strings.Cut(p.Email, "@"); ok {
		values = append(values, domain)
	}
	for _, v := range values {
		for _, r := range find(p.readAs, d, "gtmSuppression", map[string]any{"value": v}, 5) {
			p.suppressed = true
			if v == p.Email && str(r, "reason") == "unsubscribed" {
				p.suppression = str(r, "_id")
			}
		}
	}
}

// record sends one consent as the app; how is preferences or confirmation.
func (p *contact) record(d Deps, t topic, state, how string) error {
	id := fmt.Sprint(features.NewTSID())
	raw, _ := json.Marshal(map[string]any{"contact": p.ID, "topic": t.ID, "state": state, "how": how, "source": "preference centre", "shown": t.Shown})
	res := d.Records.Bus.Execute(bus.Request{ServiceArgs: p.writeAs, ID: "prefs-" + id, Type: "gtm.consent.record", Target: id, Args: raw})
	if res.Common.Code >= 300 {
		return fmt.Errorf("%s", res.Common.Message)
	}
	return nil
}

// unsuppress lifts the address's own unsubscribe when the person
// subscribes again; a bounce, complaint or a marketer's suppression stays.
func (p *contact) unsuppress(d Deps) {
	if p.suppression == "" {
		return
	}
	raw, _ := json.Marshal(map[string]any{"entity": "gtmSuppression"})
	if res := d.Records.Bus.Execute(bus.Request{ServiceArgs: p.writeAs, ID: "prefs-unsuppress-" + p.suppression, Type: "record.delete", Target: p.suppression, Args: raw}); res.Common.Code >= 300 {
		log.Info(p.writeAs.Context(), "cannot lift an unsubscribe: %s", res.Common.Message)
	}
}

// unsubscribeAll withdraws every topic and suppresses the address.
func (p *contact) unsubscribeAll(d Deps) error {
	for _, t := range p.topics {
		if t.State == "granted" || t.State == "pending" {
			if err := p.record(d, t, "withdrawn", "preferences"); err != nil {
				return err
			}
		}
	}
	if p.Email == "" || p.suppression != "" {
		return nil
	}
	id := fmt.Sprint(features.NewTSID())
	raw, _ := json.Marshal(map[string]any{"value": p.Email, "reason": "unsubscribed", "note": "from the preference centre"})
	res := d.Records.Bus.Execute(bus.Request{ServiceArgs: p.writeAs, ID: "prefs-" + id, Type: "gtm.suppress", Target: id, Args: raw})
	if res.Common.Code >= 300 && !strings.Contains(res.Common.Message, "already suppressed") {
		return fmt.Errorf("%s", res.Common.Message)
	}
	return nil
}

func (s *Server) get(c *gin.Context) {
	_, p, ok := s.open(c)
	if !ok {
		return
	}
	page(c, p, http.StatusOK, "", c.Query("done"))
}

// save applies the topics ticked on the page, or unsubscribes from all.
func (s *Server) save(c *gin.Context) {
	d, p, ok := s.open(c)
	if !ok {
		return
	}
	if c.PostForm("action") == "all" {
		if err := p.unsubscribeAll(d); err != nil {
			log.Info(c.Request.Context(), "an unsubscribe failed: %v", err)
			page(c, p, http.StatusConflict, "That did not go through. Try again.", "")
			return
		}
		c.Redirect(http.StatusSeeOther, Path+p.token+"?done=all")
		return
	}
	want := map[string]bool{}
	for _, id := range c.PostFormArray("topic") {
		want[id] = true
	}
	granted := false
	for _, t := range p.topics {
		var err error
		switch on := want[t.ID]; {
		case on && t.State != "granted":
			err = p.record(d, t, "granted", "preferences")
			granted = true
		case !on && (t.State == "granted" || t.State == "pending"):
			err = p.record(d, t, "withdrawn", "preferences")
		}
		if err != nil {
			log.Info(c.Request.Context(), "a preference change failed: %v", err)
			page(c, p, http.StatusConflict, "That did not go through. Try again.", "")
			return
		}
	}
	if granted {
		p.unsuppress(d)
	}
	c.Redirect(http.StatusSeeOther, Path+p.token+"?done=saved")
}

// oneClick is RFC 8058's one-click unsubscribe, which mail clients post
// with List-Unsubscribe=One-Click.
func (s *Server) oneClick(c *gin.Context) {
	d, p, ok := s.open(c)
	if !ok {
		return
	}
	if err := p.unsubscribeAll(d); err != nil {
		log.Info(c.Request.Context(), "a one-click unsubscribe failed: %v", err)
		c.String(http.StatusServiceUnavailable, "Try again.")
		return
	}
	c.String(http.StatusOK, "Unsubscribed.")
}

func topicOf(p *contact, id string) (topic, bool) {
	for _, t := range p.topics {
		if t.ID == id {
			return t, true
		}
	}
	return topic{}, false
}

// confirmPage asks to confirm a double opt-in; a GET changes nothing, since
// mail scanners open links.
func (s *Server) confirmPage(c *gin.Context) {
	_, p, ok := s.open(c)
	if !ok {
		return
	}
	t, ok := topicOf(p, c.Param("topic"))
	if !ok {
		gone(c)
		return
	}
	v := base(p)
	v.State = "confirm"
	v.Topic = t
	if t.State == "granted" {
		v.State = "list"
		v.Message = "You are already subscribed to " + t.Name + "."
	}
	render(c, http.StatusOK, v)
}

func (s *Server) confirm(c *gin.Context) {
	d, p, ok := s.open(c)
	if !ok {
		return
	}
	t, ok := topicOf(p, c.Param("topic"))
	if !ok {
		gone(c)
		return
	}
	if t.State != "granted" {
		if err := p.record(d, t, "granted", "confirmation"); err != nil {
			log.Info(c.Request.Context(), "a confirmation failed: %v", err)
			page(c, p, http.StatusConflict, "That did not go through. Try again.", "")
			return
		}
		p.unsuppress(d)
	}
	c.Redirect(http.StatusSeeOther, Path+p.token+"?done=confirmed")
}

// view is what the page template draws.
type view struct {
	State, Token, Name, Email, Error, Message string
	Topics                                    []topic
	Topic                                     topic
	Suppressed                                bool
}

func base(p *contact) view {
	return view{Token: p.token, Name: p.Name, Email: masked(p.Email), Topics: p.topics, Suppressed: p.suppressed}
}

func page(c *gin.Context, p *contact, status int, errText, done string) {
	v := base(p)
	v.State, v.Error = "list", errText
	switch done {
	case "saved":
		v.Message = "Your choices were saved."
	case "all":
		v.Message = "You are unsubscribed from everything. You can subscribe again here at any time."
	case "confirmed":
		v.Message = "Thank you, your subscription is confirmed."
	}
	render(c, status, v)
}

// masked shows enough of an address to recognize it: a••••@example.com.
func masked(addr string) string {
	name, domain, ok := strings.Cut(addr, "@")
	if !ok || name == "" {
		return ""
	}
	return name[:1] + "••••@" + domain
}

func render(c *gin.Context, status int, v view) {
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("X-Frame-Options", "DENY")
	c.Header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'")
	c.Status(status)
	if err := pages.ExecuteTemplate(c.Writer, "prefs.html", v); err != nil {
		log.Error(c.Request.Context(), log.Wrap(err), "cannot render the preference centre")
	}
}

func gone(c *gin.Context) {
	render(c, http.StatusNotFound, view{State: "gone"})
}

// Link is a contact's preferences address under base, or the confirm page
// of one topic when topic is given.
func Link(ctx context.Context, js JetStreamFor, base string, tenant uint64, contactID, topicID string, at time.Time) (string, error) {
	k, err := Key(ctx, js, tenant)
	if err != nil {
		return "", err
	}
	tok, err := Make(k, tenant, contactID, at.Add(TTL))
	if err != nil {
		return "", err
	}
	u := strings.TrimRight(base, "/") + Path + tok
	if topicID != "" {
		u += "/confirm/" + topicID
	}
	return u, nil
}
