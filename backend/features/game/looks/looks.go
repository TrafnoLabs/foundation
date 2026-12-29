// Package gamelooks has models made of how something in a game's story looks
// (forge 394f-2, documentation/Game.md › Models from a look), and held
// against it line by line: one model call makes it of plain shapes, the
// browser of whoever has the page open draws it from four sides, and another
// call, which did not make it, says of each line whether it is to be seen.
//
// How that goes is one record beside the game for each of its lore, on the
// game area: nothing of the game changes until a person uses what was made.
package gamelooks

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/logging"
)

var log = logging.In("game").Tags("looks")

const (
	source = "game"

	// Type is one of a game's lore and how its model comes to be, on the
	// game area; its id is IDOf's.
	Type = "gameLook"
	// Projector keeps them, keyed gameLook.<game>_look_<lore>.
	Projector = "game.lookMaking"
	// Query gives a game's.
	Query = "game.looks"

	EventStarted = "started" // a Look
	EventMoved   = "moved"   // a move

	// MaxTries is how often a model is made at most before a person looks.
	MaxTries = 4
	maxNote  = 500
)

// The graphs, both editable.
const (
	MakeGraph   = "gameLookMake"
	ReviewGraph = "gameLookReview"
)

// Where the making of one is.
const (
	StepMaking    = "making"    // a model call makes it
	StepDrawing   = "drawing"   // it waits for a browser to draw it
	StepReviewing = "reviewing" // a model call holds it against the look
	StepReady     = "ready"     // for a person to look at
	StepFailed    = "failed"    // nothing came of it
	StepNone      = ""          // put away, or used
)

// Who made it.
const (
	MadeByAI  = "ai"
	MadeAlone = "elsewhere" // a model the game has already
)

// Why it ended before every line was there.
const (
	WhyTries   = "tries"
	WhyCost    = "cost"
	WhyStopped = "stopped"
)

// What was found of a line.
const (
	There      = "there"
	NotThere   = "not there"
	CannotTell = "cannot tell"
)

// Look is how a model of one of a game's lore comes to be.
type Look struct {
	Game   string                `json:"game"`
	Lore   string                `json:"lore"`
	Area   string                `json:"area,omitempty"`  // the area part that is laid out, for a place (places.go)
	Entry  string                `json:"entry,omitempty"` // of the story bible, whose readers alone get the lines
	Run    string                `json:"run"`             // each start is another
	By     uint64                `json:"by,string"`       // whose AI it uses
	In     features.WorkspaceRef `json:"in,omitzero"`
	Branch string                `json:"branch,omitempty"`
	At     time.Time             `json:"at"`

	Made  string   `json:"made"`
	Model string   `json:"model"` // the model it is or becomes, by id
	Lines []string `json:"lines"` // of the look, as they were
	Note  string   `json:"note,omitempty"`
	// Unseen is what is heard and smelled in a place, which cannot be laid
	Unseen []string `json:"unseen,omitempty"`
	// Picture is the one that was agreed on (forge 394f-3), by its hash
	Picture string  `json:"picture,omitempty"`
	Tries   int     `json:"tries"`
	Rounds  []Round `json:"rounds"`
	From    *Round  `json:"from,omitempty"` // what it goes on from

	// What it may cost at most and has cost, in millionths as they are
	// charged; a step is only paid for when it can be brought to its end.
	Limit      int64 `json:"limit"`
	Spent      int64 `json:"spent"`
	MakeMost   int64 `json:"makeMost"`
	ReviewMost int64 `json:"reviewMost"`
	Credits    bool  `json:"credits,omitempty"`

	Step string `json:"step"`
	Why  string `json:"why,omitempty"`
	Best int    `json:"best,omitempty"` // the round to look at first
	Used *Used  `json:"used,omitempty"`
}

