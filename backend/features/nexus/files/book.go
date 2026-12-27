package files

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/files/kind"
	"github.com/SgtFlame/foundation/backend/features/text/epub"
)

// A book, or some of its chapters, shared in a channel (forge 81n-2). The
// channel's tenant holds a copy of the chapters shared and nothing else of
// the book: its record (nexusBook) and the file it names, which only this
// package gives out, a page at a time, to whoever reads the book's card.
const (
	EntityBook     = "nexusBook"
	EntityBookOpen = "nexusBookOpen"
	// BookView is the view a book's message card names.
	BookView = "nexus.book"
	// BookScheme starts the source of a passage quoted from one.
	BookScheme = "workbench:nexusBook/"
)

// BookChapter is a chapter of a shared book. Its key says nothing of the
// chapter it is in its author's tenant.
type BookChapter struct {
	Key     string `json:"key"`
	Title   string `json:"title"`
	Part    int    `json:"part"`    // which file of the book it is, from 0
	Message string `json:"message"` // the card that shared it
}

// Book is a shared book's record.
type Book struct {
	Channel  string        `json:"channel"`
	Space    string        `json:"space"` // the channel's, for its author's page there
	Private  bool          `json:"private"`
	Part     string        `json:"part"` // a group conversation's, of its last card
	User     string        `json:"user"`
	Title    string        `json:"title"`
	Author   string        `json:"author"`
	Label    string        `json:"label"` // which of it is shared, such as Chapters 1 to 3 of 31
	Of       int           `json:"of"`
	Words    int           `json:"words"`
	Chapters []BookChapter `json:"chapters"`
	Messages []string      `json:"messages"` // its cards, the first one first
	// File is where the copy is in the object store: text, so that the
	// records' file route never gives it.
	File     string `json:"file"`
	Download bool   `json:"download"`
	Adult    bool   `json:"adult"` // its card says so before it opens
	Ended    bool   `json:"ended"`
	Rev      int    `json:"rev"`  // which change of its author's it shows
	Text     int    `json:"text"` // and which of them its copy was made for
}

// BookPost is a card its author posts with the book.
type BookPost struct {
	Text    string
	Subject string // for a channel of posts
}

// BookCopy is what is shared, made ready.
type BookCopy struct {
	Bytes  []byte
	Label  string
	Of     int
	Words  int
	Titles []BookChapter // Message is which post, from 1, as text
}

// Sharing is what an author wants a channel to have of a book.
type Sharing struct {
	ID            string // BookID
	Channel       string
	Rev           int // counts its author's changes
	Text          int // the last of them that needs a new copy
	Title, Author string
	Download      bool
	Adult         bool
	Posts         []BookPost
	// Make makes the copy, asked for only when the channel's is older.
	Make func() (BookCopy, error)
}

// BookID names a shared book in the channel's tenant from its author's own
// record, so that it cannot be aimed at another author's.
func BookID(tenant uint64, share string) string {
	sum := sha256.Sum256([]byte(strconv.FormatUint(tenant, 10) + "/" + share))
	return "bk" + hex.EncodeToString(sum[:12])
}

// ErrBookChanged is that somebody else changed the shared book meanwhile.
var ErrBookChanged = errors.New("the book was changed in the channel at the same time")

func (d Deps) command(args features.ServiceArgs, id, command, target string, body any) *features.ServiceResponse {
	raw, err := json.Marshal(body)
	if err != nil {
		return args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	if id == "" {
		id = "book-" + strconv.FormatUint(features.NewTSID(), 10)
	}
	res := d.Records.Bus.Execute(bus.Request{ServiceArgs: args, ID: id, Type: command, Target: target, Args: raw})
	if res.Common.Code < 300 {
		return nil
	}
	if len(res.Problems) > 0 {
		res.Common.Message = res.Problems[0].Message
	}
	return &res.Common
}

func (d Deps) settle(ctx context.Context, tenant uint64) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_ = d.Records.Projections.Settle(ctx, tenant, data.Projector)
}

func bookOf(r data.Record) (b Book, seq uint64, err error) {
	raw, err := json.Marshal(r)
	if err == nil {
		err = json.Unmarshal(raw, &b)
	}
	_ = json.Unmarshal(r["_seq"], &seq)
	return b, seq, err
}

