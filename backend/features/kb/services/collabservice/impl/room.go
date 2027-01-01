package impl

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

// Compaction thresholds for a room's update log. The bytes are those that came
// since the last compaction, which a large document's must at least double:
// one already over the threshold would else be compacted at every change.
const (
	compactEntries = 500
	compactBytes   = 1 << 20
)

// client is one connection to a room. Messages to it are queued on send and
// written by its own goroutine, so a slow client never blocks the room.
type client struct {
	conn      collabservice.Conn
	send      chan []byte
	cancel    context.CancelFunc
	clientIDs map[uint64]bool // Yjs client IDs this connection announced in awareness
	// readOnly connections may read the Volume but not write it: their
	// updates are dropped (but for seeding, as the only writer there is)
	// and their saves ignored, and a writable connection takes the writer
	// role from them.
	readOnly bool
	// suggestOnly connections (forge 35b-3) may only suggest: their
	// updates are relayed, and a save holding only theirs is checked
	// (collabservice.Suggester)
	suggestOnly bool
	// closeWith is why the room dropped it, answered by Collaborate
	closeWith atomic.Pointer[features.ServiceResponse]
	args      features.ServiceArgs // who it is, for loading and saving as them
	// backlog is the room's log sent to a joining client (forge 18a): it
	// may hold more updates than send does, so it is written apart from
	// it, never dropping the client; Yjs applies updates in any order
	backlogMu sync.Mutex
	backlog   [][]byte
	wake      chan struct{}
}

func newClient(conn collabservice.Conn, cancel context.CancelFunc) *client {
	return &client{conn: conn, send: make(chan []byte, 256), cancel: cancel, clientIDs: map[uint64]bool{}, wake: make(chan struct{}, 1)}
}

// rank orders who takes the writer role: a writable connection, then one
// that may suggest, then a read-only one.
func (c *client) rank() int {
	switch {
	case c.suggestOnly:
		return 1
	case c.readOnly:
		return 2
	}
	return 0
}

// drop ends c's connection with failed as its answer.
func (c *client) drop(failed *features.ServiceResponse) {
	c.closeWith.Store(failed)
	c.cancel()
}

func (c *client) writeLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.wake:
			c.backlogMu.Lock()
			msgs := c.backlog
			c.backlog = nil
			c.backlogMu.Unlock()
			for _, msg := range msgs {
				if err := c.conn.Write(ctx, msg); err != nil {
					c.cancel()
					return
				}
			}
		case msg := <-c.send:
			if err := c.conn.Write(ctx, msg); err != nil {
				c.cancel()
				return
			}
		}
	}
}

// queueLog sends the room's log however long it is, after what send holds
// now (forge 18a: a log longer than send's room dropped every joiner).
func (c *client) queueLog(msgs [][]byte) {
	c.backlogMu.Lock()
	c.backlog = append(c.backlog, msgs...)
	c.backlogMu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// queue sends msg without blocking; a client too slow to keep up is dropped.
func (c *client) queue(msg []byte) {
	select {
	case c.send <- msg:
	default:
		c.cancel()
	}
}

// document is what a room edits: a volume file, or a collabservice.Document
// (a record's markdown field, forge 07l).
type document interface {
	key() string
	name() string
	load(args features.ServiceArgs) (string, error)
	save(args features.ServiceArgs, text string) error
}

// fileDoc is a volume file, read and written as it is on disk. A
// document's saves (forge 35a-1) are checked and kept as a document file
// (volumeservice.DocumentFile); a refusal is a refusal.
type fileDoc struct {
	svc *service
	at  *filePlace
	typ string // its file type: markdown or document
}

// filePlace is where an open file is. It changes only while service.files is
// held for writing (RenameFile, DeleteFile), so that no save runs meanwhile.
type filePlace struct {
	path atomic.Pointer[string] // absolute
	gone atomic.Bool            // it was deleted
}

func (s *service) fileDoc(file, typ string) fileDoc {
	at := &filePlace{}
	at.path.Store(&file)
	return fileDoc{svc: s, at: at, typ: typ}
}

func (f fileDoc) file() string { return *f.at.path.Load() }
func (f fileDoc) key() string  { return f.file() }
func (f fileDoc) name() string { return f.svc.rel(f.file()) }

func (f fileDoc) load(features.ServiceArgs) (string, error) {
	content, err := os.ReadFile(f.file())
	for i := 0; i < 5 && errors.Is(err, fs.ErrNotExist) && !f.at.gone.Load(); i++ {
		time.Sleep(5 * time.Millisecond) // it may be on its way to another name
		content, err = os.ReadFile(f.file())
	}
	if err != nil {
		return "", log.With("file", f.name()).Wrapf(err, "cannot read %q", f.name())
	}
	return string(content), nil
}

// save writes the file atomically, through a dotted temp file.
func (f fileDoc) save(args features.ServiceArgs, text string) error {
	return f.saveBy(args, text, nil)
}

// saveBy saves, telling the file's followers whose edits the text holds
// (forge 35b-4: the authors of a page's versions).
func (f fileDoc) saveBy(args features.ServiceArgs, text string, by []uint64) error {
	file, refused := volumeservice.StoredFile(args, f.typ, []byte(text))
	if refused != nil {
		return refusal{*refused} // StoredFile logged it
	}
	text = string(file)
	path := f.file()
	if f.at.gone.Load() {
		return refusal{*deleted(args, path)}
	}
	was, _ := os.ReadFile(path) // for its followers; a file not there yet was empty
	tmp := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".tmp")
	err := os.WriteFile(tmp, []byte(text), 0o644)
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	f.svc.events.Publish(volumeservice.FileEvent{Op: volumeservice.FileChanged, File: path, By: by, Was: was})
	return nil
}

