package story

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

const (
	// FindQuery is where a book has some words (forge 81a-2).
	FindQuery = "story.find"
	// PlanReplaceID, ReplaceID and PutBackID are the steps of replacing words
	// over a whole book: what would change, changing it, and undoing it.
	PlanReplaceID = "manuscript.planReplace"
	ReplaceID     = "manuscript.replaceWords"
	PutBackID     = "manuscript.putBackWords"
)

const (
	mostShown    = 200  // places shown at once
	mostReplaced = 2000 // places changed at once, which one record remembers
)

// Swap is what is looked for in a book, and what goes in its place.
type Swap struct {
	Words string `json:"words"`
	With  string `json:"with"`
	Exact bool   `json:"exact"` // capitals as they are typed
	Parts bool   `json:"parts"` // inside longer words too
}

// FoundView is where a book has some words.
type FoundView struct {
	Book    string       `json:"book"`
	Title   string       `json:"title"`
	Write   bool         `json:"write"`
	Settled bool         `json:"settled"` // the others of its series follow it, so nothing in it is changed from here
	Words   string       `json:"words"`
	Places  []FoundPlace `json:"places"` // in the order they are read, the first of them
	Total   int          `json:"total"`
	Scenes  int          `json:"scenes"` // in how many
	Most    int          `json:"most"`   // how many are changed at once
}

// FoundPlace is one place in the text.
type FoundPlace struct {
	Key     string    `json:"key"`
	Scene   *SceneRef `json:"scene"`
	Before  string    `json:"before"`
	Words   string    `json:"words"`
	After   string    `json:"after"`
	Becomes string    `json:"becomes"`
}

// SceneChange is what replacing changes in one scene. It names places by
// keys, never by the text around them.
type SceneChange struct {
	Scene  string   `json:"scene"`
	Title  string   `json:"title"`
	Hash   string   `json:"hash"` // the document it was worked out from
	Places []Change `json:"places"`
}

// Change is one place changed: its key before and after, and the words that
// were there.
type Change struct {
	From string `json:"from"`
	To   string `json:"to"`
	Was  string `json:"was"`
}

// LeftScene is a scene that was not changed, and why.
type LeftScene struct {
	Scene string `json:"scene"`
	Title string `json:"title"`
	Why   string `json:"why"`
}

// hit is words found in a document.
type hit struct {
	block    prosemirror.TextBlock
	n        int // which block
	from, to int
	key      string
}

func (p hit) words() string { return p.block.Text[p.from:p.to] }

// pattern is what finds the words, in any spacing and with any quotation
// marks; nil when there are none.
func (f Swap) pattern() *regexp.Regexp {
	fields := strings.Fields(f.Words)
	if len(fields) == 0 {
		return nil
	}
	for i, w := range fields {
		w = strings.NewReplacer("’", "'", "“", `"`, "”", `"`).Replace(w)
		fields[i] = strings.NewReplacer("'", "['’]", `"`, `["“”]`).Replace(regexp.QuoteMeta(w))
	}
	pattern := strings.Join(fields, `\s+`)
	if !f.Exact {
		pattern = "(?i)" + pattern
	}
	find, err := regexp.Compile(pattern)
	if err != nil {
		return nil
	}
	return find
}

// placesInLine is where one line has the words.
func (f Swap) placesInLine(find *regexp.Regexp, line string) [][]int {
	if find == nil {
		return nil
	}
	return slices.DeleteFunc(find.FindAllStringIndex(line, -1), func(m []int) bool {
		return !f.Parts && partOfWord(line, m[0], m[1])
	})
}

// placesIn are the places of a document that have the words, in its order.
// The key of one stays the same while the text around it does.
func placesIn(doc prosemirror.Node, f Swap) []hit {
	find := f.pattern()
	if find == nil {
		return nil
	}
	var out []hit
	seen := map[string]int{}
	for n, block := range prosemirror.TextBlocks(doc) {
		line := block.Text
		for _, m := range f.placesInLine(find, line) {
			key := hashOf(around(line, m[0], m[1], 60) + "|" + line[m[0]:m[1]])
			seen[key]++
			out = append(out, hit{block: block, n: n, from: m[0], to: m[1], key: key + ":" + strconv.Itoa(seen[key])})
		}
	}
	return out
}

// partOfWord says whether a longer word goes on where a piece of a line
// begins or ends. A hyphen is no part of a word: Sela is in Sela-born.
func partOfWord(line string, from, to int) bool {
	letter := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	before, _ := utf8.DecodeLastRuneInString(line[:from])
	first, _ := utf8.DecodeRuneInString(line[from:to])
	last, _ := utf8.DecodeLastRuneInString(line[from:to])
	after, _ := utf8.DecodeRuneInString(line[to:])
	return letter(before) && letter(first) || letter(last) && letter(after)
}

