package gamelooks

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// Pictures of how one of a game's lore looks (forge 394f-3, Game.md ›
// Pictures first), agreed on before a model is made. They are a record beside
// the game, never a part of it, so none is shipped with it.
const (
	PicturesType      = "gamePictures"
	PicturesProjector = "game.lorePictures"
	PicturesQuery     = "game.pictures"

	EventAsked   = "asked"   // an Ask
	EventArrived = "arrived" // what an ask came to: arrived
	EventPut     = "put"     // a Picture, as it is now
	EventRemoved = "removed" // {id}

	// PromptGraph writes what is asked of the image model, PictureGraph has
	// it made. Both are editable.
	PromptGraph  = "gameLookPrompt"
	PictureGraph = "gameLookPicture"

	maxPictures = 40 // of one of the game's lore
	maxCount    = 4  // made at once
	maxPrompt   = 4000
)

// What became of a picture.
const (
	Candidate  = "candidate"
	Chosen     = "chosen"
	TurnedDown = "turned down"
)

// Whose a picture is.
const (
	WhoseMade      = "made"           // here, by AI
	WhoseOurs      = "ours"           // drawn by them, or bought
	WhoseAI        = "ai"             // made by AI elsewhere
	WhoseReference = "reference only" // somebody else's: to look at, never to make anything from
)

var uploads = []string{WhoseOurs, WhoseAI, WhoseReference}

// Pictures are those of one of a game's lore.
type Pictures struct {
	Game  string    `json:"game"`
	Lore  string    `json:"lore"`
	Entry string    `json:"entry,omitempty"` // of the story bible, whose readers alone get what was said
	Items []Picture `json:"items"`
	Ask   *Ask      `json:"ask,omitempty"` // the last that was asked for
}

// Picture is one of them.
type Picture struct {
	ID     string    `json:"id"`
	File   string    `json:"file"` // of the game's files, by its hash
	Whose  string    `json:"whose"`
	State  string    `json:"state"`
	Said   string    `json:"said,omitempty"` // what is to be otherwise, or why it was turned down
	By     uint64    `json:"by,string"`
	At     time.Time `json:"at"`
	Prompt string    `json:"prompt,omitempty"`
	Model  string    `json:"model,omitempty"`
	From   string    `json:"from,omitempty"` // the picture it is a change of
}

// Ask is pictures asked of the image model.
type Ask struct {
	Run    string                `json:"run"`
	By     uint64                `json:"by,string"` // whose AI it uses
	In     features.WorkspaceRef `json:"in,omitzero"`
	Branch string                `json:"branch,omitempty"`
	At     time.Time             `json:"at"`
	Prompt string                `json:"prompt"`
	Count  int                   `json:"count"`
	Ratio  string                `json:"ratio,omitempty"`
	From   string                `json:"from,omitempty"`
	Said   string                `json:"said,omitempty"`

	About   int64 `json:"about"` // what it costs, in millionths as they are charged
	Credits bool  `json:"credits,omitempty"`

	Step string `json:"step"` // making, failed, or empty once they came
	Why  string `json:"why,omitempty"`
}

// arrived is what an ask came to: pictures, or why there are none.
type arrived struct {
	Pictures []Picture `json:"pictures,omitempty"`
	Why      string    `json:"why,omitempty"`
}

// PicturesOf is the record of one of a game's lore.
func PicturesOf(game, lore string) string { return game + "_pictures_" + lore }

func (p *Pictures) at(id string) int {
	return slices.IndexFunc(p.Items, func(i Picture) bool { return i.ID == id })
}

// Chosen is the picture everything is to look like, if one was agreed on.
func (p *Pictures) Chosen() *Picture {
	if i := slices.IndexFunc(p.Items, func(i Picture) bool { return i.State == Chosen }); i >= 0 {
		return &p.Items[i]
	}
	return nil
}

func (p *Pictures) making() bool { return p.Ask != nil && p.Ask.Step == StepMaking }

// put keeps a picture as it is now; only one is chosen.
func (p *Pictures) put(i Picture) {
	if i.State == Chosen {
		for n := range p.Items {
			if p.Items[n].State == Chosen {
				p.Items[n].State = Candidate
			}
		}
	}
	if n := p.at(i.ID); n >= 0 {
		p.Items[n] = i
	} else {
		p.Items = append(p.Items, i)
	}
}

