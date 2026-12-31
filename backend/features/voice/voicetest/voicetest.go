// Package voicetest is the Telephony test server (forge 63c-1): a builtin
// connector type, voicetest.phone, implementing voice.calls@1 with a
// pretend carrier in memory, whose far end is scripted through its own
// contract voicetest.control@1 (answer, busy, no answer, hang up, a number
// that fails, calls failing), so calling is built, tested and tried by
// hand without a carrier or a cost. With answerAfter set, the far end acts
// by itself: a number ending in 91 is busy, in 92 rings out, in 93 does
// not work, and any other answers.
//
// Connections naming the same account share its calls. Its state lives in
// the process that serves the type: give it one adapter instance.
package voicetest

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/voice"
)

// The test server's type and control contract.
const (
	TypeID     = "voicetest.phone"
	ControlID  = "voicetest.control"
	ControlRef = "voicetest.control@1"
	// DefaultNumber is the number an account holds when its settings name
	// none: one of those kept for fiction.
	DefaultNumber = "+15125550100"
	// RingOut is how long a number nobody answers rings.
	RingOut = 25 * time.Second

	sampleRate   = 8000
	maxRecording = 600 // seconds of tone kept, however long the call
)

const settings = `{"type":"object","properties":{
  "account":{"type":"string","title":"Account","description":"The pretend carrier account; connections naming the same one share its calls. The connection's own when left empty"},
  "numbers":{"type":"string","title":"Numbers","description":"The numbers the account holds, separated by commas; +15125550100 when left empty"},
  "answerAfter":{"type":"number","title":"Answer after (seconds)","description":"How long the far end rings before it answers by itself; left empty, it only does what the test server is told"}}}`

// Type is the test server's connector type.
func Type() connectors.Type {
	return connectors.Type{
		ID: TypeID, Contracts: []string{voice.ContractRef, ControlRef}, Source: connectors.SourceBuiltin, Settings: json.RawMessage(settings),
		Meta: connectors.Meta{Title: "Telephony test server", Description: "A pretend phone carrier in memory: implements voice.calls@1 (numbers, calls with hold and keys, announced recordings as a quiet tone, and the events of each call) and lets tests answer, hang up, be busy, let it ring, call in and leave a message through voicetest.control@1. For tests and trying calls by hand; it calls nobody.", Tags: []string{"phone", "calls", "test"}},
	}
}

