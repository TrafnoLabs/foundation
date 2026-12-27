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

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
)

const (
	// UsesQuery is where a text still calls something what it was called
	// before it had its name (forge 81b-4).
	UsesQuery = "story.uses"
	// UseNameID is Use name in text.
	UseNameID = "manuscript.useName"
)

// mostUses is how many places in the text are shown at once.
const mostUses = 60

// UsesView is where a text calls an entry something its title is not.
type UsesView struct {
	Entry   string     `json:"entry"`
	Name    string     `json:"name"` // what it is called now
	Write   bool       `json:"write"`
	Words   string     `json:"words"`   // the words looked for
	Choices []Called   `json:"choices"` // all else it is called
	Uses    []Use      `json:"uses"`    // in the order they are read
	Total   int        `json:"total"`
	Settled []BookUses `json:"settled"` // those in settled books, which none is changed in
}

// Called is something an entry is also called.
type Called struct {
	Words    string `json:"words"`
	Nameless bool   `json:"nameless"` // what it was called for want of a name
}

// BookUses is how often a settled book has the words.
type BookUses struct {
	Title string `json:"title"`
	Count int    `json:"count"`
}

// Use is one place in the text.
type Use struct {
	Key     string    `json:"key"`
	Scene   *SceneRef `json:"scene"`
	Before  string    `json:"before"`
	Words   string    `json:"words"`
	After   string    `json:"after"`
	Becomes string    `json:"becomes"`

	block    prosemirror.TextBlock
	from, to int
}

// UsesView is where the text calls an entry by words, or when they are
// empty by the first of what it was called for want of a name; false when
// there is no such entry.
func (s *Story) UsesView(id, words string) (UsesView, bool) {
	i, ok := s.entry[id]
	if !ok {
		return UsesView{}, false
	}
	e := s.View.Entries[i]
	v := UsesView{Entry: id, Name: e.Title, Write: s.View.Write, Choices: []Called{}, Uses: []Use{}, Settled: []BookUses{}}
	for _, n := range e.Names {
		if n == e.Title {
			continue
		}
		v.Choices = append(v.Choices, Called{Words: n, Nameless: nameless(n)})
		if strings.EqualFold(n, strings.TrimSpace(words)) || v.Words == "" && words == "" && nameless(n) {
			v.Words = n
		}
	}
	if v.Words == "" || nameless(e.Title) {
		return v, true
	}
	counts := map[int]int{}
	for i, sc := range s.Scenes {
		if !s.isIn(i, id) {
			continue
		}
		raw, err := os.ReadFile(sc.file)
		if err != nil {
			continue
		}
		doc, err := prosemirror.Parse(raw)
		if err != nil {
			continue
		}
		for _, u := range s.usesIn(i, doc, e.Title, v.Words) {
			if s.Books[sc.Book].Settled {
				counts[sc.Book]++
				continue
			}
			if v.Total++; len(v.Uses) < mostUses {
				v.Uses = append(v.Uses, u)
			}
		}
	}
	for b, book := range s.Books {
		if counts[b] > 0 {
			v.Settled = append(v.Settled, BookUses{Title: book.Title, Count: counts[b]})
		}
	}
	return v, true
}

// usesIn are the places in a scene's document that have the words, and what each would
// be with the name in their place.
func (s *Story) usesIn(scene int, doc prosemirror.Node, name, words string) []Use {
	fields := strings.Fields(words)
	if len(fields) == 0 {
		return nil
	}
	for i, w := range fields {
		fields[i] = strings.NewReplacer("'", "['’]").Replace(regexp.QuoteMeta(w))
	}
	// The harbour may begin a sentence, and the Harbour Gate is another
	first := []rune(words)[0]
	if titles[strings.ToLower(strings.Fields(words)[0])] || nameless(words) {
		fields[0] = "[" + regexp.QuoteMeta(string(unicode.ToLower(first))) + regexp.QuoteMeta(string(unicode.ToUpper(first))) + "]" + regexp.QuoteMeta(strings.Fields(words)[0][len(string(first)):])
	}
	find, err := regexp.Compile(strings.Join(fields, `\s+`))
	if err != nil {
		return nil
	}
	var out []Use
	seen := map[string]int{}
	for _, block := range prosemirror.TextBlocks(doc) {
		line := block.Text
		for _, m := range find.FindAllStringIndex(line, -1) {
			if inWord(line, m[0], m[1]) {
				continue
			}
			u := Use{Scene: s.sceneRef(s.Scenes[scene].ID), Words: line[m[0]:m[1]], block: block, from: m[0], to: m[1]}
			u.Before, u.After, _ = strings.Cut(strings.ReplaceAll(around(line[:m[0]]+"\x00"+line[m[1]:], m[0], m[0]+1, 90), "\uFFFC", " "), "\x00")
			u.Becomes = inPlace(name, line[:m[0]], u.Words)
			key := hashOf(u.Before + "|" + u.Words + "|" + u.After)
			seen[key]++
			u.Key = s.Scenes[scene].ID + ":" + key + ":" + strconv.Itoa(seen[key])
			out = append(out, u)
		}
	}
	return out
}