func foldPictures(f live.Fold) (json.RawMessage, error) {
	now := Pictures{Items: []Picture{}}
	if f.State != nil {
		if err := json.Unmarshal(f.State, &now); err != nil {
			return nil, err
		}
	}
	e := f.Event
	switch e.Type {
	case EventAsked, EventPut:
		var d struct {
			Pictures
			Picture *Picture `json:"picture"`
		}
		if err := json.Unmarshal(e.Data, &d); err != nil {
			return nil, err
		}
		now.Game, now.Lore = d.Game, d.Lore
		if d.Entry != "" {
			now.Entry = d.Entry
		}
		if d.Ask != nil {
			d.Ask.By, d.Ask.At = e.UserID, e.Time
			now.Ask = d.Ask
		}
		if d.Picture != nil {
			if d.Picture.At.IsZero() {
				d.Picture.By, d.Picture.At = e.UserID, e.Time
			}
			now.put(*d.Picture)
		}
	case EventArrived:
		var a arrived
		if err := json.Unmarshal(e.Data, &a); err != nil {
			return nil, err
		}
		if now.Ask != nil {
			now.Ask.Why, now.Ask.Step = a.Why, StepNone
			if len(a.Pictures) == 0 {
				now.Ask.Step = StepFailed
			} else if i := now.at(now.Ask.From); i >= 0 {
				now.Items[i].Said = now.Ask.Said
				if now.Items[i].State == Candidate {
					now.Items[i].State = TurnedDown
				}
			}
		}
		for _, p := range a.Pictures {
			p.By, p.At = e.UserID, e.Time
			now.put(p)
		}
	case EventRemoved:
		var d struct{ ID string }
		if err := json.Unmarshal(e.Data, &d); err != nil {
			return nil, err
		}
		now.Items = slices.DeleteFunc(now.Items, func(i Picture) bool { return i.ID == d.ID })
	default:
		return f.State, nil
	}
	return json.Marshal(now)
}

