package gamelooks

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/amounts"
	"github.com/SgtFlame/foundation/backend/features/ai/images"
	"github.com/SgtFlame/foundation/backend/features/ai/quote"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game"
	gamelore "github.com/SgtFlame/foundation/backend/features/game/lore"
	"github.com/SgtFlame/foundation/backend/features/live"
)

const ratio = "3:4" // a figure stands in it

// PictureQuote is about what a picture costs, before it is made.
type PictureQuote struct {
	Model   string `json:"model"`
	Prompt  string `json:"prompt,omitempty"`
	Each    string `json:"each,omitempty"`    // about, as an amount
	All     string `json:"all,omitempty"`     // for as many as were asked for
	Refused string `json:"refused,omitempty"` // why none can be made

	quote quote.Quote
}

func (d Deps) quotePicture(args features.ServiceArgs, count, shown int) (PictureQuote, error) {
	var out PictureQuote
	model := ""
	if d.ImageModel != nil {
		model = d.ImageModel()
	}
	q, err := d.Quoter.Images(args, model, dataclass.Internal, count, shown)
	if err != nil {
		return out, err
	}
	out.Model, out.quote = q.Model, q
	switch {
	case q.Refused == quote.NoModel:
		out.Refused = "No image model is set up here. You can bring a picture instead."
	case q.Refused == quote.NotAllowed:
		out.Refused = "Your organization's AI rules do not let " + q.Model + " be told what a story says. You can bring a picture instead."
	default:
		out.All = amounts.Text(float64(q.Most)/1e6, q.Credits)
		out.Each = amounts.Text(float64(q.Least)/1e6, q.Credits)
		if q.Credits && q.Left < q.Most {
			out.Refused = "There are not enough AI credits left for that."
		}
	}
	return out, nil
}

// prompt is what the prompt graph writes, for a picture or a change of one.
func (d Deps) prompt(args features.ServiceArgs, b gamelore.Brief, said string) (string, error) {
	e := d.Engine()
	if e == nil {
		return "", errors.New("nothing can be written here now")
	}
	res, err := e.Run(engine.RunArgs{ServiceArgs: args, GraphID: PromptGraph, Event: cognition.EventCall, Trigger: "picture", Inputs: cognition.Values{"brief": briefFor(b, nil, "", ""), "said": said}})
	if err != nil {
		return "", err
	}
	out, _ := res.Outputs["prompt"].(string)
	return cut(out, maxPrompt), nil
}

// pictures are those of one of a game's lore as they are.
func (d Deps) pictures(args features.ServiceArgs, id string) (Pictures, error) {
	p := Pictures{Items: []Picture{}}
	if err := d.Lore.Store.Settle(args.Context(), args.Principal.TenantID, PicturesProjector); err != nil {
		return p, log.Wrap(err)
	}
	v, ok, err := d.Lore.Store.Get(args.Context(), args.Principal.TenantID, PicturesProjector, PicturesType+"."+id)
	if err != nil || !ok {
		return p, log.Wrap(err)
	}
	return p, log.Wrap(json.Unmarshal(v.Value, &p))
}

// from is the picture a change is asked of: never one that is for reference
// only, whoever asks.
func (d Deps) from(args features.ServiceArgs, a asked) (*Picture, error) {
	if a.From == "" {
		return nil, nil
	}
	all, err := d.pictures(args, PicturesOf(a.Game, a.Lore))
	if err != nil {
		return nil, err
	}
	i := all.at(a.From)
	switch {
	case i < 0:
		return nil, errors.New("that picture is no longer here")
	case all.Items[i].Whose == WhoseReference:
		return nil, errors.New("it is for reference only, so it is not given to an image model")
	}
	return &all.Items[i], nil
}

