package supportchat

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"maps"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	formspublic "github.com/SgtFlame/foundation/backend/features/forms/public"
	"github.com/SgtFlame/foundation/backend/features/identity/guest/home"
	"github.com/SgtFlame/foundation/backend/features/identity/limits"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
	"github.com/nats-io/nats.go/jetstream"
)

//go:embed static/*
var files embed.FS

var (
	window = template.Must(template.ParseFS(files, "static/window.html"))
	button = func() string { b, _ := files.ReadFile("static/chat.js"); return string(b) }()
)

// KeyHeader carries the browser's key. It never goes in an address, which
// logs and histories keep.
const KeyHeader = "X-Chat-Key"

// Server serves the chats.
type Server struct {
	Deps func() Deps

	mu    sync.Mutex
	open  map[string]int    // the streams this process holds, by visitor and by chat
	desks map[string]deskAt // who is there, by chat
}

// Register adds the public routes to router (outside /api/v1: no session).
func Register(router gin.IRouter, deps func() Deps) {
	s := &Server{Deps: deps, open: map[string]int{}, desks: map[string]deskAt{}}
	router.GET(Path+":tenant/:chat", s.window)
	router.GET(Path+":tenant/:chat/chat.js", s.button)
	router.POST(Path+":tenant/:chat/say", s.say)
	router.POST(Path+":tenant/:chat/here", s.here)
	router.POST(Path+":tenant/:chat/end", s.end)
	router.POST(Path+":tenant/:chat/rate", s.rate)
	router.GET(Path+":tenant/:chat/file/:entry/:file", s.file)
	router.GET(Path+":tenant/:chat/live", s.live)
}

func (s *Server) find(c *gin.Context, d Deps) (chat, bool) {
	tenant, err := strconv.ParseUint(c.Param("tenant"), 10, 64)
	if err != nil {
		return chat{}, false
	}
	return find(c.Request.Context(), d, tenant, c.Param("chat"))
}

func randomText(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// button is chat.js, the one line a business puts on its site.
func (s *Server) button(c *gin.Context) {
	ch, ok := s.find(c, s.Deps())
	c.Header("Content-Type", "text/javascript; charset=utf-8")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cross-Origin-Resource-Policy", "cross-origin")
	if !ok {
		c.Header("Cache-Control", "no-store")
		c.String(http.StatusNotFound, "/* this chat does not exist or is turned off */\n")
		return
	}
	scheme := "https"
	if c.Request.TLS == nil && !strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https") {
		scheme = "http"
	}
	back, front := ch.colours()
	conf, _ := json.Marshal(map[string]string{"origin": scheme + "://" + c.Request.Host, "path": fmt.Sprintf("%s%d/%s", Path, ch.tenant, ch.ID), "title": ch.title(), "back": back, "front": front})
	c.Header("Cache-Control", "public, max-age=300")
	c.String(http.StatusOK, strings.Replace(button, "/*conf*/null", string(conf), 1))
}

type windowView struct {
	Nonce, Title, Greeting, Ask string
	Offer                       string
	Back, Front                 template.CSS
	Text, Files                 int
	File                        int64
	Ended                       bool
	Desk                        desk
}

// window is the page in the frame.
func (s *Server) window(c *gin.Context) {
	d := s.Deps()
	ch, ok := s.find(c, d)
	back, front := ch.colours()
	l := d.Limits.withDefaults()
	v := windowView{Nonce: randomText(16), Title: ch.title(), Greeting: strings.TrimSpace(ch.Greeting), Ask: ch.Ask, Back: template.CSS(back), Front: template.CSS(front), Text: l.Text, Files: l.Files, File: l.File, Ended: !ok}
	status, frame := http.StatusOK, ch.ancestors()
	if ok {
		v.Desk = s.deskOf(c.Request.Context(), d, ch)
		if d.Offer != nil {
			v.Offer = d.Offer(c.Request.Context(), ch.tenant)
		}
	} else {
		status, frame = http.StatusNotFound, "'self'"
	}
	var page bytes.Buffer
	if err := window.Execute(&page, v); err != nil {
		log.Error(c.Request.Context(), err, "cannot draw a chat's window")
		c.Status(http.StatusInternalServerError)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("X-Robots-Tag", "noindex")
	c.Header("Content-Security-Policy", "default-src 'none'; style-src 'nonce-"+v.Nonce+"'; script-src 'nonce-"+v.Nonce+"'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors "+frame)
	c.Data(status, "text/html; charset=utf-8", page.Bytes())
}

func fail(c *gin.Context, status int, code, message string) {
	c.Header("Cache-Control", "no-store")
	c.AbortWithStatusJSON(status, gin.H{"errorCode": code, "message": message})
}

var (
	messageID = regexp.MustCompile(`^[A-Za-z0-9-]{8,40}$`)
	address   = regexp.MustCompile(`^[^@\s<>"']{1,64}@[^@\s<>"']+\.[^@\s<>"']+$`)
)

func goodAddress(s string) bool { return len(s) <= 200 && address.MatchString(s) }

func cut(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		s = string(r[:n])
	}
	return s
}

