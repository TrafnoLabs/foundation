// Package contracttest is the suite every voice.calls@1 type passes (forge
// 63c-1): the Telephony test server here, a carrier's type against its
// simulator.
package contracttest

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/voice"
)

// Caller calls one voice.calls operation of the type under test.
type Caller func(op string, args any) (json.RawMessage, error)

// Options say how the suite moves the far end.
type Options struct {
	// To is a number to call, E.164; Other one the account does not hold.
	To, Other string
	// Answer, Busy and Hangup make the far end of a call act.
	Answer, Busy, Hangup func(call string) error
	// Heard gives what the far end heard before anything else.
	Heard func(call string) (string, error)
	// Recording gives the id of a call's recording once it is ready, ""
	// until then; nil skips fetching.
	Recording func(call string) (string, error)
	// NoHold and NoDigits are for a carrier that cannot: the suite then
	// wants notSupported.
	NoHold, NoDigits bool
}

// Code is the connector error code of err, "" for another error.
func Code(err error) string {
	var ce *connectors.Error
	if errors.As(err, &ce) {
		return ce.Code
	}
	return ""
}

// Run runs the suite: check signs in; the account has a number; a token is
// for the browser named and ends within an hour; a call rings, is
// answered, held, pressed keys on and ended, its time counted; the same
// key never calls twice; one hung up before an answer is canceled, and a
// busy number busy; from must be the account's; a recording without its
// announcement is refused, and one with it is announced, fetched and
// deleted.
func Run(t *testing.T, call Caller, o Options) {
	t.Helper()
	must := func(op string, args any, into any) {
		t.Helper()
		raw, err := call(op, args)
		if err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		if into != nil {
			if err := json.Unmarshal(raw, into); err != nil {
				t.Fatalf("%s gave %s: %v", op, raw, err)
			}
		}
	}
	refused := func(code, op string, args any) {
		t.Helper()
		if _, err := call(op, args); Code(err) != code {
			t.Fatalf("%s %v: want %s, got %v", op, args, code, err)
		}
	}
	do := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	is := func(id, state string) voice.Call {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			var c voice.Call
			must("call.get", map[string]any{"call": id}, &c)
			if c.State == state {
				return c
			}
			if time.Now().After(end) {
				t.Fatalf("the call is %+v, not %s", c, state)
			}
		}
	}

	must("check", map[string]any{}, nil)
	var own struct{ Numbers []voice.OwnNumber }
	must("numbers.list", map[string]any{}, &own)
	if len(own.Numbers) == 0 {
		t.Fatal("the account has no number")
	}
	from := own.Numbers[0].Number
	if n, _, err := voice.Number(from); err != nil || n != from {
		t.Fatalf("%s is not E.164: %v", from, err)
	}

	var tok struct{ Provider, Client, Token, ExpiresAt string }
	must("client.token", map[string]any{"client": "ct-1"}, &tok)
	until, err := time.Parse(time.RFC3339, tok.ExpiresAt)
	if err != nil || tok.Provider == "" || tok.Client != "ct-1" || tok.Token == "" || time.Until(until) > time.Hour+time.Minute {
		t.Fatalf("client.token gave %+v (%v)", tok, err)
	}
	refused(connectors.CodeInvalid, "client.token", map[string]any{"client": "not a name"})

	start := func(key string, extra map[string]any) map[string]any {
		a := map[string]any{"key": key, "from": from, "to": o.To, "client": "ct-1"}
		for k, v := range extra {
			a[k] = v
		}
		return a
	}
	refused(connectors.CodeInvalid, "call.start", start("", nil))
	refused(connectors.CodeInvalid, "call.start", start("ct-x1", map[string]any{"to": "911"}))
	refused(connectors.CodeInvalid, "call.start", start("ct-x2", map[string]any{"from": o.Other}))
	refused(connectors.CodeInvalid, "call.start", start("ct-x3", map[string]any{"record": true}))
	refused(connectors.CodeNotFound, "call.get", map[string]any{"call": "nothing"})

	var c, again voice.Call
	must("call.start", start("ct-1", nil), &c)
	if c.ID == "" || c.State != voice.Ringing || c.From != from || c.To != o.To || c.StartedAt == "" || c.Recorded {
		t.Fatalf("call.start gave %+v", c)
	}
	must("call.start", start("ct-1", nil), &again)
	if again.ID != c.ID {
		t.Fatalf("the same key called again: %s, then %s", c.ID, again.ID)
	}
	if !o.NoHold {
		refused(connectors.CodeConflict, "call.hold", map[string]any{"call": c.ID, "on": true})
	}
	do("answer", o.Answer(c.ID))
	if c = is(c.ID, voice.Answered); c.AnsweredAt == "" {
		t.Fatalf("answered gave %+v", c)
	}
	if o.NoHold {
		refused(connectors.CodeNotSupported, "call.hold", map[string]any{"call": c.ID, "on": true})
	} else {
		for _, on := range []bool{true, false} {
			must("call.hold", map[string]any{"call": c.ID, "on": on}, &c)
			if c.Held != on {
				t.Fatalf("call.hold %v gave %+v", on, c)
			}
		}
	}
	if o.NoDigits {
		refused(connectors.CodeNotSupported, "call.digits", map[string]any{"call": c.ID, "digits": "1"})
	} else {
		must("call.digits", map[string]any{"call": c.ID, "digits": "2w204#"}, nil)
		refused(connectors.CodeInvalid, "call.digits", map[string]any{"call": c.ID, "digits": "two"})
	}
	must("call.hangup", map[string]any{"call": c.ID}, nil)
	if c = is(c.ID, voice.Ended); c.Outcome != voice.Completed || c.EndedAt == "" {
		t.Fatalf("hanging up gave %+v", c)
	}
	must("call.hangup", map[string]any{"call": c.ID}, &again)
	if again.Outcome != voice.Completed || again.EndedAt != c.EndedAt {
		t.Fatalf("hanging up twice gave %+v, then %+v", c, again)
	}

	must("call.start", start("ct-2", nil), &c)
	must("call.hangup", map[string]any{"call": c.ID}, nil)
	if c = is(c.ID, voice.Ended); c.Outcome != voice.Canceled || c.Seconds != 0 {
		t.Fatalf("hanging up before an answer gave %+v", c)
	}
	must("call.start", start("ct-3", nil), &c)
	do("busy", o.Busy(c.ID))
	if c = is(c.ID, voice.Ended); c.Outcome != voice.Busy {
		t.Fatalf("a busy number gave %+v", c)
	}

	const said = "This call is recorded."
	must("call.start", start("ct-4", map[string]any{"record": true, "announcement": said}), &c)
	if !c.Recorded {
		t.Fatalf("a recorded call gave %+v", c)
	}
	do("answer", o.Answer(c.ID))
	is(c.ID, voice.Answered)
	if heard, err := o.Heard(c.ID); err != nil || heard != said {
		t.Fatalf("the far end heard %q first (%v)", heard, err)
	}
	do("hang up", o.Hangup(c.ID))
	if c = is(c.ID, voice.Ended); c.Outcome != voice.Completed {
		t.Fatalf("the far end hanging up gave %+v", c)
	}
	if o.Recording == nil {
		return
	}
	rec := ""
	for end := time.Now().Add(10 * time.Second); rec == ""; time.Sleep(20 * time.Millisecond) {
		if rec, err = o.Recording(c.ID); err != nil || time.Now().After(end) {
			t.Fatalf("no recording of %s: %v", c.ID, err)
		}
	}
	var r voice.Recording
	must("recording.get", map[string]any{"key": "ct-r1", "recording": rec, "name": "Dana / Lee"}, &r)
	if r.File.ID == "" || r.File.ContentType != "audio/wav" && r.File.ContentType != "audio/mpeg" {
		t.Fatalf("recording.get gave %+v", r)
	}
	must("recording.delete", map[string]any{"recording": rec}, nil)
	must("recording.delete", map[string]any{"recording": rec}, nil)
	refused(connectors.CodeNotFound, "recording.get", map[string]any{"key": "ct-r2", "recording": rec})
}
