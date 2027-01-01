package story

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// The live queries over a project's story (forge 81b-1). They are Go, not
// the app's graphs, because they read the text of whole books.
const (
	CastQuery  = "story.cast"
	SceneQuery = "story.scene"
	EntryQuery = "story.entry"
	MapQuery   = "story.map"
	// FindingsQuery is what checks found (forge 81b-2)
	FindingsQuery = "story.findings"
	// CanonQuery is what settled books say (forge 81b-3)
	CanonQuery = "story.canon"
)

// Settle is how long a query waits for more changes before it reads the
// story again: longer than between two saves of someone typing would keep
// it from ever answering, so it does not start again with each.
var Settle = 400 * time.Millisecond

// Contribute registers the queries and the node that reads a passage.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	contributePassage(reg, deps)
	contributeCheck(reg, deps)
	contributeReplace(reg, deps)
	contributeUses(reg, deps)
	contributeNaming(reg, deps)
	contributeMap(reg, deps)
	contributeMapEntry(reg, deps)
	contributeAI(reg, deps)
	contributeLook(reg, deps)
	contributeBookOut(reg, deps)
	type params struct {
		Project, Page, Entry, Around, At  string
		Reader, Fields, Exact, Parts      bool
		Book, With                        string
		Types                             []string
		Show, Who, Find                   string
		From, Like, Check, Words, Map, To string
		Seed                              uint64
		Skip, Again                       []string
	}
	registerPage := func(id, title, description, schema, example string, page func(p params) string, view func(args features.ServiceArgs, d Deps, s *Story, p params) any) {
		live.Queries.Register(reg, live.Query{
			Descriptor:  extensions.Descriptor{ID: id, Source: manuscript.AppID},
			Title:       title,
			Description: description,
			Params:      json.RawMessage(`{"type":"object","properties":{` + schema + `}}`),
			Examples:    []json.RawMessage{json.RawMessage(example)},
			Model:       live.ModelMay,
			Run: func(f live.Feed) error {
				var p params
				_ = json.Unmarshal(f.Params(), &p)
				return follow(f, deps(), func(args features.ServiceArgs, d Deps) (any, error) {
					s, err := storyOf(args, d, p.Project, page(p), p.Entry)
					if s == nil || err != nil {
						return nil, err
					}
					return view(args, d, s, p), nil
				})
			},
		})
	}
	registerWith := func(id, title, description, schema, example string, view func(args features.ServiceArgs, d Deps, s *Story, p params) any) {
		registerPage(id, title, description, schema, example, func(p params) string { return p.Page }, view)
	}
	register := func(id, title, description, schema, example string, view func(s *Story, p params) any) {
		registerWith(id, title, description, schema, example, func(_ features.ServiceArgs, _ Deps, s *Story, p params) any { return view(s, p) })
	}
	const projectParam = `"project":{"type":"string","description":"The writing project's page id"}`
	const pageParam = `"page":{"type":"string","description":"A page of the book, by id"}`
	const who = " For those who may read the project; null for anyone else, and when there is none."
	register(CastQuery, "A story's people, places and world",
		"Everyone and everything of a writing project's story bible: {project, title, write, types, entries: [{id, title, type, icon, names, summary, shown, proposed, scenes (in how many), first (where first read of), ties}], offered, shared (names two entries go by), unsure (scenes with a name nobody settled), books, scenes (as things happen)}."+who,
		projectParam+`,`+pageParam, `{"project":"0N3K"}`, func(s *Story, _ params) any { return s.CastView() })
	register(SceneQuery, "Who and what is in a scene",
		"Who and what is in one scene, found by name in its text as it is saved: {project, write, scene, who: [{id, title, type, icon, summary, count, how (found, added, pov or place), first}], unsure: [{name, who}], ties (among them, as they stand there), others (everyone else, to add), types (what something new may be)}."+who,
		pageParam, `{"page":"0N3M"}`, func(s *Story, p params) any {
			if v, ok := s.SceneView(p.Page); ok {
				return v
			}
			return nil
		})
	register(EntryQuery, "Somebody or something of a story",
		"One entry of a story bible with where it is: {project, write, entry, type, scenes: [{id, title, book, count, how}] in the order they are read, first, ties: [{id, kind, text, other, begins, ends, secret, revealed, note}], lives (when they lived more than once, in order), named (what names it in a field), shared (names others go by too), form ({fields, record} for a record form), tieForm (the fields of a tie to another, whose values each tie has as record)}. The entry alone is enough."+who,
		projectParam+`,`+pageParam+`,"entry":{"type":"string","description":"The entry's id"}`, `{"project":"0N3K","entry":"720575940379279361"}`, func(s *Story, p params) any {
			if v, ok := s.EntryView(p.Entry); ok {
				return v
			}
			return nil
		})
	register(CanonQuery, "What settled books say",
		"What the settled books of a writing project say that its other books are held to, noted as a check read them: {project, story, write, books: [{id, title, settled, years, scenes, read (of them, as they are now), facts}] as things happen, facts: [{key, id, fact, mine (in the author's words), quote, kind (always, by_then or first), label, says (who says so, when it is not the book), past (of a time before the book), state (empty, struck or untold), in (the scene), book, about, shown (the scene of another book that shows it)}] as things happen, total, who (whom there are facts about), ends (things of the past that no other book has shown), before (whether another book happens before a settled one)}."+who,
		projectParam+`,`+pageParam+`,"show":{"type":"string","description":"ends for things of the past no other book has shown yet, struck for facts the author struck out; those that stand when empty"},"who":{"type":"string","description":"Only facts about this entry, by id"},"find":{"type":"string","description":"Only facts with these words"}`,
		`{"page":"0N3K","show":"ends"}`, func(s *Story, p params) any {
			return s.CanonView(CanonArgs{Show: p.Show, Who: p.Who, Find: p.Find})
		})
	register(WorldQuery, "What of a story's world has no name yet",
		"What a story speaks of and has no name for: {project, story, write, places (whether the bible has any kind for them), nameless: [{id, title, type, icon, kind, summary, scenes}] entries only called what they are, such as the harbour, unnamed: [{key, book, name (as the text calls it most), forms, also, count, scenes, first, quotes: [{key, text, scene}]}] places only the text has, what is spoken of most first, left (how many more), aside: [{key, book, name}] those the author wants no name for (manuscript.book.notice), known: [the places there are]}. Found without a model."+who,
		projectParam+`,`+pageParam, `{"page":"0N3K"}`, func(s *Story, _ params) any { return s.WorldView() })
	const entryParam = `"entry":{"type":"string","description":"The entry's id"}`
	registerWith(NamesQuery, "Names for somebody or something of a story",
		"Names for one entry of a story bible, made without a model out of the syllables of others: {project, write, off (no AI may be asked for names: it is off for the story), entry, nameless, aliases, styles: [{id, label, names, sounds}] whose names there are to sound like, from (the one used), sounds, made: [{name, why, marks: [{kind (used, text, alike or hard), text}]}], short (there are too few names to make any from), check (the same of a name of the author's own), asked: {state (working, done or failed), meaning, error, names} what a model gave, looked: {state, name, error, results: [{title, url, site, text}]} what the web has under a name}. The same seed gives the same names."+who,
		entryParam+`,"from":{"type":"string","description":"Whose names they sound like: a society's or place's entry id, all, or typed; the nearest when empty"},"like":{"type":"string","description":"Names to sound like, with commas between, for from typed"},"seed":{"type":"integer","description":"Another gives other names"},"check":{"type":"string","description":"A name of your own to look at"}`,
		`{"entry":"720575940379279361","from":"typed","like":"Marrowmere, Tolland, Wickham"}`, func(args features.ServiceArgs, d Deps, s *Story, p params) any {
			if v, ok := s.NamesView(NamesArgs{Entry: p.Entry, From: p.From, Like: p.Like, Seed: p.Seed, Check: p.Check}, asked(args, d, s.Project, p.Entry)); ok {
				if may, err := aiOf(args, d, s.Project); err == nil && may != nil {
					v.Off = may.AI == AIOff
				}
				return v
			}
			return nil
		})
	register(UsesQuery, "Where a text still calls something what it was called",
		"Where the scenes an entry is in call it by other words than its name: {entry, name, write, words (those looked for), choices: [{words, nameless}] all else it is called, uses: [{key, scene, before, words, after, becomes}] in the order they are read, total, settled: [{title, count}] settled books that have the words, in which none is changed}. The node Use name in text changes one."+who,
		entryParam+`,"words":{"type":"string","description":"One of the choices; what it was called for want of a name when empty"}`,
		`{"entry":"720575940379279361","words":"the harbour"}`, func(s *Story, p params) any {
			if v, ok := s.UsesView(p.Entry, p.Words); ok {
				return v
			}
			return nil
		})
	registerPage(FindQuery, "Where a book has some words",
		"Every place in a book's text that has some words, and what each would be with others in their place: {book, title, write, settled (nothing in it is changed from here), words, places: [{key, scene, before, words, after, becomes}] in the order they are read, at most 200, total, scenes (in how many), most (how many are changed at once)}. Only the text is looked in, not titles, notes or the story bible. Suggested text is not looked in. manuscript.replace.start changes them, by the author's own press."+who,
		`"book":{"type":"string","description":"The book's page id"},"words":{"type":"string","description":"What to look for"},"with":{"type":"string","description":"What would go in its place"},"exact":{"type":"boolean","description":"Capitals as they are typed; else any, and what goes in keeps those that were there"},"parts":{"type":"boolean","description":"Inside longer words too"}`,
		`{"book":"0N3K","words":"Sela","with":"Sella"}`, func(p params) string { return p.Book }, func(_ features.ServiceArgs, _ Deps, s *Story, p params) any {
			if v, ok := s.FoundView(p.Book, Swap{Words: p.Words, With: p.With, Exact: p.Exact, Parts: p.Parts}); ok {
				return v
			}
			return nil
		})
	live.Queries.Register(reg, live.Query{
		Descriptor:  extensions.Descriptor{ID: SearchQuery, Source: manuscript.AppID},
		Title:       "Find a passage in a book",
		Description: "The paragraphs of a book that have some words, best first: {book, title, words, titles: [scenes, chapters and parts called so], places: [{key, scene, where (its chapter and title), text (around the words), marks (the words as they are written there), show: {page, text, words} for a doc.richText to go to it}], total (paragraphs that have them), some (none has all of the words, so these have some)}. The words as a phrase come first, then what has them most and is about little else; other forms of a word are found too. With meaning, the 15 passages nearest in meaning instead, from the search index, where words need not be the same; why is then off when the book is closed to AI, or unavailable when no model answers, and unread how many scenes the index has yet to read for it. Only the text is looked in, not notes or the story bible. story.find gives every single place of exact words." + who,
		Params:      json.RawMessage(`{"type":"object","properties":{"book":{"type":"string","description":"The book's page id"},"words":{"type":"string","description":"What to look for"},"meaning":{"type":"boolean","description":"By meaning, not by words: slower, and it asks an AI model"},"order":{"type":"string","enum":["best","read"],"description":"best first, or in the order the book is read"},"most":{"type":"integer","description":"How many paragraphs, 50 when left out, at most 500"}}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"book":"0N3K","words":"harbour lamps"}`)},
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p struct {
				Book string
				SearchArgs
			}
			_ = json.Unmarshal(f.Params(), &p)
			// Asked of the index once: what is written while it is shown only
			// takes away what is no longer there
			var near []Near
			why, asked := "", false
			return follow(f, deps(), func(args features.ServiceArgs, d Deps) (any, error) {
				// What the book is kept in is noted, so that a model it may
				// not reach is not sent its paragraphs
				args.Ctx = dataclass.Ensure(args.Context())
				s, err := storyOf(args, d, "", p.Book, "")
				if s == nil || err != nil {
					return nil, err
				}
				if !p.Meaning {
					if v, ok := s.SearchView(p.Book, p.SearchArgs); ok {
						return v, nil
					}
					return nil, nil
				}
				if s.Closed { // also when it was closed since
					near, why, asked = nil, WhyOff, true
				} else if !asked {
					near, why = s.near(args, d, p.Book, p.SearchArgs)
					asked = true
				}
				v, ok := s.NearView(p.Book, p.SearchArgs, near)
				if !ok {
					return nil, nil
				}
				v.Why = why
				if why == "" && v.Words != "" {
					v.Unread = s.unread(p.Book)
				}
				return v, nil
			})
		},
	})
	register(QuestionsQuery, "The next question that builds a world",
		"One question at a time about a place or society of a story bible, or without an entry about the whole world: {project, write, entry, has (whether the bible has a kind for the answer), ask: {id, ask, field (where the answer goes; the notes when empty), title (of the rule of the world an answer makes), notes}, left, of, skipped, answered: [{id, ask, text, rule}], told: [{id, ask, text, scene}] those a passage of the books seems to answer, with its words}. The questions are fixed; no model is asked."+who,
		projectParam+`,`+pageParam+`,"entry":{"type":"string","description":"A place or society, by id; the whole world when empty"},"skip":{"type":"array","items":{"type":"string"},"description":"Questions to pass over, by id"},"again":{"type":"array","items":{"type":"string"},"description":"Questions to ask though the books seem to answer them"}`,
		`{"page":"0N3K"}`, func(s *Story, p params) any {
			if v, ok := s.QuestionsView(QuestionsArgs{Entry: p.Entry, Skip: p.Skip, Again: p.Again}); ok {
				return v
			}
			return nil
		})
	registerWith(AtlasQuery, "A story's map of its world",
		"The maps of a writing project's world, one of them drawn: {project, story, write, maps: [{id, title, place (what it is a map of; empty for the whole world), in (the map it is inside of), label}], map: {id, title, shape, width (km), tall (its height for a width of 1), speeds (km in a day: foot, horse, ship), style, picture (the author's own), svg (without its places, but with them for the reader's), places: [{id, title, at: [x, y] from the upper left, mark, scenes, reader (the reader's map shows it), inside (the map of it)}], lines, regions, undo and redo (the caller's change each is about, by id), changes}, or null when there is none yet, off: [{id, title, scenes, in, here (it belongs on this map)}] places that are not on it, bearings: [{key, text, quote, scene, own (the author said it on the map), days, by, state (holds, broken, clash, dropped or off), why, with: [{key, text, quote, scene}]}] where the books say places are, broken (how many it does not keep to), places and people to choose from, trips: [{by, label, text, km, days, path}] between from and to, walk: {who, stops: [{n, place, at, scenes, label}], path, lost} where somebody goes, as things happen}."+who,
		projectParam+`,`+pageParam+`,"map":{"type":"string","description":"Which map, by id; the whole world's when empty"},"from":{"type":"string","description":"A place on it, by entry id, to travel from"},"to":{"type":"string","description":"A place on it, by entry id, to travel to"},"who":{"type":"string","description":"Whose path through the story to show, by entry id"},"reader":{"type":"boolean","description":"The map as its readers get it: only what the author chose to show"}`,
		`{"page":"0N3K"}`, func(args features.ServiceArgs, d Deps, s *Story, p params) any {
			list, err := readMaps(args, d, s)
			if err != nil {
				return nil
			}
			return s.Atlas(list, AtlasArgs{Map: p.Map, From: p.From, To: p.To, Who: p.Who, Reader: p.Reader, User: strconv.FormatUint(uint64(args.Principal.UserID), 10)})
		})
	register(MapQuery, "How a story's people stand to each other",
		"A map of the ties between a story bible's entries, laid out: {project, nodes: [{id, label, position, type, around}], edges: [{id, source, target, label, secret}], left (how many there was no room for), scenes (to choose from, as things happen)}; around one entry or all, as things stand at a scene (at) or ever, with reader only what a reader who has read that far knows, of some types or all, and with fields also what entries' fields name."+who,
		projectParam+`,`+pageParam+`,"around":{"type":"string","description":"An entry to draw it around, by id; all of them when empty"},"at":{"type":"string","description":"A scene, by page id: the ties as they stand there; every tie when empty"},"reader":{"type":"boolean","description":"Leave out what the reader does not know yet there"},"fields":{"type":"boolean","description":"Also draw what the entries' fields name, such as where somebody lives"},"types":{"type":"array","items":{"type":"string"},"description":"Only entries of these types; all when empty"}`,
		`{"project":"0N3K","at":"0N3M"}`, func(s *Story, p params) any {
			return s.MapView(MapArgs{Around: p.Around, At: p.At, Reader: p.Reader, Types: p.Types, Fields: p.Fields})
		})
}

