package gamelore

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	apptools "github.com/SgtFlame/foundation/backend/features/apps/tools"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	chronicletools "github.com/SgtFlame/foundation/backend/features/chronicle/tools"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

const (
	ReadTool  = "game.lore.read"
	CheckTool = "game.lore.check"

	maxFound  = 6    // whole ones a search gives
	maxListed = 400  // lines of the list
	maxNotes  = 4000 // characters of an entry's notes
)

// What a model is told of the story bible beside the lore.
const (
	bibleRead   = "read"   // its entries are here
	bibleNone   = "none"   // the game is from no story
	bibleHidden = "hidden" // who asks may not read it
	bibleClosed = "closed" // its author closed it to AI
)

var bibleSays = map[string]string{
	bibleNone:   "The game is from no story, so this is all there is: its own lore.",
	bibleHidden: "The game's world is from a story bible that the person asking may not read, so this is the game's own side alone. Say so when it matters.",
	bibleClosed: "The story this game's world is from is closed to AI by its author, so this is the game's own side alone. Say so when it matters, and do not guess what the story says.",
}

// forModel is a game's lore as a model may be given it, for whoever asks:
// nothing of a story closed to AI, and neither side of an entry that is
// switched off in the workspace (forge 16e).
type forModel struct {
	View
	bible   string
	project string
	notes   map[string]string // of each entry, in full
	links   []chronicleservice.LinkView
	leftOut int
	off     map[string]bool // the lore parts left out
	inGame  *game.WholeGame
}

func readFor(args features.ServiceArgs, d Deps, id, branch string) (forModel, error) {
	out := forModel{bible: bibleNone, notes: map[string]string{}, off: map[string]bool{}}
	if !live.ValidToken(id) || branch != "" && branch != live.Main && !live.ValidBranchName(branch) {
		return out, fmt.Errorf("there is no such game or branch: game.describe lists the games")
	}
	failed := func(err error, says string) error {
		log.With("game", id).Error(args.Context(), err, "%s", says)
		return fmt.Errorf("%s", says)
	}
	if d.Store == nil {
		return out, fmt.Errorf("games are not available")
	}
	if err := apptools.Settle(args, d.Store); err != nil {
		return out, failed(err, "the game cannot be read")
	}
	w, err := game.ReadGame(args.Context(), game.OnBranch(d.Store, id, branch), args.Principal.TenantID, id)
	if err != nil {
		return out, failed(err, "the game cannot be read")
	}
	if w == nil {
		return out, fmt.Errorf("there is no game %q", id)
	}
	var link Link
	v, ok, err := d.Store.Get(args.Context(), args.Principal.TenantID, Projector, Type+"."+id)
	if err != nil {
		return out, failed(err, "the game's story cannot be read")
	}
	if ok {
		_ = json.Unmarshal(v.Value, &link)
	}
	switched, err := chronicle.SwitchedOff(args)
	if err != nil {
		return out, failed(err, "which Chronicles are switched on here cannot be told now, so the lore cannot be read")
	}

	// The bible first, without what is closed or off; then the two beside
	// each other as the page has them
	left := map[string]bool{} // entries, by id
	var bible chronicleservice.BibleResponse
	if link.Project != "" {
		if chronicle.ClosedToAI(args.Context(), args.Principal.TenantID, chronicle.ScopeProject+link.Project) {
			out.bible = bibleClosed
			bible.Common.Code = http.StatusNotFound
		} else if bible = d.Bible(args, link.Project); bible.Common.Code == http.StatusOK {
			out.bible, out.project = bibleRead, link.Project
			bible.Entries = slices.DeleteFunc(slices.Clone(bible.Entries), func(e chronicle.Entry) bool {
				off := switched[e.ID]
				if off && e.Status == chronicle.StatusActive {
					left[strconv.FormatUint(e.ID, 10)] = true
				}
				return off || e.Status != chronicle.StatusActive
			})
			for _, e := range bible.Entries {
				out.notes[strconv.FormatUint(e.ID, 10)] = e.FullSummary
			}
			out.links = bible.View().Links
		} else if bible.Common.Code < http.StatusInternalServerError {
			out.bible = bibleHidden
		}
	}
	t := toldOf(w)
	t.lore = slices.DeleteFunc(t.lore, func(l story.Lore) bool {
		n, _ := strconv.ParseUint(l.Entry, 10, 64)
		if n == 0 || !switched[n] {
			return false
		}
		left[l.Entry], out.off[l.ID] = true, true
		return true
	})
	with := d
	with.Maps, t.maps = nil, nil // a map is read as a part of the game, which its workspace may switch off
	with.Bible = func(features.ServiceArgs, string) chronicleservice.BibleResponse { return bible }
	if out.View, err = view(args, with, id, link, t); err != nil {
		return out, failed(err, "the story bible cannot be read")
	}
	out.leftOut, out.inGame = len(left), w
	return out, nil
}

