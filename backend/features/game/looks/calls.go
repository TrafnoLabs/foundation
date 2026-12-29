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
	"github.com/SgtFlame/foundation/backend/features/ai/quote"
	apptools "github.com/SgtFlame/foundation/backend/features/apps/tools"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game"
	gamefiles "github.com/SgtFlame/foundation/backend/features/game/files"
	gamelore "github.com/SgtFlame/foundation/backend/features/game/lore"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/text/picture"
)

// Deps are what models are made with, once the registry is there.
type Deps struct {
	Lore   gamelore.Deps
	Bus    func() *bus.Bus
	Quoter quote.Quoter
	Files  func() gamefiles.Store
	// ImageModel is the image model that is asked, as its provider names it.
	ImageModel func() string
	// Records holds the files an image model makes and is shown.
	Records func() recordsfiles.Files
	Engine  func() *engine.Engine
	// Resize makes a picture small enough to go before a model.
	Resize picture.Resizer
	// Outbox makes sure the game area's jobs are followed before a command
	// enqueues one (jobs.Runner.Outbox).
	Outbox func(args features.ServiceArgs, area live.Area) error
}

// aModel is about how large a model there is may be when it is put before
// a model call, in bytes.
const aModel = 24_000

// Quote is what a making may cost at most.
type Quote struct {
	Model   string `json:"model"`
	Most    string `json:"most,omitempty"`    // as an amount
	Refused string `json:"refused,omitempty"` // why none can be begun
	Short   bool   `json:"short,omitempty"`   // the credits may run out before its last try

	make, review quote.Quote
}

// quoteOf prices tries of making and reviewing; none is a review alone.
func (d Deps) quoteOf(args features.ServiceArgs, b gamelore.Brief, tries int) (Quote, error) {
	words, _ := json.Marshal(briefFor(b, nil, "", ""))
	return d.priced(args, MakeGraph, ReviewGraph, len(words)+aModel, tries)
}

func (d Deps) priced(args features.ServiceArgs, making, reviewing string, text, tries int) (Quote, error) {
	var out Quote
	one := []quote.Call{{Text: text, Pictures: 2}}
	var err error
	// What is written of a story in its bible is its writers' own
	if out.review, err = d.Quoter.Of(args, reviewing, dataclass.Internal, one); err != nil {
		return out, err
	}
	all := []quote.Quote{out.review}
	most, least := out.review.Most, out.review.Most
	if tries > 0 {
		if out.make, err = d.Quoter.Of(args, making, dataclass.Internal, one); err != nil {
			return out, err
		}
		all = []quote.Quote{out.make, out.review}
		least += out.make.Most
		most = least * int64(tries)
	}
	for _, q := range all {
		out.Model = q.Model
		switch q.Refused {
		case quote.NoModel:
			out.Refused = "No AI model is set up for this: an administrator chooses one under AI in Settings."
		case quote.NotAllowed:
			out.Refused = "Your organization's AI rules do not let " + q.Model + " read what a story says."
		case quote.NoPictures:
			out.Refused = q.Model + " cannot look at pictures: an administrator can choose another model for it."
		}
		if out.Refused != "" {
			return out, nil
		}
	}
	credits, left := all[0].Credits, all[0].Left
	out.Most = amounts.Text(float64(most)/1e6, credits)
	if credits && left < least {
		out.Refused = "There are not enough AI credits left for one try."
	}
	out.Short = credits && left < most
	return out, nil
}

// asked is what the calls are told.
type asked struct {
	Game, Branch, Lore, Area, Model, Note string
	Tries, Round                          int

	// Of pictures (forge 394f-3)
	Prompt, Said, From, Ratio, File, Whose string
	Count                                  int
}

// read is one of the calls' beginning: who asks may change the game.
func read(c live.CallRun, d Deps) (a asked, now Look, fail *features.ServiceResponse) {
	if err := json.Unmarshal(c.Args, &a); err != nil {
		return a, now, c.Fail(http.StatusBadRequest, log.Code("invalid_args").Wrap(err))
	}
	if c.Principal.Kind != features.PrincipalUser {
		return a, now, c.Fail(http.StatusForbidden, log.Code("access_denied").New("only people have models made of a story's looks"))
	}
	where := game.Resource(c.Principal)
	if may := authz.Check(c.Context(), c.Principal, "game.write", where); !may.Allowed {
		return a, now, c.Fail(authz.Status, may.Err("game.write", where))
	}
	id := IDOf(a.Game, a.Lore)
	if a.Area != "" {
		id = PlaceIDOf(a.Game, a.Area)
	}
	if !live.ValidToken(id) || !live.ValidToken(a.Game) || a.Lore == "" && a.Area == "" {
		return a, now, c.Fail(http.StatusBadRequest, log.Code("invalid_args").New("say which of the game's lore it is of"))
	}
	now, err := d.now(c.ServiceArgs, id)
	if err != nil {
		return a, now, c.Fail(http.StatusInternalServerError, err)
	}
	return a, now, nil
}

