// Package companion is the ✒️ Story companion (forge 81c-1): the chat mode
// that knows the scene an author has open, the scenes before it and the
// story bible as it stands there, and the tools it reads the rest with. It
// answers from before that point: what comes later is left out of its
// context, and out of what its tools give, unless they are asked for the
// whole book.
package companion

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/docs"
	docstools "github.com/SgtFlame/foundation/backend/features/docs/tools"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/fiction"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/manuscript/story"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

// ID is the mode's id, its graph's and its context provider's.
const ID = "storyCompanion"

// The tools' names.
const (
	ReadID   = "story.read"
	SearchID = "story.search"
	EntryID  = "story.entry"
)

// Kinds are the editors the companion is chosen in: the writing app's tabs.
// It is offered beside a page of Docs too.
var Kinds = []string{"app:manuscriptapp:*"}

//go:embed companion.json
var graphJSON []byte

// Deps are what the companion reads a story with, made after the registry.
type Deps struct {
	Story   story.Deps
	Writing docstools.Deps
}

// Graph is the mode's built-in graph.
func Graph() cognition.Graph {
	var g cognition.Graph
	if err := json.Unmarshal(graphJSON, &g); err != nil {
		panic("companion: companion.json: " + err.Error()) // embedded, so a test catches it
	}
	return g
}

// Contribute registers the mode, its context and its tools.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	d := extensions.Descriptor{ID: ID, Order: 698, Source: manuscript.AppID}
	cognition.Graphs.Register(reg, cognition.BuiltIn{Descriptor: d, Graph: Graph(), Editable: true})
	conversation.Modes.Register(reg, conversation.ModeEntry{Descriptor: d, Label: "Story companion", Icon: "✒️", GraphRef: ID,
		Focus:   &conversation.Focus{Kinds: Kinds, OfferIn: []string{"app:docsapp:page"}},
		Purpose: "Talks with an author about the book they are writing, from the open scene and those before it: who knows what here, whether it is in his voice, what was promised and not paid off, where something was described."})
	conversation.ContextProviders.Register(reg, conversation.ContextProvider{
		Descriptor: d, Title: "The story so far",
		Schema: json.RawMessage(`{"type":"object","properties":{
  "enabled":{"type":"boolean","title":"Read the story so far","description":"When the chat is about a page of a book, reads the open scene, who is in it, what happens before it and the book's style first"}}}`),
		Defaults: json.RawMessage(`{"enabled": true}`),
		Gather: func(a conversation.GatherArgs) ([]conversation.ContextItem, error) {
			var set struct {
				Enabled *bool `json:"enabled"`
			}
			_ = json.Unmarshal(a.Settings, &set)
			if set.Enabled != nil && !*set.Enabled {
				return nil, nil
			}
			return gather(a.ServiceArgs, deps(), openPage(a.Workbench))
		},
		Inside: func(a conversation.GatherArgs) []string {
			return fiction.Scope(a.Context(), a.Principal.TenantID, openPage(a.Workbench))
		},
	})
	contributeTools(reg, deps)
}

// openPage is the page of a book the chat is about: what the tab focused, or
// focused before the chat, shows.
func openPage(snapshot json.RawMessage) string {
	var s struct {
		Focused  string `json:"focused"`
		Previous string `json:"previous"`
		Editors  []struct {
			Tab     string `json:"tab"`
			Subject *struct {
				Type    string            `json:"type"`
				ID      string            `json:"id"`
				Details map[string]string `json:"details"`
			} `json:"subject"`
		} `json:"editors"`
	}
	if len(snapshot) == 0 || json.Unmarshal(snapshot, &s) != nil {
		return ""
	}
	for _, tab := range []string{s.Focused, s.Previous} {
		for _, e := range s.Editors {
			if e.Tab != tab || tab == "" || e.Subject == nil {
				continue
			}
			for _, name := range []string{"section", "page", "book"} {
				if id := e.Subject.Details[name]; id != "" {
					return id
				}
			}
			if e.Subject.Type == docs.EntityPage {
				return e.Subject.ID
			}
		}
	}
	return ""
}