func contributePictureCalls(reg *extensions.Registry, deps func() Deps) {
	call := callsOf(reg, deps)
	const change = "from? (a picture to change, by its id), said? (what is to be otherwise)"
	call("game.picture.prompt", "What a picture of a look is asked for with", "Writes what would be asked of the image model for a picture of how something of a game's story looks, by the editable graph "+PromptGraph+", which asks no model, and says about what each picture costs: {"+which+", count?, "+change+"}. Ends with a result event {prompt, model, each?, all? (for the count), refused?}. Refused where the story is closed to AI, or not the caller's to read: a picture may still be brought.",
		func(c live.CallRun, d Deps, a asked, _ Look) *features.ServiceResponse {
			b, err := gamelore.BriefOf(c.ServiceArgs, d.Lore, a.Game, a.Branch, a.Lore)
			if err != nil {
				c.Emit("result", PictureQuote{Refused: sentence(err)})
				return nil
			}
			from, err := d.from(c.ServiceArgs, a)
			if err != nil {
				return failOf(c, err)
			}
			q, err := d.quotePicture(c.ServiceArgs, min(max(a.Count, 1), maxCount), given(from))
			if err != nil {
				return c.Fail(http.StatusInternalServerError, log.Wrap(err))
			}
			if q.Prompt, err = d.prompt(c.ServiceArgs, b, cut(a.Said, maxNote)); err != nil {
				return c.Fail(http.StatusInternalServerError, log.Wrap(err))
			}
			c.Emit("result", q)
			return nil
		})
	call("game.picture.make", "Make pictures of a look", "Has the image model make pictures of how something of a game's story looks, in a job that uses the caller's AI: {"+which+", prompt (as game.picture.prompt wrote it, or changed), count? (1 to 4), "+change+", ratio? (such as 3:4)}. Ends with a result event {run}; game.pictures shows what comes. A picture that is for reference only is never given to the model.",
		func(c live.CallRun, d Deps, a asked, _ Look) *features.ServiceResponse {
			b, err := gamelore.BriefOf(c.ServiceArgs, d.Lore, a.Game, a.Branch, a.Lore)
			if err != nil {
				return failOf(c, err)
			}
			from, err := d.from(c.ServiceArgs, a)
			if err != nil {
				return failOf(c, err)
			}
			a.Prompt = strings.TrimSpace(a.Prompt)
			switch {
			case from != nil && strings.TrimSpace(a.Said) == "":
				return failOf(c, errors.New("say what is to be otherwise"))
			case a.Prompt == "":
				return failOf(c, errors.New("say what the picture is to show"))
			case len([]rune(a.Prompt)) > maxPrompt:
				return failOf(c, fmt.Errorf("that is over %d characters: say it shorter", maxPrompt))
			case a.Ratio != "" && !slices.Contains(images.AspectRatios, a.Ratio):
				return failOf(c, fmt.Errorf("%q is not one of %s", a.Ratio, strings.Join(images.AspectRatios, ", ")))
			}
			a.Count = min(max(a.Count, 1), maxCount)
			q, err := d.quotePicture(c.ServiceArgs, a.Count, given(from))
			if err != nil {
				return c.Fail(http.StatusInternalServerError, log.Wrap(err))
			}
			if q.Refused != "" {
				return failOf(c, errors.New(q.Refused))
			}
			ask := Ask{Run: newRun(), In: c.Meta.Workspace, Branch: a.Branch, Prompt: a.Prompt, Count: a.Count, Ratio: a.Ratio, From: a.From, Said: cut(a.Said, maxNote), About: q.quote.Most, Credits: q.quote.Credits}
			if ask.Ratio == "" {
				ask.Ratio = ratio
			}
			if err := d.send(c.ServiceArgs, "game.picture.start", PicturesOf(a.Game, a.Lore), "", "", map[string]any{"game": a.Game, "lore": a.Lore, "entry": b.Part.Entry, "ask": ask}); err != nil {
				return failOf(c, err)
			}
			c.Emit("result", map[string]string{"run": ask.Run})
			return nil
		})
	call("game.picture.add", "Bring a picture of a look", "Keeps a picture somebody brought among those of one of a game's lore: {game, branch?, lore, file (put through the games' files route, by its hash), whose: ours, ai (made by AI elsewhere) or reference only (never given to an image model nor to one that makes a model), said?}. No AI is told of it. Ends with a result event {id}.",
		func(c live.CallRun, d Deps, a asked, _ Look) *features.ServiceResponse {
			if !slices.Contains(uploads, a.Whose) {
				return failOf(c, errors.New("say whose picture it is: "+strings.Join(uploads, ", ")))
			}
			w, err := game.ReadGame(c.Context(), game.OnBranch(d.Lore.Store, a.Game, a.Branch), c.Principal.TenantID, a.Game)
			if err != nil {
				return c.Fail(http.StatusInternalServerError, log.Wrap(err))
			}
			var part struct{ Entry string }
			ok := false
			if w != nil {
				var p game.Part
				if p, ok = w.Parts["lore/"+a.Lore]; ok {
					_ = json.Unmarshal(p.Value, &part)
				}
			}
			if !ok {
				return failOf(c, errors.New("the game does not have it in its lore on this branch"))
			}
			r, kept, ok, err := d.Files().Open(c.Context(), c.Principal.TenantID, a.File)
			if err != nil {
				return c.Fail(http.StatusInternalServerError, log.Wrap(err))
			}
			if ok {
				r.Close()
			}
			if !ok || !isPicture(kept.Type) {
				return failOf(c, errors.New("that is no picture: bring a PNG, a JPEG or a WebP"))
			}
			p := Picture{ID: newRun(), File: a.File, Whose: a.Whose, State: Candidate, Said: cut(a.Said, maxNote)}
			if err := d.send(c.ServiceArgs, "game.picture.put", PicturesOf(a.Game, a.Lore), "", "", map[string]any{"game": a.Game, "lore": a.Lore, "entry": part.Entry, "picture": p}); err != nil {
				return failOf(c, err)
			}
			c.Emit("result", map[string]string{"id": p.ID})
			return nil
		})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: PicturesQuery, Source: source}, Title: "Pictures of a game's lore",
		Description: "The pictures of how a game's lore is to look, by lore part: {<lore>: {items: [{id, file (of the game's files, by its hash), whose: made (here, by AI), ours, ai (elsewhere) or reference only, state: candidate, chosen (what its model is made to look like) or turned down, said, by, at, prompt, model, from (the picture it is a change of)}], ask: {run, by, at, prompt, count, from, said, step: making, failed or empty, why, about (what it costs)}}}. What was said and asked is left out for who may not read the story, with hidden set.",
		Params:      json.RawMessage(`{"type":"object","properties":{"game":{"type":"string","description":"The game's id"}},"required":["game"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"game":"the-mill"}`)},
		Action:      "game.read",
		Resource:    func(p features.Principal, _ json.RawMessage) string { return game.Resource(p) },
		Model:       live.ModelNever,
		Run: func(f live.Feed) error {
			return followOf(f, deps(), PicturesProjector, PicturesType, func(g string) string { return PicturesOf(g, "") }, func(p Pictures) string { return p.Entry }, showPictures)
		},
	})
}