// ControlContract is voicetest.control@1.
func ControlContract() connectors.Contract {
	ok := json.RawMessage(`{"type":"object","properties":{"ok":{"type":"boolean","description":"Always true"}},"required":["ok"]}`)
	one := json.RawMessage(`{"type":"object","properties":{"call":{"type":"string","description":"The call's id; the newest call not ended when left out"}}}`)
	move := func(id, title, description string) connectors.Operation {
		return connectors.Operation{
			ID: id, Title: title, Description: description, Effect: connectors.EffectWrite, Args: one, Result: ok,
			Examples: []connectors.Example{{Args: json.RawMessage(`{"call":"c-1"}`), Result: json.RawMessage(`{"ok":true}`)}},
			Errors:   []string{connectors.CodeNotFound, connectors.CodeConflict},
		}
	}
	return connectors.Contract{
		ID: ControlID, Version: 1,
		Meta: connectors.Meta{Title: "Telephony test server control", Description: "Makes the Telephony test server's far end act: it answers, is busy, lets it ring, does not work or hangs up; makes calls of an operation fail; and shows the account's calls with what the far end heard. For tests only.", Tags: []string{"phone", "calls", "test"}},
		Operations: []connectors.Operation{
			move("answer", "Answer a call", "The called number answers, and hears the announcement first when there is one."),
			move("busy", "Be busy", "The called number is busy, which ends the call."),
			move("noAnswer", "Let it ring", "Nobody answers, which ends the call."),
			move("unreachable", "Not work", "The called number does not work, which ends the call as failed."),
			move("hangup", "Hang up at the far end", "The other person of an answered call hangs up, or somebody who called gives up waiting."),
			move("message", "Leave a message", "Somebody who called and is at the voicemail leaves a message of three seconds and hangs up."),
			{
				ID: "incoming", Title: "Call in", Description: "Somebody calls a number of the account, which must take calls (number.receive). They wait until they are answered, and reach the voicemail when the number's time to wait is up.",
				Effect: connectors.EffectWrite,
				Args: json.RawMessage(`{"type":"object","properties":{
  "from":{"type":"string","description":"The number they call from; +15125550123 when left out"},
  "withheld":{"type":"boolean","description":"They withhold their number"},
  "to":{"type":"string","description":"The number they call; the first that takes calls when left out"}}}`),
				Result: ok, Examples: []connectors.Example{{Args: json.RawMessage(`{"from":"+15125550123"}`), Result: json.RawMessage(`{"ok":true}`)}},
				Errors: []string{connectors.CodeInvalid, connectors.CodeConflict},
			},
			{
				ID: "fail", Title: "Fail the next calls", Description: "Makes the next times calls of a voice.calls operation fail with the error kind given (rateLimited and unavailable are retried by jobs).",
				Effect: connectors.EffectWrite,
				Args: json.RawMessage(`{"type":"object","properties":{
  "operation":{"type":"string","description":"The voice.calls operation, e.g. call.start"},
  "times":{"type":"integer","minimum":1,"description":"How many calls fail; once when left out"},
  "kind":{"type":"string","enum":["auth","notFound","conflict","invalid","rateLimited","unavailable","notSupported","refused"],"description":"The error code; unavailable when left out"}},"required":["operation"]}`),
				Result: ok, Examples: []connectors.Example{{Args: json.RawMessage(`{"operation":"call.start","kind":"refused"}`), Result: json.RawMessage(`{"ok":true}`)}},
				Errors: []string{connectors.CodeInvalid},
			},
			{
				ID: "state", Title: "Show the state", Description: "The account's calls, newest first, each with who called, what the far end heard first, the keys pressed and its events in order; its recordings; and the faults still to happen.",
				Effect: connectors.EffectRead, Args: json.RawMessage(`{"type":"object","properties":{}}`),
				Result: json.RawMessage(`{"type":"object","properties":{
  "calls":{"type":"array","description":"The calls, newest first","items":{"type":"object","properties":{
    "key":{"type":"string","description":"Its key"},
    "client":{"type":"string","description":"The browser that called, or answered"},
    "heard":{"type":"string","description":"The announcement the far end heard on answering"},
    "digits":{"type":"string","description":"The keys pressed"},
    "events":{"type":"array","items":{"type":"string"},"description":"Its events in order"},
    "call":` + voice.CallSchema + `},"required":["key","client","events","call"]}},
  "recordings":{"type":"array","items":{"type":"string"},"description":"The recordings the carrier still has"},
  "faults":{"type":"array","description":"Faults still to happen","items":{"type":"object","properties":{"operation":{"type":"string","description":"The operation"},"times":{"type":"integer","description":"Calls left to fail"},"kind":{"type":"string","description":"The error code"}},"required":["operation"]}}},"required":["calls","recordings","faults"]}`),
				Examples: []connectors.Example{{Args: json.RawMessage(`{}`), Result: json.RawMessage(`{"calls":[],"recordings":[],"faults":[]}`)}},
			},
		},
	}
}

// Contribute registers the test server's type and control contract.
func Contribute(reg *extensions.Registry) {
	connectors.ContributeBuiltins(reg, TypeID, []connectors.Contract{ControlContract()}, []connectors.Type{Type()})
}

// Server holds every account in this process.
type Server struct {
	mu       sync.Mutex
	accounts map[string]*account
	// Now is the clock; time.Now when nil.
	Now func() time.Time
}

// New makes an empty test server.
func New() *Server { return &Server{accounts: map[string]*account{}} }

// Default is the test server the builtin adapter serves.
var Default = New()

type call struct {
	voice.Call
	start             voice.Start
	started, answered time.Time
	answerAfter       time.Duration // 0: only what it is told
	heard, digits     string
	recording         string
	events            []string
	ring              time.Duration // how long one that came in waits
}

type event struct {
	seq     int
	name    string
	payload json.RawMessage
}

