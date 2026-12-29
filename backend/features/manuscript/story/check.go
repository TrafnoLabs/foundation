package story

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/text"
)

// What a scene is checked with, at most, in characters.
const (
	checkText    = 60_000 // of the scene itself
	checkBible   = 24_000 // of the entries that matter to it
	checkBefore  = 20_000 // of what was noted of the scenes before it
	checkEntry   = 1_800  // of one entry
	checkSociety = 4_000  // of a society's, which has more to be held to
	otherSociety = 700    // of one that nobody in the scene is of
	otherRoom    = 7_000  // of all of those
	recent       = 8      // scenes just before it, noted whoever is in them
)

// Check is what a check of a scene left on its section (forge 81b-2): what
// later scenes are held to, and what it found.
type Check struct {
	Hash string `json:"hash"` // of all it was checked with
	Text string `json:"text"` // the hash of its own text, which the notes are of
	// Happens and Facts are the notes later scenes are checked with
	Happens string   `json:"happens"`
	Facts   []Fact   `json:"facts"`
	Dies    []string `json:"dies"`  // who dies in it, by entry
	Alive   []string `json:"alive"` // who is there in person, by entry
	// Shows are facts of settled books' past that it tells as they happen,
	// each a scene and a fact there (forge 81b-3)
	Shows []string `json:"shows"`
	Given []string `json:"given"` // the entries it was read with as in it
	// Findings are the last check's, and those the author said are meant
	Findings []Finding `json:"findings"`
	Skipped  []string  `json:"skipped"` // checks of their own that failed
}

// Fact is something another scene has to agree with, and where it is said.
type Fact struct {
	ID    string   `json:"id"`
	Fact  string   `json:"fact"`
	Quote string   `json:"quote"`
	About []string `json:"about"` // by entry
	Kind  string   `json:"kind"`  // always, by_then or first
	Says  string   `json:"says"`  // who says so, when only somebody in the story does
	Past  bool     `json:"past"`  // it tells of a time before its book
	State string   `json:"state"` // empty, struck or untold: the author's
	Own   string   `json:"own"`   // the author's words for it, in place of Fact
}

// Finding is a contradiction, or a question whether something is one.
type Finding struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"` // of Kinds, or the id of a check graph of its own
	Quote    string `json:"quote"`
	Entry    string `json:"entry"` // the entry it disagrees with, if one
	Scene    string `json:"scene"` // the scene it disagrees with, if one
	Other    string `json:"other"` // the words there
	Message  string `json:"message"`
	Severity string `json:"severity"` // error, warning or question
	State    string `json:"state"`    // open or meant
	// Dead and Now are who seems to be back, and as whom, of a rebirth
	Dead string `json:"dead"`
	Now  string `json:"now"`
	// Fact is which of the other scene's facts it disagrees with. Of a scene
	// in another book nothing but this is kept, no word of it: whoever may
	// read this scene may not be let read that book
	Fact string `json:"fact"`
}

// Severities of a finding.
const (
	Plain    = "error"
	Likely   = "warning"
	Question = "question"
)

// States of a finding. Fixed is never kept: it is an open one whose words
// are gone from the scene.
const (
	Open  = "open"
	Meant = "meant"
	Fixed = "fixed"
)

// KindRebirth is somebody dead who seems to be there again.
const KindRebirth = "rebirth"

// Kinds are what a check looks for, by id, as people read them.
var Kinds = map[string]string{
	"traits": "Looks and age", "knowledge": "Who knows what", "timeline": "Time", "magic": "Magic", "absent": "Dead or elsewhere",
	"names": "Names", "tech": "Technology", "world": "Rules of the world", KindRebirth: "Back from the dead?", "society": "Customs",
	"history": "History", "other": "Contradiction",
}