// one is somebody or something: an entry, the game's side of it, or both.
type one struct {
	entry *Entry
	item  *Item
}

func (m *forModel) all() []one {
	parts := map[string]*Item{}
	for i := range m.Lore {
		parts[m.Lore[i].ID] = &m.Lore[i]
	}
	var out []one
	for i := range m.Entries {
		e := &m.Entries[i]
		out = append(out, one{entry: e, item: parts[e.Part]})
		delete(parts, e.Part)
	}
	for i := range m.Lore {
		if parts[m.Lore[i].ID] != nil {
			out = append(out, one{item: &m.Lore[i]})
		}
	}
	return out
}

func (o one) title() string {
	if o.item != nil {
		return o.item.Title
	}
	return o.entry.Title
}

func (o one) names() []string {
	var out []string
	if o.item != nil {
		out = append(out, o.item.Title)
	}
	if o.entry != nil {
		out = append(append(out, o.entry.Title), o.entry.Names...)
	}
	return out
}

func (m *forModel) kind(o one) string {
	if o.item != nil {
		return o.item.Kind
	}
	i := slices.IndexFunc(m.Types, func(k Kind) bool { return k.ID == o.entry.Type })
	if i < 0 {
		return "other"
	}
	return m.Types[i].Lore
}

// line is one in the list.
func (m *forModel) line(o one) string {
	s := "- " + o.title() + " (" + m.kind(o)
	if o.item != nil {
		s += ", lore part " + o.item.ID
	}
	if o.entry != nil {
		s += ", entry " + o.entry.ID
		if o.item == nil {
			s += ", not in the game"
		}
	}
	return s + ")"
}

// words is all a model is told of one.
func (m *forModel) words(o one) string {
	var b strings.Builder
	put := func(name, text string) {
		if text = strings.TrimSpace(text); text != "" {
			b.WriteString(name + ": " + text + "\n")
		}
	}
	b.WriteString(o.title() + " (" + m.kind(o) + ")\n")
	if e := o.entry; e != nil {
		b.WriteString("In the story bible, for who makes the game and not for the player (entry " + e.ID + ", mark " + e.Mark + "):\n")
		if e.Title != o.title() {
			put("Called", e.Title)
		}
		put("Also called", strings.Join(slices.DeleteFunc(slices.Clone(e.Names), func(n string) bool { return n == e.Title }), ", "))
		put("Summary", e.Summary)
		for _, f := range e.Shown {
			put(f.Name, known(f.Text))
		}
		put("How it looks", strings.Join(e.Look, "; "))
		if notes := []rune(m.notes[e.ID]); len(notes) > maxNotes {
			put("Notes", string(notes[:maxNotes])+" …")
		} else {
			put("Notes", string(notes))
		}
		for _, l := range m.links {
			if l.From != e.ID && l.To != e.ID {
				continue
			}
			tie := l.FromTitle + " " + cmp.Or(l.Kind, chronicle.LinkRelated) + " " + l.ToTitle
			if l.Note != "" {
				tie += " (" + l.Note + ")"
			}
			if l.Secret {
				tie += " [a secret in the story: never in anything the player reads or is told]"
			}
			put("Tie", tie)
		}
	}
	if o.item == nil {
		b.WriteString("In the game: nothing of it yet.\n")
		return b.String()
	}
	l := o.item.Lore
	b.WriteString("In the game (lore part " + l.ID + "):\n")
	put("How it differs from the story, which holds in the game", l.Differs)
	if l.Text == "" {
		b.WriteString("The player reads nothing of it.\n")
	} else {
		put("What the player reads", l.Text)
		put("Known to the player", cmp.Or(l.Known, "from the start"))
	}
	for _, r := range []struct {
		name string
		ids  []string
	}{{"Dialogues", l.Dialogues}, {"Companions", l.Companions}, {"Creatures", l.Creatures}, {"Areas", l.Areas}, {"Places", l.Places}, {"Items", l.Items}, {"Models", l.Models}} {
		put(r.name, strings.Join(r.ids, ", "))
	}
	switch o.item.State {
	case StateChanged:
		b.WriteString("The story bible's entry was changed since the two were last held against each other.\n")
	case StateGone:
		b.WriteString("Its entry is no longer in the story bible.\n")
	}
	return b.String()
}

// known is a field's text without the ids of entries that are left out,
// which have no name here.
func known(text string) string {
	parts := strings.Split(text, ", ")
	return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return len(p) > 11 && strings.Trim(p, "0123456789") == "" }), ", ")
}