// refusal is a save refused for what it holds, told to the room as
// saved with its status and error code rather than logged as a failure.
type refusal struct{ features.ServiceResponse }

func (r refusal) Error() string { return r.Message }

// otherDoc is a document of a contributed kind.
type otherDoc struct{ d collabservice.Document }

func (o otherDoc) key() string  { return "doc:" + o.d.Key() }
func (o otherDoc) name() string { return o.d.Name() }
func (o otherDoc) load(args features.ServiceArgs) (string, error) {
	return o.d.Load(args)
}
func (o otherDoc) save(args features.ServiceArgs, text string) error {
	return o.d.Save(args, text)
}

// accessFunc tells whether a principal may join a room and whether only
// to read.
type accessFunc func(args features.ServiceArgs) (readOnly bool, failed *features.ServiceResponse)

// allow adds another way into the room: a Volume file's room opened as a
// docs page (forge 35a-3) lets in who the page lets in as well.
func (r *room) allow(a accessFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.access = append(r.access, a)
}

// suggest adds a way to suggest (forge 35b-3): a page's Commenter.
func (r *room) suggest(s func(features.ServiceArgs) bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.suggesters = append(r.suggesters, s)
}

// mayChange is the room's access for one principal, with whether a
// read-only principal may suggest.
func (r *room) mayChange(args features.ServiceArgs) (readOnly, suggestOnly bool, failed *features.ServiceResponse) {
	readOnly, failed = r.check(args)
	if failed != nil || !readOnly {
		return readOnly, false, failed
	}
	r.mu.Lock()
	suggesters := slices.Clone(r.suggesters)
	r.mu.Unlock()
	for _, s := range suggesters {
		if s(args) {
			return true, true, nil
		}
	}
	return true, false, nil
}

// check is the room's access for one principal: writable when any way in
// lets them write, read-only when any lets them read, else the first
// refusal.
func (r *room) check(args features.ServiceArgs) (bool, *features.ServiceResponse) {
	r.mu.Lock()
	access := slices.Clone(r.access)
	r.mu.Unlock()
	var first *features.ServiceResponse
	readable := false
	for _, a := range access {
		readOnly, failed := a(args)
		switch {
		case failed != nil:
			if first == nil {
				first = failed
			}
		case !readOnly:
			return false, nil
		default:
			readable = true
		}
	}
	if readable {
		return true, nil
	}
	return false, first
}

// saveRequest is one save the writer asked for.
type saveRequest struct {
	args features.ServiceArgs
	text string
	seq  uint64
	// suggested is who suggested since the last save when nobody else
	// changed anything: the save must hold only suggestions (35b-3)
	suggested []*client
	updatesAt uint64   // the room's updates when it was asked for
	by        []uint64 // the users whose edits arrived since the last save (35b-4)
}