// now is a record as it is.
func (d Deps) now(args features.ServiceArgs, id string) (Look, error) {
	var l Look
	if err := d.Lore.Store.Settle(args.Context(), args.Principal.TenantID, Projector); err != nil {
		return l, log.Wrap(err)
	}
	v, ok, err := d.Lore.Store.Get(args.Context(), args.Principal.TenantID, Projector, Type+"."+id)
	if err != nil || !ok {
		return l, log.Wrap(err)
	}
	return l, log.Wrap(json.Unmarshal(v.Value, &l))
}

func (d Deps) send(args features.ServiceArgs, command, target, branch, app string, with any) error {
	raw, err := json.Marshal(with)
	if err != nil {
		return err
	}
	res := d.Bus().Execute(bus.Request{ServiceArgs: args, ID: command + "-" + newRun(), Type: command, Target: target, Branch: branch, App: app, Args: raw})
	if res.Common.Code < 300 {
		return nil
	}
	msg := res.Common.Message
	if len(res.Problems) > 0 {
		msg = res.Problems[0].Message
	}
	return &refusal{res.Common.Code, res.Common.ErrorCode, msg}
}

// refusal is why a command was refused.
type refusal struct {
	status    uint16
	code, msg string
}

func (r *refusal) Error() string { return r.msg }

func failOf(c live.CallRun, err error) *features.ServiceResponse {
	var r *refusal
	if errors.As(err, &r) {
		return c.Fail(r.status, log.Code(r.code).New(r.msg))
	}
	return c.Fail(http.StatusConflict, log.Code("look_refused").Wrap(err))
}

// modelFor is the model of the game one of its lore has, and what it is; or
// the id its first one will have.
func modelFor(b gamelore.Brief) (id string, value json.RawMessage) {
	for _, id := range b.Part.Models {
		if p, ok := b.Whole.Parts["model/"+id]; ok {
			return id, p.Value
		}
	}
	return freeID(b.Whole, b.Part.ID), nil
}

func freeID(w *game.WholeGame, id string) string {
	for out, i := id, 2; ; i++ {
		if _, taken := w.Parts["model/"+out]; !taken {
			return out
		}
		out = fmt.Sprintf("%s-%d", id, i)
	}
}

// ofFile says whether a model shows a file made elsewhere, or a picture,
// which a list of shapes cannot hold.
func ofFile(value json.RawMessage) bool {
	var m story.Model
	return json.Unmarshal(value, &m) == nil && holdsFile(m.Parts)
}

func holdsFile(parts []story.Part) bool {
	return slices.ContainsFunc(parts, func(p story.Part) bool { return p.Asset != "" || p.Picture != "" || holdsFile(p.Parts) })
}

const which = "game, branch? (the lore and the style as it has them; main when left out), lore (the game's lore part)"

// callsOf registers the page's calls, each by a person who may change the game.
func callsOf(reg *extensions.Registry, deps func() Deps) func(id, title, description string, run func(c live.CallRun, d Deps, a asked, now Look) *features.ServiceResponse) {
	return func(id, title, description string, run func(c live.CallRun, d Deps, a asked, now Look) *features.ServiceResponse) {
		live.Calls.Register(reg, live.Call{
			Descriptor: extensions.Descriptor{ID: id, Source: source}, Title: title, Description: description,
			Run: func(c live.CallRun) *features.ServiceResponse {
				d := deps()
				if d.Lore.Store == nil || d.Bus == nil || d.Bus() == nil {
					return c.Fail(http.StatusServiceUnavailable, log.Code("unavailable").New("models cannot be made here now"))
				}
				a, now, fail := read(c, d)
				if fail != nil {
					return fail
				}
				if a.Tries = min(max(a.Tries, 0), MaxTries); a.Tries == 0 {
					a.Tries = MaxTries
				}
				return run(c, d, a, now)
			},
		})
	}
}

