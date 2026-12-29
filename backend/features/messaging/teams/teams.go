// Package teams is the chat.teams connector type (forge 26i):
// chat.messaging@1 on Microsoft Graph with the delegated token the
// connection's Microsoft sign-in gives, posting as the person who signed
// in, and Graph's change notifications pushed to the connection's hook.
//
//   - Channels are the settings' team's channels (standard ones public,
//     private and shared ones private) and the person's chats (one on one
//     direct, group and meeting chats group). A channel id is Graph's own:
//     a team channel's ends in @thread.tacv2 (or @thread.skype), which is
//     how the type tells a team channel from a chat.
//   - Messages: a team channel's top-level messages, a thread's replies
//     (Graph's replies to a channel message) and a chat's messages, oldest
//     first, soft-deleted and system messages left out. A reply's id is
//     <thread>_<reply>, since Graph reaches a reply only through its
//     thread; chats have no threads. Graph gives no changes since a point
//     for a single channel a delegated token may read, so the cursor is a
//     messaging.DigestCursor, as Slack's and Discord's are.
//   - message.post: the key rides in the message's HTML as an empty
//     <span data-axiom-key>, looked up first among the person's own latest
//     messages there, so a retry posts once. Files are uploaded to the
//     team channel's files folder (or the person's Microsoft Teams Chat
//     Files folder for a chat) and attached as reference attachments,
//     whose id is the upload's GUID; a file's id is that GUID.
//   - Text: Graph's HTML as Markdown (<at> mentions as @<user id>, links
//     as Markdown links) and back, mentions named from the members.
//   - Reactions: setReaction and unsetReaction with the Unicode emoji;
//     Graph's older names (like, heart, laugh, surprised, sad, angry) are
//     read as chat.messaging's names.
//   - Events (push.go): Graph subscriptions made by the Registrar, renewed
//     before their hour runs out, each notification read again from Graph.
//   - The bot (bot.go, forge 26j-3d): with an Azure Bot's app id and
//     password, bot.install is the Teams app package; Bot Framework's
//     activities reach the hook, verified by their JWT (botframework);
//     posts with actions are the bot's Adaptive Cards and direct messages
//     its one on one conversations; a card's Submit is actionChosen and a
//     message mentioning the bot has botMentioned.
package teams

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	oauthproviders "github.com/SgtFlame/foundation/backend/features/connectors/oauth/providers"
	"github.com/SgtFlame/foundation/backend/features/messaging"
	"github.com/SgtFlame/foundation/backend/features/messaging/teams/botframework"
)

// TypeID is the connector type.
const TypeID = "chat.teams"

// BaseURL is Microsoft Graph v1.0.
const BaseURL = "https://graph.microsoft.com/v1.0"

// CursorAge is how long a messages.list cursor is good for.
const CursorAge = 7 * 24 * time.Hour

// Scheme is the hook's signature scheme: Graph's clientState.
const Scheme = "graph-client-state"

// ChatFilesFolder is where a chat's uploads go in the person's OneDrive,
// as Teams puts them.
const ChatFilesFolder = "Microsoft Teams Chat Files"

// SettingsSchema is chat.teams's settings: the team whose channels it
// sees.
const SettingsSchema = `{"type":"object","properties":{
  "team":{"type":"string","title":"Team","description":"The id of the Microsoft Teams team whose channels this connection lists and follows (Teams › the team › … › Get link to team: the groupId in the link); empty for chats only"},
  "botAppId":{"type":"string","title":"Bot app id","description":"The Microsoft app id of the Azure Bot that answers mentions and posts buttons in this team; empty for none"},
  "botAppPassword":{"type":"secret","title":"Bot app password","description":"That Azure Bot's client secret"},
  "botTenant":{"type":"string","title":"Bot tenant","description":"The Microsoft Entra tenant of a single-tenant bot; empty for a multi-tenant one"}}}`

const graph = "https://graph.microsoft.com/"

// Scopes are the delegated permissions the sign-in asks for.
var Scopes = []string{graph + "User.Read", graph + "Team.ReadBasic.All", graph + "Channel.ReadBasic.All", graph + "ChannelMember.Read.All",
	graph + "ChannelMessage.Read.All", graph + "ChannelMessage.Send", graph + "ChannelMessage.ReadWrite", graph + "Chat.ReadWrite", graph + "Files.ReadWrite.All"}

// Type is chat.teams.
func Type() connectors.Type {
	return connectors.Type{
		ID: TypeID, Contracts: []string{messaging.ContractRef}, Source: connectors.SourceBuiltin, Settings: json.RawMessage(SettingsSchema),
		Receives: Scheme,
		OAuth:    &connectors.OAuth{Provider: oauthproviders.Microsoft, Scopes: Scopes},
		Meta:     connectors.Meta{Title: "Microsoft Teams", Description: "A Microsoft Teams team and the person's chats, signed in with Microsoft and posting as that person: implements chat.messaging@1 with the team's channels (posts channels: each post has a subject) and the person's chats, their members, messages of a channel, thread or chat and the changes since a cursor, keyed posts (a retry posts once), edits and deletes of the person's own messages, reactions and file uploads. Graph's change notifications reach the connection's hook within seconds once a trigger listens, the subscriptions made, renewed before their hour runs out and remade when Graph drops one, so a Nexus channel bridged to a Teams channel follows it. With an Azure Bot set, it also gives the Teams app package, receives the bot's mentions through Bot Framework, posts Adaptive Card buttons and raises each press, and sends the bot's direct messages.", Tags: []string{"chat", "messaging", "teams", "microsoft", "bridge"}},
	}
}

