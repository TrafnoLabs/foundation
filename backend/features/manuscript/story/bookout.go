package story

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/text/docx"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
)

// The book out (forge 81d-1): a book as one Word file, what is worth a look
// before it goes, and how much of it an AI wrote. A book needs no story
// bible for this, so it is read by itself.
const (
	BookOutQuery = "story.bookOut"
	WriteBookID  = "manuscript.writeBook"
)

// ErrNoBook says that there is no such book for the reader.
var ErrNoBook = errors.New("there is no such book")

type bookOut struct {
	page    map[string]any // the book's own
	book    map[string]any // what is said about it
	outline manuscript.Outline
	files   map[string]string // each page's document, by id
	fromAI  map[string]int    // words of each section an AI wrote
}

func loadBook(args features.ServiceArgs, d Deps, id string) (*bookOut, error) {
	if id == "" || id == "none" {
		return nil, ErrNoBook
	}
	books, err := find(args, d.Docs.Records, data.Query{Entity: manuscript.EntityBook, Filter: oneOf("_id", []string{id}), Fields: []string{"author", "number", "cover", "trashed"}})
	if err != nil {
		return nil, err
	}
	under, _ := json.Marshal(id)
	pages, err := find(args, d.Docs.Records, data.Query{Entity: docs.EntityPage, Fields: pageFields, Filter: &data.Filter{Or: []data.Filter{
		*oneOf("_id", []string{id}), {Field: "ancestors", Op: "contains", Value: under}}}})
	if err != nil {
		return nil, err
	}
	pages = slices.DeleteFunc(pages, func(p map[string]any) bool { return p["trashedAt"] != nil })
	at := slices.IndexFunc(pages, func(p map[string]any) bool { return str(p["_id"]) == id })
	if len(books) == 0 || at < 0 {
		return nil, ErrNoBook
	}
	sections, err := find(args, d.Docs.Records, data.Query{Entity: manuscript.EntitySection, Filter: oneOf("book", []string{id})})
	if err != nil {
		return nil, err
	}
	b := &bookOut{page: pages[at], book: books[0], outline: manuscript.Outlines([]string{id}, pages, sections)[0], files: map[string]string{}, fromAI: map[string]int{}}
	for _, s := range sections {
		ai, _ := s["fromAI"].(map[string]any)
		list, _ := ai["list"].([]any)
		for _, x := range list {
			if m, ok := x.(map[string]any); ok {
				n, _ := m["words"].(float64)
				b.fromAI[str(s["_id"])] += int(n)
			}
		}
	}
	dirs := map[string]string{}
	for _, p := range pages {
		volume := str(p["volume"])
		if _, has := dirs[volume]; !has {
			dirs[volume], _ = docs.VolumeDir(d.Docs.Root, args.Principal, volume)
		}
		if dirs[volume] != "" {
			b.files[str(p["_id"])] = filepath.Join(dirs[volume], docs.PagesFolder, str(p["_id"])+".doc.json")
		}
	}
	return b, nil
}

// printed are the pages of the book as it is printed: its own first, which
// holds no more than what stands before the first chapter.
func (b *bookOut) printed() []manuscript.Section {
	own, _ := b.page["words"].(float64)
	out := []manuscript.Section{{ID: b.outline.Book, InBook: true, Words: int(own)}}
	for _, s := range b.outline.Sections {
		if s.InBook {
			out = append(out, s)
		}
	}
	return out
}

func (b *bookOut) title() string { return titled(str(b.page["title"])) }

// look is what the text of one page shows without a model: what is still
// open in it, and what an editor's first pass takes out.
type look struct {
	suggestions, spaces, straight, curly int
	pictures                             []picLook
}

// picLook is a picture in the text (forge 81d-2).
type picLook struct {
	alt     string
	bytes   int  // of its file
	outside bool // an address elsewhere, which a book cannot hold
}

var looks = struct {
	sync.Mutex
	files map[string]looked
}{files: map[string]looked{}}

