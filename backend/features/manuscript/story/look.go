package story

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
)

// What a person, a place or a thing looks like (forge 394f-1) is an entry of
// the story bible under the one it describes: lines in plain words, each held
// to the sentence it is from or its author's own. The sentences are found by
// the names in them, without a model; a model may be asked which of them say
// how it looks, and answers by their numbers, so that a quote is always the
// book's.

const (
	LookQuery    = "story.look"
	LookSetCall  = "story.look.set"
	LookFindCall = "story.look.find"
	// LookGraph is the editable built-in graph that reads the sentences.
	LookGraph = "storyLookFinder"
)

const (
	maxLines   = 60
	maxLine    = 300
	maxUnsaid  = 1200
	mostQuote  = 700
	mostAtOnce = 300 // sentences shown, or given to a model, at a time
	nearEnough = 0.4 // of their words two sentences share to be one, changed
)

// LookParts are what a line may be about, beside how it looks as a whole.
// Build to voice are said of somebody, light to people of a place.
var LookParts = []string{"size", "build", "face", "clothes", "voice", "light", "weather", "sounds", "smells", "people"}

// partNames head a line in the entry's words.
var partNames = map[string]string{"size": "Size", "build": "Build", "face": "Face", "clothes": "Clothes", "voice": chronicle.LookVoice,
	"light": chronicle.LookLight, "weather": chronicle.LookWeather, "sounds": chronicle.LookSounds, "smells": chronicle.LookSmells, "people": chronicle.LookPeople}

// LookLine is one thing said of how something looks.
type LookLine struct {
	ID    string `json:"id"`
	Text  string `json:"text"`
	Of    string `json:"of,omitempty"`    // one of LookParts, or nothing
	Quote string `json:"quote,omitempty"` // the sentence it is from; none for its author's own
	Scene string `json:"scene,omitempty"` // where that is, by its page
}

// keptLook is a look as its entry holds it.
type keptLook struct {
	Lines  []LookLine `json:"lines"`
	Unsaid string     `json:"unsaid,omitempty"` // what nobody says, so whoever makes it may choose
}

func lookOf(e chronicle.Entry) keptLook {
	var f struct{ Look string }
	_ = json.Unmarshal([]byte(e.Fields), &f)
	var k keptLook
	_ = json.Unmarshal([]byte(f.Look), &k)
	return k
}

// How a line stands to the scene it is from.
const (
	LineMoved   = "moved"   // the sentence is in another scene now
	LineChanged = "changed" // the scene says something near it
	LineGone    = "gone"    // nothing there is like it
)

// LookView is what something looks like, beside the sentences that may say so.
type LookView struct {
	Of     Ref            `json:"of"`
	Person bool           `json:"person"` // somebody, who has a face and a voice
	Place  bool           `json:"place"`  // somewhere, which has light, weather, sounds and smells
	Write  bool           `json:"write"`
	AI     bool           `json:"ai"`   // whether a model may be asked
	Seen   string         `json:"seen"` // the mark of what is shown, to change it with; "" for no look yet
	Lines  []LookLineView `json:"lines"`
	Unsaid string         `json:"unsaid"`
	// Passages are the sentences around its names, from the scenes it is in,
	// as they are read; Total is how many there are in all.
	Passages []LookPassage `json:"passages"`
	Total    int           `json:"total"`
}

type LookLineView struct {
	LookLine
	In    *SceneRef `json:"in"` // the scene, null for its author's own
	State string    `json:"state,omitempty"`
	Now   string    `json:"now,omitempty"` // for a changed line, what the scene says now
}

type LookPassage struct {
	In        SceneRef       `json:"in"`
	Sentences []LookSentence `json:"sentences"`
}

type LookSentence struct {
	N     int    `json:"n"`
	Text  string `json:"text"`
	Named bool   `json:"named"`          // it says the name; else it is beside one that does
	Line  string `json:"line,omitempty"` // the line it is kept as
	scene string
}