// CheckInput is one scene with all it is held to: the bible's entries that
// matter there, how they stand to each other at that point, the rules of
// the world, and what was noted of the scenes that happen before.
type CheckInput struct {
	Title string `json:"title"`
	Book  string `json:"book"`
	When  string `json:"when"`  // in the author's words
	Years string `json:"years"` // the book's, in the author's words
	Text  string `json:"text"`
	// Entries are who and what is in it, then those they are tied to
	Entries []CheckEntry `json:"entries"`
	Ties    []string     `json:"ties"`
	Rules   []CheckEntry `json:"rules"`
	// Societies are those nobody in it is of, whose ways are not theirs
	Societies []CheckEntry `json:"societies"`
	// StayDead: no rule of this world says that anybody comes back
	StayDead bool        `json:"stayDead"`
	Dead     []CheckDead `json:"dead"`
	Before   []CheckNote `json:"before"` // as things happen, the latest last
	Canon    []CanonFact `json:"canon"`  // what settled books say, before and after
	Checks   []string    `json:"checks"` // what to look for, besides
	// Map is how long it takes between the places of the scene, by the
	// author's map; left out without one, so it changes no scene's hash
	Map []string `json:"map,omitempty"`
	// Meant are quotes the author said are meant; not part of the hash
	Meant []string `json:"meant"`
}

// CheckEntry is an entry as a check reads it, under a short name of its
// own there.
type CheckEntry struct {
	Ref   string `json:"ref"`
	ID    string `json:"id"`
	Title string `json:"title"`
	Kind  string `json:"kind"`
	Here  bool   `json:"here"` // in the scene, not only tied to somebody in it
	// Perhaps says why somebody not named may be meant
	Perhaps string `json:"perhaps"`
	Text    string `json:"text"`
}

// CheckDead is somebody who died before the scene.
type CheckDead struct {
	Ref   string `json:"ref"` // of the entries'
	ID    string `json:"id"`
	Title string `json:"title"`
	Scene string `json:"scene"` // where
	Now   string `json:"now"`   // who they were reborn as by then, if anybody
}

// CheckNote is what was noted of an earlier scene.
type CheckNote struct {
	Ref     string     `json:"ref"`
	ID      string     `json:"id"`
	Title   string     `json:"title"`
	Book    string     `json:"book"` // when it is another
	When    string     `json:"when"`
	Happens string     `json:"happens"`
	Facts   []NoteFact `json:"facts"`
}

// NoteFact is a fact under a short name of its own.
type NoteFact struct {
	Ref   string `json:"ref"`
	ID    string `json:"id"`
	Fact  string `json:"fact"`
	Quote string `json:"quote"`
}

// rules are the kinds of entry that hold everywhere in a story's world.
var rules = []string{chronicle.TypeWorldRule, "magicRule", "physicalRule"}

func isRule(entryType string) bool { return slices.Contains(rules, entryType) }

const typeSociety = "society"

// toCheck are a page's scenes with a text, those under it too, in the order
// things happen: a scene is checked with what was noted of those before it.
func (s *Story) toCheck(page string) []int {
	under := map[string]bool{page: true}
	var out []int
	for i, sc := range s.Scenes {
		if s.Books[sc.Book].ID != page && !under[sc.ID] && !under[sc.Parent] {
			continue
		}
		under[sc.ID] = true
		if len(sc.text.words) > 0 || sc.text.plain != "" {
			out = append(out, i)
		}
	}
	slices.SortFunc(out, func(a, b int) int { return s.Scenes[a].When - s.Scenes[b].When })
	return out
}

