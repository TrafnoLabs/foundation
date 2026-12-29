// Package mailstore keeps mailboxes in JetStream (forge 26c-2): folders,
// messages with their flags and UIDs, and raw messages, per tenant and
// account, so several processes serve one mailbox. Forge's local IMAP
// store (connectors/mail/imapstore) is an IMAP front over it, for accounts
// whose own server cannot keep folders or flags (POP3).
//
// Per tenant, the KV bucket mailstore_<tenant> holds
//
//	a.<account>.f.<folder key>          a Folder (validity, UIDNext, …)
//	a.<account>.m.<folder key>.<uid>    a Message (flags, blob, size, …)
//	x.<blob>                            a raw message no folder holds, soon removed (Sweep)
//
// and the object store mailstore_<tenant> holds each raw message once, by
// its SHA-256. A folder key is the folder's name in unpadded base64url.
// UIDs come from the folder's UIDNext, raised by an update that expects the
// revision read, so two processes appending to one folder never share one.
package mailstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/nats-io/nats.go/jetstream"
)

// ErrNoFolder is returned for a folder that does not exist.
var ErrNoFolder = errors.New("no such folder")

// ErrFolderExists is returned when creating a folder that exists.
var ErrFolderExists = errors.New("the folder already exists")

// ErrNoMessage is returned for a UID the folder does not hold.
var ErrNoMessage = errors.New("no such message")

// Folder is one folder of an account.
type Folder struct {
	Name       string    `json:"name"`
	Validity   uint32    `json:"validity"`
	UIDNext    uint32    `json:"uidNext"`
	Role       string    `json:"role,omitempty"` // sent, drafts, archive, spam, trash
	Subscribed bool      `json:"subscribed"`
	Created    time.Time `json:"created"`
}

// Message is one message in a folder.
type Message struct {
	UID       uint32    `json:"uid"`
	Blob      string    `json:"blob"` // SHA-256 of the raw message, hex
	Size      int64     `json:"size"`
	Date      time.Time `json:"date"` // the internal date
	Flags     []string  `json:"flags,omitempty"`
	MessageID string    `json:"messageId,omitempty"`
}

// Has reports whether the message holds the flag (compared without case).
func (m Message) Has(flag string) bool {
	return slices.ContainsFunc(m.Flags, func(f string) bool { return strings.EqualFold(f, flag) })
}

// Store opens tenants' mailboxes.
type Store struct {
	js     func(ctx context.Context, tenant uint64) (jetstream.JetStream, error)
	mu     sync.Mutex
	opened map[uint64]*buckets
}

type buckets struct {
	kv  jetstream.KeyValue
	obj jetstream.ObjectStore
}

// New is a store over each tenant's JetStream (Projections.JetStreamFor).
func New(js func(ctx context.Context, tenant uint64) (jetstream.JetStream, error)) *Store {
	return &Store{js: js, opened: map[uint64]*buckets{}}
}

// Bucket is the tenant's KV bucket and object store name.
func Bucket(tenant uint64) string { return "mailstore_" + strconv.FormatUint(tenant, 10) }

func (s *Store) buckets(ctx context.Context, tenant uint64) (*buckets, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if b := s.opened[tenant]; b != nil {
		return b, nil
	}
	js, err := s.js(ctx, tenant)
	if err != nil {
		return nil, err
	}
	kv, err := js.CreateOrUpdateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: Bucket(tenant), History: 1,
		Description: "Mailboxes kept by Axiom (forge 26c-2): folders and messages"}))
	if err != nil {
		return nil, fmt.Errorf("mailstore: the bucket: %w", err)
	}
	obj, err := js.CreateOrUpdateObjectStore(ctx, natsd.Object(jetstream.ObjectStoreConfig{Bucket: Bucket(tenant),
		Description: "Raw messages of the mailboxes Axiom keeps (forge 26c-2), by SHA-256"}))
	if err != nil {
		return nil, fmt.Errorf("mailstore: the object store: %w", err)
	}
	b := &buckets{kv: kv, obj: obj}
	s.opened[tenant] = b
	return b, nil
}