// gather is what a round is told of the story a page is in: nothing of any
// scene after it.
func gather(args features.ServiceArgs, d Deps, page string) ([]conversation.ContextItem, error) {
	if page == "" {
		return nil, nil
	}
	if closed, err := d.Story.Docs.Closed(args.Context(), args.Principal.TenantID, page); err == nil && closed {
		return []conversation.ContextItem{docstools.ClosedItem()}, nil
	}
	if err := chronicle.PageOff(args, page); err != nil {
		return []conversation.ContextItem{docstools.OffItem(err)}, nil
	}
	s, err := load(args, d, page)
	if errors.Is(err, dataclass.ErrClosed) {
		return []conversation.ContextItem{docstools.ClosedItem()}, nil
	}
	if err != nil && !errors.Is(err, story.ErrNone) {
		return nil, err
	}
	// The project's style and reference pages, but for scenes among them
	items, perr := docstools.ProjectItems(args, d.Writing, page, func(ref string) bool {
		if s == nil {
			return false
		}
		_, scene := s.SceneOf(ref)
		return scene
	})
	if perr != nil || s == nil {
		return items, perr
	}
	at := s.PointAt(page)
	i, _ := s.SceneOf(page)
	around, ok := at.Around(page)
	if !ok {
		items = append(items, conversation.ContextItem{Kind: ID, Title: "Where they are", Score: 990,
			Text: fmt.Sprintf("No scene is open: they are looking at page %s of “%s” (a book of it, or the whole of it). Its books: %s.", page, s.Title, books(s))})
		return items, nil
	}
	open := conversation.ContextItem{Kind: ID, Title: "The open scene: " + around.Title, Score: 990,
		Text: "This is the scene they have open, page " + page + ".\n\n" + around.Text}
	if strings.TrimSpace(around.Text) == "" {
		open.Text = "The page they have open, " + page + ", has no text of its own yet."
	} else if seg, ok := segment(args, d, s, i, around.Text, false); ok {
		seg.Title, seg.Text = open.Title, open.Text
		open.Segment = &seg
	}
	items = append(items, open)
	if around.Here != "" {
		items = append(items, conversation.ContextItem{Kind: ID, Title: "Who and what is in the open scene", Text: around.Here, Score: 985})
	}
	if around.Earlier != "" {
		items = append(items, conversation.ContextItem{Kind: ID, Title: "The scenes before it, in the order they are read", Text: around.Earlier, Score: 980})
	}
	return items, nil
}

func books(s *story.Story) string {
	var out []string
	for _, b := range s.Books {
		out = append(out, "“"+b.Title+"” (page "+b.ID+")")
	}
	return strings.Join(out, ", ")
}

// load is the story a page is in, as the caller may read it and a model may
// be told of it.
func load(args features.ServiceArgs, d Deps, page string) (*story.Story, error) {
	project, err := story.ProjectOf(args, d.Story, page)
	if err != nil {
		return nil, err
	}
	if project == "" {
		return nil, story.ErrNone
	}
	if err := chronicle.PageOff(args, project); err != nil {
		return nil, err
	}
	s, err := story.ForAI(args, d.Story, project)
	if err != nil {
		return nil, err
	}
	if s.Closed {
		return nil, dataclass.ErrClosed
	}
	return s, nil
}

// segment is a passage of scene i to cite, opening its book there; at its
// words when found is set, else at its start.
func segment(args features.ServiceArgs, d Deps, s *story.Story, i int, text string, found bool) (retrieval.Scored, bool) {
	seg, ok := docstools.PageSegment(d.Writing.Root, args.Principal, map[string]any{"page": s.Scenes[i].ID, "markdown": text, "volume": s.VolumeOf(i), "title": s.Label(i)})
	if !ok {
		return seg, false
	}
	words := ""
	if found {
		words = text
		sum := sha256.Sum256([]byte(text))
		seg.ID += "-" + hex.EncodeToString(sum[:6]) // several of one scene are several
	}
	seg.Location.Link = s.Link(i, words)
	seg.Reason = ID
	return seg, true
}

const (
	atParam    = `"at":{"type":"string","minLength":1,"description":"The page the person has open, as the context gives it: nothing that is read after it is given"}`
	wholeParam = `"whole":{"type":"boolean","description":"Also what comes after that page. Only when the person asks about the whole book, or about what comes later"}`
)

const later = "after the page they have open; use it only because they asked about the whole book"