// Settings are what a connection resolves to.
type Settings struct {
	AccessToken string `json:"accessToken"`
	ExpiresAt   string `json:"expiresAt"`
	Team        string `json:"team"`
	HookSecret  string `json:"hookSecret"`
	// The Azure Bot (forge 26j-3d): its app id, password and tenant, and
	// the hook (its messaging endpoint) for the app package.
	BotAppID       string `json:"botAppId"`
	BotAppPassword string `json:"botAppPassword"`
	BotTenant      string `json:"botTenant"`
	HookURL        string `json:"hookUrl"`
}

// Options are for tests: HTTP the client, Base Graph's address (BaseURL
// when empty), Now the clock, SubscriptionTTL and RenewBefore a
// subscription's life and how long before its end it is renewed.
type Options struct {
	HTTP            *http.Client
	Base            string
	Now             func() time.Time
	SubscriptionTTL time.Duration
	RenewBefore     time.Duration
	// The bot's (forge 26j-3d): BotOpenID the Bot Framework OpenID
	// metadata URL, BotToken its token URL and BotServiceURL the Connector
	// API's (each Bot Framework's own when empty).
	BotOpenID     string
	BotToken      string
	BotServiceURL string
}

func (o Options) base() string {
	if o.Base != "" {
		return strings.TrimRight(o.Base, "/")
	}
	return BaseURL
}

func (o Options) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now()
}

// Impl is the adapter implementation: calls, the subscriptions, the
// notifications and Graph's check of the hook URL.
func Impl(o Options) adapter.Impl {
	rv := receiver{o: o, bf: &botframework.Verifier{OpenID: o.BotOpenID, HTTP: o.HTTP, Now: o.Now}}
	return adapter.Impl{Type: TypeID,
		Open: func(ctx adapter.Context, conn adapter.Connection) (adapter.Session, error) {
			return Open(conn, o)
		},
		Receive:   rv,
		Challenge: rv,
		Register:  registrar{o},
	}
}

func readSettings(conn adapter.Connection) (Settings, error) {
	var st Settings
	if len(conn.Settings) > 0 {
		if err := json.Unmarshal(conn.Settings, &st); err != nil {
			return st, connectors.Errorf(connectors.CodeInvalid, "the connection's settings are not valid: %v", err)
		}
	}
	return st, nil
}

// Open opens a connection's session.
func Open(conn adapter.Connection, o Options) (*Session, error) {
	st, err := readSettings(conn)
	if err != nil {
		return nil, err
	}
	if st.AccessToken == "" {
		return nil, connectors.Errorf(connectors.CodeAuth, "the connection is not signed in to Microsoft: sign in on its form")
	}
	hc := &http.Client{Timeout: 30 * time.Second}
	if o.HTTP != nil {
		hc = o.HTTP
	}
	x := &Session{o: o, base: o.base(), token: st.AccessToken, team: st.Team, hc: hc, st: st, sent: map[string]messaging.Message{}}
	if st.BotAppID != "" {
		x.bot = &botframework.Client{AppID: st.BotAppID, Password: st.BotAppPassword, Tenant: st.BotTenant, TokenURL: o.BotToken, HTTP: o.HTTP, Now: o.Now}
	}
	return x, nil
}

// Session is one connection's account.
type Session struct {
	o     Options
	base  string
	token string
	team  string
	hc    *http.Client

	mu   sync.Mutex
	self gUser

	// The bot (forge 26j-3d): nil without a bot app id; sent are its keyed
	// posts this session made (the ledger keeps them across processes).
	st   Settings
	bot  *botframework.Client
	sent map[string]messaging.Message
}

func (x *Session) Close() error { return nil }

// maxBody caps one answer read.
const maxBody = 16 << 20

