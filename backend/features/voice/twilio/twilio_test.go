package twilio_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/voice"
	"github.com/SgtFlame/foundation/backend/features/voice/contracttest"
	"github.com/SgtFlame/foundation/backend/features/voice/twilio"
	"github.com/SgtFlame/foundation/backend/features/voice/twilio/twiliosim"
)

const hook = "https://axiom.example.test/hooks/cx/h1"

func ctxFor(op string) adapter.Context {
	return adapter.Context{Context: context.Background(), Contract: voice.ContractRef, Operation: op, Args: features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{TenantID: 1, UserID: 7}}}
}

type rig struct {
	t    *testing.T
	sim  *twiliosim.Server
	im   adapter.Impl
	conn adapter.Connection
	reg  adapter.Registration

	mu     sync.Mutex
	events []adapter.Event
	posts  []twiliosim.Post
}

func setup(t *testing.T, files recordsfiles.Files) *rig {
	t.Helper()
	r := &rig{t: t, sim: twiliosim.New()}
	web := httptest.NewServer(r.sim)
	t.Cleanup(web.Close)
	r.im = twilio.Impl(twilio.Options{BaseURL: web.URL}, func() recordsfiles.Files { return files })
	r.conn = r.with("")
	reg, secret, err := r.im.Register.Register(ctxFor(""), r.conn, hook, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.reg, r.conn = reg, r.with(secret)
	r.sim.Hook = func(p twiliosim.Post) {
		evs, err := r.receive(p)
		if err != nil {
			t.Errorf("callback %s: %v", p.URL, err)
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		r.posts = append(r.posts, p)
		r.events = append(r.events, evs...)
	}
	r.sim.Ask = func(p twiliosim.Post) string {
		r.sim.Hook(p)
		u, _ := url.Parse(p.URL)
		a := r.im.Receive.(adapter.Replier).Reply(ctxFor(""), r.conn, callback(u, p))
		if a == nil || a.ContentType != "text/xml" || len(a.Body) > adapter.MaxAnswer {
			t.Errorf("%s answered %+v", p.URL, a)
			return ""
		}
		return a.Body
	}
	return r
}

func callback(u *url.URL, p twiliosim.Post) adapter.Callback {
	return adapter.Callback{Method: "POST", Path: u.Path, Query: u.RawQuery, Header: http.Header{twilio.SignatureHeader: {p.Signature}}, Body: []byte(p.Form.Encode())}
}

func (r *rig) with(secret string) adapter.Connection {
	raw, _ := json.Marshal(map[string]string{"accountSid": twiliosim.Account, "authToken": twiliosim.Token, "hookSecret": secret})
	return adapter.Connection{ID: "c1", Type: twilio.TypeID, Tenant: 1, Settings: raw}
}

func (r *rig) receive(p twiliosim.Post) ([]adapter.Event, error) {
	u, _ := url.Parse(p.URL)
	return r.im.Receive.Receive(ctxFor(""), r.conn, callback(u, p))
}

func (r *rig) caller() contracttest.Caller {
	r.t.Helper()
	sess, err := r.im.Open(ctxFor(""), r.conn)
	if err != nil {
		r.t.Fatal(err)
	}
	return func(op string, args any) (json.RawMessage, error) {
		raw, _ := json.Marshal(args)
		return sess.Call(ctxFor(op), op, raw)
	}
}

// names are the events of a call, in order, each id once, as the bus keeps
// them.
func (r *rig) names(call string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	seen := map[string]bool{}
	for _, e := range r.events {
		if seen[e.ID] {
			continue
		}
		seen[e.ID] = true
		var p struct{ Call, Outcome string }
		_ = json.Unmarshal(e.Payload, &p)
		if p.Call == call {
			out = append(out, strings.TrimSuffix(e.Name+" "+p.Outcome, " "))
		}
	}
	return out
}

func sid(call string) string { return strings.SplitN(call, ".", 2)[0] }

func start(t *testing.T, call contracttest.Caller, key string, more map[string]any) voice.Call {
	t.Helper()
	a := map[string]any{"key": key, "from": twiliosim.Number, "to": "+15125550123", "client": "u7-ab"}
	for k, v := range more {
		a[k] = v
	}
	raw, err := call("call.start", a)
	if err != nil {
		t.Fatal(err)
	}
	var c voice.Call
	_ = json.Unmarshal(raw, &c)
	return c
}

func TestMetadata(t *testing.T) {
	if p := connectors.CheckType(twilio.Type(), func(ref string) (connectors.Contract, bool) { return voice.Contract(), ref == voice.ContractRef }); len(p) > 0 {
		t.Fatal(p)
	}
}

func TestContractSuite(t *testing.T) {
	r := setup(t, recordsfiles.New(natsd.StartTest(t).JS()))
	far := func(act string) func(string) error {
		return func(id string) error { return r.sim.Far(sid(id), act) }
	}
	contracttest.Run(t, r.caller(), contracttest.Options{
		To: "+15125550123", Other: twiliosim.Fax, Answer: far("answer"), Busy: far("busy"), Hangup: far("hangup"),
		Heard: func(id string) (string, error) { return r.sim.Leg(sid(id)).Heard, nil },
		Recording: func(string) (string, error) {
			if l := r.sim.Recordings(); len(l) > 0 {
				return l[0], nil
			}
			return "", nil
		},
		Calls:    func(from string) (string, error) { return r.in(from) },
		WaitOver: func(id string) error { r.sim.WaitOver(sid(id)); return nil },
		Message:  func(id string) error { return r.sim.Message(sid(id), 3) },
	})
}

// in has somebody call, and gives the call's id as its event did.
func (r *rig) in(from string) (string, error) {
	s, err := r.sim.Calls(from)
	return s + ".i." + voice.KeyIn + s, err
}

// What a call that comes in tells, whichever way it goes.
func TestIncoming(t *testing.T) {
	r := setup(t, nil)
	call := r.caller()
	must := func(op string, args map[string]any) {
		t.Helper()
		if _, err := call(op, args); err != nil {
			t.Fatalf("%s: %v", op, err)
		}
	}
	calls := func(from string) string {
		t.Helper()
		id, err := r.in(from)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	want := func(id string, events ...string) {
		t.Helper()
		if got := r.names(id); !slices.Equal(got, events) {
			t.Errorf("events: %v, wanted %v", got, events)
		}
		for _, l := range r.sim.Legs() {
			if l.Status == "in-progress" || l.Status == "ringing" {
				t.Errorf("still going: %+v", l)
			}
		}
	}
	// A number somebody set up is taken over only when asked to
	r.sim.Answered("https://pbx.example.test/voice")
	receive := map[string]any{"number": twiliosim.Number, "on": true}
	if _, err := call("number.receive", receive); contracttest.Code(err) != connectors.CodeConflict {
		t.Fatalf("a number answered elsewhere: %v", err)
	}
	receive["replace"] = true
	must("number.receive", receive)

	id := calls("+15125550123")
	must("call.answer", map[string]any{"call": id, "client": "u7-ab"})
	must("call.hold", map[string]any{"call": id, "on": true})
	must("call.digits", map[string]any{"call": id, "digits": "1"})
	r.sim.BrowserGone()
	want(id, "incoming", "answered", "ended completed")

	id = calls("+15125550123")
	must("call.answer", map[string]any{"call": id, "client": "u7-ab", "record": true, "announcement": "Recorded."})
	_ = r.sim.Far(sid(id), "hangup")
	got := r.names(id)
	slices.Sort(got)
	if !slices.Equal(got, []string{"answered", "ended completed", "incoming", "recordingReady"}) {
		t.Errorf("a recorded one: %v", got)
	}

	id = calls("+15125550123")
	_ = r.sim.Far(sid(id), "hangup")
	want(id, "incoming", "ended noAnswer")

	id = calls("+15125550123")
	r.sim.WaitOver(sid(id))
	if err := r.sim.Message(sid(id), 12); err != nil {
		t.Fatal(err)
	}
	want(id, "incoming", "voicemail", "recordingReady", "ended noAnswer")

	// A browser that never picks up: whoever called is not left waiting
	r.sim.NoBrowser = true
	id = calls("+15125550123")
	must("call.answer", map[string]any{"call": id, "client": "u7-ab"})
	if h := r.sim.Leg(sid(id)).Heard; h != voice.DefaultGreeting {
		t.Errorf("no browser: heard %q", h)
	}
	_ = r.sim.Far(sid(id), "hangup")
	want(id, "incoming", "voicemail", "ended noAnswer")

	// Another hook address takes the number along; without one it is let go
	reg, secret, err := r.im.Register.Update(ctxFor(""), r.conn, r.reg, hook+"2", nil)
	if err != nil || !strings.HasPrefix(r.sim.Answers(), hook+"2?") {
		t.Fatalf("another address: %v, %s", err, r.sim.Answers())
	}
	if err := r.im.Register.Unregister(ctxFor(""), r.with(secret), reg); err != nil || r.sim.Answers() != "" {
		t.Fatalf("no connection any more: %v, %s", err, r.sim.Answers())
	}
}

// The events of a call come signed, name it by its id and key, and its
// recording is told; a changed or unsigned post is refused.
func TestEvents(t *testing.T) {
	r := setup(t, nil)
	call := r.caller()
	c := start(t, call, "crm-1", map[string]any{"record": true, "announcement": "This call is recorded & kept."})
	if err := r.sim.Far(sid(c.ID), "answer"); err != nil {
		t.Fatal(err)
	}
	if h := r.sim.Leg(sid(c.ID)).Heard; h != "This call is recorded & kept." {
		t.Fatalf("heard %q", h)
	}
	if _, err := call("call.digits", map[string]any{"call": c.ID, "digits": "ww204#"}); err != nil {
		t.Fatal(err)
	}
	if l := r.sim.Leg(sid(c.ID)); l.Digits != "ww204#" || l.Status != "in-progress" {
		t.Fatalf("after the keys: %+v", l)
	}
	if err := r.sim.Far(sid(c.ID), "hangup"); err != nil {
		t.Fatal(err)
	}
	got := r.names(c.ID)
	if len(got) == 4 { // the last two come in either order
		slices.Sort(got[2:])
	}
	if !slices.Equal(got, []string{"ringing", "answered", "ended completed", "recordingReady"}) {
		t.Fatalf("events: %v", got)
	}
	contract := voice.Contract()
	for _, e := range r.events {
		var p struct{ Key, ID string }
		_ = json.Unmarshal(e.Payload, &p)
		if p.Key != "crm-1" || p.ID != e.ID {
			t.Errorf("%s: %s", e.Name, e.Payload)
		}
		if !slices.ContainsFunc(contract.Events, func(d connectors.EventDef) bool { return d.ID == e.Name }) {
			t.Errorf("%s is no event of the contract", e.Name)
		}
	}
	for _, l := range r.sim.Legs() { // the browser's side too
		if l.Status != "completed" {
			t.Errorf("still going: %+v", l)
		}
	}
	p := r.posts[0]
	p.Form.Set("CallStatus", "completed")
	if _, err := r.receive(p); contracttest.Code(err) != connectors.CodeAuth {
		t.Errorf("a changed post: %v", err)
	}
	p = r.posts[0]
	p.URL += "&side=other"
	if _, err := r.receive(p); contracttest.Code(err) != connectors.CodeAuth {
		t.Errorf("another address: %v", err)
	}
}

// Nobody is left on a line alone: a browser that never picks up, and one
// closed while the number still rings.
func TestBrowserGone(t *testing.T) {
	r := setup(t, nil)
	call := r.caller()
	c := start(t, call, "crm-1", nil)
	r.sim.BrowserGone()
	if got := r.names(c.ID); !slices.Equal(got, []string{"ringing", "ended canceled"}) {
		t.Errorf("closed while ringing: %v", got)
	}
	r.sim.NoBrowser = true
	c = start(t, call, "crm-2", nil)
	if l := r.sim.Leg(sid(c.ID)); l.Status != "canceled" {
		t.Errorf("no browser: %+v", l)
	}
	r.sim.NoBrowser = false
	c = start(t, call, "crm-3", nil)
	_ = r.sim.Far(sid(c.ID), "answer")
	r.sim.BrowserGone()
	if l := r.sim.Leg(sid(c.ID)); l.Status != "completed" {
		t.Errorf("closed while talking: %+v", l)
	}
}

type books struct {
	connectors.Books
	began time.Time
}

func (b books) LedgerBegin(context.Context, uint64, string, string, string) (time.Time, error) {
	return b.began, nil
}

// A call whose answer was lost is found again, not made twice.
func TestLostReply(t *testing.T) {
	r := setup(t, nil)
	r.sim.LoseReply = true
	began := time.Now().Add(-2 * time.Second)
	args, _ := json.Marshal(map[string]any{"key": "crm-1", "from": twiliosim.Number, "to": "+15125550123", "client": "u7"})
	try := func() (json.RawMessage, error) {
		sess, _ := r.im.Open(ctxFor(""), r.conn) // another process
		ctx := ctxFor("call.start")
		ctx.Key = "crm-1"
		return sess.Call(ctx.WithBooks(books{began: began}), "call.start", args)
	}
	if _, err := try(); contracttest.Code(err) != connectors.CodeUnavailable {
		t.Fatalf("the first try: %v", err)
	}
	if _, err := try(); err != nil {
		t.Fatal(err)
	}
	if n := len(r.sim.Legs()); n != 2 {
		t.Errorf("%d calls, wanted the number and the browser", n)
	}
}

// What Twilio says never carries a phone number into a log.
func TestRefusals(t *testing.T) {
	r := setup(t, nil)
	_, err := r.caller()("call.start", map[string]any{"key": "k", "from": twiliosim.Number, "to": "+442071230999", "client": "u7"})
	if contracttest.Code(err) != connectors.CodeRefused || strings.Contains(err.Error(), "4420") || !strings.Contains(err.Error(), "international permissions") {
		t.Errorf("a country not allowed: %v", err)
	}
	conn := r.conn
	conn.Settings = json.RawMessage(`{"accountSid":"` + twiliosim.Account + `","authToken":"wrong"}`)
	sess, err := r.im.Open(ctxFor(""), conn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sess.Call(ctxFor("check"), "check", nil); contracttest.Code(err) != connectors.CodeAuth {
		t.Errorf("a wrong token: %v", err)
	}
	if _, err := sess.Call(ctxFor("client.token"), "client.token", json.RawMessage(`{"client":"u7"}`)); contracttest.Code(err) != connectors.CodeUnavailable {
		t.Errorf("before the hook is there: %v", err)
	}
	conn.Settings = json.RawMessage(`{"accountSid":"SK123","authToken":"x"}`)
	if _, err := r.im.Open(ctxFor(""), conn); contracttest.Code(err) != connectors.CodeAuth {
		t.Errorf("no Account SID: %v", err)
	}
}

// The browser's token is signed with the key made for the hook, lets it take
// calls and never make one.
func TestToken(t *testing.T) {
	r := setup(t, nil)
	raw, err := r.caller()("client.token", map[string]any{"client": "u7-ab"})
	if err != nil {
		t.Fatal(err)
	}
	var tok struct{ Token string }
	_ = json.Unmarshal(raw, &tok)
	p := strings.Split(tok.Token, ".")
	if len(p) != 3 {
		t.Fatal(tok.Token)
	}
	m := hmac.New(sha256.New, []byte("secret-of-"+r.reg.ID))
	m.Write([]byte(p[0] + "." + p[1]))
	if base64.RawURLEncoding.EncodeToString(m.Sum(nil)) != p[2] {
		t.Error("not signed with the key's secret")
	}
	body, _ := base64.RawURLEncoding.DecodeString(p[1])
	var claims struct {
		Iss, Sub string
		Grants   struct {
			Identity string
			Voice    map[string]any
		}
	}
	_ = json.Unmarshal(body, &claims)
	if claims.Iss != r.reg.ID || claims.Sub != twiliosim.Account || claims.Grants.Identity != "u7-ab" || claims.Grants.Voice["incoming"] == nil || claims.Grants.Voice["outgoing"] != nil {
		t.Errorf("%s", body)
	}
}

// One key for a hook, however often it is registered, and none once the
// connection goes.
func TestRegister(t *testing.T) {
	r := setup(t, nil)
	reg, secret, err := r.im.Register.Update(ctxFor(""), r.conn, r.reg, hook, nil)
	if err != nil || reg.ID != r.reg.ID {
		t.Fatalf("an update made another key: %v %v", reg, err)
	}
	if reg, secret, err = r.im.Register.Register(ctxFor(""), r.with(""), hook, nil); err != nil || len(r.sim.Keys()) != 1 || reg.ID == r.reg.ID {
		t.Fatalf("a lost registration: %v %v %v", reg, r.sim.Keys(), err)
	}
	if reg, _, err = r.im.Register.Update(ctxFor(""), r.with(secret), reg, hook+"2", nil); err != nil || len(r.sim.Keys()) != 1 {
		t.Fatalf("another address: %v %v", r.sim.Keys(), err)
	}
	if err := r.im.Register.Unregister(ctxFor(""), r.conn, reg); err != nil || len(r.sim.Keys()) != 0 {
		t.Fatalf("still there: %v %v", r.sim.Keys(), err)
	}
}

// Twilio's own example of a signature.
func TestSign(t *testing.T) {
	f := url.Values{"CallSid": {"CA1234567890ABCDE"}, "Caller": {"+14158675309"}, "Digits": {"1234"}, "From": {"+14158675309"}, "To": {"+18005551212"}}
	if got := twilio.Sign("12345", "https://mycompany.com/myapp.php?foo=1&bar=2", f); got != "RSOYDt4T1cUTdK1PDd93/VVr8B8=" && got != "GvWf1cFY/Q7PnoempGyD5oXAezc=" {
		t.Error(got)
	}
}