func contributePictureCommands(reg *extensions.Registry, deps func() Deps) {
	live.Projectors.Register(reg, live.Projector{
		Descriptor: extensions.Descriptor{ID: PicturesProjector, Source: source}, Title: "Pictures of a game's lore",
		Description: "The pictures of how each of a game's lore is to look, made or brought, with the one agreed on, keyed gamePictures.<game>_pictures_<lore>.",
		Area:        game.Area, Types: []string{PicturesType}, Fold: foldPictures,
	})
	register := func(c live.Command, decide func(d live.Decision, now Pictures) ([]live.NewEvent, []live.Problem)) {
		c.Source, c.Area, c.TargetType, c.Projection, c.Action = source, game.Area, PicturesType, PicturesProjector, "game.write"
		c.Resource = func(p features.Principal, _ live.Target) string { return game.Resource(p) }
		c.Decide = func(d live.Decision) ([]live.NewEvent, []live.Problem) {
			var now Pictures
			if d.State != nil {
				if err := json.Unmarshal(d.State, &now); err != nil {
					return nil, problem("", "", "the pictures cannot be read: "+err.Error(), "")
				}
			}
			return decide(d, now)
		}
		live.Commands.Register(reg, c)
	}
	event := func(typ string, data any) ([]live.NewEvent, []live.Problem) {
		return []live.NewEvent{{Type: typ, Data: data}}, nil
	}
	full := problem("too_many_pictures", "", fmt.Sprintf("there are %d pictures of it already", maxPictures), "remove some that were turned down first")
	const whose = `"game":{"type":"string","description":"The game's id"},"lore":{"type":"string","description":"The game's lore part"},"entry":{"type":"string","description":"The entry of the story it is of"}`

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.picture.start"}, Title: "Begin pictures of a look", Internal: true,
		Description: "Has pictures made by the image model in a job, as the game.picture.make call found them asked for.",
		Args:        json.RawMessage(`{"type":"object","properties":{` + whose + `,"ask":{"type":"object","description":"What is asked for"}},"required":["game","lore","ask"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"game":"the-mill","lore":"miller","ask":{"run":"r1","prompt":"The miller","count":4}}`)},
		Events:      []string{EventAsked},
	}, func(d live.Decision, now Pictures) ([]live.NewEvent, []live.Problem) {
		var a Pictures
		if err := json.Unmarshal(d.Args, &a); err != nil || a.Ask == nil {
			return nil, problem("", "args", "say what is asked for", "")
		}
		if d.Target.ID != PicturesOf(a.Game, a.Lore) {
			return nil, problem("", "target", "those are another's", "")
		}
		if now.making() {
			return nil, problem("look_working", "", "pictures of it are being made already", "wait for them, or stop them first")
		}
		if len(now.Items)+a.Ask.Count > maxPictures {
			return nil, full
		}
		a.Ask.By, a.Ask.Step = d.Principal.UserID, StepMaking
		if out := deps().Outbox; out != nil {
			if err := out(d.ServiceArgs, game.Area); err != nil {
				return nil, problem("", "", "the jobs cannot be reached: "+err.Error(), "try again")
			}
		}
		in, _ := json.Marshal(map[string]any{"pictures": d.Target.ID, "run": a.Ask.Run})
		d.Enqueue(live.Job{ID: "picture-" + a.Ask.Run, Graph: PictureGraph, Inputs: in, WallSeconds: 600, Key: "picture-" + a.Ask.Run,
			As: features.PrincipalRef{Kind: features.PrincipalUser, UserID: a.Ask.By}, Workspace: a.Ask.In})
		return event(EventAsked, map[string]any{"game": a.Game, "lore": a.Lore, "entry": a.Entry, "ask": a.Ask})
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.picture.keep"}, Title: "Keep pictures that were made", Internal: true,
		Description: "Keeps the pictures an image model made, or why it made none. Sent by the Keep pictures node.",
		Args: json.RawMessage(`{"type":"object","properties":{"run":{"type":"string","description":"The asking they are of"},
  "files":{"type":"array","items":{"type":"string"},"description":"The pictures, files of the game's by their hash"},"model":{"type":"string","description":"What made them"},"why":{"type":"string","description":"Why there are none"}},"required":["run"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"run":"r1","why":"The service refused it."}`)},
		Events:   []string{EventArrived},
	}, func(d live.Decision, now Pictures) ([]live.NewEvent, []live.Problem) {
		var a struct {
			Run, Model, Why string
			Files           []string
		}
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		if !now.making() || now.Ask.Run != a.Run {
			return nil, errOver
		}
		out := arrived{Why: a.Why}
		for i, f := range a.Files {
			out.Pictures = append(out.Pictures, Picture{ID: fmt.Sprintf("%s-%d", a.Run, i+1), File: f, Whose: WhoseMade, State: Candidate, Prompt: now.Ask.Prompt, Model: a.Model, From: now.Ask.From})
		}
		return event(EventArrived, out)
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.picture.put"}, Title: "Keep a picture that was brought", Internal: true,
		Description: "Keeps a picture somebody brought, with whose it is, sent by the game.picture.add call after it looked at the file.",
		Args:        json.RawMessage(`{"type":"object","properties":{` + whose + `,"picture":{"type":"object","description":"The picture"}},"required":["game","lore","picture"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"game":"the-mill","lore":"miller","picture":{"id":"p1","whose":"ours"}}`)},
		Events:      []string{EventPut},
	}, func(d live.Decision, now Pictures) ([]live.NewEvent, []live.Problem) {
		var a struct {
			Game, Lore, Entry string
			Picture           Picture
		}
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		if d.Target.ID != PicturesOf(a.Game, a.Lore) {
			return nil, problem("", "target", "that is another's", "")
		}
		if len(now.Items) >= maxPictures {
			return nil, full
		}
		a.Picture.At = time.Time{} // whoever sends it, now
		return event(EventPut, a)
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.picture.mark"}, Title: "Choose or turn down a picture", NoTool: true,
		Description: "Says what becomes of a picture of a game's lore: the chosen one is what its model is made to look like, and there is one at most. One that is for reference only cannot be chosen.",
		Args: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string","description":"The picture's id"},"state":{"type":"string","enum":["candidate","chosen","turned down"],"description":"What becomes of it"},
  "said":{"type":"string","description":"What is wrong with it, or right; left out, it stays as it was"}},"required":["id","state"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"id":"p1","state":"chosen"}`)},
		Events:   []string{EventPut},
	}, func(d live.Decision, now Pictures) ([]live.NewEvent, []live.Problem) {
		var a struct {
			ID, State string
			Said      *string
		}
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		i := now.at(a.ID)
		if i < 0 {
			return nil, problem("picture_gone", "args.id", "that picture is no longer here", "")
		}
		p := now.Items[i]
		if a.State == Chosen && p.Whose == WhoseReference {
			return nil, problem("reference_only", "args.state", "it is for reference only, so nothing is made from it", "choose another, or bring one of your own")
		}
		was := p
		p.State = a.State
		if a.Said != nil {
			p.Said = cut(*a.Said, maxNote)
		}
		if p == was {
			return nil, nil
		}
		return event(EventPut, map[string]any{"game": now.Game, "lore": now.Lore, "picture": p})
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.picture.remove"}, Title: "Remove a picture", NoTool: true,
		Description: "Removes a picture of a game's lore that was turned down, for good.",
		Args:        json.RawMessage(`{"type":"object","properties":{"id":{"type":"string","description":"The picture's id"}},"required":["id"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"id":"p1"}`)},
		Events:      []string{EventRemoved},
	}, func(d live.Decision, now Pictures) ([]live.NewEvent, []live.Problem) {
		var a struct{ ID string }
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		i := now.at(a.ID)
		if i < 0 {
			return nil, nil
		}
		if now.Items[i].State != TurnedDown {
			return nil, problem("picture_kept", "args.id", "only a picture that was turned down is removed", "turn it down first")
		}
		return event(EventRemoved, map[string]string{"id": a.ID})
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.picture.stop"}, Title: "Stop pictures being made", NoTool: true,
		Description: "No longer waits for pictures that were asked for. What the image model began is still paid for.",
		Args:        json.RawMessage(`{"type":"object","properties":{"run":{"type":"string","description":"The asking (game.pictures' ask.run)"}},"required":["run"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"run":"r1"}`)},
		Events:      []string{EventArrived},
	}, func(d live.Decision, now Pictures) ([]live.NewEvent, []live.Problem) {
		var a struct{ Run string }
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		if !now.making() || now.Ask.Run != a.Run {
			return nil, nil
		}
		return event(EventArrived, arrived{Why: "It was stopped."})
	})
}