type looked struct {
	at   time.Time
	size int64
	look look
}

var twoSpaces = regexp.MustCompile(`\S {2,}\S`)

// lookAt looks at a page's document; what it saw is kept until the file
// changes, since a check is read again with each save.
func lookAt(path string) look {
	info, err := os.Stat(path)
	if err != nil {
		return look{}
	}
	looks.Lock()
	kept, ok := looks.files[path]
	looks.Unlock()
	if ok && kept.at.Equal(info.ModTime()) && kept.size == info.Size() {
		return kept.look
	}
	doc, err := readDoc(path)
	if err != nil {
		return look{}
	}
	var l look
	open := map[string]bool{}
	var walk func(n prosemirror.Node)
	walk = func(n prosemirror.Node) {
		if n.Type == "image" {
			src := str(n.Attrs["src"])
			_, data, held := strings.Cut(src, ";base64,")
			l.pictures = append(l.pictures, picLook{alt: strings.TrimSpace(str(n.Attrs["alt"])), bytes: len(data) * 3 / 4, outside: !held || !strings.HasPrefix(src, "data:image/")})
		}
		for _, m := range n.Marks {
			if m.Type == prosemirror.MarkInsertion || m.Type == prosemirror.MarkDeletion {
				open[str(m.Attrs["id"])] = true
			}
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	walk(doc)
	l.suggestions = len(open)
	text := prosemirror.PlainText(doc)
	l.spaces = len(twoSpaces.FindAllStringIndex(text, -1))
	for _, r := range text {
		switch r {
		case '"', '\'':
			l.straight++
		case '“', '”', '‘', '’':
			l.curly++
		}
	}
	looks.Lock()
	defer looks.Unlock()
	if len(looks.files) > 20_000 {
		clear(looks.files)
	}
	looks.files[path] = looked{info.ModTime(), info.Size(), l}
	return l
}

func readDoc(path string) (prosemirror.Node, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return prosemirror.Node{}, err
	}
	return prosemirror.Parse(raw)
}

// BookOutView is a book about to go out.
type BookOutView struct {
	Book     string       `json:"book"`
	Title    string       `json:"title"`
	Author   string       `json:"author"` // as it is printed; empty when nobody said
	Words    int          `json:"words"`
	About    string       `json:"about"` // as a title page has it
	Chapters []OutChapter `json:"chapters"`
	Left     OutLeft      `json:"left"`
	Checks   []OutCheck   `json:"checks"`
	AI       OutAI        `json:"ai"`
	Contact  OutContact   `json:"contact"`
}

// OutChapter is a part, chapter or piece of front and back matter that can
// be sent by itself.
type OutChapter struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Kind   string `json:"kind"`
	Number int    `json:"number"`
	Words  int    `json:"words"` // with what is under it
	In     string `json:"in"`    // the part it is in, by id
}

// OutLeft is what is written but not in the printed book.
type OutLeft struct {
	Scenes int `json:"scenes"`
	Words  int `json:"words"`
}

// OutCheck is one thing worth a look before a book goes out. It never
// stops anybody.
type OutCheck struct {
	Kind   string    `json:"kind"` // comments, suggestions, ideas, quotes or spaces
	Text   string    `json:"text"`
	Count  int       `json:"count"`
	Scenes []OutSeen `json:"scenes"` // the first of them, in the order they are read
	More   int       `json:"more"`   // how many scenes there was no room for
}

// OutSeen is where something was seen.
type OutSeen struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Count int    `json:"count"`
}

// OutAI is how much of the book came from an AI's suggestions, when they
// were accepted.
type OutAI struct {
	Words  int       `json:"words"`
	Text   string    `json:"text"`
	Scenes []OutSeen `json:"scenes"`
}

// OutContact is how to reach the author who is asking.
type OutContact struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	Email   string `json:"email"`
	Phone   string `json:"phone"`
}

// mostSeen is how many scenes a check names.
const mostSeen = 12

