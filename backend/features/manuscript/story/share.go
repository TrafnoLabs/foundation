package story

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
	nexusfiles "github.com/SgtFlame/foundation/backend/features/nexus/files"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/text/epub"
)

// A book, or some of its chapters, shared in a channel (forge 81n-2). What
// its author wants the channel to have is an msShare record in their own
// tenant, which nobody else reads; SendShare brings the channel's side, a
// copy of the chapters shared and nothing else, in step with it.
const (
	SharesQuery  = "story.shares"
	SendShareID  = "manuscript.sendShare"
	NextToGiveID = "manuscript.nextToShare"
)

// chosenOf is what of the book a share gives: nil for all of it.
func chosenOf(rec map[string]any) []string {
	if rec["all"] == true {
		return nil
	}
	return append(strs(rec["chapters"]), "none") // never everything by mistake
}

// units are the parts of a book that are shared one by one: its chapters,
// and what stands before and after them.
func units(list []manuscript.Section, book string) []manuscript.Section {
	return slices.DeleteFunc(slices.Clone(list), func(s manuscript.Section) bool {
		return s.ID == book || s.Kind != manuscript.KindChapter && s.Kind != manuscript.KindMatter
	})
}

// shareLabel says which of a book is shared, and of how many chapters.
func (b *bookOut) shareLabel(only []string) (string, int) {
	every, some := units(b.printed(), b.outline.Book), units(b.wanted(only), b.outline.Book)
	written := func(s manuscript.Section) bool { return s.Total == 0 }
	of := b.outline.Counts[manuscript.KindChapter]
	if only == nil || len(slices.DeleteFunc(slices.Clone(every), written)) == len(slices.DeleteFunc(slices.Clone(some), written)) {
		return "The whole book", of
	}
	chapters := slices.DeleteFunc(slices.Clone(some), func(s manuscript.Section) bool { return s.Kind != manuscript.KindChapter })
	switch n := len(chapters); {
	case n == 0:
		var names []string
		for _, s := range some {
			names = append(names, titled(s.Title))
		}
		return strings.Join(names, ", "), of
	case n == 1:
		s := chapters[0]
		label := fmt.Sprintf("Chapter %d of %d", s.Number, of)
		if t := strings.TrimSpace(s.Title); t != "" && !saysNumber.MatchString(t) {
			label += ": " + t
		}
		return label, of
	case chapters[n-1].Number-chapters[0].Number == n-1:
		return fmt.Sprintf("Chapters %d to %d of %d", chapters[0].Number, chapters[n-1].Number, of), of
	default:
		return fmt.Sprintf("%d of %d chapters", n, of), of
	}
}

// nextUnit is the first chapter with words after the last one shared, nil
// when there is none yet.
func (b *bookOut) nextUnit(only []string) *manuscript.Section {
	if only == nil {
		return nil
	}
	in := map[string]bool{}
	for _, s := range b.wanted(only) {
		in[s.ID] = true
	}
	list := units(b.printed(), b.outline.Book)
	from := 0
	for i, s := range list {
		if in[s.ID] {
			from = i + 1
		}
	}
	for i := from; i < len(list); i++ {
		if list[i].Total > 0 {
			return &list[i]
		}
	}
	return nil
}

type shareSend struct {
	Text     string   `json:"text"`
	Subject  string   `json:"subject"`
	Chapters []string `json:"chapters"`
}

func sendsOf(rec map[string]any) []shareSend {
	raw, _ := json.Marshal(rec["sends"])
	var out []shareSend
	_ = json.Unmarshal(raw, &out)
	return out
}

func number(v any) int { n, _ := v.(float64); return int(n) }

// shareOf is a share of the caller's, nil when they have none of that id.
func shareOf(args features.ServiceArgs, d Deps, id string) (map[string]any, error) {
	got, err := find(args, d.Docs.Records, data.Query{Entity: manuscript.EntityShare, Filter: oneOf("_id", []string{id})})
	if err != nil || id == "" || len(got) == 0 || str(got[0]["user"]) != fmt.Sprint(args.Principal.UserID) {
		return nil, err
	}
	return got[0], nil
}

// inTenant is the caller as they are in the tenant a share goes to.
func (d Deps) inTenant(args features.ServiceArgs, tenant string) (features.ServiceArgs, error) {
	if tenant == "" || tenant == strconv.FormatUint(args.Principal.TenantID, 10) {
		return args, nil
	}
	if d.Member == nil {
		return args, errors.New("global spaces cannot be reached here")
	}
	in, fail := d.Member(args, tenant)
	if fail != nil {
		return args, errors.New("you are in no global space any more")
	}
	if strconv.FormatUint(in.Principal.TenantID, 10) != tenant {
		return args, errors.New("that is not a space you are in")
	}
	return in, nil
}

