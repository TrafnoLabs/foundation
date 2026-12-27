package story

import (
	"cmp"
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/records"
)

// Ref names an entry.
type Ref struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Type  string `json:"type"`
	Icon  string `json:"icon"`
	Kind  string `json:"kind"` // its type's title
}

// SceneRef names a scene.
type SceneRef struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Book  string `json:"book"` // the book's title, when the project has several
	Label string `json:"label"`
	In    string `json:"in"` // the book, by id
}

// Tie is a link between two entries, read from one of them.
type Tie struct {
	ID       string    `json:"id"`
	Kind     string    `json:"kind"`
	Out      bool      `json:"out"` // it reads from this entry to the other
	Text     string    `json:"text"`
	From     Ref       `json:"from"`
	To       Ref       `json:"to"`
	Other    Ref       `json:"other"`
	Begins   *SceneRef `json:"begins"`
	Ends     *SceneRef `json:"ends"`
	Secret   bool      `json:"secret"`
	Revealed *SceneRef `json:"revealed"`
	Note     string    `json:"note"`

	Record map[string]any `json:"record"` // for the tie form
}

// Life is one of the lives somebody reborn has had.
type Life struct {
	Ref
	This   bool      `json:"this"`
	Begins *SceneRef `json:"begins"`
	Ends   *SceneRef `json:"ends"`
}

func (s *Story) ref(id string) Ref {
	i, ok := s.entry[id]
	if !ok {
		return Ref{ID: id}
	}
	e := s.View.Entries[i]
	r := Ref{ID: id, Title: e.Title, Type: e.Type}
	if t := slices.IndexFunc(s.View.Types, func(t chronicleservice.TypeView) bool { return t.ID == e.Type }); t >= 0 {
		r.Icon, r.Kind = s.View.Types[t].Icon, s.View.Types[t].Title
	}
	return r
}

func (s *Story) sceneRef(id string) *SceneRef {
	if id == "" {
		return nil
	}
	i, ok := s.scene[id]
	if !ok {
		return &SceneRef{ID: id, Title: "a scene no longer here", Label: "a scene no longer here"}
	}
	sc := s.Scenes[i]
	r := &SceneRef{ID: id, Title: sc.Title, Label: sc.Title, In: s.Books[sc.Book].ID}
	if len(s.Books) > 1 {
		r.Book = s.Books[sc.Book].Title
		r.Label = r.Book + ": " + r.Title
	}
	return r
}

// Stands says whether a link holds at a scene, in the order things happen;
// the scenes it begins and ends at are part of it. At no scene, every link
// does.
func (s *Story) Stands(l chronicleservice.LinkView, at string) bool {
	i, ok := s.scene[at]
	if !ok {
		return true
	}
	now := s.Scenes[i].When
	if b, ok := s.scene[l.Begins]; ok && l.Kind != chronicle.LinkReborn && s.Scenes[b].When > now {
		return false
	}
	if e, ok := s.scene[l.Ends]; ok && l.Kind != chronicle.LinkReborn && s.Scenes[e].When < now {
		return false
	}
	return true
}

// Known says whether a reader who has read as far as a scene knows of a
// link; at no scene, one who has read everything.
func (s *Story) Known(l chronicleservice.LinkView, at string) bool {
	if !l.Secret {
		return true
	}
	told, ok := s.scene[l.Revealed]
	if !ok {
		return false
	}
	i, ok := s.scene[at]
	return !ok || told <= i
}

func (s *Story) tie(l chronicleservice.LinkView, of string) Tie {
	t := Tie{ID: l.ID, Kind: l.Kind, Out: l.From == of, From: s.ref(l.From), To: s.ref(l.To), Begins: s.sceneRef(l.Begins), Ends: s.sceneRef(l.Ends),
		Secret: l.Secret, Revealed: s.sceneRef(l.Revealed), Note: l.Note}
	t.Record = map[string]any{"_id": l.ID, "_seq": l.Kind + "|" + l.Begins + "|" + l.Ends + "|" + l.Revealed + "|" + l.Note + "|" + strconv.FormatBool(l.Secret),
		"kind": l.Kind, "begins": l.Begins, "ends": l.Ends, "secret": l.Secret, "revealed": l.Revealed, "note": l.Note}
	t.Other = t.From
	if t.Out {
		t.Other = t.To
	}
	if l.Kind == chronicle.LinkRelated {
		t.Text = l.FromTitle + " and " + l.ToTitle
	} else {
		t.Text = l.FromTitle + " " + l.Kind + " " + l.ToTitle
	}
	return t
}