// Round is one try: what was made, what it looks like, and what was found.
type Round struct {
	N       int             `json:"n"`
	Value   json.RawMessage `json:"value,omitempty"`   // the model, or what was named of a place
	Laid    json.RawMessage `json:"laid,omitempty"`    // a place's LaidOut
	Problem string          `json:"problem,omitempty"` // why it is none
	Picture string          `json:"picture,omitempty"` // of its four sides, by its hash
	Review  []Said          `json:"review,omitempty"`
}

// Said is what was found of a line.
type Said struct {
	Line   string `json:"line"`
	Is     string `json:"is"`
	Why    string `json:"why,omitempty"`
	Person string `json:"person,omitempty"` // what a person says over it
}

// Now is what holds of a line: a person's word before a model's.
func (s Said) Now() string {
	if s.Person != "" {
		return s.Person
	}
	return s.Is
}

// Used is what a person took into the game last.
type Used struct {
	At      time.Time `json:"at"`
	By      uint64    `json:"by,string"`
	Model   string    `json:"model"`
	Made    string    `json:"made"`
	Lines   []string  `json:"lines"` // of the look, as they were then
	Tries   int       `json:"tries"` // how many it took
	Round   Round     `json:"round"` // the one taken, without its model, which the game has
	Spent   int64     `json:"spent,omitempty"`
	Credits bool      `json:"credits,omitempty"`
}

// move is what happens to one while it is made.
type move struct {
	Round *Round `json:"round,omitempty"` // a new one, or the one of its number as it is now
	Spent int64  `json:"spent,omitempty"` // more
	Step  string `json:"step"`
	Why   string `json:"why,omitempty"`
	Best  int    `json:"best,omitempty"`
	Used  int    `json:"used,omitempty"`  // the round a person took
	Model string `json:"model,omitempty"` // with used
}

// IDOf is the record of one of a game's lore.
func IDOf(game, lore string) string { return game + "_look_" + lore }

func (l *Look) id() string {
	if l.Area != "" {
		return PlaceIDOf(l.Game, l.Area)
	}
	return IDOf(l.Game, l.Lore)
}

func fold(f live.Fold) (json.RawMessage, error) {
	var now Look
	if f.State != nil {
		if err := json.Unmarshal(f.State, &now); err != nil {
			return nil, err
		}
	}
	switch e := f.Event; e.Type {
	case EventStarted:
		next := Look{}
		if err := json.Unmarshal(e.Data, &next); err != nil {
			return nil, err
		}
		next.By, next.At, next.Used = e.UserID, e.Time, now.Used
		now = next
	case EventMoved:
		var m move
		if err := json.Unmarshal(e.Data, &m); err != nil {
			return nil, err
		}
		now.take(m)
		if i := now.at(m.Used); i >= 0 {
			r := now.Rounds[i]
			r.Value, r.Laid = nil, nil
			now.Used = &Used{At: e.Time, By: e.UserID, Model: m.Model, Made: now.Made, Lines: now.Lines, Tries: len(now.Rounds), Round: r, Spent: now.Spent, Credits: now.Credits}
		}
		if now.Step == StepNone {
			now.Rounds, now.From, now.Lines, now.Note, now.Best, now.Unseen = nil, nil, nil, "", 0, nil
		}
	default:
		return f.State, nil
	}
	return json.Marshal(now)
}

func (l *Look) take(m move) {
	l.Step, l.Why, l.Spent = m.Step, m.Why, l.Spent+m.Spent
	if m.Best != 0 {
		l.Best = m.Best
	}
	if m.Round != nil {
		if i := l.at(m.Round.N); i >= 0 {
			l.Rounds[i] = *m.Round
		} else {
			l.Rounds = append(l.Rounds, *m.Round)
		}
	}
}

func (l *Look) at(n int) int {
	return slices.IndexFunc(l.Rounds, func(r Round) bool { return r.N == n })
}

func (l *Look) working() bool {
	return l.Step == StepMaking || l.Step == StepDrawing || l.Step == StepReviewing
}

// missing are the lines a round has not, as they stand.
func (r Round) missing() []Said {
	var out []Said
	for _, s := range r.Review {
		if s.Now() == NotThere {
			out = append(out, s)
		}
	}
	return out
}