// becomes is what goes in the place of words found: as it was typed when
// capitals count, else with the capitals of what was there.
func (f Swap) becomes(was string) string {
	with := strings.TrimSpace(f.With)
	if f.Exact || with == "" {
		return with
	}
	letters := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) {
			return r
		}
		return -1
	}, was)
	if utf8.RuneCountInString(letters) > 1 && letters == strings.ToUpper(letters) && letters != strings.ToLower(letters) {
		return strings.ToUpper(with)
	}
	if capital(was) {
		r, size := utf8.DecodeRuneInString(with)
		return string(unicode.ToUpper(r)) + with[size:]
	}
	return with
}

// back finds what was put in, so that it can be taken out again.
func (f Swap) back() Swap {
	return Swap{Words: f.With, Parts: true}
}

// replaceIn is a document with the chosen places replaced, and each change
// made. One that could not be found again afterwards, to be undone, is not
// made.
func (f Swap) replaceIn(doc prosemirror.Node, chosen func(key string) bool) (prosemirror.Node, []Change) {
	left := map[string]bool{}
	for {
		next := doc
		var made []hit
		places := placesIn(doc, f)
		for i := len(places) - 1; i >= 0; i-- { // the last first, so that what is before it stays where it was
			p := places[i]
			to := f.becomes(p.words())
			if left[p.key] || !chosen(p.key) || to == p.words() {
				continue
			}
			if changed, ok := prosemirror.ReplaceText(next, blockNow(next, p), p.from, p.to, to); ok {
				next = changed
				made = append(made, p)
			}
		}
		slices.Reverse(made)
		type spot struct{ n, from int }
		now := map[spot]string{}
		for _, p := range placesIn(next, f.back()) {
			now[spot{p.n, p.from}] = p.key
		}
		moved := map[int]int{} // by how much what came before in a block moved the rest
		var changes []Change
		lost := false
		for _, p := range made {
			key, ok := now[spot{p.n, p.from + moved[p.n]}]
			if !ok {
				left[p.key], lost = true, true
			}
			moved[p.n] += len(f.becomes(p.words())) - (p.to - p.from)
			changes = append(changes, Change{From: p.key, To: key, Was: p.words()})
		}
		if !lost {
			return next, changes
		}
	}
}

// blockNow is a place's block as a changed document has it.
func blockNow(doc prosemirror.Node, p hit) prosemirror.TextBlock {
	blocks := prosemirror.TextBlocks(doc)
	if p.n < len(blocks) {
		return blocks[p.n]
	}
	return p.block
}

// putBack is a document with what was replaced as it was, and how many of
// the changes were still there.
func (f Swap) putBack(doc prosemirror.Node, changes []Change) (prosemirror.Node, int) {
	was := map[string]string{}
	for _, c := range changes {
		was[c.To] = c.Was
	}
	n := 0
	places := placesIn(doc, f.back())
	for i := len(places) - 1; i >= 0; i-- {
		p := places[i]
		words, ok := was[p.key]
		if !ok {
			continue
		}
		if next, ok := prosemirror.ReplaceText(doc, blockNow(doc, p), p.from, p.to, words); ok {
			doc = next
			n++
		}
	}
	return doc, n
}

// problem is why the words cannot be replaced; empty when they can.
func (f Swap) problem() string {
	switch {
	case strings.TrimSpace(f.Words) == "":
		return "say which words to look for"
	case strings.TrimSpace(f.With) == "":
		return "say what to put in their place"
	case len(f.Words) > 200 || len(f.With) > 200:
		return "look for a few words, not a passage"
	}
	return ""
}

// FoundView is where a book of the story has some words; false when there is
// no such book.
func (s *Story) FoundView(book string, f Swap) (FoundView, bool) {
	b := slices.IndexFunc(s.Books, func(b Book) bool { return b.ID == book })
	if b < 0 {
		return FoundView{}, false
	}
	v := FoundView{Book: book, Title: s.Books[b].Title, Write: s.View.Write, Settled: s.Books[b].Settled, Words: strings.TrimSpace(f.Words), Places: []FoundPlace{}, Most: mostReplaced}
	if len(f.Words) > 200 {
		return v, true
	}
	for _, sc := range s.Scenes {
		if sc.Book != b {
			continue
		}
		found := placesIn(documentOf(sc.file), f)
		if len(found) > 0 {
			v.Scenes++
		}
		v.Total += len(found)
		for _, p := range found {
			if len(v.Places) >= mostShown {
				break
			}
			one := FoundPlace{Key: sc.ID + ":" + p.key, Scene: s.sceneRef(sc.ID), Words: p.words(), Becomes: f.becomes(p.words())}
			line := p.block.Text
			one.Before, one.After, _ = strings.Cut(strings.ReplaceAll(around(line[:p.from]+"\x00"+line[p.to:], p.from, p.from+1, 90), "\uFFFC", " "), "\x00")
			v.Places = append(v.Places, one)
		}
	}
	return v, true
}

