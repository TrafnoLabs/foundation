package story

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
)

// checkCanon is how much of what settled books say a scene is read with, in
// characters, and mostListed how many facts a page of them shows.
const (
	checkCanon = 20_000
	mostListed = 200
)

// Kinds of a fact: what another book may do about it differs.
const (
	Always  = "always"  // so whenever it is
	ByThen  = "by_then" // so by then, and maybe not before
	FirstOf = "first"   // happens there for the first time
)

// FactKinds are the kinds as people read them.
var FactKinds = map[string]string{Always: "Always so", ByThen: "So by then", FirstOf: "First time"}

// What the author said of a fact; nothing for one that stands.
const (
	Struck = "struck" // not so: the narrator is wrong, or the reader was
	Untold = "untold" // of the past, and no other book will tell it
)

// CanonFact is something a settled book says, as a scene of another book is
// held to it (forge 81b-3).
type CanonFact struct {
	Ref   string `json:"ref"`
	Scene string `json:"scene"` // by id
	Fact  string `json:"fact"`  // by id, there
	Book  string `json:"book"`
	Title string `json:"title"`
	Later bool   `json:"later"` // it happens after the scene that is read
	Kind  string `json:"kind"`
	Says  string `json:"says"` // who says so, when it is not the book itself
	Past  bool   `json:"past"`
	Life  string `json:"life"` // whose, when it is of another life of somebody here
	Text  string `json:"text"`
	Quote string `json:"quote"`
}

// Said is a fact in the author's words, or else as it was noted.
func (f Fact) Said() string { return cmp.Or(f.Own, f.Fact) }

// about is who and what a fact is about: those a model named, and those the
// story bible has got since, by their names in it. What was noted of
// somebody before the author gave them another life is of the one who lives
// in that scene.
func (s *Story) about(scene int, f Fact) []string {
	key := s.Scenes[scene].ID + ":" + f.ID
	if out, has := s.abouts[key]; has {
		return out
	}
	out := []string{}
	others := s.otherLives(s.Scenes[scene].When)
	add := func(id string) {
		if slices.Contains(others, id) && !s.isIn(scene, id) {
			for _, l := range s.Lives(id) {
				if s.isIn(scene, l.ID) {
					id = l.ID
					break
				}
			}
		}
		if !s.proposed(id) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	for _, id := range f.About {
		add(id)
	}
	found, _ := s.finder.Find(Read(f.Said()), nil, others)
	for _, m := range found {
		add(m.Entry)
	}
	s.abouts[key] = out
	return out
}

func (s *Story) isIn(scene int, id string) bool {
	return slices.ContainsFunc(s.Scenes[scene].Who, func(w Present) bool { return w.Entry == id })
}

// settledFor says whether a scene is held to another's book, whatever comes
// first: a settled book is only ever held to itself and to others settled.
func (s *Story) settledFor(scene, other int) bool {
	return s.Scenes[scene].Book != s.Scenes[other].Book && s.Books[s.Scenes[other].Book].Settled
}

// binds says whether what another scene says counts against this one.
func (s *Story) binds(scene, other int) bool {
	a, b := s.Scenes[scene].Book, s.Scenes[other].Book
	return a == b || s.Books[b].Settled || !s.Books[a].Settled
}

// canon is what settled books say of those in a scene, of those they are
// tied to, of nobody, and of what the scene speaks of without a name, before
// it and after it, as much as there is room for.
func (s *Story) canon(i int, here map[string]bool, tied []string) []CanonFact {
	lives := map[string]string{} // another life of somebody here, by entry
	for id := range here {
		for _, l := range s.Lives(id) {
			if !here[l.ID] {
				lives[l.ID] = l.Title
			}
		}
	}
	type ranked struct {
		CanonFact
		rank, when, at int
	}
	var all []ranked
	text := tellingWords(plain(s.Scenes[i].file))
	for j, o := range s.Scenes {
		if o.Check == nil || !s.settledFor(i, j) {
			continue
		}
		for at, f := range o.Check.Facts {
			if f.State == Struck || f.ID == "" || s.speaksOfOff(f) {
				continue
			}
			c := CanonFact{Scene: o.ID, Fact: f.ID, Book: s.Books[o.Book].Title, Title: o.Title, Later: o.When > s.Scenes[i].When, Kind: f.Kind, Says: f.Says, Past: f.Past, Text: f.Said(), Quote: f.Quote}
			rank := 9
			who := s.about(j, f)
			for _, id := range who {
				switch {
				case here[id]:
					rank = min(rank, map[string]int{Always: 0, FirstOf: 1, ByThen: 2}[f.Kind])
				case lives[id] != "" && f.Kind == Always:
					if rank > 3 {
						rank, c.Life = 3, lives[id]
					}
				case slices.Contains(tied, id) && lives[id] == "":
					rank = min(rank, 4)
				}
			}
			if rank < 3 {
				c.Life = ""
			}
			if len(who) == 0 {
				rank = 5 // of the world, or a day
			}
			if rank == 9 && speakOfTheSame(text, tellingWords(f.Said()+" "+f.Quote)) {
				rank = 6 // the bell of the chapel, in a scene that does not name the town
			}
			if rank < 9 {
				all = append(all, ranked{c, rank, o.When, at})
			}
		}
	}
	slices.SortStableFunc(all, func(a, b ranked) int { return cmp.Compare(a.rank, b.rank) })
	room := checkCanon
	for n, f := range all {
		if room -= len(f.Text) + len(f.Quote) + len(f.Title) + 40; room < 0 {
			all = all[:n]
			break
		}
	}
	slices.SortFunc(all, func(a, b ranked) int { return cmp.Or(cmp.Compare(a.when, b.when), cmp.Compare(a.at, b.at)) })
	out := make([]CanonFact, 0, len(all))
	for n, f := range all {
		f.Ref = fmt.Sprintf("C%d", n+1)
		out = append(out, f.CanonFact)
	}
	return out
}

// common are longer words that say nothing of what a text is about.
var common = wordSet(`about above after again against alone along also although always another anything around away back because been before began behind being below between both brought came cannot come could does done down each else even ever every everybody everything face find first found from gave give goes gone good hand hands have head heard held here herself himself into itself just kept knew know last later left less like little long looked made make many might more most much must myself never next nobody none nothing once only onto open other over people perhaps put quite rather room said same says scene seen shall should since some somebody something still stood such take taken than that their them then there these they thing things think this those though thought three through time told took toward turned under until upon very want wants well went were what when where whether which while whole whom whose will with within without word words would year years your`)

func wordSet(s string) map[string]bool {
	set := map[string]bool{}
	for _, w := range strings.Fields(s) {
		set[w] = true
	}
	return set
}

// tellingWords are the words of a text that say what it is about, a plural
// as its singular.
func tellingWords(text string) map[string]bool {
	set := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if w = strings.TrimSuffix(w, "s"); utf8.RuneCountInString(w) > 3 && !common[w] && !common[w+"s"] {
			set[w] = true
		}
	}
	return set
}