// room is one open document. The server relays the Yjs updates it receives and
// keeps them as an opaque log for clients that join later; it never decodes
// the document. The writer (the oldest connection) seeds the document from the
// file and saves it back. Saves run in order on the room's own goroutine, so
// a slow one (a record's command) never holds up the relay.
type room struct {
	mu         sync.Mutex
	id         uint64
	doc        document
	tenant     uint64                            // the tenant a document of a kind was opened in (forge 68f-2), for joins from another
	guests     bool                              // its document is open to guests (forge 83d-1, collabservice.ForGuests)
	fileAccess bool                              // a Volume file's room: the Volume's grants let in (set by OpenFile)
	docKeys    map[string]bool                   // the FileDocuments whose access the room holds
	access     []accessFunc                      // who may join: any one of them (a page's file opened by its page too, forge 35a-3)
	suggesters []func(features.ServiceArgs) bool // who of the read-only may suggest (35b-3)
	// Since the last save (35b-3): whether a writable connection changed
	// the document, who suggested, and the updates counted
	changedSince bool
	suggestedBy  map[*client]bool
	editedBy     map[uint64]bool // the users whose edits arrived since the last save asked for (35b-4)
	updates      uint64
	saves        chan saveRequest
	dropped      bool   // its save loop has ended
	saveSeq      uint64 // the last save asked for
	storing      int    // saves asked for and not stored yet
	svc          *service
	clients      []*client // in join order
	writer       *client
	log          [][]byte
	logBytes     int
	compacted    int  // the document's size when it was last compacted
	seeded       bool // the writer has loaded the file into the document
	dirty        bool // updates arrived since the last save
	compacting   bool
	compactUpTo  int // the updates of log the compaction asked for stands for
	awareness    map[uint64]awarenessEntry
	teardown     *time.Timer
	renamed      string                  // the file's name since it was given another while open
	edits        map[string]chan control // edits sent to the writer, by ID, until it answers
}

func newRoom(svc *service, id uint64, doc document, access func(features.ServiceArgs) (bool, *features.ServiceResponse)) *room {
	r := &room{id: id, doc: doc, access: []accessFunc{access}, svc: svc, awareness: map[uint64]awarenessEntry{}, edits: map[string]chan control{}, saves: make(chan saveRequest, 16)}
	go r.saveLoop()
	return r
}

// saveLoop stores the writer's saves in order, until the room is dropped.
// A save overtaken by a later one is skipped.
func (r *room) saveLoop() {
	for req := range r.saves {
		r.store(req)
		r.mu.Lock()
		r.storing--
		r.mu.Unlock()
	}
}

// store stores one save, unless a later one stands in for it.
func (r *room) store(req saveRequest) {
	r.mu.Lock()
	latest := req.seq == r.saveSeq
	r.mu.Unlock()
	if !latest {
		return
	}
	saved := control{Op: "saved", Code: http.StatusOK, At: time.Now().UnixMilli()}
	if len(req.suggested) > 0 && !r.onlySuggestions(req) {
		r.refuseSuggestions(req.suggested)
		return
	}
	var refused refusal
	var err error
	if f, isFile := r.doc.(fileDoc); isFile {
		r.svc.files.RLock() // where it is stays so until it is stored
		err = f.saveBy(req.args, req.text, req.by)
		r.svc.files.RUnlock()
	} else {
		err = r.doc.save(req.args, req.text)
	}
	if errors.As(err, &refused) {
		saved.Code, saved.Message, saved.ErrorCode = int(refused.Code), refused.Message, refused.ErrorCode
	} else if err != nil {
		log.With("file", r.doc.name()).Error(context.Background(), err, "cannot save %q", r.doc.name())
		saved.Code = http.StatusInternalServerError
		saved.Message = "cannot save " + r.doc.name() + ": " + err.Error()
	}
	r.mu.Lock()
	if saved.Code != http.StatusOK {
		r.keepEditors(req.by) // the next save holds their edits too
	}
	if saved.Code == http.StatusOK && req.seq == r.saveSeq {
		r.dirty = false
		if r.updates == req.updatesAt {
			r.changedSince, r.suggestedBy = false, nil
		}
	}
	r.broadcast(nil, controlMessage(saved))
	r.mu.Unlock()
}

// onlySuggestions checks a save of suggest-only connections' edits against
// the file: it may differ only by suggestions.
func (r *room) onlySuggestions(req saveRequest) bool {
	prev, err := r.doc.load(req.args)
	if err != nil {
		return false
	}
	return prosemirror.SuggestionsOnly([]byte(prev), []byte(req.text)) == nil
}