func contactOf(args features.ServiceArgs, d Deps) OutContact {
	got, err := find(args, d.Docs.Records, data.Query{Entity: manuscript.EntityAuthor, Filter: oneOf("_id", []string{strconv.FormatUint(uint64(args.Principal.UserID), 10)})})
	if err != nil || len(got) == 0 {
		return OutContact{}
	}
	return OutContact{Name: str(got[0]["name"]), Address: str(got[0]["address"]), Email: str(got[0]["email"]), Phone: str(got[0]["phone"])}
}

// openComments are how many threads nobody resolved, by page.
func openComments(args features.ServiceArgs, d Deps, pages []string) (map[string]int, error) {
	out := map[string]int{}
	got, err := find(args, d.Docs.Records, data.Query{Entity: docs.EntityComment, Filter: oneOf("page", pages), Fields: []string{"page", "thread", "resolved"}})
	for _, c := range got {
		if str(c["thread"]) == "" && c["resolved"] != true {
			out[str(c["page"])]++
		}
	}
	return out, err
}

func bookOutView(args features.ServiceArgs, d Deps, id string) (*BookOutView, error) {
	b, err := loadBook(args, d, id)
	if err != nil {
		return nil, err
	}
	v := &BookOutView{Book: id, Title: b.title(), Author: str(b.book["author"]), Words: b.outline.Words, About: about(b.outline.Words),
		Chapters: []OutChapter{}, Checks: []OutCheck{}, AI: OutAI{Scenes: []OutSeen{}}, Contact: contactOf(args, d)}
	printed := b.printed()
	v.Chapters = b.parts()
	for _, s := range b.outline.Sections {
		if !s.InBook {
			if s.Words > 0 {
				v.Left.Scenes++
				v.Left.Words += s.Words
			}
		}
	}

	pages := make([]string, len(printed))
	for i, s := range printed {
		pages[i] = s.ID
	}
	comments, err := openComments(args, d, pages)
	if err != nil {
		return nil, err
	}
	seen := make([]look, len(printed))
	straight, curly := 0, 0
	for i, s := range printed {
		seen[i] = lookAt(b.files[s.ID])
		straight, curly = straight+seen[i].straight, curly+seen[i].curly
	}
	check := func(kind string, count func(i int, s manuscript.Section) int, say func(n, scenes int) string) {
		c, scenes := OutCheck{Kind: kind, Scenes: []OutSeen{}}, 0
		for i, s := range printed {
			n := count(i, s)
			if n == 0 {
				continue
			}
			c.Count += n
			scenes++
			if len(c.Scenes) < mostSeen {
				title := titled(s.Title)
				if s.ID == id {
					title = b.title()
				}
				c.Scenes = append(c.Scenes, OutSeen{s.ID, title, n})
			}
		}
		if scenes > 0 {
			c.More = scenes - len(c.Scenes)
			c.Text = say(c.Count, scenes)
			v.Checks = append(v.Checks, c)
		}
	}
	check("comments", func(_ int, s manuscript.Section) int { return comments[s.ID] }, func(n, _ int) string {
		return some(n, "comment is", "comments are") + " still open. No comment goes out with the book"
	})
	check("suggestions", func(i int, _ manuscript.Section) int { return seen[i].suggestions }, func(n, _ int) string {
		return some(n, "suggestion waits", "suggestions wait") + " for an answer. The book goes out as if each were turned down"
	})
	check("ideas", func(_ int, s manuscript.Section) int {
		if s.Kind == manuscript.KindScene && s.Status == "idea" {
			return 1
		}
		return 0
	}, func(n, _ int) string { return some(n, "scene is", "scenes are") + " still an idea" })
	if straight > 0 && curly > 0 {
		odd, what := func(l look) int { return l.straight }, "straight"
		if curly < straight {
			odd, what = func(l look) int { return l.curly }, "curly"
		}
		check("quotes", func(i int, _ manuscript.Section) int { return odd(seen[i]) }, func(n, _ int) string {
			return some(n, "quotation mark or apostrophe is ", "quotation marks and apostrophes are ") + what + " where the rest of the book has the other kind"
		})
	}
	check("spaces", func(i int, _ manuscript.Section) int { return seen[i].spaces }, func(n, _ int) string {
		return "There are two spaces or more between words in " + some(n, "place", "places")
	})

	for _, s := range printed {
		if n := b.fromAI[s.ID]; n > 0 {
			v.AI.Words += n
			v.AI.Scenes = append(v.AI.Scenes, OutSeen{s.ID, titled(s.Title), n})
		}
	}
	v.AI.Text = "No suggestion of an AI was accepted into this book"
	if v.AI.Words > 0 {
		v.AI.Text = fmt.Sprintf("%s of %s came from AI suggestions that were accepted, in %s", commas(v.AI.Words), some(max(v.Words, v.AI.Words), "word", "words"), some(len(v.AI.Scenes), "scene", "scenes"))
	}
	return v, nil
}

