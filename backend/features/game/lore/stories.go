package gamelore

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/logging"
)

// The stories a game's world may be from, a new one for a game that has
// none, and which games somebody of a story is in (forge 394b-2).

var log = logging.In("game").Tags("lore")

const (
	// StoriesQuery are the stories the caller may take a game's world from.
	StoriesQuery = "game.stories"
	// StartCall starts a story of a game's own.
	StartCall = "game.lore.start"
	// OfQuery is where in games an entry of a story bible is.
	OfQuery = "game.loreOf"
)

// Offer is a story a game's world may be from.
type Offer struct {
	Project string `json:"project"`
	Title   string `json:"title"`
	Write   bool   `json:"write"` // the caller may change its bible
}

// Stories are what a game may be linked to.
type Stories struct {
	Stories []Offer `json:"stories"`
	Start   bool    `json:"start"` // the caller may start one here
}

// InGame is a game's lore part that is an entry of a story bible.
type InGame struct {
	Game  string `json:"game"`
	Title string `json:"title"` // the game's
	Part  string `json:"part"`
	Name  string `json:"name"`  // what the game calls it
	State string `json:"state"` // same or changed
}

// answer keeps a query's value: made again a while after each ring, and
// sent when it is another.
func answer(f live.Feed, wake <-chan struct{}, made func() (any, bool, error)) error {
	ctx := f.Context()
	var last []byte
	for {
		select {
		case <-ctx.Done():
			return nil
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
		v, ready, err := made()
		if err != nil && last == nil {
			return err
		}
		if err != nil || !ready {
			continue // what was read last stands until the next change
		}
		raw, err := json.Marshal(v)
		switch {
		case err != nil:
			return err
		case last == nil:
			f.Snapshot(json.RawMessage(raw), live.Position{})
		case !bytes.Equal(raw, last):
			f.Change(live.Delta{Op: "replace", Value: raw}, live.Position{})
		}
		last = raw
	}
}

// bell is a channel that holds one ring, and what rings it.
func bell() (<-chan struct{}, func()) {
	c := make(chan struct{}, 1)
	return c, func() {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

// biblesRing rings when a story bible of the caller's tenant changed.
func biblesRing(d Deps, tenant uint64, ring func()) (stop func()) {
	if d.Changes == nil {
		return func() {}
	}
	return d.Changes.Subscribe(func(c chronicle.Changed) {
		if c.TenantID == tenant && chronicle.IsProject(c.Scope) {
			ring()
		}
	})
}

func stories(f live.Feed, d Deps) error {
	wake, ring := bell()
	args := f.Args()
	if d.StoriesChange != nil {
		if err := d.StoriesChange(f.Context(), args.Principal.TenantID, ring); err != nil {
			return err
		}
	}
	ring()
	return answer(f, wake, func() (any, bool, error) {
		list, err := d.Stories(args)
		if list == nil {
			list = []Offer{}
		}
		slices.SortFunc(list, func(a, b Offer) int {
			return cmp.Or(cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)), cmp.Compare(a.Project, b.Project))
		})
		return Stories{Stories: list, Start: d.Start != nil && d.MayStart(args)}, true, err
	})
}

// loreOfEntry answers in which games an entry is, as main has them.
func loreOfEntry(f live.Feed, d Deps) error {
	var p struct{ Entry string }
	_ = json.Unmarshal(f.Params(), &p)
	args := f.Args()
	tenant := args.Principal.TenantID
	type part struct {
		game string
		lore story.Lore
	}
	var (
		mu    sync.Mutex
		links = map[string]string{} // the project by the game
		games = map[string]string{} // the title by the game
		parts = map[string]part{}   // the game's parts of this entry, by key
		read  = 0                   // projections read so far
	)
	wake, ring := bell()
	defer biblesRing(d, tenant, ring)()
	// Each entry of a projection is taken into the maps; what a branch has
	// is not in the game yet
	follow := func(projector, typ string, take func(key string, value json.RawMessage)) error {
		entries, err := f.Store().Watch(f.Context(), tenant, projector, typ+".*")
		if err != nil {
			return err
		}
		go func() {
			for e := range entries {
				mu.Lock()
				if e == nil {
					read++
				} else if key := strings.TrimPrefix(e.Key, typ+"."); !live.IsBranchID(key) {
					var v json.RawMessage
					if !e.Deleted {
						v = e.Value.Value
					}
					take(key, v)
				}
				mu.Unlock()
				ring()
			}
		}()
		return nil
	}
	if err := follow(Projector, Type, func(key string, v json.RawMessage) {
		var l Link
		_ = json.Unmarshal(v, &l)
		links[key] = l.Project
	}); err != nil {
		return err
	}
	if err := follow(game.GamesProjector, game.GameType, func(key string, v json.RawMessage) {
		var g game.Game
		delete(games, key)
		if json.Unmarshal(v, &g) == nil && !g.Deleted {
			games[key] = g.Title
		}
	}); err != nil {
		return err
	}
	if err := follow(game.PartsProjector, game.PartType, func(key string, v json.RawMessage) {
		if !strings.Contains(key, "_lore_") {
			return
		}
		delete(parts, key)
		var g game.Part
		var l story.Lore
		if json.Unmarshal(v, &g) == nil && !g.Deleted && g.Kind == "lore" && json.Unmarshal(g.Value, &l) == nil && l.Entry == p.Entry {
			parts[key] = part{g.Game, l}
		}
	}); err != nil {
		return err
	}
	return answer(f, wake, func() (any, bool, error) {
		// Which games there are is told only to who may see games, and what
		// they hold of a story only to who may read it
		if !authz.Check(args.Context(), args.Principal, "game.read", game.Resource(args.Principal)).Allowed {
			return []InGame{}, true, nil
		}
		mu.Lock()
		ready, found := read == 3, []part{}
		for _, x := range parts {
			if _, there := games[x.game]; there {
				found = append(found, x)
			}
		}
		of, titles := map[string]string{}, map[string]string{}
		for _, x := range found {
			of[x.game], titles[x.game] = links[x.game], games[x.game]
		}
		mu.Unlock()
		if !ready {
			return nil, false, nil
		}
		out := []InGame{}
		marks := map[string]string{} // the entry's mark by project; "" where it is not
		for _, x := range found {
			project := of[x.game]
			if project == "" {
				continue
			}
			mark, known := marks[project]
			if !known {
				got := d.Bible(args, project)
				if got.Common.Code >= http.StatusInternalServerError {
					return nil, false, fmt.Errorf("the story bible: %s", got.Common.Message)
				}
				for _, e := range got.Entries {
					if fmt.Sprint(e.ID) == p.Entry && e.Status == chronicle.StatusActive {
						mark = MarkOf(e)
					}
				}
				marks[project] = mark
			}
			if mark == "" {
				continue
			}
			state := StateChanged
			if x.lore.Seen == mark {
				state = StateSame
			}
			out = append(out, InGame{Game: x.game, Title: titles[x.game], Part: x.lore.ID, Name: x.lore.Title, State: state})
		}
		slices.SortFunc(out, func(a, b InGame) int {
			return cmp.Or(cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)), cmp.Compare(a.Game, b.Game), cmp.Compare(a.Part, b.Part))
		})
		return out, true, nil
	})
}

