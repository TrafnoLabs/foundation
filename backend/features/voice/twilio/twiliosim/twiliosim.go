// Package twiliosim is a pretend Twilio for tests (forge 63c-4): the parts
// of its REST API voice.twilio uses, with calls that run their TwiML, meet
// in conferences and tell their status callbacks, signed. Its far end does
// what a test says. It calls nobody.
package twiliosim

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features/voice/twilio"
)

// The account and its number.
const (
	Account = "AC00000000000000000000000000000001"
	Token   = "test-auth-token"
	Number  = "+15125550100"
	Fax     = "+15125550101" // a number that makes no calls
)

type twiml struct {
	Says []string `xml:"Say"`
	Play *struct {
		Digits string `xml:"digits,attr"`
	} `xml:"Play"`
	Room struct {
		Name       string `xml:",chardata"`
		Start      string `xml:"startConferenceOnEnter,attr"`
		End        string `xml:"endConferenceOnExit,attr"`
		Record     string `xml:"record,attr"`
		Recordings string `xml:"recordingStatusCallback,attr"`
		Status     string `xml:"statusCallback,attr"`
		On         string `xml:"statusCallbackEvent,attr"`
	} `xml:"Dial>Conference"`
	Record *struct {
		Action string `xml:"action,attr"`
		Ready  string `xml:"recordingStatusCallback,attr"`
	} `xml:"Record"`
}

func (d twiml) say() string {
	if len(d.Says) == 0 {
		return ""
	}
	return d.Says[0]
}

// Leg is one call of the account.
type Leg struct {
	SID, From, To, Status string
	Heard, Digits         string // what it was told, and the keys pressed
	created               time.Time
	started, ended        time.Time
	callback              string
	events                []string
	do                    twiml
	joined, held          bool
	message               bool // it is recording one
}

// number is a number of the account, with what answers it.
type number struct {
	sid, number, name                      string
	voice                                  bool
	VoiceURL, Status, Application, TrunkID string
}

type room struct {
	sid, name string
	begun     bool
	done      bool
	record    string // the recording callback
	at        time.Time
}

// Post is a callback Twilio sent.
type Post struct {
	URL       string
	Form      url.Values
	Signature string
}

// Server is the pretend account.
type Server struct {
	mu         sync.Mutex
	n          int
	legs       []*Leg
	rooms      []*room
	keys       map[string]string // sid → name
	recordings map[string]int    // sid → seconds
	numbers    []*number
	queue      []Post
	// Hook gets each callback, in order, outside the server's lock; tests
	// set it before calling.
	Hook func(Post)
	// Ask gets each callback whose answer Twilio acts on, and gives that
	// answer: somebody calls, or has left a message.
	Ask func(Post) string
	// NoBrowser has a person's browser not pick up.
	NoBrowser bool
	// LoseReply drops the answer to the next call made, which is made all
	// the same.
	LoseReply bool
	// Now is the clock; time.Now when nil.
	Now func() time.Time
}

// New is an empty account.
func New() *Server {
	return &Server{keys: map[string]string{}, recordings: map[string]int{}, numbers: []*number{
		{sid: "PN1", number: Number, name: "Austin office", voice: true, VoiceURL: "https://demo.twilio.com/welcome/voice/"},
		{sid: "PN2", number: Fax, name: "Texts only"},
	}}
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Server) id(prefix string) string { s.n++; return fmt.Sprintf("%s%032x", prefix, s.n) }

func (s *Server) tell(addr string, form url.Values) {
	s.queue = append(s.queue, Post{URL: addr, Form: form, Signature: twilio.Sign(Token, addr, form)})
}

// flush sends what was queued, once the lock is free.
func (s *Server) flush() {
	for {
		s.mu.Lock()
		if len(s.queue) == 0 {
			s.mu.Unlock()
			return
		}
		p := s.queue[0]
		s.queue = s.queue[1:]
		hook := s.Hook
		s.mu.Unlock()
		if hook != nil {
			hook(p)
		}
	}
}