// inWord says whether a piece of a line is a part of a longer word.
func inWord(line string, from, to int) bool {
	before, after := []rune(line[:from]), []rune(line[to:])
	joins := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' }
	return len(before) > 0 && joins(before[len(before)-1]) || len(after) > 0 && joins(after[0])
}

// inPlace is a name as it stands in a sentence: the Salt Stair, but The Salt
// Stair where a sentence begins.
func inPlace(name, before, words string) string {
	article, rest, has := strings.Cut(name, " ")
	if !has || !strings.EqualFold(article, "the") {
		return name
	}
	before = strings.TrimRight(before, " \t\"'“‘«(")
	if capital(words) && (before == "" || strings.ContainsAny(before[len(before)-1:], ".!?:") || strings.HasSuffix(before, "…") || strings.HasSuffix(before, "”")) {
		return "The " + rest
	}
	return "the " + rest
}

// useName puts an entry's name where one use is, in the scene as it is
// saved now, keeping everything else of its document.
func useName(args features.ServiceArgs, d Deps, page, entry, words, key string) error {
	s, err := storyOf(args, d, "", page, "")
	if err != nil {
		return err
	}
	if s == nil {
		return errors.New("there is no such scene of a story")
	}
	i, is := s.scene[page]
	at, has := s.entry[entry]
	if !is || !has {
		return errors.New("there is no such scene or entry of the story")
	}
	if s.Books[s.Scenes[i].Book].Settled {
		return fmt.Errorf("%s is settled, so nothing in it is changed from here", s.Books[s.Scenes[i].Book].Title)
	}
	raw, hash, _, err := d.Docs.Document(args, page, "write")
	if err != nil {
		return err
	}
	doc, err := prosemirror.Parse(raw)
	if err != nil {
		return err
	}
	uses := s.usesIn(i, doc, s.View.Entries[at].Title, words)
	n := slices.IndexFunc(uses, func(u Use) bool { return u.Key == key })
	if n < 0 {
		return errors.New("those words are not there any more")
	}
	doc, ok := prosemirror.ReplaceText(doc, uses[n].block, uses[n].from, uses[n].to, uses[n].Becomes)
	if !ok {
		return errors.New("those words cannot be changed from here")
	}
	next, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	if next, err = prosemirror.Envelope(next); err != nil {
		return err
	}
	_, err = d.Docs.Replace(args, page, next, hash)
	return err
}

func contributeUses(reg *extensions.Registry, deps func() Deps) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: UseNameID, Source: manuscript.AppID, Order: 1423}, Title: "Use name in text", Category: "Writing",
		Description: "Puts the name of a story bible's entry in one place of a scene that still calls it something else, such as the harbour, as the run's principal, who must be able to change the scene. The place is one the story.uses query gave, by its key; nothing else of the scene changes, and people who have it open see it change. Refused in a settled book, and while someone's typing there is not saved yet.",
		Example:     `Use name in text of the place Marrowmere, for "the harbour" where the author pressed Change`,
		Tags:        []string{"book", "scene", "name", "rename", "replace", "story bible"},
		Kinds:       []string{livenodes.KindAction, uinodes.KindHandler, cognition.KindFunction, cognition.KindAgent}, Effects: true, External: true,
		Sample: cognition.Values{"ok": true, "error": ""},
		Pins: cognition.Pins{In: []cognition.Pin{
			cognition.ExecPin(cognition.Then, "Then"),
			cognition.DataPin("page", "Page", "string", "The scene's page id"),
			cognition.DataPin("entry", "Entry", "string", "The entry whose name it is, by id"),
			cognition.DataPin("words", "Words", "string", "What the text calls it there"),
			cognition.DataPin("use", "Use", "string", "Which place, by its key in story.uses"),
		}, Out: []cognition.Pin{
			cognition.ExecPin(cognition.Then, "Then"),
			cognition.DataPin("ok", "OK", "bool", "Whether it was changed"),
			cognition.DataPin("error", "Error", "string", "Why not"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			str := func(pin string) string { s, _ := cognition.Get[string](in, pin); return s }
			if err := useName(x.ServiceArgs, deps(), str("page"), str("entry"), str("words"), str("use")); err != nil {
				return cognition.Values{"ok": false, "error": err.Error()}, cognition.Then, nil
			}
			return cognition.Values{"ok": true, "error": ""}, cognition.Then, nil
		},
	})
}
