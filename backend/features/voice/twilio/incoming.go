package twilio

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/voice"
)

// Calls that come in (forge 63c-6a). A number that takes calls has the hook
// as its address, with the words and the time to wait in it, so the answer
// needs nothing but that address: the caller hears the welcome, waits in a
// conference of their own with Twilio's music, and once the time is up goes
// on to the voicemail by themselves, whatever happens here meanwhile.
//
// Answering makes a second call, to the person's browser, which waits in the
// conference named after the call's key, and moves the caller there. That
// second call is from "client:<key>", by which it is found again: it tells
// when they began to talk and for how long.

// What a callback is about, in its address, for a call that came in.
const (
	sideIn      = "in"      // somebody calls: asks what to do
	sideOver    = "over"    // the caller is gone
	sideWait    = "wait"    // the waiting room
	sideMessage = "message" // a message was recorded
	sideBye     = "bye"     // after the message: asks what to do
)

// demoURL begins the address Twilio gives a new number, which answers
// nobody's calls.
const demoURL = "https://demo.twilio.com/"

// tNumber is a number as Twilio gives it.
type tNumber struct {
	SID          string `json:"sid"`
	Number       string `json:"phone_number"`
	Name         string `json:"friendly_name"`
	VoiceURL     string `json:"voice_url"`
	Application  string `json:"voice_application_sid"`
	Trunk        string `json:"trunk_sid"`
	Capabilities struct {
		Voice bool `json:"voice"`
	} `json:"capabilities"`
}

// takes tells who answers calls to a number.
func (x *Session) takes(n tNumber) string {
	switch {
	case n.Trunk != "" || n.Application != "":
		return voice.TakesElsewhere
	case n.VoiceURL == "" || strings.HasPrefix(n.VoiceURL, demoURL):
		return ""
	case x.kept.URL != "" && strings.HasPrefix(n.VoiceURL, x.kept.URL+"?"):
		return voice.TakesHere
	}
	return voice.TakesElsewhere
}

func (x *Session) setNumber(ctx adapter.Context, sid string, form url.Values) error {
	err := x.do(ctx, http.MethodPost, "/IncomingPhoneNumbers/"+url.PathEscape(sid)+".json", form, nil)
	x.mu.Lock()
	x.own = nil
	x.ownAt = x.ownAt.AddDate(-1, 0, 0)
	x.mu.Unlock()
	return err
}

func (x *Session) receive(ctx adapter.Context, args json.RawMessage) (json.RawMessage, error) {
	var r voice.Receive
	if err := json.Unmarshal(args, &r); err != nil {
		return nil, connectors.Errorf(connectors.CodeInvalid, "the arguments are not valid")
	}
	r, err := voice.CheckReceive(r)
	if err != nil {
		return nil, err
	}
	if err := x.ready(); err != nil {
		return nil, err
	}
	own, err := x.numbers(ctx, true)
	if err != nil {
		return nil, err
	}
	for _, n := range own {
		if n.Number != r.Number {
			continue
		}
		now := x.takes(n)
		switch {
		case !r.On && now == voice.TakesHere:
			if err := x.setNumber(ctx, n.SID, url.Values{"VoiceUrl": {""}, "StatusCallback": {""}}); err != nil {
				return nil, err
			}
			now = ""
		case r.On && now == voice.TakesElsewhere && !r.Replace:
			return nil, connectors.Errorf(connectors.CodeConflict, "something else at Twilio answers this number already")
		case r.On:
			form := url.Values{
				"VoiceUrl":    {x.hook(url.Values{"side": {sideIn}, "w": {r.Welcome}, "g": {r.Greeting}, "s": {strconv.Itoa(r.Ring)}})},
				"VoiceMethod": {http.MethodPost}, "StatusCallback": {x.hook(url.Values{"side": {sideOver}})}, "StatusCallbackMethod": {http.MethodPost},
			}
			if n.Application != "" {
				form.Set("VoiceApplicationSid", "")
			}
			if n.Trunk != "" {
				form.Set("TrunkSid", "")
			}
			if err := x.setNumber(ctx, n.SID, form); err != nil {
				return nil, err
			}
			now = voice.TakesHere
		}
		return json.Marshal(voice.OwnNumber{Number: n.Number, Takes: now})
	}
	return nil, connectors.Errorf(connectors.CodeInvalid, "the Twilio account does not hold that number")
}

// move points the numbers that take calls here at another hook, or, with
// none, at nothing.
func (x *Session) move(ctx adapter.Context, hook string) error {
	own, err := x.numbers(ctx, true)
	if err != nil {
		return err
	}
	for _, n := range own {
		if x.takes(n) != voice.TakesHere {
			continue
		}
		form := url.Values{"VoiceUrl": {""}, "StatusCallback": {""}}
		if hook != "" {
			form = url.Values{"VoiceUrl": {hook + strings.TrimPrefix(n.VoiceURL, x.kept.URL)}, "StatusCallback": {hook + "?" + url.Values{"side": {sideOver}}.Encode()}}
		}
		if err := x.setNumber(ctx, n.SID, form); err != nil {
			return err
		}
	}
	return nil
}