type fault struct {
	Operation string `json:"operation"`
	Times     int    `json:"times"`
	Kind      string `json:"kind"`
}

type account struct {
	calls      []*call // oldest first
	keys       map[string]*call
	recordings map[string]int // seconds, by id
	order      []string       // recordings, oldest first
	faults     map[string]*fault
	events     []event
	wake       chan struct{}
	takes      map[string]receiving // by number
}

// receiving is a number that takes calls, and the connection it does so for.
type receiving struct {
	voice.Receive
	conn string
}

func (s *Server) account(tenant uint64, name string) *account {
	k := fmt.Sprintf("%d/%s", tenant, name)
	a := s.accounts[k]
	if a == nil {
		a = &account{keys: map[string]*call{}, recordings: map[string]int{}, faults: map[string]*fault{}, wake: make(chan struct{}), takes: map[string]receiving{}}
		s.accounts[k] = a
	}
	return a
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func stamp(t time.Time) string { return t.Format(time.RFC3339) }

func (a *account) find(id string) *call {
	for _, c := range a.calls {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// raise records an event of a call and wakes the watchers.
func (a *account) raise(c *call, name string, at time.Time, extra map[string]any) {
	seq := len(a.events) + 1
	p := map[string]any{"id": fmt.Sprintf("e-%d", seq), "call": c.ID, "key": c.start.Key, "at": stamp(at)}
	for k, v := range extra {
		p[k] = v
	}
	raw, _ := json.Marshal(p)
	a.events = append(a.events, event{seq: seq, name: name, payload: raw})
	c.events = append(c.events, name)
	close(a.wake)
	a.wake = make(chan struct{})
}

func (a *account) answer(c *call, at time.Time) {
	c.State, c.AnsweredAt, c.answered = voice.Answered, stamp(at), at
	c.heard = c.start.Announcement
	a.raise(c, "answered", at, nil)
}

func (a *account) end(c *call, outcome, reason string, at time.Time) {
	if c.State == voice.Answered {
		c.Seconds = int(at.Sub(c.answered) / time.Second)
	}
	c.State, c.Outcome, c.Reason, c.EndedAt, c.Held = voice.Ended, outcome, reason, stamp(at), false
	extra := map[string]any{"outcome": outcome, "seconds": c.Seconds}
	if reason != "" {
		extra["reason"] = reason
	}
	a.raise(c, "ended", at, extra)
	if c.Recorded && outcome == voice.Completed {
		a.record(c, c.Seconds, at, map[string]any{})
	}
}

func (a *account) record(c *call, seconds int, at time.Time, extra map[string]any) {
	c.recording = "r-" + strings.TrimPrefix(c.ID, "c-")
	a.recordings[c.recording] = seconds
	a.order = append(a.order, c.recording)
	extra["recording"], extra["seconds"] = c.recording, seconds
	a.raise(c, "recordingReady", at, extra)
}

// toVoicemail has somebody who called hear the greeting, the number's own
// when none is given.
func (a *account) toVoicemail(c *call, greeting string, at time.Time) {
	if greeting == "" {
		if greeting = a.takes[c.To].Greeting; greeting == "" {
			greeting = voice.DefaultGreeting
		}
	}
	c.State, c.heard = voice.Voicemail, greeting
	a.raise(c, "voicemail", at, nil)
}

// comesIn is somebody calling a number that takes calls.
func (a *account) comesIn(in opArgs, now time.Time) error {
	to := in.To
	if to == "" {
		for n := range a.takes {
			if to == "" || n < to {
				to = n
			}
		}
	} else if n, _, err := voice.Number(to); err != nil {
		return err
	} else {
		to = n
	}
	r, ok := a.takes[to]
	if !ok {
		return errf(connectors.CodeConflict, "no number of the account takes calls: number.receive has it do so")
	}
	from := ""
	if !in.Withheld {
		if in.From == "" {
			in.From = "+15125550123"
		}
		if from = voice.CallerNumber(in.From); from == "" {
			return errf(connectors.CodeInvalid, "from is no phone number")
		}
	}
	c := &call{start: voice.Start{Key: fmt.Sprintf("%s%d-%d", voice.KeyIn, now.UnixNano(), len(a.calls)+1)}, started: now, heard: r.Welcome, ring: time.Duration(r.Ring) * time.Second,
		Call: voice.Call{ID: fmt.Sprintf("c-%d", len(a.calls)+1), Incoming: true, State: voice.Ringing, From: from, To: to, StartedAt: stamp(now)}}
	a.calls = append(a.calls, c)
	a.raise(c, "incoming", now, map[string]any{"from": from, "to": to})
	return nil
}

// settle lets the far ends that act by themselves do what is due by now.
func (a *account) settle(now time.Time) {
	for _, c := range a.calls {
		if c.Incoming && c.State == voice.Ringing && !now.Before(c.started.Add(c.ring)) {
			a.toVoicemail(c, "", c.started.Add(c.ring))
		}
		if c.Incoming || c.State != voice.Ringing || c.answerAfter <= 0 {
			continue
		}
		due := c.started.Add(c.answerAfter)
		tail := c.To[len(c.To)-2:]
		if tail == "92" {
			due = c.started.Add(RingOut)
		}
		if now.Before(due) {
			continue
		}
		switch tail {
		case "91":
			a.end(c, voice.Busy, "", due)
		case "92":
			a.end(c, voice.NoAnswer, "", due)
		case "93":
			a.end(c, voice.Failed, "the number is not in service", due)
		default:
			a.answer(c, due)
		}
	}
}

// Impl is the adapter implementation of the test server's type, keeping
// fetched recordings in files.
func (s *Server) Impl(files func() recordsfiles.Files) adapter.Impl {
	return adapter.Impl{Type: TypeID, Open: func(ctx adapter.Context, conn adapter.Connection) (adapter.Session, error) {
		var st struct {
			Account, Numbers string
			AnswerAfter      float64
		}
		_ = json.Unmarshal(conn.Settings, &st)
		if st.Account == "" {
			st.Account = conn.ID
		}
		x := &session{s: s, tenant: ctx.Tenant(), account: st.Account, conn: conn.ID, files: files, answerAfter: time.Duration(st.AnswerAfter * float64(time.Second))}
		for _, n := range strings.Split(st.Numbers, ",") {
			if strings.TrimSpace(n) == "" {
				continue
			}
			e164, _, err := voice.Number(n)
			if err != nil {
				return nil, err
			}
			x.numbers = append(x.numbers, voice.OwnNumber{Number: e164, Name: "Test number"})
		}
		if len(x.numbers) == 0 {
			x.numbers = []voice.OwnNumber{{Number: DefaultNumber, Name: "Test number"}}
		}
		return x, nil
	}}
}

// Options are adapter options serving only the test server, for tests.
func (s *Server) Options(name string, files func() recordsfiles.Files) adapter.Options {
	return adapter.Options{Name: name, Types: []connectors.Type{Type()}, Contracts: []connectors.Contract{voice.Contract(), ControlContract()}, Impls: []adapter.Impl{s.Impl(files)}}
}

type session struct {
	s             *Server
	tenant        uint64
	account, conn string
	numbers       []voice.OwnNumber
	answerAfter   time.Duration
	files         func() recordsfiles.Files
}

func (x *session) Close() error { return nil }

func errf(code, format string, args ...any) error { return connectors.Errorf(code, format, args...) }

type opArgs struct {
	Call, Client, Digits, Key, Recording, Name string
	On, Withheld                               bool
	From, To, Greeting                         string
	Operation, Kind                            string
	Times                                      int
}

func (x *session) Call(ctx adapter.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	if ctx.Contract != ControlRef && op == "recording.get" {
		return x.fetch(ctx, args) // stores a file, outside the lock
	}
	x.s.mu.Lock()
	defer x.s.mu.Unlock()
	a, now := x.s.account(x.tenant, x.account), x.s.now()
	a.settle(now)
	var in opArgs
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, errf(connectors.CodeInvalid, "the arguments cannot be read: %v", err)
	}
	if ctx.Contract == ControlRef {
		return a.control(op, in, now)
	}
	if err := a.faulted(op); err != nil {
		return nil, err
	}
	ok := json.RawMessage(`{"ok":true}`)
	switch op {
	case "check":
		return ok, nil
	case "numbers.list":
		list := []voice.OwnNumber{}
		for _, n := range x.numbers {
			if r, ok := a.takes[n.Number]; ok && r.conn == x.conn {
				n.Takes = voice.TakesHere
			} else if ok {
				n.Takes = voice.TakesElsewhere
			}
			list = append(list, n)
		}
		return json.Marshal(map[string]any{"numbers": list})
	case "number.receive":
		return x.receive(a, args)
	case "client.token":
		if !voice.ValidClient(in.Client) {
			return nil, errf(connectors.CodeInvalid, "client is letters, digits, _ and -")
		}
		return json.Marshal(map[string]any{"provider": TypeID, "client": in.Client, "token": "test-" + in.Client, "expiresAt": stamp(now.Add(time.Hour))})
	case "call.start":
		return x.start(a, args, now)
	case "recording.delete":
		delete(a.recordings, in.Recording)
		return ok, nil
	}
	c := a.find(in.Call)
	if c == nil {
		return nil, errf(connectors.CodeNotFound, "there is no call %q", in.Call)
	}
	switch op {
	case "call.get":
		return json.Marshal(c.Call)
	case "call.answer":
		return x.answer(a, c, args, now)
	case "call.voicemail":
		switch {
		case !c.Incoming || c.State == voice.Answered || c.State == voice.Ended:
			return nil, errf(connectors.CodeConflict, "nobody is waiting on that call any more")
		case len([]rune(in.Greeting)) > voice.MaxAnnouncement:
			return nil, errf(connectors.CodeInvalid, "the voicemail greeting is over %d characters", voice.MaxAnnouncement)
		case c.State == voice.Ringing:
			a.toVoicemail(c, strings.TrimSpace(in.Greeting), now)
		}
		return json.Marshal(c.Call)
	case "call.hangup":
		switch c.State {
		case voice.Voicemail:
			a.end(c, voice.NoAnswer, "", now)
		case voice.Ringing:
			outcome := voice.Canceled
			if c.Incoming {
				outcome = voice.NoAnswer
			}
			a.end(c, outcome, "", now)
		case voice.Answered:
			a.end(c, voice.Completed, "", now)
		}
		return json.Marshal(c.Call)
	case "call.hold", "call.digits":
		if c.State != voice.Answered {
			return nil, errf(connectors.CodeConflict, "the call is %s, not answered", c.State)
		}
		if op == "call.hold" {
			c.Held = in.On
			return json.Marshal(c.Call)
		}
		if err := voice.CheckDigits(in.Digits); err != nil {
			return nil, err
		}
		c.digits += in.Digits
		return ok, nil
	}
	return nil, errf(connectors.CodeNotSupported, "the test server has no operation %s", op)
}

func (x *session) receive(a *account, args json.RawMessage) (json.RawMessage, error) {
	var r voice.Receive
	if err := json.Unmarshal(args, &r); err != nil {
		return nil, errf(connectors.CodeInvalid, "the arguments cannot be read: %v", err)
	}
	r, err := voice.CheckReceive(r)
	if err != nil {
		return nil, err
	}
	for _, n := range x.numbers {
		if n.Number != r.Number {
			continue
		}
		now, taken := a.takes[r.Number]
		here := taken && now.conn == x.conn
		switch {
		case r.On && taken && !here && !r.Replace:
			return nil, errf(connectors.CodeConflict, "another connection answers this number already")
		case r.On:
			a.takes[r.Number] = receiving{Receive: r, conn: x.conn}
			taken, here = true, true
		case here:
			delete(a.takes, r.Number)
			taken = false
		}
		out := voice.OwnNumber{Number: r.Number}
		if here && taken {
			out.Takes = voice.TakesHere
		} else if taken {
			out.Takes = voice.TakesElsewhere
		}
		return json.Marshal(out)
	}
	return nil, errf(connectors.CodeInvalid, "the account does not hold that number")
}

func (x *session) answer(a *account, c *call, args json.RawMessage, now time.Time) (json.RawMessage, error) {
	var in voice.Answer
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, errf(connectors.CodeInvalid, "the arguments cannot be read: %v", err)
	}
	in, err := voice.CheckAnswer(in)
	if err != nil {
		return nil, err
	}
	switch {
	case !c.Incoming:
		return nil, errf(connectors.CodeConflict, "only a call that came in is answered")
	case c.State == voice.Answered && c.start.Client == in.Client:
		return json.Marshal(c.Call) // asked again
	case c.State == voice.Answered:
		return nil, errf(connectors.CodeConflict, "somebody else answered it")
	case c.State != voice.Ringing:
		return nil, errf(connectors.CodeConflict, "nobody is waiting on that call any more")
	}
	c.start.Client, c.start.Announcement, c.Recorded = in.Client, in.Announcement, in.Record
	a.answer(c, now)
	return json.Marshal(c.Call)
}

func (a *account) faulted(op string) error {
	f := a.faults[op]
	if f == nil {
		return nil
	}
	if f.Times--; f.Times <= 0 {
		delete(a.faults, op)
	}
	return errf(f.Kind, "the test server failed %s as asked", op)
}

func (x *session) start(a *account, args json.RawMessage, now time.Time) (json.RawMessage, error) {
	var st voice.Start
	if err := json.Unmarshal(args, &st); err != nil {
		return nil, errf(connectors.CodeInvalid, "the arguments cannot be read: %v", err)
	}
	st, err := voice.CheckStart(st)
	if err != nil {
		return nil, err
	}
	if c := a.keys[st.Key]; c != nil {
		return json.Marshal(c.Call)
	}
	held := false
	for _, n := range x.numbers {
		held = held || n.Number == st.From
	}
	if !held {
		return nil, errf(connectors.CodeInvalid, "the account does not hold the number %s", st.From)
	}
	for _, c := range a.calls {
		if c.start.Client == st.Client && c.State != voice.Ended {
			return nil, errf(connectors.CodeConflict, "this person is already on a call")
		}
	}
	c := &call{start: st, started: now, answerAfter: x.answerAfter, Call: voice.Call{
		ID: fmt.Sprintf("c-%d", len(a.calls)+1), State: voice.Ringing, From: st.From, To: st.To, StartedAt: stamp(now), Recorded: st.Record}}
	a.calls = append(a.calls, c)
	a.keys[st.Key] = c
	a.raise(c, "ringing", now, nil)
	return json.Marshal(c.Call)
}

func (x *session) fetch(ctx adapter.Context, args json.RawMessage) (json.RawMessage, error) {
	var in opArgs
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, errf(connectors.CodeInvalid, "the arguments cannot be read: %v", err)
	}
	x.s.mu.Lock()
	a := x.s.account(x.tenant, x.account)
	err := a.faulted("recording.get")
	seconds, there := a.recordings[in.Recording]
	x.s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if !there {
		return nil, errf(connectors.CodeNotFound, "there is no recording %q", in.Recording)
	}
	name := in.Name
	if name == "" {
		name = in.Recording
	}
	return voice.StoreRecording(ctx, x.files(), name, "audio/wav", bytes.NewReader(Tone(min(seconds, maxRecording))), seconds)
}

