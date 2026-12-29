package gamelooks

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	apptools "github.com/SgtFlame/foundation/backend/features/apps/tools"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game"
	gamelore "github.com/SgtFlame/foundation/backend/features/game/lore"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	toolsnodes "github.com/SgtFlame/foundation/backend/features/tools/nodes"
)

// A place laid out from its words (forge 394g-3) comes to be as a model of a
// look does, with the same record, steps and limits: one model call names
// what is there and about where, game.Arrange gives everything its place and
// says what is lacking, a browser draws it from above and from where a player
// comes in, and another call holds it against the words. The area stays as it
// is until a person uses what was laid.

// PlacesQuery gives a game's, by area part.
const PlacesQuery = "game.places"

// The graphs, both editable.
const (
	PlaceGraph       = "gamePlaceMake"
	PlaceReviewGraph = "gamePlaceReview"
)

// PlaceIDOf is the record of one of a game's areas.
func PlaceIDOf(game, area string) string { return game + "_place_" + area }

// LaidOut is what came of a plan: the area whole, as a layout its story's
// files would have, where everything is, and what it lacks.
type LaidOut struct {
	Layout *story.Layout `json:"layout"`
	Laid   []game.Laid   `json:"laid"`
	Lacks  []game.Lack   `json:"lacks"`
}

// soundless is why what is heard and smelled is lacking.
const soundless = "an area has no sounds and no smells yet"

// placeFor reads what an area is laid out from: its words, the game with its
// areas as they stand on the branch, and the area.
func (d Deps) placeFor(args features.ServiceArgs, id, branch, lore, area string) (b gamelore.Brief, a game.GameArea, set *game.PieceSet, err error) {
	if b, err = gamelore.PlaceBriefOf(args, d.Lore, id, branch, lore); err != nil {
		return b, a, nil, err
	}
	if !slices.Contains(b.Part.Areas, area) {
		return b, a, nil, fmt.Errorf("%s is not of this area any longer: name the area in its lore", b.Part.Title)
	}
	if b.Whole.Areas, err = game.AreasOf(args.Context(), game.OnBranch(d.Lore.Store, id, branch), args.Principal.TenantID, id); err != nil {
		return b, a, nil, err
	}
	a, ok := b.Whole.Areas[area]
	if !ok {
		return b, a, nil, errors.New("the game does not have this area on this branch")
	}
	if set, ok = game.PieceSetOf(a.PieceSet); !ok {
		return b, a, nil, fmt.Errorf("there is no piece set %q", a.PieceSet)
	}
	return b, a, set, nil
}

// lay lays a plan out in the area as it stands now. A plan of which nothing
// is left, or that comes out as nobody would lay it, is a problem.
func lay(b gamelore.Brief, a game.GameArea, set *game.PieceSet, unseen []string, run string, value json.RawMessage) (LaidOut, string) {
	var p game.Plan
	if err := json.Unmarshal(value, &p); err != nil {
		return LaidOut{}, "It is not in the form that was asked for: " + err.Error()
	}
	got := game.Arrange(a, set, game.PaletteOf(b.Whole, a.Part), p, game.SeedOf(run))
	parts := map[string]string{}
	for part, other := range b.Whole.Areas {
		parts[other.ID] = part
	}
	out := LaidOut{Layout: game.LayoutOf(got.Area, func(id string) string { return parts[id] }), Laid: got.Laid, Lacks: got.Lacks}
	for _, l := range unseen {
		out.Lacks = append(out.Lacks, game.Lack{What: l, Why: soundless})
	}
	if len(got.Laid) == 0 && len(p.Ways) == 0 && len(p.Woods) == 0 || out.Layout == nil {
		why := "nothing of it could be laid"
		for _, l := range got.Lacks {
			why += "; " + l.What + ": " + l.Why
		}
		return out, cut(why, 1000)
	}
	return out, cut(strings.Join(game.LayoutWrong(got.Area, set), "; "), 1000)
}