// gError is Graph's error body.
type gError struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// send sends a request to path (under base, or a link Graph gave) with a
// JSON body (or raw bytes with their type) and decodes a 2xx answer into
// out; anything else is a connector error.
func (x *Session) send(ctx adapter.Context, what, method, path string, body any, out any) (int, error) {
	u := path
	if !strings.HasPrefix(path, "http") {
		u = x.base + path
	} else if !strings.HasPrefix(path, x.base+"/") {
		return 0, connectors.Errorf(connectors.CodeUnavailable, "%s: Graph gave a link elsewhere", what)
	}
	var rd io.Reader
	ct := ""
	switch b := body.(type) {
	case nil:
	case rawBody:
		rd, ct = bytes.NewReader(b.data), b.contentType
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			return 0, connectors.Errorf(connectors.CodeInvalid, "%s: %v", what, err)
		}
		rd, ct = bytes.NewReader(raw), "application/json"
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return 0, connectors.Errorf(connectors.CodeInvalid, "%s: %v", what, err)
	}
	req.Header.Set("Authorization", "Bearer "+x.token)
	req.Header.Set("Accept", "application/json")
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	res, err := x.hc.Do(req)
	if err != nil {
		return 0, connectors.Errorf(connectors.CodeUnavailable, "%s: Microsoft Graph could not be reached: %v", what, err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return res.StatusCode, connectors.Errorf(connectors.CodeUnavailable, "%s: Microsoft Graph could not be reached: %v", what, err)
	}
	if res.StatusCode/100 != 2 {
		return res.StatusCode, refused(what, res, raw)
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return res.StatusCode, connectors.Errorf(connectors.CodeUnavailable, "%s: Graph's answer is not readable: %v", what, err)
		}
	}
	return res.StatusCode, nil
}

type rawBody struct {
	data        []byte
	contentType string
}

// refused maps Graph's refusal to a connector error.
func refused(what string, res *http.Response, raw []byte) error {
	var e gError
	_ = json.Unmarshal(raw, &e)
	msg := what + ": Microsoft Graph answered " + strconv.Itoa(res.StatusCode)
	if e.Error.Message != "" || e.Error.Code != "" {
		msg += ": " + e.Error.Message + " (" + e.Error.Code + ")"
	}
	switch s := res.StatusCode; {
	case s == http.StatusTooManyRequests || (s == http.StatusServiceUnavailable && res.Header.Get("Retry-After") != ""):
		ce := &connectors.Error{Code: connectors.CodeRateLimited, Message: msg, RetryAfterMs: 30_000}
		if n, err := strconv.Atoi(res.Header.Get("Retry-After")); err == nil && n > 0 {
			ce.RetryAfterMs = int64(n) * 1000
		}
		return ce
	case s == http.StatusUnauthorized || s == http.StatusForbidden:
		return connectors.Errorf(connectors.CodeAuth, "%s", msg)
	case s == http.StatusNotFound || s == http.StatusGone:
		return connectors.Errorf(connectors.CodeNotFound, "%s", msg)
	case s == http.StatusConflict || s == http.StatusPreconditionFailed:
		return connectors.Errorf(connectors.CodeConflict, "%s", msg)
	case s >= 500:
		return connectors.Errorf(connectors.CodeUnavailable, "%s", msg)
	}
	return connectors.Errorf(connectors.CodeInvalid, "%s", msg)
}

func codeOf(err error) string {
	if e := connectors.AsError(err); e != nil {
		return e.Code
	}
	return ""
}

// page is one page of a Graph collection.
type page[T any] struct {
	Value    []T    `json:"value"`
	NextLink string `json:"@odata.nextLink"`
}

// all reads every page of a collection, at most pages of them.
func all[T any](x *Session, ctx adapter.Context, what, path string, pages int) ([]T, error) {
	var out []T
	for i := 0; path != "" && i < pages; i++ {
		var p page[T]
		if _, err := x.send(ctx, what, http.MethodGet, path, nil, &p); err != nil {
			return nil, err
		}
		out = append(out, p.Value...)
		path = p.NextLink
	}
	return out, nil
}

// Call runs one chat.messaging operation.
func (x *Session) Call(ctx adapter.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	var out any
	var err error
	switch op {
	case "check":
		_, err = x.me(ctx)
		out = map[string]bool{"ok": true}
		if err == nil {
			_, err = x.channels(ctx)
		}
	case "channels.list":
		var cs []messaging.Channel
		cs, err = x.channels(ctx)
		out = map[string]any{"channels": cs}
	case "members.list":
		var a struct{ Channel string }
		if err = decode(args, &a); err == nil {
			var ms []messaging.Member
			ms, err = x.members(ctx, a.Channel)
			out = map[string]any{"members": ms}
		}
	case "messages.list":
		var a listArgs
		if err = decode(args, &a); err == nil {
			out, err = x.list(ctx, a)
		}
	case "message.post":
		var a postArgs
		if err = decode(args, &a); err == nil {
			if len(a.Actions) > 0 {
				out, err = x.card(ctx, a)
			} else {
				out, err = x.post(ctx, a)
			}
		}
	case "bot.install":
		out, err = x.install()
	case "channel.join":
		var a struct{ Channel string }
		if err = decode(args, &a); err == nil {
			err = x.join(ctx, a.Channel)
			out = map[string]bool{"ok": true}
		}
	case "dm.send":
		var a struct{ Member, Key, Text string }
		if err = decode(args, &a); err == nil {
			out, err = x.dm(ctx, a.Member, a.Key, a.Text)
		}
	case "message.edit":
		var a struct {
			Channel, ID, Text string
			Subject           *string
		}
		if err = decode(args, &a); err == nil {
			out, err = x.edit(ctx, a.Channel, a.ID, a.Text, a.Subject)
		}
	case "message.delete":
		var a struct{ Channel, ID string }
		if err = decode(args, &a); err == nil {
			var deleted bool
			deleted, err = x.remove(ctx, a.Channel, a.ID)
			out = map[string]bool{"deleted": deleted}
		}
	case "reaction.add", "reaction.remove":
		var a struct{ Channel, ID, Emoji string }
		if err = decode(args, &a); err == nil {
			action := "/setReaction"
			if op == "reaction.remove" {
				action = "/unsetReaction"
			}
			var p string
			if p, err = x.messagePath(a.Channel, a.ID); err == nil {
				_, err = x.send(ctx, op, http.MethodPost, p+action, map[string]string{"reactionType": messaging.EmojiOf(a.Emoji)}, nil)
			}
			out = map[string]bool{"ok": true}
		}
	case "file.upload":
		var a struct{ Channel, Name, ContentType, Data string }
		if err = decode(args, &a); err == nil {
			out, err = x.upload(ctx, a.Channel, a.Name, a.ContentType, a.Data)
		}
	default:
		return nil, connectors.Errorf(connectors.CodeNotSupported, "%s is not a chat.messaging operation", op)
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(out)
}

func decode(raw json.RawMessage, into any) error {
	if len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return connectors.Errorf(connectors.CodeInvalid, "the arguments are not valid: %v", err)
	}
	return nil
}

