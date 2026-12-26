package game

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// Games (forge 393c-1): a game a tenant's people make is a definition on
// the def stream (type game, projector game.games), and each thing it is
// made of, a step, a dialogue, a place, is a definition of its own (type
// gamePart, projector game.parts) holding what the package's file for it
// would (features/game/story: Kinds). So two people at work on two things
// never meet, and a game can be written as files and read back.
//
// A part is refused when its own file would be: a field nobody knows, a
// wrong type. What it names of the rest of the game may not be there yet,
// or no longer; game.check says so, and a game is played as it last was
// whole.

const (
	// GameType is a game's target type on the def stream.
	GameType = "game"
	// GamesProjector folds each game, keyed game.<id>.
	GamesProjector = "game.games"
	// PartType is a part's: its id is <game>_<kind>_<id>.
	PartType = "gamePart"
	// PartsProjector folds each part, keyed gamePart.<id>.
	PartsProjector = "game.parts"
	// MaxPart bounds what one part holds, in bytes.
	MaxPart = 256 << 10
	// partsSettle is how long a game must be still before it is put
	// together again for who follows it: making one from a package commits
	// hundreds of parts at once.
	partsSettle = 100 * time.Millisecond
)

// Events of a game's part, beside deleted.
const EventPut = "put" // {game, kind, id, value}

// Game is a game definition as the projection keeps it.
type Game struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Description string    `json:"description,omitempty"`
	Format      int       `json:"format"`
	Deleted     bool      `json:"deleted,omitempty"`
	Version     uint64    `json:"version"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

const gameFields = `{id, title, description, format (the version of its files), deleted, version, createdAt, updatedAt}`

// Part is one of the things a game is made of, as the projection keeps it.
type Part struct {
	Game      string          `json:"game"`
	Kind      string          `json:"kind"`
	ID        string          `json:"id,omitempty"` // "" for rules and play, of which a game has one
	Value     json.RawMessage `json:"value"`
	Deleted   bool            `json:"deleted,omitempty"`
	Version   uint64          `json:"version"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

const partFields = `{game, kind, id, value (what its file holds: game.partKinds says what for each kind), version, updatedAt}`

type gameChange struct {
	Game        *Game   `json:"game,omitempty"`
	Title       *string `json:"title,omitempty"`
	Description *string `json:"description,omitempty"`
}

type partChange struct {
	Game  string          `json:"game"`
	Kind  string          `json:"kind"`
	ID    string          `json:"id,omitempty"`
	Value json.RawMessage `json:"value,omitempty"`
}

func foldGame(f live.Fold) (json.RawMessage, error) {
	var g Game
	if f.State != nil {
		if err := json.Unmarshal(f.State, &g); err != nil {
			return nil, err
		}
	}
	var c gameChange
	if err := json.Unmarshal(f.Event.Data, &c); err != nil {
		return nil, err
	}
	switch f.Event.Type {
	case EventCreated:
		if c.Game == nil {
			return f.State, nil
		}
		g = *c.Game
		g.CreatedAt = f.Event.Time
	case EventChanged:
		if c.Title != nil {
			g.Title = *c.Title
		}
		if c.Description != nil {
			g.Description = *c.Description
		}
	case EventDeleted:
		g.Deleted = true
	case EventRestored:
		g.Deleted = false
	default:
		return f.State, nil
	}
	g.Version++
	g.UpdatedAt = f.Event.Time
	return json.Marshal(g)
}

func foldPart(f live.Fold) (json.RawMessage, error) {
	var p Part
	if f.State != nil {
		if err := json.Unmarshal(f.State, &p); err != nil {
			return nil, err
		}
	}
	var c partChange
	if err := json.Unmarshal(f.Event.Data, &c); err != nil {
		return nil, err
	}
	switch f.Event.Type {
	case EventPut:
		p.Game, p.Kind, p.ID, p.Value, p.Deleted = c.Game, c.Kind, c.ID, c.Value, false
	case EventDeleted:
		p.Value, p.Deleted = json.RawMessage(`null`), true
	default:
		return f.State, nil
	}
	p.Version++
	p.UpdatedAt = f.Event.Time
	return json.Marshal(p)
}