// Reply is what Twilio does with somebody who calls, and after their
// message.
func (r receiver) Reply(_ adapter.Context, conn adapter.Connection, cb adapter.Callback) *adapter.Answer {
	x, err := Open(conn, r.o)
	if err != nil {
		return nil
	}
	q, _ := url.ParseQuery(cb.Query)
	switch q.Get("side") {
	case sideIn:
		form, _ := url.ParseQuery(string(cb.Body))
		ring, _ := strconv.Atoi(q.Get("s"))
		return xmlAnswer("<Say>" + esc(q.Get("w")) + `</Say><Dial timeLimit="` + strconv.Itoa(ring) + `"><Conference beep="false" startConferenceOnEnter="false" endConferenceOnExit="false" statusCallbackEvent="leave" statusCallback="` +
			esc(x.hook(url.Values{"side": {sideWait}})) + `">` + esc(waiting(form.Get("CallSid"))) + "</Conference></Dial>" + x.message(q.Get("g")))
	case sideBye:
		return xmlAnswer("<Hangup/>")
	}
	return nil
}

func xmlAnswer(does string) *adapter.Answer {
	return &adapter.Answer{ContentType: "text/xml", Body: "<Response>" + does + "</Response>"}
}

// waiting is the conference a caller waits in.
func waiting(sid string) string { return "wait-" + sid }

// message has the caller hear the greeting and leave a message.
func (x *Session) message(greeting string) string {
	return "<Say>" + esc(greeting) + `</Say><Record playBeep="true" timeout="5" maxLength="` + strconv.Itoa(voice.MaxMessage) + `" action="` + esc(x.hook(url.Values{"side": {sideBye}})) +
		`" recordingStatusCallbackEvent="completed" recordingStatusCallback="` + esc(x.hook(url.Values{"side": {sideMessage}})) + `"/><Hangup/>`
}

// browserLeg is the call that joined a person's browser to a call that came
// in: the one that got furthest, empty when nobody answered it.
func (x *Session) browserLeg(ctx adapter.Context, key string) (tCall, error) {
	var list struct {
		Calls []tCall `json:"calls"`
	}
	if err := x.do(ctx, http.MethodGet, "/Calls.json", url.Values{"From": {"client:" + key}, "PageSize": {"20"}}, &list); err != nil {
		return tCall{}, err
	}
	best := tCall{}
	for _, c := range list.Calls {
		_, o := stateOf(c.Status)
		if best.SID == "" || o == "" || o == voice.Completed {
			best = c
		}
		if o == "" {
			break
		}
	}
	return best, nil
}

// waited tells whether a caller has been in their waiting room and left it.
func (x *Session) waited(ctx adapter.Context, id callID) (bool, error) {
	var list struct {
		Conferences []struct {
			Status string `json:"status"`
		} `json:"conferences"`
	}
	if err := x.do(ctx, http.MethodGet, "/Conferences.json", url.Values{"FriendlyName": {waiting(id.sid)}, "PageSize": {"20"}}, &list); err != nil {
		return false, err
	}
	for _, c := range list.Conferences {
		if c.Status != "completed" {
			return false, nil
		}
	}
	return len(list.Conferences) > 0, nil
}

func (x *Session) redirect(ctx adapter.Context, id callID, twiml string) error {
	return x.do(ctx, http.MethodPost, "/Calls/"+id.sid+".json", url.Values{"Twiml": {twiml}}, nil)
}

func (x *Session) drop(ctx adapter.Context, leg tCall) {
	if leg.SID != "" {
		_ = x.do(ctx, http.MethodPost, "/Calls/"+leg.SID+".json", url.Values{"Status": {"completed"}}, nil)
	}
}

var errNotWaiting = connectors.Errorf(connectors.CodeConflict, "nobody is waiting on that call any more")