func (s *Server) set(l *Leg, status string) {
	l.Status = status
	event := status
	switch status {
	case "in-progress":
		event, l.started = "answered", s.now()
	case "completed", "busy", "no-answer", "canceled", "failed":
		event, l.ended = "completed", s.now()
	}
	for _, e := range l.events {
		if e == event {
			f := url.Values{"CallSid": {l.SID}, "CallStatus": {status}, "Timestamp": {s.now().UTC().Format(time.RFC1123Z)}, "From": {l.From}, "To": {l.To}}
			if event == "completed" {
				f.Set("CallDuration", fmt.Sprint(l.seconds()))
			}
			s.tell(l.callback, f)
		}
	}
}

func (l *Leg) seconds() int {
	if l.started.IsZero() || l.ended.IsZero() {
		return 0
	}
	return int(l.ended.Sub(l.started).Round(time.Second).Seconds())
}

func (l *Leg) over() bool { return !l.ended.IsZero() }

func (s *Server) room(name string) *room {
	for _, r := range s.rooms {
		if r.name == name && !r.done {
			return r
		}
	}
	return nil
}

// run does a call's TwiML: it hears, then joins.
func (s *Server) run(l *Leg) {
	if say := l.do.say(); say != "" {
		l.Heard = say
	}
	if l.do.Play != nil {
		l.Digits += l.do.Play.Digits
	}
	if l.do.Room.Name == "" {
		l.joined, l.message = false, l.do.Record != nil
		return
	}
	r := s.room(l.do.Room.Name)
	if r == nil {
		r = &room{sid: s.id("CF"), name: l.do.Room.Name}
		s.rooms = append(s.rooms, r)
	}
	l.joined, l.held = true, false
	if l.do.Room.Recordings != "" && l.do.Room.Record == "record-from-start" {
		r.record = l.do.Room.Recordings
	}
	in, starts := 0, false
	for _, o := range s.legs {
		if o.joined && !o.over() && o.do.Room.Name == r.name {
			in++
			starts = starts || o.do.Room.Start != "false"
		}
	}
	if !r.begun && in > 1 && starts {
		r.begun, r.at = true, s.now()
	}
}

func (s *Server) end(l *Leg, status string) {
	if l.over() {
		return
	}
	s.set(l, status)
	s.leave(l)
}

// leave has a call leave its conference, which ends when nobody is left.
func (s *Server) leave(l *Leg) {
	r := s.room(l.do.Room.Name)
	if r == nil || !l.joined {
		return
	}
	if l.do.Room.On == "leave" {
		s.tell(l.do.Room.Status, url.Values{"CallSid": {l.SID}, "ConferenceSid": {r.sid}, "StatusCallbackEvent": {"participant-leave"}})
	}
	l.joined = false
	left := 0
	for _, o := range s.legs {
		if o != l && o.joined && !o.over() && o.do.Room.Name == r.name {
			left++
		}
	}
	if left == 0 || (r.begun && l.do.Room.End == "true") {
		s.close(r)
	}
}

func (s *Server) close(r *room) {
	if r.done {
		return
	}
	r.done = true
	for _, o := range s.legs {
		if o.joined && !o.over() && o.do.Room.Name == r.name {
			s.set(o, "completed")
		}
	}
	if r.record != "" && r.begun {
		sid := s.id("RE")
		s.recordings[sid] = int(s.now().Sub(r.at).Seconds()) + 1
		s.tell(r.record, url.Values{"RecordingSid": {sid}, "RecordingStatus": {"completed"}, "RecordingDuration": {fmt.Sprint(s.recordings[sid])}, "ConferenceSid": {r.sid}})
	}
}

// Far has the called number act on a call: answer, busy, no-answer, failed
// or hangup.
func (s *Server) Far(sid, act string) error {
	defer s.flush()
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.leg(sid)
	if l == nil || l.over() {
		return fmt.Errorf("no call %s going on", sid)
	}
	switch act {
	case "answer":
		s.set(l, "in-progress")
		s.run(l)
	case "hangup":
		s.end(l, "completed")
	default:
		s.end(l, act)
	}
	return nil
}

// BrowserGone has the person's browser leave every call.
func (s *Server) BrowserGone() {
	defer s.flush()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.legs {
		if strings.HasPrefix(l.To, "client:") && !l.over() {
			s.end(l, "completed")
		}
	}
}

