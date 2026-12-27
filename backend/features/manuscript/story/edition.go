package story

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	// the pictures a book may hold, whose sizes are read
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	_ "golang.org/x/image/webp"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/files/kind"
	"github.com/SgtFlame/foundation/backend/features/text/bookcover"
	"github.com/SgtFlame/foundation/backend/features/text/docx"
	"github.com/SgtFlame/foundation/backend/features/text/epub"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

// A book published as an EPUB (forge 81d-2). What is chosen for it, its
// cover, the pages before and after the text, its contents and its details,
// is an edition; the manuscript is never changed by it.

// ErrNoEdition says that there is no such edition for the reader.
var ErrNoEdition = errors.New("there is no such edition")

// matterKind is a kind of page before or after the text.
type matterKind struct {
	kind, name string
	headed     bool // its title stands over it and in the contents
	on         bool // in a first edition
}

var (
	frontKinds = []matterKind{
		{"title", "Title page", false, true}, {"copyright", "Copyright", false, true}, {"dedication", "Dedication", false, false},
		{"epigraph", "Epigraph", false, false}, {"map", "Map", false, false}, {"foreword", "Foreword", true, false},
	}
	backKinds = []matterKind{
		{"acknowledgements", "Acknowledgements", true, false}, {"about", "About the author", true, false},
		{"also", "Also by the author", true, false}, {"excerpt", "Excerpt", true, false},
	}
	otherKinds = []matterKind{{"page", "Page", true, true}, {"picture", "Picture", false, true}}
)

func kindOfMatter(k string) matterKind {
	for _, list := range [][]matterKind{frontKinds, backKinds, otherKinds} {
		if i := slices.IndexFunc(list, func(m matterKind) bool { return m.kind == k }); i >= 0 {
			return list[i]
		}
	}
	return otherKinds[0]
}

// openingKind is the kind of the picture over one chapter.
const openingKind = "opening"

type edition struct {
	b      *bookOut
	rec    map[string]any
	matter map[string]map[string]any // by id
	series string                    // the series the book is in, by name
	others []string                  // the other books of it, in their order
}

func editionsOf(args features.ServiceArgs, d Deps, book string) ([]map[string]any, error) {
	got, err := find(args, d.Docs.Records, data.Query{Entity: manuscript.EntityEdition, Filter: oneOf("book", []string{book})})
	slices.SortFunc(got, func(a, b map[string]any) int { return cmp.Compare(str(b["_id"]), str(a["_id"])) })
	return got, err
}

func loadEdition(args features.ServiceArgs, d Deps, b *bookOut, rec map[string]any) (*edition, error) {
	e := &edition{b: b, rec: rec, matter: map[string]map[string]any{}}
	got, err := find(args, d.Docs.Records, data.Query{Entity: manuscript.EntityMatter, Filter: oneOf("edition", []string{str(rec["_id"])})})
	if err != nil {
		return nil, err
	}
	for _, m := range got {
		e.matter[str(m["_id"])] = m
	}
	e.series, e.others, err = seriesOf(args, d, b)
	return e, err
}

// seriesOf is the series a book is in and the other books of it.
func seriesOf(args features.ServiceArgs, d Deps, b *bookOut) (string, []string, error) {
	above := strs(b.page["ancestors"])
	if len(above) == 0 {
		return "", nil, nil
	}
	series, err := find(args, d.Docs.Records, data.Query{Entity: manuscript.EntitySeries, Filter: oneOf("_id", above), Fields: []string{"trashed"}})
	if err != nil || len(series) == 0 {
		return "", nil, err
	}
	id := str(series[0]["_id"])
	under, _ := json.Marshal(id)
	books, err := find(args, d.Docs.Records, data.Query{Entity: manuscript.EntityBook, Filter: &data.Filter{Field: "scope", Op: "contains", Value: under}, Fields: []string{"trashed"}})
	if err != nil {
		return "", nil, err
	}
	pages, err := find(args, d.Docs.Records, data.Query{Entity: docs.EntityPage, Filter: oneOf("_id", append(ids(books), id)), Fields: []string{"title", "rank", "trashedAt"}})
	if err != nil {
		return "", nil, err
	}
	slices.SortFunc(pages, func(a, b map[string]any) int { return cmp.Compare(str(a["rank"]), str(b["rank"])) })
	name := ""
	var others []string
	for _, p := range pages {
		switch {
		case str(p["_id"]) == id:
			name = titled(str(p["title"]))
		case str(p["_id"]) != b.outline.Book && p["trashedAt"] == nil:
			others = append(others, titled(str(p["title"])))
		}
	}
	return name, others, nil
}