// pageOf is the page a visitor wrote from: its address without what follows
// the path, which may hold something private, and only on a site the chat
// is for.
func (c chat) pageOf(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || len(raw) > 2000 || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return ""
	}
	host := strings.ToLower(u.Host)
	for _, a := range strings.Fields(c.ancestors())[1:] {
		_, a, _ = strings.Cut(a, "://")
		if host == a || strings.HasPrefix(a, "*.") && strings.HasSuffix(host, a[1:]) {
			return u.Scheme + "://" + host + u.EscapedPath()
		}
	}
	return ""
}

// say takes one message: it starts a conversation or goes on with one.
func (s *Server) say(c *gin.Context) {
	d := s.Deps()
	l := d.Limits.withDefaults()
	ctx := c.Request.Context()
	if rest.FromElsewhere(c.Request) { // the window alone writes here
		fail(c, http.StatusForbidden, "not_the_window", "write in the chat's own window")
		return
	}
	ch, ok := s.find(c, d)
	if !ok {
		fail(c, http.StatusGone, "ended", "this chat has ended")
		return
	}
	key := c.GetHeader(KeyHeader)
	m, files, read := s.message(c, l)
	if c.Request.MultipartForm != nil {
		defer func() { _ = c.Request.MultipartForm.RemoveAll() }()
	}
	if !visitorKey.MatchString(key) || !read || !messageID.MatchString(m.ID) {
		fail(c, http.StatusBadRequest, "bad_request", "the message could not be read")
		return
	}
	m.Text, m.Name, m.Email = strings.TrimSpace(m.Text), cut(m.Name, 100), strings.ToLower(strings.TrimSpace(m.Email))
	if m.Text == "" { // a file alone is named by its message
		var names []string
		for _, f := range files {
			names = append(names, cut(f.Filename, 255))
		}
		m.Text = strings.Join(names, ", ")
	}
	switch {
	case m.Text == "":
		fail(c, http.StatusUnprocessableEntity, "empty", "write a message")
		return
	case len([]rune(m.Text)) > l.Text:
		fail(c, http.StatusUnprocessableEntity, "too_long", fmt.Sprintf("a message holds at most %d characters", l.Text))
		return
	case m.Email != "" && !goodAddress(m.Email):
		fail(c, http.StatusUnprocessableEntity, "bad_email", "this is not an email address")
		return
	}
	who := visitorOf(c, ch.tenant)
	if !s.allow(c, d, ch, "say."+who, l.Says/60, l.Says) {
		return
	}
	visit := visitOf(ch, key)
	had, err := conversations(ctx, d, ch, visit)
	if err != nil {
		s.trouble(c, err, "a visitor's conversations could not be read")
		return
	}
	n, taken := len(had), "web-"+visit[:24]+"-"+m.ID
	delivery := map[string]any{"channel": "web", "key": taken}
	if n > 0 {
		last := had[n-1]
		if last.Spam {
			fail(c, http.StatusGone, "ended", "this chat has ended")
			return
		}
		args := map[string]any{"body": m.Text, "visit": visit, "delivery": delivery}
		var refs []records.FileRef
		if len(files) > 0 {
			for range files {
				if !s.allow(c, d, ch, "file."+who, l.FileCount/600, l.FileCount) {
					return
				}
			}
			if refs, err = keep(ctx, d, ch, l, files); err != nil {
				var bad refusal
				if errors.As(err, &bad) {
					fail(c, http.StatusUnprocessableEntity, "bad_file", bad.Error())
				} else {
					s.trouble(c, err, "a visitor's file could not be kept")
				}
				return
			}
			args["files"] = refs
		}
		r := send(ctx, d, ch, "ticket.receive", last.ID, args)
		if r.Common.Code >= 300 { // refused, or there already
			drop(ctx, d, ch, refs)
		}
		if s.took(c, r) {
			return
		}
		if !refused(r, "ticket_closed") {
			s.trouble(c, errors.New(r.Common.Message), "a visitor's message was refused")
			return
		}
	}
	// a new conversation
	switch {
	case len(files) > 0:
		fail(c, http.StatusConflict, "not_started", "write a message first, then send a file")
		return
	case ch.Ask == "must" && (m.Name == "" || m.Email == ""):
		fail(c, http.StatusUnprocessableEntity, "who", "say your name and your email address first")
		return
	case !s.allow(c, d, ch, "start."+who, l.Starts/600, l.Starts), !s.challenged(c, d, ch, m, l):
		return
	}
	if m.Name == "" && m.Email == "" {
		m.Name = "A visitor"
	}
	id := ticketID(visit, n+1)
	args := map[string]any{"body": m.Text, "name": m.Name, "email": m.Email, "channel": "web", "chat": ch.ID, "visit": visit, "delivery": delivery}
	if ch.Team != "" {
		args["team"] = ch.Team
	}
	if page := ch.pageOf(m.Page); page != "" {
		title := cut(m.Title, 200)
		if title == "" {
			title = page
		}
		args["source"] = map[string]any{"link": page, "title": title, "kind": "website"}
	}
	r := send(ctx, d, ch, "ticket.open", id, args)
	if s.took(c, r) {
		return
	}
	// two at once: the other opened it
	if r = send(ctx, d, ch, "ticket.receive", id, map[string]any{"body": m.Text, "visit": visit, "delivery": delivery}); s.took(c, r) {
		return
	}
	s.trouble(c, errors.New(r.Common.Message), "a visitor's conversation could not be opened")
}

