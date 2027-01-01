// Package gamelore joins a game to a story bible (forge 394b-1,
// documentation/Game.md › Lore): which writing project a game takes its
// world from, and how the game's own lore (its lore parts, story.Lore)
// stands beside the bible's entries.
//
// The bible is only read, and always as whoever looks: a game's maker who
// may not read it sees the game's lore and nothing of the bible. Nothing of
// it is written into the game but what a person puts there, and nothing of
// the game into the bible.
package gamelore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/ops"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
)

const (
	// Type is a game's link to a story bible on the def stream, its id the
	// game's.
	Type = "gameLore"
	// Projector keeps the links, keyed gameLore.<game>.
	Projector = "game.loreLink"
	// Query is how a game's lore stands.
	Query = "game.lore"

	EventLinked   = "linked"   // Link
	EventUnlinked = "unlinked" // {}
)

// settle is how long the query waits for more changes before it reads
// again.
var settle = 200 * time.Millisecond

// Deps are what the bible is read with.
type Deps struct {
	// Bible is a writing project's story bible as the caller may read it.
	Bible func(args features.ServiceArgs, project string) chronicleservice.BibleResponse
	// Title is a writing project's title, "" when the caller may not read it.
	Title func(args features.ServiceArgs, project string) string
	// Look is an entry's look in words, line by line (forge 394f-1).
	Look func(look chronicle.Entry) []string
	// Changes tells when a story bible changed.
	Changes *chronicle.Changes
	// Stories are those the caller may read (forge 394b-2), and
	// StoriesChange rings, until ctx ends, whenever they may be others.
	Stories       func(args features.ServiceArgs) ([]Offer, error)
	StoriesChange func(ctx context.Context, tenant uint64, ring func()) error
	// Maps are a story's maps as its readers get them, for a caller who may
	// read its bible (forge 394g-1); none are given where a model asks.
	// MapsChange rings, until ctx ends, whenever a map changes.
	Maps       func(args features.ServiceArgs, project string) ([]StoryMap, error)
	MapsChange func(ctx context.Context, tenant uint64, ring func()) error
	// Start makes a story with no book as the caller and gives its project;
	// MayStart is whether there is Story Desk to make it in.
	Start    func(args features.ServiceArgs, title string) (project string, err error)
	MayStart func(args features.ServiceArgs) bool
	// Store is what the tools a model reads the lore with read the game from
	// (forge 394b-3).
	Store ops.Store
}

// Link is the writing project whose story bible a game's world is from.
type Link struct {
	Game     string    `json:"game"`
	Project  string    `json:"project,omitempty"` // its page's id; "" once it was unlinked
	LinkedBy uint64    `json:"linkedBy,string"`
	LinkedAt time.Time `json:"linkedAt"`
}

func fold(f live.Fold) (json.RawMessage, error) {
	var l Link
	switch e := f.Event; e.Type {
	case EventLinked:
		if err := json.Unmarshal(e.Data, &l); err != nil {
			return nil, err
		}
		l.LinkedBy, l.LinkedAt = e.UserID, e.Time
	case EventUnlinked:
		l.Game = e.Target.ID
	default:
		return f.State, nil
	}
	return json.Marshal(l)
}

func problem(code, path, message, fix string) []live.Problem {
	return []live.Problem{{Code: code, Path: path, Message: message, Fix: fix}}
}

// How a part of the game's lore stands to the bible.
const (
	StateOwn     = "own"     // only the game has it
	StateSame    = "same"    // its entry is as it was when it was last looked at
	StateChanged = "changed" // its entry was changed since, or never looked at
	StateGone    = "gone"    // its entry is no longer in the bible
	StateHidden  = "hidden"  // there is no bible the reader may read
)

// View is a game's lore beside the story bible it is from.
type View struct {
	Game  string `json:"game"`
	Story *Story `json:"story"` // null while it is linked to none
	// Types and Entries are the bible's, empty for who may not read it.
	Types   []Kind  `json:"types"`
	Entries []Entry `json:"entries"`
	Lore    []Item  `json:"lore"`
	// Maps are the story's and the game's (forge 394g-1).
	Maps []MapItem `json:"maps"`
	// Notices are what the check of the lore finds (forge 394b-3).
	Notices []Notice `json:"notices"`
}