type gUser struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Mail        string `json:"mail"`
}

// me is the signed-in person, kept for the session.
func (x *Session) me(ctx adapter.Context) (gUser, error) {
	x.mu.Lock()
	self := x.self
	x.mu.Unlock()
	if self.ID != "" {
		return self, nil
	}
	if _, err := x.send(ctx, "reading the signed-in account", http.MethodGet, "/me", nil, &self); err != nil {
		return gUser{}, err
	}
	x.mu.Lock()
	x.self = self
	x.mu.Unlock()
	return self, nil
}

// TeamChannel reports whether an id is a team channel's (else a chat's).
func TeamChannel(id string) bool {
	return strings.HasSuffix(id, "@thread.tacv2") || strings.HasSuffix(id, "@thread.skype")
}

func (x *Session) teamPath() (string, error) {
	if x.team == "" {
		return "", connectors.Errorf(connectors.CodeInvalid, "the connection names no team: set its Team to reach team channels")
	}
	return "/teams/" + url.PathEscape(x.team), nil
}

// channelPath is where a channel's (or chat's) messages are.
func (x *Session) channelPath(channel string) (string, error) {
	if channel == "" {
		return "", connectors.Errorf(connectors.CodeInvalid, "a channel is needed")
	}
	if !TeamChannel(channel) {
		return "/chats/" + url.PathEscape(channel), nil
	}
	t, err := x.teamPath()
	if err != nil {
		return "", err
	}
	return t + "/channels/" + url.PathEscape(channel), nil
}

// SplitID is a message id's thread and Graph id: a reply's is
// <thread>_<reply>.
func SplitID(id string) (thread, msg string) {
	if t, m, ok := strings.Cut(id, "_"); ok {
		return t, m
	}
	return "", id
}

// threadOf is the Graph id of the thread a contract id names: the
// message itself, or a reply's thread.
func threadOf(id string) string {
	if t, m := SplitID(id); t != "" {
		return t
	} else {
		return m
	}
}

// messagePath is where one message is.
func (x *Session) messagePath(channel, id string) (string, error) {
	p, err := x.channelPath(channel)
	if err != nil {
		return "", err
	}
	if id == "" {
		return "", connectors.Errorf(connectors.CodeInvalid, "a message id is needed")
	}
	thread, msg := SplitID(id)
	if thread != "" {
		return p + "/messages/" + url.PathEscape(thread) + "/replies/" + url.PathEscape(msg), nil
	}
	return p + "/messages/" + url.PathEscape(msg), nil
}

type gChannel struct {
	ID             string `json:"id"`
	DisplayName    string `json:"displayName"`
	Description    string `json:"description"`
	MembershipType string `json:"membershipType"`
	IsArchived     bool   `json:"isArchived"`
}

type gMember struct {
	ID          string   `json:"id"`
	UserID      string   `json:"userId"`
	DisplayName string   `json:"displayName"`
	Email       string   `json:"email"`
	Roles       []string `json:"roles"`
}

type gChat struct {
	ID       string    `json:"id"`
	Topic    string    `json:"topic"`
	ChatType string    `json:"chatType"` // oneOnOne, group, meeting
	Members  []gMember `json:"members"`
}