// answer rings the person's browser, which picks up by itself, and moves
// the caller to it. The two meet in another conference than the one the
// caller waited in, so a recording never starts before the announcement.
func (x *Session) answer(ctx adapter.Context, id callID, args json.RawMessage) (voice.Call, error) {
	var a voice.Answer
	if err := json.Unmarshal(args, &a); err != nil {
		return voice.Call{}, connectors.Errorf(connectors.CodeInvalid, "the arguments are not valid")
	}
	a, err := voice.CheckAnswer(a)
	if err != nil {
		return voice.Call{}, err
	}
	if !id.in {
		return voice.Call{}, connectors.Errorf(connectors.CodeConflict, "only a call that came in is answered")
	}
	c, err := x.get(ctx, id)
	if err != nil {
		return c, err
	}
	leg, err := x.browserLeg(ctx, id.key)
	if err != nil {
		return c, err
	}
	if s, _ := stateOf(leg.Status); leg.SID != "" && s != voice.Ended {
		if leg.To == "client:"+a.Client {
			c.Recorded = a.Record
			return c, nil // asked again
		}
		return c, connectors.Errorf(connectors.CodeConflict, "somebody else answered it")
	}
	if c.State != voice.Ringing {
		return c, errNotWaiting
	}
	recordings := ""
	if a.Record {
		recordings = x.hook(url.Values{"key": {id.key}, "side": {"recording"}, "call": {id.String()}})
	}
	if err := x.do(ctx, http.MethodPost, "/Calls.json", url.Values{
		"To": {"client:" + a.Client}, "From": {"client:" + id.key}, "Twiml": {browserSide(id.key, recordings)},
		"Timeout": {"15"}, "TimeLimit": {maxSeconds},
		"StatusCallback": {x.hook(url.Values{"key": {id.key}, "side": {"browser"}, "call": {id.String()}})}, "StatusCallbackEvent": {"answered", "completed"},
	}, &leg); err != nil {
		return c, err
	}
	if err := x.redirect(ctx, id, otherSide(id.key, a.Announcement, "")); err != nil {
		x.drop(ctx, leg)
		if isCode(err, connectors.CodeConflict) {
			return c, errNotWaiting
		}
		return c, err
	}
	if c, err = x.get(ctx, id); err == nil {
		c.Recorded = a.Record
	}
	return c, err
}

func (x *Session) voicemail(ctx adapter.Context, id callID, args json.RawMessage) (voice.Call, error) {
	var a struct {
		Greeting string `json:"greeting"`
	}
	_ = json.Unmarshal(args, &a)
	if a.Greeting = strings.TrimSpace(a.Greeting); a.Greeting == "" {
		a.Greeting = voice.DefaultGreeting
	}
	if len([]rune(a.Greeting)) > voice.MaxAnnouncement {
		return voice.Call{}, connectors.Errorf(connectors.CodeInvalid, "the voicemail greeting is over %d characters", voice.MaxAnnouncement)
	}
	if !id.in {
		return voice.Call{}, connectors.Errorf(connectors.CodeConflict, "only a call that came in has a voicemail")
	}
	c, err := x.get(ctx, id)
	switch {
	case err != nil || c.State == voice.Voicemail:
		return c, err
	case c.State != voice.Ringing:
		return c, errNotWaiting
	}
	if err := x.toVoicemail(ctx, id, a.Greeting); err != nil {
		return c, err
	}
	c.State = voice.Voicemail
	return c, nil
}

func (x *Session) toVoicemail(ctx adapter.Context, id callID, greeting string) error {
	return x.redirect(ctx, id, "<Response>"+x.message(greeting)+"</Response>")
}

// cameIn is a call that came in, as it stands. Twilio itself has it
// answered from the start, since it plays the welcome.
func (x *Session) cameIn(ctx adapter.Context, t tCall, id callID) (voice.Call, error) {
	c := voice.Call{ID: id.String(), Incoming: true, From: voice.CallerNumber(t.From), To: t.To, StartedAt: stamp(t.Created), State: voice.Ringing}
	if c.StartedAt == "" {
		c.StartedAt = x.o.now().Format("2006-01-02T15:04:05Z07:00")
	}
	leg, err := x.browserLeg(ctx, id.key)
	if err != nil {
		return c, err
	}
	state, outcome := stateOf(leg.Status)
	talked := leg.SID != "" && (state == voice.Answered || outcome == voice.Completed)
	if talked {
		c.State, c.AnsweredAt = voice.Answered, stamp(leg.Started)
		if c.AnsweredAt == "" {
			c.AnsweredAt = c.StartedAt
		}
	}
	if over, _ := stateOf(t.Status); over == voice.Ended || outcome == voice.Completed {
		c.State, c.Outcome = voice.Ended, voice.NoAnswer
		if c.EndedAt = stamp(t.Ended); c.EndedAt == "" {
			c.EndedAt = x.o.now().Format("2006-01-02T15:04:05Z07:00")
		}
		if talked {
			c.Outcome = voice.Completed
			c.Seconds, _ = strconv.Atoi(leg.Seconds)
		}
		return c, nil
	}
	if !talked && (leg.SID == "" || state == voice.Ended) {
		// No waiting room yet: the caller still hears the welcome
		left, err := x.waited(ctx, id)
		if err != nil {
			return c, err
		}
		if left {
			c.State = voice.Voicemail
		}
	}
	return c, nil
}
