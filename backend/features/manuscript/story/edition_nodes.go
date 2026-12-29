package story

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/files/kind"
	"github.com/SgtFlame/foundation/backend/features/text/epub"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
)

const (
	EditionQuery  = "story.edition"
	NewEditionID  = "manuscript.newEdition"
	MakeEditionID = "manuscript.makeEdition"
)

// EditionView is a book's editions and one of them in full.
type EditionView struct {
	Book     string         `json:"book"`
	Title    string         `json:"title"`
	Editions []EditionName  `json:"editions"` // the newest first
	ID       string         `json:"id"`       // the one shown; empty when there is none
	Set      map[string]any `json:"set"`      // what its author chose, by field
	Else     map[string]any `json:"else"`     // what stands where nothing was chosen
	Front    []MatterView   `json:"front"`
	Back     []MatterView   `json:"back"`
	Contents []ContentsLine `json:"contents"`
	Pictures []Advice       `json:"pictures"` // where the text has pictures: one, or none
	Advice   []Advice       `json:"advice"`
	Stops    int            `json:"stops"` // how many of them stop it
	Preview  string         `json:"preview"`
	Stamp    string         `json:"stamp"`
	Files    []EditionFile  `json:"files"` // the newest first
	Books    []ExcerptBook  `json:"books"` // whose chapters may be an excerpt
}

// EditionName is an edition in a list.
type EditionName struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// MatterView is a page before or after the text.
type MatterView struct {
	ID      string           `json:"id"`
	Kind    string           `json:"kind"`
	Name    string           `json:"name"` // its kind's
	Title   string           `json:"title"`
	On      bool             `json:"on"`
	Made    bool             `json:"made"`  // it says what is known of the book until it is written
	Start   prosemirror.Node `json:"start"` // that, to write on from
	Text    string           `json:"text"`  // the beginning of what it says
	Picture map[string]any   `json:"picture"`
	Alt     string           `json:"alt"`
	Caption string           `json:"caption"`
	From    string           `json:"from"`
}

// ContentsLine is a part, chapter or titled scene.
type ContentsLine struct {
	ID      string         `json:"id"`
	Title   string         `json:"title"` // as the book has it
	Short   string         `json:"short"` // as the contents do, when another
	Hidden  bool           `json:"hidden"`
	Kind    string         `json:"kind"`
	Level   int            `json:"level"`
	Shown   bool           `json:"shown"` // the contents go this deep
	Picture map[string]any `json:"picture"`
	Alt     string         `json:"alt"`
	Record  string         `json:"record"` // that holds the picture
}

// EditionFile is a file made of the edition.
type EditionFile struct {
	ID    string         `json:"id"`
	File  map[string]any `json:"file"`
	At    string         `json:"at"`
	Words int            `json:"words"`
	Now   bool           `json:"now"` // nothing has changed since
}

// ExcerptBook is a book with its chapters.
type ExcerptBook struct {
	ID       string        `json:"id"`
	Title    string        `json:"title"`
	Chapters []EditionName `json:"chapters"`
}

func held(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func editionView(args features.ServiceArgs, d Deps, book, id string) (*EditionView, error) {
	b, err := loadBook(args, d, book)
	if err != nil {
		return nil, err
	}
	v := &EditionView{Book: book, Title: b.title(), Editions: []EditionName{}, Set: map[string]any{}, Else: map[string]any{}, Front: []MatterView{}, Back: []MatterView{},
		Contents: []ContentsLine{}, Pictures: []Advice{}, Advice: []Advice{}, Files: []EditionFile{}, Books: []ExcerptBook{}}
	had, err := editionsOf(args, d, book)
	if err != nil || len(had) == 0 {
		return v, err
	}
	at := 0
	for i, r := range had {
		v.Editions = append(v.Editions, EditionName{str(r["_id"]), str(r["name"])})
		if str(r["_id"]) == id {
			at = i
		}
	}
	e, err := loadEdition(args, d, b, had[at])
	if err != nil {
		return nil, err
	}
	v.ID = str(e.rec["_id"])
	for k, x := range e.rec {
		if !strings.HasPrefix(k, "_") && k != "scope" && k != "volume" {
			v.Set[k] = x
		}
	}
	for _, f := range []string{"author", "series", "number", "language", "design", "ornament", "depth", "cover"} {
		if x := e.said(f); x != "" {
			v.Else[f] = x
		}
	}
	if e.b.book["cover"] != nil {
		v.Else["cover"] = e.b.book["cover"]
	}
	for i, list := range []*[]MatterView{&v.Front, &v.Back} {
		for _, id := range strs(e.rec[[]string{"front", "back"}[i]]) {
			m := e.matter[id]
			if m == nil {
				continue
			}
			k := kindOfMatter(str(m["kind"]))
			body := bodyOf(m)
			mv := MatterView{ID: id, Kind: k.kind, Name: k.name, Title: str(m["title"]), On: m["on"] == true, Picture: held(m["picture"]), Alt: str(m["alt"]), Caption: str(m["caption"]), From: str(m["from"]),
				Start: prosemirror.Node{Type: "doc"}}
			if len(body.Content) == 0 {
				if mv.Start = e.madeOf(k.kind); len(mv.Start.Content) > 0 {
					mv.Made, body = true, mv.Start
				}
			}
			mv.Text = clip(strings.Join(strings.Fields(prosemirror.PlainText(body)), " "), 160)
			*list = append(*list, mv)
		}
	}
	e.contents(v)
	v.Advice = e.advice(args, d)
	for _, a := range v.Advice {
		if a.Stops {
			v.Stops++
		}
	}
	pictures := Advice{Kind: "pictures", Scenes: []OutSeen{}}
	n := 0
	for _, s := range b.printed() {
		if k := len(lookAt(b.files[s.ID]).pictures); k > 0 {
			n += k
			title := titled(s.Title)
			if s.ID == book {
				title = b.title()
			}
			pictures.Scenes = append(pictures.Scenes, OutSeen{s.ID, title, k})
		}
	}
	if n > 0 {
		pictures.Text = some(n, "picture is", "pictures are") + " in the text"
		v.Pictures = append(v.Pictures, pictures)
	}
	v.Preview, v.Stamp = PreviewPath+v.ID, e.stamp()
	files, err := find(args, d.Docs.Records, data.Query{Entity: manuscript.EntityEditionFile, Filter: oneOf("edition", []string{v.ID})})
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		words, _ := f["words"].(float64)
		v.Files = append(v.Files, EditionFile{ID: str(f["_id"]), File: held(f["file"]), At: dateOf(f["at"]), Words: int(words), Now: str(f["stamp"]) == v.Stamp})
	}
	slices.SortFunc(v.Files, func(a, b EditionFile) int { return strings.Compare(b.ID, a.ID) })
	if slices.ContainsFunc(append(slices.Clone(v.Front), v.Back...), func(m MatterView) bool { return m.Kind == "excerpt" && m.On }) {
		v.Books, err = excerptBooks(args, d, book)
	}
	return v, err
}