// SharedBook is a shared book as the service reads it; ok is false when
// there is none.
func (d Deps) SharedBook(ctx context.Context, tenant uint64, id string) (b Book, ok bool, err error) {
	r, err := d.read(ctx, tenant, EntityBook, id)
	if err != nil || r == nil {
		return Book{}, false, err
	}
	b, _, err = bookOf(r)
	return b, err == nil, err
}

// ShareBook brings a channel in step with what an author wants it to have,
// as args' person in the channel's tenant. It may be run again at any time,
// by several processes at once: each card is posted once and the copy
// replaced once. Posting is what decides whether the person may share there,
// so the copy goes only after the card is posted.
func (d Deps) ShareBook(args features.ServiceArgs, s Sharing) error {
	ctx, p := args.Context(), args.Principal
	if len(s.Posts) == 0 {
		return errors.New("there is nothing to post")
	}
	me := strconv.FormatUint(p.UserID, 10)
	svc := service(ctx, p.TenantID)
	d.settle(ctx, p.TenantID)
	r, err := d.read(ctx, p.TenantID, EntityBook, s.ID)
	if err != nil {
		return err
	}
	had, seq, err := Book{}, uint64(0), error(nil)
	if r != nil {
		if had, seq, err = bookOf(r); err != nil {
			return err
		}
		if had.User != me {
			return errors.New("that book is somebody else's")
		}
		if had.Ended {
			return errors.New("the book was taken back")
		}
	}
	ch, _, err := data.Get(args, d.Records, entityChannel, s.Channel)
	if err != nil || ch == nil || !authz.Check(ctx, p, "record.read", records.Resource(p, entityChannel)).Allowed {
		return errors.New("there is no such channel, or you are not in it")
	}
	fresh := r == nil || had.File == "" || had.Text < s.Text
	var c BookCopy
	if fresh {
		if c, err = s.Make(); err != nil {
			return err
		}
	}
	b := had
	b.Channel, b.Private, b.User = s.Channel, yes(ch, "private"), me
	b.Space, b.Title, b.Author, b.Download, b.Adult = spaceOf(ch), s.Title, s.Author, s.Download, s.Adult
	b.Messages = []string{}
	for i := range s.Posts {
		b.Messages = append(b.Messages, fmt.Sprintf("%s-%d", s.ID, i+1))
	}
	if r == nil { // the cards need it; it has no text yet
		b.Chapters = []BookChapter{}
		b.Label = c.Label
		if fail := d.command(svc, "", "record.create", s.ID, map[string]any{"entity": EntityBook, "values": b}); fail != nil {
			return ErrBookChanged // another process made it just now
		}
		d.settle(ctx, p.TenantID)
		if r, err = d.read(ctx, p.TenantID, EntityBook, s.ID); err != nil || r == nil {
			return fmt.Errorf("the shared book was not kept: %v", err)
		}
		if _, seq, err = bookOf(r); err != nil {
			return err
		}
	}
	for i, post := range s.Posts {
		at := b.Messages[i]
		if m, err := d.read(ctx, p.TenantID, entityMessage, at); err != nil {
			return err
		} else if m != nil {
			continue
		}
		body := map[string]any{"channel": s.Channel, "text": post.Text, "card": map[string]any{"entity": EntityBook, "id": s.ID, "view": BookView}}
		if post.Subject != "" {
			body["subject"] = post.Subject
		}
		if fail := d.command(args, "post-"+at, "nexus.message.post", at, body); fail != nil {
			if had.File == "" && i == 0 { // nothing of it was ever here
				_ = d.command(svc, "", "record.delete", s.ID, map[string]any{"entity": EntityBook})
			}
			return errors.New(fail.Message)
		}
	}
	if !fresh && had.Rev >= s.Rev {
		return nil
	}
	b.Rev = s.Rev
	if fresh {
		ref, err := d.Files.Put(ctx, p.TenantID, p.UserID, "book.epub", kind.EPUB, bytes.NewReader(c.Bytes), epub.MaxBytes)
		if err != nil {
			return err
		}
		if m, err := d.read(ctx, p.TenantID, entityMessage, b.Messages[len(b.Messages)-1]); err == nil && m != nil && string(m["part"]) != "null" {
			b.Part = text(m, "part")
		}
		b.File, b.Text, b.Label, b.Of, b.Words, b.Chapters = ref.ID, s.Text, c.Label, c.Of, c.Words, c.Titles
		for i := range b.Chapters {
			n, _ := strconv.Atoi(b.Chapters[i].Message)
			b.Chapters[i].Message = b.Messages[min(max(n, 1), len(b.Messages))-1]
		}
	}
	if fail := d.command(svc, "", "record.update", s.ID, map[string]any{"entity": EntityBook, "set": b, "expect": seq}); fail != nil {
		if fresh {
			_ = d.Files.Delete(context.WithoutCancel(ctx), p.TenantID, b.File)
		}
		if fail.Code == http.StatusConflict || fail.ErrorCode == "record_changed" {
			return ErrBookChanged
		}
		return errors.New(fail.Message)
	}
	if fresh && had.File != "" {
		if err := d.Files.Delete(context.WithoutCancel(ctx), p.TenantID, had.File); err != nil {
			log.Warn(ctx, "the text of a shared book that was replaced is still kept: %v", err)
		}
	}
	d.settle(ctx, p.TenantID)
	return nil
}