func some(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return commas(n) + " " + many
}

func commas(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// about is a book's length as a title page has it: to the thousand for a
// novel, to the hundred for something shorter.
func about(words int) string {
	to := 1000
	if words < 17_500 {
		to = 100
	}
	return "about " + commas(max((words+to/2)/to*to, 100)) + " words"
}

// BookOptions are how a book is written.
type BookOptions struct {
	Standard bool     // standard manuscript format; to be read otherwise
	Only     []string // only these parts and chapters, by id; the whole book when empty
	Numbered bool     // each chapter has its number above its title
}

// wanted are the printed sections among those chosen by id, each with all
// that is under it; every one when none is chosen.
func (b *bookOut) wanted(only []string) []manuscript.Section {
	all := b.printed()
	if len(only) == 0 {
		return all
	}
	in := map[string]bool{}
	return slices.DeleteFunc(all, func(s manuscript.Section) bool {
		in[s.ID] = slices.Contains(only, s.ID) || in[s.Parent]
		return !in[s.ID]
	})
}

// parts are the parts, chapters and other pages of the printed book that can
// be sent by themselves, in the order they are read.
func (b *bookOut) parts() []OutChapter {
	out := []OutChapter{}
	part := ""
	for _, s := range b.outline.Sections {
		if !s.InBook {
			continue
		}
		if s.Depth == 0 {
			part = ""
		}
		if s.Kind == manuscript.KindScene {
			continue
		}
		c := OutChapter{ID: s.ID, Title: titled(s.Title), Kind: s.Kind, Number: s.Number, Words: s.Total, In: part}
		if s.Kind == manuscript.KindPart {
			c.In, part = "", s.ID
		}
		out = append(out, c)
	}
	return out
}

// sections are the pages of the book, or of the chapters wanted, in the
// order they are read, and how many words they have.
func (b *bookOut) sections(o BookOptions) ([]docx.BookSection, int, error) {
	hasParts := b.outline.Counts[manuscript.KindPart] > 0
	level := map[string]int{manuscript.KindPart: 1, manuscript.KindChapter: 1, manuscript.KindMatter: 1}
	if hasParts {
		level[manuscript.KindChapter] = 2
	}
	var sections []docx.BookSection
	var missing []string
	words := 0
	for _, s := range b.wanted(o.Only) {
		doc, err := readDoc(b.files[s.ID])
		if err != nil {
			if s.Words > 0 {
				missing = append(missing, titled(s.Title))
			}
			doc = prosemirror.Node{Type: "doc"}
		}
		words += s.Words
		out := docx.BookSection{ID: s.ID, Doc: doc}
		if n := level[s.Kind]; n > 0 && s.ID != b.outline.Book {
			out.Level, out.NewPage, out.Heading = n, true, headingOf(s, o.Numbered)
		}
		sections = append(sections, out)
	}
	if len(missing) > 0 {
		return nil, 0, fmt.Errorf("“%s” cannot be read, so the book would not be whole", strings.Join(missing, "”, “"))
	}
	if words == 0 {
		return nil, 0, errors.New("there is nothing written in it yet")
	}
	return sections, words, nil
}

// WriteBook writes a book, or some of it, as a Word file, as the caller
// reads it.
func WriteBook(args features.ServiceArgs, d Deps, id string, o BookOptions) (docs.Exported, int, error) {
	b, err := loadBook(args, d, id)
	if err != nil {
		return docs.Exported{}, 0, err
	}
	sections, words, err := b.sections(o)
	if err != nil {
		return docs.Exported{}, 0, err
	}
	title, contact := b.title(), contactOf(args, d)
	byline := str(b.book["author"])
	if byline == "" {
		byline = contact.Name
	}
	book := docx.Book{Title: title, Byline: byline, Sections: sections, Standard: o.Standard, Now: time.Now()}
	if o.Standard {
		book.Words, book.End, book.Header = about(words), "END", runningHead(byline, title)
		name := contact.Name
		if name == "" {
			name = byline
		}
		for _, l := range append([]string{name}, append(strings.Split(contact.Address, "\n"), contact.Phone, contact.Email)...) {
			if l = strings.TrimSpace(l); l != "" {
				book.Contact = append(book.Contact, l)
			}
		}
		if len(o.Only) > 0 {
			book.End = ""
		}
	}
	w, err := docx.WriteBook(book)
	if err != nil {
		return docs.Exported{}, 0, fmt.Errorf("the book cannot be written as a Word document: %v", err)
	}
	if len(w.Bytes) > docs.MaxExportBytes {
		return docs.Exported{}, 0, errors.New("the book is too large to send as one file: send some of its chapters")
	}
	name := docs.FileName(title)
	if o.Standard {
		name += " - manuscript"
	}
	if len(o.Only) > 0 {
		name += " - chapters"
	}
	return docs.Exported{Name: name + ".docx", ContentType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", Bytes: w.Bytes, Warnings: w.Warnings}, words, nil
}

var saysNumber = regexp.MustCompile(`(?i)^(chapter|part)\b|^[0-9]+\b|^[ivxlc]+\.`)

// headingOf is a chapter's title as it is printed.
func headingOf(s manuscript.Section, numbered bool) []string {
	title := strings.TrimSpace(s.Title)
	if s.Kind == manuscript.KindMatter || s.Number == 0 {
		return []string{titled(title)}
	}
	number := strings.ToUpper(s.Kind[:1]) + s.Kind[1:] + " " + strconv.Itoa(s.Number)
	switch {
	case title == "":
		return []string{number}
	case numbered && !saysNumber.MatchString(title):
		return []string{number, title}
	}
	return []string{title}
}

// runningHead is what stands above each page of a manuscript: the author's
// last name and a word or two of the title.
func runningHead(byline, title string) string {
	words := strings.Fields(title)
	if len(words) > 1 && slices.Contains([]string{"the", "a", "an"}, strings.ToLower(words[0])) {
		words = words[1:]
	}
	key := ""
	for i, w := range words {
		if i > 0 && len(key)+len(w) > 24 {
			break
		}
		key = strings.TrimSpace(key + " " + w)
	}
	key = strings.ToUpper(strings.TrimRight(key, " :,;-–—"))
	if names := strings.Fields(byline); len(names) > 0 {
		return names[len(names)-1] + " / " + key
	}
	return key
}

func contributeBookOut(reg *extensions.Registry, deps func() Deps) {
	contributeLinks(reg, deps)
	contributeShares(reg, deps)
	contributeForget(reg, deps)
	contributeEditions(reg, deps)
	live.Queries.Register(reg, live.Query{
		Descriptor:  extensions.Descriptor{ID: BookOutQuery, Source: manuscript.AppID},
		Title:       "A book about to go out",
		Description: "What a book is as it goes to an editor, agent or friend: {book, title, author, words, about (its length as a title page has it), chapters: [{id, title, kind, number, words, in}] that can be sent by themselves, left: {scenes, words} written but marked out of the book, checks: [{kind (comments, suggestions, ideas, quotes or spaces), text, count, scenes: [{id, title, count}], more}] worth a look before it goes, ai: {words, text, scenes} of it that came from an AI's suggestions when they were accepted (text pasted in is not known, and some may have been changed since), contact: {name, address, email, phone} the caller's own}. For those who may read the book; null for anyone else.",
		Params:      json.RawMessage(`{"type":"object","properties":{"book":{"type":"string","description":"The book's page id"}},"required":["book"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"book":"0N3K"}`)},
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p struct{ Book string }
			_ = json.Unmarshal(f.Params(), &p)
			return follow(f, deps(), func(args features.ServiceArgs, d Deps) (any, error) {
				v, err := bookOutView(args, d, p.Book)
				if errors.Is(err, ErrNoBook) {
					return nil, nil
				}
				return v, err
			}, docs.EntityComment, manuscript.EntityAuthor)
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: WriteBookID, Source: manuscript.AppID, Order: 1430}, Title: "Write book as Word", Category: "Writing",
		Description: "Writes a book, or some of its chapters, as one Word file for Download, as the run's principal reads it: in standard manuscript format for an agent or editor (a title page with how to reach the author and the length, double spaced, a running header, chapters on a page of their own, # between scenes), or set to be read. Notes, synopses, comments, suggestions nobody accepted and scenes marked out of the book are never in it.",
		Example:     "Write book as Word with standard on, then Download with its url and file name",
		Tags:        []string{"book", "novel", "manuscript", "word", "docx", "export", "agent", "editor", "submission"},
		Kinds:       []string{uinodes.KindHandler, livenodes.KindAction}, Effects: true, External: true,
		Sample: cognition.Values{"url": "data:application/vnd.openxmlformats-officedocument.wordprocessingml.document;base64,", "fileName": "The Salt Road - manuscript.docx", "words": 91000.0, "warnings": []any{}, "ok": true, "error": ""},
		Pins: cognition.Pins{In: []cognition.Pin{
			cognition.ExecPin(cognition.Then, ""),
			cognition.DataPin("book", "Book", "string", "The book's page id"),
			cognition.DataPin("standard", "Standard", "bool", "Standard manuscript format; set to be read when false"),
			{ID: "chapters", Name: "Chapters", Type: "json", Optional: true, Description: "Only these parts and chapters, by id, with what is under them; the whole book when empty"},
			{ID: "numbered", Name: "Numbered", Type: "bool", Optional: true, Description: "Whether each chapter has its number above its title"},
		}, Out: []cognition.Pin{
			cognition.ExecPin(cognition.Then, ""),
			cognition.DataPin("url", "URL", "string", "The file as a data URL, for Download"),
			cognition.DataPin("fileName", "File name", "string", "What to call it"),
			cognition.DataPin("words", "Words", "number", "How many words are in it"),
			cognition.DataPin("warnings", "Warnings", "json", "What the file could not keep, in plain words"),
			cognition.DataPin("ok", "OK", "bool", "Whether it was written"),
			cognition.DataPin("error", "Error", "string", "Why not, in plain words"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var o BookOptions
			book, _ := cognition.Get[string](in, "book")
			o.Standard, _ = cognition.Get[bool](in, "standard")
			o.Numbered, _ = cognition.Get[bool](in, "numbered")
			o.Only = strs(in["chapters"])
			file, words, err := WriteBook(x.ServiceArgs, deps(), book, o)
			if err != nil {
				return cognition.Values{"url": "", "fileName": "", "words": 0.0, "warnings": []any{}, "ok": false, "error": err.Error()}, cognition.Then, nil
			}
			warnings := []any{}
			for _, w := range file.Warnings {
				warnings = append(warnings, w)
			}
			return cognition.Values{"url": file.DataURL(), "fileName": file.Name, "words": float64(words), "warnings": warnings, "ok": true, "error": ""}, cognition.Then, nil
		},
	})
}