func tenantOfShare(args features.ServiceArgs, rec map[string]any) uint64 {
	if n, err := strconv.ParseUint(str(rec["tenant"]), 10, 64); err == nil && n == features.GlobalTenantID {
		return n
	}
	return args.Principal.TenantID
}

// SendShare brings a channel in step with a share of the caller's, and
// keeps on the share how that went. It may be run again at any time.
func SendShare(args features.ServiceArgs, d Deps, id string) error {
	if d.Channels == nil || args.Principal.Kind != features.PrincipalUser {
		return errors.New("a book is shared by a person")
	}
	for try := 0; ; try++ {
		settle(args.Context(), d, args.Principal.TenantID)
		rec, err := shareOf(args, d, id)
		if err != nil {
			return err
		}
		if rec == nil {
			return errors.New("there is no such share")
		}
		kept := map[string]any{"rev": number(rec["rev"]), "at": time.Now().UTC().Format(time.RFC3339Nano)}
		err = sendShare(args, d, rec, kept)
		if errors.Is(err, nexusfiles.ErrBookChanged) && try < 5 {
			continue // another process is at the same; it is looked at again
		}
		if err != nil {
			kept["problem"] = err.Error()
		}
		if fail := keepShare(args, d, id, kept); fail != nil {
			return tryAgain{errors.New(fail.Message)}
		}
		settle(args.Context(), d, args.Principal.TenantID)
		// taken back or changed while it went out
		now, err2 := shareOf(args, d, id)
		if err2 != nil {
			return err2
		}
		if now == nil || number(now["rev"]) == number(rec["rev"]) || try >= 5 {
			return err
		}
	}
}

// tryAgain is a failure the job that sends a share is run again for.
type tryAgain struct{ error }

func (tryAgain) Retryable() bool { return true }

func keepShare(args features.ServiceArgs, d Deps, id string, kept map[string]any) *features.ServiceResponse {
	raw, _ := json.Marshal(kept)
	app := features.ServiceArgs{Ctx: args.Ctx, Meta: args.Meta, Principal: features.AppPrincipal(args.Principal.TenantID, manuscript.AppID)}
	res := d.Docs.Records.Bus.Execute(bus.Request{ServiceArgs: app, ID: "share-" + strconv.FormatUint(features.NewTSID(), 10), Type: "manuscript.share.kept", Target: id, Args: raw})
	if res.Common.Code < 300 {
		return nil
	}
	if len(res.Problems) > 0 {
		res.Common.Message = res.Problems[0].Message
	}
	return &res.Common
}

func settle(ctx context.Context, d Deps, tenant uint64) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_ = d.Docs.Records.Projections.Settle(ctx, tenant, data.Projector)
}

// saysLapsed is said to an author whose tenant has the writing app no more.
const saysLapsed = "sharing more waits: Story Desk is not part of your plan any more. What you shared stays, and you can still take it back"

// lapsed tells whether the caller's tenant has the writing app no more.
func lapsed(args features.ServiceArgs, d Deps) (bool, error) {
	if d.Offered == nil {
		return false, nil
	}
	has, err := d.Offered(args.Context(), args.Principal.TenantID)
	return !has && err == nil, err
}

