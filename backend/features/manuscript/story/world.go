package story

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features/chronicle"
)

// placeNouns are what a place without a name is called (forge 81b-4).
const placeNouns = `abbey|academy|alehouse|barracks|bay|beach|bridge|camp|capital|castle|cathedral|cave|cemetery|chapel|church|citadel|city|cliffs|convent|cove|creek|desert|docks|dockyard|empire|estate|farm|fields|forest|fort|fortress|gaol|garrison|gatehouse|glen|graveyard|guildhall|hamlet|harbour|harbor|headland|hills|hospital|inn|island|islands|isle|isles|jail|keep|kingdom|lagoon|lake|library|lighthouse|manor|market|marsh|marshes|mill|mine|mines|monastery|moor|moors|mountain|mountains|observatory|orphanage|palace|peninsula|plantation|port|priory|prison|province|quarry|quay|quayside|realm|reef|ridge|river|ruins|sanctuary|school|settlement|shipyard|shrine|shipyards|stronghold|swamp|tavern|temple|theatre|tower|town|university|valley|village|vineyard|volcano|wharf|woods|workhouse`

// theHarbour finds a place that a text speaks of without its name: the
// harbour, the old harbour, her uncle's town.
var theHarbour = regexp.MustCompile(`\b([Tt]he|[Hh]er|[Hh]is|[Tt]heir|[Oo]ur|[Mm]y)\s+(?:(\p{Ll}[\p{L}-]*(?:['’]s?)?)\s+)?(` + placeNouns + `)\b`)

// namedAfter is what follows a place that has its name: the river Tam, the
// town of Marrow.
var namedAfter = regexp.MustCompile(`^\s+(?:of\s+)?(?:[Tt]he\s+)?\p{Lu}`)

// spot is one mention of a place without a name.
type spot struct {
	key   string // which place: its noun, or whose it is with its noun
	form  string // as the text calls it, in small letters
	quote string
}

func spots(plain string) []spot {
	var out []spot
	for _, line := range strings.Split(plain, "\n") {
		for _, m := range theHarbour.FindAllStringSubmatchIndex(line, -1) {
			after := line[m[1]:]
			if strings.HasPrefix(after, "'") || strings.HasPrefix(after, "’") || strings.HasPrefix(after, "-") {
				if !strings.HasPrefix(after[1:], "s") && !strings.HasPrefix(after, "’s") {
					continue
				}
			}
			noun := line[m[6]:m[7]]
			if namedAfter.MatchString(after) && (strings.HasPrefix(strings.TrimSpace(after), "of ") || slices.Contains([]string{"river", "lake", "castle", "port", "isle"}, noun)) {
				continue
			}
			key, form := noun, strings.ToLower(strings.Join(strings.Fields(strings.ReplaceAll(line[m[0]:m[1]], "’", "'")), " "))
			if m[4] >= 0 {
				if of := strings.ReplaceAll(line[m[4]:m[5]], "’", "'"); strings.Contains(of, "'") {
					key = of + " " + noun // her uncle's town is not the town
				}
			}
			out = append(out, spot{key: key, form: form, quote: around(line, m[0], m[1], 90)})
		}
	}
	return out
}

// around is a piece of a line with about most bytes on each side, from a
// word to a word.
func around(line string, from, to, most int) string {
	a, b := max(0, from-most), min(len(line), to+most)
	for a > 0 && a < from && line[a-1] != ' ' {
		a++
	}
	for b < len(line) && b > to && line[b] != ' ' {
		b--
	}
	for a < from && !utf8.RuneStart(line[a]) {
		a++
	}
	for b > to && b < len(line) && !utf8.RuneStart(line[b]) {
		b--
	}
	s := strings.TrimSpace(line[a:b])
	if a > 0 {
		s = "… " + s
	}
	if b < len(line) {
		s += " …"
	}
	return s
}

// nameless says whether an entry is only called what it is: the harbour,
// her uncle. A script without capitals never says.
func nameless(title string) bool {
	if unspaced(title) {
		return false
	}
	words, cased := split(title), false
	for i, w := range words {
		if i == 0 && len(words) > 1 && slices.Contains([]string{"the", "a", "an", "her", "his", "their", "our", "my"}, w.lower) {
			continue
		}
		if capital(w.text) || strings.ContainsFunc(w.text, unicode.IsDigit) {
			return false
		}
		cased = cased || strings.ToUpper(w.text) != w.text
	}
	return cased
}

// WorldQuery is what of a story's world has no name yet (forge 81b-4).
const WorldQuery = "story.world"

// mostUnnamed is how many places without a name are listed.
const mostUnnamed = 40

