package story

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/files/kind"
	"github.com/SgtFlame/foundation/backend/features/text/docx"
	"github.com/SgtFlame/foundation/backend/features/text/epub"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
)

// A book to read by a link (forge 81n-4, 81n-5): a copy of it as an EPUB,
// which the link shows in the browser to somebody with no account. The link's
// pages are manuscript/share's.
const (
	ReadingCopyID = "manuscript.readingCopy"
	LinksQuery    = "story.links"
)

// LinkPath is where a reading link is opened: LinkPath and its token.
const LinkPath = "/b/"

// WriteEpub writes a book, or some of it, as an EPUB, as the caller reads
// it: with what WriteBook leaves out left out.
func WriteEpub(args features.ServiceArgs, d Deps, id string, o BookOptions) (docs.Exported, int, error) {
	b, err := loadBook(args, d, id)
	if err != nil {
		return docs.Exported{}, 0, err
	}
	return b.epub(args, d, o)
}

func (b *bookOut) epub(args features.ServiceArgs, d Deps, o BookOptions) (docs.Exported, int, error) {
	sections, words, err := b.sections(o)
	if err != nil {
		return docs.Exported{}, 0, err
	}
	book := epub.Book{Title: b.title(), Author: str(b.book["author"]), ID: b.outline.Book, Novel: true, Cover: b.cover(args, d)}
	book.Chapters = b.chapters(sections, nil)
	w, err := epub.Write(book)
	if err != nil {
		return docs.Exported{}, 0, fmt.Errorf("the book cannot be written as an EPUB: %v", err)
	}
	if len(w.Bytes) > epub.MaxBytes {
		return docs.Exported{}, 0, errors.New("the book is too large to send as one file: send some of its chapters")
	}
	return docs.Exported{Name: docs.FileName(b.title()) + ".epub", ContentType: kind.EPUB, Bytes: w.Bytes, Warnings: w.Warnings}, words, nil
}

// chapters are the sections as an EPUB has them: a page for each part and
// chapter, with its scenes on it. An edition may say more of each: named is
// asked for every section that has a place in the contents.
func (b *bookOut) chapters(sections []docx.BookSection, named func(id string, c *epub.Chapter, scene string)) []epub.Chapter {
	var out []epub.Chapter
	inPart := false
	for _, s := range sections {
		// a page with only an empty line holds nothing, so no break stands by it
		s.Doc.Content = docx.TrimBlank(prosemirror.RejectSuggestions(s.Doc).Content)
		if s.Level == 0 && len(out) > 0 {
			last := &out[len(out)-1]
			if len(s.Doc.Content) > 0 {
				anchor := ""
				// one document, so that its notes are numbered through
				if len(last.Doc.Content) > 0 {
					rule := prosemirror.Node{Type: "horizontalRule"}
					if named != nil {
						anchor = "s" + s.ID
						rule.Attrs = map[string]any{"anchor": anchor}
					}
					last.Doc.Content = append(last.Doc.Content, rule)
				}
				last.Doc.Content = append(last.Doc.Content, s.Doc.Content...)
				if named != nil {
					named(s.ID, last, anchor)
				}
			}
			continue
		}
		if s.Level == 0 && len(s.Doc.Content) == 0 {
			continue // nothing stands before the first chapter
		}
		c := epub.Chapter{ID: s.ID, Doc: prosemirror.Node{Type: "doc", Content: slices.Clone(s.Doc.Content)}}
		if n := len(s.Heading); n > 0 {
			c.Title, c.Above = s.Heading[n-1], strings.Join(s.Heading[:n-1], " ")
		}
		if s.Level == 1 {
			inPart = b.kind(s.ID) == manuscript.KindPart
		} else if s.Level == 2 && inPart && b.parent(s.ID) != b.outline.Book {
			c.Level = 1
		}
		out = append(out, c)
		if named != nil && s.Level > 0 {
			named(s.ID, &out[len(out)-1], "")
		}
	}
	return out
}

func (b *bookOut) section(id string) manuscript.Section {
	i := slices.IndexFunc(b.outline.Sections, func(s manuscript.Section) bool { return s.ID == id })
	if i < 0 {
		return manuscript.Section{}
	}
	return b.outline.Sections[i]
}

func (b *bookOut) kind(id string) string   { return b.section(id).Kind }
func (b *bookOut) parent(id string) string { return b.section(id).Parent }