// placeBrief is what is put before the model that names what is there.
func placeBrief(b gamelore.Brief, a game.GameArea, set *game.PieceSet, now json.RawMessage, note, was string) map[string]any {
	out := briefFor(b, now, note, was)
	delete(out, "samples")
	in := game.PaletteOf(b.Whole, a.Part)
	there := game.Sketch(a, set)
	area := map[string]any{"title": a.Name, "wide": float64(a.Width) * set.Cell, "deep": float64(a.Depth) * set.Cell, "inside": set.Interior, "map": strings.Join(there.Rows, "\n"), "heads": there.Heads, "air": len(a.Air) > 0}
	stands := []any{}
	for _, l := range there.Names {
		stands = append(stands, map[string]any{"name": l.Name, "what": l.What, "east": l.At[0], "south": l.At[1]})
	}
	area["stands"] = stands
	pieces := []any{}
	_, roads := set.EdgeTypes["road"]
	for _, p := range set.Pieces {
		// Roads and trees are laid by ways and woods
		if p.Woods || p.Bare || !p.Solid && !p.Door && slices.Contains(slices.Concat(p.Edges.N, p.Edges.E, p.Edges.S, p.Edges.W), "road") && p.Size[0]*p.Size[1] == 1 {
			continue
		}
		pieces = append(pieces, map[string]any{"id": p.ID, "title": p.Title, "description": p.Description, "wide": float64(p.Size[0]) * set.Cell, "deep": float64(p.Size[1]) * set.Cell, "door": p.Door})
	}
	area["roads"] = roads
	area["pieces"] = pieces
	models, dialogues, areas, people := []any{}, []any{}, []any{}, []any{}
	for _, p := range b.Whole.List() {
		var v struct{ Title, Name string }
		_ = json.Unmarshal(p.Value, &v)
		switch p.Kind {
		case "model":
			reach := in.Models[p.ID]
			if reach == 0 {
				reach = 2
			}
			models = append(models, map[string]any{"id": p.ID, "across": fmt.Sprintf("%.1f", reach*2)})
		case "area":
			if in.Areas[p.ID] != "" {
				areas = append(areas, map[string]any{"id": p.ID, "title": v.Title})
			}
		}
	}
	for _, l := range b.People {
		people = append(people, map[string]any{"title": l.Title, "kind": l.Kind, "dialogues": strings.Join(l.Dialogues, ", "), "models": strings.Join(l.Models, ", ")})
		for _, id := range l.Dialogues {
			dialogues = append(dialogues, id)
		}
	}
	upTo := func(all []any, n int) []any { return all[:min(len(all), n)] }
	area["models"], area["areas"], area["people"], area["dialogues"] = upTo(models, 200), upTo(areas, 100), upTo(people, 60), dialogues
	out["area"] = area
	return out
}

// laidBrief is what is laid, in words, for the one who holds it against them.
func laidBrief(l LaidOut) map[string]any {
	laid, air := []any{}, []any{}
	for _, it := range l.Laid {
		laid = append(laid, map[string]any{"name": it.Name, "what": it.What, "east": it.At[0], "south": it.At[1]})
	}
	if l.Layout != nil {
		for _, a := range l.Layout.Air {
			raw, _ := json.Marshal(a)
			air = append(air, string(raw))
		}
	}
	lacks := []any{}
	for _, k := range l.Lacks {
		if k.Why != soundless {
			lacks = append(lacks, map[string]any{"what": k.What, "why": k.Why})
		}
	}
	return map[string]any{"things": laid, "air": air, "lacks": lacks}
}

// laidOf is what came of a round's plan.
func laidOf(r Round) LaidOut {
	var out LaidOut
	_ = json.Unmarshal(r.Laid, &out)
	return out
}

// placeQuote prices tries of laying an area out and reviewing it.
func (d Deps) placeQuote(args features.ServiceArgs, b gamelore.Brief, a game.GameArea, set *game.PieceSet, tries int) (Quote, error) {
	words, _ := json.Marshal(placeBrief(b, a, set, nil, "", ""))
	return d.priced(args, PlaceGraph, PlaceReviewGraph, len(words)+aModel, tries)
}

