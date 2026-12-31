package twilio

import (
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // Twilio signs with HMAC-SHA1
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/voice"
)

// SignatureHeader holds a callback's signature.
const SignatureHeader = "X-Twilio-Signature"

// Sign is Twilio's signature of a form posted to addr: the HMAC-SHA1 of the
// whole address and the sorted fields, each with its value, under the
// account's auth token.
func Sign(authToken, addr string, form url.Values) string {
	names := make([]string, 0, len(form))
	for k := range form {
		names = append(names, k)
	}
	slices.Sort(names)
	var b strings.Builder
	b.WriteString(addr)
	for _, k := range names {
		vals := slices.Clone(form[k])
		slices.Sort(vals)
		for _, v := range slices.Compact(vals) {
			b.WriteString(k + v)
		}
	}
	m := hmac.New(sha1.New, []byte(authToken))
	m.Write([]byte(b.String()))
	return base64.StdEncoding.EncodeToString(m.Sum(nil))
}

type receiver struct{ o Options }

// Receive verifies a callback of a call or a recording and turns it into
// events. When one side of a call is gone it hangs up the other.
func (r receiver) Receive(ctx adapter.Context, conn adapter.Connection, cb adapter.Callback) ([]adapter.Event, error) {
	x, err := Open(conn, r.o)
	if err != nil {
		return nil, err
	}
	form, err := url.ParseQuery(string(cb.Body))
	if err != nil {
		return nil, connectors.Errorf(connectors.CodeInvalid, "the body is not a form")
	}
	want := Sign(x.st.AuthToken, x.kept.URL+"?"+cb.Query, form)
	if x.kept.URL == "" || !hmac.Equal([]byte(want), []byte(cb.Header.Get(SignatureHeader))) {
		return nil, connectors.Errorf(connectors.CodeAuth, "the Twilio signature does not match")
	}
	q, err := url.ParseQuery(cb.Query)
	if err != nil {
		return nil, connectors.Errorf(connectors.CodeInvalid, "the callback names no call")
	}
	in := callID{sid: form.Get("CallSid"), in: true, key: voice.KeyIn + form.Get("CallSid")}
	switch q.Get("side") {
	case sideIn, sideOver, sideWait, sideMessage, sideBye:
		if !callSID.MatchString(in.sid) {
			return nil, connectors.Errorf(connectors.CodeInvalid, "the callback names no call")
		}
		q.Set("key", in.key)
	}
	if q.Get("key") == "" {
		return nil, connectors.Errorf(connectors.CodeInvalid, "the callback names no call")
	}
	at := cb.ReceivedAt
	if at.IsZero() {
		at = r.o.now()
	}
	if t, err := time.Parse(time.RFC1123Z, form.Get("Timestamp")); err == nil {
		at = t
	}
	status := form.Get("CallStatus")
	event := func(name, id, call string, more map[string]any) []adapter.Event {
		p := map[string]any{"id": id, "call": call, "key": q.Get("key"), "at": at.UTC().Format(time.RFC3339)}
		for k, v := range more {
			p[k] = v
		}
		raw, _ := json.Marshal(p)
		return []adapter.Event{{Contract: voice.ContractRef, Name: name, ID: id, Payload: raw, At: at.UTC()}}
	}
	ended := func(id callID, outcome string, seconds int) []adapter.Event {
		return event("ended", id.sid+"-ended", id.String(), map[string]any{"outcome": outcome, "seconds": seconds})
	}
	switch q.Get("side") {
	case sideIn:
		return event("incoming", in.sid+"-incoming", in.String(), map[string]any{"from": voice.CallerNumber(form.Get("From")), "to": form.Get("To")}), nil
	case sideWait: // the caller left the waiting room: hung up, was answered, or waited long enough
		if form.Get("StatusCallbackEvent") != "participant-leave" {
			return nil, nil
		}
		leg, err := x.browserLeg(ctx, in.key)
		if err != nil {
			return nil, err
		}
		if s, _ := stateOf(leg.Status); leg.SID != "" && s != voice.Ended {
			return nil, nil
		}
		var t tCall
		if err := x.do(ctx, http.MethodGet, "/Calls/"+in.sid+".json", nil, &t); err != nil {
			return nil, err
		}
		if s, _ := stateOf(t.Status); s != voice.Ended {
			return event("voicemail", in.sid+"-voicemail", in.String(), nil), nil
		}
	case sideOver: // the caller is gone
		leg, err := x.browserLeg(ctx, in.key)
		if err != nil {
			return nil, err
		}
		if s, _ := stateOf(leg.Status); leg.SID != "" && s != voice.Ended {
			x.drop(ctx, leg)
			if s == voice.Answered { // the end of that tells the call's
				return nil, nil
			}
			leg = tCall{} // it never picked up
		}
		if _, o := stateOf(leg.Status); leg.SID != "" && o == voice.Completed {
			seconds, _ := strconv.Atoi(leg.Seconds)
			return ended(in, voice.Completed, seconds), nil
		}
		return ended(in, voice.NoAnswer, 0), nil
	case sideMessage:
		sid := form.Get("RecordingSid")
		if form.Get("RecordingStatus") != "completed" || !recordingSID.MatchString(sid) {
			return nil, nil
		}
		seconds, _ := strconv.Atoi(form.Get("RecordingDuration"))
		return event("recordingReady", sid, in.String(), map[string]any{"recording": sid, "seconds": seconds, "voicemail": true}), nil
	case "other":
		id := callID{sid: form.Get("CallSid"), recorded: q.Get("rec") == "r", key: q.Get("key")}
		if !callSID.MatchString(id.sid) {
			return nil, connectors.Errorf(connectors.CodeInvalid, "the callback names no call")
		}
		switch state, outcome := stateOf(status); {
		case state == voice.Answered:
			return event("answered", id.sid+"-answered", id.String(), nil), nil
		case state == voice.Ended:
			seconds := 0
			if outcome == voice.Completed {
				seconds, _ = strconv.Atoi(form.Get("CallDuration"))
			}
			more := map[string]any{"outcome": outcome, "seconds": seconds}
			if outcome == voice.Failed {
				more["reason"] = "The number does not work, or the carrier refused the call"
			}
			x.endRoom(ctx, id.key)
			return event("ended", id.sid+"-ended", id.String(), more), nil
		case status == "ringing":
			return event("ringing", id.sid+"-ringing", id.String(), nil), nil
		}
	case "browser": // the person is gone, or their browser never picked up
		id, err := parseID(q.Get("call"))
		if err != nil {
			return nil, err
		}
		if state, outcome := stateOf(status); id.in {
			switch {
			case state == voice.Answered:
				return event("answered", id.sid+"-answered", id.String(), nil), nil
			case outcome == voice.Completed:
				seconds, _ := strconv.Atoi(form.Get("CallDuration"))
				if _, err := x.hangup(ctx, id); err != nil && !isCode(err, connectors.CodeNotFound) {
					return nil, err
				}
				return ended(id, voice.Completed, seconds), nil
			case state == voice.Ended: // the browser never picked up: whoever called can still leave a message
				if err := x.toVoicemail(ctx, id, voice.DefaultGreeting); err != nil {
					if isCode(err, connectors.CodeNotFound) || isCode(err, connectors.CodeConflict) {
						return nil, nil // gone too
					}
					return nil, err
				}
				return event("voicemail", id.sid+"-voicemail", id.String(), nil), nil
			}
		} else if state == voice.Ended {
			if _, err := x.hangup(ctx, id); err != nil && !isCode(err, connectors.CodeNotFound) {
				return nil, err // Twilio's own events say when it ended
			}
		}
	case "recording":
		id, err := parseID(q.Get("call"))
		if err != nil {
			return nil, err
		}
		sid := form.Get("RecordingSid")
		if form.Get("RecordingStatus") != "completed" || !recordingSID.MatchString(sid) {
			return nil, nil
		}
		seconds, _ := strconv.Atoi(form.Get("RecordingDuration"))
		return event("recordingReady", sid, id.String(), map[string]any{"recording": sid, "seconds": seconds}), nil
	}
	return nil, nil
}