// WorldView is what a story's world still lacks a name for.
type WorldView struct {
	Project  string         `json:"project"`
	Story    string         `json:"story"`
	Write    bool           `json:"write"`
	Places   bool           `json:"places"`   // the bible has places at all
	Nameless []NamelessView `json:"nameless"` // entries only called what they are
	Unnamed  []Unnamed      `json:"unnamed"`  // places only the text has
	Left     int            `json:"left"`     // how many more there was no room for
	Aside    []Aside        `json:"aside"`    // those the author wants no name for
	Known    []Ref          `json:"known"`    // the places there are, one of which it may be
}

// NamelessView is an entry without a name.
type NamelessView struct {
	Ref
	Summary string `json:"summary"`
	Scenes  int    `json:"scenes"`
}

// Unnamed is a place the text speaks of that the story bible does not have.
type Unnamed struct {
	Key    string    `json:"key"` // for manuscript.book.notice
	Book   string    `json:"book"`
	Name   string    `json:"name"`  // as the text calls it most often
	Forms  []string  `json:"forms"` // all it is called
	Also   string    `json:"also"`  // those but the first, with commas between
	Count  int       `json:"count"`
	Scenes int       `json:"scenes"`
	First  *SceneRef `json:"first"`
	Quotes []Quote   `json:"quotes"` // the first few
}

// Aside is a place that is to stay without a name.
type Aside struct {
	Key  string `json:"key"`
	Book string `json:"book"`
	Name string `json:"name"`
}

// Quote is words of a scene.
type Quote struct {
	Key   string    `json:"key"`
	Text  string    `json:"text"`
	Scene *SceneRef `json:"scene"`
}

// WorldView is what has no name yet, what is spoken of most often first.
func (s *Story) WorldView() WorldView {
	v := WorldView{Project: s.Project, Story: s.Title, Write: s.View.Write, Nameless: []NamelessView{}, Unnamed: []Unnamed{}, Aside: []Aside{}, Known: []Ref{}}
	for _, t := range s.View.Types {
		v.Places = v.Places || t.ID == "place"
	}
	scenes, called := map[string]int{}, map[string]bool{}
	for _, sc := range s.Scenes {
		for _, w := range sc.Who {
			scenes[w.Entry]++
		}
	}
	for _, e := range s.View.Entries {
		for _, n := range e.Names {
			called[strings.ToLower(n)] = true
		}
		if e.Proposed || !chronicle.Met(e.Type) {
			continue
		}
		if nameless(e.Title) {
			v.Nameless = append(v.Nameless, NamelessView{Ref: s.ref(e.ID), Summary: e.Summary, Scenes: scenes[e.ID]})
		}
		if e.Type == "place" {
			v.Known = append(v.Known, s.ref(e.ID))
		}
	}
	slices.SortStableFunc(v.Nameless, func(a, b NamelessView) int { return b.Scenes - a.Scenes })

	type group struct {
		Unnamed
		forms map[string]int
		last  int
	}
	groups := map[string]*group{}
	var order []*group
	for i, sc := range s.Scenes {
		for _, p := range sc.text.spots {
			g := groups[p.key]
			if g == nil {
				g = &group{Unnamed: Unnamed{Key: "place:" + p.key, Book: s.Books[sc.Book].ID, First: s.sceneRef(sc.ID), Quotes: []Quote{}}, forms: map[string]int{}, last: -1}
				groups[p.key] = g
				order = append(order, g)
			}
			g.Count++
			g.forms[p.form]++
			if g.last != i {
				g.last = i
				g.Scenes++
				if len(g.Quotes) < 3 {
					g.Quotes = append(g.Quotes, Quote{Key: g.Key + ":" + sc.ID, Text: p.quote, Scene: s.sceneRef(sc.ID)})
				}
			}
		}
	}
	slices.SortStableFunc(order, func(a, b *group) int { return cmp.Or(b.Scenes-a.Scenes, b.Count-a.Count) })
	for _, g := range order {
		known := false
		for f := range g.forms {
			g.Forms = append(g.Forms, f)
			known = known || called[f]
		}
		if known {
			continue
		}
		slices.SortFunc(g.Forms, func(a, b string) int { return cmp.Or(g.forms[b]-g.forms[a], len(a)-len(b), strings.Compare(a, b)) })
		g.Name, g.Also = g.Forms[0], strings.Join(g.Forms[1:], ", ")
		if i := slices.IndexFunc(s.Books, func(b Book) bool { return slices.Contains(b.Notices, g.Key) }); i >= 0 {
			v.Aside = append(v.Aside, Aside{Key: g.Key, Book: s.Books[i].ID, Name: g.Name})
			continue
		}
		if len(v.Unnamed) == mostUnnamed {
			v.Left++
			continue
		}
		v.Unnamed = append(v.Unnamed, g.Unnamed)
	}
	return v
}
