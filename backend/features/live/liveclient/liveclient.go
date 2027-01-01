// Package liveclient talks to a running serve from Go outside it (Forge's
// developer tools since forge 7p-1, the seed's draft since forge 22o): REST
// under /api/v1 and the live connection (/api/v1/live),
// signed in as a user (or as user 1 on a single-user server, with no
// sign-in). It sends commands, takes one snapshot of a query and runs
// calls, as the browser does. Since forge 72f-2 it can also stay: follow a
// query (Watch), hold a server-driven page open (OpenPage) and write in a
// document with others (JoinRoom), and sign in as a guest.
package liveclient

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/cookiejar"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// Client is one signed-in connection to a server. Its methods may be
// called from several goroutines.
type Client struct {
	Server   string // e.g. http://localhost:8080
	Username string // empty on a single-user server
	Password string
	// Guest signs in at a guest host (Server must be one) with Username as
	// the email address; Tenant is then named on every live frame.
	Guest  bool
	Tenant string
	// Kept is a session kept outside the client, used in place of a
	// username and password (forge 77a-1).
	Kept Keeper
	// Actor names a program that works as the user, such as claude-code,
	// in the history of every command that names none itself (forge 77a-2).
	Actor string

	// SecondStep asks somebody for a code when the account has two-factor
	// sign-in (forge 88l-2), again with why the last was refused; without
	// it signing in fails with ErrSecondStep.
	SecondStep func(ctx context.Context, step Step, refused error) (method, code string, err error)

	http     *http.Client
	signing  sync.Mutex // held while signing in or renewing
	signedIn bool       // a guest's
	mu       sync.Mutex
	conn     *websocket.Conn
	waiting  map[string]chan frame // by command, subscription or call id
	lasting  map[string]func(frame, []byte)
	rooms    map[uint32]func([]byte)
	channels uint32
	received atomic.Int64
	n        atomic.Int64
	run      string
}

// New makes a client; nothing is sent until it is used.
func New(server, username, password string) *Client {
	jar, _ := cookiejar.New(nil)
	return &Client{
		Server: strings.TrimSuffix(server, "/"), Username: username, Password: password,
		http:    &http.Client{Jar: jar, Timeout: 5 * time.Minute},
		waiting: map[string]chan frame{}, lasting: map[string]func(frame, []byte){}, rooms: map[uint32]func([]byte){},
		run: fmt.Sprintf("%x", time.Now().UnixNano()),
	}
}

// Through makes the client reach its server over the connections dial gives,
// in place of the network (forge 077e-2): a server working for a program as
// one of its own clients. Server still names the host it is asked as. Call
// it before the client is used.
func (c *Client) Through(dial func(ctx context.Context) (net.Conn, error)) {
	c.http.Transport = &http.Transport{
		DisableKeepAlives: true, // nothing is left open behind the client
		DialContext:       func(ctx context.Context, _, _ string) (net.Conn, error) { return dial(ctx) },
	}
}

// NewID is an id unique across runs, for commands (a reused command id is
// acked as a duplicate for 10 minutes and commits nothing).
func (c *Client) NewID(prefix string) string {
	return fmt.Sprintf("%s-%s-%d", prefix, c.run, c.n.Add(1))
}

// HTTP is the client's HTTP client, holding its session cookies.
func (c *Client) HTTP() *http.Client { return c.http }

// SignIn signs in, when a username or a kept session is set, or renews the
// session when its access token is about to end; it does nothing while the
// session is good. Every request and every opening of the live connection
// calls it.
func (c *Client) SignIn(ctx context.Context) error { return c.ensure(ctx, "") }

// Refresh renews the session now. A member's renews itself (SignIn); a
// guest's client that makes requests for longer than 15 minutes calls this
// now and then.
func (c *Client) Refresh(ctx context.Context) error {
	if c.Guest {
		_, err := c.post(ctx, "/guest/refresh", map[string]any{})
		return err
	}
	return c.ensure(ctx, c.session().Access)
}