// storyOf is the story of a project, of the one a page is in, or of an
// entry's; nil when there is none the caller may read.
func storyOf(args features.ServiceArgs, d Deps, project, page, entry string) (*Story, error) {
	return storyIn(args, d, project, page, entry, Load)
}

func storyIn(args features.ServiceArgs, d Deps, project, page, entry string, load func(features.ServiceArgs, Deps, string) (*Story, error)) (*Story, error) {
	if project == "" && page != "" {
		of, err := ProjectOf(args, d, page)
		if err != nil {
			return nil, err
		}
		project = of
	}
	if project == "" && entry != "" {
		project = projectOfEntry(args, d, entry)
	}
	if project == "" {
		return nil, nil
	}
	s, err := load(args, d, project)
	if errors.Is(err, ErrNone) {
		return nil, nil
	}
	return s, err
}

// follow answers with value and again after whatever may change it: the
// tenant's story bibles, pages, books or sections, or records of more types.
func follow(f live.Feed, d Deps, value func(args features.ServiceArgs, d Deps) (any, error), more ...string) error {
	return followIn(f, d, value, nil, more...)
}

// watched are the records of a type in a tenant.
type watched struct {
	tenant uint64
	entity string
}

// followIn is follow for a value that other tenants' records count in too.
func followIn(f live.Feed, d Deps, value func(args features.ServiceArgs, d Deps) (any, error), also []watched, more ...string) error {
	args := f.Args()
	ctx := args.Context()
	wake := make(chan struct{}, 1)
	ring := func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	if d.Changes != nil {
		defer d.Changes.Subscribe(func(c chronicle.Changed) {
			if c.TenantID == args.Principal.TenantID && chronicle.IsProject(c.Scope) {
				ring()
			}
		})()
	}
	if err := chronicle.OnSwitched(args, ring); err != nil {
		return err
	}
	for _, entity := range append([]string{docs.EntityPage, manuscript.EntityBook, manuscript.EntitySection, manuscript.EntityNaming, manuscript.EntityMap, manuscript.EntityMapChange, docs.EntityProject}, more...) {
		also = append(also, watched{args.Principal.TenantID, entity})
	}
	for _, w := range also {
		updates, err := d.Docs.Records.Projections.Updates(ctx, w.tenant, data.Projector, w.entity+".*")
		if err != nil {
			return err
		}
		go func() {
			for range updates {
				ring()
			}
		}()
	}
	v, err := value(args, d)
	if err != nil {
		return err
	}
	f.Snapshot(v, live.Position{})
	last, _ := json.Marshal(v)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-wake:
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(Settle):
		}
		select {
		case <-wake:
		default:
		}
		v, err := value(args, d)
		if err != nil {
			continue // what was read last stands until the next change
		}
		raw, err := json.Marshal(v)
		if err != nil {
			return err
		}
		if string(raw) != string(last) {
			last = raw
			f.Change(live.Delta{Op: "replace", Value: raw}, live.Position{})
		}
	}
}

// projectOfEntry is the writing project an entry is in; empty when it is in
// none, or its reader may not read it.
func projectOfEntry(args features.ServiceArgs, d Deps, entry string) string {
	id, err := strconv.ParseUint(entry, 10, 64)
	if err != nil || id == 0 {
		return ""
	}
	got := d.Chronicle().Get(chronicleservice.GetArgs{ServiceArgs: args, ID: id})
	if got.Common.Code >= 300 {
		return ""
	}
	project, _ := strings.CutPrefix(got.Entry.Scope, chronicle.ScopeProject)
	return project
}