func (s *Server) leg(sid string) *Leg {
	for _, l := range s.legs {
		if l.SID == sid {
			return l
		}
	}
	return nil
}

// Leg is a call as it is now.
func (s *Server) Leg(sid string) Leg {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l := s.leg(sid); l != nil {
		return *l
	}
	return Leg{}
}

// Legs are the account's calls, oldest first.
func (s *Server) Legs() []Leg {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Leg
	for _, l := range s.legs {
		out = append(out, *l)
	}
	return out
}

// Keys are the names of the account's API keys, and Recordings its
// recordings.
func (s *Server) Keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, n := range s.keys {
		out = append(out, n)
	}
	return out
}

func (s *Server) Recordings() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for r := range s.recordings {
		out = append(out, r)
	}
	return out
}

func (l *Leg) json() map[string]any {
	m := map[string]any{"sid": l.SID, "from": l.From, "to": l.To, "status": l.Status, "date_created": l.created.UTC().Format(time.RFC1123Z), "duration": nil, "start_time": nil, "end_time": nil}
	if !l.started.IsZero() {
		m["start_time"] = l.started.UTC().Format(time.RFC1123Z)
	}
	if l.over() {
		m["end_time"], m["duration"] = l.ended.UTC().Format(time.RFC1123Z), fmt.Sprint(l.seconds())
	}
	return m
}

// ServeHTTP is the REST API.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer s.flush()
	s.mu.Lock()
	defer s.mu.Unlock()
	reply := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if v != nil {
			_ = json.NewEncoder(w).Encode(v)
		}
	}
	refuse := func(status, code int, msg string) {
		reply(status, map[string]any{"code": code, "message": msg, "status": status})
	}
	if u, p, _ := r.BasicAuth(); u != Account || p != Token {
		refuse(401, 20003, "Authenticate")
		return
	}
	path, ok := strings.CutPrefix(r.URL.Path, "/2010-04-01/Accounts/"+Account)
	if !ok {
		refuse(404, 20404, "not found")
		return
	}
	_ = r.ParseForm()
	parts := strings.Split(strings.Trim(strings.TrimSuffix(path, ".json"), "/"), "/")
	switch parts[0] {
	case "": // the account
		reply(200, map[string]any{"sid": Account, "status": "active"})
		return
	case "IncomingPhoneNumbers":
		list := []any{}
		for _, n := range s.numbers {
			if len(parts) == 2 && n.sid == parts[1] && r.Method == http.MethodPost {
				for k, at := range map[string]*string{"VoiceUrl": &n.VoiceURL, "StatusCallback": &n.Status, "VoiceApplicationSid": &n.Application, "TrunkSid": &n.TrunkID} {
					if v, given := r.Form[k]; given {
						*at = v[0]
					}
				}
				reply(200, map[string]any{"sid": n.sid})
				return
			}
			list = append(list, map[string]any{"sid": n.sid, "phone_number": n.number, "friendly_name": n.name, "voice_url": n.VoiceURL, "voice_application_sid": n.Application, "trunk_sid": n.TrunkID, "capabilities": map[string]bool{"voice": n.voice}})
		}
		reply(200, map[string]any{"incoming_phone_numbers": list})
		return
	case "Keys":
		s.serveKeys(r, parts, reply, refuse)
		return
	case "Recordings":
		sid := strings.TrimSuffix(parts[1], ".mp3")
		seconds, have := s.recordings[sid]
		switch {
		case !have:
			refuse(404, 20404, "The requested resource was not found")
		case r.Method == http.MethodDelete:
			delete(s.recordings, sid)
			reply(204, nil)
		case strings.HasSuffix(parts[1], ".mp3"):
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = w.Write([]byte("ID3 pretend sound"))
		default:
			reply(200, map[string]any{"sid": sid, "duration": fmt.Sprint(seconds)})
		}
		return
	case "Conferences":
		s.serveRooms(r, parts, reply, refuse)
		return
	case "Calls":
		s.serveCalls(w, r, parts, reply, refuse)
		return
	}
	refuse(404, 20404, "not found")
}