// speakOfTheSame says whether a fact has two telling words in common with a
// scene, which may speak of a thing without naming whose it is.
func speakOfTheSame(scene, fact map[string]bool) bool {
	n := 0
	for w := range fact {
		if scene[w] {
			n++
		}
	}
	return n > 1
}

// toRead are the scenes a check of a page reads: those of the story's other
// settled books first, for what they say, when a whole book is checked by
// somebody who may write in the story; then the page's own. first is how
// many there are of the others.
func (s *Story) toRead(page string) (list []int, first int) {
	book := slices.IndexFunc(s.Books, func(b Book) bool { return b.ID == page })
	if book >= 0 && s.View.Write {
		for n, b := range s.Books {
			if n != book && b.Settled {
				list = append(list, s.toCheck(b.ID)...)
			}
		}
	}
	return append(list, s.toCheck(page)...), len(list)
}

// noted says whether what a scene says is known as its text is now, and of
// everybody now found in it.
func (s *Story) noted(i int) bool {
	sc := s.Scenes[i]
	return sc.Check != nil && sc.Check.Given != nil && sc.Check.Text == hashOf(cut(plain(sc.file), checkText)) && !slices.ContainsFunc(sc.Who, func(w Present) bool {
		return s.typeOf(w.Entry) == "character" && !slices.Contains(sc.Check.Given, w.Entry)
	})
}

// fact is one a scene's last check noted.
func (s *Story) fact(scene, id string) (Fact, bool) {
	at, is := s.scene[scene]
	if !is || s.Scenes[at].Check == nil {
		return Fact{}, false
	}
	list := s.Scenes[at].Check.Facts
	n := slices.IndexFunc(list, func(f Fact) bool { return f.ID == id })
	if n < 0 {
		return Fact{}, false
	}
	return list[n], true
}