// SceneView is who and what is in a scene, for the panel beside it.
type SceneView struct {
	Project string       `json:"project"`
	Write   bool         `json:"write"`
	Scene   SceneRef     `json:"scene"`
	Who     []WhoView    `json:"who"`
	Unsure  []UnsureView `json:"unsure"`
	Ties    []Tie        `json:"ties"` // among those here, as they stand
	Others  []Ref        `json:"others"`
	Types   []KindRef    `json:"types"` // what something new may be
}

// KindRef names a kind of entry.
type KindRef struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Icon  string `json:"icon"`
}

// WhoView is one of those in a scene.
type WhoView struct {
	Ref
	Summary string `json:"summary"`
	Count   int    `json:"count"`
	How     string `json:"how"`
	First   bool   `json:"first"` // nobody has read of it before this scene
}

// UnsureView is a name more than one entry goes by.
type UnsureView struct {
	Name string `json:"name"`
	Who  []Ref  `json:"who"`
}

// Scene is a scene's view; false when the project has no such scene.
func (s *Story) SceneView(id string) (SceneView, bool) {
	i, ok := s.scene[id]
	if !ok {
		return SceneView{}, false
	}
	sc := s.Scenes[i]
	v := SceneView{Project: s.Project, Write: s.View.Write, Scene: *s.sceneRef(id), Who: []WhoView{}, Unsure: []UnsureView{}, Ties: []Tie{}, Others: []Ref{}, Types: []KindRef{}}
	for _, t := range s.View.Types {
		if chronicle.Met(t.ID) {
			v.Types = append(v.Types, KindRef{ID: t.ID, Title: t.Title, Icon: t.Icon})
		}
	}
	here := map[string]bool{}
	for _, w := range sc.Who {
		here[w.Entry] = true
		v.Who = append(v.Who, WhoView{Ref: s.ref(w.Entry), Summary: s.View.Entries[s.entry[w.Entry]].Summary, Count: w.Count, How: w.How, First: s.first(w.Entry) == i})
	}
	for _, u := range sc.Unsure {
		x := UnsureView{Name: u.Name}
		for _, e := range u.Entries {
			x.Who = append(x.Who, s.ref(e))
		}
		v.Unsure = append(v.Unsure, x)
	}
	for _, l := range s.View.Links {
		if here[l.From] && here[l.To] && s.Stands(l, id) {
			v.Ties = append(v.Ties, s.tie(l, l.From))
		}
	}
	for _, e := range s.View.Entries {
		if !here[e.ID] && !e.Proposed && chronicle.Met(e.Type) {
			v.Others = append(v.Others, s.ref(e.ID))
		}
	}
	return v, true
}

// first is the first scene read that an entry is in, -1 for none.
func (s *Story) first(entry string) int {
	return slices.IndexFunc(s.Scenes, func(sc Scene) bool {
		return slices.ContainsFunc(sc.Who, func(w Present) bool { return w.Entry == entry })
	})
}

// EntryView is an entry's own page.
type EntryView struct {
	Project string                     `json:"project"`
	Story   string                     `json:"story"` // the project's title
	Write   bool                       `json:"write"`
	Entry   chronicleservice.EntryView `json:"entry"`
	Type    chronicleservice.TypeView  `json:"type"`
	Scenes  []InScene                  `json:"scenes"` // in the order they are read
	First   *SceneRef                  `json:"first"`
	Ties    []Tie                      `json:"ties"`
	Lives   []Life                     `json:"lives"` // when there was more than one, in order
	Named   []NamedBy                  `json:"named"` // the entries whose fields name this one
	Shared  []UnsureView               `json:"shared"`
	Form    Form                       `json:"form"`
	TieForm []records.Field            `json:"tieForm"` // the fields a tie to another is made or changed with
}

// NamedBy is an entry that names another in a field.
type NamedBy struct {
	Ref
	Field string `json:"field"`
}

// InScene is a scene an entry is in.
type InScene struct {
	SceneRef
	Count int    `json:"count"`
	How   string `json:"how"`
}