// PartID is a part's target id. A game's and a part's own ids hold no _.
func PartID(game, kind, id string) string {
	if id == "" {
		return game + "_" + kind
	}
	return game + "_" + kind + "_" + id
}

func gameTarget(id string) live.Target {
	return live.Target{Area: live.AreaDefinitions, Type: GameType, ID: id}
}

func partTarget(game, kind, id string) live.Target {
	return live.Target{Area: live.AreaDefinitions, Type: PartType, ID: PartID(game, kind, id)}
}

var gameID = regexp.MustCompile(`^[a-z][A-Za-z0-9]*(-[A-Za-z0-9]+)*$`)

// gameSlug is a game's id from its title: The mill is the-mill.
func gameSlug(title string) string {
	var b strings.Builder
	gap := false
	for _, r := range strings.ToLower(title) {
		if r > unicode.MaxASCII || !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			gap = gap || r != '\''
			continue
		}
		if b.Len() == 0 && unicode.IsDigit(r) {
			b.WriteString("game-")
		} else if gap && b.Len() > 0 {
			b.WriteByte('-')
		}
		gap = false
		b.WriteRune(r)
		if b.Len() >= 40 {
			break
		}
	}
	if b.Len() == 0 {
		return "game"
	}
	return b.String()
}

// packageIDs are the packages a game may be made from.
func packageIDs() []string {
	entries, _ := fs.ReadDir(packageFiles, "packages")
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Name()
	}
	return out
}

func checkTitle(title string) (string, []live.Problem) {
	title = strings.TrimSpace(title)
	if title == "" || utf8.RuneCountInString(title) > MaxName {
		return "", problem("", "args.title", fmt.Sprintf("a game needs a title of at most %d characters", MaxName), "")
	}
	return title, nil
}

func checkDescription(s string) (string, []live.Problem) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > 1000 {
		return "", problem("", "args.description", "a description is at most 1000 characters", "")
	}
	return s, nil
}

const partSchema = `"game":{"type":"string","description":"The game's id"},
  "kind":{"type":"string","description":"What kind of thing it is, e.g. step or dialogue (game.partKinds lists them)"},
  "id":{"type":"string","description":"Its id in the game, unique among its kind, e.g. arrive; leave it out for rules and play, of which a game has one"}`