// keepFacts are a new reading's facts with what the author said of the old
// ones: one struck out or put in their own words stays as they left it
// while its words are there, and no other is taken from the same words.
func keepFacts(old, read []Fact, text string) []Fact {
	out := []Fact{}
	for _, f := range old {
		if (f.State != "" || f.Own != "") && inText(text, f.Quote) != "" {
			out = append(out, f)
		}
	}
	settled := len(out)
	for _, f := range read {
		q := strings.ToLower(f.Quote)
		same := func(o Fact) bool { return o.ID == f.ID }
		overlaps := func(o Fact) bool {
			p := strings.ToLower(o.Quote)
			return strings.Contains(p, q) || strings.Contains(q, p)
		}
		if len(out)-settled < maxFacts && !slices.ContainsFunc(out, same) && !slices.ContainsFunc(out[:settled], overlaps) {
			out = append(out, f)
		}
	}
	return out
}

// reborn says whether somebody's life has an end the author knows of, after
// which they live on as another.
func (s *Story) reborn(id string) bool {
	return slices.ContainsFunc(s.View.Links, func(l chronicleservice.LinkView) bool {
		return l.Kind == chronicle.LinkReborn && l.From == id && !s.proposed(l.To)
	})
}

// staysDead says that no rule of this world has anybody come back.
func (s *Story) staysDead() bool {
	for _, e := range s.View.Entries {
		if e.Type == chronicle.TypeWorldRule && !e.Proposed && slices.ContainsFunc(s.fields(e.ID), func(v string) bool { return v == "some_come_back" || v == "all_come_back" }) {
			return false
		}
	}
	return true
}

// deaths are those who die in one book and are alive later in a settled
// one: seen without a model, since no scene before the death says so.
func (s *Story) deaths(add func(n Notice, key string, who ...string)) {
	asked := map[string]bool{}
	for i, sc := range s.Scenes {
		if sc.Check == nil {
			continue
		}
		for _, id := range sc.Check.Dies {
			if s.proposed(id) || s.reborn(id) || asked[id] {
				continue
			}
			alive, book := -1, map[int]bool{}
			for j, o := range s.Scenes {
				if o.Check == nil || o.When <= sc.When || !s.settledFor(i, j) || !slices.Contains(o.Check.Alive, id) && !slices.Contains(o.Check.Dies, id) {
					continue
				}
				if book[o.Book] = true; alive < 0 || o.When < s.Scenes[alive].When {
					alive = j
				}
			}
			if alive < 0 {
				continue
			}
			asked[id] = true
			name, at := s.ref(id).Title, s.sceneRef(s.Scenes[alive].ID)
			n := Notice{Kind: "death", In: s.sceneRef(sc.ID), At: at, Severity: Plain, Says: []string{},
				Message: fmt.Sprintf("%s dies here, and is alive later, in “%s”", name, at.Label)}
			if !s.staysDead() {
				n.Severity = Question
				n.Message += fmt.Sprintf(". A later life, or a slip? If it is a later life, open %s and add another life, reborn from this one", name)
			}
			for j, o := range s.Scenes { // what the settled book says of them that bears on it
				if o.Check == nil || !book[o.Book] {
					continue
				}
				for _, f := range o.Check.Facts {
					if f.ID != "" && f.State != Struck && f.Past && len(n.Says) < 3 && slices.Contains(s.about(j, f), id) {
						n.Says = append(n.Says, said(f)+" ("+s.sceneRef(s.Scenes[j].ID).Label+")")
					}
				}
			}
			add(n, id+"-"+sc.ID, id)
		}
	}
}

// said is a fact with who says so, when it is only said.
func said(f Fact) string {
	if f.Says != "" {
		return f.Says + " says: " + f.Said()
	}
	return f.Said()
}

// CanonView is what the settled books of a story say.
type CanonView struct {
	Project string      `json:"project"`
	Story   string      `json:"story"`
	Write   bool        `json:"write"`
	Books   []CanonBook `json:"books"` // as things happen
	Facts   []FactView  `json:"facts"` // as things happen, the first of those asked for
	Total   int         `json:"total"` // how many were asked for
	Who     []Ref       `json:"who"`   // whom there are facts about
	// Ends is how many things of the past no other book has shown
	Ends int `json:"ends"`
	// Before says that a book of the story happens before a settled one
	Before bool `json:"before"`
}