// maxCover is the largest cover a book takes along.
const maxCover = 5 << 20

// cover is the book's cover, when it has one that an EPUB may hold.
func (b *bookOut) cover(args features.ServiceArgs, d Deps) []byte {
	raw := fileOf(args, d, b.book["cover"], maxCover)
	if !isCover(raw) {
		return nil
	}
	return raw
}

func isCover(raw []byte) bool {
	return bytes.HasPrefix(raw, []byte("\x89PNG\r\n\x1a\n")) || bytes.HasPrefix(raw, []byte{0xFF, 0xD8, 0xFF})
}

// fileOf is a file a record of the book holds, nil when it is gone or
// larger than most.
func fileOf(args features.ServiceArgs, d Deps, held any, most int64) []byte {
	ref, _ := held.(map[string]any)
	if ref == nil || d.Docs.Files == nil {
		return nil
	}
	in, _, ok, err := d.Docs.Files.Open(args.Context(), args.Principal.TenantID, str(ref["id"]))
	if err != nil || !ok {
		return nil
	}
	defer in.Close()
	raw, err := io.ReadAll(io.LimitReader(in, most+1))
	if err != nil || int64(len(raw)) > most {
		return nil
	}
	return raw
}

// Copy is a book made ready for a reader.
type Copy struct {
	File   records.FileRef
	Title  string
	Author string
	Volume string // the Volume of a book of the app
	Words  int
}

// ReadingCopy keeps a copy of a book, or of an EPUB file the caller
// uploaded, for a reading link. A copy of a book leaves the tenant, so it
// takes the right to write it.
func ReadingCopy(args features.ServiceArgs, d Deps, book, upload string, o BookOptions) (Copy, error) {
	ctx, p := args.Context(), args.Principal
	if d.Docs.Files == nil || p.Kind != features.PrincipalUser {
		return Copy{}, errors.New("a reading link is made by a person")
	}
	if upload != "" {
		by, ok, err := d.Docs.Files.Uploader(ctx, p.TenantID, upload)
		if err != nil || !ok || by != p.UserID {
			return Copy{}, errors.New("add the file again")
		}
		in, ref, ok, err := d.Docs.Files.Open(ctx, p.TenantID, upload)
		if err != nil || !ok {
			return Copy{}, errors.New("add the file again")
		}
		defer in.Close()
		raw, err := io.ReadAll(io.LimitReader(in, epub.MaxBytes+1))
		if err != nil {
			return Copy{}, err
		}
		if d.Epub == nil {
			return Copy{}, errors.New("EPUB files cannot be read here")
		}
		opened, err := d.Epub(ctx, raw)
		if err != nil {
			return Copy{}, err // in the reader's words, such as that it is locked
		}
		c := Copy{File: ref, Title: opened.Title, Author: opened.Author}
		for _, page := range opened.Pages {
			c.Words += page.Words
		}
		if c.Title == "" {
			c.Title = strings.TrimSuffix(ref.Name, ".epub")
		}
		return c, nil
	}
	b, err := loadBook(args, d, book)
	if err != nil {
		return Copy{}, err
	}
	volume := str(b.page["volume"])
	if !docs.MayPage(ctx, p, volume, b.page, "write") {
		return Copy{}, errors.New("only somebody who may write this book can send it by a link")
	}
	file, words, err := b.epub(args, d, o)
	if err != nil {
		return Copy{}, err
	}
	ref, err := d.Docs.Files.Put(ctx, p.TenantID, p.UserID, file.Name, file.ContentType, bytes.NewReader(file.Bytes), epub.MaxBytes)
	if err != nil {
		return Copy{}, err
	}
	return Copy{File: ref, Title: b.title(), Author: str(b.book["author"]), Volume: volume, Words: words}, nil
}

// signs is how the caller signs what they send: their name as others see it.
func signs(args features.ServiceArgs, d Deps) string {
	if d.Docs.Records.Users == nil {
		return ""
	}
	u := d.Docs.Records.Users(args.Principal.TenantID, []uint64{args.Principal.UserID})[args.Principal.UserID]
	return strings.TrimSpace(u.DisplayName)
}

// LinksView is the caller's reading links.
type LinksView struct {
	From  string     `json:"from"`  // who a new one is from, to begin with
	Links []LinkView `json:"links"` // the newest first, those taken back last
}

