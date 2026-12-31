// Package twilio is Twilio as a voice.calls@1 type (forge 63c-4):
// voice.twilio, on the tenant's own Twilio account. A person pastes the
// account's SID and auth token, and nothing else: the type makes the API key
// its browser tokens need when it registers the connection's hook, and keeps
// it as the hook's secret.
//
// How a call goes: the two sides are two calls of the account that meet in a
// conference named after the call's key. The other number is called first and
// the person's browser at once after it; Twilio starts one call a second, and
// a phone takes longer than that to ring. Whoever answers hears the
// announcement in their own call, before they join, so a recording, which is
// the conference's, never starts before it. The instructions go with each
// call (TwiML in the request), so nothing here has to answer Twilio.
//
//   - A call's id is the other side's call SID, whether it is recorded, and
//     its key: what hold and keys need to find the conference again.
//   - call.hold is the conference's; call.digits plays the keys in the other
//     side's call, which then joins again.
//   - When either side is gone the other is hung up: by the conference, and,
//     while it had not begun, by Receive.
//   - Twilio has no idempotency key: call.start's is the connector ledger's,
//     and a retry whose first try was never answered looks for the call.
//
// Tests run against twilio/twiliosim, never api.twilio.com.
package twilio

import (
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/hooks/verify"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/voice"
)

const (
	// TypeID is the connector type.
	TypeID = "voice.twilio"
	// Scheme names how callbacks are verified: X-Twilio-Signature.
	Scheme = verify.Twilio
	// BaseURL is Twilio's API.
	BaseURL = "https://api.twilio.com"

	ringSeconds = "45"    // how long the other number rings
	maxSeconds  = "14400" // Twilio's own limit, 4 hours
)

// SettingsSchema is voice.twilio's settings.
const SettingsSchema = `{"type":"object","properties":{
  "accountSid":{"type":"string","title":"Account SID","description":"On the first page of the Twilio Console, under Account Info. It begins with AC"},
  "authToken":{"type":"secret","title":"Auth token","description":"Beside the Account SID in the Twilio Console"}},
  "required":["accountSid","authToken"]}`

// Type is voice.twilio.
func Type() connectors.Type {
	return connectors.Type{
		ID: TypeID, Contracts: []string{voice.ContractRef}, Source: connectors.SourceBuiltin, Settings: json.RawMessage(SettingsSchema),
		Receives: Scheme,
		Meta:     connectors.Meta{Title: "Twilio", Description: "Phone calls through the business's own Twilio account, which bills it for the minutes: implements voice.calls@1 with the account's phone numbers, calls from the browser with hold and keys, and recordings that are always announced. Needs the Account SID and auth token from the Twilio Console, and a phone number bought there.", Tags: []string{"phone", "calls", "twilio"}},
	}
}

// Contribute registers the type.
func Contribute(reg *extensions.Registry) {
	connectors.ContributeBuiltins(reg, TypeID, nil, []connectors.Type{Type()})
}

// Settings are what a connection resolves to.
type Settings struct {
	AccountSID string `json:"accountSid"`
	AuthToken  string `json:"authToken"`
	HookSecret string `json:"hookSecret"` // a Kept, as JSON
}

// Kept is what the type keeps as its hook's secret: the hook's address,
// which every call names and every signature covers, and the API key made
// for browser tokens.
type Kept struct {
	URL    string `json:"url"`
	Key    string `json:"key"`
	Secret string `json:"secret"`
}

// Options are for tests: BaseURL Twilio's address, HTTP the client, Now the
// clock.
type Options struct {
	BaseURL string
	HTTP    *http.Client
	Now     func() time.Time
}

func (o Options) now() time.Time {
	if o.Now != nil {
		return o.Now().UTC()
	}
	return time.Now().UTC()
}

// Impl is the adapter implementation; files keeps fetched recordings.
func Impl(o Options, files func() recordsfiles.Files) adapter.Impl {
	return adapter.Impl{Type: TypeID, Open: func(_ adapter.Context, conn adapter.Connection) (adapter.Session, error) {
		x, err := Open(conn, o)
		if err != nil {
			return nil, err
		}
		x.files = files
		return x, nil
	}, Receive: receiver{o}, Register: registrar{o}}
}

var accountSID = regexp.MustCompile(`^AC[0-9a-fA-F]{32}$`)

