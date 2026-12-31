// Package supportchat is the Support app's live chat on a business's own
// website (forge 60j-1): /h/<tenant>/<chat>/chat.js puts a button on the
// site and /h/<tenant>/<chat> is the window behind it, a page for visitors
// without an account. A conversation is a ticket. The routes act as the
// Support app and send its own commands; what a visitor may read is decided
// here, in view, and nowhere else.
package supportchat

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/presence"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
	"github.com/nats-io/nats.go/jetstream"
)

var log = logging.In("support").Tags("chat")

// App is the app the routes act as.
const App = "support"

// Path is where chats are served: /h/<tenant>/<chat>.
const Path = "/h/"

// Entities.
const (
	entityChat    = "supChat"
	entityTicket  = "supTicket"
	entityEntry   = "supEntry"
	entityPolicy  = "supPolicy"
	entityTeam    = "supTeam"
	entityHoliday = "peopleHoliday"
)

// Limits are what one visitor, and everybody together, may do. The zero
// value is the defaults.
type Limits struct {
	Starts     float64 // new conversations of one visitor in ten minutes (3)
	Says       float64 // messages of one visitor a minute (20)
	ChatStarts float64 // new conversations of one chat a minute (30)
	Heres      float64 // what one visitor's windows say they do, a minute (60)
	Text       int     // characters in a message (4000)
	// Files is how many one message carries (5), File how large one is
	// (10 MB) and FileCount how many one visitor sends in ten minutes (20).
	Files     int
	File      int64
	FileCount float64
	// Streams and AllStreams are how many windows of one visitor, and of
	// one chat, a process holds open (5, 500).
	Streams, AllStreams int
	// Beat is how often a quiet stream says that it is there (20 s), and
	// Longest how long one lasts before the window opens another (30 min).
	Beat, Longest time.Duration
	// Desk is how long what is known of who is there may be old (15 s).
	Desk time.Duration
}

func (l Limits) withDefaults() Limits {
	def := func(v *float64, d float64) {
		if *v <= 0 {
			*v = d
		}
	}
	def(&l.Starts, 3)
	def(&l.Says, 20)
	def(&l.ChatStarts, 30)
	def(&l.Heres, 60)
	def(&l.FileCount, 20)
	if l.Files <= 0 {
		l.Files = 5
	}
	if l.File <= 0 {
		l.File = 10 << 20
	}
	if l.Text <= 0 {
		l.Text = 4000
	}
	if l.Streams <= 0 {
		l.Streams = 5
	}
	if l.AllStreams <= 0 {
		l.AllStreams = 500
	}
	if l.Beat <= 0 {
		l.Beat = 20 * time.Second
	}
	if l.Longest <= 0 {
		l.Longest = 30 * time.Minute
	}
	if l.Desk <= 0 {
		l.Desk = 15 * time.Second
	}
	return l
}

// Deps are what the routes read and write through.
type Deps struct {
	Records       data.Deps
	Subscriptions *subscribe.Subscriptions
	// JetStream is a tenant's, where the limits are kept.
	JetStream func(ctx context.Context, tenant uint64) (jetstream.JetStream, error)
	// Name is what a person of the tenant is called.
	Name func(ctx context.Context, tenant, user uint64) string
	// Presence says who has Axiom open and what they write; without it a
	// chat goes by its hours alone.
	Presence func() *presence.Presence
	// Offer is where a chat's window asks for the help pages that fit what a
	// visitor writes (forge 60k-3); empty, or without it, none are offered.
	Offer  func(ctx context.Context, tenant uint64) string
	Limits Limits
	// Now is the clock (time.Now when nil), for tests.
	Now func() time.Time
}