func contributeStories(reg *extensions.Registry, deps func() Deps) {
	const source = "game"
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: StoriesQuery, Source: source}, Title: "Stories a game may be from",
		Description: "The writing projects of a story whose bible the caller may read, for game.lore.link: {stories: [{project, title, write (the caller may change its bible)}], start (whether the caller may start one with the game.lore.start call)}.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Action:      "game.read",
		Resource:    func(p features.Principal, _ json.RawMessage) string { return game.Resource(p) },
		Model:       live.ModelNever,
		Run:         func(f live.Feed) error { return stories(f, deps()) },
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: OfQuery, Source: source}, Title: "Games somebody of a story is in",
		Description: "Which games an entry of a story bible is in, as each game's main has it: [{game, title, part (the game's lore part), name (what the game calls it), state: same or changed (the entry was changed since somebody of the game last looked at it)}]. Empty for who may not see games, or may not read the story.",
		Params:      json.RawMessage(`{"type":"object","properties":{"entry":{"type":"string","description":"The entry's id"}},"required":["entry"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"entry":"0"}`)},
		Model:       live.ModelNever,
		Run:         func(f live.Feed) error { return loreOfEntry(f, deps()) },
	})
	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: StartCall, Source: source}, Title: "Start a story of a game's own",
		Description: "Starts a story bible with no book yet, in Story Desk and as the caller, for a game whose world is written nowhere: {title}. Ends with one result event {project}, which game.lore.link then joins to the game.",
		Run: func(c live.CallRun) *features.ServiceResponse {
			var a struct{ Title string }
			if err := json.Unmarshal(c.Args, &a); err != nil {
				return c.Fail(http.StatusBadRequest, log.Code("invalid_args").Wrap(err))
			}
			if a.Title = strings.TrimSpace(a.Title); a.Title == "" {
				return c.Fail(http.StatusBadRequest, log.Code("invalid_args").Errorf("give the story a title"))
			}
			if d := authz.Check(c.Context(), c.Principal, "game.write", game.Resource(c.Principal)); !d.Allowed {
				return c.Fail(authz.Status, d.Err("game.write", game.Resource(c.Principal)))
			}
			d := deps()
			if d.Start == nil || !d.MayStart(c.ServiceArgs) {
				return c.Fail(http.StatusConflict, log.Code("no_story_desk").Errorf("stories are written in Story Desk, which is not installed here"))
			}
			project, err := d.Start(c.ServiceArgs, a.Title)
			if err != nil {
				return c.Fail(http.StatusBadRequest, log.Code("story_not_started").Wrap(err))
			}
			c.Emit("result", map[string]string{"project": project})
			return nil
		},
	})
}

// StoriesOf are the stories among the writing projects a principal may
// read, by what title gives of each: false for one that is no story.
func StoriesOf(ctx context.Context, p features.Principal, title func(project string) (string, bool)) []Offer {
	var out []Offer
	for scope, write := range chronicle.Projects(ctx, p) {
		id := strings.TrimPrefix(scope, chronicle.ScopeProject)
		if t, ok := title(id); ok {
			out = append(out, Offer{Project: id, Title: t, Write: write})
		}
	}
	return out
}