// EntryView is an entry's view; false when there is none.
func (s *Story) EntryView(id string) (EntryView, bool) {
	entry, links, typ, ok := s.Bible.EntryOf(id)
	if !ok {
		return EntryView{}, false
	}
	v := EntryView{Project: s.Project, Story: s.Title, Write: s.View.Write, Entry: entry, Type: typ, Scenes: []InScene{}, Ties: []Tie{}, Lives: []Life{}, Named: []NamedBy{}, Shared: s.shared(id)}
	v.Form, v.TieForm = s.form(entry), s.tieForm(entry)
	for _, sc := range s.Scenes {
		if w := slices.IndexFunc(sc.Who, func(w Present) bool { return w.Entry == id }); w >= 0 {
			v.Scenes = append(v.Scenes, InScene{SceneRef: *s.sceneRef(sc.ID), Count: sc.Who[w].Count, How: sc.Who[w].How})
		}
	}
	if len(v.Scenes) > 0 {
		v.First = &v.Scenes[0].SceneRef
	}
	for _, l := range links {
		if l.Kind != chronicle.LinkReborn {
			v.Ties = append(v.Ties, s.tie(l, id))
		}
	}
	v.Lives = s.Lives(id)
	for _, r := range s.fieldRefs() {
		if r.to == id {
			v.Named = append(v.Named, NamedBy{Ref: s.ref(r.from), Field: r.field})
		}
	}
	return v, true
}

// Lives are the lives of whoever an entry is a life of, the earliest first;
// none when there is only this one.
func (s *Story) Lives(id string) []Life {
	var reborn []chronicleservice.LinkView
	for _, l := range s.View.Links {
		if l.Kind == chronicle.LinkReborn {
			reborn = append(reborn, l)
		}
	}
	first, seen := id, map[string]bool{id: true}
	for {
		i := slices.IndexFunc(reborn, func(l chronicleservice.LinkView) bool { return l.To == first && !seen[l.From] })
		if i < 0 {
			break
		}
		first = reborn[i].From
		seen[first] = true
	}
	clear(seen)
	lives := []Life{}
	var walk func(id string, begins *SceneRef)
	walk = func(id string, begins *SceneRef) {
		if seen[id] {
			return
		}
		seen[id] = true
		at := len(lives)
		lives = append(lives, Life{Ref: s.ref(id), Begins: begins})
		for _, l := range reborn {
			if l.From == id {
				if lives[at].Ends == nil {
					lives[at].Ends = s.sceneRef(l.Ends)
				}
				walk(l.To, s.sceneRef(l.Begins))
			}
		}
	}
	walk(first, nil)
	if len(lives) < 2 {
		return []Life{}
	}
	for i := range lives {
		lives[i].This = lives[i].ID == id
	}
	return lives
}

type fieldRef struct{ from, to, field string }

// fieldRefs are the entries that entries name in their fields: where
// somebody lives, the society a class is part of.
func (s *Story) fieldRefs() []fieldRef {
	var out []fieldRef
	for _, e := range s.Bible.Entries {
		i := slices.IndexFunc(s.Bible.Types, func(t chronicle.EntryType) bool { return t.ID == e.Type })
		if i < 0 {
			continue
		}
		var fields map[string]any
		_ = json.Unmarshal([]byte(e.Fields), &fields)
		for _, f := range s.Bible.Types[i].RecordFields {
			if f.Relation == nil || f.Relation.Entity != chronicle.EntryRelation || fields[f.ID] == nil {
				continue
			}
			to, many := fields[f.ID].([]any)
			if !many {
				to = []any{fields[f.ID]}
			}
			for _, x := range to {
				if _, is := s.entry[str(x)]; is {
					out = append(out, fieldRef{from: strconv.FormatUint(e.ID, 10), to: str(x), field: f.Name})
				}
			}
		}
	}
	return out
}