func sendShare(args features.ServiceArgs, d Deps, rec map[string]any, kept map[string]any) error {
	ctx, p := args.Context(), args.Principal
	id := str(rec["_id"])
	at := nexusfiles.BookID(p.TenantID, id)
	channels := d.Channels()
	if rec["ended"] == true {
		if err := channels.TakeBack(ctx, tenantOfShare(args, rec), at, fmt.Sprint(p.UserID)); err != nil {
			return tryAgain{err}
		}
		return nil
	}
	// what is shared already stays, and may still be changed or taken back
	if number(rec["text"]) > number(rec["textDone"]) {
		if gone, err := lapsed(args, d); err != nil {
			return tryAgain{err}
		} else if gone {
			return errors.New(saysLapsed)
		}
	}
	e, err := editionByID(args, d, str(rec["edition"]))
	if err != nil {
		return errors.New("the edition it is shared from is not here any more")
	}
	if !docs.MayPage(ctx, p, str(e.b.page["volume"]), e.b.page, "write") {
		return errors.New("only somebody who may write this book can share it")
	}
	in, err := d.inTenant(args, str(rec["tenant"]))
	if err != nil {
		return err
	}
	only, sends := chosenOf(rec), sendsOf(rec)
	label, of := e.b.shareLabel(only)
	if label == "The whole book" {
		only = nil // with the pages after the text, now that it is read to its end
	}
	s := nexusfiles.Sharing{ID: at, Channel: str(rec["channel"]), Rev: number(rec["rev"]), Text: number(rec["text"]), Title: e.b.title(), Author: e.said("author"), Download: rec["download"] == true, Adult: rec["adult"] == true}
	for _, x := range sends {
		post := nexusfiles.BookPost{Text: strings.TrimSpace(x.Text), Subject: strings.TrimSpace(x.Subject)}
		if post.Text == "" { // said in notifications, where no card is
			what, _ := e.b.shareLabel(append(slices.Clone(x.Chapters), "none"))
			if len(x.Chapters) == 0 {
				what = "The whole book"
			}
			post.Text = e.b.title() + ": " + strings.ToLower(what[:1]) + what[1:]
		}
		s.Posts = append(s.Posts, post)
	}
	s.Make = func() (nexusfiles.BookCopy, error) {
		b, words, err := e.book(args, d, only)
		if err != nil {
			return nexusfiles.BookCopy{}, err
		}
		b.ID = at // the copy says nothing of the edition it was made from
		w, err := epub.Write(b)
		if err != nil {
			return nexusfiles.BookCopy{}, err
		}
		if len(w.Warnings) > 0 {
			return nexusfiles.BookCopy{}, errors.New("the book would not be whole: it " + strings.Join(w.Warnings, ", and "))
		}
		if len(w.Bytes) > epub.MaxBytes {
			return nexusfiles.BookCopy{}, fmt.Errorf("what you share is over %d MB with its pictures: share fewer chapters at once, or make some pictures smaller", epub.MaxBytes>>20)
		}
		c := nexusfiles.BookCopy{Bytes: w.Bytes, Label: label, Of: of, Words: words}
		for i, ch := range b.Chapters {
			if ch.ID == e.b.outline.Book {
				continue
			}
			c.Titles = append(c.Titles, nexusfiles.BookChapter{Key: shareKey(at, ch.ID), Title: titled(strings.TrimSpace(ch.Above + " " + ch.Title)), Part: w.Chapters[i], Message: strconv.Itoa(e.b.sentIn(sends, ch.ID))})
		}
		return c, nil
	}
	if err := channels.ShareBook(in, s); err != nil {
		return err
	}
	kept["label"], kept["of"] = label, of
	return nil
}

// shareKey names a chapter in a shared copy without saying which page of
// its author's it is.
func shareKey(book, section string) string {
	sum := sha256.Sum256([]byte(book + "/" + section))
	return hex.EncodeToString(sum[:6])
}

// sentIn is which card, from 1, gave a section first.
func (b *bookOut) sentIn(sends []shareSend, id string) int {
	for i, x := range sends {
		if len(x.Chapters) == 0 || slices.ContainsFunc(b.wanted(x.Chapters), func(s manuscript.Section) bool { return s.ID == id }) {
			return i + 1
		}
	}
	return 1
}

// SharesView is where the caller shared a book.
type SharesView struct {
	Shares []ShareView `json:"shares"` // the newest first, those taken back last
	// Lapsed is that the caller's tenant has the writing app no more, so
	// that nothing more is shared (forge 81n-3)
	Lapsed bool `json:"lapsed"`
}

// ShareView is a share as its author sees it.
type ShareView struct {
	ID        string         `json:"id"`
	Title     string         `json:"title"`
	Place     string         `json:"place"` // the channel, and its space
	Tenant    string         `json:"tenant"`
	Channel   string         `json:"channel"`
	All       bool           `json:"all"`
	Label     string         `json:"label"`
	Cards     int            `json:"cards"`
	Download  bool           `json:"download"`
	Adult     bool           `json:"adult"` // marked as for adults
	Ended     bool           `json:"ended"`
	Sending   bool           `json:"sending"` // on its way
	Problem   string         `json:"problem"`
	SharedAt  string         `json:"sharedAt"`
	Newer     bool           `json:"newer"` // the chapters shared were written on since
	Next      string         `json:"next"`  // when the next chapter goes by itself; empty for never
	Schedule  map[string]any `json:"schedule"`
	Note      string         `json:"note"` // what the schedule did last, when it shared nothing
	NextID    string         `json:"nextId"`
	NextTitle string         `json:"nextTitle"` // the next chapter with words; empty when there is none
	People    int            `json:"people"`    // how many opened it
	Opened    []ShareOpened  `json:"opened"`
	Gone      bool           `json:"gone"` // the book is not there any more
}