// TakeBack ends a shared book at once and deletes the copy. It needs no
// place in the channel, which its author may have left.
func (d Deps) TakeBack(ctx context.Context, tenant uint64, id, user string) error {
	svc := service(ctx, tenant)
	for range 5 {
		d.settle(ctx, tenant)
		r, err := d.read(ctx, tenant, EntityBook, id)
		if err != nil || r == nil {
			return err
		}
		b, seq, err := bookOf(r)
		if err != nil {
			return err
		}
		if b.User != user {
			return errors.New("that book is somebody else's")
		}
		if b.Ended && b.File == "" {
			return nil
		}
		// the file's name goes only once the file has, so that a run that
		// stops between the two is finished by the next
		if !b.Ended {
			set := map[string]any{"ended": true, "chapters": []any{}, "label": "", "of": 0, "words": 0}
			if d.command(svc, "", "record.update", id, map[string]any{"entity": EntityBook, "set": set, "expect": seq}) != nil {
				continue
			}
		}
		if b.File != "" {
			if err := d.Files.Delete(ctx, tenant, b.File); err != nil {
				return err
			}
		}
		if fail := d.command(svc, "", "record.update", id, map[string]any{"entity": EntityBook, "set": map[string]any{"file": ""}}); fail != nil {
			return errors.New(fail.Message)
		}
		d.settle(ctx, tenant)
		return nil
	}
	return ErrBookChanged
}

var errNoBook = refusal{status: http.StatusNotFound, code: "book_not_found", message: "This book is not here any more, or it is not shared with you."}

// OpenBook gives a shared book to a person who may read it: who reads the
// book and one of its cards, and whose role in its space lets them open
// files. It is asked for every page.
func (d Deps) OpenBook(ctx context.Context, p features.Principal, id string) (Book, error) {
	args := features.ServiceArgs{Ctx: ctx, Principal: p}
	find := func(entity string, ids []string) []data.Record {
		if !authz.Check(ctx, p, "record.read", records.Resource(p, entity)).Allowed {
			return nil
		}
		raw, _ := json.Marshal(ids)
		res, err := data.Find(args, d.Records, data.Query{Entity: entity, Filter: &data.Filter{Field: "_id", Op: "in", Value: raw}, Limit: len(ids)})
		if err != nil {
			return nil
		}
		return res.Records
	}
	got := find(EntityBook, []string{id})
	if len(got) == 0 {
		return Book{}, errNoBook
	}
	b, _, err := bookOf(got[0])
	if err != nil {
		return Book{}, err
	}
	if b.Ended {
		return Book{}, refusal{status: http.StatusGone, code: "book_ended", message: "The author has taken this book back."}
	}
	cards := slices.DeleteFunc(find(entityMessage, b.Messages), func(m data.Record) bool { return yes(m, "deleted") })
	if len(cards) == 0 {
		return Book{}, errNoBook
	}
	if err := (Guard{func() Deps { return d }}).OpenFile(args, d.Records, entityMessage, cards[0]); err != nil {
		return Book{}, err
	}
	if b.File == "" {
		return Book{}, refusal{status: http.StatusNotFound, code: "book_not_ready", message: "The book is on its way here. Try again in a minute."}
	}
	return b, nil
}