func (x *Session) channels(ctx adapter.Context) ([]messaging.Channel, error) {
	out := []messaging.Channel{}
	if x.team != "" {
		t, _ := x.teamPath()
		chs, err := all[gChannel](x, ctx, "listing the team's channels", t+"/channels", 10)
		if err != nil {
			return nil, err
		}
		for _, c := range chs {
			kind := messaging.KindChannel
			if c.MembershipType == "private" || c.MembershipType == "shared" {
				kind = messaging.KindPrivate
			}
			// A team channel is posts with subjects (forge 26k-4a); chats are chat.
			out = append(out, messaging.Channel{ID: c.ID, Name: c.DisplayName, Kind: kind, Topic: c.Description, Archived: c.IsArchived, Style: messaging.StylePosts})
		}
	}
	self, err := x.me(ctx)
	if err != nil {
		return nil, err
	}
	chats, err := all[gChat](x, ctx, "listing the chats", "/me/chats?$expand=members&$top=50", 10)
	if err != nil {
		return nil, err
	}
	for _, c := range chats {
		mc := messaging.Channel{ID: c.ID, Name: c.Topic, Kind: messaging.KindGroup, Members: len(c.Members)}
		if c.ChatType == "oneOnOne" {
			mc.Kind = messaging.KindDirect
			for _, m := range c.Members {
				if m.UserID != self.ID {
					mc.Name = m.DisplayName
				}
			}
		}
		if mc.Name == "" {
			var names []string
			for _, m := range c.Members {
				if m.UserID != self.ID {
					names = append(names, m.DisplayName)
				}
			}
			mc.Name = strings.Join(names, ", ")
		}
		out = append(out, mc)
	}
	return out, nil
}

func (x *Session) members(ctx adapter.Context, channel string) ([]messaging.Member, error) {
	var p string
	if channel == "" {
		t, err := x.teamPath()
		if err != nil {
			return nil, err
		}
		p = t + "/members"
	} else {
		var err error
		if p, err = x.channelPath(channel); err != nil {
			return nil, err
		}
		p += "/members"
	}
	ms, err := all[gMember](x, ctx, "listing the members", p, 20)
	if err != nil {
		return nil, err
	}
	out := make([]messaging.Member, 0, len(ms))
	for _, m := range ms {
		id := m.UserID
		if id == "" {
			id = m.ID
		}
		out = append(out, messaging.Member{ID: id, Name: m.DisplayName, Email: m.Email})
	}
	return out, nil
}

// gMessage is a chatMessage.
type gMessage struct {
	ID                   string  `json:"id"`
	ReplyToID            string  `json:"replyToId"`
	MessageType          string  `json:"messageType"`
	CreatedDateTime      string  `json:"createdDateTime"`
	LastModifiedDateTime string  `json:"lastModifiedDateTime"`
	LastEditedDateTime   *string `json:"lastEditedDateTime"`
	DeletedDateTime      *string `json:"deletedDateTime"`
	From                 *struct {
		User *struct {
			ID          string `json:"id"`
			DisplayName string `json:"displayName"`
		} `json:"user"`
		Application *struct {
			ID          string `json:"id"`
			DisplayName string `json:"displayName"`
		} `json:"application"`
	} `json:"from"`
	Body struct {
		ContentType string `json:"contentType"`
		Content     string `json:"content"`
	} `json:"body"`
	// Subject is a channel post's title (forge 26k-4a).
	Subject     *string       `json:"subject"`
	Attachments []gAttachment `json:"attachments"`
	Mentions    []gMention    `json:"mentions"`
	Reactions   []struct {
		ReactionType    string `json:"reactionType"`
		CreatedDateTime string `json:"createdDateTime"`
		User            struct {
			User struct {
				ID string `json:"id"`
			} `json:"user"`
		} `json:"user"`
	} `json:"reactions"`
}

type gAttachment struct {
	ID          string `json:"id"`
	ContentType string `json:"contentType"`
	ContentURL  string `json:"contentUrl"`
	Name        string `json:"name"`
}

type gMention struct {
	ID          int    `json:"id"`
	MentionText string `json:"mentionText"`
	Mentioned   struct {
		User *struct {
			ID          string `json:"id"`
			DisplayName string `json:"displayName"`
		} `json:"user"`
		Application *struct {
			ID          string `json:"id"`
			DisplayName string `json:"displayName"`
		} `json:"application"`
	} `json:"mentioned"`
}

func (m gMessage) gone() bool { return m.DeletedDateTime != nil && *m.DeletedDateTime != "" }

// shown reports whether a message is one chat.messaging lists.
func (m gMessage) shown() bool {
	return !m.gone() && (m.MessageType == "" || m.MessageType == "message")
}

func (m gMessage) authorID() string {
	if m.From != nil && m.From.User != nil {
		return m.From.User.ID
	}
	if m.From != nil && m.From.Application != nil {
		return m.From.Application.ID
	}
	return ""
}

// Reaction names Graph gave before it gave Unicode.
var legacy = map[string]string{"like": "thumbsup", "heart": "heart", "laugh": "laughing", "surprised": "open_mouth", "sad": "cry", "angry": "angry"}

func reactionName(t string) string {
	if n, ok := legacy[t]; ok {
		return n
	}
	return messaging.NameOf(t)
}