// Open opens a connection's session.
func Open(conn adapter.Connection, o Options) (*Session, error) {
	var st Settings
	if len(conn.Settings) > 0 {
		if err := json.Unmarshal(conn.Settings, &st); err != nil {
			return nil, connectors.Errorf(connectors.CodeInvalid, "the connection's settings are not valid")
		}
	}
	st.AccountSID, st.AuthToken = strings.TrimSpace(st.AccountSID), strings.TrimSpace(st.AuthToken)
	if !accountSID.MatchString(st.AccountSID) {
		return nil, connectors.Errorf(connectors.CodeAuth, "the Account SID begins with AC and has 34 characters: copy it from the Twilio Console").NotRetryable()
	}
	if st.AuthToken == "" {
		return nil, connectors.Errorf(connectors.CodeAuth, "the connection needs the Twilio auth token").NotRetryable()
	}
	x := &Session{o: o, st: st, hc: o.HTTP, started: map[string]voice.Call{}}
	if x.hc == nil {
		x.hc = &http.Client{Timeout: 30 * time.Second}
	}
	if st.HookSecret != "" {
		_ = json.Unmarshal([]byte(st.HookSecret), &x.kept)
	}
	return x, nil
}

// Session is one connection's Twilio account.
type Session struct {
	o     Options
	st    Settings
	kept  Kept
	hc    *http.Client
	files func() recordsfiles.Files

	mu      sync.Mutex
	started map[string]voice.Call // by key, for a retry in this process
	own     []tNumber
	ownAt   time.Time
}

func (x *Session) Close() error { return nil }

// longNumber is a phone number in Twilio's words, which are logged.
var longNumber = regexp.MustCompile(`\+?\d[\d ()-]{6,}\d`)

// request sends one request to a path under the account.
func (x *Session) request(ctx adapter.Context, method, path string, form url.Values) (*http.Response, error) {
	base := x.o.BaseURL
	if base == "" {
		base = BaseURL
	}
	addr := strings.TrimRight(base, "/") + "/2010-04-01/Accounts/" + x.st.AccountSID + path
	var body io.Reader
	if method == http.MethodPost {
		body = strings.NewReader(form.Encode())
	} else if len(form) > 0 {
		addr += "?" + form.Encode()
	}
	r, err := http.NewRequestWithContext(ctx, method, addr, body)
	if err != nil {
		return nil, connectors.Errorf(connectors.CodeInvalid, "the request to Twilio cannot be made")
	}
	r.SetBasicAuth(x.st.AccountSID, x.st.AuthToken)
	if body != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := x.hc.Do(r)
	if err != nil {
		return nil, connectors.Errorf(connectors.CodeUnavailable, "Twilio cannot be reached")
	}
	if resp.StatusCode < 300 {
		return resp, nil
	}
	defer resp.Body.Close()
	var e struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	_ = json.Unmarshal(raw, &e)
	return nil, errorOf(resp.StatusCode, e.Code, longNumber.ReplaceAllString(e.Message, "the number"))
}

// do is request with a JSON answer read into out.
func (x *Session) do(ctx adapter.Context, method, path string, form url.Values, out any) error {
	resp, err := x.request(ctx, method, path, form)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out); err != nil {
		return connectors.Errorf(connectors.CodeUnavailable, "Twilio's reply cannot be read")
	}
	return nil
}

// errorOf maps Twilio's error to a connector's.
func errorOf(status, code int, msg string) error {
	if msg == "" {
		msg = http.StatusText(status)
	}
	switch {
	case status == http.StatusTooManyRequests:
		return connectors.Errorf(connectors.CodeRateLimited, "Twilio asks to slow down")
	case status == http.StatusUnauthorized:
		return connectors.Errorf(connectors.CodeAuth, "Twilio refused the Account SID and auth token").NotRetryable()
	case status == http.StatusNotFound:
		return connectors.Errorf(connectors.CodeNotFound, "Twilio does not have it")
	case status >= 500:
		return connectors.Errorf(connectors.CodeUnavailable, "Twilio failed: %s", msg)
	case code == 21220: // not in a state to be changed so
		return connectors.Errorf(connectors.CodeConflict, "the call is not in progress")
	}
	return connectors.Errorf(connectors.CodeRefused, "Twilio refused: %s", msg)
}