// Account is one account's mailbox. An account id is a token: letters,
// digits, '-' and '_' (a connection id).
func (s *Store) Account(ctx context.Context, tenant uint64, account string) (*Account, error) {
	if account == "" || strings.ContainsAny(account, ".*> /") {
		return nil, fmt.Errorf("mailstore: %q is not an account id", account)
	}
	b, err := s.buckets(ctx, tenant)
	if err != nil {
		return nil, err
	}
	return &Account{b: b, id: account, now: time.Now}, nil
}

// Account is a mailbox: its folders and messages.
type Account struct {
	b   *buckets
	id  string
	now func() time.Time
}

// FolderKey is a folder name as a key token.
func FolderKey(name string) string { return base64.RawURLEncoding.EncodeToString([]byte(name)) }

func (a *Account) folderKey(name string) string { return "a." + a.id + ".f." + FolderKey(name) }
func (a *Account) msgPrefix(name string) string { return "a." + a.id + ".m." + FolderKey(name) + "." }
func (a *Account) msgKey(name string, uid uint32) string {
	return a.msgPrefix(name) + strconv.FormatUint(uint64(uid), 10)
}

// Folders are the account's folders, by name.
func (a *Account) Folders(ctx context.Context) ([]Folder, error) {
	var out []Folder
	err := a.scan(ctx, "a."+a.id+".f.*", func(v []byte) error {
		var f Folder
		if err := json.Unmarshal(v, &f); err != nil {
			return err
		}
		out = append(out, f)
		return nil
	})
	slices.SortFunc(out, func(x, y Folder) int { return strings.Compare(x.Name, y.Name) })
	return out, err
}

// Folder reads one folder, with the revision an update must expect.
func (a *Account) Folder(ctx context.Context, name string) (Folder, uint64, error) {
	e, err := a.b.kv.Get(ctx, a.folderKey(name))
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return Folder{}, 0, ErrNoFolder
	}
	if err != nil {
		return Folder{}, 0, err
	}
	var f Folder
	if err := json.Unmarshal(e.Value(), &f); err != nil {
		return Folder{}, 0, err
	}
	return f, e.Revision(), nil
}

// CreateFolder makes a folder with a new UIDVALIDITY.
func (a *Account) CreateFolder(ctx context.Context, name, role string) (Folder, error) {
	if name == "" {
		return Folder{}, errors.New("mailstore: a folder needs a name")
	}
	now := a.now()
	f := Folder{Name: name, Validity: validity(now), UIDNext: 1, Role: role, Subscribed: true, Created: now.UTC()}
	v, _ := json.Marshal(f)
	if _, err := a.b.kv.Create(ctx, a.folderKey(name), v); err != nil {
		if errors.Is(err, jetstream.ErrKeyExists) {
			return Folder{}, ErrFolderExists
		}
		return Folder{}, err
	}
	return f, nil
}

// validity is a UIDVALIDITY from the clock: seconds since 2020, so a
// folder made again later gets a larger one.
func validity(t time.Time) uint32 {
	v := t.Unix() - 1577836800
	if v < 1 {
		v = 1
	}
	return uint32(v)
}

// DeleteFolder removes a folder and its messages.
func (a *Account) DeleteFolder(ctx context.Context, name string) error {
	if _, _, err := a.Folder(ctx, name); err != nil {
		return err
	}
	msgs, err := a.Messages(ctx, name)
	if err != nil {
		return err
	}
	for _, m := range msgs {
		if err := a.b.kv.Delete(ctx, a.msgKey(name, m.UID)); err != nil && !errors.Is(err, jetstream.ErrKeyNotFound) {
			return err
		}
	}
	return a.b.kv.Delete(ctx, a.folderKey(name))
}

