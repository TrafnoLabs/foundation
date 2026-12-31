// Package voice is phone calls (forge 63c-1, documentation Voice.md): the
// contract voice.calls@1, which every phone carrier's type implements (the
// Telephony test server, voice/voicetest, is the first), phone numbers as
// people write them (Number), and the suite every type passes
// (voice/contracttest).
//
// A person talks from their browser, which joins the call at the carrier:
// the sound never passes through Axiom. call.start rings the person's own
// browser, which picks up by itself, and then the other number, so the
// server knows of every call from its start and a browser alone can never
// make one. Only a person starts a call. A recorded call is always
// announced to whoever answers, wherever they are.
//
// A number can take calls too (forge 63c-6a): whoever calls waits at the
// carrier until a person's browser is joined to them (call.answer), and
// reaches the voicemail when nobody answers in time.
package voice

import (
	"encoding/json"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// The contract's reference.
const (
	ContractID  = "voice.calls"
	ContractRef = "voice.calls@1"
	source      = "voice"
)

// A call's states.
const (
	Ringing   = "ringing"   // the person's browser or the other number rings, or somebody who called waits for an answer
	Answered  = "answered"  // the two are talking
	Voicemail = "voicemail" // nobody answered somebody who called, who may leave a message
	Ended     = "ended"
)

// How an ended call ended.
const (
	Completed = "completed" // it was answered, and somebody hung up
	Busy      = "busy"
	NoAnswer  = "noAnswer"
	Canceled  = "canceled" // the caller hung up before an answer
	Failed    = "failed"   // the number does not work, or the carrier refused
)

// MaxAnnouncement is the longest announcement, welcome and greeting, in
// characters.
const MaxAnnouncement = 300

// What somebody who calls is told when the business has not said, how long
// they wait and how long a message may be, in seconds.
const (
	DefaultWelcome  = "Thank you for calling. Please hold while we connect you."
	DefaultGreeting = "Nobody can take your call right now. Please leave a message after the tone."
	DefaultRing     = 25
	MinRing         = 10
	MaxRing         = 60
	MaxMessage      = 180
)

// Who answers calls to a number the account holds.
const (
	TakesHere      = "here"      // this connection
	TakesElsewhere = "elsewhere" // something else set up at the carrier
)

// KeyIn begins the key of a call that came in, which the type makes.
const KeyIn = "in-"

// Start is call.start's arguments.
type Start struct {
	Key          string `json:"key"`
	From         string `json:"from"`
	To           string `json:"to"`
	Client       string `json:"client"`
	Record       bool   `json:"record,omitempty"`
	Announcement string `json:"announcement,omitempty"`
}

// Receive is number.receive's arguments.
type Receive struct {
	Number   string `json:"number"`
	On       bool   `json:"on"`
	Replace  bool   `json:"replace,omitempty"`
	Welcome  string `json:"welcome,omitempty"`
	Greeting string `json:"greeting,omitempty"`
	Ring     int    `json:"ring,omitempty"`
}

// Answer is call.answer's arguments.
type Answer struct {
	Call         string `json:"call"`
	Client       string `json:"client"`
	Record       bool   `json:"record,omitempty"`
	Announcement string `json:"announcement,omitempty"`
}

// Call is a call as the carrier has it.
type Call struct {
	ID         string `json:"call"`
	Incoming   bool   `json:"incoming,omitempty"`
	State      string `json:"state"`
	From       string `json:"from"`
	To         string `json:"to"`
	StartedAt  string `json:"startedAt"`
	AnsweredAt string `json:"answeredAt,omitempty"`
	EndedAt    string `json:"endedAt,omitempty"`
	Seconds    int    `json:"seconds"`
	Outcome    string `json:"outcome,omitempty"`
	Reason     string `json:"reason,omitempty"`
	Held       bool   `json:"held"`
	Recorded   bool   `json:"recorded"`
}

// OwnNumber is a number the account may call from.
type OwnNumber struct {
	Number string `json:"number"`
	Name   string `json:"name,omitempty"`
	Takes  string `json:"takes,omitempty"` // who answers calls to it; "" when nobody does
}

// CheckStart checks a call's arguments the same way for every type and
// gives them with their numbers in E.164: a key, the person's browser, a
// number to call from and another to call, and, for a recorded call, the
// announcement, without which there is no recording.
func CheckStart(s Start) (Start, error) {
	if strings.TrimSpace(s.Key) == "" {
		return s, connectors.Errorf(connectors.CodeInvalid, "a call has a key, so a retry calls once")
	}
	if !ValidClient(s.Client) {
		return s, connectors.Errorf(connectors.CodeInvalid, "client is the name the person's browser is signed in with: letters, digits, _ and -")
	}
	var err error
	if s.From, _, err = Number(s.From); err != nil {
		return s, err
	}
	if s.To, _, err = Number(s.To); err != nil {
		return s, err
	}
	if s.From == s.To {
		return s, connectors.Errorf(connectors.CodeInvalid, "a number cannot call itself")
	}
	s.Announcement, err = announced(s.Record, s.Announcement)
	return s, err
}

func announced(record bool, words string) (string, error) {
	words = strings.TrimSpace(words)
	switch n := len([]rune(words)); {
	case record && n == 0:
		return words, connectors.Errorf(connectors.CodeInvalid, "a recorded call says so first: give the announcement")
	case n > MaxAnnouncement:
		return words, connectors.Errorf(connectors.CodeInvalid, "the announcement is over %d characters", MaxAnnouncement)
	}
	return words, nil
}

// CheckAnswer checks call.answer's arguments the same way for every type.
func CheckAnswer(a Answer) (Answer, error) {
	if !ValidClient(a.Client) {
		return a, connectors.Errorf(connectors.CodeInvalid, "client is the name the person's browser is signed in with: letters, digits, _ and -")
	}
	var err error
	a.Announcement, err = announced(a.Record, a.Announcement)
	return a, err
}

// CheckReceive checks number.receive's arguments the same way for every
// type and fills in what was left out.
func CheckReceive(r Receive) (Receive, error) {
	var err error
	if r.Number, _, err = Number(r.Number); err != nil {
		return r, err
	}
	for _, w := range []struct {
		text       *string
		is, preset string
	}{{&r.Welcome, "welcome", DefaultWelcome}, {&r.Greeting, "voicemail greeting", DefaultGreeting}} {
		if *w.text = strings.TrimSpace(*w.text); *w.text == "" {
			*w.text = w.preset
		}
		if len([]rune(*w.text)) > MaxAnnouncement {
			return r, connectors.Errorf(connectors.CodeInvalid, "the %s is over %d characters", w.is, MaxAnnouncement)
		}
	}
	if r.Ring == 0 {
		r.Ring = DefaultRing
	}
	if r.Ring < MinRing || r.Ring > MaxRing {
		return r, connectors.Errorf(connectors.CodeInvalid, "a call rings for %d to %d seconds", MinRing, MaxRing)
	}
	return r, nil
}

// CallerNumber is the number somebody calls from in E.164, "" when it is
// withheld: carriers then write a word, or one that spells it.
func CallerNumber(s string) string {
	switch strings.TrimPrefix(strings.TrimSpace(s), "+") {
	case "266696687", "7378742833", "86282452253", "2562533", "8656696": // ANONYMOUS, RESTRICTED, UNAVAILABLE, BLOCKED, UNKNOWN
		return ""
	}
	n, _, err := Number(s)
	if err != nil {
		return ""
	}
	return n
}

// ValidClient tells whether a browser's name is one every carrier takes.
func ValidClient(c string) bool {
	if c == "" || len(c) > 100 {
		return false
	}
	for _, r := range c {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// CheckDigits checks the keys a call presses: 0 to 9, *, # and w, a pause
// of half a second.
func CheckDigits(d string) error {
	if d == "" || len(d) > 32 || strings.Trim(d, "0123456789*#w") != "" {
		return connectors.Errorf(connectors.CodeInvalid, "digits are 1 to 32 of 0 to 9, * and #, with w for a pause")
	}
	return nil
}

func obj(props string, required ...string) json.RawMessage {
	r := ""
	if len(required) > 0 {
		b, _ := json.Marshal(required)
		r = `,"required":` + string(b)
	}
	return json.RawMessage(`{"type":"object","properties":{` + props + `}` + r + `}`)
}

// CallSchema is a call's JSON Schema.
const CallSchema = `{"type":"object","description":"A call as the carrier has it","properties":{
  "call":{"type":"string","description":"The call's id"},
  "incoming":{"type":"boolean","description":"Whether somebody called in; left out for a call made from here"},
  "state":{"type":"string","enum":["ringing","answered","voicemail","ended"],"description":"ringing, answered (the two are talking), voicemail (nobody answered somebody who called, who may leave a message) or ended"},
  "from":{"type":"string","description":"The number called from, E.164; empty when somebody who called withheld it"},
  "to":{"type":"string","description":"The number called, E.164"},
  "startedAt":{"type":"string","description":"When it was started, RFC 3339"},
  "answeredAt":{"type":"string","description":"When the other number answered; left out while it has not"},
  "endedAt":{"type":"string","description":"When it ended"},
  "seconds":{"type":"integer","description":"How long the two talked, 0 for a call nobody answered"},
  "outcome":{"type":"string","enum":["completed","busy","noAnswer","canceled","failed"],"description":"How an ended call ended: noAnswer also for one that came in and nobody answered, canceled when the caller hung up before an answer, failed when the number does not work or the carrier refused"},
  "reason":{"type":"string","description":"Why it failed, in the carrier's words"},
  "held":{"type":"boolean","description":"Whether the other person is on hold"},
  "recorded":{"type":"boolean","description":"Whether it is recorded"}},"required":["call","state","from","to","startedAt","seconds","held","recorded"]}`

const callExample = `{"call":"c-1","state":"ringing","from":"+15125550100","to":"+15125550123","startedAt":"2026-12-31T15:00:00Z","seconds":0,"held":false,"recorded":false}`

const okResult = `"ok":{"type":"boolean","description":"Always true: a failure is an error"}`

// FileSchema is a stored file's JSON Schema.
const FileSchema = `{"type":"object","description":"A file in the tenant's file store, as a file field holds it","properties":{
  "id":{"type":"string","description":"The file's id"},
  "name":{"type":"string","description":"Its name"},
  "size":{"type":"integer","description":"Its size in bytes"},
  "contentType":{"type":"string","description":"Its media type, e.g. audio/mpeg"}},"required":["id"]}`

// Contract is voice.calls@1.
func Contract() connectors.Contract {
	retryable := []string{connectors.CodeRateLimited, connectors.CodeUnavailable}
	both := []string{connectors.DeliveryWatch, connectors.DeliveryCallback}
	callArg := `"call":{"type":"string","description":"The call's id, as call.start gave it"}`
	onCall := append([]string{connectors.CodeNotFound, connectors.CodeAuth}, retryable...)
	ok := json.RawMessage(`{"ok":true}`)
	c1 := json.RawMessage(`{"call":"c-1"}`)
	notice := `"id":{"type":"string","description":"The event's id"},
  "call":{"type":"string","description":"The call's id"},
  "key":{"type":"string","description":"The key call.start was given, by which whoever started the call knows it even before it was told the call's id. A call that came in has one too, beginning in-; left out for a call nobody here started"},
  "at":{"type":"string","description":"When it happened, RFC 3339"}`
	return connectors.Contract{
		ID: ContractID, Version: 1,
		Meta: connectors.Meta{Title: "Phone calls", Description: "Phone calls through a carrier account the tenant owns: a person talks from their browser, one call at a time, on a number the account holds. The numbers it may call from, starting and ending a call, hold, pressing keys, and recordings, which are always announced to whoever answers. A number can take calls too: whoever calls is greeted and waits, a person answers from their browser, and otherwise they reach the voicemail. How a call goes comes back as events: incoming, ringing, answered, voicemail, ended and recordingReady.", Tags: []string{"phone", "calls", "voice", "telephony", "sales"}},
		Operations: []connectors.Operation{
			{
				ID: "numbers.list", Title: "List the numbers to call from", Description: "The phone numbers the carrier account holds, which are the only ones a call may show as its caller, and who answers calls to each.",
				Effect: connectors.EffectRead, Args: obj(``),
				Result: obj(`"numbers":{"type":"array","description":"The numbers, in order","items":{"type":"object","properties":{
    "number":{"type":"string","description":"The number, E.164"},
    "name":{"type":"string","description":"What the account calls it"},
    "takes":{"type":"string","enum":["here","elsewhere"],"description":"Who answers calls to it: this connection, or something else set up at the carrier; left out when nobody does"}},"required":["number"]}}`, "numbers"),
				Examples: []connectors.Example{{Args: json.RawMessage(`{}`), Result: json.RawMessage(`{"numbers":[{"number":"+15125550100","name":"Austin office"}]}`)}},
				Errors:   append([]string{connectors.CodeAuth}, retryable...),
			},
			{
				ID: "number.receive", Title: "Take calls to a number", Description: "Has this connection answer calls to a number the account holds, or stop. Whoever calls hears the welcome and waits, and when nobody answers in time they hear the greeting and may leave a message, which the carrier does by itself. A number answered elsewhere is a conflict, unless replace takes it over. Said again, it changes the words.",
				Effect: connectors.EffectWrite,
				Args: obj(`"number":{"type":"string","description":"The number, one of numbers.list"},
  "on":{"type":"boolean","description":"true takes its calls, false stops; one answered elsewhere is then left alone"},
  "replace":{"type":"boolean","description":"Take it over from whatever answers it now"},
  "welcome":{"type":"string","description":"What whoever calls hears first, at most 300 characters; a plain welcome when left out"},
  "greeting":{"type":"string","description":"What they hear before leaving a message, at most 300 characters; a plain one when left out"},
  "ring":{"type":"integer","minimum":10,"maximum":60,"description":"How many seconds they wait for an answer; 25 when left out"}`, "number", "on"),
				Result: obj(`"number":{"type":"string","description":"The number, E.164"},
  "takes":{"type":"string","enum":["here","elsewhere"],"description":"Who answers it now; left out when nobody does"}`, "number"),
				Examples: []connectors.Example{{Args: json.RawMessage(`{"number":"+15125550100","on":true,"welcome":"Thank you for calling Northwind."}`), Result: json.RawMessage(`{"number":"+15125550100","takes":"here"}`)}},
				Errors:   append([]string{connectors.CodeInvalid, connectors.CodeAuth, connectors.CodeRefused, connectors.CodeConflict}, retryable...),
			},
			{
				ID: "client.token", Title: "Let a person's browser take calls", Description: "Gives a person's browser a token that works for at most an hour, with which it joins calls at the carrier under the name given and does nothing else: it cannot start a call.",
				Effect: connectors.EffectWrite, Person: true,
				Args: obj(`"client":{"type":"string","description":"The name the browser joins under: letters, digits, _ and -"}`, "client"),
				Result: obj(`"provider":{"type":"string","description":"The connector type, which says how the browser joins"},
  "client":{"type":"string","description":"The name it joins under"},
  "token":{"type":"string","description":"The token, for that browser alone"},
  "expiresAt":{"type":"string","description":"When it stops working, RFC 3339"}`, "provider", "client", "token", "expiresAt"),
				Examples: []connectors.Example{{Args: json.RawMessage(`{"client":"u7"}`), Result: json.RawMessage(`{"provider":"voicetest.phone","client":"u7","token":"test-u7","expiresAt":"2026-12-31T16:00:00Z"}`)}},
				Errors:   append([]string{connectors.CodeInvalid, connectors.CodeAuth}, retryable...),
			},
			{
				ID: "call.start", Title: "Call a number", Description: "Rings the person's own browser, which picks up by itself, then the number, and joins the two. Only a person starts a call, one at a time. A recorded call needs an announcement, which whoever answers hears before anything else. Keyed: the same key never calls twice. From must be a number the account holds.",
				Effect: connectors.EffectSend, Person: true, Key: "key",
				Args: obj(`"key":{"type":"string","description":"Our id for this call, so a retry calls once"},
  "from":{"type":"string","description":"The number to call from, one of numbers.list"},
  "to":{"type":"string","description":"The number to call, E.164 or as people write a North American number"},
  "client":{"type":"string","description":"The name the person's browser joined under"},
  "record":{"type":"boolean","description":"Whether to record it; not when left out"},
  "announcement":{"type":"string","description":"What whoever answers hears first, at most 300 characters; needed to record"}`, "key", "from", "to", "client"),
				Result:   json.RawMessage(CallSchema),
				Examples: []connectors.Example{{Args: json.RawMessage(`{"key":"call-81","from":"+15125550100","to":"(512) 555-0123","client":"u7"}`), Result: json.RawMessage(callExample)}},
				Errors:   append([]string{connectors.CodeInvalid, connectors.CodeAuth, connectors.CodeRefused, connectors.CodeConflict}, retryable...),
			},
			{
				ID: "call.answer", Title: "Answer a call", Description: "Joins a person's browser to somebody who called and is waiting. Only a person answers, and the first one has the call: for another it is a conflict. A recorded call needs an announcement, which whoever called hears before the two talk. Asked again for the same browser, nothing changes.",
				Effect: connectors.EffectWrite, Person: true,
				Args: obj(callArg+`,
  "client":{"type":"string","description":"The name the person's browser joined under"},
  "record":{"type":"boolean","description":"Whether to record it; not when left out"},
  "announcement":{"type":"string","description":"What whoever called hears first, at most 300 characters; needed to record"}`, "call", "client"),
				Result:   json.RawMessage(CallSchema),
				Examples: []connectors.Example{{Args: json.RawMessage(`{"call":"c-2","client":"u7"}`), Result: json.RawMessage(`{"call":"c-2","incoming":true,"state":"answered","from":"+15125550123","to":"+15125550100","startedAt":"2026-12-31T15:00:00Z","answeredAt":"2026-12-31T15:00:08Z","seconds":0,"held":false,"recorded":false}`)}},
				Errors:   append([]string{connectors.CodeInvalid, connectors.CodeConflict}, onCall...),
			},
			{
				ID: "call.voicemail", Title: "Send a call to the voicemail", Description: "Has somebody who called and is waiting leave a message now. A call that is answered or over is a conflict; one already at the voicemail stays there.",
				Effect:   connectors.EffectWrite,
				Args:     obj(callArg+`,"greeting":{"type":"string","description":"What they hear first, at most 300 characters; a plain one when left out"}`, "call"),
				Result:   json.RawMessage(CallSchema),
				Examples: []connectors.Example{{Args: json.RawMessage(`{"call":"c-2"}`), Result: json.RawMessage(`{"call":"c-2","incoming":true,"state":"voicemail","from":"+15125550123","to":"+15125550100","startedAt":"2026-12-31T15:00:00Z","seconds":0,"held":false,"recorded":false}`)}},
				Errors:   append([]string{connectors.CodeInvalid, connectors.CodeConflict}, onCall...),
			},
			{
				ID: "call.get", Title: "Read a call", Description: "A call as the carrier has it now, for when an event was missed.",
				Effect: connectors.EffectRead, Args: obj(callArg, "call"), Result: json.RawMessage(CallSchema),
				Examples: []connectors.Example{{Args: c1, Result: json.RawMessage(callExample)}},
				Errors:   onCall,
			},
			{
				ID: "call.hangup", Title: "Hang up", Description: "Ends a call for both. A call already ended stays as it ended.",
				Effect: connectors.EffectWrite, Args: obj(callArg, "call"), Result: json.RawMessage(CallSchema),
				Examples: []connectors.Example{{Args: c1, Result: json.RawMessage(`{"call":"c-1","state":"ended","from":"+15125550100","to":"+15125550123","startedAt":"2026-12-31T15:00:00Z","endedAt":"2026-12-31T15:00:09Z","seconds":0,"outcome":"canceled","held":false,"recorded":false}`)}},
				Errors:   onCall,
			},
			{
				ID: "call.hold", Title: "Hold", Description: "Puts the other person of an answered call on hold, or takes them off it.",
				Effect: connectors.EffectWrite, Person: true,
				Args:     obj(callArg+`,"on":{"type":"boolean","description":"true holds, false goes on"}`, "call", "on"),
				Result:   json.RawMessage(CallSchema),
				Examples: []connectors.Example{{Args: json.RawMessage(`{"call":"c-1","on":true}`), Result: json.RawMessage(`{"call":"c-1","state":"answered","from":"+15125550100","to":"+15125550123","startedAt":"2026-12-31T15:00:00Z","answeredAt":"2026-12-31T15:00:08Z","seconds":0,"held":true,"recorded":false}`)}},
				Errors:   append([]string{connectors.CodeConflict, connectors.CodeNotSupported}, onCall...),
			},
			{
				ID: "call.digits", Title: "Press keys", Description: "Presses keys on an answered call, for a phone menu or an extension.",
				Effect: connectors.EffectWrite, Person: true,
				Args:     obj(callArg+`,"digits":{"type":"string","description":"0 to 9, * and #, with w for a pause of half a second"}`, "call", "digits"),
				Result:   obj(okResult, "ok"),
				Examples: []connectors.Example{{Args: json.RawMessage(`{"call":"c-1","digits":"2w204#"}`), Result: ok}},
				Errors:   append([]string{connectors.CodeInvalid, connectors.CodeConflict, connectors.CodeNotSupported}, onCall...),
			},
			{
				ID: "recording.get", Title: "Fetch a recording", Description: "Copies a recording into the tenant's file store as a file the caller uploaded. It stays at the carrier until recording.delete.",
				Effect: connectors.EffectWrite, Key: "key",
				Args: obj(`"key":{"type":"string","description":"Our id for the copy, so a retry copies once"},
  "recording":{"type":"string","description":"The recording's id, from recordingReady"},
  "name":{"type":"string","description":"The file's name, without its ending; the recording's id when left out"}`, "key", "recording"),
				Result:   obj(`"file":`+FileSchema+`,"seconds":{"type":"integer","description":"How long it plays"}`, "file", "seconds"),
				Examples: []connectors.Example{{Args: json.RawMessage(`{"key":"rec-81","recording":"r-1"}`), Result: json.RawMessage(`{"file":{"id":"f-1","name":"r-1.wav","size":96044,"contentType":"audio/wav"},"seconds":12}`)}},
				Errors:   append([]string{connectors.CodeInvalid}, onCall...),
			},
			{
				ID: "recording.delete", Title: "Delete a recording at the carrier", Description: "Deletes the carrier's copy of a recording for good. One already gone is no error.",
				Effect: connectors.EffectWrite, Destructive: true,
				Args:     obj(`"recording":{"type":"string","description":"The recording's id"}`, "recording"),
				Result:   obj(okResult, "ok"),
				Examples: []connectors.Example{{Args: json.RawMessage(`{"recording":"r-1"}`), Result: ok}},
				Errors:   append([]string{connectors.CodeAuth}, retryable...),
			},
			{
				ID: "check", Title: "Check", Description: "Signs in: whether the connection's credentials work.",
				Effect: connectors.EffectRead, Args: obj(``), Result: obj(okResult, "ok"),
				Examples: []connectors.Example{{Args: json.RawMessage(`{}`), Result: ok}},
				Errors:   []string{connectors.CodeAuth, connectors.CodeUnavailable},
			},
		},
		Events: []connectors.EventDef{
			{
				ID: "incoming", Title: "Somebody calls", Description: "Somebody called a number that takes calls (number.receive) and is waiting for an answer: call.answer joins a person's browser to them. Nobody answering in time, they reach the voicemail.",
				Payload: obj(notice+`,
  "from":{"type":"string","description":"The number they call from, E.164; empty when they withheld it"},
  "to":{"type":"string","description":"The number they called, E.164"}`, "id", "call", "key", "at", "from", "to"),
				Example:  json.RawMessage(`{"id":"e-9","call":"c-2","key":"in-2","at":"2026-12-31T15:00:00Z","from":"+15125550123","to":"+15125550100"}`),
				IDFields: []string{"id"}, Delivery: both, Subscription: "incoming",
			},
			{
				ID: "voicemail", Title: "At the voicemail", Description: "Nobody answered somebody who called, who now hears the greeting and may leave a message. One they leave comes as recordingReady.",
				Payload: obj(notice, "id", "call", "at"), Example: json.RawMessage(`{"id":"e-10","call":"c-2","key":"in-2","at":"2026-12-31T15:00:25Z"}`),
				IDFields: []string{"id"}, Delivery: both, Subscription: "voicemail",
			},
			{
				ID: "ringing", Title: "Ringing", Description: "The other number rings.",
				Payload: obj(notice, "id", "call", "at"), Example: json.RawMessage(`{"id":"e-1","call":"c-1","key":"call-81","at":"2026-12-31T15:00:02Z"}`),
				IDFields: []string{"id"}, Delivery: both, Subscription: "ringing",
			},
			{
				ID: "answered", Title: "Answered", Description: "The other number answered: a person, a phone menu or a voicemail. For a call that came in, a person here answered it.",
				Payload: obj(notice, "id", "call", "at"), Example: json.RawMessage(`{"id":"e-2","call":"c-1","key":"call-81","at":"2026-12-31T15:00:08Z"}`),
				IDFields: []string{"id"}, Delivery: both, Subscription: "answered",
			},
			{
				ID: "ended", Title: "Ended", Description: "The call is over, however it went. It may arrive before the events that came earlier.",
				Payload: obj(notice+`,
  "outcome":{"type":"string","enum":["completed","busy","noAnswer","canceled","failed"],"description":"How it ended"},
  "seconds":{"type":"integer","description":"How long the two talked"},
  "reason":{"type":"string","description":"Why it failed"}`, "id", "call", "at", "outcome", "seconds"),
				Example:  json.RawMessage(`{"id":"e-3","call":"c-1","key":"call-81","at":"2026-12-31T15:04:08Z","outcome":"completed","seconds":240}`),
				IDFields: []string{"id"}, Delivery: both, Subscription: "ended",
			},
			{
				ID: "recordingReady", Title: "Recording ready", Description: "A recorded call's recording, or a message somebody left, can be fetched with recording.get.",
				Payload: obj(notice+`,
  "recording":{"type":"string","description":"The recording's id"},
  "seconds":{"type":"integer","description":"How long it plays"},
  "voicemail":{"type":"boolean","description":"Whether it is a message somebody left; left out for a call's recording"}`, "id", "call", "at", "recording", "seconds"),
				Example:  json.RawMessage(`{"id":"e-4","call":"c-1","key":"call-81","at":"2026-12-31T15:04:20Z","recording":"r-1","seconds":240}`),
				IDFields: []string{"id"}, Delivery: both, Subscription: "recording",
			},
		},
	}
}

// Contribute registers voice.calls@1 and the Phone number node.
func Contribute(reg *extensions.Registry) {
	connectors.ContributeBuiltins(reg, source, []connectors.Contract{Contract()}, nil)
	contributeNodes(reg)
}