func isCode(err error, code string) bool {
	ce, ok := err.(*connectors.Error)
	return ok && ce.Code == code
}

// Call runs one voice.calls operation.
func (x *Session) Call(ctx adapter.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	var a struct {
		voice.Start
		Call      string `json:"call"`
		On        bool   `json:"on"`
		Digits    string `json:"digits"`
		Recording string `json:"recording"`
		Name      string `json:"name"`
	}
	if len(args) > 0 {
		if err := json.Unmarshal(args, &a); err != nil {
			return nil, connectors.Errorf(connectors.CodeInvalid, "the arguments are not valid")
		}
	}
	ok := json.RawMessage(`{"ok":true}`)
	switch op {
	case "check":
		var acc struct {
			Status string `json:"status"`
		}
		if err := x.do(ctx, http.MethodGet, ".json", nil, &acc); err != nil {
			return nil, err
		}
		if acc.Status != "" && acc.Status != "active" {
			return nil, connectors.Errorf(connectors.CodeAuth, "the Twilio account is %s", acc.Status).NotRetryable()
		}
		return ok, nil
	case "numbers.list":
		own, err := x.numbers(ctx, true)
		if err != nil {
			return nil, err
		}
		list := []voice.OwnNumber{}
		for _, n := range own {
			list = append(list, voice.OwnNumber{Number: n.Number, Name: n.Name, Takes: x.takes(n)})
		}
		return json.Marshal(map[string]any{"numbers": list})
	case "number.receive":
		return x.receive(ctx, args)
	case "client.token":
		return x.token(a.Client)
	case "call.start":
		c, err := x.start(ctx, a.Start)
		return result(c, err)
	case "recording.get":
		return x.fetch(ctx, a.Recording, a.Name)
	case "recording.delete":
		if !recordingSID.MatchString(a.Recording) {
			return ok, nil
		}
		if err := x.do(ctx, http.MethodDelete, "/Recordings/"+a.Recording+".json", nil, nil); err != nil && !isCode(err, connectors.CodeNotFound) {
			return nil, err
		}
		return ok, nil
	}
	id, err := parseID(a.Call)
	if err != nil {
		return nil, err
	}
	switch op {
	case "call.answer":
		return result(x.answer(ctx, id, args))
	case "call.voicemail":
		return result(x.voicemail(ctx, id, args))
	case "call.get":
		c, err := x.get(ctx, id)
		if err == nil && c.State == voice.Answered {
			c.Held, err = x.held(ctx, id)
		}
		return result(c, err)
	case "call.hangup":
		c, err := x.hangup(ctx, id)
		return result(c, err)
	case "call.hold":
		return result(x.hold(ctx, id, a.On))
	case "call.digits":
		if err := voice.CheckDigits(a.Digits); err != nil {
			return nil, err
		}
		c, err := x.get(ctx, id)
		if err != nil {
			return nil, err
		}
		if c.State != voice.Answered {
			return nil, connectors.Errorf(connectors.CodeConflict, "keys are pressed on an answered call")
		}
		if err := x.do(ctx, http.MethodPost, "/Calls/"+id.sid+".json", url.Values{"Twiml": {otherSide(id.key, "", a.Digits)}}, nil); err != nil {
			return nil, err
		}
		return ok, nil
	}
	return nil, connectors.Errorf(connectors.CodeNotSupported, "%s is not an operation of voice.calls", op)
}

func result(c voice.Call, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	return json.Marshal(c)
}

// numbers are the account's numbers that make calls, kept for five minutes.
func (x *Session) numbers(ctx adapter.Context, fresh bool) ([]tNumber, error) {
	x.mu.Lock()
	own, at := x.own, x.ownAt
	x.mu.Unlock()
	if !fresh && x.o.now().Sub(at) < 5*time.Minute {
		return own, nil
	}
	var list struct {
		Numbers []tNumber `json:"incoming_phone_numbers"`
	}
	if err := x.do(ctx, http.MethodGet, "/IncomingPhoneNumbers.json", url.Values{"PageSize": {"1000"}}, &list); err != nil {
		return nil, err
	}
	own = []tNumber{}
	for _, n := range list.Numbers {
		if n.Capabilities.Voice {
			own = append(own, n)
		}
	}
	x.mu.Lock()
	x.own, x.ownAt = own, x.o.now()
	x.mu.Unlock()
	return own, nil
}