func contributeCalls(reg *extensions.Registry, deps func() Deps) {
	call := callsOf(reg, deps)
	call("game.look.quote", "What a model of a look may cost", "Says what making a model of how something of a game's story looks may cost at most, with which AI model: {"+which+", tries? (1 to 4), model? (of the game: what checking it alone may cost)}. Ends with a result event {model, most, refused?, short?}.",
		func(c live.CallRun, d Deps, a asked, _ Look) *features.ServiceResponse {
			b, err := gamelore.BriefOf(c.ServiceArgs, d.Lore, a.Game, a.Branch, a.Lore)
			if err != nil {
				c.Emit("result", Quote{Refused: sentence(err)})
				return nil
			}
			if a.Model != "" {
				a.Tries = 0
			}
			q, err := d.quoteOf(c.ServiceArgs, b, a.Tries)
			if err != nil {
				return c.Fail(http.StatusInternalServerError, log.Wrap(err))
			}
			c.Emit("result", q)
			return nil
		})
	call("game.look.make", "Make a model of a look", "Has a model of plain shapes made of how something of a game's story looks, in a job that uses the caller's AI, and held against the look line by line, until every line is there, the tries are used up or it would cost more than game.look.quote said: {"+which+", tries? (1 to 4), round? (a try that was made: go on from it, and from what is said of its lines), note? (what is to be otherwise, in the caller's words)}. A model the lore names already is changed. Nothing of the game changes until game.look.use. Ends with a result event {run}; game.looks shows how it goes.",
		func(c live.CallRun, d Deps, a asked, now Look) *features.ServiceResponse {
			b, err := gamelore.BriefOf(c.ServiceArgs, d.Lore, a.Game, a.Branch, a.Lore)
			if err != nil {
				return failOf(c, err)
			}
			id, has := modelFor(b)
			if has != nil && ofFile(has) {
				return failOf(c, fmt.Errorf("its model %s shows a file made elsewhere, which cannot be changed here: have it checked against the look, or take it off the lore's models to have another made", id))
			}
			q, err := d.quoteOf(c.ServiceArgs, b, a.Tries)
			if err != nil {
				return c.Fail(http.StatusInternalServerError, log.Wrap(err))
			}
			if q.Refused != "" {
				return failOf(c, errors.New(q.Refused))
			}
			l := Look{Game: a.Game, Lore: a.Lore, Entry: b.Part.Entry, Run: newRun(), In: c.Meta.Workspace, Branch: a.Branch, Made: MadeByAI, Model: id, Lines: b.Look,
				Note: cut(a.Note, maxNote), Tries: a.Tries, Rounds: []Round{}, MakeMost: q.make.Most, ReviewMost: q.review.Most, Credits: q.review.Credits, Step: StepMaking}
			if l.Picture, err = d.agreed(c.ServiceArgs, a); err != nil {
				return c.Fail(http.StatusInternalServerError, err)
			}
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
	call("game.look.check", "Check a model against a look", "Holds a model the game has, made of shapes or a file made elsewhere, against how something of its story looks: {"+which+", model (the game's, by id)}. A browser draws it and one AI call says of each line whether it is there; nothing is made. Ends with a result event {run}; game.looks shows what was found.",
		func(c live.CallRun, d Deps, a asked, _ Look) *features.ServiceResponse {
			b, err := gamelore.BriefOf(c.ServiceArgs, d.Lore, a.Game, a.Branch, a.Lore)
			if err != nil {
				return failOf(c, err)
			}
			p, ok := b.Whole.Parts["model/"+a.Model]
			if !ok {
				return failOf(c, fmt.Errorf("the game has no model %q", a.Model))
			}
			q, err := d.quoteOf(c.ServiceArgs, b, 0)
			if err != nil {
				return c.Fail(http.StatusInternalServerError, log.Wrap(err))
			}
			if q.Refused != "" {
				return failOf(c, errors.New(q.Refused))
			}
			agreed, err := d.agreed(c.ServiceArgs, a)
			if err != nil {
				return c.Fail(http.StatusInternalServerError, err)
			}
			return begin(c, d, Look{Game: a.Game, Lore: a.Lore, Entry: b.Part.Entry, Picture: agreed, Run: newRun(), In: c.Meta.Workspace, Branch: a.Branch, Made: MadeAlone, Model: a.Model, Lines: b.Look, Tries: 1,
				Rounds: []Round{{N: 1, Value: p.Value}}, ReviewMost: q.review.Most, Limit: q.review.Most, Credits: q.review.Credits, Step: StepDrawing})
		})
	call("game.look.use", "Use a model made of a look", "Takes what was made of a look into the game, on the branch the caller works on, and names it in the lore: {game, branch?, lore, round (the try to take)}. Both are one change, undone as one. Ends with a result event {model}.",
		func(c live.CallRun, d Deps, a asked, now Look) *features.ServiceResponse {
			i := now.at(a.Round)
			if now.Step != StepReady || i < 0 || now.Rounds[i].Value == nil {
				return failOf(c, errors.New("there is nothing of it to use: somebody used it or put it away"))
			}
			if err := apptools.Settle(c.ServiceArgs, d.Lore.Store); err != nil {
				return c.Fail(http.StatusInternalServerError, log.Wrap(err))
			}
			w, err := game.ReadGame(c.Context(), game.OnBranch(d.Lore.Store, a.Game, a.Branch), c.Principal.TenantID, a.Game)
			if err != nil {
				return c.Fail(http.StatusInternalServerError, log.Wrap(err))
			}
			var part game.Part
			ok := false
			if w != nil {
				part, ok = w.Parts["lore/"+a.Lore]
			}
			var l map[string]any
			if !ok || json.Unmarshal(part.Value, &l) != nil {
				return failOf(c, errors.New("the game does not have it in its lore on this branch"))
			}
			files := map[string]any{}
			names, _ := l["models"].([]any)
			id := now.Model
			if now.Made == MadeByAI {
				// The model it was made to be, unless that id is another's here
				if _, taken := w.Parts["model/"+id]; taken && !slices.Contains(names, any(id)) {
					id = freeID(w, a.Lore)
				}
				var m map[string]any
				if err := json.Unmarshal(now.Rounds[i].Value, &m); err != nil {
					return c.Fail(http.StatusInternalServerError, log.Wrap(err))
				}
				m["id"] = id
				files["models/"+id+".json"] = m
			} else if _, there := w.Parts["model/"+id]; !there {
				return failOf(c, fmt.Errorf("the game has no model %q on this branch", id))
			}
			if !slices.Contains(names, any(id)) {
				l["models"] = append(names, id)
				files["lore/"+a.Lore+".json"] = l
			}
			if len(files) > 0 {
				if err := d.send(c.ServiceArgs, "game.putFiles", a.Game, a.Branch, game.BranchOwner(a.Game), map[string]any{"files": files}); err != nil {
					return failOf(c, err)
				}
			}
			if err := d.send(c.ServiceArgs, "game.look.used", IDOf(a.Game, a.Lore), "", "", map[string]any{"run": now.Run, "round": a.Round, "model": id}); err != nil {
				return failOf(c, err)
			}
			c.Emit("result", map[string]string{"model": id})
			return nil
		})
}

// agreed is the picture it is to look like, if one was chosen.
func (d Deps) agreed(args features.ServiceArgs, a asked) (string, error) {
	p, err := d.pictures(args, PicturesOf(a.Game, a.Lore))
	if c := p.Chosen(); err == nil && c != nil && c.Whose != WhoseReference {
		return c.File, nil
	}
	return "", err
}

func begin(c live.CallRun, d Deps, l Look) *features.ServiceResponse {
	if err := d.send(c.ServiceArgs, "game.look.start", l.id(), "", "", map[string]any{"look": l}); err != nil {
		return failOf(c, err)
	}
	c.Emit("result", map[string]string{"run": l.Run})
	return nil
}

// sentence is an error as a person reads it by itself.
func sentence(err error) string {
	s := strings.TrimSuffix(err.Error(), ".")
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:] + "."
}

func cut(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	return string(r[:min(len(r), n)])
}

func contributeQuery(reg *extensions.Registry, deps func() Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: Query, Source: source}, Title: "Models made from looks",
		Description: "How the models of a game's lore come to be, by lore part: {<lore>: {run, by, at, made (ai, or elsewhere for a check alone), model, lines (of the look, as they were), note, tries, rounds: [{n, value (the model), problem, picture (of its four sides, a file of the game's by its hash), review: [{line, is: there, not there or cannot tell, why, person (what a person said over it)}]}], step: making, drawing (it waits for a browser to draw the last round and send game.look.drawn), reviewing, ready, failed or empty, why (tries, cost, stopped, or what went wrong), best (the round to look at first), cost, most, used: {at, by, model, made, lines, tries, round, cost}}}. What is said of a story is left out for who may not read it, with hidden set.",
		Params:      json.RawMessage(`{"type":"object","properties":{"game":{"type":"string","description":"The game's id"}},"required":["game"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"game":"the-mill"}`)},
		Action:      "game.read",
		Resource:    func(p features.Principal, _ json.RawMessage) string { return game.Resource(p) },
		Model:       live.ModelNever,
		Run:         func(f live.Feed) error { return follow(f, deps()) },
	})
}