// CheckInput is what a scene is checked with, looking for checks besides
// what every story is held to.
func (s *Story) CheckInput(i int, checks []string) CheckInput {
	sc := s.Scenes[i]
	in := CheckInput{Title: sc.Title, When: sc.StoryTime, Text: cut(plain(sc.file), checkText), Entries: []CheckEntry{}, Ties: []string{}, Rules: []CheckEntry{},
		Societies: []CheckEntry{}, StayDead: true, Dead: []CheckDead{}, Checks: checks, Meant: []string{}, Years: s.Books[sc.Book].Years}
	if len(s.Books) > 1 {
		in.Book = s.Books[sc.Book].Title
	}
	if in.Checks == nil {
		in.Checks = []string{}
	}
	if sc.Check != nil {
		for _, f := range sc.Check.Findings {
			if f.State == Meant {
				in.Meant = append(in.Meant, f.Quote)
			}
		}
	}

	// Who is in it, then whoever those are tied to there, one step away
	var order []string
	added := map[string]bool{}
	add := func(id string) {
		if at, is := s.entry[id]; is && !added[id] && !s.View.Entries[at].Proposed && !isRule(s.View.Entries[at].Type) {
			added[id] = true
			order = append(order, id)
		}
	}
	for _, w := range sc.Who {
		add(w.Entry)
	}
	here := map[string]bool{}
	for _, id := range order {
		here[id] = true
	}
	perhaps := s.perhaps(i)
	for _, p := range perhaps {
		add(p.id)
	}
	for _, l := range s.View.Links {
		if !here[l.From] && !here[l.To] || !s.Stands(l, sc.ID) || s.proposed(l.From) || s.proposed(l.To) {
			continue
		}
		in.Ties = append(in.Ties, s.tieLine(l))
		add(l.From)
		add(l.To)
	}
	refs := s.fieldRefs()
	for _, r := range refs {
		if here[r.from] {
			add(r.to)
		}
		if here[r.to] && s.typeOf(r.from) == typeSociety { // whose place it is
			add(r.from)
		}
	}
	for _, r := range refs { // a class or clan is of a larger society
		if added[r.from] && s.typeOf(r.from) == typeSociety && s.typeOf(r.to) == typeSociety {
			add(r.to)
		}
	}
	dead := s.dead(i)
	for _, d := range dead {
		add(d.ID)
	}
	room, ref := checkBible, map[string]string{}
	for _, id := range order {
		e := s.checkEntry(id, here[id], checkEntry)
		if room -= len(e.Text); room < 0 && !here[id] {
			break
		}
		e.Ref = fmt.Sprintf("E%d", len(in.Entries)+1)
		ref[id] = e.Ref
		if at := slices.IndexFunc(perhaps, func(p maybe) bool { return p.id == id }); at >= 0 && !here[id] {
			e.Perhaps = perhaps[at].why
		}
		in.Entries = append(in.Entries, e)
	}
	for _, d := range dead {
		if d.Ref = ref[d.ID]; d.Ref != "" {
			in.Dead = append(in.Dead, d)
		}
	}
	room = otherRoom
	for _, e := range s.View.Entries {
		if e.Proposed {
			continue
		}
		switch {
		case isRule(e.Type):
			x := s.checkEntry(e.ID, false, checkEntry)
			x.Ref = fmt.Sprintf("R%d", len(in.Rules)+1)
			in.Rules = append(in.Rules, x)
			if e.Type == chronicle.TypeWorldRule && slices.ContainsFunc(s.fields(e.ID), func(v string) bool { return v == "some_come_back" || v == "all_come_back" }) {
				in.StayDead = false
			}
		case e.Type == typeSociety && ref[e.ID] == "":
			x := s.checkEntry(e.ID, false, otherSociety)
			if room -= len(x.Text); room < 0 {
				continue
			}
			x.Ref = fmt.Sprintf("O%d", len(in.Societies)+1)
			in.Societies = append(in.Societies, x)
		}
	}
	in.Before = s.before(i, dead)
	in.Canon = s.canon(i, here, order)
	in.Map = s.mapped(i, order)
	return in
}

// maybe is somebody who may be meant in a scene that does not name them.
type maybe struct{ id, why string }