// convert is a Graph message as chat.messaging carries it; thread is the
// thread a reply sits in.
func convert(m gMessage, channel, thread string) messaging.Message {
	text, key := FromTeams(m.Body.Content, m.Body.ContentType, m.Mentions)
	out := messaging.Message{ID: m.ID, Channel: channel, Key: key, Text: text, Posted: utc(m.CreatedDateTime)}
	if thread == "" && m.ReplyToID != "" && TeamChannel(channel) {
		thread = m.ReplyToID
	}
	if thread != "" {
		out.Thread = thread
		out.ID = thread + "_" + m.ID
	} else if m.Subject != nil && TeamChannel(channel) {
		out.Subject = *m.Subject
	}
	if m.LastEditedDateTime != nil && *m.LastEditedDateTime != "" {
		out.Edited = utc(*m.LastEditedDateTime)
	}
	out.Author.ID = m.authorID()
	if m.From != nil && m.From.User != nil {
		out.Author.Name = m.From.User.DisplayName
	} else if m.From != nil && m.From.Application != nil {
		out.Author.Name, out.Author.Bot = m.From.Application.DisplayName, true
	}
	for _, mn := range m.Mentions {
		if mn.Mentioned.User != nil {
			out.Mentions = append(out.Mentions, mn.Mentioned.User.ID)
		}
	}
	for _, a := range m.Attachments {
		if a.ContentType == "reference" {
			out.Files = append(out.Files, messaging.File{ID: strings.ToLower(a.ID), Name: a.Name, URL: a.ContentURL})
		}
	}
	byEmoji := map[string]*messaging.Reaction{}
	var order []string
	for _, r := range m.Reactions {
		name := reactionName(r.ReactionType)
		mr := byEmoji[name]
		if mr == nil {
			mr = &messaging.Reaction{Emoji: name}
			byEmoji[name] = mr
			order = append(order, name)
		}
		mr.Count++
		mr.Users = append(mr.Users, r.User.User.ID)
	}
	for _, n := range order {
		out.Reactions = append(out.Reactions, *byEmoji[n])
	}
	return out
}

// utc is a Graph time as RFC 3339 in UTC.
func utc(s string) string {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return s
	}
	return t.UTC().Format(time.RFC3339Nano)
}

type listArgs struct {
	Channel string `json:"channel"`
	Thread  string `json:"thread"`
	Since   string `json:"since"`
	Limit   int    `json:"limit"`
}

// before reports whether Graph id a is older than b: Teams message ids
// are the milliseconds they were made at.
func before(a, b string) bool {
	x, err1 := strconv.ParseInt(a, 10, 64)
	y, err2 := strconv.ParseInt(b, 10, 64)
	if err1 != nil || err2 != nil {
		return a < b
	}
	return x < y
}

// read reads a channel's top-level messages (or a thread's replies, or a
// chat's messages), newest first in Graph, until oldest (a Graph id,
// inclusive) or limit messages when oldest is ""; the shown ones are
// given oldest first.
func (x *Session) read(ctx adapter.Context, channel, thread, oldest string, limit int) ([]gMessage, error) {
	p, err := x.channelPath(channel)
	if err != nil {
		return nil, err
	}
	if thread != "" {
		if !TeamChannel(channel) {
			return nil, connectors.Errorf(connectors.CodeInvalid, "a Teams chat has no threads")
		}
		p += "/messages/" + url.PathEscape(threadOf(thread)) + "/replies?$top=50"
	} else {
		p += "/messages?$top=50"
	}
	var got []gMessage
	for pages := 0; p != "" && pages < 10; pages++ {
		var pg page[gMessage]
		if _, err := x.send(ctx, "listing messages", http.MethodGet, p, nil, &pg); err != nil {
			return nil, err
		}
		done := false
		for _, m := range pg.Value {
			if oldest != "" && before(m.ID, oldest) {
				done = true
				continue
			}
			got = append(got, m)
		}
		if done || (oldest == "" && len(got) >= limit) {
			break
		}
		p = pg.NextLink
	}
	sort.SliceStable(got, func(i, j int) bool { return before(got[i].ID, got[j].ID) })
	var out []gMessage
	for _, m := range got {
		if m.shown() {
			out = append(out, m)
		}
	}
	if oldest == "" && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}

func (x *Session) list(ctx adapter.Context, a listArgs) (any, error) {
	if a.Channel == "" {
		return nil, connectors.Errorf(connectors.CodeInvalid, "messages.list needs a channel")
	}
	limit := a.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	now := x.o.now()
	conv := func(ms []gMessage) []messaging.Message {
		out := make([]messaging.Message, 0, len(ms))
		for _, m := range ms {
			out = append(out, x.mentioning(m, convert(m, a.Channel, a.Thread)))
		}
		return out
	}
	if a.Since == "" {
		ms, err := x.read(ctx, a.Channel, a.Thread, "", limit)
		if err != nil {
			return nil, err
		}
		msgs := conv(ms)
		oldest := ""
		if len(ms) > 0 {
			oldest = ms[0].ID
		}
		return map[string]any{"messages": msgs, "cursor": messaging.NewDigestCursor(now, oldest, msgs)}, nil
	}
	c, err := messaging.ParseDigestCursor(a.Since, now, CursorAge)
	if err != nil {
		return nil, err
	}
	ms, err := x.read(ctx, a.Channel, a.Thread, c.Oldest, limit)
	if err != nil {
		return nil, err
	}
	if len(ms) > 200 {
		ms = ms[len(ms)-200:]
	}
	msgs := conv(ms)
	changed, deleted := c.Changes(msgs)
	if changed == nil {
		changed = []messaging.Message{}
	}
	oldest := c.Oldest
	if len(ms) > 0 && before(oldest, ms[0].ID) {
		oldest = ms[0].ID
	}
	return map[string]any{"messages": changed, "deleted": deleted, "cursor": messaging.NewDigestCursor(now, oldest, msgs)}, nil
}