// took answers a message that is on its ticket, now or already.
func (s *Server) took(c *gin.Context, r bus.Result) bool {
	if r.Common.Code >= 300 && !refused(r, "already_received") {
		return false
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"ok": true})
	return true
}

func (s *Server) trouble(c *gin.Context, err error, what string) {
	if c.Request.Context().Err() == nil {
		log.Error(c.Request.Context(), err, "a website chat: %s", what)
	}
	c.Header("Retry-After", "10")
	fail(c, http.StatusServiceUnavailable, "unavailable", "that did not arrive; try again in a moment")
}

// visitorOf tells one visitor of a tenant's chats from another without
// keeping their address.
func visitorOf(c *gin.Context, tenant uint64) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("chat|%d|%s", tenant, rest.Visitor(c))))
	return hex.EncodeToString(sum[:12])
}

func bucketOf(ctx context.Context, d Deps, tenant uint64, name, about string, ttl time.Duration) (jetstream.KeyValue, error) {
	js, err := d.JetStream(ctx, tenant)
	if err != nil {
		return nil, err
	}
	bucket := fmt.Sprintf("supportchat_%s_%d", name, tenant)
	kv, err := js.KeyValue(ctx, bucket)
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		kv, err = js.CreateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: bucket, History: 1, TTL: ttl, Description: about}))
		if errors.Is(err, jetstream.ErrBucketExists) {
			kv, err = js.KeyValue(ctx, bucket)
		}
	}
	return kv, err
}

func rates(ctx context.Context, d Deps, tenant uint64) (jetstream.KeyValue, error) {
	return bucketOf(ctx, d, tenant, "rates", "Website chats' rate limits", 20*time.Minute)
}