// lookSentences are the sentences that name an entry in the scenes it is in,
// and the one on either side of each, numbered from 1.
func (s *Story) lookSentences(entry string) []LookSentence {
	names := map[string]bool{}
	for _, n := range s.View.Entries[s.entry[entry]].Names {
		names[" "+strings.Join(lowered(n), " ")+" "] = true
	}
	var out []LookSentence
	for i := range s.Scenes {
		if !s.isIn(i, entry) {
			continue
		}
		all := sentences(plain(s.Scenes[i].file))
		named := make([]bool, len(all))
		for j, t := range all {
			words := " " + strings.Join(lowered(t), " ") + " "
			for n := range names {
				named[j] = named[j] || strings.Contains(words, n)
			}
		}
		for j, t := range all {
			if named[j] || j > 0 && named[j-1] || j+1 < len(all) && named[j+1] {
				out = append(out, LookSentence{N: len(out) + 1, Text: quoteOf(t), Named: named[j], scene: s.Scenes[i].ID})
			}
		}
	}
	return out
}

func lowered(text string) []string {
	var out []string
	for _, w := range split(text) {
		out = append(out, w.lower)
	}
	return out
}

// quoteOf is a sentence no longer than a quote may be: a long one's
// beginning, as the text has it.
func quoteOf(t string) string {
	if len(t) <= mostQuote {
		return t
	}
	return strings.TrimSpace(strings.ToValidUTF8(t[:mostQuote], ""))
}

// says is whether a scene holds a quote as it is.
func (s *Story) says(scene, quote string) bool {
	i, is := s.scene[scene]
	return is && quote != "" && strings.Contains(plain(s.Scenes[i].file), quote)
}

// stands holds a line against its scene as it is now.
func (s *Story) stands(l LookLine) LookLineView {
	v := LookLineView{LookLine: l}
	if l.Quote == "" {
		return v
	}
	v.In = s.sceneRef(l.Scene)
	if s.says(l.Scene, l.Quote) {
		return v
	}
	for _, sc := range s.Scenes {
		if sc.ID != l.Scene && s.says(sc.ID, l.Quote) {
			v.Scene, v.In, v.State = sc.ID, s.sceneRef(sc.ID), LineMoved
			return v
		}
	}
	v.State = LineGone
	i, is := s.scene[l.Scene]
	if !is {
		return v
	}
	was, best := lowerWords(l.Quote), nearEnough
	for _, t := range sentences(plain(s.Scenes[i].file)) {
		now, both := lowerWords(t), 0
		for w := range now {
			if was[w] {
				both++
			}
		}
		if alike := float64(both) / float64(max(len(was), len(now), 1)); alike >= best {
			v.State, v.Now, best = LineChanged, quoteOf(t), alike
		}
	}
	return v
}

// seen is the mark of a look as it is; "" when there is none.
func seenLook(e chronicle.Entry) string {
	if e.ID == 0 {
		return ""
	}
	return hashOf(e.Fields)
}

// Look is what an entry looks like, with the sentences after skip that name
// it; nil when it is nobody and nothing one meets.
func (s *Story) Look(entry string, skip int) *LookView {
	i, is := s.entry[entry]
	if !is || !chronicle.Met(s.View.Entries[i].Type) {
		return nil
	}
	of := s.looks[entry]
	k := lookOf(of)
	v := &LookView{Of: s.ref(entry), Person: s.View.Entries[i].Type == "character", Place: s.View.Entries[i].Type == "place", Write: s.View.Write, AI: !s.Closed, Seen: seenLook(of), Unsaid: k.Unsaid, Lines: []LookLineView{}, Passages: []LookPassage{}}
	kept := map[string]string{}
	for _, l := range k.Lines {
		line := s.stands(l)
		v.Lines = append(v.Lines, line)
		if l.Quote != "" {
			kept[line.Scene+"|"+line.Quote] = l.ID
		}
	}
	all := s.lookSentences(entry)
	v.Total = len(all)
	for _, t := range upTo(all, skip) {
		t.Line = kept[t.scene+"|"+t.Text]
		if n := len(v.Passages); n == 0 || v.Passages[n-1].In.ID != t.scene {
			v.Passages = append(v.Passages, LookPassage{In: *s.sceneRef(t.scene)})
		}
		p := &v.Passages[len(v.Passages)-1]
		p.Sentences = append(p.Sentences, t)
	}
	return v
}