func (d Deps) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// chat is a website chat a visitor may use.
type chat struct {
	tenant   uint64
	ID       string   `json:"_id"`
	Name     string   `json:"name"`
	Active   bool     `json:"active"`
	Title    string   `json:"title"`
	Greeting string   `json:"greeting"`
	Colour   string   `json:"colour"`
	Team     string   `json:"team"`
	Sites    []string `json:"sites"`
	Ask      string   `json:"ask"`   // no, may or must
	Hours    string   `json:"hours"` // the supPolicy whose hours it keeps
}

func (c chat) title() string {
	if t := strings.TrimSpace(c.Title); t != "" {
		return t
	}
	return "Chat with us"
}

var hexColour = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// colours are the button's and what is written on it.
func (c chat) colours() (back, front string) {
	back = strings.TrimSpace(c.Colour)
	if !hexColour.MatchString(back) {
		back = "#1c5fd4"
	}
	var r, g, b int
	_, _ = fmt.Sscanf(back, "#%02x%02x%02x", &r, &g, &b)
	if (299*r+587*g+114*b)/1000 > 150 {
		return back, "#111111"
	}
	return back, "#ffffff"
}

var hostName = regexp.MustCompile(`^(\*\.)?[a-z0-9]([a-z0-9.-]*[a-z0-9])?(:[0-9]{1,5})?$`)

// ancestors are the sites the window may stand on, as a page's
// frame-ancestors has them: https alone, but for a developer's own machine.
func (c chat) ancestors() string {
	out := []string{"'self'"}
	for _, s := range c.Sites {
		s = strings.ToLower(strings.TrimSpace(s))
		s = strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://")
		s, _, _ = strings.Cut(s, "/")
		if !hostName.MatchString(s) || strings.Contains(s, "..") {
			continue
		}
		scheme := "https://"
		if h, _, _ := strings.Cut(s, ":"); h == "localhost" || h == "127.0.0.1" {
			scheme = "http://"
		}
		out = append(out, scheme+s)
	}
	return strings.Join(out, " ")
}

var recordID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func as(ctx context.Context, tenant uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: ctx, Principal: features.AppPrincipal(tenant, App)}
}

func quote(v any) json.RawMessage {
	raw, _ := json.Marshal(v)
	return raw
}

func into(r any, v any) bool {
	raw, err := json.Marshal(r)
	return err == nil && json.Unmarshal(raw, v) == nil
}

// find is the chat an address names, when it is on; anything else does not
// exist for a visitor.
func find(ctx context.Context, d Deps, tenant uint64, id string) (chat, bool) {
	if tenant == 0 || !recordID.MatchString(id) || authz.HeldWhy(tenant, App) != "" {
		return chat{}, false
	}
	res, err := data.Find(as(ctx, tenant), d.Records, data.Query{Entity: entityChat, Where: map[string]json.RawMessage{"_id": quote(id)}, Limit: 1})
	if err != nil || len(res.Records) == 0 {
		return chat{}, false
	}
	c := chat{tenant: tenant}
	return c, into(res.Records[0], &c) && c.Active
}

var visitorKey = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// visitOf is what a browser's key is kept as: Axiom never holds the key.
func visitOf(c chat, key string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("chat|%d|%s|%s", c.tenant, c.ID, key)))
	return hex.EncodeToString(sum[:])
}

// ticket is what the routes read of one.
type ticket struct {
	ID         string    `json:"_id"`
	CreatedAt  time.Time `json:"_createdAt"`
	Status     string    `json:"status"`
	Spam       bool      `json:"spam"`
	Visit      string    `json:"visit"`
	MergedInto string    `json:"mergedInto"`
	ClosedAt   string    `json:"closedAt"`
	Email      string    `json:"requesterEmail"`
	SeenAt     string    `json:"visitSeenAt"`
	Answered   string    `json:"firstReplyAt"`
	Rating     string    `json:"rating"`
}

// ticketID is the visitor's nth conversation's, so that a first message
// sent twice makes one ticket.
func ticketID(visit string, n int) string { return fmt.Sprintf("web-%s-%d", visit[:24], n) }