// shown is a Look as the page gets it.
type shown struct {
	Look
	By     string     `json:"by"`
	In     *struct{}  `json:"in,omitempty"`
	Used   *shownUsed `json:"used,omitempty"`
	Cost   string     `json:"cost,omitempty"`
	Most   string     `json:"most,omitempty"`
	Hidden bool       `json:"hidden,omitempty"`
	// Not for the page
	Limit      *struct{} `json:"limit,omitempty"`
	Spent      *struct{} `json:"spent,omitempty"`
	MakeMost   *struct{} `json:"makeMost,omitempty"`
	ReviewMost *struct{} `json:"reviewMost,omitempty"`
	Credits    *struct{} `json:"credits,omitempty"`
}

type shownUsed struct {
	Used
	By      string    `json:"by"`
	Cost    string    `json:"cost,omitempty"`
	Spent   *struct{} `json:"spent,omitempty"`
	Credits *struct{} `json:"credits,omitempty"`
}

func show(l Look, may bool) shown {
	out := shown{Look: l, By: strconv.FormatUint(l.By, 10), Hidden: !may}
	if l.Step != StepNone {
		out.Cost, out.Most = amounts.Text(float64(l.Spent)/1e6, l.Credits), amounts.Text(float64(l.Limit)/1e6, l.Credits)
	}
	hide := func(r Round) Round {
		r.Review = slices.Clone(r.Review)
		for i := range r.Review {
			r.Review[i].Line, r.Review[i].Why = "", ""
		}
		return r
	}
	if !may {
		out.Look.Lines, out.Look.Note, out.Look.Unseen = make([]string, len(l.Lines)), "", nil
		out.Look.Rounds = slices.Clone(l.Rounds)
		for i, r := range l.Rounds {
			out.Look.Rounds[i] = hide(r)
			if l.Area != "" { // names, and what is said of them
				out.Look.Rounds[i].Value, out.Look.Rounds[i].Laid = nil, nil
			}
		}
	}
	out.Look.From = nil
	if u := l.Used; u != nil {
		used := shownUsed{Used: *u, By: strconv.FormatUint(u.By, 10)}
		if u.Spent > 0 {
			used.Cost = amounts.Text(float64(u.Spent)/1e6, u.Credits)
		}
		if !may {
			used.Lines, used.Round = make([]string, len(u.Lines)), hide(u.Round)
		}
		out.Used = &used
	}
	return out
}