func (s *Server) serveKeys(r *http.Request, parts []string, reply func(int, any), refuse func(int, int, string)) {
	if len(parts) == 1 {
		if r.Method == http.MethodPost {
			sid := s.id("SK")
			s.keys[sid] = r.Form.Get("FriendlyName")
			reply(201, map[string]any{"sid": sid, "friendly_name": s.keys[sid], "secret": "secret-of-" + sid})
			return
		}
		list := []any{}
		for sid, n := range s.keys {
			list = append(list, map[string]any{"sid": sid, "friendly_name": n})
		}
		reply(200, map[string]any{"keys": list})
		return
	}
	n, have := s.keys[parts[1]]
	switch {
	case !have:
		refuse(404, 20404, "not found")
	case r.Method == http.MethodDelete:
		delete(s.keys, parts[1])
		reply(204, nil)
	default:
		reply(200, map[string]any{"sid": parts[1], "friendly_name": n})
	}
}

func (s *Server) serveRooms(r *http.Request, parts []string, reply func(int, any), refuse func(int, int, string)) {
	if len(parts) == 1 {
		list := []any{}
		for _, c := range s.rooms {
			if c.name == r.Form.Get("FriendlyName") {
				st := "init"
				if c.done {
					st = "completed"
				} else if c.begun {
					st = "in-progress"
				}
				list = append(list, map[string]any{"sid": c.sid, "status": st})
			}
		}
		reply(200, map[string]any{"conferences": list})
		return
	}
	var c *room
	for _, o := range s.rooms {
		if o.sid == parts[1] {
			c = o
		}
	}
	if c == nil {
		refuse(404, 20404, "not found")
		return
	}
	if len(parts) == 2 {
		if r.Form.Get("Status") == "completed" {
			s.close(c)
		}
		reply(200, map[string]any{"sid": c.sid})
		return
	}
	l := s.leg(parts[3])
	if l == nil || l.over() || !l.joined || l.do.Room.Name != c.name {
		refuse(404, 20404, "not found")
		return
	}
	if h := r.Form.Get("Hold"); h != "" {
		l.held = h == "true"
	}
	reply(200, map[string]any{"call_sid": l.SID, "hold": l.held})
}