type postArgs struct {
	Channel string   `json:"channel"`
	Key     string   `json:"key"`
	Text    string   `json:"text"`
	Thread  string   `json:"thread"`
	Files   []string `json:"files"`
	// Actions are buttons: the post is the bot's Adaptive Card (26j-3d).
	Actions []messaging.Action `json:"actions"`
	// Subject is a channel post's title (forge 26k-4a).
	Subject string `json:"subject"`
}

// mine finds the account's own message carrying key among the latest
// messages of a channel, thread or chat.
func (x *Session) mine(ctx adapter.Context, channel, thread, key string) (*gMessage, error) {
	self, err := x.me(ctx)
	if err != nil {
		return nil, err
	}
	ms, err := x.read(ctx, channel, thread, "", 50)
	if err != nil {
		return nil, err
	}
	for i := len(ms) - 1; i >= 0; i-- {
		m := ms[i]
		if m.authorID() != self.ID {
			continue
		}
		if _, k := FromTeams(m.Body.Content, m.Body.ContentType, nil); k == key {
			return &m, nil
		}
	}
	return nil, nil
}

// names are the display names of the members a text may mention.
func (x *Session) names(ctx adapter.Context, channel, text string) map[string]string {
	if !ourMention.MatchString(text) {
		return nil
	}
	ms, err := x.members(ctx, channel)
	if err != nil {
		return nil
	}
	out := map[string]string{}
	for _, m := range ms {
		out[m.ID] = m.Name
	}
	return out
}

func (x *Session) post(ctx adapter.Context, a postArgs) (any, error) {
	if a.Channel == "" || a.Key == "" {
		return nil, connectors.Errorf(connectors.CodeInvalid, "message.post needs a channel and a key")
	}
	p, err := x.channelPath(a.Channel)
	if err != nil {
		return nil, err
	}
	thread := ""
	if a.Thread != "" {
		if !TeamChannel(a.Channel) {
			return nil, connectors.Errorf(connectors.CodeInvalid, "a Teams chat has no threads")
		}
		thread = threadOf(a.Thread)
	}
	found, err := x.mine(ctx, a.Channel, thread, a.Key)
	if err != nil {
		return nil, err
	}
	if found != nil {
		return convert(*found, a.Channel, thread), nil
	}
	content, mentions := ToTeams(a.Text, x.names(ctx, a.Channel, a.Text))
	var atts []gAttachment
	for _, id := range a.Files {
		att, err := x.attachment(ctx, a.Channel, id)
		if err != nil {
			return nil, err
		}
		atts = append(atts, att)
		content += `<attachment id="` + att.ID + `"></attachment>`
	}
	body := map[string]any{"body": map[string]string{"contentType": "html", "content": content + keySpan(a.Key)}}
	if s := strings.TrimSpace(a.Subject); s != "" && thread == "" && TeamChannel(a.Channel) {
		body["subject"] = s
	}
	if len(mentions) > 0 {
		body["mentions"] = mentions
	}
	if len(atts) > 0 {
		body["attachments"] = atts
	}
	path := p + "/messages"
	if thread != "" {
		path += "/" + url.PathEscape(thread) + "/replies"
	}
	var m gMessage
	if _, err := x.send(ctx, "message.post", http.MethodPost, path, body, &m); err != nil {
		return nil, err
	}
	return convert(m, a.Channel, thread), nil
}

func (x *Session) get(ctx adapter.Context, channel, id string) (gMessage, error) {
	p, err := x.messagePath(channel, id)
	if err != nil {
		return gMessage{}, err
	}
	var m gMessage
	_, err = x.send(ctx, "reading a message", http.MethodGet, p, nil, &m)
	return m, err
}

func (x *Session) edit(ctx adapter.Context, channel, id, text string, subject *string) (any, error) {
	m, err := x.get(ctx, channel, id)
	if err != nil {
		return nil, err
	}
	if m.gone() {
		return nil, connectors.Errorf(connectors.CodeNotFound, "message.edit: the message was deleted")
	}
	if err := x.own(ctx, m, "message.edit"); err != nil {
		return nil, err
	}
	_, key := FromTeams(m.Body.Content, m.Body.ContentType, nil)
	content, mentions := ToTeams(text, x.names(ctx, channel, text))
	for _, a := range m.Attachments {
		content += `<attachment id="` + a.ID + `"></attachment>`
	}
	if key != "" {
		content += keySpan(key)
	}
	body := map[string]any{"body": map[string]string{"contentType": "html", "content": content}}
	if thread, _ := SplitID(id); subject != nil && thread == "" && TeamChannel(channel) {
		if strings.TrimSpace(*subject) == "" {
			return nil, connectors.Errorf(connectors.CodeInvalid, "message.edit: a post's subject cannot be empty")
		}
		body["subject"] = strings.TrimSpace(*subject)
	}
	if len(mentions) > 0 {
		body["mentions"] = mentions
	}
	if len(m.Attachments) > 0 {
		body["attachments"] = m.Attachments
	}
	p, _ := x.messagePath(channel, id)
	if _, err := x.send(ctx, "message.edit", http.MethodPatch, p, body, nil); err != nil {
		return nil, err
	}
	if m, err = x.get(ctx, channel, id); err != nil {
		return nil, err
	}
	thread, _ := SplitID(id)
	return convert(m, channel, thread), nil
}