// shared are the names that more than one entry goes by, of an entry or
// ("") of all.
func (s *Story) shared(id string) []UnsureView {
	by := map[string]*UnsureView{}
	for _, e := range s.View.Entries {
		for _, n := range e.Names {
			key := strings.ToLower(n)
			if by[key] == nil {
				by[key] = &UnsureView{Name: n}
			}
			if !slices.ContainsFunc(by[key].Who, func(r Ref) bool { return r.ID == e.ID }) {
				by[key].Who = append(by[key].Who, s.ref(e.ID))
			}
		}
	}
	out := []UnsureView{}
	for _, u := range by {
		if len(u.Who) > 1 && (id == "" || slices.ContainsFunc(u.Who, func(r Ref) bool { return r.ID == id })) {
			out = append(out, *u)
		}
	}
	slices.SortFunc(out, func(a, b UnsureView) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// CastView is the whole bible, for its pages: each kind of entry with its
// entries, and where each is first read of.
type CastView struct {
	Project string                        `json:"project"`
	Title   string                        `json:"title"`
	Write   bool                          `json:"write"`
	Types   []chronicleservice.TypeView   `json:"types"`
	Entries []CastEntry                   `json:"entries"`
	Offered []chronicleservice.OfferedSet `json:"offered"`
	Shared  []UnsureView                  `json:"shared"` // names two entries go by
	Unsure  int                           `json:"unsure"` // scenes with a name nobody settled
	Books   []Book                        `json:"books"`
	Scenes  []SceneRef                    `json:"scenes"` // as things happen
}

// CastEntry is one entry among all.
type CastEntry struct {
	Ref
	Names    []string               `json:"names"`
	Summary  string                 `json:"summary"`
	Shown    []chronicle.ShownField `json:"shown"`
	Proposed bool                   `json:"proposed"`
	Scenes   int                    `json:"scenes"`
	First    *SceneRef              `json:"first"`
	Ties     int                    `json:"ties"`
}

func (s *Story) CastView() CastView {
	v := CastView{Project: s.Project, Title: s.Title, Write: s.View.Write, Types: s.View.Types, Entries: []CastEntry{}, Offered: s.View.Offered, Shared: s.shared(""), Books: s.Books, Scenes: s.happen()}
	if v.Books == nil {
		v.Books = []Book{}
	}
	scenes := map[string]int{}
	for _, sc := range s.Scenes {
		for _, w := range sc.Who {
			scenes[w.Entry]++
		}
		if len(sc.Unsure) > 0 {
			v.Unsure++
		}
	}
	ties := map[string]int{}
	for _, l := range s.View.Links {
		ties[l.From]++
		ties[l.To]++
	}
	for _, e := range s.View.Entries {
		c := CastEntry{Ref: s.ref(e.ID), Names: e.Names, Summary: e.Summary, Shown: e.Shown, Proposed: e.Proposed, Scenes: scenes[e.ID], Ties: ties[e.ID]}
		if i := s.first(e.ID); i >= 0 {
			c.First = s.sceneRef(s.Scenes[i].ID)
		}
		v.Entries = append(v.Entries, c)
	}
	return v
}

func (s *Story) happen() []SceneRef {
	out := make([]SceneRef, len(s.Scenes))
	for _, sc := range s.Scenes {
		out[sc.When] = *s.sceneRef(sc.ID)
	}
	return out
}

// MapArgs says what a map of ties shows.
type MapArgs struct {
	Around string   // an entry, with those it is tied to and their ties; empty for all
	At     string   // as things stand at a scene; empty for every tie there ever is
	Reader bool     // only what a reader who has read so far knows
	Types  []string // only entries of these types; empty for all
	Fields bool     // also what entries' fields name: where somebody lives
}

// MapView is a map of ties, laid out.
type MapView struct {
	Project string     `json:"project"`
	Nodes   []MapNode  `json:"nodes"`
	Edges   []MapEdge  `json:"edges"`
	Left    int        `json:"left"`   // entries there was no room for
	Scenes  []SceneRef `json:"scenes"` // to choose from, as things happen
}

type MapNode struct {
	Ref
	Label    string             `json:"label"`
	Position map[string]float64 `json:"position"`
	Around   bool               `json:"around"`
}

type MapEdge struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Target string `json:"target"`
	Label  string `json:"label"`
	Secret bool   `json:"secret"`
}

// maxNodes is how many entries a map has room for.
const maxNodes = 60

func (s *Story) MapView(a MapArgs) MapView {
	v := MapView{Project: s.Project, Nodes: []MapNode{}, Edges: []MapEdge{}, Scenes: s.happen()}
	shows := func(id string) bool {
		return s.ref(id).Title != "" && (len(a.Types) == 0 || id == a.Around || slices.Contains(a.Types, s.ref(id).Type))
	}
	type pair struct{ from, to string }
	edges := map[pair]*MapEdge{}
	add := func(id, from, to, label string, secret bool) {
		if from == to || !shows(from) || !shows(to) {
			return
		}
		if e := edges[pair{from, to}]; e != nil {
			if !strings.Contains(" · "+e.Label+" · ", " · "+label+" · ") {
				e.Label += " · " + label
			}
			e.Secret = e.Secret && secret
			return
		}
		edges[pair{from, to}] = &MapEdge{ID: id, Source: from, Target: to, Label: label, Secret: secret}
	}
	for _, l := range s.View.Links {
		if s.Stands(l, a.At) && (!a.Reader || s.Known(l, a.At)) {
			label := l.Kind
			if label == chronicle.LinkRelated {
				label = ""
			}
			add(l.ID, l.From, l.To, label, l.Secret)
		}
	}
	if a.Fields {
		for _, r := range s.fieldRefs() {
			add("f"+r.from+"-"+r.to, r.from, r.to, strings.ToLower(r.field), false)
		}
	}
	near := map[string][]string{}
	for p := range edges {
		near[p.from] = append(near[p.from], p.to)
		near[p.to] = append(near[p.to], p.from)
	}
	var nodes []string
	if _, ok := s.entry[a.Around]; ok {
		nodes = append(nodes, a.Around)
		for _, id := range near[a.Around] {
			if !slices.Contains(nodes, id) {
				nodes = append(nodes, id)
			}
		}
	} else {
		for id := range near {
			nodes = append(nodes, id)
		}
	}
	// Those with the most ties first, so the least tied are left out
	slices.SortFunc(nodes, func(x, y string) int {
		return cmp.Or(btoi(y == a.Around)-btoi(x == a.Around), len(near[y])-len(near[x]), strings.Compare(x, y))
	})
	if len(nodes) > maxNodes {
		v.Left = len(nodes) - maxNodes
		nodes = nodes[:maxNodes]
	}
	at := layout(nodes, near)
	for i, id := range nodes {
		r := s.ref(id)
		v.Nodes = append(v.Nodes, MapNode{Ref: r, Label: strings.TrimSpace(r.Icon + " " + r.Title), Position: map[string]float64{"x": at[i][0], "y": at[i][1]}, Around: id == a.Around})
	}
	for p, e := range edges {
		if slices.Contains(nodes, p.from) && slices.Contains(nodes, p.to) {
			v.Edges = append(v.Edges, *e)
		}
	}
	slices.SortFunc(v.Edges, func(x, y MapEdge) int { return strings.Compare(x.ID, y.ID) })
	return v
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// layout places nodes so that those tied are near each other and none lie
// on top of another: springs along the ties, and a push between any two.
// The same ties always give the same map.
func layout(nodes []string, near map[string][]string) [][2]float64 {
	const width, height = 210.0, 110.0 // room for a node and its label
	n := len(nodes)
	at := make([][2]float64, n)
	index := map[string]int{}
	for i, id := range nodes {
		index[id] = i
		r, turn := math.Sqrt(float64(i)), float64(i)*2.399963 // a sunflower's seeds, the most tied in the middle
		at[i] = [2]float64{r * math.Cos(turn), r * math.Sin(turn)}
	}
	for step := range 300 {
		heat := 0.5 * (1 - float64(step)/300)
		push := make([][2]float64, n)
		for i := range n {
			for j := range i {
				dx, dy := at[i][0]-at[j][0], at[i][1]-at[j][1]
				d2 := math.Max(dx*dx+dy*dy, 0.01)
				f := 1.2 / d2
				push[i][0], push[i][1] = push[i][0]+dx*f, push[i][1]+dy*f
				push[j][0], push[j][1] = push[j][0]-dx*f, push[j][1]-dy*f
			}
			for _, other := range near[nodes[i]] {
				if j, ok := index[other]; ok {
					dx, dy := at[j][0]-at[i][0], at[j][1]-at[i][1]
					d := math.Hypot(dx, dy)
					push[i][0], push[i][1] = push[i][0]+dx*d*0.35, push[i][1]+dy*d*0.35
				}
			}
			push[i][0], push[i][1] = push[i][0]-at[i][0]*0.05, push[i][1]-at[i][1]*0.05
		}
		for i := range n {
			d := math.Hypot(push[i][0], push[i][1])
			if d == 0 {
				continue
			}
			move := math.Min(d, heat)
			at[i][0] += push[i][0] / d * move
			at[i][1] += push[i][1] / d * move
		}
	}
	for i := range at {
		at[i] = [2]float64{math.Round(at[i][0] * width), math.Round(at[i][1] * height)}
	}
	// Whatever still overlaps moves down
	for i := range at {
		for moved := true; moved; {
			moved = false
			for j := range i {
				if math.Abs(at[i][0]-at[j][0]) < width*0.85 && math.Abs(at[i][1]-at[j][1]) < height*0.6 {
					at[i][1] = at[j][1] + height*0.6
					moved = true
				}
			}
		}
	}
	return at
}

// typeOrder is how a story's kinds of entry are listed: who, where and among
// whom first, then the rest as the bible has them.
var typeOrder = []string{"character", "place", "society", "faction", "object", "storyEvent"}

func typeRank(id string) int {
	if i := slices.Index(typeOrder, id); i >= 0 {
		return i
	}
	if id == chronicle.TypeWorldRule {
		return len(typeOrder) + 1 // the rules last
	}
	return len(typeOrder)
}