// ShareOpened is how many people opened a chapter.
type ShareOpened struct {
	Title string `json:"title"`
	Count int    `json:"count"`
}

func sharesView(args features.ServiceArgs, d Deps, book string) (*SharesView, error) {
	me, _ := json.Marshal(fmt.Sprint(args.Principal.UserID))
	got, err := find(args, d.Docs.Records, data.Query{Entity: manuscript.EntityShare, Where: map[string]json.RawMessage{"user": me}})
	if err != nil {
		return nil, err
	}
	v := &SharesView{Shares: []ShareView{}}
	if v.Lapsed, err = lapsed(args, d); err != nil {
		return nil, err
	}
	books := map[string]*bookOut{}
	for _, r := range got {
		of := str(r["book"])
		if book != "" && of != book {
			continue
		}
		schedule, _ := r["schedule"].(map[string]any)
		s := ShareView{ID: str(r["_id"]), Title: str(r["title"]), Place: str(r["place"]), Tenant: str(r["tenant"]), Channel: str(r["channel"]), All: r["all"] == true,
			Label: str(r["label"]), Cards: len(sendsOf(r)), Download: r["download"] == true, Adult: r["adult"] == true, Ended: r["ended"] == true, Sending: number(r["done"]) < number(r["rev"]),
			Problem: str(r["problem"]), SharedAt: str(r["sharedAt"]), Next: str(r["next"]), Schedule: schedule, Note: str(r["note"]), Opened: []ShareOpened{}}
		tenant, at := tenantOfShare(args, r), nexusfiles.BookID(args.Principal.TenantID, s.ID)
		var shared nexusfiles.Book
		here := false
		if d.Channels != nil && !s.Ended {
			if shared, here, err = d.Channels().SharedBook(args.Context(), tenant, at); err != nil {
				return nil, err
			}
			if here && shared.Ended { // taken back on its card
				s.Ended, s.Sending, s.Next, s.Problem = true, false, "", ""
			}
		}
		b, seen := books[of]
		if !seen {
			if b, err = loadBook(args, d, of); err != nil && !errors.Is(err, ErrNoBook) {
				return nil, err
			}
			books[of] = b
		}
		s.Gone = b == nil
		if b != nil && !s.Ended {
			only := chosenOf(r)
			if s.Label == "" {
				s.Label, _ = b.shareLabel(only)
			}
			s.Newer = !s.Sending && s.SharedAt != "" && b.savedAfter(when(r["textAt"]), only)
			if u := b.nextUnit(only); u != nil {
				s.NextID, s.NextTitle = u.ID, strings.Join(headingOf(*u, true), ": ")
			}
		}
		if here && !s.Ended {
			by, people, err := d.Channels().Openings(args.Context(), tenant, at)
			if err != nil {
				return nil, err
			}
			s.People = people
			for _, c := range shared.Chapters {
				s.Opened = append(s.Opened, ShareOpened{c.Title, by[c.Key]})
			}
		}
		v.Shares = append(v.Shares, s)
	}
	slices.SortStableFunc(v.Shares, func(a, b ShareView) int {
		if a.Ended != b.Ended {
			if a.Ended {
				return 1
			}
			return -1
		}
		return strings.Compare(b.ID, a.ID)
	})
	return v, nil
}