// passage is one as a passage to cite.
func (m *forModel) passage(o one) retrieval.Scored {
	s := retrieval.Segment{SourceID: "game", Title: m.gameTitle() + " › " + o.title(), Text: m.words(o)}
	if o.item != nil {
		s.ID = m.Game + ":lore:" + o.item.ID
		s.Location.Link = "workbench:gamePart/" + game.PartID(m.Game, "lore", o.item.ID)
	}
	if o.entry != nil {
		// The entry, so that the round is not sent again once it is closed
		// to AI or switched off
		s.ID = m.Game + ":entry:" + o.entry.ID
		s.Location.EntryID, _ = strconv.ParseUint(o.entry.ID, 10, 64)
		s.Location.Link = "workbench:msEntry/" + o.entry.ID
	}
	s.Key = s.ID
	return retrieval.Scored{Segment: s}
}

func (m *forModel) gameTitle() string {
	if m.Story != nil && m.Story.Title != "" {
		return m.Story.Title
	}
	return "Lore"
}

// whole is something said of the whole lore, as a passage: it holds names
// of the story, so it names the story as what it drew on.
func (m *forModel) whole(id, title, text string) retrieval.Scored {
	s := retrieval.Segment{SourceID: "game", ID: m.Game + ":" + id, Key: m.Game + ":" + id, Title: title, Text: text, Location: retrieval.Location{Link: "workbench:game/" + m.Game}}
	if m.project != "" {
		s.Location.Entity, s.Location.RecordID = docs.EntityPage, m.project
	}
	return retrieval.Scored{Segment: s}
}

// about is what every answer begins with.
func (m *forModel) about() map[string]any {
	out := map[string]any{"game": m.Game, "story": m.bible}
	if says := bibleSays[m.bible]; says != "" {
		out["note"] = says
	}
	if m.leftOut > 0 {
		out["leftOut"] = m.leftOut
		out["leftOutNote"] = "So many of the people, places and things are switched off in this workspace, so nothing of them is given here and the answer may not be all there is. Say so; the person can switch them on in the Context view."
	}
	return out
}

func common(w string) bool {
	return slices.Contains([]string{"the", "and", "for", "are", "was", "who", "what", "that", "with", "does", "how", "his", "her", "its", "they", "this", "from", "could", "would", "give", "has", "have"}, w)
}

func wordsOf(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !wordRune(r) })
}

// find are those that say most of some words, best first: a rare word
// counts more than a common one, and one in a name most.
func (m *forModel) find(words string) []one {
	var want []string
	for _, w := range wordsOf(words) {
		if len([]rune(w)) > 2 && !common(w) && !slices.Contains(want, w) {
			want = append(want, w)
		}
	}
	type row struct {
		o     one
		n     []float64
		score float64
	}
	count := func(in []string, w string) (n float64) {
		if s := strings.TrimSuffix(w, "s"); len(s) > 2 {
			w = s
		}
		for _, x := range in {
			if strings.HasPrefix(x, w) {
				n++
			}
		}
		return n
	}
	var rows []row
	in := make([]float64, len(want))
	for _, o := range m.all() {
		r := row{o: o, n: make([]float64, len(want))}
		text, head := wordsOf(m.words(o)), wordsOf(strings.Join(o.names(), " "))
		for i, w := range want {
			if r.n[i] = count(text, w) + 4*count(head, w); r.n[i] > 0 {
				in[i]++
			}
		}
		rows = append(rows, r)
	}
	for r := range rows {
		for i, n := range rows[r].n {
			if n > 0 {
				rows[r].score += math.Log(1+float64(len(rows))/in[i]) * (1 + math.Log(n)/2)
			}
		}
	}
	rows = slices.DeleteFunc(rows, func(r row) bool { return r.score == 0 })
	slices.SortStableFunc(rows, func(a, b row) int { return cmp.Compare(b.score, a.score) })
	var out []one
	for _, r := range rows[:min(len(rows), maxFound)] {
		out = append(out, r.o)
	}
	return out
}