func given(p *Picture) int {
	if p == nil {
		return 0
	}
	return 1
}

func isPicture(typ string) bool { return typ == "png" || typ == "jpg" || typ == "webp" }

// shownPictures is Pictures as the page gets them.
type shownPictures struct {
	Items  []shownPicture `json:"items"`
	Ask    *shownAsk      `json:"ask,omitempty"`
	Hidden bool           `json:"hidden,omitempty"`
}

type shownPicture struct {
	Picture
	By string `json:"by"`
}

type shownAsk struct {
	Ask
	By      string    `json:"by"`
	In      *struct{} `json:"in,omitempty"`
	About   string    `json:"about"`
	Credits *struct{} `json:"credits,omitempty"`
}

func showPictures(p Pictures, may bool) shownPictures {
	out := shownPictures{Items: make([]shownPicture, len(p.Items)), Hidden: !may}
	for i, one := range p.Items {
		if !may {
			one.Said, one.Prompt = "", ""
		}
		out.Items[i] = shownPicture{Picture: one, By: strconv.FormatUint(one.By, 10)}
	}
	if a := p.Ask; a != nil {
		ask := shownAsk{Ask: *a, By: strconv.FormatUint(a.By, 10), About: amounts.Text(float64(a.About)/1e6, a.Credits)}
		if !may {
			ask.Prompt, ask.Said = "", ""
		}
		out.Ask = &ask
	}
	return out
}
