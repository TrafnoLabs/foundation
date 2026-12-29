package gamelooks

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	gamelore "github.com/SgtFlame/foundation/backend/features/game/lore"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	toolsnodes "github.com/SgtFlame/foundation/backend/features/tools/nodes"
)

//go:embed make.json
var makeGraph []byte

//go:embed review.json
var reviewGraph []byte

//go:embed place.json
var placeGraph []byte

//go:embed placereview.json
var placeReviewGraph []byte

//go:embed prompt.json
var promptGraph []byte

//go:embed picture.json
var pictureGraph []byte

const (
	attempts   = 3
	maxPicture = chatservice.MaxImageBytes
	maxSamples = 3
	aSample    = 3000 // bytes of a model given as an example
)

// Contribute registers the record's projector, commands, calls and query,
// the graphs and the nodes only they need.
func Contribute(reg *extensions.Registry, deps func() Deps) error {
	for i, raw := range [][]byte{makeGraph, reviewGraph, promptGraph, pictureGraph, placeGraph, placeReviewGraph} {
		var g cognition.Graph
		if err := json.Unmarshal(raw, &g); err != nil {
			return fmt.Errorf("a graph of game/looks: %w", err)
		}
		cognition.Graphs.Register(reg, cognition.BuiltIn{Descriptor: extensions.Descriptor{ID: g.ID, Order: 790 + i, Source: source}, Graph: g, Editable: true})
	}
	contributeCommands(reg, deps)
	contributeCalls(reg, deps)
	contributeQuery(reg, deps)
	contributeNodes(reg, deps)
	contributePictureCommands(reg, deps)
	contributePictureCalls(reg, deps)
	contributePictureNodes(reg, deps)
	contributePlaceCalls(reg, deps)
	contributePlaceNodes(reg, deps)
	return nil
}

// briefFor is what is put before the model that makes it: the words, the
// style, what there is already and what it lacks.
func briefFor(b gamelore.Brief, now json.RawMessage, note, was string) map[string]any {
	out := map[string]any{"title": b.Part.Title, "kind": b.Kind, "summary": b.Summary, "differs": b.Part.Differs, "unsaid": b.Unsaid, "note": note, "was": was,
		"lines": numbered(b.Look), "style": map[string]any{}, "samples": samples(b), "now": string(now)}
	if b.Style != nil {
		raw, _ := json.Marshal(b.Style)
		var style map[string]any
		_ = json.Unmarshal(raw, &style)
		out["style"] = style
	}
	return out
}

func numbered(lines []string) []any {
	out := make([]any, len(lines))
	for i, l := range lines {
		out[i] = map[string]any{"n": i + 1, "line": l}
	}
	return out
}

// samples are a few models the game has, so that the next is like them.
func samples(b gamelore.Brief) []any {
	out := []any{}
	for _, p := range b.Whole.List() {
		if p.Kind == "model" && len(p.Value) <= aSample && len(out) < maxSamples && !slices.Contains(b.Part.Models, p.ID) && !ofFile(p.Value) {
			out = append(out, map[string]any{"id": p.ID, "model": string(p.Value)})
		}
	}
	return out
}

// lacks says what is wrong with a round, for the next.
func lacks(r Round) string {
	if r.Problem != "" {
		return "What was made before could not be used: " + r.Problem
	}
	out := ""
	for _, s := range r.missing() {
		out += "- Not there: " + s.Line
		if s.Why != "" && s.Person == "" {
			out += " (" + s.Why + ")"
		}
		out += "\n"
	}
	return out
}