// documentOf is a page's document as it is saved; empty when it has none.
func documentOf(file string) prosemirror.Node {
	raw, err := os.ReadFile(file)
	if err != nil {
		return prosemirror.Node{}
	}
	doc, err := prosemirror.Parse(raw)
	if err != nil {
		return prosemirror.Node{}
	}
	return doc
}

// planReplace is what replacing the words over a book changes, scene by
// scene, but for the places skipped. It changes nothing.
func planReplace(args features.ServiceArgs, d Deps, book string, f Swap, skip []string) ([]SceneChange, error) {
	if why := f.problem(); why != "" {
		return nil, errors.New(why)
	}
	s, err := storyOf(args, d, "", book, "")
	if err != nil {
		return nil, err
	}
	b := -1
	if s != nil {
		b = slices.IndexFunc(s.Books, func(b Book) bool { return b.ID == book })
	}
	if b < 0 {
		return nil, errors.New("there is no such book")
	}
	if s.Books[b].Settled {
		return nil, fmt.Errorf("%s is settled, so nothing in it is changed from here", s.Books[b].Title)
	}
	without := map[string]bool{}
	for _, key := range skip {
		without[key] = true
	}
	var out []SceneChange
	total := 0
	for _, sc := range s.Scenes {
		if sc.Book != b || sc.file == "" || len(placesIn(documentOf(sc.file), f)) == 0 {
			continue
		}
		raw, hash, _, err := d.Docs.Document(args, sc.ID, "write")
		if err != nil {
			return nil, err
		}
		doc, err := prosemirror.Parse(raw)
		if err != nil {
			return nil, err
		}
		_, changes := f.replaceIn(doc, func(key string) bool { return !without[sc.ID+":"+key] })
		if len(changes) == 0 {
			continue
		}
		if total += len(changes); total > mostReplaced {
			return nil, fmt.Errorf("that is in more than %d places: look for something longer", mostReplaced)
		}
		out = append(out, SceneChange{Scene: sc.ID, Title: sc.Title, Hash: hash, Places: changes})
	}
	return out, nil
}

// rewrite changes the documents of scenes, each on its own, and gives those
// it left and how many places it changed. change gives nil when there is
// nothing to do in a scene, and why when it cannot be done.
func rewrite(args features.ServiceArgs, d Deps, plan []SceneChange, change func(doc prosemirror.Node, hash string, sc SceneChange) (next *prosemirror.Node, n int, why string)) (int, []LeftScene) {
	left := []LeftScene{}
	total := 0
	for _, sc := range plan {
		why := func() string {
			raw, hash, _, err := d.Docs.Document(args, sc.Scene, "write")
			if err != nil {
				return err.Error()
			}
			doc, err := prosemirror.Parse(raw)
			if err != nil {
				return "it cannot be read"
			}
			next, n, why := change(doc, hash, sc)
			if next != nil {
				out, err := json.Marshal(*next)
				if err == nil {
					out, err = prosemirror.Envelope(out)
				}
				if err != nil {
					return "it cannot be written"
				}
				if _, err := d.Docs.Replace(args, sc.Scene, out, hash); err != nil {
					return err.Error()
				}
			}
			total += n
			return why
		}()
		if why != "" {
			left = append(left, LeftScene{Scene: sc.Scene, Title: sc.Title, Why: why})
		}
	}
	return total, left
}

const movedOn = "it was changed meanwhile"

// replaceWords makes the changes that planReplace worked out. Run again
// after it was cut short, it makes only those not made yet.
func replaceWords(args features.ServiceArgs, d Deps, f Swap, plan []SceneChange) (int, []LeftScene) {
	return rewrite(args, d, plan, func(doc prosemirror.Node, hash string, sc SceneChange) (*prosemirror.Node, int, string) {
		if hash != sc.Hash {
			made := map[string]bool{}
			for _, p := range placesIn(doc, f.back()) {
				made[p.key] = true
			}
			for _, c := range sc.Places {
				if !made[c.To] {
					return nil, 0, movedOn
				}
			}
			return nil, len(sc.Places), ""
		}
		want := map[string]bool{}
		for _, c := range sc.Places {
			want[c.From] = true
		}
		next, changes := f.replaceIn(doc, func(key string) bool { return want[key] })
		return &next, len(changes), ""
	})
}

// putBackWords undoes replaceWords wherever what it put in still stands.
func putBackWords(args features.ServiceArgs, d Deps, f Swap, plan []SceneChange) (int, []LeftScene) {
	return rewrite(args, d, plan, func(doc prosemirror.Node, _ string, sc SceneChange) (*prosemirror.Node, int, string) {
		next, n := f.putBack(doc, sc.Places)
		why := ""
		if n < len(sc.Places) {
			why = "some of it was changed since"
		}
		if n == 0 {
			return nil, 0, why
		}
		return &next, n, why
	})
}