func contributeGames(reg *extensions.Registry, deps func() Deps) {
	live.Projectors.Register(reg, live.Projector{
		Descriptor: extensions.Descriptor{ID: GamesProjector, Source: source}, Title: "Games",
		Description: "Each game definition, keyed game.<id>: " + gameFields,
		Area:        live.AreaDefinitions, Types: []string{GameType}, Fold: foldGame, Branchable: true,
	})
	live.Projectors.Register(reg, live.Projector{
		Descriptor: extensions.Descriptor{ID: PartsProjector, Source: source}, Title: "Games' parts",
		Description: "What each game is made of, keyed gamePart.<game>_<kind>_<id>: " + partFields,
		Area:        live.AreaDefinitions, Types: []string{PartType}, Fold: foldPart, Branchable: true,
	})
	report := func(game func(live.Target) string) func(features.ServiceArgs, live.Target, uint64) any {
		return func(args features.ServiceArgs, t live.Target, seq uint64) any {
			return reportOf(args, deps(), game(t), t, seq)
		}
	}
	register := func(c live.Command, decide func(d live.Decision, g Game) ([]live.NewEvent, []live.Problem)) {
		c.Source = source
		c.Area, c.TargetType, c.Projection = live.AreaDefinitions, GameType, GamesProjector
		c.Action = "game.write"
		c.NoBranch = c.ID != "game.set" // a game is made and deleted whole, with its branches
		c.Resource = func(p features.Principal, _ live.Target) string { return Resource(p) }
		c.Report = report(func(t live.Target) string { return t.ID })
		c.Decide = func(d live.Decision) ([]live.NewEvent, []live.Problem) {
			var g Game
			if d.State != nil {
				if err := json.Unmarshal(d.State, &g); err != nil {
					return nil, problem("", "", "the game cannot be read: "+err.Error(), "")
				}
			}
			if d.Command != "game.create" && (g.ID == "" || g.Deleted != (d.Command == "game.restore")) {
				return nil, noGame(d.Target.ID, "target")
			}
			return decide(d, g)
		}
		live.Commands.Register(reg, c)
	}

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.create"}, Title: "Make a game",
		Description: "Makes a story game of its own: a title, and the parts it starts with, copied from a package. Its parts (steps, dialogues, places, items: game.partKinds) are then put, changed and removed one by one with game.putPart, game.changePart and game.removePart.",
		Args: json.RawMessage(`{"type":"object","properties":{
  "title":{"type":"string","description":"The game's title, at most 80 characters, e.g. The mill"},
  "description":{"type":"string","description":"What it is about, in a sentence or two"},
  "from":{"type":"string","description":"The package its first parts are copied from: blank (one step, the default) or sample (a small whole story to change)"},
  "files":{"type":"object",` + filesArg + `, to make it of these in place of a package's; they must be a whole game, and game.json gives its id"}},"required":["title"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"title":"The mill","from":"sample"}`)},
		Events:   []string{EventCreated, EventPut},
		NewTargetFor: func(args features.ServiceArgs, raw json.RawMessage) string {
			var a struct {
				Title string `json:"title"`
				Files struct {
					Game struct {
						ID string `json:"id"`
					} `json:"game.json"`
				} `json:"files"`
			}
			_ = json.Unmarshal(raw, &a)
			if id := a.Files.Game.ID; id != "" {
				return id // refused if it is taken: its files are changed with game.putFiles
			}
			base := gameSlug(a.Title)
			id, store := base, deps().Store
			for n := 2; store != nil; n++ {
				if _, taken, err := store.Get(args.Context(), args.Principal.TenantID, GamesProjector, GameType+"."+id); err != nil || !taken {
					break
				}
				id = fmt.Sprintf("%s-%d", base, n)
			}
			return id
		},
	}, func(d live.Decision, g Game) ([]live.NewEvent, []live.Problem) {
		if g.ID != "" {
			return nil, problem("game_exists", "target", fmt.Sprintf("there is a game %q already, or was one", d.Target.ID), "leave the target out to have an id made from the title, or bring it back with game.restore")
		}
		if !gameID.MatchString(d.Target.ID) || len(d.Target.ID) > 60 {
			return nil, problem("", "target", fmt.Sprintf("%q cannot be a game's id", d.Target.ID), "begin it with a small letter and use letters, digits and dashes, or leave it out")
		}
		var a struct {
			Title       string                     `json:"title"`
			Description string                     `json:"description"`
			From        string                     `json:"from"`
			Files       map[string]json.RawMessage `json:"files"`
		}
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		title, ps := checkTitle(a.Title)
		if ps != nil {
			return nil, ps
		}
		description, ps := checkDescription(a.Description)
		if ps != nil {
			return nil, ps
		}
		var parts []story.File
		if a.Files != nil {
			if a.From != "" {
				return nil, problem("", "args.from", "a game is made from a package or from files, not both", "")
			}
			if len(d.Args) > MaxFiles {
				return nil, tooMuch()
			}
			said, read, err := story.Parts(a.Files)
			if err == nil {
				said.ID, said.Title = d.Target.ID, title
				_, err = story.Build(said, read)
			}
			if err != nil {
				return nil, problem("part_wrong", "args.files", err.Error(), "")
			}
			parts = read
		} else {
			if a.From == "" {
				a.From = "blank"
			}
			if !slices.Contains(packageIDs(), a.From) {
				return nil, problem("", "args.from", fmt.Sprintf("there is no package %q", a.From), "use blank or sample")
			}
			files, _ := fs.Sub(packageFiles, "packages/"+a.From)
			_, read, err := story.Files(files)
			if err != nil {
				return nil, problem("", "args.from", err.Error(), "")
			}
			parts = read
		}
		d.Undo("", live.OpOf("game.delete", d.Target.ID, map[string]any{}))
		events := []live.NewEvent{{Type: EventCreated, Data: gameChange{Game: &Game{ID: d.Target.ID, Title: title, Description: description, Format: story.Format}}}}
		for _, p := range parts {
			t := partTarget(d.Target.ID, p.Kind, p.ID)
			events = append(events, live.NewEvent{Type: EventPut, Target: &t, Data: partChange{Game: d.Target.ID, Kind: p.Kind, ID: p.ID, Value: p.Value}})
		}
		return events, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.set"}, Title: "Change a game",
		Description: "Changes a game's title or description. What it is made of is changed with game.putPart and game.changePart.",
		Args: json.RawMessage(`{"type":"object","properties":{
  "title":{"type":"string","description":"The game's new title"},
  "description":{"type":"string","description":"What it is about; empty takes it away"}}}`),
		Examples: []json.RawMessage{json.RawMessage(`{"title":"The old mill"}`)},
		Events:   []string{EventChanged},
	}, func(d live.Decision, g Game) ([]live.NewEvent, []live.Problem) {
		var a struct {
			Title       *string `json:"title"`
			Description *string `json:"description"`
		}
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		c, undo := gameChange{}, map[string]any{}
		if a.Title != nil {
			title, ps := checkTitle(*a.Title)
			if ps != nil {
				return nil, ps
			}
			if title != g.Title {
				c.Title, undo["title"] = &title, g.Title
			}
		}
		if a.Description != nil {
			description, ps := checkDescription(*a.Description)
			if ps != nil {
				return nil, ps
			}
			if description != g.Description {
				c.Description, undo["description"] = &description, g.Description
			}
		}
		if len(undo) == 0 {
			d.Undo("")
			return nil, nil
		}
		d.Undo("", live.OpOf("game.set", d.Target.ID, undo))
		return []live.NewEvent{{Type: EventChanged, Data: c}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.delete"}, Title: "Delete a game",
		Description: "Deletes a game. Its parts are kept with it, and game.restore brings all of it back.",
		Args:        json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Events:      []string{EventDeleted},
	}, func(d live.Decision, _ Game) ([]live.NewEvent, []live.Problem) {
		d.Undo("", live.OpOf("game.restore", d.Target.ID, map[string]any{}))
		return []live.NewEvent{{Type: EventDeleted, Data: gameChange{}}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.restore"}, Title: "Bring back a game",
		Description: "Brings back a deleted game with everything it was made of.",
		Args:        json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Events:      []string{EventRestored},
	}, func(d live.Decision, _ Game) ([]live.NewEvent, []live.Problem) {
		d.Undo("", live.OpOf("game.delete", d.Target.ID, map[string]any{}))
		return []live.NewEvent{{Type: EventRestored, Data: gameChange{}}}, nil
	})

	// Parts: the target is always the one the arguments name
	part := func(c live.Command, decide func(d live.Decision, k story.Kind, a partArgs, was Part) ([]live.NewEvent, []live.Problem)) {
		c.Source = source
		c.Area, c.TargetType, c.Projection = live.AreaDefinitions, PartType, PartsProjector
		c.Action = "game.write"
		c.Resource = func(p features.Principal, _ live.Target) string { return Resource(p) }
		c.NewTargetFor = func(_ features.ServiceArgs, raw json.RawMessage) string {
			var a partArgs
			_ = json.Unmarshal(raw, &a)
			return PartID(a.Game, a.Kind, a.ID)
		}
		c.Report = report(func(t live.Target) string { game, _, _ := strings.Cut(t.ID, "_"); return game })
		c.Decide = func(d live.Decision) ([]live.NewEvent, []live.Problem) {
			var a partArgs
			if err := json.Unmarshal(d.Args, &a); err != nil {
				return nil, problem("", "args", err.Error(), "")
			}
			k, ok := story.KindOf(a.Kind)
			if !ok {
				return nil, problem("", "args.kind", fmt.Sprintf("a game has no parts of the kind %q", a.Kind), "use one game.partKinds lists")
			}
			if k.Single != (a.ID == "") {
				return nil, problem("", "args.id", map[bool]string{true: "a game has one " + k.ID + ", which has no id", false: "a " + k.ID + " needs an id"}[k.Single], "")
			}
			if d.Target.ID != PartID(a.Game, a.Kind, a.ID) {
				return nil, problem("", "target", "the target is not the part the arguments name", "leave the target out")
			}
			raw, err := d.Read(GamesProjector, gameTarget(a.Game))
			if err != nil {
				return nil, problem("", "", "the game cannot be read: "+err.Error(), "")
			}
			var g Game
			if raw == nil || json.Unmarshal(raw, &g) != nil || g.Deleted {
				return nil, noGame(a.Game, "args.game")
			}
			var was Part
			if d.State != nil {
				if err := json.Unmarshal(d.State, &was); err != nil {
					return nil, problem("", "", "the part cannot be read: "+err.Error(), "")
				}
				if was.Deleted {
					was = Part{}
				}
			}
			return decide(d, k, a, was)
		}
		live.Commands.Register(reg, c)
	}
	name := func(a partArgs) map[string]any {
		out := map[string]any{"game": a.Game, "kind": a.Kind}
		if a.ID != "" {
			out["id"] = a.ID
		}
		return out
	}
	put := func(d live.Decision, k story.Kind, a partArgs, was Part, raw json.RawMessage, path string, inverse func(value json.RawMessage) live.Op) ([]live.NewEvent, []live.Problem) {
		value, err := k.Read(a.ID, raw)
		if err != nil {
			return nil, problem("part_wrong", path, err.Error(), fmt.Sprintf("a %s holds %s", k.ID, k.Fields()))
		}
		if len(value) > MaxPart {
			return nil, problem("", path, fmt.Sprintf("a part holds at most %d KB", MaxPart>>10), "")
		}
		if was.Kind != "" && story.Same(k.Path(a.ID), was.Value, value) {
			d.Undo("")
			return nil, nil
		}
		d.Undo("", inverse(value))
		return []live.NewEvent{{Type: EventPut, Data: partChange{Game: a.Game, Kind: a.Kind, ID: a.ID, Value: value}}}, nil
	}

	part(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.putPart"}, Title: "Put a part in a game",
		Description: "Puts a part in a game, a step, a dialogue, an item, whole: a new one, or in place of the one there with its id. Refused when it holds a field its kind does not have or a wrong type; what it names of the rest of the game need not be there yet (game.check says what is missing). To change some of a part, use game.changePart.",
		Args: json.RawMessage(`{"type":"object","properties":{` + partSchema + `,
  "value":{"type":"object","description":"What it holds, by its kind (game.partKinds gives each kind's fields and an example); its id may be left out"}},"required":["game","kind","value"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"game":"the-mill","kind":"step","id":"arrive","value":{"title":"Come to the mill","how":"Walk down the road."}}`)},
		Events:   []string{EventPut},
	}, func(d live.Decision, k story.Kind, a partArgs, was Part) ([]live.NewEvent, []live.Problem) {
		raw := a.Value
		var v map[string]any
		if json.Unmarshal(raw, &v) == nil && !k.Single && v["id"] == nil && v != nil {
			v["id"] = a.ID
			raw, _ = json.Marshal(v)
		}
		return put(d, k, a, was, raw, "args.value", func(json.RawMessage) live.Op {
			undo := name(a)
			if was.Kind == "" {
				return live.OpOf("game.removePart", d.Target.ID, undo)
			}
			undo["value"] = was.Value
			return live.OpOf("game.putPart", d.Target.ID, undo)
		})
	})

	part(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.changePart"}, Title: "Change a part of a game",
		Description: "Changes some of what a part of a game holds: only the fields named, objects field by field, null taking a field away; a list is replaced whole. So two people changing different fields, or different nodes of one dialogue, both keep their change.",
		Args: json.RawMessage(`{"type":"object","properties":{` + partSchema + `,
  "set":{"type":"object","description":"The fields to change (a JSON merge patch), e.g. {\"nodes\": {\"greet\": {\"text\": \"Good morning.\"}}}"}},"required":["game","kind","set"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"game":"the-mill","kind":"step","id":"arrive","set":{"how":"Walk down the road to the mill."}}`)},
		Events:   []string{EventPut},
	}, func(d live.Decision, k story.Kind, a partArgs, was Part) ([]live.NewEvent, []live.Problem) {
		if was.Kind == "" {
			return nil, noPart(a)
		}
		var before, patch map[string]any
		if err := json.Unmarshal(was.Value, &before); err != nil {
			return nil, problem("", "", "the part cannot be read: "+err.Error(), "")
		}
		if err := json.Unmarshal(a.Set, &patch); err != nil || patch == nil {
			return nil, problem("", "args.set", "set is an object of the fields to change", "")
		}
		raw, err := json.Marshal(config.Merge(before, patch))
		if err != nil {
			return nil, problem("", "args.set", err.Error(), "")
		}
		return put(d, k, a, was, raw, "args.set", func(value json.RawMessage) live.Op {
			var after map[string]any
			_ = json.Unmarshal(value, &after)
			undo := name(a)
			undo["set"] = patchBack(before, after)
			return live.OpOf("game.changePart", d.Target.ID, undo)
		})
	})

	part(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.removePart"}, Title: "Take a part out of a game",
		Description: "Takes a part out of a game. What names it elsewhere keeps doing so until changed: game.check then says where.",
		Args:        json.RawMessage(`{"type":"object","properties":{` + partSchema + `},"required":["game","kind"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"game":"the-mill","kind":"item","id":"mint"}`)},
		Events:      []string{EventDeleted},
	}, func(d live.Decision, _ story.Kind, a partArgs, was Part) ([]live.NewEvent, []live.Problem) {
		if was.Kind == "" {
			return nil, noPart(a)
		}
		undo := name(a)
		undo["value"] = was.Value
		d.Undo("", live.OpOf("game.putPart", d.Target.ID, undo))
		return []live.NewEvent{{Type: EventDeleted, Data: partChange{Game: a.Game, Kind: a.Kind, ID: a.ID}}}, nil
	})

	gameQueries(reg)
}