// signed makes a request signed in, once more with a new session when the
// server no longer takes this one (nothing was done then).
func (c *Client) signed(ctx context.Context, ask func() ([]byte, error)) ([]byte, error) {
	if err := c.SignIn(ctx); err != nil {
		return nil, err
	}
	used := c.session().Access
	out, err := ask()
	if !unauthorized(err) || c.Guest || c.Username == "" && c.Kept == nil {
		return out, err
	}
	if err := c.ensure(ctx, used); err != nil {
		return nil, err
	}
	return ask()
}

// Post sends JSON to /api/v1<path> and gives the response body, or the
// server's message as the error. A kept session is neither ended nor moved
// to another tenant this way.
func (c *Client) Post(ctx context.Context, path string, body any) ([]byte, error) {
	if to, ok := body.(map[string]string); ok && c.Kept != nil && path == "/identity/switch-tenant" {
		if err := c.SignIn(ctx); err != nil {
			return nil, err
		}
		if to["tenantId"] == c.session().Tenant() {
			return nil, nil // it is there already
		}
	}
	if c.Kept != nil && (path == "/identity/switch-tenant" || path == "/identity/logout") {
		// Either ends the session everyone who shares it uses
		return nil, fmt.Errorf("a kept sign-in stays in its tenant: sign in again for another")
	}
	return c.signed(ctx, func() ([]byte, error) { return c.post(ctx, path, body) })
}

// PostFile sends a file's bytes as the body to /api/v1<path>.
func (c *Client) PostFile(ctx context.Context, path string, file []byte) ([]byte, error) {
	return c.signed(ctx, func() ([]byte, error) { return c.postBytes(ctx, path, "application/octet-stream", file) })
}

// Upload keeps a file for an entity type's file fields and gives the
// reference a record command then sets.
func (c *Client) Upload(ctx context.Context, entity, name string, file []byte) (json.RawMessage, error) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	_ = form.WriteField("entity", entity)
	part, err := form.CreateFormFile("file", name)
	if err == nil {
		_, err = part.Write(file)
	}
	if err == nil {
		err = form.Close()
	}
	if err != nil {
		return nil, err
	}
	out, err := c.signed(ctx, func() ([]byte, error) {
		return c.postBytes(ctx, "/records/files/upload", form.FormDataContentType(), body.Bytes())
	})
	if err != nil {
		return nil, err
	}
	var got struct{ File json.RawMessage }
	err = json.Unmarshal(out, &got)
	return got.File, err
}

// Get reads /api/v1<path>.
func (c *Client) Get(ctx context.Context, path string) ([]byte, error) {
	return c.signed(ctx, func() ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Server+"/api/v1"+path, nil)
		if err != nil {
			return nil, err
		}
		return c.do(req)
	})
}

func (c *Client) post(ctx context.Context, path string, body any) ([]byte, error) {
	raw, _ := json.Marshal(body)
	return c.postBytes(ctx, path, "application/json", raw)
}

func (c *Client) postBytes(ctx context.Context, path, contentType string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Server+"/api/v1"+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	return c.do(req)
}

func (c *Client) do(req *http.Request) ([]byte, error) {
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w (is forge serve running at %s?)", err, c.Server)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		var status struct{ Message, ErrorCode string }
		if json.Unmarshal(out, &status) == nil && status.Message != "" {
			return nil, &StatusError{Status: resp.StatusCode, ErrorCode: cmp.Or(status.ErrorCode, "refused"), Message: status.Message}
		}
		return nil, &StatusError{Status: resp.StatusCode, Message: fmt.Sprintf("%s %s: %s", req.Method, req.URL.Path, resp.Status)}
	}
	return out, nil
}

// frame is any frame the server sends.
type frame struct {
	Type      string          `json:"type"`
	ID        string          `json:"id,omitempty"`
	Sub       string          `json:"sub,omitempty"`
	Code      int             `json:"code,omitempty"`
	Message   string          `json:"message,omitempty"`
	ErrorCode string          `json:"errorCode,omitempty"`
	Problems  json.RawMessage `json:"problems,omitempty"`
	Target    string          `json:"target,omitempty"`
	Seq       uint64          `json:"seq,omitempty"`
	Duplicate bool            `json:"duplicate,omitempty"`
	Request   string          `json:"request,omitempty"`
	Data      json.RawMessage `json:"data,omitempty"`
	Event     string          `json:"event,omitempty"`
	Delta     json.RawMessage `json:"delta,omitempty"`
	Session   string          `json:"session,omitempty"` // a page's (ui.*)
	Channel   uint32          `json:"channel,omitempty"` // a room's (collab.closed)
}