// perhaps are those a scene may be about without their name: whoever was in
// the scene read just before one that names no person, for “she” is one of
// them; and those with a name much like one it writes, for a slip of the pen
// is found only beside the name.
func (s *Story) perhaps(i int) []maybe {
	sc := s.Scenes[i]
	var out []maybe
	person := func(w Present) bool { return s.typeOf(w.Entry) == "character" }
	if !slices.ContainsFunc(sc.Who, person) {
		for j := i - 1; j >= 0 && s.Scenes[j].Book == sc.Book; j-- {
			if !slices.ContainsFunc(s.Scenes[j].Who, person) {
				continue
			}
			for _, w := range s.Scenes[j].Who {
				if person(w) {
					out = append(out, maybe{w.Entry, "not named here, but in the scene before"})
				}
			}
			break
		}
	}
	written := map[string]bool{}
	for _, w := range sc.text.words {
		if len(w.text) >= 4 && w.text != w.lower && !s.finder.texts[w.lower] {
			written[w.text] = true
		}
	}
	for _, e := range s.View.Entries {
		if e.Proposed || !chronicle.Met(e.Type) || slices.ContainsFunc(sc.Who, func(w Present) bool { return w.Entry == e.ID }) || slices.ContainsFunc(out, func(m maybe) bool { return m.id == e.ID }) {
			continue
		}
		if like := s.like(e.Names, written); like != "" {
			out = append(out, maybe{e.ID, "not named here, but “" + like + "” is much like it"})
		}
	}
	return out
}

// like is a word written that is much like a part of a name and is not one.
func (s *Story) like(names []string, written map[string]bool) string {
	found := ""
	for _, name := range names {
		for _, part := range strings.Fields(name) {
			if written[part] || len(part) < 4 {
				continue
			}
			for w := range written {
				if w[0] == part[0] && len(w)-len(part) <= 2 && len(part)-len(w) <= 2 && (strings.HasPrefix(w, part[:4]) || len(text.SimilarNames([]string{part, w})) > 0) && (found == "" || w < found) {
					found = w
				}
			}
		}
	}
	return found
}

// Hash is of all a scene is checked with but what the author said is meant:
// while it is as it was, there is nothing new to find.
func (in CheckInput) Hash() string {
	in.Meant = nil
	raw, _ := json.Marshal(in)
	return hashOf(string(raw))
}

func hashOf(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:12])
}

// dead are those who died before a scene, as things happen.
func (s *Story) dead(i int) []CheckDead {
	now := s.Scenes[i].When
	died := map[string]string{} // where, by entry
	var order []string
	die := func(id, scene string) {
		if _, is := s.entry[id]; is && died[id] == "" && !s.proposed(id) {
			died[id] = scene
			order = append(order, id)
		}
	}
	for _, l := range s.View.Links {
		if at, ok := s.scene[l.Ends]; ok && l.Kind == chronicle.LinkReborn && s.Scenes[at].When < now && s.binds(i, at) {
			die(l.From, l.Ends)
		}
	}
	for j, sc := range s.Scenes {
		if sc.Check != nil && sc.When < now && s.binds(i, j) {
			for _, id := range sc.Check.Dies {
				die(id, sc.ID)
			}
		}
	}
	out := []CheckDead{}
	for _, id := range order {
		d := CheckDead{ID: id, Title: s.ref(id).Title, Scene: s.sceneRef(died[id]).Label}
		for _, l := range s.View.Links {
			if l.Kind != chronicle.LinkReborn || l.From != id {
				continue
			}
			if at, ok := s.scene[l.Begins]; !ok || s.Scenes[at].When <= now {
				d.Now = s.ref(l.To).Title
			}
		}
		out = append(out, d)
	}
	return out
}