// LinkView is a reading link as its owner sees it.
type LinkView struct {
	ID       string   `json:"id"`
	Book     string   `json:"book"` // empty for a file from elsewhere
	Title    string   `json:"title"`
	To       string   `json:"to"`
	From     string   `json:"from"`
	URL      string   `json:"url"`      // empty when this server's address is not known
	Chapters []string `json:"chapters"` // empty for the whole book
	Words    int      `json:"words"`
	Download bool     `json:"download"`
	Ended    bool     `json:"ended"`
	OpenedAt string   `json:"openedAt"` // when it was last read; empty for never
	Percent  int      `json:"percent"`
	SentAt   string   `json:"sentAt"` // when its text was made
	Newer    bool     `json:"newer"`  // the book was written on since
	Gone     bool     `json:"gone"`   // the book is not there any more, or closed to the caller
	Many     bool     `json:"many"`   // for anybody: each browser keeps its own place, and nobody is told how far it is
	// Contents is what of the book can be sent, and Next the chapter after
	// the last one its readers have; both only while the link works.
	Contents []LinkChapter `json:"contents"`
	Next     *LinkChapter  `json:"next"`
}

// LinkChapter is a part or chapter of the book of a link.
type LinkChapter struct {
	OutChapter
	Sent bool `json:"sent"` // its readers have it
}

// sent is the book's parts and chapters with which of them a link has, and
// the written chapter that comes next.
func (b *bookOut) sent(only []string) ([]LinkChapter, *LinkChapter) {
	has := map[string]bool{}
	for _, s := range b.wanted(only) {
		has[s.ID] = true
	}
	out := []LinkChapter{}
	last := -1
	for i, c := range b.parts() {
		out = append(out, LinkChapter{OutChapter: c, Sent: has[c.ID]})
		if has[c.ID] {
			last = i
		}
	}
	for _, c := range out[last+1:] {
		if c.Kind != manuscript.KindPart && c.Words > 0 {
			return out, &c
		}
	}
	return out, nil
}

func when(v any) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, str(v))
	return t
}

