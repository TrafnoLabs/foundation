package story

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
	nexusfiles "github.com/SgtFlame/foundation/backend/features/nexus/files"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/text/epub"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

// Deps are what a story is read with.
type Deps struct {
	Docs      docs.Deps // its pages, whose files are read, and records
	Chronicle func() chronicleservice.Service
	Changes   *chronicle.Changes // tells when a story bible changed
	// Price is about what a model asked at the default level costs the
	// caller for so many tokens, in dollars; 0 when there is no telling
	Price func(args features.ServiceArgs, in, out int) float64
	// Epub opens an EPUB file somebody gave: a child process in a server
	Epub epub.Reader
	// Base is where a tenant's public pages are reached, "" when it is not
	// known
	Base func(ctx context.Context, tenant uint64) string
	// Channels is where a book is shared with those who read a channel
	// (forge 81n-2), and Member the caller as they are in the tenant of a
	// global space (liveservice.MemberArgs)
	Channels func() nexusfiles.Deps
	Member   func(args features.ServiceArgs, tenant string) (features.ServiceArgs, *features.ServiceResponse)
	// Offered tells whether a tenant has the writing app (forge 81n-3),
	// which sharing more of a book needs; nil where every tenant has it
	Offered func(ctx context.Context, tenant uint64) (bool, error)
	// TrashDays is how long Docs keeps what is in its trash, in days
	// (forge 81e-3); nil for its default
	TrashDays func(args features.ServiceArgs) int
	// Engine runs the graph that reads scenes for how something looks
	// (forge 394f-1); nil, or giving nil, where no graph runs
	Engine func() *engine.Engine

	// Near finds passages of a writing project's pages near some words in
	// meaning, best first, but in the files except names (forge 81a-8);
	// false when nothing answers that can tell what words mean
	Near func(args features.ServiceArgs, project, words string, except []string) ([]Near, bool)
	// Closest gives which of some texts are nearest to words in meaning,
	// best first, without those far behind; false when it cannot be told
	Closest func(args features.ServiceArgs, words string, texts []string) ([]int, bool)
}

// ErrNone says that there is no such story for the reader.
var ErrNone = errors.New("there is no such story")

// Story is a writing project's story bible beside its books, as one person
// may read them. A project may have no book yet.
type Story struct {
	Project string
	Title   string // its page's
	Bible   chronicleservice.BibleResponse
	View    chronicleservice.BibleView
	Books   []Book // in the order they are read
	Scenes  []Scene
	Closed  bool // whether any of it is closed to AI (forge 81c-1)

	// Off are the names of the entries left out because they are switched
	// off (ForAI), so that what a model gives is not taken for new. Never
	// tell them to it
	Off []string

	Maps []Map // its maps of its world, once withMaps has read them (forge 81b-5)

	scene    map[string]int // by page id
	entry    map[string]int // by entry id, in View.Entries
	finder   *Finder
	off      map[string]bool            // the entries left out, by id
	offMaps  []string                   // the maps whose entry is, which a model is told nothing of
	mapEntry map[string]string          // the entry of each of its maps, by the map
	looks    map[string]chronicle.Entry // the look of each entry that has one (forge 394f-1)
	abouts   map[string][]string        // whom facts are about, by what they say
	trips    map[[2]string]string       // what the map says of a journey
}

// Book is one of the project's books.
type Book struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Settled bool     `json:"settled"`
	Look    any      `json:"look"` // how far an AI has looked for new people in it
	Checked any      `json:"-"`    // how far a check of it is (forge 81b-2)
	Notices []string `json:"-"`    // the notices the author said are meant, by key
	Number  float64  `json:"-"`    // its place in the series' story
	Years   string   `json:"-"`    // when it is set, in the author's words
}

// Scene is a page of a book, with who and what is in it. Scenes are in the
// order they are read; When is their place in the order things happen.
type Scene struct {
	manuscript.Section
	Book int
	When int
	// What an author said: here though not named, and not here though the
	// name was found
	Added, Not []string
	Who        []Present
	Unsure     []Unsure
	Check      *Check // what the last check of it left, nil before the first

	volume string
	file   string // its document, empty when there is no reading it
	text   Text
}

