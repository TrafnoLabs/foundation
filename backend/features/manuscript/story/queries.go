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
	type params struct {
		Project, Page, Entry, Around, At string
		Reader, Fields                   bool
		Types                            []string
		Show, Who, Find                  string
	}
	register := func(id, title, description, schema, example string, view func(s *Story, p params) any) {
		live.Queries.Register(reg, live.Query{
			Descriptor:  extensions.Descriptor{ID: id, Source: manuscript.AppID},
			Title:       title,
			Description: description,
			Params:      json.RawMessage(`{"type":"object","properties":{` + schema + `}}`),
			Examples:    []json.RawMessage{json.RawMessage(example)},
			Run: func(f live.Feed) error {
				var p params
				_ = json.Unmarshal(f.Params(), &p)
				return follow(f, deps(), func(args features.ServiceArgs, d Deps) (any, error) {
					s, err := storyOf(args, d, p.Project, p.Page, p.Entry)
					if s == nil || err != nil {
						return nil, err
					}
					return view(s, p), nil
				})
			},
		})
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
		"What the settled books of a writing project say that its other books are held to, noted as a check read them: {project, story, write, books: [{id, title, settled, number (its place in the story), years, scenes, read (of them, as they are now), facts}], facts: [{key, id, fact, mine (in the author's words), quote, kind (always, by_then or first), label, says (who says so, when it is not the book), past (of a time before the book), state (empty, struck or untold), in (the scene), book, about, shown (the scene of another book that shows it)}] as things happen, total, who (whom there are facts about), ends (things of the past that no other book has shown), before (whether another book happens before a settled one)}."+who,
		projectParam+`,`+pageParam+`,"show":{"type":"string","description":"ends for things of the past no other book has shown yet, struck for facts the author struck out; those that stand when empty"},"who":{"type":"string","description":"Only facts about this entry, by id"},"find":{"type":"string","description":"Only facts with these words"}`,
		`{"page":"0N3K","show":"ends"}`, func(s *Story, p params) any {
			return s.CanonView(CanonArgs{Show: p.Show, Who: p.Who, Find: p.Find})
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
	s, err := Load(args, d, project)
	if errors.Is(err, ErrNone) {
		return nil, nil
	}
	return s, err
}

// follow answers with value and again after whatever may change it: the
// tenant's story bibles, pages, books or sections.
func follow(f live.Feed, d Deps, value func(args features.ServiceArgs, d Deps) (any, error)) error {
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
			if c.TenantID == args.Principal.TenantID {
				ring()
			}
		})()
	}
	for _, entity := range []string{docs.EntityPage, manuscript.EntityBook, manuscript.EntitySection, docs.EntityProject} {
		updates, err := d.Docs.Records.Projections.Updates(ctx, args.Principal.TenantID, data.Projector, entity+".*")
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
