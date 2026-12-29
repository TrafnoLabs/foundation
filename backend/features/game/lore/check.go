package gamelore

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/game/story"
)

// The check of a game's lore, with no model (forge 394b-3). It names only
// what is wrong for certain, or nearly: a list of guesses is soon not read.

// What a notice is of.
const (
	NoticeNowhere = "nowhere" // somebody of whom nothing is in the game
	NoticeEarly   = "early"   // a text that names what the player does not know of by then
	NoticeSpelled = "spelled" // a name in a dialogue that is only nearly one
)

// Notice is one thing the check found.
type Notice struct {
	Rule string `json:"rule"`
	// Kind and Part are the part of the game to look at: a lore part or a
	// dialogue.
	Kind string `json:"kind"`
	Part string `json:"part"`
	Says string `json:"says"`
}

// told is what a game says that its lore is read with: none of it is kept
// from the game it was read of, which changes afterwards.
type told struct {
	lore   []story.Lore
	maps   []story.Map
	talks  []story.Dialogue
	steps  map[string]story.Step
	before map[string]string // the step before each in its line
	words  map[string]bool   // the capitalised words of its titles
}

func toldOf(w *game.WholeGame) told {
	t := told{lore: loreOf(w), steps: map[string]story.Step{}, before: map[string]string{}, words: map[string]bool{}}
	for _, p := range w.List() {
		var named struct{ Title, Name, Speaker string }
		_ = json.Unmarshal(p.Value, &named)
		for _, n := range []string{named.Title, named.Name, named.Speaker} {
			for _, w := range tokens(n) {
				t.words[w.text] = true
			}
		}
		switch p.Kind {
		case "map":
			var m story.Map
			if json.Unmarshal(p.Value, &m) == nil {
				t.maps = append(t.maps, m)
			}
		case "dialogue":
			var d story.Dialogue
			if json.Unmarshal(p.Value, &d) == nil {
				t.talks = append(t.talks, d)
			}
		case "step":
			var s story.Step
			if json.Unmarshal(p.Value, &s) == nil {
				t.steps[p.ID] = s
			}
		case "line":
			var l story.Line
			if json.Unmarshal(p.Value, &l) == nil {
				for i := 1; i < len(l.Steps); i++ {
					t.before[l.Steps[i]] = l.Steps[i-1]
				}
			}
		}
	}
	return t
}

// notices are what the check finds in a game's lore, beside those entries
// of the story bible that whoever asks may read.
func notices(entries []Entry, lore []story.Lore, t told) []Notice {
	out := []Notice{}
	names := map[string][]string{} // of each lore part: its own, and its entry's
	byID := map[string]Entry{}
	var all []string
	for _, e := range entries {
		byID[e.ID] = e
		all = append(append(all, e.Title), e.Names...)
	}
	for _, l := range lore {
		names[l.ID] = []string{l.Title}
		if e, ok := byID[l.Entry]; ok && l.Entry != "" {
			names[l.ID] = append(append(names[l.ID], e.Title), e.Names...)
		}
		all = append(all, l.Title)
	}
	for _, l := range lore {
		if (l.Kind == "person" || l.Kind == "creature") && l.Text == "" &&
			len(l.Dialogues)+len(l.Companions)+len(l.Creatures)+len(l.Areas)+len(l.Places)+len(l.Items)+len(l.Models) == 0 {
			out = append(out, Notice{Rule: NoticeNowhere, Kind: "lore", Part: l.ID,
				Says: fmt.Sprintf("Nothing of %s is in the game: no dialogue, no place, and nothing for the player to read.", l.Title)})
		}
	}
	for _, l := range lore {
		if l.Text == "" {
			continue
		}
		var state *story.State // once it is needed
		for _, o := range lore {
			if o.ID == l.ID || o.Text == "" || o.Known == "" || o.Known == l.Known {
				continue
			}
			name := namedIn(l.Text, names[o.ID], names[l.ID])
			if name == "" {
				continue
			}
			if state == nil {
				s, ok := t.when(l.Known)
				if !ok {
					break
				}
				state = &s
			}
			if c, err := story.Compile(o.Known); err != nil || c.Holds(*state) {
				continue
			}
			out = append(out, Notice{Rule: NoticeEarly, Kind: "lore", Part: l.ID,
				Says: fmt.Sprintf("What the player reads of %s names %s before the player knows of %s.", l.Title, name, o.Title)})
		}
	}
	return append(out, spelled(all, t)...)
}