func follow(f live.Feed, d Deps) error {
	return followOf(f, d, Projector, Type, func(g string) string { return IDOf(g, "") }, func(l Look) string { return l.Entry }, show)
}

// followOf gives a game's records of a kind by lore part, each as whoever
// asks may see it: whether they may read the entry of the story it is of.
func followOf[T, S any](f live.Feed, d Deps, projector, typ string, idOf func(game string) string, entryOf func(T) string, show func(T, bool) S) error {
	var p struct{ Game string }
	_ = json.Unmarshal(f.Params(), &p)
	args := f.Args()
	if !live.ValidToken(p.Game) {
		return fmt.Errorf("%q is not a game's id", p.Game)
	}
	entries, err := f.Store().Watch(f.Context(), args.Principal.TenantID, projector, typ+".*")
	if err != nil {
		return err
	}
	prefix := typ + "." + idOf(p.Game)
	all := map[string]S{}
	may := func(entry string) (bool, error) {
		if entry == "" {
			return true, nil
		}
		reads, err := gamelore.MayRead(args, d.Lore, f.Store(), p.Game)
		return err == nil && reads(entry), err
	}
	whole := func() json.RawMessage { raw, _ := json.Marshal(all); return raw }
	pos, first := live.Position{}, true
	for e := range entries {
		if e == nil {
			first = false
			f.Snapshot(whole(), pos)
			continue
		}
		pos = pos.Merge(e.Value.Position())
		lore, mine := strings.CutPrefix(e.Key, prefix)
		if !mine {
			if !first {
				f.Change(live.Reached, pos)
			}
			continue
		}
		var l T
		if !e.Deleted && json.Unmarshal(e.Value.Value, &l) == nil {
			ok, err := may(entryOf(l))
			if err != nil {
				log.Error(f.Context(), err, "whether a story may be read cannot be told")
			}
			all[lore] = show(l, ok)
		} else {
			delete(all, lore)
		}
		if !first {
			f.Change(live.Delta{Op: "replace", Value: whole()}, pos)
		}
	}
	return nil
}