// best is the round with the fewest lines missing, the later of two alike;
// 0 when none has a model.
func (l *Look) best() int {
	n, least := 0, 0
	for _, r := range l.Rounds {
		if r.Problem != "" || l.Made == MadeByAI && r.Value == nil {
			continue
		}
		m := len(r.missing())
		if r.Review == nil {
			m = len(l.Lines) + 1 // nobody has held it against anything
		}
		if n == 0 || m <= least {
			n, least = r.N, m
		}
	}
	return n
}

// on is what follows a round that was made and reviewed, or was no model:
// another try while a line is missing, there are tries left and the limit
// allows for one more to be made and reviewed; else a person's turn.
func (l *Look) on(m move) move {
	l.take(m)
	last := l.Rounds[len(l.Rounds)-1]
	m.Why, m.Best = "", l.best()
	switch {
	case l.Made == MadeByAI && (last.Problem != "" || len(last.missing()) > 0):
		switch {
		case last.N >= l.Tries:
			m.Why = WhyTries
		case l.Spent+l.MakeMost+l.ReviewMost > l.Limit:
			m.Why = WhyCost
		default:
			m.Step = StepMaking
			return m
		}
	}
	m.Step = StepReady
	if m.Best == 0 {
		m.Step, m.Why = StepFailed, last.Problem
	}
	return m
}

// job is the next piece of work: making or reviewing round n.
func (l *Look) job(graph string, n int) live.Job {
	name := map[string]string{MakeGraph: "make", ReviewGraph: "review"}[graph]
	if l.Area != "" {
		graph = map[string]string{MakeGraph: PlaceGraph, ReviewGraph: PlaceReviewGraph}[graph]
	}
	in, _ := json.Marshal(map[string]any{"look": l.id(), "run": l.Run, "round": n})
	return live.Job{ID: fmt.Sprintf("look-%s-%s-%d", l.Run, name, n), Graph: graph, Inputs: in, WallSeconds: 900,
		Key: "look-" + l.Run, As: features.PrincipalRef{Kind: features.PrincipalUser, UserID: l.By}, Workspace: l.In}
}

func problem(code, path, message, fix string) []live.Problem {
	return []live.Problem{{Code: code, Path: path, Message: message, Fix: fix}}
}

var errOver = problem("look_moved_on", "", "this was stopped or begun anew meanwhile", "look at it as it is now")