// Present is an entry in a scene, and how it is known to be there.
type Present struct {
	Entry string `json:"entry"`
	Count int    `json:"count"` // how often it is named
	How   string `json:"how"`   // found, added, pov (whose eyes) or place (where it is)
}

// find reads every record a query gives.
func find(args features.ServiceArgs, d data.Deps, q data.Query) ([]map[string]any, error) {
	var out []map[string]any
	q.Limit = 500
	for {
		res, err := data.Find(args, d, q)
		if err != nil {
			return nil, err
		}
		for _, r := range res.Records {
			m := make(map[string]any, len(r))
			for k, raw := range r {
				var v any
				_ = json.Unmarshal(raw, &v)
				m[k] = v
			}
			out = append(out, m)
		}
		if res.Next == "" || len(res.Records) == 0 {
			return out, nil
		}
		q.Cursor = res.Next
	}
}

func oneOf(field string, ids []string) *data.Filter {
	value, _ := json.Marshal(append([]string{"none"}, ids...))
	return &data.Filter{Field: field, Op: "in", Value: value}
}

func ids(list []map[string]any) []string {
	out := make([]string, 0, len(list))
	for _, r := range list {
		out = append(out, str(r["_id"]))
	}
	return out
}

func str(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func strs(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, x := range list {
		out = append(out, str(x))
	}
	return out
}

var pageFields = []string{"title", "parent", "ancestors", "volume", "rank", "words", "lastSavedAt", "trashedAt"}

// ProjectOf is the writing project a page is in, the nearest above it or
// its own; empty when there is none or the caller may not read the page.
func ProjectOf(args features.ServiceArgs, d Deps, page string) (string, error) {
	got, err := find(args, d.Docs.Records, data.Query{Entity: docs.EntityPage, Filter: oneOf("_id", []string{page}), Fields: []string{"ancestors"}})
	if err != nil || len(got) == 0 || page == "none" {
		return "", err
	}
	return nearest(append(strs(got[0]["ancestors"]), page), args, d)
}

// closedToModel tells whether a project is closed to AI and asked about for
// a model outside Axiom (forge 77g-1), and notes it: its bible is no record,
// which records/data would leave out.
func closedToModel(args features.ServiceArgs, d Deps, project string) bool {
	if !dataclass.IsForModel(args.Context()) || !data.ClosedRefs(args, d.Docs.Records, []data.Ref{{Entity: docs.EntityPage, ID: project}})[0] {
		return false
	}
	dataclass.Note(args.Context(), dataclass.Closed)
	return true
}

func nearest(chain []string, args features.ServiceArgs, d Deps) (string, error) {
	projects, err := projectsAt(args, d, chain)
	if err != nil {
		return "", err
	}
	for i := len(chain) - 1; i >= 0; i-- {
		if projects[chain[i]] {
			return chain[i], nil
		}
	}
	return "", nil
}

// projectsAt are those of the pages that are writing projects. Which page
// is one is read as the server: it says nothing the page's reader is not
// told by Docs.
func projectsAt(args features.ServiceArgs, d Deps, pages []string) (map[string]bool, error) {
	svc := features.ServiceArgs{Ctx: args.Context(), Principal: features.ServicePrincipalFor(args.Principal.TenantID, manuscript.AppID)}
	got, err := find(svc, d.Docs.Records, data.Query{Entity: docs.EntityProject, Filter: oneOf("page", pages), Fields: []string{"page"}})
	out := map[string]bool{}
	for _, p := range got {
		out[str(p["page"])] = true
	}
	return out, err
}

// switchOff takes out the entries switched off in the workspace this was
// asked for in, and keeps by what names they go.
func (s *Story) switchOff(args features.ServiceArgs) error {
	active, err := chronicle.ActiveOnly(args, s.Bible.Entries)
	if err != nil || len(active) == len(s.Bible.Entries) {
		return err
	}
	for _, e := range s.Bible.View().Entries {
		if !slices.ContainsFunc(active, func(a chronicle.Entry) bool { return strconv.FormatUint(a.ID, 10) == e.ID }) {
			s.off[e.ID] = true
			if chronicle.Kept(e.Type) { // its title is no name to leave out
				if m := mapOf(e.Fields); m != "" {
					s.offMaps = append(s.offMaps, m)
				}
				continue
			}
			s.Off = append(s.Off, e.Names...)
		}
	}
	s.Bible.Entries = active
	return nil
}

// leaveKept takes out what the app writes in the bible itself (forge
// 394g-1): a story reads its maps where they are, and nobody in a scene goes
// by the name of a map's entry.
func (s *Story) leaveKept() {
	s.mapEntry, s.looks = map[string]string{}, map[string]chronicle.Entry{}
	for _, e := range s.Bible.Entries {
		if e.Type == chronicle.TypeLook {
			s.looks[strconv.FormatUint(e.ParentID, 10)] = e
			continue
		}
		if m := mapOf([]byte(e.Fields)); chronicle.Kept(e.Type) && m != "" {
			s.mapEntry[m] = strconv.FormatUint(e.ID, 10)
		}
	}
	s.Bible.Entries = slices.DeleteFunc(slices.Clone(s.Bible.Entries), func(e chronicle.Entry) bool { return chronicle.Kept(e.Type) })
	s.Bible.Types = slices.DeleteFunc(slices.Clone(s.Bible.Types), func(t chronicle.EntryType) bool { return chronicle.Kept(t.ID) })
}

// mapOf is the map that the fields of its entry name.
func mapOf(fields []byte) string {
	var f struct{ Map string }
	_ = json.Unmarshal(fields, &f)
	return f.Map
}

// speaksOfOff says whether a fact kept of a scene is about an entry that is
// switched off.
func (s *Story) speaksOfOff(f Fact) bool {
	return slices.ContainsFunc(f.About, func(id string) bool { return s.off[id] })
}

// Load reads a project's story as the caller, for them to see: all of it,
// whatever is switched off for AI, but for a connected program, whose answer
// goes to a model. ErrNone when they may not read its bible.
func Load(args features.ServiceArgs, d Deps, project string) (*Story, error) {
	return load(args, d, project, dataclass.IsForModel(args.Context()))
}

// ForAI is Load for a model: without the entries switched off in the
// workspace it was asked for in (forge 16e-3), whose names are Off, and
// ErrNone when the whole of it is off there (forge 16e-6). Whatever
// puts a story before a model reads it with this.
func ForAI(args features.ServiceArgs, d Deps, project string) (*Story, error) {
	return load(args, d, project, true)
}

func load(args features.ServiceArgs, d Deps, project string, ai bool) (*Story, error) {
	if closedToModel(args, d, project) {
		return nil, ErrNone
	}
	if ai { // forge 16e-6
		if err := chronicle.PageOff(args, project); err != nil {
			return nil, fmt.Errorf("%w for a model: %w", ErrNone, err)
		}
	}
	s := &Story{Project: project, scene: map[string]int{}, entry: map[string]int{}, abouts: map[string][]string{}, off: map[string]bool{}}
	s.Bible = d.Chronicle().Bible(chronicleservice.BibleArgs{ServiceArgs: args, Scope: chronicle.ScopeProject + project})
	switch code := s.Bible.Common.Code; {
	case code >= http.StatusInternalServerError:
		return nil, fmt.Errorf("the story bible: %s", s.Bible.Common.Message)
	case code != http.StatusOK:
		return nil, ErrNone
	}
	if ai {
		if err := s.switchOff(args); err != nil {
			return nil, err
		}
	}
	s.leaveKept()
	s.View = s.Bible.View()
	slices.SortStableFunc(s.View.Types, func(a, b chronicleservice.TypeView) int { return typeRank(a.ID) - typeRank(b.ID) })
	for i, e := range s.View.Entries {
		s.entry[e.ID] = i
	}

	under, _ := json.Marshal(project)
	pages, err := find(args, d.Docs.Records, data.Query{Entity: docs.EntityPage, Fields: pageFields, Filter: &data.Filter{Or: []data.Filter{
		*oneOf("_id", []string{project}), {Field: "ancestors", Op: "contains", Value: under}}}})
	if err != nil {
		return nil, err
	}
	pages = slices.DeleteFunc(pages, func(p map[string]any) bool { return p["trashedAt"] != nil })
	books, err := find(args, d.Docs.Records, data.Query{Entity: manuscript.EntityBook, Filter: oneOf("_id", ids(pages)), Fields: []string{"settled", "storyNumber", "look", "check", "notices", "years"}})
	if err != nil {
		return nil, err
	}
	// A book with a project of its own has a bible of its own
	projects, err := projectsAt(args, d, ids(pages))
	if err != nil {
		return nil, err
	}
	byID := map[string]map[string]any{}
	for _, p := range pages {
		byID[str(p["_id"])] = p
	}
	if p := byID[project]; p != nil {
		s.Title = titled(str(p["title"]))
	}
	books = slices.DeleteFunc(books, func(b map[string]any) bool {
		p := byID[str(b["_id"])]
		for _, id := range append(strs(p["ancestors"]), str(p["_id"])) {
			if id != project && projects[id] && !slices.Contains(strs(byID[project]["ancestors"]), id) {
				return true
			}
		}
		return false
	})
	place := func(b map[string]any) string { // where its page is among its series' pages
		p, at := byID[str(b["_id"])], ""
		for _, id := range append(strs(p["ancestors"]), str(p["_id"])) {
			if q := byID[id]; q != nil && id != project {
				at += str(q["rank"]) + "/"
			}
		}
		return at
	}
	slices.SortStableFunc(books, func(a, b map[string]any) int { return strings.Compare(place(a), place(b)) })
	sections, err := find(args, d.Docs.Records, data.Query{Entity: manuscript.EntitySection, Filter: oneOf("book", ids(books))})
	if err != nil {
		return nil, err
	}
	kept := map[string]map[string]any{}
	for _, r := range sections {
		kept[str(r["_id"])] = r
	}
	dirs := map[string]string{}
	for i, o := range manuscript.Outlines(ids(books), pages, sections) {
		number, _ := books[i]["storyNumber"].(float64)
		if number == 0 {
			number = float64(i + 1)
		}
		s.Books = append(s.Books, Book{ID: o.Book, Title: titled(str(byID[o.Book]["title"])), Settled: books[i]["settled"] == true, Look: books[i]["look"], Checked: books[i]["check"], Notices: strs(books[i]["notices"]), Number: number, Years: str(books[i]["years"])})
		for _, sec := range o.Sections {
			sec.Title = titled(sec.Title)
			r := kept[sec.ID]
			sc := Scene{Section: sec, Book: i, Added: strs(r["cast"]), Not: strs(r["castNot"]), Check: checkOf(r["check"])}
			volume := str(byID[sec.ID]["volume"])
			sc.volume = volume
			if _, has := dirs[volume]; !has {
				dirs[volume], _ = docs.VolumeDir(d.Docs.Root, args.Principal, volume)
				if dir := dirs[volume]; dir != "" {
					volumeservice.Hold(args.Context(), dir, dir)
					s.Closed = s.Closed || volumeservice.ClosedToAI(dir, dir)
				}
			}
			if dirs[volume] != "" {
				sc.file = filepath.Join(dirs[volume], docs.PagesFolder, sec.ID+".doc.json")
				sc.text = read(sc.file)
			}
			s.scene[sec.ID] = len(s.Scenes)
			s.Scenes = append(s.Scenes, sc)
		}
	}
	s.order()
	s.cast()
	return s, nil
}

func checkOf(v any) *Check {
	if v == nil {
		return nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var c Check
	if json.Unmarshal(raw, &c) != nil {
		return nil
	}
	return &c
}

func titled(t string) string {
	if t = strings.TrimSpace(t); t == "" {
		return "Untitled"
	}
	return t
}

// order numbers the scenes as things happen: books by their place in the
// story, each one's scenes by theirs.
func (s *Story) order() {
	by := make([]int, len(s.Scenes))
	for i := range by {
		by[i] = i
	}
	slices.SortStableFunc(by, func(i, j int) int {
		a, b := s.Scenes[i], s.Scenes[j]
		if a.Book != b.Book {
			switch x, y := s.Books[a.Book].Number, s.Books[b.Book].Number; {
			case x < y:
				return -1
			case x > y:
				return 1
			}
			return a.Book - b.Book
		}
		return strings.Compare(a.StoryRank, b.StoryRank)
	})
	for n, i := range by {
		s.Scenes[i].When = n
	}
}

// cast finds who and what is in every scene.
func (s *Story) cast() {
	var named []Named
	for _, e := range s.View.Entries {
		if !e.Proposed && chronicle.Met(e.Type) {
			named = append(named, Named{ID: e.ID, Names: e.Names, Person: e.Type == "character"})
		}
	}
	texts := make([]Text, len(s.Scenes))
	for i := range s.Scenes {
		texts[i] = s.Scenes[i].text
	}
	s.finder = NewFinder(named, texts)
	for i := range s.Scenes {
		sc := &s.Scenes[i]
		said := map[string]string{}
		known := []string{}
		say := func(id, how string) {
			if _, is := s.entry[id]; is && said[id] == "" {
				said[id] = how
				known = append(known, id)
			}
		}
		say(sc.POV, "pov")
		say(sc.Place, "place")
		for _, id := range sc.Added {
			say(id, "added")
		}
		found, unsure := s.finder.Find(sc.text, known, append(s.otherLives(sc.When), sc.Not...))
		sc.Unsure = unsure
		counts := map[string]int{}
		for _, m := range found {
			counts[m.Entry] = m.Count
		}
		for _, id := range known {
			sc.Who = append(sc.Who, Present{Entry: id, Count: counts[id], How: said[id]})
		}
		for _, m := range found {
			if said[m.Entry] == "" && !slices.Contains(sc.Not, m.Entry) {
				sc.Who = append(sc.Who, Present{Entry: m.Entry, Count: m.Count, How: "found"})
			}
		}
	}
}

// otherLives are the lives that a name two lives go by does not mean in a
// scene: the next before it begins, and the one before once it has.
func (s *Story) otherLives(when int) []string {
	var out []string
	for _, l := range s.View.Links {
		if l.Kind != chronicle.LinkReborn {
			continue
		}
		begins, is := s.scene[l.Begins]
		if is {
			begins = s.Scenes[begins].When
		} else if ends, died := s.scene[l.Ends]; died {
			begins = s.Scenes[ends].When + 1
		} else {
			continue
		}
		if when < begins {
			out = append(out, l.To)
		} else {
			out = append(out, l.From)
		}
	}
	return out
}

// texts keeps the words of pages read before, by file, until the file
// changes: a story is read again at each save of one of its pages.
var texts = struct {
	sync.Mutex
	files map[string]readFile
	words int
}{files: map[string]readFile{}}

type readFile struct {
	at   time.Time
	size int64
	file string // its document, empty when there is no reading it
	text Text
}

// maxWords is how many words are kept, about ten long series; past it
// everything is read again.
const maxWords = 10_000_000

func read(path string) Text {
	info, err := os.Stat(path)
	if err != nil {
		return Text{} // not written yet
	}
	texts.Lock()
	kept, ok := texts.files[path]
	texts.Unlock()
	if ok && kept.at.Equal(info.ModTime()) && kept.size == info.Size() {
		return kept.text
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return Text{}
	}
	doc, err := prosemirror.Parse(raw)
	if err != nil {
		return Text{}
	}
	t := Read(prosemirror.PlainText(doc))
	texts.Lock()
	defer texts.Unlock()
	texts.words += len(t.words) - len(texts.files[path].text.words)
	if texts.words > maxWords {
		clear(texts.files)
		texts.words = len(t.words)
	}
	texts.files[path] = readFile{at: info.ModTime(), size: info.Size(), text: t}
	return t
}