func upTo(all []LookSentence, skip int) []LookSentence {
	skip = min(max(skip, 0), len(all))
	return all[skip:min(skip+mostAtOnce, len(all))]
}

func lookTitle(of string) string { return "How " + of + " looks" }

// LookInWords is a look as who reads the bible, or searches it, is told it:
// its lines without the sentences they are from.
func LookInWords(e chronicle.Entry) []string {
	k := lookOf(e)
	var out []string
	for _, l := range k.Lines {
		if name := partNames[l.Of]; name != "" {
			out = append(out, name+": "+l.Text)
		} else {
			out = append(out, l.Text)
		}
	}
	if k.Unsaid != "" {
		out = append(out, chronicle.LookUnsaid+k.Unsaid)
	}
	return out
}

func lookEntry(project, entry, title string, k keptLook) chronicleservice.KeepArgs {
	scope, key := chronicle.ScopeProject+project, "look:"+entry
	if len(k.Lines) == 0 && k.Unsaid == "" {
		return chronicleservice.KeepArgs{Key: key, Gone: true, EntryInput: chronicleservice.EntryInput{Scope: scope}}
	}
	raw, _ := json.Marshal(k)
	fields, _ := json.Marshal(map[string]string{"look": string(raw), "look_of": entry})
	in := chronicleservice.EntryInput{Type: chronicle.TypeLook, Scope: scope, Title: lookTitle(title), Fields: fields}
	in.ParentID, _ = strconv.ParseUint(entry, 10, 64)
	words := LookInWords(chronicle.Entry{Fields: string(fields)})
	in.ShortSummary, in.FullSummary = cut(strings.Join(words, "; "), 600), "- "+strings.Join(words, "\n- ")+"\n"
	return chronicleservice.KeepArgs{Key: key, EntryInput: in}
}

func bibleKeeper(args features.ServiceArgs) features.ServiceArgs {
	return features.ServiceArgs{Ctx: args.Context(), Meta: args.Meta, Principal: features.ServicePrincipalFor(args.Principal.TenantID, manuscript.AppID)}
}

// KeepLooks gives the looks of a story bible the titles of whom they are of,
// once those were renamed, and takes away one whose entry is no longer there.
func KeepLooks(args features.ServiceArgs, d Deps, project string) error {
	svc := bibleKeeper(args)
	s, err := bibleOnly(svc, d, project)
	if err != nil || s == nil {
		return err
	}
	for of, e := range s.looks {
		title := s.ref(of).Title
		if e.Title == lookTitle(title) {
			continue
		}
		k := lookEntry(project, of, title, lookOf(e))
		k.Gone = title == "" // whom it is of was deleted while it was written
		k.ServiceArgs = svc
		if resp := d.Chronicle().Keep(k); resp.Common.Code >= 300 {
			return errors.New(resp.Common.Message)
		}
	}
	return nil
}

//go:embed lookFinder.json
var lookFinder []byte

// FoundLine is a line a model made of a sentence, which nobody has kept yet.
type FoundLine struct {
	Text  string   `json:"text"`
	Of    string   `json:"of,omitempty"`
	Quote string   `json:"quote"`
	Scene string   `json:"scene"`
	In    SceneRef `json:"in"`
}