// before is what was noted of the scenes that happen before one: the last
// few whoever is in them, and earlier ones that share somebody with it or
// tell of a death, as many as there is room for, the nearest kept first.
func (s *Story) before(i int, dead []CheckDead) []CheckNote {
	sc := s.Scenes[i]
	who := map[string]bool{}
	for _, w := range sc.Who {
		who[w.Entry] = true
		for _, l := range s.Lives(w.Entry) {
			who[l.ID] = true // what an earlier life did matters to a later one
		}
	}
	var earlier []int
	for j, o := range s.Scenes {
		if o.When < sc.When && s.binds(i, j) && (o.Check != nil || o.Synopsis != "") {
			earlier = append(earlier, j)
		}
	}
	slices.SortFunc(earlier, func(a, b int) int { return s.Scenes[b].When - s.Scenes[a].When })
	out, room := []CheckNote{}, checkBefore
	for n, j := range earlier {
		o := s.Scenes[j]
		tells := o.Check != nil && len(o.Check.Dies) > 0 && len(dead) > 0
		if n >= recent && !tells && !slices.ContainsFunc(o.Who, func(p Present) bool { return who[p.Entry] }) {
			continue
		}
		note := CheckNote{ID: o.ID, Title: o.Title, When: o.StoryTime, Happens: o.Synopsis, Facts: []NoteFact{}}
		if o.Book != sc.Book {
			note.Book = s.Books[o.Book].Title
		}
		size := len(o.Title)
		if c := o.Check; c != nil && (c.Happens != "" || len(c.Facts) > 0) {
			note.Happens = c.Happens
			for _, f := range c.Facts {
				if f.State == Struck || s.settledFor(i, j) || s.speaksOfOff(f) {
					continue // not so, or told with what that book says
				}
				note.Facts = append(note.Facts, NoteFact{ID: f.ID, Fact: said(f), Quote: f.Quote})
				size += len(f.Said()) + len(f.Quote)
			}
		}
		if room -= size + len(note.Happens); room < 0 {
			break
		}
		out = append(out, note)
	}
	slices.Reverse(out)
	for n := range out {
		out[n].Ref = fmt.Sprintf("S%d", n+1)
		for m := range out[n].Facts {
			out[n].Facts[m].Ref = fmt.Sprintf("S%d.%d", n+1, m+1)
		}
	}
	return out
}

func (s *Story) proposed(id string) bool {
	at, is := s.entry[id]
	return !is || s.View.Entries[at].Proposed
}

func (s *Story) typeOf(id string) string {
	if at, is := s.entry[id]; is {
		return s.View.Entries[at].Type
	}
	return ""
}

// fields are an entry's plain field values.
func (s *Story) fields(id string) []string {
	var out []string
	at, is := s.entry[id]
	if !is {
		return nil
	}
	var fields map[string]any
	_ = json.Unmarshal([]byte(s.Bible.Entries[at].Fields), &fields)
	for _, v := range fields {
		if t, ok := v.(string); ok {
			out = append(out, t)
		}
	}
	return out
}

// tieLine is a link in words, with the scenes it runs between: a check has
// to know when a life ended and the next began, and what is still a secret.
func (s *Story) tieLine(l chronicleservice.LinkView) string {
	line := l.FromTitle + " " + cmp.Or(l.Kind, chronicle.LinkRelated) + " " + l.ToTitle
	var more []string
	begins, ends := "from", "until"
	if l.Kind == chronicle.LinkReborn {
		begins, ends = "the new life from", "the old life until"
	}
	if r := s.sceneRef(l.Begins); r != nil {
		more = append(more, begins+" the scene “"+r.Label+"”")
	}
	if r := s.sceneRef(l.Ends); r != nil {
		more = append(more, ends+" the scene “"+r.Label+"”")
	}
	if l.Secret {
		more = append(more, "a secret the reader is not told at first")
	}
	if l.Note != "" {
		more = append(more, l.Note)
	}
	if len(more) > 0 {
		line += " (" + strings.Join(more, "; ") + ")"
	}
	return line
}

func (s *Story) checkEntry(id string, here bool, most int) CheckEntry {
	e := s.View.Entries[s.entry[id]]
	out := CheckEntry{ID: id, Title: e.Title, Kind: s.ref(id).Kind, Here: here}
	if e.Type == typeSociety && most == checkEntry {
		most = checkSociety
	}
	var b strings.Builder
	if e.Summary != "" {
		b.WriteString(e.Summary + "\n")
	}
	for _, f := range e.Shown {
		b.WriteString(f.Name + ": " + f.Text + "\n")
	}
	if notes := s.Bible.Entries[s.entry[id]].FullSummary; notes != "" {
		b.WriteString("Notes: " + notes + "\n")
	}
	out.Text = strings.TrimSpace(cut(b.String(), most))
	return out
}

// cut is the first of a text, whole characters.
func cut(s string, most int) string {
	if len(s) <= most {
		return s
	}
	return strings.ToValidUTF8(s[:most], "") + "…"
}