// said is a detail as the edition has it, or else as the book does.
func (e *edition) said(field string) string {
	if v := strings.TrimSpace(str(e.rec[field])); v != "" {
		return v
	}
	switch field {
	case "author":
		return strings.TrimSpace(str(e.b.book["author"]))
	case "series":
		return e.series
	case "number":
		if e.series != "" || str(e.rec["series"]) != "" {
			return strings.TrimSpace(str(e.b.book["number"]))
		}
	case "language":
		return "en"
	case "design":
		return epub.DesignClassic
	case "ornament":
		return "stars"
	case "depth":
		return epub.DepthChapters
	}
	return ""
}

var languageTag = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)

// roles are what somebody named with the author did, as people write it.
var roles = map[string][2]string{"illustrator": {"ill", "Illustrated by"}, "illustrations": {"ill", "Illustrated by"}, "editor": {"edt", "Edited by"},
	"translator": {"trl", "Translated by"}, "cover": {"cov", "Cover by"}, "cover design": {"cov", "Cover by"}, "photographer": {"pht", "Photographs by"}, "foreword": {"aui", "Foreword by"}, "author": {"aut", "and"}}

// people reads “Illustrator: Jo Drawer”, a line each. The words are how a
// title page has them.
func people(s string) (list []epub.Person, words []string) {
	for line := range strings.Lines(s) {
		role, name, ok := strings.Cut(line, ":")
		if !ok {
			role, name = "", line
		}
		if name = strings.TrimSpace(name); name == "" {
			continue
		}
		r := roles[strings.ToLower(strings.TrimSpace(role))]
		list = append(list, epub.Person{Name: name, Role: r[0]})
		words = append(words, strings.TrimSpace(cmp.Or(r[1], "With")+" "+name))
	}
	return list, words
}