// allow takes one of a bucket's tokens, shared by every process, or answers
// that it is too much. Without the limits nothing is taken in.
func (s *Server) allow(c *gin.Context, d Deps, ch chat, id string, rate, burst float64) bool {
	ctx := c.Request.Context()
	kv, err := rates(ctx, d, ch.tenant)
	if err != nil {
		s.trouble(c, err, "a chat's limits could not be read")
		return false
	}
	ok, wait, err := limits.Take(ctx, kv, id, rate, burst, d.now())
	if err != nil {
		s.trouble(c, err, "a chat's limits could not be read")
		return false
	}
	if !ok {
		c.Header("Retry-After", strconv.Itoa(max(1, int(math.Ceil(wait.Seconds())))))
		fail(c, http.StatusTooManyRequests, "too_many", "that was a lot at once; wait a minute and send it again")
	}
	return ok
}

// challenged takes one of the chat's own tokens for a new conversation.
// While they run low somebody is flooding it, and every browser first works
// something out (formspublic.Solves); one that did gets in even when there
// are none left, so that customers still do.
func (s *Server) challenged(c *gin.Context, d Deps, ch chat, m said, l Limits) bool {
	ctx := c.Request.Context()
	kv, err := rates(ctx, d, ch.tenant)
	if err != nil {
		s.trouble(c, err, "a chat's limits could not be read")
		return false
	}
	id, rate := "chat."+ch.ID, l.ChatStarts/60
	tokens, err := limits.Level(ctx, kv, id, rate, l.ChatStarts, d.now())
	if err != nil {
		s.trouble(c, err, "a chat's limits could not be read")
		return false
	}
	if diff := formspublic.DifficultyFor(tokens, l.ChatStarts); diff > 0 && !s.solved(ctx, d, ch, m, diff) {
		stamp, err := stampOf(ctx, d, ch, diff)
		if err != nil {
			s.trouble(c, err, "a chat's challenge could not be made")
			return false
		}
		c.Header("Cache-Control", "no-store")
		c.AbortWithStatusJSON(http.StatusPreconditionRequired, gin.H{"errorCode": "challenge", "message": "one moment", "stamp": stamp, "difficulty": diff})
		return false
	}
	_, _, _ = limits.Take(ctx, kv, id, rate, l.ChatStarts, d.now())
	return true
}

// signing is the tenant's key for challenges, made once.
func signing(ctx context.Context, d Deps, tenant uint64) ([]byte, error) {
	kv, err := bucketOf(ctx, d, tenant, "keys", "Website chats' signing key", 0)
	if err != nil {
		return nil, err
	}
	if e, err := kv.Get(ctx, "signing"); err == nil {
		return e.Value(), nil
	} else if !errors.Is(err, jetstream.ErrKeyNotFound) {
		return nil, err
	}
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return nil, err
	}
	if _, err := kv.Create(ctx, "signing", k); err != nil && !errors.Is(err, jetstream.ErrKeyExists) {
		return nil, err
	}
	e, err := kv.Get(ctx, "signing")
	if err != nil {
		return nil, err
	}
	return e.Value(), nil
}

func sign(k []byte, chat, body string) string {
	h := hmac.New(sha256.New, k)
	h.Write([]byte("chat-stamp|" + chat + "|" + body))
	return hex.EncodeToString(h.Sum(nil))
}

// stampOf is "<difficulty>.<until>.<nonce>.<mac>".
func stampOf(ctx context.Context, d Deps, ch chat, diff int) (string, error) {
	k, err := signing(ctx, d, ch.tenant)
	if err != nil {
		return "", err
	}
	body := fmt.Sprintf("%d.%d.%s", diff, d.now().Add(10*time.Minute).Unix(), randomText(12))
	return body + "." + sign(k, ch.ID, body), nil
}