// live is the live connection, opened when there is none, signed in anew
// when the session ended meanwhile. A session that can no longer be
// renewed closes the connection it opened: the person was signed out.
func (c *Client) live(ctx context.Context) (*websocket.Conn, error) {
	if err := c.SignIn(ctx); err != nil {
		if errors.Is(err, ErrSignedOut) {
			c.Close()
		}
		return nil, err
	}
	used := c.session().Access
	conn, err := c.open(ctx)
	if !unauthorized(err) || c.Guest {
		return conn, err
	}
	if err := c.ensure(ctx, used); err != nil {
		return nil, err
	}
	return c.open(ctx)
}

func (c *Client) open(ctx context.Context) (*websocket.Conn, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil {
		return c.conn, nil
	}
	path := "/live"
	if c.Guest {
		path = "/guest/live" // theirs, across their tenants
	}
	url := "ws" + strings.TrimPrefix(c.Server, "http") + "/api/v1" + path
	dial, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	conn, resp, err := websocket.Dial(dial, url, &websocket.DialOptions{HTTPClient: &http.Client{Jar: c.http.Jar, Transport: c.http.Transport}})
	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusUnauthorized {
			return nil, &StatusError{Status: resp.StatusCode, Message: "opening the live connection: the server does not take this sign-in"}
		}
		return nil, fmt.Errorf("opening the live connection: %w (is forge serve running at %s?)", err, c.Server)
	}
	conn.SetReadLimit(64 << 20)
	c.conn = conn
	go c.read(conn)
	return conn, nil
}

func (c *Client) read(conn *websocket.Conn) {
	for {
		typ, msg, err := conn.Read(context.Background())
		if err != nil {
			c.mu.Lock()
			if c.conn == conn {
				c.conn = nil
			}
			for id, ch := range c.waiting {
				select {
				case ch <- frame{Type: "closed", Message: err.Error()}:
				default:
				}
				delete(c.waiting, id)
			}
			lasting := c.lasting
			c.lasting, c.rooms = map[string]func(frame, []byte){}, map[uint32]func([]byte){}
			c.mu.Unlock()
			for _, fn := range lasting {
				fn(frame{Type: "closed", Message: err.Error()}, nil)
			}
			return
		}
		c.received.Add(int64(len(msg)))
		if typ != websocket.MessageText {
			if len(msg) < 4 {
				continue
			}
			c.mu.Lock()
			fn := c.rooms[binary.BigEndian.Uint32(msg)]
			c.mu.Unlock()
			if fn != nil {
				fn(msg[4:])
			}
			continue
		}
		var f frame
		if json.Unmarshal(msg, &f) != nil {
			continue
		}
		key := f.ID
		switch {
		case f.Sub != "":
			key = f.Sub
		case f.Session != "":
			key = f.Session
		case f.Type == "collab.closed":
			key = roomKey(f.Channel)
		}
		c.mu.Lock()
		ch, fn := c.waiting[key], c.lasting[key]
		c.mu.Unlock()
		if fn != nil {
			fn(f, msg)
		}
		if ch != nil {
			select {
			case ch <- f:
			default: // a slow reader misses changes, never snapshots it waits for
			}
		}
	}
}

type namedKey struct{}

// Naming makes the frames sent with a context name a tenant other than the
// session's own (forge 77b-3). A member's session reaches the global tenant
// this way, as its guest or as a Global spaces administrator; the server
// ignores any other tenant a member names.
func Naming(ctx context.Context, tenant string) context.Context {
	return context.WithValue(ctx, namedKey{}, tenant)
}

func named(ctx context.Context) string {
	s, _ := ctx.Value(namedKey{}).(string)
	return s
}