// RenameFolder moves a folder's messages to a new name, keeping their
// UIDs, under a new UIDVALIDITY (clients read it again).
func (a *Account) RenameFolder(ctx context.Context, from, to string) error {
	f, _, err := a.Folder(ctx, from)
	if err != nil {
		return err
	}
	nf := f
	nf.Name, nf.Validity = to, validity(a.now())
	if nf.Validity <= f.Validity {
		nf.Validity = f.Validity + 1
	}
	v, _ := json.Marshal(nf)
	if _, err := a.b.kv.Create(ctx, a.folderKey(to), v); err != nil {
		if errors.Is(err, jetstream.ErrKeyExists) {
			return ErrFolderExists
		}
		return err
	}
	msgs, err := a.Messages(ctx, from)
	if err != nil {
		return err
	}
	for _, m := range msgs {
		mv, _ := json.Marshal(m)
		if _, err := a.b.kv.Put(ctx, a.msgKey(to, m.UID), mv); err != nil {
			return err
		}
		_ = a.b.kv.Delete(ctx, a.msgKey(from, m.UID))
	}
	return a.b.kv.Delete(ctx, a.folderKey(from))
}

// SetSubscribed marks a folder subscribed or not.
func (a *Account) SetSubscribed(ctx context.Context, name string, on bool) error {
	return a.updateFolder(ctx, name, func(f *Folder) { f.Subscribed = on })
}

func (a *Account) updateFolder(ctx context.Context, name string, fn func(f *Folder)) error {
	for range 10 {
		f, rev, err := a.Folder(ctx, name)
		if err != nil {
			return err
		}
		fn(&f)
		v, _ := json.Marshal(f)
		if _, err := a.b.kv.Update(ctx, a.folderKey(name), v, rev); err == nil {
			return nil
		} else if !isConflict(err) {
			return err
		}
	}
	return fmt.Errorf("mailstore: folder %q kept changing", name)
}

func isConflict(err error) bool {
	var ae *jetstream.APIError
	return errors.Is(err, jetstream.ErrKeyExists) || (errors.As(err, &ae) && ae.ErrorCode == jetstream.JSErrCodeStreamWrongLastSequence)
}

// Messages are a folder's messages in UID order.
func (a *Account) Messages(ctx context.Context, name string) ([]Message, error) {
	var out []Message
	err := a.scan(ctx, a.msgPrefix(name)+"*", func(v []byte) error {
		var m Message
		if err := json.Unmarshal(v, &m); err != nil {
			return err
		}
		out = append(out, m)
		return nil
	})
	slices.SortFunc(out, func(x, y Message) int { return int(x.UID) - int(y.UID) })
	return out, err
}