// refuseSuggestions answers a save that changed more than suggestions
// while only suggest-only connections had edited: everyone holds those
// edits and the server cannot take them out of the CRDT, so the room is
// reset. Those who suggested are dropped with 403 suggestions_only, the
// rest with 404 file_not_open, so their editors open the file again as it
// was last saved (nobody else had changed it since).
func (r *room) refuseSuggestions(by []*client) {
	r.mu.Lock()
	clients := slices.Clone(r.clients)
	r.dirty, r.changedSince, r.suggestedBy = false, false, nil
	r.mu.Unlock()
	r.svc.forgetRoom(r)
	bad := map[*client]bool{}
	for _, c := range by {
		bad[c] = true
	}
	for _, c := range clients {
		if bad[c] {
			c.drop(c.args.Fail(http.StatusForbidden, log.Code("suggestions_only").Errorf("you may only suggest changes to %s", r.doc.name())))
		} else {
			c.drop(c.args.Fail(http.StatusNotFound, errNotOpen()))
		}
	}
}

// join adds c to the room, asks it for its state and tells it its role.
func (r *room) join(c *client) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.teardown != nil {
		r.teardown.Stop()
		r.teardown = nil
	}
	r.clients = append(r.clients, c)
	if len(r.awareness) > 0 {
		c.queue(awarenessMessage(encodeAwareness(r.awarenessEntries())))
	}
	if r.renamed != "" {
		// They opened it by the old name, or were away when it changed
		c.queue(controlMessage(control{Op: "renamed", Name: r.renamed}))
	}
	if r.writer == nil {
		return r.elect(c)
	}
	if c.rank() < r.writer.rank() && r.seeded {
		r.writer.queue(controlMessage(control{Op: "role", Ready: true}))
		return r.elect(c)
	}
	c.queue(controlMessage(control{Op: "role", Ready: r.seeded}))
	return nil
}

// leave removes c, clears its awareness for everyone else and hands the
// writer role on. An empty room is dropped after the service's grace period.
func (r *room) leave(c *client) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.clients = slices.DeleteFunc(r.clients, func(other *client) bool { return other == c })

	var gone []awarenessEntry
	for id := range c.clientIDs {
		if entry, ok := r.awareness[id]; ok {
			gone = append(gone, awarenessEntry{ClientID: id, Clock: entry.Clock + 1, State: "null"})
			delete(r.awareness, id)
		}
	}
	if len(gone) > 0 {
		r.broadcast(nil, awarenessMessage(encodeAwareness(gone)))
	}

	if r.writer == c {
		r.writer = nil
		r.compacting = false
		// A writer that left after sending the seed but before confirming it
		// still seeded the document; seeding it again would duplicate it.
		if !r.seeded && len(r.log) > 0 {
			r.markSeeded()
		}
		// The oldest writable connection takes over, else the oldest
		slices.SortStableFunc(r.clients, func(a, b *client) int { return a.rank() - b.rank() })
		for len(r.clients) > 0 {
			if err := r.elect(r.clients[0]); err == nil {
				break
			}
			r.clients[0].cancel()
			r.clients = r.clients[1:]
		}
	}

	if len(r.clients) == 0 {
		r.teardown = time.AfterFunc(r.svc.gracePeriod, func() { r.svc.dropRoom(r) })
	}
}

// elect makes c the writer, sending it the file to seed the document with if
// that has not happened yet. Called with the lock held.
func (r *room) elect(c *client) error {
	role := control{Op: "role", Writer: true, Ready: r.seeded, Dirty: r.dirty}
	if !r.seeded {
		seed, err := r.doc.load(c.args)
		if err != nil {
			return err
		}
		role.Seed = &seed
	}
	r.writer = c
	// The writer before it no longer answers a compaction: the next update
	// asks this one, or the log would only grow
	r.compacting = false
	c.queue(controlMessage(role))
	return nil
}