func contributePlaceCalls(reg *extensions.Registry, deps func() Deps) {
	call := callsOf(reg, deps)
	const which = "game, branch? (as it has the area, the lore and the style; main when left out), area (the game's area part), lore (the lore part that names it, whose words it is laid out from)"
	call("game.place.quote", "What laying out a place may cost", "Says what laying out one of a game's areas from its place's words may cost at most, with which AI model: {"+which+", tries? (1 to 4)}. Ends with a result event {model, most, refused?, short?}.",
		func(c live.CallRun, d Deps, a asked, _ Look) *features.ServiceResponse {
			b, area, set, err := d.placeFor(c.ServiceArgs, a.Game, a.Branch, a.Lore, a.Area)
			if err != nil {
				c.Emit("result", Quote{Refused: sentence(err)})
				return nil
			}
			q, err := d.placeQuote(c.ServiceArgs, b, area, set, a.Tries)
			if err != nil {
				return c.Fail(http.StatusInternalServerError, log.Wrap(err))
			}
			c.Emit("result", q)
			return nil
		})
	call("game.place.make", "Lay out a place from its words", "Has one of a game's areas laid out from what is said of its place, in a job that uses the caller's AI: a model names what is there and about where, everything is put where it fits, and another call holds it against the words line by line, until every line is there, the tries are used up or it would cost more than game.place.quote said: {"+which+", tries? (1 to 4), round? (a try that was made: go on from it), note? (what is to be otherwise, in the caller's words)}. The area does not change until game.place.use. Ends with a result event {run}; game.places shows how it goes.",
		func(c live.CallRun, d Deps, a asked, now Look) *features.ServiceResponse {
			b, area, set, err := d.placeFor(c.ServiceArgs, a.Game, a.Branch, a.Lore, a.Area)
			if err != nil {
				return failOf(c, err)
			}
			q, err := d.placeQuote(c.ServiceArgs, b, area, set, a.Tries)
			if err != nil {
				return c.Fail(http.StatusInternalServerError, log.Wrap(err))
			}
			if q.Refused != "" {
				return failOf(c, errors.New(q.Refused))
			}
			l := Look{Game: a.Game, Lore: a.Lore, Area: a.Area, Entry: b.Part.Entry, Run: newRun(), In: c.Meta.Workspace, Branch: a.Branch, Made: MadeByAI, Model: a.Area, Lines: b.Look, Unseen: b.Unseen,
				Note: cut(a.Note, maxNote), Tries: a.Tries, Rounds: []Round{}, MakeMost: q.make.Most, ReviewMost: q.review.Most, Credits: q.review.Credits, Step: StepMaking}
			l.Limit = (l.MakeMost + l.ReviewMost) * int64(l.Tries)
			if a.Round > 0 {
				i := now.at(a.Round)
				if i < 0 || now.Rounds[i].Value == nil {
					return failOf(c, errors.New("that try is no longer here"))
				}
				from := now.Rounds[i]
				l.From = &from
			}
			return begin(c, d, l)
		})
	call("game.place.use", "Use what was laid out", "Lays an area out as a try has it, on the branch the caller works on, in one change that is undone as one: {game, branch?, area, round (the try to take)}. It is laid out in the area as it stands now, so what somebody put there meanwhile stays, and what was laid from words before gives way. Ends with a result event {area}.",
		func(c live.CallRun, d Deps, a asked, now Look) *features.ServiceResponse {
			i := now.at(a.Round)
			if now.Step != StepReady || i < 0 || now.Rounds[i].Value == nil {
				return failOf(c, errors.New("there is nothing of it to use: somebody used it or put it away"))
			}
			if err := apptools.Settle(c.ServiceArgs, d.Lore.Store); err != nil {
				return c.Fail(http.StatusInternalServerError, log.Wrap(err))
			}
			areas, err := game.AreasOf(c.Context(), game.OnBranch(d.Lore.Store, a.Game, a.Branch), c.Principal.TenantID, a.Game)
			if err != nil {
				return c.Fail(http.StatusInternalServerError, log.Wrap(err))
			}
			area, ok := areas[a.Area]
			if !ok {
				return failOf(c, errors.New("the game does not have this area on this branch"))
			}
			if err := d.send(c.ServiceArgs, "game.layPlace", area.ID, a.Branch, game.BranchOwner(a.Game), map[string]any{"place": now.Rounds[i].Value, "seed": game.SeedOf(now.Run)}); err != nil {
				return failOf(c, err)
			}
			if err := d.send(c.ServiceArgs, "game.look.used", now.id(), "", "", map[string]any{"run": now.Run, "round": a.Round, "model": a.Area}); err != nil {
				return failOf(c, err)
			}
			c.Emit("result", map[string]string{"area": area.ID})
			return nil
		})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: PlacesQuery, Source: source}, Title: "Places laid out from their words",
		Description: "How a game's areas come to be laid out from what is said of their places, by area part, each as game.looks gives a model's making: {<area>: {run, by, at, lore, lines, unseen (what is heard and smelled there), note, tries, rounds: [{n, value (what the model named), laid: {layout (the area as it would be), laid: [{id, name, what, at (percent east and south), moved (metres from where it was wanted)}], lacks: [{what, why}]}, problem, picture (from above and from where a player comes in, by its hash), review}], step, why, best, cost, most, used}}. game.look.drawn, game.look.tick and game.look.stop take its run too, with the target <game>_place_<area>.",
		Params:      json.RawMessage(`{"type":"object","properties":{"game":{"type":"string","description":"The game's id"}},"required":["game"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"game":"the-mill"}`)},
		Action:      "game.read",
		Resource:    func(p features.Principal, _ json.RawMessage) string { return game.Resource(p) },
		Model:       live.ModelNever,
		Run: func(f live.Feed) error {
			return followOf(f, deps(), Projector, Type, func(g string) string { return PlaceIDOf(g, "") }, func(l Look) string { return l.Entry }, show)
		},
	})
}