// conversations are the visitor's tickets, the oldest first.
func conversations(ctx context.Context, d Deps, c chat, visit string) ([]ticket, error) {
	res, err := data.Find(as(ctx, c.tenant), d.Records, data.Query{Entity: entityTicket, Where: map[string]json.RawMessage{"visit": quote(visit)}, Sort: []data.Sort{{Field: "_createdAt"}}, Limit: 50})
	if err != nil {
		return nil, err
	}
	var out []ticket
	into(res.Records, &out)
	return out, nil
}

// said is a message as a visitor sends it.
type said struct {
	ID       string `json:"id"` // the browser's own, so that a retry lands once
	Text     string `json:"text"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Page     string `json:"page"`
	Title    string `json:"title"`
	Stamp    string `json:"stamp"`
	Solution string `json:"solution"`
}

// send sends one of the Support app's commands.
func send(ctx context.Context, d Deps, c chat, typ, target string, args map[string]any) bus.Result {
	return d.Records.Bus.Execute(bus.Request{ServiceArgs: as(ctx, c.tenant), ID: fmt.Sprintf("web-%d", features.NewTSID()), Type: "support." + typ, Target: target, Args: quote(args)})
}

func refused(r bus.Result, code string) bool {
	return r.Common.ErrorCode == code || slices.ContainsFunc(r.Problems, func(p live.Problem) bool { return p.Code == code })
}

// entry is what the routes read of a ticket's conversation.
type entry struct {
	ID     string            `json:"_id"`
	Ticket string            `json:"ticket"`
	Kind   string            `json:"kind"`
	At     string            `json:"at"`
	User   string            `json:"user"`
	Author string            `json:"author"`
	Body   string            `json:"body"`
	Visit  string            `json:"visit"`
	Files  []records.FileRef `json:"files"`
}

// message is what a visitor is shown of one.
type message struct {
	ID    string `json:"id"`
	At    string `json:"at"`
	Mine  bool   `json:"mine,omitempty"`
	Who   string `json:"who,omitempty"`
	Text  string `json:"text,omitempty"` // the visitor's own words
	HTML  string `json:"html,omitempty"` // a reply, made safe here
	Files []file `json:"files,omitempty"`
}

// view is everything a visitor may read: what they wrote themselves, and
// what the desk replied on their conversations. A note, the history, a
// draft, another customer's message and the ticket itself are none of it.
// Of a ticket theirs was merged into, only what was replied since then.
func view(tickets []ticket, entries []entry, visit string, name func(string) string) []message {
	from := map[string]string{} // a ticket whose replies are for them, and since when
	for _, t := range tickets {
		from[t.ID] = ""
	}
	for _, t := range tickets {
		if _, own := from[t.MergedInto]; t.MergedInto != "" && !own {
			from[t.MergedInto] = t.ClosedAt
		}
	}
	out := []message{}
	for _, e := range entries {
		since, theirs := from[e.Ticket]
		switch {
		case !theirs:
		case e.Kind == "message" && visit != "" && e.Visit == visit:
			out = append(out, message{ID: e.ID, At: e.At, Mine: true, Text: e.Body, Files: filesOf(e.Files)})
		case e.Kind == "reply" && !before(e.At, since):
			who := e.Author
			if e.User != "" {
				who = name(e.User)
			}
			out = append(out, message{ID: e.ID, At: e.At, Who: who, HTML: prosemirror.HTML(prosemirror.FromMarkdown(e.Body)), Files: filesOf(e.Files)})
		}
	}
	slices.SortStableFunc(out, func(a, b message) int { return moment(a.At).Compare(moment(b.At)) })
	if len(out) > 200 {
		out = out[len(out)-200:]
	}
	return out
}

func moment(s string) time.Time { t, _ := time.Parse(time.RFC3339Nano, s); return t }

func before(at, since string) bool {
	return since != "" && moment(at).Before(moment(since))
}