type registrar struct{ o Options }

// keyName names the API key made for one hook, so that a second Axiom on
// the same account keeps its own.
func keyName(hook string) string {
	h := sha256.Sum256([]byte(hook))
	return "Axiom calls " + hex.EncodeToString(h[:4])
}

type tKey struct {
	SID    string `json:"sid"`
	Name   string `json:"friendly_name"`
	Secret string `json:"secret"`
}

// Register makes the API key browser tokens are signed with. Twilio needs
// no webhook set up: each call names the hook. A key of the same name is a
// registration lost on our side, whose secret nobody has any more.
func (r registrar) Register(ctx adapter.Context, conn adapter.Connection, hook string, _ []string) (adapter.Registration, string, error) {
	x, err := Open(conn, r.o)
	if err != nil {
		return adapter.Registration{}, "", err
	}
	var list struct {
		Keys []tKey `json:"keys"`
	}
	if err := x.do(ctx, http.MethodGet, "/Keys.json", url.Values{"PageSize": {"1000"}}, &list); err != nil {
		return adapter.Registration{}, "", err
	}
	for _, k := range list.Keys {
		if k.Name == keyName(hook) {
			if err := r.drop(ctx, x, k.SID); err != nil {
				return adapter.Registration{}, "", err
			}
		}
	}
	var made tKey
	if err := x.do(ctx, http.MethodPost, "/Keys.json", url.Values{"FriendlyName": {keyName(hook)}}, &made); err != nil {
		return adapter.Registration{}, "", err
	}
	raw, _ := json.Marshal(Kept{URL: hook, Key: made.SID, Secret: made.Secret})
	return adapter.Registration{ID: made.SID}, string(raw), nil
}