func (c *Client) send(ctx context.Context, v any) error {
	conn, err := c.live(ctx)
	if err != nil {
		return err
	}
	raw, _ := json.Marshal(v)
	if name := cmp.Or(named(ctx), c.Tenant); name != "" && len(raw) > 2 {
		tenant, _ := json.Marshal(name)
		raw = append(append([]byte(`{"tenant":`), tenant...), append([]byte{','}, raw[1:]...)...)
	}
	if err := conn.Write(ctx, websocket.MessageText, raw); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		_ = conn.CloseNow() // its reader then lets it go, and the next frame opens another
		return fmt.Errorf("%w: %w", errDropped, err)
	}
	return nil
}

func (c *Client) wait(id string) chan frame {
	ch := make(chan frame, 64)
	c.mu.Lock()
	c.waiting[id] = ch
	c.mu.Unlock()
	return ch
}

func (c *Client) done(id string) {
	c.mu.Lock()
	delete(c.waiting, id)
	c.mu.Unlock()
}

// Command is a command to send on the live connection.
type Command struct {
	ID      string          `json:"id"` // made when empty
	Command string          `json:"command"`
	Target  string          `json:"target"`
	Args    json.RawMessage `json:"args,omitempty"`
	Request string          `json:"request,omitempty"`
	App     string          `json:"app,omitempty"`
	Actor   string          `json:"actor,omitempty"`
	Branch  string          `json:"branch,omitempty"` // the branch of App it changes (forge 19a)
}

// Reply is a command's ack or rejection.
type Reply struct {
	OK        bool            `json:"ok"`
	ID        string          `json:"id"`
	Target    string          `json:"target,omitempty"` // the target made, when the command made one
	Seq       uint64          `json:"seq,omitempty"`
	Duplicate bool            `json:"duplicate,omitempty"`
	Request   string          `json:"request,omitempty"`
	Code      int             `json:"code,omitempty"`
	Message   string          `json:"message,omitempty"`
	ErrorCode string          `json:"errorCode,omitempty"`
	Problems  json.RawMessage `json:"problems,omitempty"`
}

// resends is how often a command whose connection dropped before its
// answer is sent again.
const resends = 2

// Send sends one command and waits for its ack or rejection; a rejection
// is a Reply with OK false, not an error. A command whose connection drops
// before its answer is sent again under the same id, which the server
// commits once (forge 77a-1): Duplicate then says the first sending had
// arrived. When that cannot be told, the error is ErrUnknown.
func (c *Client) Send(ctx context.Context, cmd Command) (Reply, error) {
	if cmd.ID == "" {
		cmd.ID = c.NewID("forge")
	}
	cmd.Actor = cmp.Or(cmd.Actor, c.Actor)
	var dropped error
	for try := 0; try <= resends; try++ {
		if try > 0 {
			select {
			case <-time.After(time.Duration(try) * 500 * time.Millisecond):
			case <-ctx.Done():
				return Reply{}, unknown(cmd, dropped)
			}
		}
		r, sent, err := c.sendOnce(ctx, cmd)
		if err == nil && !r.OK && dropped != nil {
			// Refused now, perhaps because the first sending was committed
			return r, unknown(cmd, fmt.Errorf("sent again, it was refused: %s", r.Message))
		}
		if err == nil {
			return r, nil
		}
		switch {
		case sent:
			dropped = err
		case dropped == nil:
			return Reply{}, err // never left
		}
		if ctx.Err() != nil {
			break
		}
	}
	return Reply{}, unknown(cmd, dropped)
}

// ErrUnknown is a command that was sent and may or may not have been
// committed: read what it changes before sending another.
var ErrUnknown = errors.New("it is not known whether the command was carried out")

func unknown(cmd Command, why error) error {
	return fmt.Errorf("%w: %s (id %s): %w. Read what it changes before sending it again", ErrUnknown, cmd.Command, cmd.ID, why)
}