// solved reports whether a message carries a stamp of ours for this chat,
// used once, and a solution as hard as is asked now.
func (s *Server) solved(ctx context.Context, d Deps, ch chat, m said, diff int) bool {
	parts := strings.Split(m.Stamp, ".")
	if len(parts) != 4 {
		return false
	}
	k, err := signing(ctx, d, ch.tenant)
	if err != nil || !hmac.Equal([]byte(sign(k, ch.ID, strings.Join(parts[:3], "."))), []byte(parts[3])) {
		return false
	}
	given, _ := strconv.Atoi(parts[0])
	until, _ := strconv.ParseInt(parts[1], 10, 64)
	// a little harder meanwhile is let through: it was asked for this one
	if given < diff-2 || d.now().Unix() > until || !formspublic.Solves(m.Stamp, given, m.Solution) {
		return false
	}
	used, err := bucketOf(ctx, d, ch.tenant, "stamps", "Website chats' challenges already solved", 15*time.Minute)
	if err != nil {
		return false
	}
	_, err = used.Create(ctx, parts[2], []byte("1"))
	return err == nil
}

// hold counts a stream in this process, or refuses it.
func (s *Server) hold(id string, most int) (func(), bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.open[id] >= most {
		return nil, false
	}
	s.open[id]++
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.open[id]--; s.open[id] <= 0 {
			delete(s.open, id)
		}
	}, true
}

// live streams the visitor's conversation, one JSON object a line: what it
// holds now, and again whenever that changes. An empty line says that the
// stream is there.
func (s *Server) live(c *gin.Context) {
	d := s.Deps()
	l := d.Limits.withDefaults()
	if rest.FromElsewhere(c.Request) {
		fail(c, http.StatusForbidden, "not_the_window", "read this in the chat's own window")
		return
	}
	ch, ok := s.find(c, d)
	if !ok {
		fail(c, http.StatusGone, "ended", "this chat has ended")
		return
	}
	key := c.GetHeader(KeyHeader)
	if !visitorKey.MatchString(key) {
		fail(c, http.StatusBadRequest, "bad_request", "this window has no key")
		return
	}
	for id, most := range map[string]int{"visitor." + visitorOf(c, ch.tenant): l.Streams, fmt.Sprintf("chat.%d.%s", ch.tenant, ch.ID): l.AllStreams} {
		drop, ok := s.hold(id, most)
		if !ok {
			c.Header("Retry-After", "30")
			fail(c, http.StatusTooManyRequests, "too_many", "this chat is open in many windows")
			return
		}
		defer drop()
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), l.Longest)
	defer cancel()
	c.Header("Content-Type", "application/x-ndjson; charset=utf-8")
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)
	c.Writer.Flush()
	write := func(line []byte) bool {
		if _, err := c.Writer.Write(append(line, '\n')); err != nil {
			return false
		}
		c.Writer.Flush()
		return true
	}
	news := s.follow(ctx, d, ch, visitOf(ch, key))
	beat := time.NewTicker(l.Beat)
	defer beat.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-beat.C:
			if !write(nil) {
				return
			}
		case line, more := <-news:
			if !more || !write(line) {
				return
			}
		}
	}
}

// listed are records.list's records, which it gives by key; the first of
// two of the same moment stays first.
func listed[T any](v any) []T {
	var by map[string]T
	into(v, &by)
	out := make([]T, 0, len(by))
	for _, k := range slices.Sorted(maps.Keys(by)) {
		out = append(out, by[k])
	}
	return out
}

// line is what a window is told: the conversation, whether somebody is
// there, who writes a reply, and whether the visitor can be reached by email.
type line struct {
	Messages []message `json:"messages"`
	desk
	Writing string `json:"writing,omitempty"`
	Known   bool   `json:"known,omitempty"`
	// Open says that they may end the last conversation, Solved that it has
	// ended, Ask that they are asked how it went, and Rated what they said.
	Open   bool   `json:"open,omitempty"`
	Solved bool   `json:"solved,omitempty"`
	Ask    bool   `json:"ask,omitempty"`
	Rated  string `json:"rated,omitempty"`
}