// Story is the writing project a game's world is from.
type Story struct {
	Project string `json:"project"`
	Title   string `json:"title,omitempty"`
	Read    bool   `json:"read"`  // the reader may read its bible
	Write   bool   `json:"write"` // and change it
}

// Kind is a kind of entry the bible has, and what kind of lore one is.
type Kind struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Icon  string `json:"icon"`
	Lore  string `json:"lore"`
}

// Entry is one entry of the bible.
type Entry struct {
	ID      string                 `json:"id"`
	Type    string                 `json:"type"`
	Title   string                 `json:"title"`
	Names   []string               `json:"names"`
	Summary string                 `json:"summary"`
	Shown   []chronicle.ShownField `json:"shown"`
	// Mark is another one once anything of the entry is: a lore part keeps
	// the one that was seen.
	Mark string `json:"mark"`
	Part string `json:"part,omitempty"` // the game's lore part it is
	// Look is what it looks like, line by line (forge 394f-1), and Looks
	// whether it is somebody or something that can look like anything.
	Look  []string `json:"look,omitempty"`
	Looks bool     `json:"looks,omitempty"`
}

// Item is one of the game's lore parts.
type Item struct {
	story.Lore
	State string `json:"state"`
}

// loreKinds is what kind of lore an entry of a starter's type is.
var loreKinds = map[string]string{
	"character": "person", "place": "place", "society": "society", "faction": "society", "object": "object", "technology": "object",
	chronicle.TypeWorldRule: "rule", "magicRule": "rule", "physicalRule": "rule", "storyEvent": "event",
}

// MarkOf is an entry's mark: a digest of its own words and fields, which
// says nothing of them.
func MarkOf(e chronicle.Entry) string {
	raw, _ := json.Marshal([]any{e.Type, e.Title, e.Names(), e.ShortSummary, e.FullSummary, string(e.Fields)})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])[:16]
}

// view puts the two beside each other, as the caller may read them.
func view(args features.ServiceArgs, d Deps, id string, link Link, t told) (View, error) {
	v := View{Game: id, Maps: []MapItem{}, Types: []Kind{}, Entries: []Entry{}, Lore: []Item{}, Notices: []Notice{}}
	at := map[string]int{} // entries by id
	if link.Project != "" {
		v.Story = &Story{Project: link.Project}
		got := d.Bible(args, link.Project)
		if got.Common.Code >= http.StatusInternalServerError {
			return v, fmt.Errorf("the story bible: %s", got.Common.Message)
		}
		if got.Common.Code == http.StatusOK {
			v.Story.Read, v.Story.Write, v.Story.Title = true, got.Write, d.Title(args, link.Project)
			b := got.View()
			for _, t := range b.Types {
				if chronicle.Kept(t.ID) {
					continue // a map is taken as a map (forge 394g-1)
				}
				k := Kind{ID: t.ID, Title: t.Title, Icon: t.Icon, Lore: loreKinds[t.ID]}
				if k.Lore == "" {
					k.Lore = "other"
				}
				v.Types = append(v.Types, k)
			}
			looks := map[string][]string{}
			for i, e := range b.Entries {
				if e.Type == chronicle.TypeLook && d.Look != nil {
					looks[strconv.FormatUint(got.Entries[i].ParentID, 10)] = d.Look(got.Entries[i])
				}
			}
			for i, e := range b.Entries {
				if e.Proposed || chronicle.Kept(e.Type) {
					continue // nobody has said yet that it is so; or a map
				}
				at[e.ID] = len(v.Entries)
				v.Entries = append(v.Entries, Entry{ID: e.ID, Type: e.Type, Title: e.Title, Names: e.Names, Summary: e.Summary, Shown: e.Shown, Mark: MarkOf(got.Entries[i]), Look: looks[e.ID], Looks: chronicle.Met(e.Type)})
			}
		}
	}
	for _, l := range t.lore {
		it := Item{Lore: l}
		i, has := at[l.Entry]
		switch {
		case l.Entry == "":
			it.State = StateOwn
		case v.Story == nil || !v.Story.Read:
			it.State = StateHidden
		case !has:
			it.State = StateGone
		case v.Entries[i].Mark == l.Seen:
			it.State = StateSame
		default:
			it.State = StateChanged
		}
		if has {
			v.Entries[i].Part = l.ID
		}
		v.Lore = append(v.Lore, it)
	}
	var theirs []StoryMap
	if d.Maps != nil && v.Story != nil && v.Story.Read {
		var err error
		if theirs, err = d.Maps(args, link.Project); err != nil {
			return v, fmt.Errorf("the story's maps: %w", err)
		}
	}
	v.Maps = mapsOf(v, theirs, t.maps)
	v.Notices = notices(v.Entries, t.lore, t)
	return v, nil
}