func (s *Server) serveCalls(w http.ResponseWriter, r *http.Request, parts []string, reply func(int, any), refuse func(int, int, string)) {
	read := func(l *Leg) bool {
		l.do = twiml{}
		return xml.Unmarshal([]byte(r.Form.Get("Twiml")), &l.do) == nil && (l.do.Room.Name != "" || l.do.Record != nil)
	}
	if len(parts) == 1 {
		if r.Method == http.MethodGet {
			list := []any{}
			for i := len(s.legs) - 1; i >= 0; i-- {
				if l := s.legs[i]; (r.Form.Get("To") == "" || l.To == r.Form.Get("To")) && l.From == r.Form.Get("From") {
					list = append(list, l.json())
				}
			}
			reply(200, map[string]any{"calls": list})
			return
		}
		l := &Leg{SID: s.id("CA"), From: r.Form.Get("From"), To: r.Form.Get("To"), Status: "queued", created: s.now(), callback: r.Form.Get("StatusCallback"), events: r.Form["StatusCallbackEvent"]}
		if l.From != Number && (!strings.HasPrefix(l.From, "client:") || !strings.HasPrefix(l.To, "client:")) {
			refuse(400, 21210, "The source phone number provided, "+l.From+", is not yet verified for your account.")
			return
		}
		if !read(l) {
			refuse(400, 21205, "Twiml is not valid")
			return
		}
		if strings.HasSuffix(l.To, "999") {
			refuse(400, 21215, "Account not authorized to call "+l.To+". Perhaps you need to enable some international permissions")
			return
		}
		s.legs = append(s.legs, l)
		made := l.json()
		if strings.HasPrefix(l.To, "client:") {
			if s.NoBrowser {
				s.end(l, "no-answer")
			} else {
				s.set(l, "in-progress")
				s.run(l)
			}
		} else {
			s.set(l, "ringing")
		}
		if s.LoseReply {
			s.LoseReply = false
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		reply(201, made)
		return
	}
	l := s.leg(parts[1])
	if l == nil {
		refuse(404, 20404, "The requested resource was not found")
		return
	}
	if r.Method == http.MethodPost {
		switch st := r.Form.Get("Status"); {
		case l.over():
			refuse(400, 21220, "Call is not in-progress. Cannot redirect.")
			return
		case st == "canceled" && l.Status != "in-progress":
			s.end(l, "canceled")
		case st == "completed":
			s.end(l, "completed")
		case r.Form.Get("Twiml") != "":
			if l.Status != "in-progress" {
				refuse(400, 21220, "Call is not in-progress. Cannot redirect.")
				return
			}
			s.leave(l)
			l.joined = false
			if !read(l) {
				refuse(400, 21220, "Call is not in-progress. Cannot redirect.")
				return
			}
			s.run(l)
		}
	}
	reply(200, l.json())
}

// Calls has somebody call the account's number, "" for one who withholds
// theirs, and gives the call's sid. What the number's address answers is
// done as Twilio would: they hear the welcome and wait.
func (s *Server) Calls(from string) (string, error) {
	s.mu.Lock()
	n := s.numbers[0]
	if n.VoiceURL == "" || strings.HasPrefix(n.VoiceURL, "https://demo.") {
		s.mu.Unlock()
		return "", fmt.Errorf("nothing answers %s", n.number)
	}
	if from == "" {
		from = "+266696687"
	}
	l := &Leg{SID: s.id("CA"), From: from, To: n.number, Status: "ringing", created: s.now(), callback: n.Status, events: []string{"completed"}}
	s.legs = append(s.legs, l)
	form := url.Values{"CallSid": {l.SID}, "CallStatus": {"ringing"}, "Direction": {"inbound"}, "From": {l.From}, "To": {l.To}}
	p, ask := Post{URL: n.VoiceURL, Form: form, Signature: twilio.Sign(Token, n.VoiceURL, form)}, s.Ask
	s.mu.Unlock()
	body := ask(p)
	defer s.flush()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := xml.Unmarshal([]byte(body), &l.do); err != nil {
		return "", fmt.Errorf("the number answered %q: %w", body, err)
	}
	s.set(l, "in-progress")
	s.run(l)
	return l.SID, nil
}

// WaitOver has the time to wait of a call that came in run out: the caller
// goes on to the voicemail.
func (s *Server) WaitOver(sid string) {
	defer s.flush()
	s.mu.Lock()
	defer s.mu.Unlock()
	if l := s.leg(sid); l != nil && l.joined {
		s.leave(l)
		l.joined, l.message, l.Heard = false, l.do.Record != nil, l.do.Says[len(l.do.Says)-1]
	}
}

// Message has the caller at the voicemail leave one of some seconds, which
// ends the call.
func (s *Server) Message(sid string, seconds int) error {
	s.mu.Lock()
	l := s.leg(sid)
	if l == nil || l.over() || !l.message {
		s.mu.Unlock()
		return fmt.Errorf("no call %s at the voicemail", sid)
	}
	rec := s.id("RE")
	s.recordings[rec] = seconds
	s.tell(l.do.Record.Ready, url.Values{"CallSid": {l.SID}, "RecordingSid": {rec}, "RecordingStatus": {"completed"}, "RecordingDuration": {fmt.Sprint(seconds)}})
	form := url.Values{"CallSid": {l.SID}, "CallStatus": {"in-progress"}, "RecordingSid": {rec}}
	p, ask := Post{URL: l.do.Record.Action, Form: form, Signature: twilio.Sign(Token, l.do.Record.Action, form)}, s.Ask
	s.mu.Unlock()
	defer s.flush()
	if body := ask(p); body != "<Response><Hangup/></Response>" {
		return fmt.Errorf("after the message: %q", body)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.end(l, "completed")
	return nil
}

// Answered sets what answers the account's number now, as if set up by
// hand, and Answers tells it.
func (s *Server) Answered(addr string) { s.mu.Lock(); s.numbers[0].VoiceURL = addr; s.mu.Unlock() }

func (s *Server) Answers() string { s.mu.Lock(); defer s.mu.Unlock(); return s.numbers[0].VoiceURL }