// follow gives what a visitor may read each time it changes, until ctx
// ends or the chat is turned off.
func (s *Server) follow(ctx context.Context, d Deps, ch chat, visit string) <-chan []byte {
	args := as(ctx, ch.tenant)
	out := make(chan []byte, 1)
	var (
		mu       sync.Mutex
		tickets  []ticket
		entries  []entry
		on       = true
		failed   bool
		read     bool // the entries of the tickets followed now have come
		followed string
		who      = s.deskOf(ctx, d, ch)
		writer   string             // who of the desk writes a reply
		current  string             // the ticket the visitor is present in
		stop     context.CancelFunc = func() {}
		leave    context.CancelFunc = func() {}
		wake                        = make(chan struct{}, 1)
	)
	changed := func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	with := func(fn func()) { mu.Lock(); fn(); mu.Unlock(); changed() }
	names, naming := map[string]string{}, sync.Mutex{}
	name := func(user string) string {
		naming.Lock()
		defer naming.Unlock()
		if n, ok := names[user]; ok {
			return n
		}
		id, _ := strconv.ParseUint(user, 10, 64)
		n := ""
		if d.Name != nil && id != 0 {
			// a stranger is told the first name, no more
			if f := strings.Fields(d.Name(ctx, ch.tenant, id)); len(f) > 0 {
				n = f[0]
			}
		}
		names[user] = n
		return n
	}
	home.Follow(d.Subscriptions, args, "records.get", quote(map[string]any{"entity": entityChat, "id": ch.ID}), func(v any, ok bool) {
		var now chat
		with(func() { failed = failed || !ok; on = ok && into(v, &now) && now.Active })
	})
	home.Follow(d.Subscriptions, args, "records.list", quote(map[string]any{"entity": entityTicket, "where": map[string]any{"visit": visit}}), func(v any, ok bool) {
		now := listed[ticket](v)
		with(func() {
			tickets, failed = now, failed || !ok
			on, since := "", time.Time{} // the last conversation
			for _, t := range now {
				if !t.Spam && !t.CreatedAt.Before(since) {
					on, since = t.ID, t.CreatedAt
				}
			}
			if on != current {
				current, writer = on, ""
				leave()
				if on != "" {
					inner, cancel := context.WithCancel(ctx)
					leave = cancel
					go present(inner, d, ch, on)
					writes(inner, d, ch, on, name, func(w string) {
						with(func() {
							if current == on {
								writer = w
							}
						})
					})
				}
			}
			ids := []string{}
			for _, t := range now {
				ids = append(ids, t.ID)
				if t.MergedInto != "" {
					ids = append(ids, t.MergedInto)
				}
			}
			if is := strings.Join(ids, " "); is != followed || len(ids) == 0 {
				followed, read = is, len(ids) == 0
				stop()
				if len(ids) == 0 {
					entries = nil
					return
				}
				inner, cancel := context.WithCancel(ctx)
				stop = cancel
				home.Follow(d.Subscriptions, as(inner, ch.tenant), "records.list", quote(map[string]any{"entity": entityEntry, "filter": map[string]any{"field": "ticket", "op": "in", "value": ids}}), func(v any, ok bool) {
					if inner.Err() != nil {
						return
					}
					now := listed[entry](v)
					with(func() {
						if followed == is {
							entries, read, failed = now, true, failed || !ok
						}
					})
				})
			}
		})
	})
	go func() {
		defer close(out)
		look := time.NewTicker(d.Limits.withDefaults().Desk)
		defer look.Stop()
		last := ""
		for {
			select {
			case <-ctx.Done():
				return
			case <-wake:
			case <-look.C:
				now := s.deskOf(ctx, d, ch)
				mu.Lock()
				who = now
				mu.Unlock()
			}
			mu.Lock()
			gone, ready := failed || !on, read
			var said []message
			if ready {
				said = view(tickets, entries, visit, name)
			}
			now := line{Messages: said, desk: who, Writing: writer, Known: slices.ContainsFunc(tickets, func(t ticket) bool { return t.Email != "" })}
			for _, t := range tickets {
				if t.ID == current && t.MergedInto == "" {
					now.Solved, now.Ask, now.Rated = t.Status == "solved" || t.Status == "closed", t.asked(who.asks), t.Rating
					now.Open = !now.Solved
				}
			}
			mu.Unlock()
			line := quote(now)
			if gone {
				line = quote(map[string]any{"ended": true})
			} else if !ready {
				continue
			}
			if string(line) != last {
				last = string(line)
				select {
				case out <- line:
				case <-ctx.Done():
					return
				}
			}
			if gone {
				return
			}
		}
	}()
	return out
}