// foundLines are what a model's answer comes to: only lines with the number
// of a sentence it was given, each quote the sentence's own words, and none
// that is kept already.
func (s *Story) foundLines(raw []byte, given []LookSentence, have keptLook) (lines []FoundLine, unsaid string, ok bool) {
	var a struct {
		Lines []struct {
			N    json.Number
			Line string
			Of   string
		}
		Unsaid string
	}
	if json.Unmarshal(raw, &a) != nil {
		return nil, "", false
	}
	lines = []FoundLine{}
	for _, l := range a.Lines {
		n, err := l.N.Int64()
		i := slices.IndexFunc(given, func(t LookSentence) bool { return err == nil && t.N == int(n) })
		text := clean(l.Line, maxLine)
		if i < 0 || text == "" || len(lines) >= maxLines {
			continue
		}
		t := given[i]
		if slices.ContainsFunc(have.Lines, func(k LookLine) bool { return k.Quote == t.Text && strings.EqualFold(k.Text, text) }) {
			continue
		}
		f := FoundLine{Text: text, Quote: t.Text, Scene: t.scene, In: *s.sceneRef(t.scene)}
		if slices.Contains(LookParts, l.Of) {
			f.Of = l.Of
		}
		lines = append(lines, f)
	}
	return lines, clean(a.Unsaid, maxUnsaid), true
}