// Watch raises the account's events after the cursor (a sequence).
func (x *session) Watch(ctx adapter.Context, cursor json.RawMessage, emit func(adapter.Event) error) error {
	from := 0
	if len(cursor) > 0 {
		_ = json.Unmarshal(cursor, &from)
	}
	for {
		x.s.mu.Lock()
		a := x.s.account(x.tenant, x.account)
		a.settle(x.s.now())
		pending := []event{}
		if from < len(a.events) {
			pending = append(pending, a.events[from:]...)
		}
		wake := a.wake
		x.s.mu.Unlock()
		for _, e := range pending {
			from = e.seq
			cur, _ := json.Marshal(e.seq)
			var p struct{ ID string }
			_ = json.Unmarshal(e.payload, &p)
			if err := emit(adapter.Event{Contract: voice.ContractRef, Name: e.name, ID: x.conn + "-" + p.ID, Payload: e.payload, Cursor: cur}); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-wake:
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (a *account) control(op string, in opArgs, now time.Time) (json.RawMessage, error) {
	ok := json.RawMessage(`{"ok":true}`)
	switch op {
	case "incoming":
		if err := a.comesIn(in, now); err != nil {
			return nil, err
		}
		return ok, nil
	case "answer", "busy", "noAnswer", "unreachable", "hangup", "message":
		c := a.find(in.Call)
		if in.Call == "" {
			for _, v := range a.calls {
				if v.State != voice.Ended {
					c = v
				}
			}
		}
		if c == nil {
			return nil, errf(connectors.CodeNotFound, "there is no call %q going on", in.Call)
		}
		want := voice.Ringing
		switch {
		case op == "hangup" && c.Incoming && c.State != voice.Ended: // gives up waiting too
			want = c.State
		case op == "hangup":
			want = voice.Answered
		case op == "message":
			want = voice.Voicemail
		case c.Incoming:
			return nil, errf(connectors.CodeConflict, "the call came in: a person here answers it")
		}
		if c.State != want {
			return nil, errf(connectors.CodeConflict, "the call is %s, not %s", c.State, want)
		}
		switch op {
		case "answer":
			a.answer(c, now)
		case "busy":
			a.end(c, voice.Busy, "", now)
		case "noAnswer":
			a.end(c, voice.NoAnswer, "", now)
		case "unreachable":
			a.end(c, voice.Failed, "the number is not in service", now)
		case "hangup":
			outcome := voice.Completed
			if c.State != voice.Answered {
				outcome = voice.NoAnswer
			}
			a.end(c, outcome, "", now)
		case "message":
			a.end(c, voice.NoAnswer, "", now)
			a.record(c, 3, now, map[string]any{"voicemail": true})
		}
		return ok, nil
	case "fail":
		if _, known := voice.Contract().Operation(in.Operation); !known {
			return nil, errf(connectors.CodeInvalid, "fail names a voice.calls operation, not %q", in.Operation)
		}
		if in.Kind == "" {
			in.Kind = connectors.CodeUnavailable
		}
		a.faults[in.Operation] = &fault{Operation: in.Operation, Kind: in.Kind, Times: max(in.Times, 1)}
		return ok, nil
	case "state":
		type row struct {
			Key    string     `json:"key"`
			Client string     `json:"client"`
			Heard  string     `json:"heard,omitempty"`
			Digits string     `json:"digits,omitempty"`
			Events []string   `json:"events"`
			Call   voice.Call `json:"call"`
		}
		calls, recordings, faults := []row{}, []string{}, []fault{}
		for i := len(a.calls) - 1; i >= 0; i-- {
			c := a.calls[i]
			calls = append(calls, row{Key: c.start.Key, Client: c.start.Client, Heard: c.heard, Digits: c.digits, Events: append([]string{}, c.events...), Call: c.Call})
		}
		for _, r := range a.order {
			if _, there := a.recordings[r]; there {
				recordings = append(recordings, r)
			}
		}
		for _, o := range voice.Contract().Operations {
			if f := a.faults[o.ID]; f != nil {
				faults = append(faults, *f)
			}
		}
		return json.Marshal(map[string]any{"calls": calls, "recordings": recordings, "faults": faults})
	}
	return nil, errf(connectors.CodeNotSupported, "the test server's control has no operation %s", op)
}

// Tone is a WAV file of a quiet 440 Hz tone (8 kHz, 16-bit mono, as a
// phone line sounds).
func Tone(seconds int) []byte {
	n := sampleRate * seconds
	var b bytes.Buffer
	w := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	b.WriteString("RIFF")
	w(uint32(36 + n*2))
	b.WriteString("WAVEfmt ")
	w(uint32(16))
	w(uint16(1))
	w(uint16(1))
	w(uint32(sampleRate))
	w(uint32(sampleRate * 2))
	w(uint16(2))
	w(uint16(16))
	b.WriteString("data")
	w(uint32(n * 2))
	samples := make([]int16, n)
	for i := range samples {
		samples[i] = int16(1500 * math.Sin(2*math.Pi*440*float64(i)/sampleRate))
	}
	w(samples)
	return b.Bytes()
}