func (d Deps) openCopy(ctx context.Context, tenant uint64, b Book) (io.ReadCloser, error) {
	content, _, ok, err := d.Files.Open(ctx, tenant, b.File)
	if err == nil && !ok {
		err = errNoBook
	}
	return content, err
}

// chapter is the chapter a file of the book belongs to, nil before the first.
func (b Book) chapter(part int) *BookChapter {
	var at *BookChapter
	for i := range b.Chapters {
		if b.Chapters[i].Part <= part {
			at = &b.Chapters[i]
		}
	}
	return at
}

// noteOpened marks a chapter opened by a person, for its author to see how
// many have; who they are is shown to nobody.
func (d Deps) noteOpened(ctx context.Context, p features.Principal, id string, b Book, part int) {
	c := b.chapter(part)
	me := strconv.FormatUint(p.UserID, 10)
	if c == nil || b.User == me {
		return
	}
	target := id + "-" + me
	r, err := d.read(ctx, p.TenantID, EntityBookOpen, target)
	if err != nil {
		return
	}
	svc := service(ctx, p.TenantID)
	if r == nil {
		if d.command(svc, "", "record.create", target, map[string]any{"entity": EntityBookOpen, "values": map[string]any{"book": id, "user": me, "chapters": []string{c.Key}}}) == nil {
			return
		}
	} else {
		var had []string
		_ = json.Unmarshal(r["chapters"], &had)
		if slices.Contains(had, c.Key) {
			return
		}
	}
	// added to, so that two pages opened at once are both kept
	if fail := d.command(svc, "", "record.addTo", target, map[string]any{"entity": EntityBookOpen, "field": "chapters", "items": []string{c.Key}}); fail != nil {
		log.Warn(ctx, "a chapter opened was not counted: %s", fail.Message)
	}
}

// Openings is how many people opened each chapter of a shared book, by key,
// and how many opened any.
func (d Deps) Openings(ctx context.Context, tenant uint64, id string) (map[string]int, int, error) {
	by, people := map[string]int{}, 0
	raw, _ := json.Marshal(id)
	q := data.Query{Entity: EntityBookOpen, Where: map[string]json.RawMessage{"book": raw}, Limit: 500}
	for {
		res, err := data.Find(service(ctx, tenant), d.Records, q)
		if err != nil {
			return nil, 0, err
		}
		for _, r := range res.Records {
			people++
			var keys []string
			_ = json.Unmarshal(r["chapters"], &keys)
			slices.Sort(keys)
			for _, k := range slices.Compact(keys) {
				by[k]++
			}
		}
		if res.Next == "" || len(res.Records) == 0 {
			return by, people, nil
		}
		q.Cursor = res.Next
	}
}

// quoteBook posts a passage of a shared book in the thread of the card that
// shared its chapter, as the person reading.
func (d Deps) quoteBook(ctx context.Context, p features.Principal, id string, b Book, q bookPassage) error {
	card := b.Messages[0]
	title := b.Title
	heading := []string{}
	if c := b.chapter(q.Part); c != nil {
		card = c.Message
		title += " › " + c.Title
		heading = append(heading, c.Title)
	}
	source := fmt.Sprintf("%s%s?page=%d&at=%d", BookScheme, id, q.Page, q.Block)
	args := features.ServiceArgs{Ctx: ctx, Principal: p}
	fail := d.command(args, "", "nexus.message.post", strconv.FormatUint(features.NewTSID(), 10), map[string]any{
		"channel": b.Channel, "parent": card, "text": strings.TrimSpace(q.Words),
		"docQuote": map[string]any{"source": source, "title": title, "text": q.Text, "headingPath": heading}})
	if fail != nil {
		return refusal{status: int(fail.Code), code: fail.ErrorCode, message: fail.Message}
	}
	return nil
}

type bookPassage struct {
	Part, Page, Block int
	Text, Words       string
}