func contributeLook(reg *extensions.Registry, deps func() Deps) {
	var g cognition.Graph
	if err := json.Unmarshal(lookFinder, &g); err != nil {
		panic("story: the graph that finds how things look: " + err.Error()) // embedded, so a test catches it
	}
	cognition.Graphs.Register(reg, cognition.BuiltIn{Descriptor: extensions.Descriptor{ID: LookGraph, Order: 171, Source: manuscript.AppID}, Graph: g, Editable: true})

	live.Queries.Register(reg, live.Query{
		Descriptor:  extensions.Descriptor{ID: LookQuery, Source: manuscript.AppID},
		Title:       "How something of a story looks",
		Description: "What a person, a place or a thing of a story looks like, beside the sentences of its books that name it: {of, person, place, write, ai (whether a model may be asked), seen, lines: [{id, text, of (size; build, face, clothes or voice of somebody; light, weather, sounds, smells or people of a place), quote, in (its scene), state (moved, changed or gone once the scene no longer says it), now}], unsaid, passages: [{in, sentences: [{n, text, named, line}]}], total}, " + strconv.Itoa(mostAtOnce) + " sentences after skip. For those who may read its story bible; null for anyone else, and for a rule or an event.",
		Params:      json.RawMessage(`{"type":"object","properties":{"entry":{"type":"string","description":"Who or what, by its entry's id"},"skip":{"type":"integer","description":"How many of the sentences to pass over"}},"required":["entry"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"entry":"7429001234567890"}`)},
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p struct {
				Entry string
				Skip  int
			}
			_ = json.Unmarshal(f.Params(), &p)
			return follow(f, deps(), func(args features.ServiceArgs, d Deps) (any, error) {
				s, err := storyOf(args, d, "", "", p.Entry)
				if s == nil || err != nil {
					return nil, err
				}
				if v := s.Look(p.Entry, p.Skip); v != nil {
					return v, nil
				}
				return nil, nil
			})
		},
	})

	// read is the story of an entry that the caller may change the look of
	read := func(c live.CallRun, entry string, load func(features.ServiceArgs, Deps, string) (*Story, error)) (*Story, *features.ServiceResponse) {
		if c.Principal.Kind != features.PrincipalUser {
			return nil, c.Fail(http.StatusForbidden, log.Code("access_denied").New("only people say how something looks"))
		}
		s, err := storyIn(c.ServiceArgs, deps(), "", "", entry, load)
		if err != nil {
			return nil, c.Fail(http.StatusInternalServerError, log.Wrap(err))
		}
		if s == nil {
			if of := projectOfEntry(c.ServiceArgs, deps(), entry); of != "" {
				if err := chronicle.PageOff(c.ServiceArgs, of); err != nil { // forge 16e-6
					return nil, c.Fail(http.StatusConflict, log.Code("switched_off").Wrap(err))
				}
			}
			return nil, c.Fail(http.StatusNotFound, log.Code("entry_not_found").New("there is nobody and nothing like that in a story you may read"))
		}
		if i, is := s.entry[entry]; !is && s.off[entry] {
			return nil, c.Fail(http.StatusConflict, log.Code("switched_off").New("it is switched off in this workspace, so no AI is told of it: switch it on in the Context view, or tick the sentences yourself"))
		} else if !is || !chronicle.Met(s.View.Entries[i].Type) {
			return nil, c.Fail(http.StatusNotFound, log.Code("entry_not_found").New("only somebody or something one meets in the story has a look"))
		}
		if !s.View.Write {
			return nil, c.Fail(http.StatusForbidden, log.Code("access_denied").New("you may read this story bible but not change it"))
		}
		return s, nil
	}

	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: LookSetCall, Source: manuscript.AppID}, Title: "Say how something looks",
		Description: "Keeps what a person, a place or a thing of a story looks like in its story bible: {entry, seen (story.look's, so that nobody writes over a change they did not see), lines: [{id?, text, of?, quote?, scene?}], unsaid?}, all of it, in order. A line with a quote must be in its scene, or be kept as it was; one without is the author's own. No lines and nothing unsaid takes the look away. Ends with a result event {seen}.",
		Run: func(c live.CallRun) *features.ServiceResponse {
			var a struct {
				Entry, Seen, Unsaid string
				Lines               []LookLine
			}
			if err := json.Unmarshal(c.Args, &a); err != nil {
				return c.Fail(http.StatusBadRequest, log.Code("invalid_args").Wrap(err))
			}
			s, failed := read(c, a.Entry, Load)
			if failed != nil {
				return failed
			}
			of := s.looks[a.Entry]
			if a.Seen != seenLook(of) {
				return c.Fail(http.StatusConflict, log.Code("look_changed").New("somebody changed how it looks just now: look again, then make your change"))
			}
			was := lookOf(of)
			k := keptLook{Lines: []LookLine{}, Unsaid: strings.TrimSpace(a.Unsaid)}
			if len(a.Lines) > maxLines || len(k.Unsaid) > maxUnsaid {
				return c.Fail(http.StatusBadRequest, log.Code("look_too_long").Errorf("a look has at most %d lines, and %d characters of what nobody says", maxLines, maxUnsaid))
			}
			ids := map[string]bool{}
			for i, l := range a.Lines {
				l.Text = strings.Join(strings.Fields(l.Text), " ")
				switch {
				case l.Text == "" || len(l.Text) > maxLine:
					return c.Fail(http.StatusBadRequest, log.Code("invalid_line").Errorf("line %d needs words, at most %d characters of them", i+1, maxLine))
				case l.Of != "" && !slices.Contains(LookParts, l.Of):
					return c.Fail(http.StatusBadRequest, log.Code("invalid_line").Errorf("line %d is about %q, which is none of %s", i+1, l.Of, strings.Join(LookParts, ", ")))
				case l.Quote == "":
					l.Scene = ""
				case !slices.ContainsFunc(was.Lines, func(o LookLine) bool { return o.Quote == l.Quote && o.Scene == l.Scene }) && !s.says(l.Scene, l.Quote):
					return c.Fail(http.StatusConflict, log.Code("quote_not_found").Errorf("the scene of line %d no longer says that: look again", i+1))
				}
				if !live.ValidToken(l.ID) || len(l.ID) > 40 || ids[l.ID] {
					l.ID = strconv.FormatUint(features.NewTSID(), 36)
				}
				ids[l.ID] = true
				k.Lines = append(k.Lines, l)
			}
			keep := lookEntry(s.Project, a.Entry, s.ref(a.Entry).Title, k)
			keep.ServiceArgs = bibleKeeper(c.ServiceArgs)
			resp := deps().Chronicle().Keep(keep)
			if resp.Common.Code >= 300 {
				return c.Fail(resp.Common.Code, fmt.Errorf("%s", resp.Common.Message))
			}
			seen := ""
			if !keep.Gone {
				seen = seenLook(resp.Entry)
			}
			c.Emit("result", map[string]any{"seen": seen})
			return nil
		},
	})

	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: LookFindCall, Source: manuscript.AppID}, Title: "Find how something looks",
		Description: "Asks the model which of the sentences that name somebody or something say how it looks, by the editable graph " + LookGraph + ": {entry, skip?}. It answers by their numbers, so each quote is the book's own words. Ends with a result event {lines: [{text, of, quote, scene, in}], unsaid, left (sentences after these)}. Nothing is kept: a person keeps what they want with story.look.set. Refused where the story is closed to AI, or the entry is switched off in the workspace.",
		Run: func(c live.CallRun) *features.ServiceResponse {
			var a struct {
				Entry string
				Skip  int
			}
			if err := json.Unmarshal(c.Args, &a); err != nil {
				return c.Fail(http.StatusBadRequest, log.Code("invalid_args").Wrap(err))
			}
			c.Ctx = dataclass.Ensure(c.Context()) // the classes of the scenes read stay with the run
			s, failed := read(c, a.Entry, ForAI)
			if failed != nil {
				return failed
			}
			if s.Closed || chronicle.ClosedToAI(c.Context(), c.Principal.TenantID, chronicle.ScopeProject+s.Project) {
				return c.Fail(http.StatusForbidden, log.Code("closed_to_ai").New("AI is off for this book: tick the sentences that say how it looks yourself"))
			}
			var e *engine.Engine
			if d := deps(); d.Engine != nil {
				e = d.Engine()
			}
			if e == nil {
				return c.Fail(http.StatusServiceUnavailable, log.Code("unavailable").New("no model can be asked here"))
			}
			all := s.lookSentences(a.Entry)
			given := upTo(all, a.Skip)
			left := len(all) - min(max(a.Skip, 0), len(all)) - len(given)
			if len(given) == 0 {
				c.Emit("result", map[string]any{"lines": []FoundLine{}, "unsaid": "", "left": 0})
				return nil
			}
			told := make([]any, len(given))
			for i, t := range given {
				told[i] = map[string]any{"n": t.N, "text": t.Text, "scene": s.sceneRef(t.scene).Label}
			}
			have := lookOf(s.looks[a.Entry])
			lines := []any{}
			for _, l := range have.Lines {
				lines = append(lines, l.Text)
			}
			entry := s.View.Entries[s.entry[a.Entry]]
			args := c.ServiceArgs
			args.Meta = args.Meta.WithFeature("story-look")
			res, err := e.Run(engine.RunArgs{ServiceArgs: args, GraphID: LookGraph, Event: cognition.EventCall, Trigger: "look", Inputs: cognition.Values{
				"name": entry.Title, "names": strings.Join(entry.Names, ", "), "kind": s.ref(a.Entry).Kind, "person": entry.Type == "character", "place": entry.Type == "place", "sentences": told, "lines": lines}})
			if err != nil {
				return c.Fail(http.StatusBadGateway, log.Code("look_not_found").Wrapf(err, "find how something looks"))
			}
			if msg, _ := res.Outputs["error"].(string); msg != "" { // the model's failure, as the person may read it
				return c.Fail(http.StatusBadGateway, log.Code("look_not_found").Public(msg).Errorf("find how something looks: %s", msg))
			}
			raw, _ := json.Marshal(res.Outputs["found"])
			found, unsaid, ok := s.foundLines(raw, given, have)
			if !ok {
				return c.Fail(http.StatusBadGateway, log.Code("look_not_found").Public("The model did not answer as it was asked. Try again, or tick the sentences yourself.").Errorf("the answer is not lines"))
			}
			c.Emit("result", map[string]any{"lines": found, "unsaid": unsaid, "left": left})
			return nil
		},
	})
}