func contributeNodes(reg *extensions.Registry, deps func() Deps) {
	which := whichLook()
	then := cognition.ExecPin(cognition.Then, "")
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "game.takeLook", Order: 1300, Source: source}, Title: "Take look", Category: "Games",
		Description: "Reads what a model of a game is made from, or held against, as whoever asked for it: how it looks line by line, the game's style, models the game has, what there is of it already with what that lacks, and the picture of its four sides. Continues by Nothing to do when it was stopped or moved on, or when the story may no longer be read: then the making ends with why.",
		Example:     "Take look after On call, its Brief in a template and its Pictures joined to Ask model",
		Tags:        []string{"game", "model", "look", "brief"},
		Kinds:       []string{livenodes.KindAction}, External: true, Effects: true,
		Sample: cognition.Values{"brief": map[string]any{"title": "The ferry", "lines": []any{map[string]any{"n": 1, "line": "flat-bottomed"}}}, "pictures": chatservice.Pictures{}, "agreed": false, "drawn": false},
		Pins: cognition.Pins{In: append([]cognition.Pin{then}, which...),
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, "Then"), cognition.ExecPin("done", "Nothing to do"),
				cognition.DataPin("brief", "Brief", "json", "{title, kind, summary, differs, unsaid, note, lines: [{n, line}], style: {summary, palette: [{color, for}], …}, samples: [{id, model}], now (the model as it is, as JSON), was (what that lacks)}"),
				cognition.DataPin("pictures", "Pictures", toolsnodes.TypePictures, "The picture it is to look like, if one was agreed on, then its four sides on one picture: front, side, back and above; none of these before a first try"),
				cognition.DataPin("agreed", "Agreed on", "bool", "Whether the first picture is what it is to look like"),
				cognition.DataPin("drawn", "Drawn", "bool", "Whether the last picture is of its four sides")}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			d := deps()
			l, id, n, err := d.of(x.ServiceArgs, in)
			none := cognition.Values{"brief": map[string]any{}, "pictures": chatservice.Pictures{}, "agreed": false, "drawn": false}
			if err != nil {
				return nil, "", err
			}
			at := l.at(n)
			reviewing := l.Step == StepReviewing && at >= 0
			if l.Run == "" || !reviewing && (l.Step != StepMaking || at >= 0) {
				return none, "done", nil
			}
			b, err := gamelore.BriefOf(x.ServiceArgs, d.Lore, l.Game, l.Branch, l.Lore)
			if err != nil {
				return none, "done", d.keep(x.ServiceArgs, id, l.Run, n, map[string]any{"failed": sentence(err)})
			}
			dataclass.Note(x.Context(), dataclass.Internal)
			b.Look = l.Lines // as they were when it was begun
			of, value, was := l.before(at, reviewing)
			if of == nil {
				_, value = modelFor(b)
			}
			out := cognition.Values{"brief": briefFor(b, value, l.Note, was), "pictures": chatservice.Pictures{}}
			sheet := ""
			if of != nil {
				sheet = of.Picture
			}
			if out["pictures"], err = d.before(x.ServiceArgs, l.Picture, sheet); err != nil {
				return nil, "", err
			}
			out["agreed"], out["drawn"] = l.Picture != "", sheet != ""
			return out, cognition.Then, nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "game.keepLook", Order: 1301, Source: source}, Title: "Keep look", Category: "Games",
		Description: "Keeps what a model call made of a look (Parts, a list of shapes) or found of it (Review, line by line), with what the call cost, and lets the making go on: a browser draws it, another try is begun, or a person looks at it. Shapes that are no model are said so to the next try. Given an Error in place of either, the job tries again and gives up after its last attempt.",
		Example:     "Keep look after Ask model, joined by Then and by Failed",
		Tags:        []string{"game", "model", "look"},
		Kinds:       []string{livenodes.KindAction}, External: true, Effects: true,
		Sample: cognition.Values{"kept": true, "problem": ""},
		Pins:   keepPins(cognition.Pin{ID: "parts", Name: "Parts", Type: "json", Optional: true, Description: "The shapes: [{shape, size, at, turn, color, …}], as a game's model has them"}),
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			return deps().keepRound(x, in, func(l Look) (map[string]any, string, error) {
				parts, _ := cognition.Get[[]any](in, "parts")
				value, err := story.ModelOf(l.Model, parts)
				if err != nil {
					return nil, err.Error(), nil
				}
				return map[string]any{"value": value}, "", nil
			})
		},
	})
}

// whichLook are the pins that say what a job is of.
func whichLook() []cognition.Pin {
	return []cognition.Pin{
		cognition.DataPin("look", "Look", "string", "The record of the model's making, by its id"),
		cognition.DataPin("run", "Run", "string", "The making the job is of"),
		cognition.DataPin("round", "Round", "number", "The try, from 1")}
}

func keepPins(made cognition.Pin) cognition.Pins {
	opt := func(id, name, typ, description string) cognition.Pin {
		return cognition.Pin{ID: id, Name: name, Type: typ, Optional: true, Description: description}
	}
	return cognition.Pins{In: append(append([]cognition.Pin{cognition.ExecPin(cognition.Then, "")}, whichLook()...), made,
		opt("review", "Review", "json", "What was found: [{n, is: there, not there or cannot tell, why}]"),
		opt("error", "Error", "string", "Why the model gave nothing"),
		opt("usage", "Usage", "json", "Ask model's usage, for what it cost")),
		Out: []cognition.Pin{cognition.ExecPin(cognition.Then, "Then"),
			cognition.DataPin("kept", "Kept", "bool", "Whether it could be used"),
			cognition.DataPin("problem", "Problem", "string", "Why it could not")}}
}