func contributePlaceNodes(reg *extensions.Registry, deps func() Deps) {
	which, then := whichLook(), cognition.ExecPin(cognition.Then, "")
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "game.takePlace", Order: 1310, Source: source}, Title: "Take place", Category: "Games",
		Description: "Reads what one of a game's areas is laid out from, or held against, as whoever asked for it: what is said of the place line by line, the area as it stands, the pieces, models and people the game has, what was named before with what that lacks, and the picture of it. Continues by Nothing to do when it was stopped or moved on, or when the story may no longer be read: then the making ends with why.",
		Example:     "Take place after On call, its Brief in a template and its Pictures joined to Ask model",
		Tags:        []string{"game", "area", "place", "brief"},
		Kinds:       []string{livenodes.KindAction}, External: true, Effects: true,
		Sample: cognition.Values{"brief": map[string]any{"title": "The ferry landing", "lines": []any{map[string]any{"n": 1, "line": "an inn at the end of the quay"}}}, "pictures": chatservice.Pictures{}, "drawn": false},
		Pins: cognition.Pins{In: append([]cognition.Pin{then}, which...),
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, "Then"), cognition.ExecPin("done", "Nothing to do"),
				cognition.DataPin("brief", "Brief", "json", "{title, kind, summary, differs, unsaid, note, lines: [{n, line}], style, now (what was named before, as JSON), was (what that lacks), area: {title, wide, deep (metres), inside, roads, air (whether it has light and weather already), map, heads, stands: [{name, what, east, south}], pieces: [{id, title, description, wide, deep, door}], models: [{id, across}], areas: [{id, title}], people: [{title, kind, dialogues, models}]}, laid (what is laid, when it is reviewed): {things: [{name, what, east, south}], air, lacks: [{what, why}]}}"),
				cognition.DataPin("pictures", "Pictures", toolsnodes.TypePictures, "It from above, north up, and from where a player comes in, on one picture; none before a first try"),
				cognition.DataPin("drawn", "Drawn", "bool", "Whether there is a picture")}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			d := deps()
			l, id, n, err := d.of(x.ServiceArgs, in)
			none := cognition.Values{"brief": map[string]any{}, "pictures": chatservice.Pictures{}, "drawn": false}
			if err != nil {
				return nil, "", err
			}
			at := l.at(n)
			reviewing := l.Step == StepReviewing && at >= 0
			if l.Run == "" || l.Area == "" || !reviewing && (l.Step != StepMaking || at >= 0) {
				return none, "done", nil
			}
			b, a, set, err := d.placeFor(x.ServiceArgs, l.Game, l.Branch, l.Lore, l.Area)
			if err != nil {
				return none, "done", d.keep(x.ServiceArgs, id, l.Run, n, map[string]any{"failed": sentence(err)})
			}
			dataclass.Note(x.Context(), dataclass.Internal)
			b.Look = l.Lines // as they were when it was begun
			of, value, was := l.before(at, reviewing)
			brief := placeBrief(b, a, set, value, l.Note, was)
			if reviewing {
				brief["laid"] = laidBrief(laidOf(*of))
			}
			out, sheet := cognition.Values{"brief": brief}, ""
			if of != nil {
				sheet = of.Picture
			}
			if out["pictures"], err = d.before(x.ServiceArgs, "", sheet); err != nil {
				return nil, "", err
			}
			out["drawn"] = sheet != ""
			return out, cognition.Then, nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "game.keepPlace", Order: 1311, Source: source}, Title: "Keep place", Category: "Games",
		Description: "Keeps what a model call named of a place (Place) or found of it (Review, line by line), with what the call cost, and lets the making go on. What was named is laid out in the area as it stands, each thing where it fits nearest to where it was wanted; what comes out as nobody would lay it is said so to the next try. Given an Error in place of either, the job tries again and gives up after its last attempt.",
		Example:     "Keep place after Ask model, joined by Then and by Failed",
		Tags:        []string{"game", "area", "place"},
		Kinds:       []string{livenodes.KindAction}, External: true, Effects: true,
		Sample: cognition.Values{"kept": true, "problem": ""},
		Pins:   keepPins(cognition.Pin{ID: "place", Name: "Place", Type: "json", Optional: true, Description: "What is there and about where, as game.layPlace takes it: {buildings, things, ways, people, woods, air, lacks}"}),
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			d := deps()
			return d.keepRound(x, in, func(l Look) (map[string]any, string, error) {
				place, _ := cognition.Get[map[string]any](in, "place")
				value, err := json.Marshal(place)
				if err != nil {
					return nil, "", err
				}
				b, a, set, err := d.placeFor(x.ServiceArgs, l.Game, l.Branch, l.Lore, l.Area)
				if err != nil {
					return map[string]any{"failed": sentence(err)}, "", nil
				}
				out, wrong := lay(b, a, set, l.Unseen, l.Run, value)
				if wrong != "" {
					return nil, wrong, nil
				}
				return map[string]any{"value": json.RawMessage(value), "laid": out}, "", nil
			})
		},
	})
}