func contributeReplace(reg *extensions.Registry, deps func() Deps) {
	kinds := []string{livenodes.KindAction, cognition.KindFunction}
	find := cognition.DataPin("find", "Find", "json", "{words, with, exact (capitals as typed), parts (inside longer words too)}")
	scenes := cognition.DataPin("scenes", "Scenes", "json", "What changes, as Plan replacing words gave it: [{scene, title, hash, places: [{from, to, was}]}]")
	count := cognition.DataPin("count", "Count", "number", "How many places")
	leftPin := cognition.DataPin("left", "Left", "json", "The scenes left as they were, or partly: [{scene, title, why}]")
	finding := func(in cognition.Values) Swap {
		var f Swap
		as(in, "find", &f)
		return f
	}
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: PlanReplaceID, Source: manuscript.AppID, Order: 1424}, Title: "Plan replacing words", Category: "Writing",
		Description: "Works out what replacing some words over a whole book would change, scene by scene, as the run's principal, who must be able to change it. It changes nothing: keep what it gives, then hand it to Replace words, and to Put words back to undo it. It holds keys and the words replaced, never the text around them. Refused in a settled book and past 2,000 places.",
		Example:     `Plan replacing words over The Salt Road: Sela by Sella`,
		Tags:        []string{"book", "find", "replace", "rename", "text"},
		Kinds:       kinds,
		Pins: cognition.Pins{In: []cognition.Pin{
			cognition.ExecPin(cognition.Then, "Then"), cognition.DataPin("book", "Book", "string", "The book's page id"), find,
			cognition.DataPin("skip", "Skip", "json", "Places to leave, by their keys in story.find"),
		}, Out: []cognition.Pin{
			cognition.ExecPin(cognition.Then, "Then"), scenes, count, cognition.DataPin("error", "Error", "string", "Why it cannot be done"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			book, _ := cognition.Get[string](in, "book")
			var skip []string
			as(in, "skip", &skip)
			plan, err := planReplace(x.ServiceArgs, deps(), book, finding(in), skip)
			if err != nil {
				return cognition.Values{"scenes": []any{}, "count": 0.0, "error": err.Error()}, cognition.Then, nil
			}
			n := 0
			for _, sc := range plan {
				n += len(sc.Places)
			}
			return cognition.Values{"scenes": jsonOf(plan), "count": float64(n), "error": ""}, cognition.Then, nil
		},
	})
	step := func(id, title string, order int, description, example string, run func(features.ServiceArgs, Deps, Swap, []SceneChange) (int, []LeftScene)) {
		cognition.Nodes.Register(reg, cognition.NodeType{
			Descriptor: extensions.Descriptor{ID: id, Source: manuscript.AppID, Order: order}, Title: title, Category: "Writing",
			Description: description, Example: example,
			Tags:  []string{"book", "find", "replace", "undo", "text"},
			Kinds: kinds, Effects: true, External: true,
			Sample: cognition.Values{"count": 1.0, "left": []any{}},
			Pins: cognition.Pins{In: []cognition.Pin{cognition.ExecPin(cognition.Then, "Then"), find, scenes},
				Out: []cognition.Pin{cognition.ExecPin(cognition.Then, "Then"), count, leftPin}},
			Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
				var plan []SceneChange
				as(in, "scenes", &plan)
				n, left := run(x.ServiceArgs, deps(), finding(in), plan)
				return cognition.Values{"count": float64(n), "left": jsonOf(left)}, cognition.Then, nil
			},
		})
	}
	step(ReplaceID, "Replace words", 1425,
		"Makes the changes Plan replacing words worked out, as the run's principal: in each scene as it was read then, keeping everything else of its document, while people who have it open see it change. A scene written in meanwhile is left whole and said. Run again after it was cut short, it changes nothing twice.",
		`Replace words in the 60 scenes Plan replacing words found`, replaceWords)
	step(PutBackID, "Put words back", 1426,
		"Undoes Replace words, as the run's principal: puts back what was there in every place that still has what was put in, with the text around it as it was left. A place somebody rewrote since stays as they wrote it, and its scene is said.",
		`Put words back where Sela became Sella`, putBackWords)
}

// as reads a json pin into v; what does not fit leaves it empty.
func as(in cognition.Values, pin string, v any) {
	raw, err := json.Marshal(in[pin])
	if err == nil {
		_ = json.Unmarshal(raw, v)
	}
}

// jsonOf is a value as a graph's expressions read it.
func jsonOf(v any) any {
	raw, _ := json.Marshal(v)
	var out any
	_ = json.Unmarshal(raw, &out)
	if out == nil {
		return []any{}
	}
	return out
}
