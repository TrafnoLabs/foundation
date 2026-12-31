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
	Ringing  = "ringing"  // the person's browser or the other number rings
	Answered = "answered" // the two are talking
	Ended    = "ended"
)

// How an ended call ended.
const (
	Completed = "completed" // it was answered, and somebody hung up
	Busy      = "busy"
	NoAnswer  = "noAnswer"
	Canceled  = "canceled" // the caller hung up before an answer
	Failed    = "failed"   // the number does not work, or the carrier refused
)

// MaxAnnouncement is the longest announcement, in characters.
const MaxAnnouncement = 300

// Start is call.start's arguments.
type Start struct {
	Key          string `json:"key"`
	From         string `json:"from"`
	To           string `json:"to"`
	Client       string `json:"client"`
	Record       bool   `json:"record,omitempty"`
	Announcement string `json:"announcement,omitempty"`
}

// Call is a call as the carrier has it.
type Call struct {
	ID         string `json:"call"`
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
	s.Announcement = strings.TrimSpace(s.Announcement)
	switch n := len([]rune(s.Announcement)); {
	case s.Record && n == 0:
		return s, connectors.Errorf(connectors.CodeInvalid, "a recorded call says so first: give the announcement")
	case n > MaxAnnouncement:
		return s, connectors.Errorf(connectors.CodeInvalid, "the announcement is over %d characters", MaxAnnouncement)
	}
	return s, nil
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
  "state":{"type":"string","enum":["ringing","answered","ended"],"description":"ringing, answered (the two are talking) or ended"},
  "from":{"type":"string","description":"The number called from, E.164"},
  "to":{"type":"string","description":"The number called, E.164"},
  "startedAt":{"type":"string","description":"When it was started, RFC 3339"},
  "answeredAt":{"type":"string","description":"When the other number answered; left out while it has not"},
  "endedAt":{"type":"string","description":"When it ended"},
  "seconds":{"type":"integer","description":"How long the two talked, 0 for a call nobody answered"},
  "outcome":{"type":"string","enum":["completed","busy","noAnswer","canceled","failed"],"description":"How an ended call ended: canceled when the caller hung up before an answer, failed when the number does not work or the carrier refused"},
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
  "key":{"type":"string","description":"The key call.start was given, by which whoever started the call knows it even before it was told the call's id; left out for a call nobody here started"},
  "at":{"type":"string","description":"When it happened, RFC 3339"}`
	return connectors.Contract{
		ID: ContractID, Version: 1,
		Meta: connectors.Meta{Title: "Phone calls", Description: "Phone calls through a carrier account the tenant owns: a person talks from their browser, one call at a time, on a number the account holds. The numbers it may call from, starting and ending a call, hold, pressing keys, and recordings, which are always announced to whoever answers. How a call goes comes back as events: ringing, answered, ended and recordingReady.", Tags: []string{"phone", "calls", "voice", "telephony", "sales"}},
		Operations: []connectors.Operation{
			{
				ID: "numbers.list", Title: "List the numbers to call from", Description: "The phone numbers the carrier account holds, which are the only ones a call may show as its caller.",
				Effect: connectors.EffectRead, Args: obj(``),
				Result: obj(`"numbers":{"type":"array","description":"The numbers, in order","items":{"type":"object","properties":{
    "number":{"type":"string","description":"The number, E.164"},
    "name":{"type":"string","description":"What the account calls it"}},"required":["number"]}}`, "numbers"),
				Examples: []connectors.Example{{Args: json.RawMessage(`{}`), Result: json.RawMessage(`{"numbers":[{"number":"+15125550100","name":"Austin office"}]}`)}},
				Errors:   append([]string{connectors.CodeAuth}, retryable...),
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
				ID: "ringing", Title: "Ringing", Description: "The other number rings.",
				Payload: obj(notice, "id", "call", "at"), Example: json.RawMessage(`{"id":"e-1","call":"c-1","key":"call-81","at":"2026-12-31T15:00:02Z"}`),
				IDFields: []string{"id"}, Delivery: both, Subscription: "ringing",
			},
			{
				ID: "answered", Title: "Answered", Description: "The other number answered: a person, a phone menu or a voicemail.",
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
				ID: "recordingReady", Title: "Recording ready", Description: "A recorded call's recording can be fetched with recording.get.",
				Payload: obj(notice+`,
  "recording":{"type":"string","description":"The recording's id"},
  "seconds":{"type":"integer","description":"How long it plays"}`, "id", "call", "at", "recording", "seconds"),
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