func contributeTools(reg *extensions.Registry, deps func() Deps) {
	// point is the story as far as at, or an error for the model
	point := func(call tools.Call, at string, whole bool) (story.Point, Deps, error) {
		d := deps()
		s, err := load(call.ServiceArgs, d, at)
		switch {
		case errors.Is(err, story.ErrNone):
			return story.Point{}, d, fmt.Errorf("there is no story with a page %q: give at the id of the page they have open", at)
		case err != nil:
			return story.Point{}, d, err
		}
		p := s.PointAt(at)
		if whole {
			p.At = -1
		}
		return p, d, nil
	}
	// place names a scene for the model, marked when it is after at
	place := func(p story.Point, from story.Point, i int) map[string]any {
		m := map[string]any{"page": p.Scenes[i].ID, "title": p.Label(i)}
		if !from.Read(i) {
			m["later"] = later
		} else if from.Later(i) {
			m["happens"] = "after the open scene: nobody in that scene knows of it"
		}
		return m
	}

	tools.Tools.Register(reg, tools.Tool{
		Descriptor:  extensions.Descriptor{ID: ReadID, Order: 1260, Source: manuscript.AppID},
		Title:       "Read a part of a story",
		Description: "Reads the words of a scene, a chapter, a part or a whole book being written, a few chapters at a time, each scene a passage to cite by its [n]. It stops at the page the person has open: later scenes are left out unless whole is set. Copy words for docs.suggest or docs.comment from here exactly.",
		Input: json.RawMessage(`{"type":"object","properties":{
  "page":{"type":"string","minLength":1,"description":"The scene, chapter or book to read, by page id"},` + atParam + `,` + wholeParam + `,
  "from":{"type":"integer","minimum":0,"description":"Go on from here, as next of the answer before gave it"}},"required":["page","at"]}`),
		Effect: tools.EffectRead, App: manuscript.AppID,
		Run: func(call tools.Call) (tools.Result, error) {
			a, err := tools.Decode[struct {
				Page, At string
				Whole    bool
				From     int
			}](call)
			if err != nil {
				return tools.Result{}, err
			}
			p, d, err := point(call, a.At, a.Whole)
			if err != nil {
				return tools.Result{}, err
			}
			from := p.PointAt(a.At)
			under := p.Under(a.Page)
			if len(under) == 0 {
				return tools.Result{}, fmt.Errorf("there is no page %q in this story", a.Page)
			}
			read := slices.DeleteFunc(slices.Clone(under), func(i int) bool { return !p.Read(i) })
			if len(read) == 0 {
				return tools.Result{}, errors.New("that comes after the page they have open. Answer from what is before it; only when they asked about the whole book, or about what comes later, ask again with whole")
			}
			var scenes []map[string]any
			var cited []retrieval.Scored
			content, size, words := map[string]any{}, 0, 0
			for n := max(0, a.From); n < len(read); n++ {
				i := read[n]
				text := p.Words(i)
				if size > 0 && size+len(text) > story.PassageLength {
					content["next"] = n
					break
				}
				size += len(text)
				words += len(strings.Fields(text))
				m := place(p, from, i)
				m["text"] = text
				scenes = append(scenes, m)
				if seg, ok := segment(call.ServiceArgs, d, p.Story, i, text, false); ok {
					cited = append(cited, seg)
				}
			}
			content["scenes"] = scenes
			if len(read) < len(under) {
				content["stopped"] = "at the page they have open; what comes after it was left out"
			}
			return tools.Result{Content: content, Segments: cited, Summary: fmt.Sprintf("Read %s: %d words", plural(len(scenes), "scene"), words)}, nil
		},
	})

	tools.Tools.Register(reg, tools.Tool{
		Descriptor:  extensions.Descriptor{ID: SearchID, Order: 1261, Source: manuscript.AppID},
		Title:       "Search a story",
		Description: "Finds where a book being written, or an earlier one of its series, says something: how the harbour was described, when a ring was given, a promise to the reader. By meaning and by words, up to the page the person has open; later scenes are left out unless whole is set. Each passage has its scene and a [n] to cite it by.",
		Input: json.RawMessage(`{"type":"object","properties":{
  "query":{"type":"string","minLength":1,"description":"What to look for, in words the book is likely to use"},` + atParam + `,` + wholeParam + `,
  "count":{"type":"integer","minimum":1,"maximum":20,"description":"How many passages, 8 by default"}},"required":["query","at"]}`),
		Effect: tools.EffectRead, App: manuscript.AppID,
		Run: func(call tools.Call) (tools.Result, error) {
			a, err := tools.Decode[struct {
				Query, At string
				Whole     bool
				Count     int
			}](call)
			if err != nil {
				return tools.Result{}, err
			}
			p, d, err := point(call, a.At, a.Whole)
			if err != nil {
				return tools.Result{}, err
			}
			from := p.PointAt(a.At)
			most := a.Count
			if most <= 0 {
				most = 8
			}
			hits := merge(meant(call, d, p, a.Query), p.Search(a.Query, a.Whole, most), most)
			passages := []map[string]any{}
			var cited []retrieval.Scored
			for _, h := range hits {
				m := place(p, from, h.Scene)
				m["text"] = h.Text
				passages = append(passages, m)
				if seg, ok := segment(call.ServiceArgs, d, p.Story, h.Scene, h.Text, true); ok {
					cited = append(cited, seg)
				}
			}
			content := map[string]any{"found": passages}
			if from.At >= 0 && !a.Whole {
				content["looked"] = "as far as the page they have open"
			}
			return tools.Result{Content: content, Segments: cited, Summary: "Found " + plural(len(passages), "passage")}, nil
		},
	})

	tools.Tools.Register(reg, tools.Tool{
		Descriptor:  extensions.Descriptor{ID: EntryID, Order: 1262, Source: manuscript.AppID},
		Title:       "Somebody or something of a story",
		Description: "What a book's story bible says of a person, place, society, thing or rule of the world, by name, as it stands at the page the person has open: who they are, their traits, their ties to others then, which of them the reader does not know of yet, and the scenes they have been in so far. Read those scenes to say what somebody knows. The bible is the author's own, and may say more than has happened by then: say nothing of that unless asked about the whole book.",
		Input: json.RawMessage(`{"type":"object","properties":{
  "name":{"type":"string","minLength":1,"description":"The name, or another it goes by"},` + atParam + `,` + wholeParam + `},"required":["name","at"]}`),
		Effect: tools.EffectRead, App: manuscript.AppID,
		Run: func(call tools.Call) (tools.Result, error) {
			a, err := tools.Decode[struct {
				Name, At string
				Whole    bool
			}](call)
			if err != nil {
				return tools.Result{}, err
			}
			p, _, err := point(call, a.At, a.Whole)
			if err != nil {
				return tools.Result{}, err
			}
			stands := a.At
			if a.Whole {
				stands = ""
			}
			one, met, found := p.Someone(a.Name, stands)
			switch {
			case !found:
				return tools.Result{}, fmt.Errorf("the story bible has nobody and nothing called %q", a.Name)
			case !met:
				return tools.Result{}, fmt.Errorf("%q is not met by the page they have open. Say only that, unless they asked about the whole book: then ask again with whole", a.Name)
			}
			raw, err := json.Marshal(one)
			if err != nil {
				return tools.Result{}, err
			}
			content := map[string]any{}
			if err := json.Unmarshal(raw, &content); err != nil {
				return tools.Result{}, err
			}
			return tools.Result{Content: content, Summary: "Looked up *" + strings.NewReplacer("*", `\*`, "_", `\_`).Replace(one.Name) + "*"}, nil
		},
	})
}

