package story

import (
	"cmp"
	"encoding/json"
	"slices"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	docstools "github.com/SgtFlame/foundation/backend/features/docs/tools"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
)

// The nodes a check of a book is made of (forge 81b-2).
const (
	SceneToCheckID = "manuscript.sceneToCheck"
	SettleCheckID  = "manuscript.settleCheck"
)

// asJSON is a value as graphs pass it.
func asJSON(v any) (any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out any
	return out, json.Unmarshal(raw, &out)
}

func contributeCheck(reg *extensions.Registry, deps func() Deps) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: SceneToCheckID, Source: manuscript.AppID, Order: 1421}, Title: "Scene to check", Category: "Writing",
		Description: "Gives the next scene of a book that a check has to read, as the run's principal, with all it is held to: its text, the story bible's entries of who and what is in it and those they are tied to at that point, the rules of the world, who has died by then, what was noted of the scenes that happen before it, and what the story's other settled books say of them, before it and after it. A settled book is held only to itself and to others settled. When Page is a book, the scenes of the other settled books come first, those whose text was not read as it is now, for what they say. Scenes come in the order things happen, and one is passed over while it and all it is held to are as they were when it was last checked, unless Again is on. Page is a book, or a part, chapter or scene of one, read with everything under it.",
		Example:     "Scene to check from 0 of a book, to ask a model what contradicts the story bible or an earlier scene",
		Tags:        []string{"book", "scene", "continuity", "contradictions", "story bible", "check"},
		Sample: cognition.Values{"found": true, "why": "", "scene": "0N3M", "at": 0, "of": 1, "passed": 0,
			"input": map[string]any{"title": "The harbour", "text": "Ada came down to the water.", "entries": []any{}, "ties": []any{}, "rules": []any{}, "societies": []any{}, "dead": []any{}, "before": []any{}, "canon": []any{}, "years": "", "checks": []any{}, "meant": []any{}, "stayDead": true}},
		External: true,
		Pins: cognition.Pins{In: []cognition.Pin{
			cognition.DataPin("page", "Page", "string", "The page to check, with those under it"),
			cognition.DataPin("from", "From", "number", "Which of its scenes to look from, as things happen, from 0"),
			{ID: "again", Name: "Again", Type: "bool", Optional: true, Description: "Read scenes again that are as they were"},
		}, Out: []cognition.Pin{
			cognition.DataPin("found", "Found", "bool", "Whether there is such a page of a story they read"),
			cognition.DataPin("why", "Why", "string", "Why it is not given to a model, in a sentence for the person, when its book is switched off in the workspace this was asked for in; else empty"),
			cognition.DataPin("scene", "Scene", "string", "The scene's page id; empty when none is left"),
			cognition.DataPin("at", "At", "number", "Which it is, from 0; how many there are when none is left"),
			cognition.DataPin("of", "Of", "number", "How many scenes with a text there are"),
			cognition.DataPin("passed", "Passed", "number", "How many were passed over"),
			cognition.DataPin("input", "Input", "json", "All a check reads: {title, book, when, text, entries: [{ref, id, title, kind, here, text}], ties, rules, societies, stayDead, dead: [{ref, title, scene, now}], before: [{ref, title, book, when, happens, facts: [{ref, id, fact, quote}]}], map: [how long it takes between the places of the scene, by the author's map], canon: [{ref, scene, fact, book, title, later, kind (always, by_then or first), says, past, life, text, quote}], years, checks, meant}"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			page, _ := cognition.Get[string](in, "page")
			from, _ := cognition.Get[float64](in, "from")
			again, _ := cognition.Get[bool](in, "again")
			out := cognition.Values{"found": false, "why": "", "scene": "", "at": 0, "of": 0, "passed": 0, "input": nil}
			d := deps()
			if err := chronicle.PageOff(x.ServiceArgs, page); err != nil { // forge 16e-6
				out["why"] = "It stopped: " + err.Error() + "."
				return out, "", nil
			}
			s, err := withMaps(x.ServiceArgs, d, page, ForAI)
			if s == nil || err != nil {
				return out, "", err
			}
			together, _, _ := checksOf(x.ServiceArgs, d, s.Project)
			list, first := s.toRead(page)
			passed := 0
			out["found"], out["of"], out["at"] = true, len(list), len(list)
			for at := max(0, int(from)); at < len(list); at++ {
				c := s.CheckInput(list[at], together)
				if at < first && s.noted(list[at]) || at >= first && !again && s.checked(list[at], c) {
					passed++
					continue
				}
				out["scene"], out["at"] = s.Scenes[list[at]].ID, at
				if out["input"], err = asJSON(c); err != nil {
					return nil, "", err
				}
				break
			}
			out["passed"] = passed
			return out, "", nil
		},
	})

	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: SettleCheckID, Source: manuscript.AppID, Order: 1422}, Title: "Settle check", Category: "Writing",
		Description: "Turns a model's answer about a scene into what is kept of its check: drops every finding whose words are not in the scene, that names nothing the model was shown, or that the author has said is meant; takes a rebirth the story bible has for no finding; keeps the notes of a scene whose text is as it was, and what the author said of its facts while their words are there; and keeps nothing of what another book says, only where. The writing project's checks that are graphs of their own are run here, each alone, and what they find is added; one that fails is named in skipped.",
		Example:     "Settle check of the Scene to check's input and the model's answer, then a command that keeps it on the scene",
		Tags:        []string{"book", "scene", "continuity", "contradictions", "check", "findings"},
		Model:       true, Effects: true,
		Kinds:  []string{cognition.KindFunction, cognition.KindAgent, livenodes.KindAction, livenodes.KindTrigger},
		Sample: cognition.Values{"check": map[string]any{"hash": "1f", "text": "2a", "happens": "Ada comes to the water.", "facts": []any{}, "dies": []any{}, "alive": []any{}, "shows": []any{}, "given": []any{}, "findings": []any{}, "skipped": []any{}}, "open": 0},
		Pins: cognition.Pins{In: []cognition.Pin{
			cognition.ExecPin(cognition.Then, "Then"),
			cognition.DataPin("scene", "Scene", "string", "The scene's page id"),
			cognition.DataPin("input", "Input", "json", "What it was checked with, from Scene to check"),
			cognition.DataPin("answer", "Answer", "json", "The model's: {happens, facts: [{fact, quote, about: [ref], kind (always, by_then or first), says, past}], dies: [ref], alive: [ref], shows: [ref of a canon fact], findings: [{kind, quote, against, other, message, sure, dead, now}]}"),
		}, Out: []cognition.Pin{
			cognition.ExecPin(cognition.Then, "Then"),
			cognition.DataPin("check", "Check", "json", "What to keep on the scene's section"),
			cognition.DataPin("open", "Open", "number", "How many findings are open"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			scene, _ := cognition.Get[string](in, "scene")
			var input CheckInput
			var answer Answer
			for pin, to := range map[string]any{"input": &input, "answer": &answer} {
				raw, err := json.Marshal(in[pin])
				if err == nil {
					err = json.Unmarshal(raw, to)
				}
				if err != nil {
					return nil, "", err
				}
			}
			d := deps()
			s, err := withMaps(x.ServiceArgs, d, scene, ForAI)
			if err != nil {
				return nil, "", err
			}
			if s == nil {
				return cognition.Values{"check": nil, "open": 0}, cognition.Then, nil
			}
			i, is := s.scene[scene]
			if !is {
				return cognition.Values{"check": nil, "open": 0}, cognition.Then, nil
			}
			_, alone, about := checksOf(x.ServiceArgs, d, s.Project)
			var own []Own
			skipped := []string{}
			for _, id := range alone {
				got, err := x.Call(id, cognition.Values{"chapter": input.Text, "bible": input.bible(), "project": about})
				var found []docstools.Finding
				if err == nil {
					var raw []byte
					if raw, err = json.Marshal(got["findings"]); err == nil {
						err = json.Unmarshal(raw, &found)
					}
				}
				if err != nil {
					skipped = append(skipped, id)
					continue
				}
				own = append(own, Own{Check: id, Findings: found})
			}
			c := s.Settle(i, input, answer, own)
			c.Skipped = skipped
			open := 0
			for _, f := range c.Findings {
				if f.State == Open {
					open++
				}
			}
			check, err := asJSON(c)
			return cognition.Values{"check": check, "open": open}, cognition.Then, err
		},
	})

	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: FindingsQuery, Source: manuscript.AppID},
		Title:      "What checks of a story found",
		Description: "The contradictions checks found in a writing project's books, and what can be seen without a model: {project, story, write, books: [{id, title, check (how far one is), open}], findings: [{key, id, kind, label, severity (error, warning or question), state (open, meant, or fixed when its words are gone), quote, message, in (the scene), against (an entry), at (another scene), other (the words there), was and is (who seems to be back, and as whom), settled (the settled book it is held to; the finding's own is the one to change), both (its own is settled too)}], notices: [{key, kind (names, life, tie, early, death, places for two sentences about where a place is that cannot both be so, or travel for a journey the map has otherwise), message, who, in, state, severity, at and says (of somebody who dies in one book and is alive later in a settled one)}], open, run: {scenes, read (new or changed), canon (of settled books, read first), calls, tokens, usd}} where run is about what checking the page would take. " +
			"For those who may read the project; null for anyone else, and when there is none.",
		Params:   json.RawMessage(`{"type":"object","properties":{"project":{"type":"string","description":"The writing project's page id"},"page":{"type":"string","description":"A page of the book, by id: run is about what checking it would take"}}}`),
		Examples: []json.RawMessage{json.RawMessage(`{"page":"0N3K"}`)},
		Model:    live.ModelMay,
		Run: func(f live.Feed) error {
			var p struct{ Project, Page string }
			_ = json.Unmarshal(f.Params(), &p)
			return follow(f, deps(), func(args features.ServiceArgs, d Deps) (any, error) {
				s, err := withMaps(args, d, cmp.Or(p.Page, p.Project), Load)
				if s == nil || err != nil {
					return nil, err
				}
				// What a check would take is what it reads in this workspace
				given := s
				if off, err := chronicle.SwitchedOff(args); err != nil {
					return nil, err
				} else if len(off) > 0 {
					if given, err = withMaps(args, d, cmp.Or(p.Page, p.Project), ForAI); err != nil {
						return nil, err
					} else if given == nil {
						given = s // the book is off here: a check says so
					}
				}
				together, alone, _ := checksOf(args, d, s.Project)
				var price func(in, out int) float64
				if d.Price != nil {
					price = func(in, out int) float64 { return d.Price(args, in, out) }
				}
				return s.FindingsView(given, p.Page, together, alone, price), nil
			})
		},
	})
}

// bible is the entries as the checks that run alone read them.
func (in CheckInput) bible() string {
	out := ""
	for _, e := range slices.Concat(in.Entries, in.Rules) {
		out += "## " + e.Title + "\n" + e.Kind + "\n" + e.Text + "\n\n"
	}
	return out
}