func contributeShares(reg *extensions.Registry, deps func() Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor:  extensions.Descriptor{ID: SharesQuery, Source: manuscript.AppID},
		Title:       "Books shared in channels",
		Description: "Where the caller shared a book, or some of its chapters, in a channel of Messaging (forge 81n-2): {shares: [{id, title, place, tenant, channel, all, label (such as Chapters 1 to 3 of 31), cards, download, adult (marked as for adults), ended, sending, problem, sharedAt, newer (what is shared was written on since), next (when the next chapter goes by itself), schedule, note, nextId, nextTitle (the next chapter with words), people (how many opened it), opened: [{title, count}] by chapter, gone}], lapsed (their tenant has Story Desk no more, so nothing more is shared)}, the newest first, those taken back last. It never says who opened one. Only the caller's own; params {book?}.",
		Params:      json.RawMessage(`{"type":"object","properties":{"book":{"type":"string","description":"Only a book's, by its page id; every one when left out"}}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"book":"0N3K"}`)},
		Model:       live.ModelNever,
		Run: func(f live.Feed) error {
			var p struct{ Book string }
			_ = json.Unmarshal(f.Params(), &p)
			// how many opened it is counted where the channel is
			also := []watched{{f.Args().Principal.TenantID, nexusfiles.EntityBookOpen}, {features.GlobalTenantID, nexusfiles.EntityBookOpen}, {f.Args().Principal.TenantID, nexusfiles.EntityBook}, {features.GlobalTenantID, nexusfiles.EntityBook}}
			return followIn(f, deps(), func(args features.ServiceArgs, d Deps) (any, error) { return sharesView(args, d, p.Book) }, also, manuscript.EntityShare)
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: SendShareID, Source: manuscript.AppID, Order: 1434}, Title: "Send book to its channel", Category: "Writing",
		Description: "Brings a channel in step with a share of a book (forge 81n-2), as the run's principal, whose share it is: posts the cards it lacks as them, puts the chapters shared, and nothing else of the book, where the channel is, replaces an older text, or deletes the copy of one taken back. How it went is kept on the share (manuscript.share.kept). Run it again at any time: nothing is posted twice.",
		Example:     "Send book to its channel in the job manuscript.share.make enqueues, with the share's id",
		Tags:        []string{"book", "novel", "manuscript", "epub", "share", "channel", "messaging"},
		Kinds:       []string{livenodes.KindAction}, Effects: true, External: true,
		Sample: cognition.Values{"ok": true, "error": ""},
		Pins: cognition.Pins{In: []cognition.Pin{
			cognition.ExecPin(cognition.Then, ""),
			{ID: "share", Name: "Share", Type: "string", Description: "The msShare, by id"},
		}, Out: []cognition.Pin{
			cognition.ExecPin(cognition.Then, ""),
			cognition.DataPin("ok", "OK", "bool", "Whether the channel has it"),
			cognition.DataPin("error", "Error", "string", "Why not, in plain words, as the share keeps it too"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			id, _ := cognition.Get[string](in, "share")
			err := SendShare(x.ServiceArgs, deps(), id)
			if again := (tryAgain{}); errors.As(err, &again) {
				return nil, "", again // the job runs again: a copy taken back must go
			}
			if err != nil {
				return cognition.Values{"ok": false, "error": err.Error()}, cognition.Then, nil
			}
			return cognition.Values{"ok": true, "error": ""}, cognition.Then, nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: NextToGiveID, Source: manuscript.AppID, Order: 1435}, Title: "Next chapter to share", Category: "Writing",
		Description: "The first chapter with words after the last one a share of a book gives its channel (forge 81n-2), as the run's principal, whose share it is.",
		Example:     "Next chapter to share, then Send command manuscript.share.next with its id",
		Tags:        []string{"book", "novel", "chapter", "share", "channel", "schedule"},
		Kinds:       []string{livenodes.KindAction}, Effects: true,
		Sample: cognition.Values{"chapter": "0N3L", "title": "Chapter 4: High water"},
		Pins: cognition.Pins{In: []cognition.Pin{
			cognition.ExecPin(cognition.Then, ""),
			{ID: "share", Name: "Share", Type: "string", Description: "The msShare, by id"},
		}, Out: []cognition.Pin{
			cognition.ExecPin(cognition.Then, ""),
			cognition.DataPin("chapter", "Chapter", "string", "The chapter's page id; empty when there is none yet"),
			cognition.DataPin("title", "Title", "string", "Its title as printed"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			none := cognition.Values{"chapter": "", "title": ""}
			id, _ := cognition.Get[string](in, "share")
			rec, err := shareOf(x.ServiceArgs, deps(), id)
			if err != nil {
				return nil, "", err
			}
			if rec == nil || rec["ended"] == true {
				return none, cognition.Then, nil
			}
			d := deps()
			if d.Channels != nil { // taken back on its card (forge 81n-3)
				if shared, ok, err := d.Channels().SharedBook(x.Context(), tenantOfShare(x.ServiceArgs, rec), nexusfiles.BookID(x.Principal.TenantID, id)); err != nil {
					return nil, "", err
				} else if ok && shared.Ended {
					return none, cognition.Then, nil
				}
			}
			b, err := loadBook(x.ServiceArgs, d, str(rec["book"]))
			if errors.Is(err, ErrNoBook) {
				return none, cognition.Then, nil
			}
			if err != nil {
				return nil, "", err
			}
			u := b.nextUnit(chosenOf(rec))
			if u == nil {
				return none, cognition.Then, nil
			}
			return cognition.Values{"chapter": u.ID, "title": strings.Join(headingOf(*u, true), ": ")}, cognition.Then, nil
		},
	})
}