// before is what a call goes on from: the round it reviews, or the one before
// the next with what that lacks. The value is of the last round that had one.
func (l *Look) before(at int, reviewing bool) (of *Round, value json.RawMessage, was string) {
	switch {
	case reviewing:
		return &l.Rounds[at], nil, ""
	case len(l.Rounds) > 0:
		of = &l.Rounds[len(l.Rounds)-1]
		value, was = of.Value, lacks(*of)
		if value == nil { // the last was no model: from the one before
			for _, r := range l.Rounds {
				if r.Value != nil {
					value = r.Value
				}
			}
		}
	case l.From != nil:
		of, value, was = l.From, l.From.Value, lacks(*l.From)
	}
	return of, value, was
}

// keepRound keeps what a call gave: made reads what was made of a round, or
// says why it is nothing.
func (d Deps) keepRound(x *cognition.Exec, in cognition.Values, made func(l Look) (with map[string]any, problem string, err error)) (cognition.Values, string, error) {
	l, id, n, err := d.of(x.ServiceArgs, in)
	if err != nil {
		return nil, "", err
	}
	if l.Run == "" {
		return cognition.Values{"kept": false, "problem": "it was stopped"}, cognition.Then, nil
	}
	with := map[string]any{}
	usage, _ := cognition.Get[map[string]any](in, "usage")
	spent := micros(usage["costMicros"])
	failed, _ := cognition.Get[string](in, "error")
	problem := ""
	switch {
	case failed != "" && spent == 0:
		if job, ok := jobs.InfoOf(x.Context()); ok && job.Attempt < attempts {
			return nil, "", &jobs.Failure{Message: failed, Retryable: true}
		}
		problem, with["failed"] = failed, failed
	case l.Step == StepReviewing:
		if failed != "" {
			// It is paid for, and nothing is known of any line
			problem = failed
		}
		found, _ := cognition.Get[[]any](in, "review")
		with["review"] = reviewed(l.Lines, found)
	case failed != "":
		problem, with["problem"] = failed, failed
	default:
		got, wrong, err := made(l)
		if err != nil {
			return nil, "", err
		}
		if with = got; wrong != "" {
			problem, with = wrong, map[string]any{"problem": wrong}
		}
	}
	with["spent"] = spent
	if err := d.keep(x.ServiceArgs, id, l.Run, n, with); err != nil {
		return nil, "", err
	}
	return cognition.Values{"kept": problem == "", "problem": problem}, cognition.Then, nil
}

// reviewed is what was found of every line, those nothing was said of too.
func reviewed(lines []string, found []any) []Said {
	out := make([]Said, len(lines))
	for i, l := range lines {
		out[i] = Said{Line: l, Is: CannotTell}
	}
	for _, f := range found {
		m, _ := f.(map[string]any)
		n, _ := m["n"].(float64)
		i := int(n) - 1
		if i < 0 || i >= len(out) {
			continue
		}
		if is, _ := m["is"].(string); is == There || is == NotThere {
			out[i].Is = is
		}
		why, _ := m["why"].(string)
		out[i].Why = cut(why, 300)
	}
	return out
}

func micros(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(math.Round(n))
	}
	return 0
}

// of is the making a job is of; its Run is empty once that is over.
func (d Deps) of(args features.ServiceArgs, in cognition.Values) (l Look, id string, round int, err error) {
	id, _ = cognition.Get[string](in, "look")
	run, _ := cognition.Get[string](in, "run")
	n, _ := cognition.Get[float64](in, "round")
	if id == "" || run == "" || n < 1 {
		return l, "", 0, errors.New("a look is named by its record, its run and its round")
	}
	if l, err = d.now(args, id); err != nil {
		return l, "", 0, err
	}
	if l.Run != run || !l.working() || args.Principal.UserID != l.By {
		l.Run = ""
	}
	return l, id, int(n), nil
}

func (d Deps) keep(args features.ServiceArgs, id, run string, round int, with map[string]any) error {
	with["run"], with["round"] = run, round
	err := d.send(args, "game.look.keep", id, "", "", with)
	if r := (*refusal)(nil); errors.As(err, &r) && r.code == "look_moved_on" {
		return nil // somebody stopped it, and what it cost is on the record of usage
	}
	return err
}

func (d Deps) picture(args features.ServiceArgs, hash string) (chatservice.Image, error) {
	r, kept, ok, err := d.Files().Open(args.Context(), args.Principal.TenantID, hash)
	if err != nil {
		return chatservice.Image{}, err
	}
	if !ok {
		return chatservice.Image{}, errors.New("the picture of its four sides is gone")
	}
	defer r.Close()
	if kept.Size > maxPicture || kept.Type != "png" && kept.Type != "jpg" && kept.Type != "webp" {
		return chatservice.Image{}, errors.New("what was given as its four sides is no picture a model can look at")
	}
	raw, err := io.ReadAll(io.LimitReader(r, maxPicture))
	mime := "image/" + kept.Type
	if kept.Type == "jpg" {
		mime = "image/jpeg"
	}
	return chatservice.Image{MIME: mime, Data: raw}, err
}