// loreOf are the lore parts of a game, by id.
func loreOf(w *game.WholeGame) []story.Lore {
	out := []story.Lore{}
	for _, p := range w.List() {
		var l story.Lore
		if p.Kind == "lore" && json.Unmarshal(p.Value, &l) == nil {
			out = append(out, l)
		}
	}
	return out
}

// run answers the query and again after whatever may change it: the game's
// parts, its link and the bible.
func run(f live.Feed, d Deps) error {
	var p struct{ Game, Branch string }
	_ = json.Unmarshal(f.Params(), &p)
	args := f.Args()
	ctx, stop := context.WithCancel(f.Context())
	defer stop()
	if !live.ValidToken(p.Game) {
		return fmt.Errorf("%q is not a game's id", p.Game)
	}
	var (
		mu    sync.Mutex
		link  Link
		lore  told
		there bool
		pos   = live.Position{}
		ready = [2]bool{} // the game and its link were read
	)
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
	if d.MapsChange != nil {
		if err := d.MapsChange(ctx, args.Principal.TenantID, ring); err != nil {
			return err
		}
	}
	links, err := f.Store().Watch(ctx, args.Principal.TenantID, Projector, Type+"."+p.Game)
	if err != nil {
		return err
	}
	go func() {
		for e := range links {
			mu.Lock()
			if e == nil {
				ready[1] = true
			} else {
				link = Link{}
				if !e.Deleted {
					_ = json.Unmarshal(e.Value.Value, &link)
				}
				pos = pos.Merge(e.Value.Position())
			}
			mu.Unlock()
			ring()
		}
	}()
	ended := make(chan error, 1)
	go func() {
		ended <- game.Follow(f, p.Game, p.Branch, func(w *game.WholeGame, at live.Position) {
			mu.Lock()
			lore, there, ready[0], pos = toldOf(w), w.Game.ID != "", true, pos.Merge(at)
			mu.Unlock()
			ring()
		})
	}()
	var last []byte
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-ended:
			return err
		case <-wake:
		}
		if last != nil {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(settle):
			}
			select {
			case <-wake:
			default:
			}
		}
		mu.Lock()
		l, parts, is, at, all := link, lore, there, pos.Merge(nil), ready[0] && ready[1]
		mu.Unlock()
		if !all {
			continue
		}
		raw := []byte(`null`)
		if is {
			v, err := view(args, d, p.Game, l, parts)
			if err != nil {
				if last == nil {
					return err
				}
				continue // what was read last stands until the next change
			}
			if raw, err = json.Marshal(v); err != nil {
				return err
			}
		}
		switch {
		case last == nil:
			f.Snapshot(json.RawMessage(raw), at)
		case string(raw) == string(last):
			f.Change(live.Reached, at)
		default:
			f.Change(live.Delta{Op: "replace", Value: raw}, at)
		}
		last = raw
	}
}