func contributeCommands(reg *extensions.Registry, deps func() Deps) {
	live.Projectors.Register(reg, live.Projector{
		Descriptor: extensions.Descriptor{ID: Projector, Source: source}, Title: "Models made from looks",
		Description: "How the model of each of a game's lore comes to be, held against the lines of its look, keyed gameLook.<game>_look_<lore>, with what was used last.",
		Area:        game.Area, Types: []string{Type}, Fold: fold,
	})
	register := func(c live.Command, decide func(d live.Decision, now Look) ([]live.NewEvent, []live.Problem)) {
		c.Source, c.Area, c.TargetType, c.Projection, c.Action = source, game.Area, Type, Projector, "game.write"
		if c.Events == nil {
			c.Events = []string{EventMoved}
		}
		c.Resource = func(p features.Principal, _ live.Target) string { return game.Resource(p) }
		c.Decide = func(d live.Decision) ([]live.NewEvent, []live.Problem) {
			var now Look
			if d.State != nil {
				if err := json.Unmarshal(d.State, &now); err != nil {
					return nil, problem("", "", "the model's making cannot be read: "+err.Error(), "")
				}
			}
			return decide(d, now)
		}
		live.Commands.Register(reg, c)
	}
	moved := func(m move) []live.NewEvent { return []live.NewEvent{{Type: EventMoved, Data: m}} }
	enqueue := func(d live.Decision, j live.Job) []live.Problem {
		if out := deps().Outbox; out != nil {
			if err := out(d.ServiceArgs, game.Area); err != nil {
				return problem("", "", "the jobs cannot be reached: "+err.Error(), "try again")
			}
		}
		d.Enqueue(j)
		return nil
	}
	const which = `"run":{"type":"string","description":"The making it is of (game.looks' run)"},"round":{"type":"integer","description":"The try, from 1"}`

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.look.start"}, Title: "Begin a model from a look", Internal: true,
		Description: "Begins the making of a model, or of a check of one there is, with the look and what it may cost at most as the game.look.make and game.look.check calls found them.",
		Args:        json.RawMessage(`{"type":"object","properties":{"look":{"type":"object","description":"The making, as it begins"}},"required":["look"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"look":{"game":"the-mill","lore":"miller"}}`)},
		Events:      []string{EventStarted},
	}, func(d live.Decision, now Look) ([]live.NewEvent, []live.Problem) {
		var a struct{ Look Look }
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		if now.working() {
			return nil, problem("look_working", "", "a model is being made of it already", "wait for it, or stop it first")
		}
		if d.Target.ID != a.Look.id() {
			return nil, problem("", "target", "that is another's", "")
		}
		a.Look.By = d.Principal.UserID
		if a.Look.Step == StepMaking {
			if ps := enqueue(d, a.Look.job(MakeGraph, 1)); ps != nil {
				return nil, ps
			}
		}
		return []live.NewEvent{{Type: EventStarted, Data: a.Look}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.look.keep"}, Title: "Keep a step of a model's making", Internal: true,
		Description: "Keeps what a model call made of a look, or found of a model, and says what follows: another try, a browser to draw it, or a person to look at it. Sent by the graphs' Keep nodes.",
		Args: json.RawMessage(`{"type":"object","properties":{` + which + `,"value":{"type":"object","description":"The model made, or what was named of a place"},"laid":{"type":"object","description":"The place laid out from it"},"problem":{"type":"string","description":"Why what was made is no model"},
  "review":{"type":"array","description":"What was found, line by line","items":{"type":"object"}},"failed":{"type":"string","description":"Why there is nothing: no AI could be asked, or the look may no longer be read"},"spent":{"type":"integer","description":"What the call cost, in millionths"}},"required":["run","round"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"run":"r1","round":1,"value":{"id":"ferry","parts":[{"shape":"box","size":[1,1,1]}]}}`)},
	}, func(d live.Decision, now Look) ([]live.NewEvent, []live.Problem) {
		var a struct {
			Run             string
			Round           int
			Value, Laid     json.RawMessage
			Problem, Failed string
			Review          []Said
			Spent           int64
		}
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		if now.Run != a.Run || !now.working() {
			return nil, errOver
		}
		i := now.at(a.Round)
		if a.Failed != "" {
			m := move{Spent: a.Spent, Step: StepReady, Why: a.Failed, Best: now.best()}
			if m.Best == 0 {
				m.Step = StepFailed
			}
			return moved(m), nil
		}
		if a.Review != nil {
			if now.Step != StepReviewing || i < 0 || now.Rounds[i].Review != nil {
				return nil, nil // it was kept already
			}
			r := now.Rounds[i]
			r.Review = a.Review
			m := now.on(move{Round: &r, Spent: a.Spent})
			if m.Step == StepMaking {
				if ps := enqueue(d, now.job(MakeGraph, a.Round+1)); ps != nil {
					return nil, ps
				}
			}
			return moved(m), nil
		}
		if now.Step != StepMaking || i >= 0 {
			return nil, nil
		}
		r := Round{N: a.Round, Value: a.Value, Laid: a.Laid, Problem: a.Problem}
		if a.Problem == "" {
			return moved(move{Round: &r, Spent: a.Spent, Step: StepDrawing}), nil
		}
		m := now.on(move{Round: &r, Spent: a.Spent})
		if m.Step == StepMaking {
			if ps := enqueue(d, now.job(MakeGraph, a.Round+1)); ps != nil {
				return nil, ps
			}
		}
		return moved(m), nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.look.drawn"}, Title: "Show what a model looks like", NoTool: true,
		Description: "Gives the picture of a model's four sides that a browser drew, after which it is held against its look. The first picture counts.",
		Args:        json.RawMessage(`{"type":"object","properties":{` + which + `,"picture":{"type":"string","pattern":"^[0-9a-f]{64}$","description":"The picture, a file of the game's by its hash"}},"required":["run","round","picture"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"run":"r1","round":1,"picture":"0000000000000000000000000000000000000000000000000000000000000000"}`)},
	}, func(d live.Decision, now Look) ([]live.NewEvent, []live.Problem) {
		var a struct {
			Run, Picture string
			Round        int
		}
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		i := now.at(a.Round)
		if now.Run != a.Run || now.Step != StepDrawing || i < 0 || now.Rounds[i].Picture != "" {
			return nil, nil // two had it open, and the other was first
		}
		r := now.Rounds[i]
		r.Picture = a.Picture
		if ps := enqueue(d, now.job(ReviewGraph, a.Round)); ps != nil {
			return nil, ps
		}
		return moved(move{Round: &r, Step: StepReviewing}), nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.look.tick"}, Title: "Say whether a line of a look is there", NoTool: true,
		Description: "Says over a model's word whether a line of the look is to be seen on what was made; without is, the model's word holds again.",
		Args:        json.RawMessage(`{"type":"object","properties":{` + which + `,"line":{"type":"integer","minimum":0,"description":"Which line, from 0"},"is":{"type":"string","description":"there or not there; left out, what the model found"}},"required":["run","round","line"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"run":"r1","round":1,"line":0,"is":"there"}`)},
	}, func(d live.Decision, now Look) ([]live.NewEvent, []live.Problem) {
		var a struct {
			Run, Is     string
			Round, Line int
		}
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		if a.Is != "" && a.Is != There && a.Is != NotThere {
			return nil, problem("", "args.is", "a line is there or not there", "")
		}
		i := now.at(a.Round)
		if now.Run != a.Run || now.Step != StepReady || i < 0 || a.Line < 0 || a.Line >= len(now.Rounds[i].Review) {
			return nil, errOver
		}
		r := now.Rounds[i]
		r.Review = slices.Clone(r.Review)
		r.Review[a.Line].Person = a.Is
		return moved(move{Round: &r, Step: StepReady, Why: now.Why}), nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.look.stop"}, Title: "Stop the making of a model", NoTool: true,
		Description: "Stops the making of a model, leaving what was made so far to look at. With away, or when nothing was, what was made is put away.",
		Args:        json.RawMessage(`{"type":"object","properties":{"run":{"type":"string","description":"The making it is of (game.looks' run)"},"away":{"type":"boolean","description":"Put what was made away"}},"required":["run"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"run":"r1"}`)},
	}, func(d live.Decision, now Look) ([]live.NewEvent, []live.Problem) {
		var a struct {
			Run  string
			Away bool
		}
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		if now.Run != a.Run || now.Step == StepNone {
			return nil, nil
		}
		m := move{Step: StepReady, Why: WhyStopped, Best: now.best()}
		if a.Away || m.Best == 0 || now.Made == MadeAlone && now.working() {
			m = move{Step: StepNone}
		} else if !now.working() {
			return nil, nil
		}
		return moved(m), nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.look.used"}, Title: "Say that a model was used", Internal: true,
		Description: "Keeps where a model of the game came from once a person took it, sent by the game.look.use call after it changed the game.",
		Args:        json.RawMessage(`{"type":"object","properties":{` + which + `,"model":{"type":"string","description":"The game's model, by id"}},"required":["run","round","model"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"run":"r1","round":2,"model":"ferry"}`)},
	}, func(d live.Decision, now Look) ([]live.NewEvent, []live.Problem) {
		var a struct {
			Run, Model string
			Round      int
		}
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		if now.Run != a.Run || now.Step != StepReady || now.at(a.Round) < 0 {
			return nil, errOver
		}
		return moved(move{Step: StepNone, Used: a.Round, Model: a.Model}), nil
	})
}

func newRun() string { return strconv.FormatUint(features.NewTSID(), 36) }