func contributeTools(reg *extensions.Registry, deps func() Deps) {
	register := func(id, title, description, input string, run func(call tools.Call, m *forModel) (tools.Result, error)) {
		tools.Tools.Register(reg, tools.Tool{
			Descriptor: extensions.Descriptor{ID: id, Source: "game"}, Title: title, Description: description, Effect: tools.EffectRead, App: game.App,
			Input: json.RawMessage(input),
			Run: func(call tools.Call) (tools.Result, error) {
				a, err := tools.Decode[struct{ Game, Branch string }](call)
				if err != nil {
					return tools.Result{}, err
				}
				res := game.Resource(call.Principal)
				if err := authz.Check(call.Context(), call.Principal, "game.read", res).Err("game.read", res); err != nil {
					return tools.Result{}, fmt.Errorf("you may not see games here")
				}
				m, err := readFor(call.ServiceArgs, deps(), a.Game, a.Branch)
				if err != nil {
					return tools.Result{}, err
				}
				return run(call, &m)
			},
		})
	}
	const of = `"game":{"type":"string","description":"The game's id (game.describe lists the games)"},"branch":{"type":"string","description":"The branch, as game.work gave it; main when left out"}`
	register(ReadTool, "Read the lore of a game",
		"Who and what is in a game's world: its people, creatures, places, societies, things and rules, each as the story bible the game is from has it (traits, notes, ties to others, which of them are secret) and as the game does (what the player reads of it, how it differs, its dialogues and places). With find, those that say most about some words (a name, a trade, a place); with id, one whole, by its lore part or its entry; with neither, the list of all by name. Look up a person or a place here before writing them, and cite what you say of them.",
		`{"type":"object","properties":{`+of+`,"find":{"type":"string","description":"Words to look for, e.g. bell keeper"},"id":{"type":"string","description":"One of them: the id of its lore part or of its entry, as the list gives them"}},"required":["game"]}`,
		func(call tools.Call, m *forModel) (tools.Result, error) {
			a, err := tools.Decode[struct{ Find, ID string }](call)
			if err != nil {
				return tools.Result{}, err
			}
			out := m.about()
			all := m.all()
			if a.ID != "" {
				i := slices.IndexFunc(all, func(o one) bool {
					return o.item != nil && o.item.ID == a.ID || o.entry != nil && o.entry.ID == a.ID
				})
				if i < 0 {
					if n, _ := strconv.ParseUint(a.ID, 10, 64); m.off[a.ID] || n != 0 && m.isOff(call.ServiceArgs, n) {
						return tools.Result{}, chronicletools.ErrSwitchedOff
					}
					return tools.Result{}, fmt.Errorf("the lore has no %q: %s with the game alone lists it", a.ID, ReadTool)
				}
				return tools.Result{Content: out, Segments: []retrieval.Scored{m.passage(all[i])}, Summary: "Looked somebody or something of the lore up"}, nil
			}
			if strings.TrimSpace(a.Find) != "" {
				var segs []retrieval.Scored
				for _, o := range m.find(a.Find) {
					segs = append(segs, m.passage(o))
				}
				if len(segs) == 0 {
					out["found"] = fmt.Sprintf("Nothing of the %d in the lore says anything about these words.", len(all))
				}
				return tools.Result{Content: out, Segments: segs, Summary: fmt.Sprintf("Found %d in the lore", len(segs))}, nil
			}
			out["count"] = len(all)
			if len(all) == 0 {
				return tools.Result{Content: out, Summary: "The lore is empty"}, nil
			}
			lines := make([]string, 0, min(len(all), maxListed))
			for _, o := range all[:min(len(all), maxListed)] {
				lines = append(lines, m.line(o))
			}
			if len(all) > maxListed {
				out["listed"] = maxListed // the rest is found by words
			}
			return tools.Result{Content: out, Segments: []retrieval.Scored{m.whole("lore", "The lore", strings.Join(lines, "\n"))}, Summary: fmt.Sprintf("Listed the lore: %d", len(all))}, nil
		})
	register(CheckTool, "Check the lore of a game",
		"Checks a game's lore, with no AI: somebody of whom nothing is in the game, a text for the player that names what they do not know of by then, and a name in a dialogue that is only nearly the name of somebody or something. Call it after writing lore or dialogues, and put right what it names.",
		`{"type":"object","properties":{`+of+`},"required":["game"]}`,
		func(call tools.Call, m *forModel) (tools.Result, error) {
			out := m.about()
			out["found"] = len(m.Notices)
			if len(m.Notices) == 0 {
				return tools.Result{Content: out, Summary: "Checked the lore: nothing to put right"}, nil
			}
			var lines []string
			for _, n := range m.Notices {
				lines = append(lines, "- "+n.Says+" ("+n.Kind+" "+n.Part+")")
			}
			return tools.Result{Content: out, Segments: []retrieval.Scored{m.whole("loreCheck", "The check of the lore", strings.Join(lines, "\n"))}, Summary: fmt.Sprintf("Checked the lore: %d to look at", len(lines))}, nil
		})
}

// isOff is whether an entry is switched off where the call was asked for.
func (m *forModel) isOff(args features.ServiceArgs, entry uint64) bool {
	off, err := chronicle.SwitchedOff(args)
	return err != nil || off[entry]
}