// Contribute registers the link's projector and ops, and the query.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	contributeStories(reg, deps)
	contributeTools(reg, deps)
	contributeMaps(reg, deps)
	const source = "game"
	live.Projectors.Register(reg, live.Projector{
		Descriptor: extensions.Descriptor{ID: Projector, Source: source}, Title: "Games' story bibles",
		Description: "The writing project whose story bible each game's world is from, keyed gameLore.<game>: {game, project (none once it was unlinked), linkedBy, linkedAt}.",
		Area:        live.AreaDefinitions, Types: []string{Type}, Fold: fold,
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: Query, Source: source}, Title: "A game's lore",
		Description: "Who and what is in a game's world, beside the story bible it is from: {game, story: {project, title, read, write} (null while it is linked to none; read false when the caller may not read its bible), types: [{id, title, icon, lore (the kind of lore one is)}] and entries: [{id, type, title, names, summary, shown, mark, part (the game's lore part it is)}] of the bible, lore: [the game's lore parts as game.partKinds has them, each with state: own (only the game has it), same, changed (its entry was changed since somebody last held the two against each other: put the part again with seen set to the entry's mark once it was), gone (its entry is no longer in the bible) or hidden (there is no bible the caller may read)], maps: [{entry (the entry of a map of the story), title, of (the place it is a map of, by its entry), part (the game's map part), state (as of lore; out when the game does not have it), places (those its readers see: [{entry, title, lore (the game's lore part)}])}], the story's and the game's, notices: [{rule, kind, part (the lore part or dialogue to look at), says}], what a check without a model finds: somebody of whom nothing is in the game (nowhere), a text for the player that names what they do not know of by then (early), a name in a dialogue that is only nearly one (spelled)}; null when there is no such game.",
		Params:      json.RawMessage(`{"type":"object","properties":{"game":{"type":"string","description":"The game's id"},"branch":{"type":"string","description":"One of the game's branches (game.branches); left out, main"}},"required":["game"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"game":"the-mill"}`)},
		Action:      "game.read",
		Resource:    func(p features.Principal, _ json.RawMessage) string { return game.Resource(p) },
		Model:       live.ModelNever,
		Run:         func(f live.Feed) error { return run(f, deps()) },
	})

	register := func(c live.Command, decide func(d live.Decision, now Link) ([]live.NewEvent, []live.Problem)) {
		c.Source, c.Area, c.TargetType, c.Projection, c.NoBranch, c.Action = source, live.AreaDefinitions, Type, Projector, true, "game.write"
		c.Resource = func(p features.Principal, _ live.Target) string { return game.Resource(p) }
		c.Decide = func(d live.Decision) ([]live.NewEvent, []live.Problem) {
			var now Link
			if d.State != nil {
				if err := json.Unmarshal(d.State, &now); err != nil {
					return nil, problem("", "", "the game's story cannot be read: "+err.Error(), "")
				}
			}
			var g game.Game
			raw, err := d.Read(game.GamesProjector, live.Target{Area: live.AreaDefinitions, Type: game.GameType, ID: d.Target.ID})
			if err != nil || raw == nil || json.Unmarshal(raw, &g) != nil || g.Deleted {
				return nil, problem("game_not_found", "target", fmt.Sprintf("there is no game %q", d.Target.ID), "list the games with the game.games query or the game.describe tool")
			}
			return decide(d, now)
		}
		live.Commands.Register(reg, c)
	}
	back := func(d live.Decision, now Link) { // to what it was linked to
		if now.Project == "" {
			d.Undo("", live.OpOf("game.lore.unlink", d.Target.ID, map[string]any{}))
			return
		}
		d.Undo("", live.OpOf("game.lore.link", d.Target.ID, map[string]any{"project": now.Project}))
	}
	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.lore.link"}, Title: "Take a game's world from a story bible",
		Description: "Joins a game to the story bible of a writing project (a book or a series), whose people, places, societies and rules its lore is then held beside (game.lore). Nothing is copied into the game, and the bible is never changed by it. Each maker of the game sees of the bible only what they may read.",
		Events:      []string{EventLinked},
		Args:        json.RawMessage(`{"type":"object","properties":{"project":{"type":"string","description":"The writing project's page id"}},"required":["project"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"project":"0N3K"}`)},
	}, func(d live.Decision, now Link) ([]live.NewEvent, []live.Problem) {
		var a struct{ Project string }
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		if a.Project == "" || deps().Bible(d.ServiceArgs, a.Project).Common.Code != http.StatusOK {
			return nil, problem("story_not_found", "args.project", "there is no such story, or you may not read it", "ask who wrote it to share it with you")
		}
		if now.Project == a.Project {
			d.Undo("")
			return nil, nil
		}
		back(d, now)
		return []live.NewEvent{{Type: EventLinked, Data: map[string]string{"game": d.Target.ID, "project": a.Project}}}, nil
	})
	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.lore.unlink"}, Title: "Take a game apart from its story bible",
		Description: "Ends what joins a game to a story bible. The game keeps its own lore, which remembers its entries: linked to the same story again, all is as it was.",
		Events:      []string{EventUnlinked},
		Args:        json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
	}, func(d live.Decision, now Link) ([]live.NewEvent, []live.Problem) {
		if now.Project == "" {
			d.Undo("")
			return nil, nil
		}
		back(d, now)
		return []live.NewEvent{{Type: EventUnlinked, Data: map[string]any{}}}, nil
	})
}