// CanonBook is a book of the story, and how much of it was read.
type CanonBook struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Settled bool   `json:"settled"`
	Years   string `json:"years"`  // when it is set
	Scenes  int    `json:"scenes"` // with a text
	Read    int    `json:"read"`   // as they are now
	Facts   int    `json:"facts"`
}

// FactView is a fact with what it names.
type FactView struct {
	Key string `json:"key"`
	ID  string `json:"id"`
	// Fact is as the author put it, or else as it was noted
	Fact  string    `json:"fact"`
	Mine  bool      `json:"mine"` // the author put it so
	Quote string    `json:"quote"`
	Kind  string    `json:"kind"`
	Label string    `json:"label"`
	Says  string    `json:"says"`
	Past  bool      `json:"past"`
	State string    `json:"state"`
	In    SceneRef  `json:"in"`
	Book  string    `json:"book"`
	About []Ref     `json:"about"`
	Shown *SceneRef `json:"shown"` // the scene of another book that shows it
}

// CanonArgs is which facts to give: those that stand, unless show is struck
// or ends (things of the past no other book has shown).
type CanonArgs struct{ Show, Who, Find string }

// CanonView is what the settled books say, those facts asked for.
func (s *Story) CanonView(a CanonArgs) CanonView {
	v := CanonView{Project: s.Project, Story: s.Title, Write: s.View.Write, Books: []CanonBook{}, Facts: []FactView{}, Who: []Ref{}}
	shown := map[string]string{} // by scene and fact, where
	for _, sc := range s.Scenes {
		if sc.Check != nil {
			for _, key := range sc.Check.Shows {
				if shown[key] == "" {
					shown[key] = sc.ID
				}
			}
		}
	}
	books := map[int]int{}            // which of v.Books a book is
	told := make([]int, len(s.Books)) // the books as things happen
	for n := range told {
		told[n] = n
	}
	slices.SortStableFunc(told, func(a, b int) int { return cmp.Compare(s.Books[a].Number, s.Books[b].Number) })
	first, open := map[int]bool{}, false // settled books another happens before
	for _, n := range told {
		b := s.Books[n]
		books[n] = len(v.Books)
		v.Books = append(v.Books, CanonBook{ID: b.ID, Title: b.Title, Settled: b.Settled, Years: b.Years})
		first[n] = b.Settled && open
		v.Before, open = v.Before || first[n], open || !b.Settled
	}
	order := make([]int, len(s.Scenes))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int { return s.Scenes[a].When - s.Scenes[b].When })
	who, find := map[string]bool{}, strings.ToLower(strings.TrimSpace(a.Find))
	for _, i := range order {
		sc := s.Scenes[i]
		b := &v.Books[books[sc.Book]]
		if !b.Settled {
			continue
		}
		if len(sc.text.words) > 0 || sc.text.plain != "" {
			b.Scenes++
			if s.noted(i) {
				b.Read++
			}
		}
		if sc.Check == nil {
			continue
		}
		for _, f := range sc.Check.Facts {
			if f.ID == "" {
				continue
			}
			at := shown[sc.ID+":"+f.ID]
			end := f.Past && f.State == "" && at == "" && first[sc.Book]
			if f.State != Struck {
				b.Facts++
			}
			if end {
				v.Ends++
			}
			about := s.about(i, f)
			if f.State != Struck {
				for _, id := range about {
					if !who[id] {
						who[id] = true
						v.Who = append(v.Who, s.ref(id))
					}
				}
			}
			switch a.Show {
			case Struck:
				if f.State != Struck {
					continue
				}
			case "ends":
				if !end {
					continue
				}
			default:
				if f.State == Struck {
					continue
				}
			}
			if a.Who != "" && !slices.Contains(about, a.Who) || find != "" && !strings.Contains(strings.ToLower(f.Said()+"\n"+f.Quote), find) {
				continue
			}
			if v.Total++; v.Total > mostListed {
				continue
			}
			x := FactView{Key: sc.ID + "_" + f.ID, ID: f.ID, Fact: f.Said(), Mine: f.Own != "", Quote: f.Quote, Kind: f.Kind, Label: FactKinds[f.Kind], Says: f.Says, Past: f.Past, State: f.State,
				In: *s.sceneRef(sc.ID), Book: b.ID, About: []Ref{}, Shown: s.sceneRef(at)}
			for _, id := range about {
				x.About = append(x.About, s.ref(id))
			}
			v.Facts = append(v.Facts, x)
		}
	}
	slices.SortFunc(v.Who, func(a, b Ref) int { return strings.Compare(a.Title, b.Title) })
	return v
}