// when is a state in which a condition holds and as little as can be was
// done: what it waits for, and what that waits for. Time and what is held
// are no matter: there is enough of both.
func (t told) when(known string) (story.State, bool) {
	s := story.State{Done: map[string]bool{}, Items: map[string]int{}, Day: 9999, Night: 9999, Hour: 12}
	if known == "" {
		return s, true
	}
	c, err := story.Compile(known)
	if err != nil {
		return s, false
	}
	var need func(steps []string)
	need = func(steps []string) {
		for _, id := range steps {
			if id == "" || s.Done[id] {
				continue
			}
			s.Done[id] = true
			if ready := t.steps[id].Ready; ready == "" {
				need([]string{t.before[id]})
			} else if c, err := story.Compile(ready); err == nil {
				need(c.Steps)
			}
		}
	}
	need(c.Steps)
	return s, true
}

// namedIn is the first of names a text has in it, whole and as it is
// written; "" when it has none, or only one that is in one of not too.
func namedIn(text string, names, not []string) string {
	for _, n := range names {
		short := strings.TrimPrefix(strings.TrimPrefix(n, "The "), "the ")
		if first, _ := utf8.DecodeRuneInString(short); !unicode.IsUpper(first) || utf8.RuneCountInString(short) < 3 {
			continue // "the wind" may be any wind
		}
		if has(text, short) && !slices.ContainsFunc(not, func(o string) bool { return has(o, short) }) {
			return n
		}
	}
	return ""
}

// has is whether a text has a name in it, not as a part of a longer word.
func has(text, name string) bool {
	for at := 0; ; {
		i := strings.Index(text[at:], name)
		if i < 0 {
			return false
		}
		i += at
		before, _ := utf8.DecodeLastRuneInString(text[:i])
		after, _ := utf8.DecodeRuneInString(text[i+len(name):])
		if !wordRune(before) && !wordRune(after) {
			return true
		}
		at = i + len(name)
	}
}

func wordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// token is a capitalised word of a text.
type token struct {
	text  string
	first bool // it begins a sentence, so any word would have its capital
}

func tokens(text string) []token {
	var out []token
	first := true
	runes := []rune(text)
	for i := 0; i < len(runes); {
		if !unicode.IsLetter(runes[i]) {
			if strings.ContainsRune(".!?…:;—–\n", runes[i]) {
				first = true
			}
			i++
			continue
		}
		from := i
		for i < len(runes) && (unicode.IsLetter(runes[i]) || strings.ContainsRune("'’", runes[i]) && i+1 < len(runes) && unicode.IsLetter(runes[i+1])) {
			i++
		}
		word := strings.TrimSuffix(strings.TrimSuffix(string(runes[from:i]), "'s"), "’s")
		if unicode.IsUpper(runes[from]) {
			out = append(out, token{text: word, first: first})
		}
		first = false
	}
	return out
}

// spelled are the names in the dialogues that are one letter from a name of
// the world and are none themselves.
func spelled(names []string, t told) []Notice {
	known, of := map[string]bool{}, map[string]string{} // the name each word is of
	for w := range t.words {
		known[w] = true
	}
	for _, n := range names {
		for _, w := range tokens(n) {
			known[w.text] = true
			if utf8.RuneCountInString(w.text) >= 4 && w.text != "The" && of[w.text] == "" {
				of[w.text] = n
			}
		}
	}
	words := make([]string, 0, len(of))
	for w := range of {
		words = append(words, w)
	}
	slices.Sort(words)
	var out []Notice
	for _, d := range t.talks {
		said := map[string]bool{}
		look := func(text string) {
			for _, w := range tokens(text) {
				if w.first || known[w.text] || said[w.text] {
					continue
				}
				for _, n := range words {
					if near(w.text, n) {
						said[w.text] = true
						out = append(out, Notice{Rule: NoticeSpelled, Kind: "dialogue", Part: d.ID,
							Says: fmt.Sprintf("“%s” in the dialogue %s is nearly %s, and nobody and nothing is called that.", w.text, cmp.Or(d.Title, d.ID), of[n])})
						break
					}
				}
			}
		}
		ids := make([]string, 0, len(d.Nodes))
		for id := range d.Nodes {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for _, id := range ids {
			look(d.Nodes[id].Text)
			for _, c := range d.Nodes[id].Choices {
				look(c.Text)
			}
		}
	}
	return out
}

// near is whether two words, one of five letters or more, begin alike and
// are one slip apart: a letter more, less, other, or two the wrong way
// round. One that is the other's plural is not.
func near(a, b string) bool {
	x, y := []rune(a), []rune(b)
	if len(x) > len(y) {
		x, y = y, x
	}
	if len(y) < 5 || len(y)-len(x) > 1 || x[0] != y[0] || string(x)+"s" == string(y) {
		return false
	}
	i := 0
	for i < len(x) && x[i] == y[i] {
		i++
	}
	if len(x) < len(y) {
		return string(x[i:]) == string(y[i+1:])
	}
	if i == len(x) {
		return false // the same
	}
	return string(x[i+1:]) == string(y[i+1:]) ||
		i+1 < len(x) && x[i] == y[i+1] && x[i+1] == y[i] && string(x[i+2:]) == string(y[i+2:])
}