// meant are the passages near a query in meaning, of the scenes read by the
// point; none when search is not available, since the words are looked for
// beside it.
func meant(call tools.Call, d Deps, p story.Point, query string) []story.Hit {
	if d.Writing.Retrieval == nil {
		return nil
	}
	args := docstools.SearchArgs(call, query, 0)
	args.TopK = 50
	args.Fiction = fiction.Rule{Only: p.Project}
	resp := d.Writing.Retrieval.Retrieve(args)
	if resp.Common.Code >= 300 {
		return nil
	}
	var out []story.Hit
	for _, s := range resp.Segments {
		page, ok := docstools.PageOf(s.Location.Path)
		if !ok {
			continue
		}
		if i, ok := p.SceneOf(page); ok && p.Read(i) {
			out = append(out, story.Hit{Scene: i, Text: s.Text})
		}
	}
	return out
}

// merge takes from two lists in turn, a passage in both once.
func merge(a, b []story.Hit, most int) []story.Hit {
	var out []story.Hit
	same := func(x, y story.Hit) bool {
		return x.Scene == y.Scene && (strings.Contains(squeeze(x.Text), squeeze(y.Text)) || strings.Contains(squeeze(y.Text), squeeze(x.Text)))
	}
	for i := range max(len(a), len(b)) {
		for _, list := range [][]story.Hit{b, a} { // the words come first: a name asked for is there by name
			if i < len(list) && len(out) < most && !slices.ContainsFunc(out, func(h story.Hit) bool { return same(h, list[i]) }) {
				out = append(out, list[i])
			}
		}
	}
	return out
}

func squeeze(s string) string { return strings.Join(strings.Fields(s), " ") }

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}