func clip(s string, most int) string {
	if r := []rune(s); len(r) > most {
		return strings.TrimSpace(string(r[:most])) + "…"
	}
	return s
}

func (e *edition) contents(v *EditionView) {
	depth := e.said("depth")
	entries, _ := e.rec["entries"].(map[string]any)
	inPart := false
	for _, s := range e.b.outline.Sections {
		if !s.InBook || s.Kind == manuscript.KindScene && !isTitle(strings.TrimSpace(s.Title)) {
			continue
		}
		l := ContentsLine{ID: s.ID, Title: titled(s.Title), Kind: s.Kind, Shown: depth != epub.DepthParts}
		switch s.Kind {
		case manuscript.KindScene:
			l.Level, l.Shown = 1, depth == epub.DepthScenes
			if inPart {
				l.Level = 2
			}
		case manuscript.KindPart:
			inPart, l.Shown = true, true
		default:
			if s.Depth == 0 {
				inPart, l.Shown = false, true
			} else if inPart {
				l.Level = 1
			}
		}
		entry := held(entries[s.ID])
		l.Short, l.Hidden = str(entry["title"]), entry["hide"] == true
		if s.Kind == manuscript.KindChapter {
			if m := e.matter[v.ID+"_c_"+s.ID]; m != nil {
				l.Picture, l.Alt, l.Record = held(m["picture"]), str(m["alt"]), str(m["_id"])
			}
		}
		v.Contents = append(v.Contents, l)
	}
}

// excerptBooks are the other books the caller may read, with their chapters.
func excerptBooks(args features.ServiceArgs, d Deps, not string) ([]ExcerptBook, error) {
	out := []ExcerptBook{}
	books, err := find(args, d.Docs.Records, data.Query{Entity: manuscript.EntityBook, Fields: []string{"trashed"}})
	if err != nil {
		return nil, err
	}
	for _, r := range books {
		id := str(r["_id"])
		if id == not || r["trashed"] == true || len(out) == 50 {
			continue
		}
		b, err := loadBook(args, d, id)
		if errors.Is(err, ErrNoBook) {
			continue
		}
		if err != nil {
			return nil, err
		}
		x := ExcerptBook{ID: id, Title: b.title(), Chapters: []EditionName{}}
		for _, s := range b.outline.Sections {
			if s.InBook && s.Kind == manuscript.KindChapter {
				x.Chapters = append(x.Chapters, EditionName{s.ID, titled(s.Title)})
			}
		}
		out = append(out, x)
	}
	return out, nil
}