// scan reads every current value under a subject filter in one watch.
func (a *Account) scan(ctx context.Context, filter string, fn func(v []byte) error) error {
	w, err := a.b.kv.Watch(ctx, filter, jetstream.IgnoreDeletes())
	if err != nil {
		return err
	}
	defer func() { _ = w.Stop() }()
	for {
		select {
		case e, ok := <-w.Updates():
			if !ok {
				return errors.New("mailstore: the watch ended")
			}
			if e == nil {
				return nil // the current values are all read
			}
			if err := fn(e.Value()); err != nil {
				return err
			}
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Append adds a message to a folder: the raw message once in the object
// store, a UID from the folder's UIDNext, and its metadata.
func (a *Account) Append(ctx context.Context, name string, raw []byte, flags []string, date time.Time) (Message, uint32, error) {
	sum := sha256.Sum256(raw)
	blob := hex.EncodeToString(sum[:])
	if err := a.b.keep(ctx, blob); err != nil {
		return Message{}, 0, err
	}
	if _, err := a.b.obj.GetInfo(ctx, blob); errors.Is(err, jetstream.ErrObjectNotFound) {
		if _, err := a.b.obj.Put(ctx, jetstream.ObjectMeta{Name: blob}, bytes.NewReader(raw)); err != nil {
			return Message{}, 0, err
		}
	} else if err != nil {
		return Message{}, 0, err
	}
	if date.IsZero() {
		date = a.now()
	}
	return a.add(ctx, name, Message{Blob: blob, Size: int64(len(raw)), Date: date.UTC(), Flags: flags, MessageID: messageID(raw)})
}

// add gives m the folder's next UID and stores it.
func (a *Account) add(ctx context.Context, name string, m Message) (Message, uint32, error) {
	for range 20 {
		f, rev, err := a.Folder(ctx, name)
		if err != nil {
			return Message{}, 0, err
		}
		uid := f.UIDNext
		f.UIDNext++
		v, _ := json.Marshal(f)
		if _, err := a.b.kv.Update(ctx, a.folderKey(name), v, rev); err != nil {
			if isConflict(err) {
				continue // another process took it: read again
			}
			return Message{}, 0, err
		}
		m.UID = uid
		mv, _ := json.Marshal(m)
		if _, err := a.b.kv.Create(ctx, a.msgKey(name, uid), mv); err != nil {
			return Message{}, 0, err
		}
		return m, f.Validity, nil
	}
	return Message{}, 0, fmt.Errorf("mailstore: folder %q kept changing", name)
}

// Copy adds a copy of a message to another folder, sharing its raw message.
func (a *Account) Copy(ctx context.Context, m Message, to string) (Message, uint32, error) {
	m.UID = 0
	return a.add(ctx, to, m)
}

// Raw reads a message's raw bytes.
func (a *Account) Raw(ctx context.Context, m Message) ([]byte, error) {
	r, err := natsd.GetObject(ctx, a.b.obj, m.Blob)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	return io.ReadAll(r)
}

// SetFlags changes one message's flags by fn, expecting the revision it
// read (so two processes' changes both land), and returns the new message.
func (a *Account) SetFlags(ctx context.Context, name string, uid uint32, fn func(flags []string) []string) (Message, error) {
	key := a.msgKey(name, uid)
	for range 10 {
		e, err := a.b.kv.Get(ctx, key)
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			return Message{}, ErrNoMessage
		}
		if err != nil {
			return Message{}, err
		}
		var m Message
		if err := json.Unmarshal(e.Value(), &m); err != nil {
			return Message{}, err
		}
		m.Flags = fn(slices.Clone(m.Flags))
		v, _ := json.Marshal(m)
		if _, err := a.b.kv.Update(ctx, key, v, e.Revision()); err == nil {
			return m, nil
		} else if !isConflict(err) {
			return Message{}, err
		}
	}
	return Message{}, fmt.Errorf("mailstore: message %d kept changing", uid)
}

// Remove deletes messages from a folder (their raw messages stay until a
// Sweep, as copies may share them).
func (a *Account) Remove(ctx context.Context, name string, uids ...uint32) error {
	for _, uid := range uids {
		if err := a.b.kv.Delete(ctx, a.msgKey(name, uid)); err != nil && !errors.Is(err, jetstream.ErrKeyNotFound) {
			return err
		}
	}
	return nil
}

// Watch signals on the returned channel whenever a folder or its messages
// change, in any process, until ctx ends. Signals are coalesced: one may
// stand for several changes.
func (a *Account) Watch(ctx context.Context, name string) (<-chan struct{}, error) {
	ws := make([]jetstream.KeyWatcher, 0, 2)
	for _, f := range []string{a.folderKey(name), a.msgPrefix(name) + "*"} {
		w, err := a.b.kv.Watch(ctx, f, jetstream.UpdatesOnly())
		if err != nil {
			for _, w := range ws {
				_ = w.Stop()
			}
			return nil, err
		}
		ws = append(ws, w)
	}
	out := make(chan struct{}, 1)
	signal := func() {
		select {
		case out <- struct{}{}:
		default:
		}
	}
	for _, w := range ws {
		go func() {
			defer func() { _ = w.Stop() }()
			for {
				select {
				case e, ok := <-w.Updates():
					if !ok {
						return
					}
					if e != nil {
						signal()
					}
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	return out, nil
}

// messageID reads the Message-ID header's value without its brackets.
func messageID(raw []byte) string {
	head := raw
	if i := bytes.Index(raw, []byte("\r\n\r\n")); i >= 0 {
		head = raw[:i]
	} else if i := bytes.Index(raw, []byte("\n\n")); i >= 0 {
		head = raw[:i]
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(head), "\r\n", "\n"), "\n") {
		k, v, ok := strings.Cut(line, ":")
		if ok && strings.EqualFold(strings.TrimSpace(k), "message-id") {
			return strings.Trim(strings.TrimSpace(v), "<>")
		}
	}
	return ""
}