func listed(s string) []string {
	var out []string
	for _, x := range strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == ';' }) {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

func paragraphsOf(lines ...string) prosemirror.Node {
	doc := prosemirror.Node{Type: "doc"}
	for _, l := range lines {
		if l != "" {
			doc.Content = append(doc.Content, prosemirror.Node{Type: "paragraph", Content: []prosemirror.Node{{Type: "text", Text: l}}})
		}
	}
	return doc
}

func bodyOf(m map[string]any) prosemirror.Node {
	raw, _ := json.Marshal(m["body"])
	var doc prosemirror.Node
	_ = json.Unmarshal(raw, &doc)
	doc.Content = docx.TrimBlank(prosemirror.RejectSuggestions(doc).Content)
	return doc
}

// madeOf is what a page says until its author writes it: made from what is
// known of the book.
func (e *edition) madeOf(kind string) prosemirror.Node {
	author := e.said("author")
	switch kind {
	case "title":
		_, others := people(str(e.rec["others"]))
		lines := append([]string{e.b.title(), str(e.rec["subtitle"]), author}, others...)
		return paragraphsOf(append(lines, str(e.rec["publisher"]))...)
	case "copyright":
		rights := e.said("rights")
		if rights == "" {
			rights = "© " + when(e.rec["_createdAt"]).Format("2006") + " " + author
		}
		isbn := ""
		if n, ok := epub.ISBN(str(e.rec["isbn"])); ok {
			isbn = "ISBN " + n
		}
		return paragraphsOf(rights, "All rights reserved. No part of this book may be copied or passed on without the author’s permission, except for short quotations in a review.",
			"This is a work of fiction. Its people, places and events come from the author’s imagination, and any likeness to real ones is chance.", str(e.rec["publisher"]), isbn)
	case "also":
		return paragraphsOf(e.others...)
	}
	return prosemirror.Node{Type: "doc"}
}

// Advice is one thing about an edition worth its author's while.
type Advice struct {
	Stops  bool      `json:"stops"` // whether no file is made until it is put right
	Kind   string    `json:"kind"`
	Text   string    `json:"text"`
	Scenes []OutSeen `json:"scenes"`
}

type picSize struct {
	w, h int
	ok   bool
}

var sizes = struct {
	sync.Mutex
	of map[string]picSize // by file id, whose bytes never change
}{of: map[string]picSize{}}

func (e *edition) sizeOf(args features.ServiceArgs, d Deps, held any) picSize {
	ref, _ := held.(map[string]any)
	key := fmt.Sprint(args.Principal.TenantID, "/", ref["id"])
	sizes.Lock()
	s, ok := sizes.of[key]
	sizes.Unlock()
	if ok {
		return s
	}
	if raw := fileOf(args, d, held, maxCover); raw != nil {
		if c, format, err := image.DecodeConfig(bytes.NewReader(raw)); err == nil {
			s = picSize{c.Width, c.Height, format == "png" || format == "jpeg"}
		}
	}
	sizes.Lock()
	defer sizes.Unlock()
	if len(sizes.of) > 5000 {
		clear(sizes.of)
	}
	sizes.of[key] = s
	return s
}

// The size Amazon KDP asks of a cover, and the longest side under which it
// takes none; the others ask for less.
const (
	coverTall   = 2560
	coverWide   = 1600
	coverLeast  = 500
	bigPicture  = 2 << 20
	mostPicture = 5 << 20
)

// advice is what is worth a look, from what is known without making it.
func (e *edition) advice(args features.ServiceArgs, d Deps) []Advice {
	out := []Advice{}
	say := func(stops bool, kind, text string, scenes ...OutSeen) {
		if scenes == nil {
			scenes = []OutSeen{}
		}
		out = append(out, Advice{stops, kind, text, scenes})
	}
	if e.b.outline.Words == 0 {
		say(true, "empty", "There is nothing written in the book yet")
	}
	var cover any
	for _, c := range []any{e.rec["cover"], e.b.book["cover"]} {
		if cover == nil {
			cover = c
		}
	}
	if cover == nil {
		if _, err := e.plainCover(); err != nil {
			say(false, "cover", "There is no cover: one cannot be drawn in the letters of this title, so add a picture")
		} else {
			say(false, "cover", "The cover is a plain one made from the title and author. A picture of your own sells better")
		}
	} else if s := e.sizeOf(args, d, cover); !s.ok {
		say(true, "cover", "The cover must be a PNG or JPEG picture of at most 5 MB")
	} else if max(s.w, s.h) < coverLeast {
		say(false, "cover", fmt.Sprintf("The cover is %d by %d pixels, which is too small for most shops: use %d by %d", s.w, s.h, coverWide, coverTall))
	} else if s.h < coverTall || s.w < coverWide {
		say(false, "cover", fmt.Sprintf("The cover is %d by %d pixels. Shops ask for %d by %d, so it looks sharp on any screen", s.w, s.h, coverWide, coverTall))
	}
	if e.said("author") == "" {
		say(false, "author", "Nobody is named as the author")
	}
	if s := strings.TrimSpace(str(e.rec["isbn"])); s != "" {
		if _, ok := epub.ISBN(s); !ok {
			say(true, "isbn", "That is no ISBN: a digit is missing or mistyped. Leave it empty when you have none")
		}
	}
	if !languageTag.MatchString(e.said("language")) {
		say(true, "language", "The language is a code, such as en, en-GB or fr")
	}
	var bare, big, huge, outside []OutSeen
	for _, s := range e.b.printed() {
		var n [4]int
		for _, p := range lookAt(e.b.files[s.ID]).pictures {
			switch {
			case p.outside:
				n[0]++
			case p.bytes > mostPicture:
				n[1]++
			case p.bytes > bigPicture:
				n[2]++
			}
			if p.alt == "" {
				n[3]++
			}
		}
		title := titled(s.Title)
		if s.ID == e.b.outline.Book {
			title = e.b.title()
		}
		for i, list := range []*[]OutSeen{&outside, &huge, &big, &bare} {
			if n[i] > 0 {
				*list = append(*list, OutSeen{s.ID, title, n[i]})
			}
		}
	}
	sum := func(l []OutSeen) (n int) {
		for _, s := range l {
			n += s.Count
		}
		return n
	}
	first := func(l []OutSeen) []OutSeen { return l[:min(len(l), mostSeen)] }
	if n := sum(outside); n > 0 {
		say(true, "outside", some(n, "picture is", "pictures are")+" only an address on the web, which a book cannot hold: put the picture itself in the text", first(outside)...)
	}
	if n := sum(huge); n > 0 {
		say(true, "huge", some(n, "picture is", "pictures are")+" over 5 MB, more than shops take", first(huge)...)
	}
	if n := sum(big); n > 0 {
		say(false, "big", some(n, "picture is", "pictures are")+" over 2 MB, which makes the book slow to open", first(big)...)
	}
	missing := sum(bare)
	for _, list := range []string{"front", "back"} {
		for _, id := range strs(e.rec[list]) {
			m := e.matter[id]
			if m == nil || m["on"] != true {
				continue
			}
			p := e.page(args, d, m, false)
			name := cmp.Or(strings.TrimSpace(str(m["title"])), kindOfMatter(str(m["kind"])).name)
			if m["picture"] != nil && strings.TrimSpace(str(m["alt"])) == "" {
				missing++
			}
			if len(p.Doc.Content) == 0 && p.HTML == "" && m["picture"] == nil && str(m["from"]) == "" {
				say(false, "page", "“"+name+"” has nothing on it yet, so it is left out")
			}
		}
	}
	if missing > 0 {
		say(false, "described", some(missing, "picture has", "pictures have")+" no description, which somebody who cannot see it needs, and shops ask for", first(bare)...)
	}
	if strings.TrimSpace(str(e.rec["description"])) == "" {
		say(false, "description", "There is no description yet, the words a shop shows beside the book")
	}
	slices.SortStableFunc(out, func(a, b Advice) int {
		if a.Stops == b.Stops {
			return 0
		}
		if a.Stops {
			return -1
		}
		return 1
	})
	return out
}

var plainCovers = struct {
	sync.Mutex
	key  string
	raw  []byte
	fail error
}{}

func (e *edition) plainCover() ([]byte, error) {
	title, subtitle, author, ground := e.b.title(), str(e.rec["subtitle"]), e.said("author"), str(e.rec["ground"])
	key := strings.Join([]string{title, subtitle, author, ground}, "\x00")
	plainCovers.Lock() // the last one drawn is kept, since a preview asks again and again
	defer plainCovers.Unlock()
	if plainCovers.key != key {
		plainCovers.raw, plainCovers.fail = bookcover.Draw(title, subtitle, author, ground)
		plainCovers.key = key
	}
	return plainCovers.raw, plainCovers.fail
}

func (e *edition) cover(args features.ServiceArgs, d Deps) []byte {
	if raw := fileOf(args, d, e.rec["cover"], maxCover); isCover(raw) {
		return raw
	}
	if raw := e.b.cover(args, d); raw != nil {
		return raw
	}
	raw, _ := e.plainCover()
	return raw
}

func (e *edition) picture(args features.ServiceArgs, d Deps, held any, alt, caption string) *epub.Picture {
	raw := fileOf(args, d, held, mostPicture)
	if raw == nil {
		return nil
	}
	return &epub.Picture{Data: raw, Alt: strings.TrimSpace(alt), Caption: strings.TrimSpace(caption)}
}

// page is one page before or after the text; whole reads its picture and
// what it takes from another book.
func (e *edition) page(args features.ServiceArgs, d Deps, m map[string]any, whole bool) epub.Matter {
	k := kindOfMatter(str(m["kind"]))
	title := strings.TrimSpace(str(m["title"]))
	p := epub.Matter{Kind: k.kind, Title: cmp.Or(title, k.name), Headed: k.headed, Listed: k.headed, Doc: bodyOf(m)}
	if k.kind == "map" || k.kind == "picture" {
		p.Listed = title != "" // one with a name can be found again
	}
	if k.kind == "excerpt" && title == "" && str(m["from"]) != "" {
		p.Title = "Excerpt"
	}
	if len(p.Doc.Content) == 0 {
		made := e.madeOf(k.kind)
		if k.kind == "title" {
			p.HTML = titlePage(e, made)
		} else {
			p.Doc = made
		}
	}
	if !whole {
		return p
	}
	p.Picture = e.picture(args, d, m["picture"], str(m["alt"]), str(m["caption"]))
	if k.kind == "excerpt" && str(m["from"]) != "" {
		if doc, book := excerpt(args, d, str(m["from"])); len(doc) > 0 {
			p.Doc.Content = append(p.Doc.Content, doc...)
			if title == "" {
				p.Title = "From " + book
			}
		}
	}
	return p
}

// excerpt is a chapter of another book the caller may read.
func excerpt(args features.ServiceArgs, d Deps, section string) ([]prosemirror.Node, string) {
	got, err := find(args, d.Docs.Records, data.Query{Entity: manuscript.EntitySection, Filter: oneOf("_id", []string{section}), Fields: []string{"book"}})
	if err != nil || len(got) == 0 {
		return nil, ""
	}
	b, err := loadBook(args, d, str(got[0]["book"]))
	if err != nil {
		return nil, ""
	}
	sections, _, err := b.sections(BookOptions{Only: []string{section}})
	if err != nil {
		return nil, ""
	}
	var out []prosemirror.Node
	for _, c := range b.chapters(sections, nil) {
		if c.Title != "" {
			out = append(out, prosemirror.Node{Type: "heading", Attrs: map[string]any{"level": 2.0}, Content: []prosemirror.Node{{Type: "text", Text: c.Title}}})
		}
		out = append(out, c.Doc.Content...)
	}
	return out, b.title()
}

func titlePage(e *edition, made prosemirror.Node) string {
	var b strings.Builder
	esc := func(s string) string {
		return strings.TrimSuffix(strings.TrimPrefix(prosemirror.HTML(paragraphsOf(s)), "<p>"), "</p>")
	}
	b.WriteString("<h1>" + esc(e.b.title()) + "</h1>")
	for _, n := range made.Content[1:] {
		line := strings.TrimSpace(prosemirror.PlainText(prosemirror.Node{Type: "doc", Content: []prosemirror.Node{n}}))
		class := "with"
		switch line {
		case str(e.rec["publisher"]):
			class = "publisher"
		case str(e.rec["subtitle"]):
			class = "subtitle"
		case e.said("author"):
			class = "by"
		}
		b.WriteString(`<p class="` + class + `">` + esc(line) + "</p>")
	}
	return b.String()
}

func isBlank(p epub.Matter) bool {
	return len(p.Doc.Content) == 0 && p.HTML == "" && p.Picture == nil
}

// book is the edition as the EPUB writer takes it.
//
// Only some of its parts and chapters are in it when only names them, by id;
// then the pages after the text, which are read when a book is, are not.
func (e *edition) book(args features.ServiceArgs, d Deps, only []string) (epub.Book, int, error) {
	numbered, _ := e.rec["numbered"].(bool)
	sections, words, err := e.b.sections(BookOptions{Numbered: numbered, Only: only})
	if err != nil {
		return epub.Book{}, 0, err
	}
	others, _ := people(str(e.rec["others"]))
	ed := &epub.Edition{Subtitle: strings.TrimSpace(str(e.rec["subtitle"])), Series: e.said("series"), Number: e.said("number"), Others: others,
		Publisher: str(e.rec["publisher"]), ISBN: str(e.rec["isbn"]), Description: str(e.rec["description"]), Subjects: listed(str(e.rec["subjects"])),
		Rights: e.said("rights"), Depth: e.said("depth"), PrintContents: e.rec["printed"] == true, Design: e.said("design"), Ornament: e.said("ornament")}
	if ed.Ornament == "picture" { // three stars until there is one
		ed.Ornament, ed.Break = "stars", e.picture(args, d, e.rec["breakPicture"], "", "")
	}
	if ed.Rights == "" && e.said("author") != "" {
		ed.Rights = "© " + when(e.rec["_createdAt"]).Format("2006") + " " + e.said("author")
	}
	ed.Described = !slices.ContainsFunc(e.advice(args, d), func(a Advice) bool { return a.Kind == "described" })
	for i, list := range []*[]epub.Matter{&ed.Front, &ed.Back} {
		if i == 1 && len(only) > 0 {
			break
		}
		for _, id := range strs(e.rec[[]string{"front", "back"}[i]]) {
			if m := e.matter[id]; m != nil && m["on"] == true {
				if p := e.page(args, d, m, true); !isBlank(p) {
					*list = append(*list, p)
				}
			}
		}
	}
	every := e.picture(args, d, e.rec["chapterPicture"], str(e.rec["chapterAlt"]), "")
	entries, _ := e.rec["entries"].(map[string]any)
	chapters := e.b.chapters(sections, func(id string, c *epub.Chapter, scene string) {
		entry, _ := entries[id].(map[string]any)
		short, hide := strings.TrimSpace(str(entry["title"])), entry["hide"] == true
		s := e.b.section(id)
		if s.Kind == manuscript.KindScene {
			if t := cmp.Or(short, strings.TrimSpace(s.Title)); !hide && isTitle(t) {
				c.Scenes = append(c.Scenes, epub.SceneTitle{ID: scene, Title: t})
			}
			return
		}
		c.Short, c.Hidden = short, hide
		if s.Kind == manuscript.KindChapter {
			c.Picture = every
			if m := e.matter[str(e.rec["_id"])+"_c_"+id]; m != nil && m["picture"] != nil {
				c.Picture = e.picture(args, d, m["picture"], str(m["alt"]), "")
			}
		}
	})
	return epub.Book{Title: e.b.title(), Author: e.said("author"), Language: e.said("language"), ID: str(e.rec["_id"]), Novel: true,
		Cover: e.cover(args, d), Chapters: chapters, Edition: ed}, words, nil
}

// isTitle tells a scene's title from the name it is made with.
func isTitle(t string) bool {
	return t != "" && t != "New scene" && t != "Untitled"
}

// stamp changes when anything the file is made from does.
func (e *edition) stamp() string {
	h := sha256.New()
	enc := json.NewEncoder(h)
	rec := map[string]any{}
	for k, v := range e.rec {
		if !strings.HasPrefix(k, "_") && k != "name" && k != "select" && k != "volume" && k != "scope" && k != "trashed" {
			rec[k] = v
		}
	}
	matter := map[string]any{}
	for id, m := range e.matter {
		matter[id] = []any{m["kind"], m["title"], m["on"], m["body"], m["picture"], m["alt"], m["caption"], m["from"]}
	}
	_ = enc.Encode([]any{rec, matter, e.b.title(), e.b.page["lastSavedAt"], e.b.book["author"], e.b.book["cover"], e.b.book["number"], e.series, e.others})
	for _, s := range e.b.outline.Sections {
		_ = enc.Encode([]any{s.ID, s.Title, s.Parent, s.Kind, s.InBook, s.SavedAt, s.Rank})
	}
	return fmt.Sprintf("%x", h.Sum(nil)[:12])
}

// Preview is an edition as it is now.
type Preview struct {
	Book  string // its page's id
	Stamp string
	Write func() ([]byte, error)
}

// EditionPreview reads an edition as the caller may, to be shown before a
// file is made of it.
func EditionPreview(args features.ServiceArgs, d Deps, id string) (Preview, error) {
	e, err := editionByID(args, d, id)
	if err != nil {
		return Preview{}, err
	}
	return Preview{Book: e.b.outline.Book, Stamp: e.stamp(), Write: func() ([]byte, error) {
		w, _, err := e.write(args, d)
		return w.Bytes, err
	}}, nil
}

func editionByID(args features.ServiceArgs, d Deps, id string) (*edition, error) {
	got, err := find(args, d.Docs.Records, data.Query{Entity: manuscript.EntityEdition, Filter: oneOf("_id", []string{id})})
	if err != nil {
		return nil, err
	}
	if id == "" || len(got) == 0 {
		return nil, ErrNoEdition
	}
	b, err := loadBook(args, d, str(got[0]["book"]))
	if errors.Is(err, ErrNoBook) {
		return nil, ErrNoEdition
	}
	if err != nil {
		return nil, err
	}
	return loadEdition(args, d, b, got[0])
}

func (e *edition) write(args features.ServiceArgs, d Deps) (epub.Written, int, error) {
	b, words, err := e.book(args, d, nil)
	if err != nil {
		return epub.Written{}, 0, err
	}
	w, err := epub.Write(b)
	return w, words, err
}

// Made is a file made of an edition.
type Made struct {
	File  map[string]any
	Words int
	Stamp string
}

// MakeEdition makes an edition's file and keeps it, as the caller. What
// stops it is said in plain words.
func MakeEdition(args features.ServiceArgs, d Deps, id string) (Made, error) {
	ctx, p := args.Context(), args.Principal
	if d.Docs.Files == nil || p.Kind != features.PrincipalUser {
		return Made{}, errors.New("a book is published by a person")
	}
	e, err := editionByID(args, d, id)
	if err != nil {
		return Made{}, err
	}
	if !docs.MayPage(ctx, p, str(e.b.page["volume"]), e.b.page, "write") {
		return Made{}, errors.New("only somebody who may write this book can publish it")
	}
	for _, a := range e.advice(args, d) {
		if a.Stops {
			return Made{}, errors.New(a.Text)
		}
	}
	w, words, err := e.write(args, d)
	if err != nil {
		return Made{}, err
	}
	if len(w.Warnings) > 0 {
		return Made{}, errors.New("the book would not be whole: it " + strings.Join(w.Warnings, ", and "))
	}
	if problems := epub.Check(w.Bytes); len(problems) > 0 {
		return Made{}, fmt.Errorf("the file would not pass a shop's check: %s", problems[0])
	}
	if len(w.Bytes) > epub.MaxBytes {
		return Made{}, fmt.Errorf("the book is over %d MB with its pictures, more than readers open: make some of them smaller", epub.MaxBytes>>20)
	}
	ref, err := d.Docs.Files.Put(ctx, p.TenantID, p.UserID, docs.FileName(e.b.title())+".epub", kind.EPUB, bytes.NewReader(w.Bytes), epub.MaxBytes)
	if err != nil {
		return Made{}, err
	}
	return Made{File: map[string]any{"id": ref.ID, "name": ref.Name, "size": float64(ref.Size), "contentType": ref.ContentType}, Words: words, Stamp: e.stamp()}, nil
}

// NewEdition is what a new edition of a book begins with: a copy of the one
// before it, whatever pictures it has included, or what most books have.
func NewEdition(args features.ServiceArgs, d Deps, book string) (values map[string]any, matter []any, err error) {
	b, err := loadBook(args, d, book)
	if err != nil {
		return nil, nil, err
	}
	had, err := editionsOf(args, d, book)
	if err != nil {
		return nil, nil, err
	}
	if len(had) == 0 {
		matter = []any{}
		values = map[string]any{"name": "First edition", "design": epub.DesignClassic, "ornament": "stars", "depth": epub.DepthChapters}
		for i, list := range [][]matterKind{frontKinds, backKinds} {
			for _, k := range list {
				matter = append(matter, map[string]any{"suffix": k.kind, "side": []string{"front", "back"}[i], "values": map[string]any{"kind": k.kind, "on": k.on}})
			}
		}
		return values, matter, nil
	}
	e, err := loadEdition(args, d, b, had[0])
	if err != nil {
		return nil, nil, err
	}
	copied := func(entity, id string, rec map[string]any, fields ...string) error {
		for _, f := range fields {
			ref, _ := rec[f].(map[string]any)
			if ref == nil {
				continue
			}
			got, _, err := data.CopyFiles(args, d.Docs.Records, data.HeldBy{Entity: entity, Record: id, Field: f}, []string{str(ref["id"])}, entity)
			if err != nil {
				return err
			}
			delete(rec, f)
			if len(got) == 1 {
				raw, _ := json.Marshal(got[0])
				var again map[string]any
				_ = json.Unmarshal(raw, &again)
				rec[f] = again
			}
		}
		return nil
	}
	take := func(rec map[string]any, without ...string) map[string]any {
		out := map[string]any{}
		for k, v := range rec {
			if v != nil && !strings.HasPrefix(k, "_") && !slices.Contains([]string{"book", "edition", "volume", "scope", "trashed"}, k) && !slices.Contains(without, k) {
				out[k] = v
			}
		}
		return out
	}
	from := str(e.rec["_id"])
	values = take(e.rec, "front", "back", "isbn") // an ISBN is one edition's
	values["name"] = fmt.Sprintf("Edition %d", len(had)+1)
	if err := copied(manuscript.EntityEdition, from, values, "cover", "breakPicture", "chapterPicture"); err != nil {
		return nil, nil, err
	}
	add := func(id, side string) error {
		m := e.matter[id]
		if m == nil {
			return nil
		}
		v := take(m)
		if err := copied(manuscript.EntityMatter, id, v, "picture"); err != nil {
			return err
		}
		matter = append(matter, map[string]any{"suffix": strings.TrimPrefix(id, from+"_"), "side": side, "values": v})
		return nil
	}
	for _, side := range []string{"front", "back"} {
		for _, id := range strs(e.rec[side]) {
			if err := add(id, side); err != nil {
				return nil, nil, err
			}
		}
	}
	for id, m := range e.matter {
		if str(m["kind"]) == openingKind {
			if err := add(id, ""); err != nil {
				return nil, nil, err
			}
		}
	}
	return values, matter, nil
}

// PreviewPath is where an edition is read as it is now, by those who may
// read its book: PreviewPath and its id.
const PreviewPath = "/api/v1/manuscript/preview/"

func dateOf(v any) string {
	if t := when(v); !t.IsZero() {
		return t.UTC().Format(time.RFC3339)
	}
	return ""
}