// callID is a call's id apart.
type callID struct {
	sid      string // the other side's call
	recorded bool
	in       bool   // it came in
	key      string // also the conference's name
}

var (
	callSID      = regexp.MustCompile(`^CA[0-9a-fA-F]{32}$`)
	recordingSID = regexp.MustCompile(`^RE[0-9a-fA-F]{32}$`)
)

func (id callID) String() string {
	r := "n"
	switch {
	case id.in:
		r = "i"
	case id.recorded:
		r = "r"
	}
	return id.sid + "." + r + "." + id.key
}

func parseID(s string) (callID, error) {
	p := strings.SplitN(s, ".", 3)
	if len(p) != 3 || !callSID.MatchString(p[0]) || p[2] == "" {
		return callID{}, connectors.Errorf(connectors.CodeNotFound, "Twilio does not have that call")
	}
	return callID{sid: p[0], recorded: p[1] == "r", in: p[1] == "i", key: p[2]}, nil
}

// tCall is a call as Twilio gives it.
type tCall struct {
	SID     string `json:"sid"`
	Status  string `json:"status"`
	From    string `json:"from"`
	To      string `json:"to"`
	Created string `json:"date_created"`
	Started string `json:"start_time"`
	Ended   string `json:"end_time"`
	Seconds string `json:"duration"`
}