type partArgs struct {
	Game  string          `json:"game"`
	Kind  string          `json:"kind"`
	ID    string          `json:"id"`
	Value json.RawMessage `json:"value"`
	Set   json.RawMessage `json:"set"`
	// Branch is for reading: a command's is its request's
	Branch string `json:"branch"`
}

func noGame(id, path string) []live.Problem {
	return problem("game_not_found", path, fmt.Sprintf("there is no game %q", id), "list the games with the game.games query or the game.describe tool")
}

func noPart(a partArgs) []live.Problem {
	return problem("part_not_found", "args.id", fmt.Sprintf("the game has no %s %q", a.Kind, a.ID), "put it there with game.putPart, or list the game's parts with game.describe")
}

// patchBack is the merge patch that takes after back to before.
func patchBack(before, after map[string]any) map[string]any {
	out := map[string]any{}
	for k := range after {
		if _, ok := before[k]; !ok {
			out[k] = nil
		}
	}
	for k, b := range before {
		a, had := after[k]
		if bm, ok := b.(map[string]any); ok && had {
			if am, ok := a.(map[string]any); ok {
				if inner := patchBack(bm, am); len(inner) > 0 {
					out[k] = inner
				}
				continue
			}
		}
		x, _ := json.Marshal(a)
		y, _ := json.Marshal(b)
		if !had || !bytes.Equal(x, y) {
			out[k] = b
		}
	}
	return out
}

// reportOf is what a command's tool says of the game after it.
func reportOf(args features.ServiceArgs, deps Deps, game string, t live.Target, seq uint64) any {
	if deps.Store == nil {
		return nil
	}
	projector := GamesProjector
	if t.Type == PartType {
		projector = PartsProjector
	}
	// The projections of a server wait for a commit
	if w, ok := deps.Store.(interface {
		WaitFor(ctx context.Context, tenant uint64, projector, key string, seq uint64, timeout time.Duration) (live.Projected, error)
	}); ok {
		if _, err := w.WaitFor(args.Context(), args.Principal.TenantID, projector, t.Key(), seq, 2*time.Second); err != nil {
			return nil
		}
	}
	w, err := ReadGame(args.Context(), deps.Store, args.Principal.TenantID, game)
	if err != nil || w == nil {
		return nil
	}
	return map[string]any{"game": game, "check": w.Check()}
}