// linksView is the caller's links of one book, or all of them.
func linksView(args features.ServiceArgs, d Deps, book string) (*LinksView, error) {
	q := data.Query{Entity: manuscript.EntityLink, Where: map[string]json.RawMessage{}}
	me, _ := json.Marshal(fmt.Sprint(args.Principal.UserID))
	q.Where["user"] = me
	got, err := find(args, d.Docs.Records, q)
	if err != nil {
		return nil, err
	}
	base := ""
	if d.Base != nil {
		base = strings.TrimSuffix(d.Base(args.Context(), args.Principal.TenantID), "/")
	}
	v := &LinksView{From: signs(args, d), Links: []LinkView{}}
	books := map[string]*bookOut{}
	for _, r := range got {
		of := str(r["book"])
		if book != "" && of != book {
			continue
		}
		percent, _ := r["percent"].(float64)
		words, _ := r["words"].(float64)
		l := LinkView{ID: str(r["_id"]), Book: of, Title: str(r["title"]), To: str(r["to"]), From: str(r["from"]), Chapters: strs(r["chapters"]), Words: int(words),
			Download: r["download"] == true, Ended: r["ended"] == true, OpenedAt: str(r["openedAt"]), Percent: int(percent), SentAt: str(r["sentAt"]), Many: r["many"] == true, Contents: []LinkChapter{}}
		if base != "" {
			l.URL = base + LinkPath + str(r["token"])
		}
		if of != "" {
			b, seen := books[of]
			if !seen {
				if b, err = loadBook(args, d, of); err != nil && !errors.Is(err, ErrNoBook) {
					return nil, err
				}
				books[of] = b
			}
			l.Gone = b == nil
			if b != nil {
				l.Newer = b.savedAfter(when(r["sentAt"]), l.Chapters)
				if !l.Ended {
					l.Contents, l.Next = b.sent(l.Chapters)
				}
			}
		}
		v.Links = append(v.Links, l)
	}
	slices.SortStableFunc(v.Links, func(a, b LinkView) int {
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

// savedAfter tells whether what a reader has of the book was written on
// after a time.
func (b *bookOut) savedAfter(at time.Time, only []string) bool {
	if len(only) == 0 && when(b.page["lastSavedAt"]).After(at) {
		return true
	}
	return slices.ContainsFunc(b.wanted(only), func(s manuscript.Section) bool { return when(s.SavedAt).After(at) })
}

func contributeLinks(reg *extensions.Registry, deps func() Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor:  extensions.Descriptor{ID: LinksQuery, Source: manuscript.AppID},
		Title:       "Reading links",
		Description: "The caller's reading links, each a copy of a book that one person, or anybody who has the link, reads in a browser with no account: {from (how the caller signs a new one), links: [{id, book, title, to, from, url, chapters (ids; empty for the whole book), words, download, ended, openedAt, percent (how far its reader is), sentAt (when its text was made), newer (the book was written on since), gone, many (for anybody: no one reader, so no percent), contents (the book's parts and chapters, each with sent), next (the chapter after the last one sent, or null)}]}, the newest first, those taken back last. For how far is my reader. Only the caller's own; params {book?}.",
		Params:      json.RawMessage(`{"type":"object","properties":{"book":{"type":"string","description":"Only a book's, by its page id; every link when left out"}}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"book":"0N3K"}`)},
		Model:       live.ModelNever,
		Run: func(f live.Feed) error {
			var p struct{ Book string }
			_ = json.Unmarshal(f.Params(), &p)
			return follow(f, deps(), func(args features.ServiceArgs, d Deps) (any, error) { return linksView(args, d, p.Book) }, manuscript.EntityLink)
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ReadingCopyID, Source: manuscript.AppID, Order: 1431}, Title: "Copy book for a reader", Category: "Writing",
		Description: "Makes the copy of a book that a reading link shows, as the run's principal: a book of Story Desk, or some of its chapters, as an EPUB without its notes, synopses, comments, open suggestions and scenes left out; or an EPUB file the principal uploaded, which is opened to see that it is one. The file is then given to manuscript.link.make or manuscript.link.text.",
		Example:     "Copy book for a reader with the book, then Send command manuscript.link.make with its file and title",
		Tags:        []string{"book", "novel", "manuscript", "epub", "share", "link", "reader"},
		Kinds:       []string{uinodes.KindHandler, livenodes.KindAction}, Effects: true, External: true,
		Sample: cognition.Values{"file": map[string]any{"id": "f1", "name": "The Salt Road.epub", "size": 412000.0, "contentType": kind.EPUB}, "title": "The Salt Road", "author": "Anna Writer", "volume": "1", "words": 91000.0, "ok": true, "error": ""},
		Pins: cognition.Pins{In: []cognition.Pin{
			cognition.ExecPin(cognition.Then, ""),
			{ID: "book", Name: "Book", Type: "string", Optional: true, Description: "The book's page id; empty for a file"},
			{ID: "chapters", Name: "Chapters", Type: "json", Optional: true, Description: "Only these parts and chapters, by id, with what is under them; the whole book when empty"},
			{ID: "file", Name: "File", Type: "json", Optional: true, Description: "An uploaded EPUB file, {id}, in place of a book"},
		}, Out: []cognition.Pin{
			cognition.ExecPin(cognition.Then, ""),
			cognition.DataPin("file", "File", "json", "The copy, {id, name, size, contentType}"),
			cognition.DataPin("title", "Title", "string", "The book's title"),
			cognition.DataPin("author", "Author", "string", "Its author as printed, or empty"),
			cognition.DataPin("volume", "Library", "string", "The Library the book is kept in, or empty for a file"),
			cognition.DataPin("words", "Words", "number", "How many words are in it"),
			cognition.DataPin("ok", "OK", "bool", "Whether it was made"),
			cognition.DataPin("error", "Error", "string", "Why not, in plain words"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			book, _ := cognition.Get[string](in, "book")
			file, _ := in["file"].(map[string]any)
			c, err := ReadingCopy(x.ServiceArgs, deps(), book, str(file["id"]), BookOptions{Only: strs(in["chapters"])})
			if err != nil {
				return cognition.Values{"file": nil, "title": "", "author": "", "volume": "", "words": 0.0, "ok": false, "error": err.Error()}, cognition.Then, nil
			}
			ref := map[string]any{"id": c.File.ID, "name": c.File.Name, "size": float64(c.File.Size), "contentType": c.File.ContentType}
			return cognition.Values{"file": ref, "title": c.Title, "author": c.Author, "volume": c.Volume, "words": float64(c.Words), "ok": true, "error": ""}, cognition.Then, nil
		},
	})
}