func stamp(s string) string {
	t, err := time.Parse(time.RFC1123Z, s)
	if err != nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// stateOf is Twilio's call status as a state and an outcome.
func stateOf(status string) (state, outcome string) {
	switch status {
	case "in-progress":
		return voice.Answered, ""
	case "completed":
		return voice.Ended, voice.Completed
	case "busy":
		return voice.Ended, voice.Busy
	case "no-answer":
		return voice.Ended, voice.NoAnswer
	case "canceled":
		return voice.Ended, voice.Canceled
	case "failed":
		return voice.Ended, voice.Failed
	}
	return voice.Ringing, "" // queued, initiated, ringing
}

func (x *Session) callOf(t tCall, id callID) voice.Call {
	c := voice.Call{ID: id.String(), From: t.From, To: t.To, Recorded: id.recorded, StartedAt: stamp(t.Created)}
	if c.StartedAt == "" {
		c.StartedAt = x.o.now().Format(time.RFC3339)
	}
	c.State, c.Outcome = stateOf(t.Status)
	if c.State == voice.Answered || c.Outcome == voice.Completed {
		if c.AnsweredAt = stamp(t.Started); c.AnsweredAt == "" {
			c.AnsweredAt = c.StartedAt
		}
	}
	if c.State == voice.Ended {
		if c.EndedAt = stamp(t.Ended); c.EndedAt == "" {
			c.EndedAt = c.StartedAt
		}
		if c.Outcome == voice.Completed {
			c.Seconds, _ = strconv.Atoi(t.Seconds)
		}
		if c.Outcome == voice.Failed {
			c.Reason = "The number does not work, or the carrier refused the call"
		}
	}
	return c
}

func (x *Session) get(ctx adapter.Context, id callID) (voice.Call, error) {
	var t tCall
	if err := x.do(ctx, http.MethodGet, "/Calls/"+id.sid+".json", nil, &t); err != nil {
		return voice.Call{}, err
	}
	if id.in {
		return x.cameIn(ctx, t, id)
	}
	return x.callOf(t, id), nil
}

func esc(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// otherSide is what the called number's call does: it says the
// announcement or presses keys, then joins. It does not end the conference
// when it leaves, since pressing keys leaves it for a moment.
func otherSide(room, say, digits string) string {
	s := "<Response>"
	if say != "" {
		s += "<Say>" + esc(say) + "</Say>"
	}
	if digits != "" {
		s += `<Play digits="` + esc(digits) + `"/>`
	}
	return s + `<Dial><Conference beep="false" waitUrl="" startConferenceOnEnter="false" endConferenceOnExit="false">` + esc(room) + "</Conference></Dial></Response>"
}

// browserSide is what the person's call does: it joins and, by leaving,
// ends the conference. The conference begins with it, so it also says
// whether to record.
func browserSide(room, recordings string) string {
	s := `<Response><Dial><Conference beep="false" waitUrl="" startConferenceOnEnter="true" endConferenceOnExit="true"`
	if recordings != "" {
		s += ` record="record-from-start" recordingStatusCallbackEvent="completed" recordingStatusCallback="` + esc(recordings) + `"`
	}
	return s + ">" + esc(room) + "</Conference></Dial></Response>"
}

// hook is the connection's hook with what a callback of it is about.
func (x *Session) hook(q url.Values) string { return x.kept.URL + "?" + q.Encode() }

func (x *Session) ready() error {
	if x.kept.URL == "" || x.kept.Key == "" {
		return connectors.Errorf(connectors.CodeUnavailable, "The Twilio connection is still being set up: try again in a minute")
	}
	return nil
}

func (x *Session) start(ctx adapter.Context, s voice.Start) (voice.Call, error) {
	s, err := voice.CheckStart(s)
	if err != nil {
		return voice.Call{}, err
	}
	x.mu.Lock()
	before, again := x.started[s.Key]
	x.mu.Unlock()
	if again {
		return before, nil
	}
	if err := x.ready(); err != nil {
		return voice.Call{}, err
	}
	own, err := x.numbers(ctx, false)
	if err != nil {
		return voice.Call{}, err
	}
	held := false
	for _, n := range own {
		held = held || n.Number == s.From
	}
	if !held {
		return voice.Call{}, connectors.Errorf(connectors.CodeInvalid, "the Twilio account does not hold the number to call from")
	}
	began, err := ctx.Began()
	if err != nil {
		return voice.Call{}, connectors.Errorf(connectors.CodeUnavailable, "the call cannot be noted before it is made")
	}
	id := callID{recorded: s.Record, key: s.Key}
	var other tCall
	if x.o.now().Sub(began) > time.Second { // a retry: the first try may have called
		if other, err = x.lost(ctx, s, began); err != nil {
			return voice.Call{}, err
		}
	}
	if other.SID == "" {
		if err := x.do(ctx, http.MethodPost, "/Calls.json", url.Values{
			"To": {s.To}, "From": {s.From}, "Twiml": {otherSide(s.Key, s.Announcement, "")},
			"Timeout": {ringSeconds}, "TimeLimit": {maxSeconds},
			"StatusCallback": {x.hook(url.Values{"key": {s.Key}, "side": {"other"}, "rec": {rec(s.Record)}})}, "StatusCallbackEvent": {"ringing", "answered", "completed"},
		}, &other); err != nil {
			return voice.Call{}, err
		}
	}
	id.sid = other.SID
	recordings := ""
	if s.Record {
		recordings = x.hook(url.Values{"key": {s.Key}, "side": {"recording"}, "call": {id.String()}})
	}
	if err := x.do(ctx, http.MethodPost, "/Calls.json", url.Values{
		"To": {"client:" + s.Client}, "From": {s.From}, "Twiml": {browserSide(s.Key, recordings)},
		"Timeout": {"15"}, "TimeLimit": {maxSeconds},
		"StatusCallback": {x.hook(url.Values{"key": {s.Key}, "side": {"browser"}, "call": {id.String()}})}, "StatusCallbackEvent": {"completed"},
	}, nil); err != nil {
		_, _ = x.hangup(ctx, id) // nobody is rung with nobody there
		return voice.Call{}, err
	}
	if other.From == "" {
		other.From, other.To = s.From, s.To
	}
	c := x.callOf(other, id)
	x.mu.Lock()
	if len(x.started) > 1000 {
		x.started = map[string]voice.Call{}
	}
	x.started[s.Key] = c
	x.mu.Unlock()
	return c, nil
}

func rec(on bool) string {
	if on {
		return "r"
	}
	return "n"
}

// lost finds the call a first try made without hearing of it.
func (x *Session) lost(ctx adapter.Context, s voice.Start, began time.Time) (tCall, error) {
	var list struct {
		Calls []tCall `json:"calls"`
	}
	if err := x.do(ctx, http.MethodGet, "/Calls.json", url.Values{"To": {s.To}, "From": {s.From}, "StartTime>": {began.Format("2006-01-02")}, "PageSize": {"50"}}, &list); err != nil {
		return tCall{}, err
	}
	for _, c := range list.Calls {
		if at, err := time.Parse(time.RFC1123Z, c.Created); err == nil && !at.Before(began.Truncate(time.Second)) {
			return c, nil
		}
	}
	return tCall{}, nil
}

// room finds the call's conference, "" when it has none going on.
func (x *Session) room(ctx adapter.Context, key string) (string, error) {
	var list struct {
		Conferences []struct {
			SID    string `json:"sid"`
			Status string `json:"status"`
		} `json:"conferences"`
	}
	if err := x.do(ctx, http.MethodGet, "/Conferences.json", url.Values{"FriendlyName": {key}, "PageSize": {"20"}}, &list); err != nil {
		return "", err
	}
	for _, c := range list.Conferences {
		if c.Status != "completed" {
			return c.SID, nil
		}
	}
	return "", nil
}

type participant struct {
	Hold bool `json:"hold"`
}

func (x *Session) held(ctx adapter.Context, id callID) (bool, error) {
	sid, err := x.room(ctx, id.key)
	if err != nil || sid == "" {
		return false, err
	}
	var p participant
	err = x.do(ctx, http.MethodGet, "/Conferences/"+sid+"/Participants/"+id.sid+".json", nil, &p)
	if isCode(err, connectors.CodeNotFound) { // hearing the announcement, or pressing keys
		return false, nil
	}
	return p.Hold, err
}

func (x *Session) hold(ctx adapter.Context, id callID, on bool) (voice.Call, error) {
	c, err := x.get(ctx, id)
	if err != nil {
		return c, err
	}
	notYet := connectors.Errorf(connectors.CodeConflict, "only an answered call can be held")
	if c.State != voice.Answered {
		return c, notYet
	}
	sid, err := x.room(ctx, id.key)
	if err != nil {
		return c, err
	}
	if sid == "" {
		return c, notYet
	}
	var p participant
	if err := x.do(ctx, http.MethodPost, "/Conferences/"+sid+"/Participants/"+id.sid+".json", url.Values{"Hold": {strconv.FormatBool(on)}}, &p); err != nil {
		if isCode(err, connectors.CodeNotFound) {
			return c, notYet
		}
		return c, err
	}
	c.Held = p.Hold
	return c, nil
}

// hangup ends both sides. A call already ended stays as it ended.
func (x *Session) hangup(ctx adapter.Context, id callID) (voice.Call, error) {
	c, err := x.get(ctx, id)
	if err != nil {
		return c, err
	}
	for try := 0; c.State != voice.Ended && try < 2; try++ { // answered while being canceled
		status := "canceled"
		if c.State == voice.Answered || id.in { // one that came in was picked up at once
			status = "completed"
		}
		var t tCall
		if err := x.do(ctx, http.MethodPost, "/Calls/"+id.sid+".json", url.Values{"Status": {status}}, &t); err != nil && !isCode(err, connectors.CodeConflict) && !isCode(err, connectors.CodeRefused) {
			return c, err
		}
		if c, err = x.get(ctx, id); err != nil {
			return c, err
		}
	}
	x.endRoom(ctx, id.key)
	return c, nil
}

// endRoom hangs up whoever is left in the conference; the person's browser
// leaves by itself too, so a failure is let go.
func (x *Session) endRoom(ctx adapter.Context, key string) {
	if sid, err := x.room(ctx, key); err == nil && sid != "" {
		_ = x.do(ctx, http.MethodPost, "/Conferences/"+sid+".json", url.Values{"Status": {"completed"}}, nil)
	}
}

// fetch copies a recording into the file store, as MP3.
func (x *Session) fetch(ctx adapter.Context, recording, name string) (json.RawMessage, error) {
	if !recordingSID.MatchString(recording) {
		return nil, connectors.Errorf(connectors.CodeNotFound, "Twilio does not have that recording")
	}
	var about struct {
		Duration string `json:"duration"`
	}
	if err := x.do(ctx, http.MethodGet, "/Recordings/"+recording+".json", nil, &about); err != nil {
		return nil, err
	}
	resp, err := x.request(ctx, http.MethodGet, "/Recordings/"+recording+".mp3", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if strings.TrimSpace(name) == "" {
		name = recording
	}
	var files recordsfiles.Files
	if x.files != nil {
		files = x.files()
	}
	seconds, _ := strconv.Atoi(about.Duration)
	return voice.StoreRecording(ctx, files, name, "audio/mpeg", resp.Body, seconds)
}