// sendOnce sends cmd and waits for the answer; sent says whether it may
// have reached the server.
func (c *Client) sendOnce(ctx context.Context, cmd Command) (r Reply, sent bool, err error) {
	if _, err := c.live(ctx); err != nil {
		return Reply{}, false, err
	}
	ch := c.wait(cmd.ID)
	defer c.done(cmd.ID)
	if err := c.send(ctx, struct {
		Type string `json:"type"`
		Command
	}{"command", cmd}); err != nil {
		return Reply{}, true, err
	}
	select {
	case f := <-ch:
		switch f.Type {
		case "ack":
			return Reply{OK: true, ID: cmd.ID, Target: f.Target, Seq: f.Seq, Duplicate: f.Duplicate, Request: f.Request}, true, nil
		case "rejected":
			return Reply{ID: cmd.ID, Code: f.Code, Message: f.Message, ErrorCode: f.ErrorCode, Problems: f.Problems}, true, nil
		}
		return Reply{}, true, fmt.Errorf("the live connection closed: %s", f.Message)
	case <-ctx.Done():
		return Reply{}, true, ctx.Err()
	}
}

// Snapshot opens a query, gives its first snapshot's data and closes it,
// once more when the connection drops meanwhile.
func (c *Client) Snapshot(ctx context.Context, query string, params json.RawMessage) (json.RawMessage, error) {
	data, err := c.snapshot(ctx, query, params)
	if errors.Is(err, errDropped) && ctx.Err() == nil {
		time.Sleep(200 * time.Millisecond)
		data, err = c.snapshot(ctx, query, params)
	}
	return data, err
}

// errDropped is a connection that closed before the answer came.
var errDropped = errors.New("the live connection closed")

func (c *Client) snapshot(ctx context.Context, query string, params json.RawMessage) (json.RawMessage, error) {
	sub := c.NewID("sub")
	ch := c.wait(sub)
	defer c.done(sub)
	if len(params) == 0 {
		params = json.RawMessage(`{}`)
	}
	if err := c.send(ctx, map[string]any{"type": "subscribe", "sub": sub, "query": query, "params": params}); err != nil {
		return nil, err
	}
	defer func() { _ = c.send(context.Background(), map[string]any{"type": "unsubscribe", "sub": sub}) }()
	for {
		select {
		case f := <-ch:
			switch f.Type {
			case "snapshot":
				return f.Data, nil
			case "subError":
				return nil, fmt.Errorf("%s: %s (%d %s)", query, f.Message, f.Code, f.ErrorCode)
			case "closed":
				return nil, fmt.Errorf("%w: %s", errDropped, f.Message)
			}
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// Event is one event of a call.
type Event struct {
	Event string          `json:"event"`
	Data  json.RawMessage `json:"data,omitempty"`
}

// Call runs a live call to its end and gives its events.
func (c *Client) Call(ctx context.Context, call string, args json.RawMessage) ([]Event, error) {
	id := c.NewID("call")
	ch := c.wait(id)
	defer c.done(id)
	if err := c.send(ctx, map[string]any{"type": "call", "id": id, "call": call, "args": args}); err != nil {
		return nil, err
	}
	var out []Event
	for {
		select {
		case f := <-ch:
			switch f.Type {
			case "event":
				out = append(out, Event{Event: f.Event, Data: f.Data})
			case "end":
				if f.Code != 0 && f.Code != 200 {
					return out, fmt.Errorf("%s: %s (%d %s)", call, f.Message, f.Code, f.ErrorCode)
				}
				return out, nil
			case "closed":
				return out, fmt.Errorf("the live connection closed: %s", f.Message)
			}
		case <-ctx.Done():
			return out, ctx.Err()
		}
	}
}

// Close closes the live connection.
func (c *Client) Close() {
	c.mu.Lock()
	conn := c.conn
	c.conn = nil
	c.mu.Unlock()
	if conn != nil {
		_ = conn.Close(websocket.StatusNormalClosure, "")
	}
}

// Rows is a query's data as a list of rows: a list as it is, an object's
// list under one of keys (records, jobs, items), or an object's values
// (a projection keyed by id), sorted by key.
func Rows(data json.RawMessage, keys ...string) []json.RawMessage {
	var list []json.RawMessage
	if json.Unmarshal(data, &list) == nil {
		return list
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(data, &obj) != nil {
		return nil
	}
	for _, k := range append(keys, "records", "items", "rows") {
		if json.Unmarshal(obj[k], &list) == nil && list != nil {
			return list
		}
	}
	names := make([]string, 0, len(obj))
	for k := range obj {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		list = append(list, obj[k])
	}
	return list
}