// handle processes one message from c.
func (r *room) handle(c *client, msg []byte) {
	d := &decoder{buf: msg}
	msgType := d.uint()
	if d.err != nil {
		return
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	switch msgType {
	case msgSync:
		subtype := d.uint()
		payload := d.bytes()
		if d.err != nil {
			return
		}
		if subtype == syncStep1 {
			r.sendLog(c)
			return
		}
		if c.readOnly && !c.suggestOnly && (c != r.writer || r.seeded) {
			return // only a read-only writer's seed gets through
		}
		if isEmpty(payload) {
			return // they joined, and have nothing the room lacks: they only read (forge 81e-1)
		}
		if r.seeded {
			r.updates++
			if c.suggestOnly {
				if r.suggestedBy == nil {
					r.suggestedBy = map[*client]bool{}
				}
				r.suggestedBy[c] = true
			} else {
				r.changedSince = true
			}
			if u := c.args.Principal.UserID; u != 0 && c.args.Principal.Kind == features.PrincipalUser {
				r.keepEditors([]uint64{u})
			}
		}
		r.addUpdate(c, payload)
	case msgAwareness:
		update := d.bytes()
		entries, err := decodeAwareness(update)
		if err != nil {
			return
		}
		for _, entry := range entries {
			c.clientIDs[entry.ClientID] = true
			if current, ok := r.awareness[entry.ClientID]; !ok || entry.Clock >= current.Clock {
				if entry.State == "null" {
					delete(r.awareness, entry.ClientID)
				} else {
					r.awareness[entry.ClientID] = entry
				}
			}
		}
		r.broadcast(c, msg)
	case msgQueryAwareness:
		c.queue(awarenessMessage(encodeAwareness(r.awarenessEntries())))
	case msgControl:
		var ctl control
		if json.Unmarshal([]byte(d.string()), &ctl) != nil || d.err != nil || c != r.writer {
			return
		}
		switch ctl.Op {
		case "seeded":
			r.markSeeded()
		case "save":
			if c.readOnly && !c.suggestOnly {
				return
			}
			r.save(c, ctl.Markdown)
		case "edited":
			if done, ok := r.edits[ctl.ID]; ok {
				delete(r.edits, ctl.ID)
				done <- ctl
			}
		}
	case msgCompacted:
		update := d.bytes()
		if d.err != nil || c != r.writer || !r.compacting {
			return
		}
		// What others sent after the writer was asked may not be in its
		// answer: it stays, and Yjs takes an update twice
		later := r.log[r.compactUpTo:]
		r.log = append([][]byte{bytes.Clone(update)}, later...)
		r.logBytes, r.compacted = len(update), len(update)
		for _, u := range later {
			r.logBytes += len(u)
		}
		r.compacting = false
	}
}

// sendLog answers a sync step 1 with every update so far; Yjs updates are
// idempotent, so the client may already have some of them. Then it asks for
// the client's own document: only once it has the room's can a client that
// changed nothing say so (forge 81e-1).
func (r *room) sendLog(c *client) {
	msgs := make([][]byte, 0, len(r.log)+2)
	if len(r.log) == 0 {
		msgs = append(msgs, syncMessage(syncStep2, emptyUpdate))
	} else {
		msgs = append(msgs, syncMessage(syncStep2, r.log[0]))
		for _, update := range r.log[1:] {
			msgs = append(msgs, syncMessage(syncUpdate, update))
		}
	}
	c.queueLog(append(msgs, syncMessage(syncStep1, emptyStateVector)))
}

func (r *room) addUpdate(from *client, update []byte) {
	if isEmpty(update) {
		return
	}
	update = bytes.Clone(update)
	r.log = append(r.log, update)
	r.logBytes += len(update)
	// The writer's seed is what the document already holds: only later
	// updates leave something to save
	r.dirty = r.dirty || r.seeded
	r.broadcast(from, syncMessage(syncUpdate, update))

	if !r.compacting && r.writer != nil && (len(r.log) > compactEntries || r.logBytes-r.compacted > max(compactBytes, r.compacted)) {
		r.compacting, r.compactUpTo = true, len(r.log)
		r.writer.queue(controlMessage(control{Op: "compact"}))
	}
}

func (r *room) markSeeded() {
	r.seeded = true
	r.broadcast(nil, controlMessage(control{Op: "ready"}))
}

// save queues the writer's text to be stored; everyone hears the outcome.
// Called with the lock held.
func (r *room) save(c *client, markdown string) {
	if r.dropped {
		return
	}
	r.saveSeq++
	// Whoever closes the document sends its last save as they go: it is
	// stored whether or not their connection is still there (forge 97c-2)
	args := c.args
	args.Ctx = context.WithoutCancel(args.Context())
	req := saveRequest{args: args, text: markdown, seq: r.saveSeq, updatesAt: r.updates}
	for u := range r.editedBy {
		req.by = append(req.by, u)
	}
	slices.Sort(req.by)
	r.editedBy = nil
	if !r.changedSince {
		for s := range r.suggestedBy {
			req.suggested = append(req.suggested, s)
		}
	}
	select {
	case r.saves <- req:
		r.storing++
	default:
		// Saves are queued faster than they are stored: this one is
		// dropped, and the next (of all the text) stands in for it
	}
}

// keepEditors adds users whose edits a later save holds. Called with the
// lock held.
func (r *room) keepEditors(users []uint64) {
	for _, u := range users {
		if r.editedBy == nil {
			r.editedBy = map[uint64]bool{}
		}
		r.editedBy[u] = true
	}
}

// broadcast queues msg for every client except skip.
func (r *room) broadcast(skip *client, msg []byte) {
	for _, c := range r.clients {
		if c != skip {
			c.queue(msg)
		}
	}
}

func (r *room) awarenessEntries() []awarenessEntry {
	entries := make([]awarenessEntry, 0, len(r.awareness))
	for _, entry := range r.awareness {
		entries = append(entries, entry)
	}
	return entries
}

// sendEdit asks the writer to apply edits, returning where its answer
// arrives; ok is false when the room has no seeded writer to ask.
func (r *room) sendEdit(id string, edits []collabservice.Edit) (<-chan control, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.writer == nil || !r.seeded || r.writer.readOnly || r.writer.suggestOnly {
		return nil, false
	}
	done := make(chan control, 1)
	r.edits[id] = done
	r.writer.queue(controlMessage(control{Op: "edit", ID: id, Edits: edits}))
	return done, true
}

// sendCells asks the writer to put in the cells a tool proposes (80b-3).
func (r *room) sendCells(id string, cells proposedCells) (<-chan control, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.writer == nil || !r.seeded || r.writer.readOnly || r.writer.suggestOnly {
		return nil, false
	}
	done := make(chan control, 1)
	r.edits[id] = done
	r.writer.queue(controlMessage(control{Op: "edit", ID: id, Cells: &cells}))
	return done, true
}

// sendSuggest asks the writer to apply suggestions (35b-5); a writer who
// may only suggest may apply them too.
func (r *room) sendSuggest(id string, edits []prosemirror.SuggestEdit, by prosemirror.SuggestedBy) (<-chan control, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.writer == nil || !r.seeded || (r.writer.readOnly && !r.writer.suggestOnly) {
		return nil, false
	}
	done := make(chan control, 1)
	r.edits[id] = done
	r.writer.queue(controlMessage(control{Op: "edit", ID: id, Suggestions: edits, By: &by}))
	return done, true
}

// sendRestore asks the writer to replace the document with doc (35b-4);
// the restorer counts among the next save's editors.
func (r *room) sendRestore(id string, doc json.RawMessage, by features.Principal) (<-chan control, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.writer == nil || !r.seeded || r.writer.readOnly {
		return nil, false
	}
	if by.Kind == features.PrincipalUser && by.UserID != 0 {
		r.keepEditors([]uint64{by.UserID})
	}
	done := make(chan control, 1)
	r.edits[id] = done
	r.writer.queue(controlMessage(control{Op: "edit", ID: id, Restore: doc}))
	return done, true
}

// forgetEdit drops an edit nobody answered.
func (r *room) forgetEdit(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.edits, id)
}

// drop ends the room's save loop.
func (r *room) drop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.dropped {
		r.dropped = true
		close(r.saves)
	}
}

// unsaved reports whether the document holds changes its file does not
// have yet (forge 81a-1). A document still being opened by someone counts,
// since what they are given is not known yet.
func (r *room) unsaved() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.dirty || r.changedSince || !r.seeded && len(r.clients) > 0
}

// settled reports whether all that was written is stored: nothing waits
// to be, and nobody is there who still has something to save (forge
// 97c-2).
func (r *room) settled() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.storing == 0 && (len(r.clients) == 0 || !r.dirty && !r.changedSince && r.seeded)
}

// empty reports whether the room has no clients.
func (r *room) empty() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.clients) == 0
}