// own refuses a message someone else posted: Graph answers that with
// 403, which is not the connection's sign-in failing.
func (x *Session) own(ctx adapter.Context, m gMessage, op string) error {
	self, err := x.me(ctx)
	if err != nil {
		return err
	}
	if m.authorID() != self.ID {
		return connectors.Errorf(connectors.CodeInvalid, "%s: only the account's own messages can be changed", op)
	}
	return nil
}

// remove soft-deletes a message: false when it was gone already.
func (x *Session) remove(ctx adapter.Context, channel, id string) (bool, error) {
	m, err := x.get(ctx, channel, id)
	if codeOf(err) == connectors.CodeNotFound {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if m.gone() {
		return false, nil
	}
	if err := x.own(ctx, m, "message.delete"); err != nil {
		return false, err
	}
	p, _ := x.messagePath(channel, id)
	if _, err := x.send(ctx, "message.delete", http.MethodPost, p+"/softDelete", nil, nil); err != nil {
		if codeOf(err) == connectors.CodeNotFound {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// gItem is a driveItem.
type gItem struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	WebURL string `json:"webUrl"`
	ETag   string `json:"eTag"`
	File   *struct {
		MimeType string `json:"mimeType"`
	} `json:"file"`
	ParentReference struct {
		DriveID string `json:"driveId"`
	} `json:"parentReference"`
}

// guid is the upload's GUID Teams attaches it by, from its eTag
// ("{GUID},n").
func (i gItem) guid() string {
	e := strings.Trim(i.ETag, `"`)
	e, _, _ = strings.Cut(e, ",")
	return strings.ToLower(strings.Trim(e, "{}"))
}

// folder is where a channel's (or chat's) uploads go: the drive item path
// to put a file under.
func (x *Session) folder(ctx adapter.Context, channel string) (string, error) {
	if !TeamChannel(channel) {
		return "/me/drive/root:/" + url.PathEscape(ChatFilesFolder), nil
	}
	p, err := x.channelPath(channel)
	if err != nil {
		return "", err
	}
	var f gItem
	if _, err := x.send(ctx, "finding the channel's files folder", http.MethodGet, p+"/filesFolder", nil, &f); err != nil {
		return "", err
	}
	return "/drives/" + url.PathEscape(f.ParentReference.DriveID) + "/items/" + url.PathEscape(f.ID), nil
}

func (x *Session) upload(ctx adapter.Context, channel, name, contentType, data string) (any, error) {
	body, err := base64.StdEncoding.DecodeString(data)
	if err != nil || name == "" || len(body) == 0 || strings.ContainsAny(name, `/\:`) {
		return nil, connectors.Errorf(connectors.CodeInvalid, "file.upload needs a plain file name and base64 content")
	}
	dir, err := x.folder(ctx, channel)
	if err != nil {
		return nil, err
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	var it gItem
	if _, err := x.send(ctx, "file.upload", http.MethodPut, dir+":/"+url.PathEscape(name)+":/content", rawBody{body, contentType}, &it); err != nil {
		return nil, err
	}
	f := messaging.File{ID: it.guid(), Name: it.Name, Size: it.Size, ContentType: contentType, URL: it.WebURL}
	if it.File != nil && it.File.MimeType != "" {
		f.ContentType = it.File.MimeType
	}
	return f, nil
}

// attachment finds an upload by its GUID among the latest files of the
// channel's (or chat's) folder.
func (x *Session) attachment(ctx adapter.Context, channel, id string) (gAttachment, error) {
	dir, err := x.folder(ctx, channel)
	if err != nil {
		return gAttachment{}, err
	}
	children := dir + "/children"
	if strings.Contains(dir, ":/") {
		children = dir + ":/children"
	}
	items, err := all[gItem](x, ctx, "finding an upload", children+"?$orderby=lastModifiedDateTime%20desc&$top=200", 1)
	if err != nil {
		return gAttachment{}, err
	}
	for _, it := range items {
		if it.guid() == strings.ToLower(id) {
			return gAttachment{ID: it.guid(), ContentType: "reference", ContentURL: it.WebURL, Name: it.Name}, nil
		}
	}
	return gAttachment{}, connectors.Errorf(connectors.CodeNotFound, "message.post: no upload %s in the channel's files", id)
}