func contributeEditions(reg *extensions.Registry, deps func() Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor:  extensions.Descriptor{ID: EditionQuery, Source: manuscript.AppID},
		Title:       "How a book is published",
		Description: "A book's editions as EPUB files, and one of them in full: {book, title, editions: [{id, name}] newest first, id, set (what its author chose, by field of manuscript.edition.set), else (what stands where nothing was), front and back: [{id, kind, name, title, on, made, text, picture, alt, caption, from}] the pages before and after the text, contents: [{id, title, short, hidden, kind, level, shown}], pictures: [{text, scenes}] in the text, advice: [{stops, kind, text, scenes}] what is worth a look before a file is made, those that stop it first, stops, preview (the address it is read at as it is now), stamp, files: [{id, file, at, words, now}] made of it, books (whose chapters may be an excerpt)}. For is my book ready to publish. For those who may read the book; null for anyone else.",
		Params:      json.RawMessage(`{"type":"object","properties":{"book":{"type":"string","description":"The book's page id"},"edition":{"type":"string","description":"Which edition; the newest when left out"}},"required":["book"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"book":"0N3K"}`)},
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p struct{ Book, Edition string }
			_ = json.Unmarshal(f.Params(), &p)
			return follow(f, deps(), func(args features.ServiceArgs, d Deps) (any, error) {
				v, err := editionView(args, d, p.Book, p.Edition)
				if errors.Is(err, ErrNoBook) {
					return nil, nil
				}
				return v, err
			}, manuscript.EntityEdition, manuscript.EntityMatter, manuscript.EntityEditionFile, manuscript.EntitySeries)
		},
	})
	kinds := []string{cognition.KindFunction, uinodes.KindHandler, livenodes.KindAction}
	tags := []string{"book", "novel", "manuscript", "epub", "publish", "edition", "cover"}
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: NewEditionID, Source: manuscript.AppID, Order: 1432}, Title: "Plan new edition", Category: "Writing",
		Description: "What a new edition of a book begins with (forge 81d-2), for manuscript.edition.make: a copy of its newest one, pictures included, but for its ISBN and the files made of it; or, for its first, the pages most books have. Reads as the run's principal.",
		Example:     "Plan new edition with the book, then Send command manuscript.edition.make with its values and matter",
		Tags:        tags, Kinds: kinds, Effects: true, External: true,
		Sample: cognition.Values{"values": map[string]any{"name": "First edition"}, "matter": []any{}, "ok": true, "error": ""},
		Pins: cognition.Pins{In: []cognition.Pin{
			cognition.ExecPin(cognition.Then, ""),
			cognition.DataPin("book", "Book", "string", "The book's page id"),
		}, Out: []cognition.Pin{
			cognition.ExecPin(cognition.Then, ""),
			cognition.DataPin("values", "Values", "json", "The edition's fields"),
			cognition.DataPin("matter", "Matter", "json", "Its pages before and after the text: [{suffix, side, values}]"),
			cognition.DataPin("ok", "OK", "bool", "Whether it could be planned"),
			cognition.DataPin("error", "Error", "string", "Why not, in plain words"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			book, _ := cognition.Get[string](in, "book")
			values, matter, err := NewEdition(x.ServiceArgs, deps(), book)
			if err != nil {
				return cognition.Values{"values": map[string]any{}, "matter": []any{}, "ok": false, "error": err.Error()}, cognition.Then, nil
			}
			return cognition.Values{"values": values, "matter": matter, "ok": true, "error": ""}, cognition.Then, nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: MakeEditionID, Source: manuscript.AppID, Order: 1433}, Title: "Make EPUB of edition", Category: "Writing",
		Description: "Makes the EPUB file of an edition of a book (forge 81d-2), as the run's principal, who must be able to write the book: its cover, front pages, contents, chapters with their pictures, and back pages, held to the rules shops check. Notes, synopses, comments, suggestions nobody accepted and scenes left out are never in it. What stops it is said in plain words. The file is then given to manuscript.edition.keep.",
		Example:     "Make EPUB of edition with the edition, then Send command manuscript.edition.keep with its file, words and stamp",
		Tags:        tags, Kinds: kinds, Effects: true, External: true,
		Sample: cognition.Values{"file": map[string]any{"id": "f1", "name": "The Salt Road.epub", "size": 412000.0, "contentType": kind.EPUB}, "words": 91000.0, "stamp": "3f", "ok": true, "error": ""},
		Pins: cognition.Pins{In: []cognition.Pin{
			cognition.ExecPin(cognition.Then, ""),
			cognition.DataPin("edition", "Edition", "string", "The edition, by id"),
		}, Out: []cognition.Pin{
			cognition.ExecPin(cognition.Then, ""),
			cognition.DataPin("file", "File", "json", "The file, {id, name, size, contentType}"),
			cognition.DataPin("words", "Words", "number", "How many words are in it"),
			cognition.DataPin("stamp", "Stamp", "string", "What it was made from: another once anything in the book or edition changes"),
			cognition.DataPin("ok", "OK", "bool", "Whether it was made"),
			cognition.DataPin("error", "Error", "string", "What stopped it, in plain words"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			id, _ := cognition.Get[string](in, "edition")
			m, err := MakeEdition(x.ServiceArgs, deps(), id)
			if err != nil {
				return cognition.Values{"file": nil, "words": 0.0, "stamp": "", "ok": false, "error": err.Error()}, cognition.Then, nil
			}
			return cognition.Values{"file": m.File, "words": float64(m.Words), "stamp": m.Stamp, "ok": true, "error": ""}, cognition.Then, nil
		},
	})
}