// Update keeps the key while the hook's address is the same.
func (r registrar) Update(ctx adapter.Context, conn adapter.Connection, reg adapter.Registration, hook string, events []string) (adapter.Registration, string, error) {
	x, err := Open(conn, r.o)
	if err != nil {
		return adapter.Registration{}, "", err
	}
	if x.kept.URL == hook && x.kept.Key == reg.ID && x.kept.Secret != "" {
		var k tKey
		err := x.do(ctx, http.MethodGet, "/Keys/"+url.PathEscape(reg.ID)+".json", nil, &k)
		if err == nil {
			return reg, x.st.HookSecret, nil
		}
		if !isCode(err, connectors.CodeNotFound) {
			return adapter.Registration{}, "", err
		}
	}
	next, secret, err := r.Register(ctx, conn, hook, events)
	if err == nil && next.ID != reg.ID {
		_ = r.drop(ctx, x, reg.ID)
	}
	if err == nil && x.kept.URL != "" && x.kept.URL != hook {
		err = x.move(ctx, hook)
	}
	return next, secret, err
}

// Unregister deletes the key and lets go of the numbers that take calls.
func (r registrar) Unregister(ctx adapter.Context, conn adapter.Connection, reg adapter.Registration) error {
	x, err := Open(conn, r.o)
	if err != nil {
		return err
	}
	if err := x.move(ctx, ""); err != nil {
		return err
	}
	return r.drop(ctx, x, reg.ID)
}

func (r registrar) drop(ctx adapter.Context, x *Session, sid string) error {
	if sid == "" {
		return nil
	}
	if err := x.do(ctx, http.MethodDelete, "/Keys/"+url.PathEscape(sid)+".json", nil, nil); err != nil && !isCode(err, connectors.CodeNotFound) {
		return err
	}
	return nil
}
