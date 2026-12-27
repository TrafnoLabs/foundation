package story

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/manuscript/worldmap"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/files"
)

// AtlasQuery is a story's maps of its world, one of them drawn (forge
// 81b-5).
const AtlasQuery = "story.atlas"

// Map is one of a story's maps, with what was done to it.
type Map struct {
	ID      string
	Title   string
	Place   string // the entry it is a map of; empty for the whole world
	Parent  string // the map that place is on
	Picture string // the address of the author's own picture
	Changes []change
	World   *worldmap.World
}

// change is one gesture on a map.
type change struct {
	id, by, at string
	off        bool
	offAt      string
	edits      []worldmap.Edit
}

// readMaps reads a project's maps, as the app for whoever may read its story
// bible; with the drawing of those asked for, or of all when none is.
func readMaps(args features.ServiceArgs, d Deps, s *Story, only ...string) ([]Map, error) {
	svc := features.ServiceArgs{Ctx: args.Context(), Principal: features.ServicePrincipalFor(args.Principal.TenantID, manuscript.AppID)}
	got, err := find(svc, d.Docs.Records, data.Query{Entity: manuscript.EntityMap, Filter: oneOf("project", []string{s.Project})})
	if err != nil {
		return nil, err
	}
	var out []Map
	for _, r := range got {
		if r["gone"] == true {
			continue
		}
		m := Map{ID: str(r["_id"]), Title: str(r["title"]), Place: str(r["place"]), Parent: str(r["parent"])}
		if f, is := r["picture"].(map[string]any); is {
			m.Picture = files.URL(manuscript.EntityMap, m.ID, "picture", str(f["id"]))
		}
		out = append(out, m)
	}
	slices.SortFunc(out, func(a, b Map) int {
		return cmp.Or(strings.Compare(a.Parent, b.Parent), len(a.ID)-len(b.ID), strings.Compare(a.ID, b.ID))
	})
	want := []string{}
	for _, m := range out {
		if len(only) == 0 || slices.Contains(only, m.ID) {
			want = append(want, m.ID)
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	changes, err := find(svc, d.Docs.Records, data.Query{Entity: manuscript.EntityMapChange, Filter: oneOf("map", want)})
	if err != nil {
		return nil, err
	}
	of := map[string][]change{}
	for _, r := range changes {
		c := change{id: str(r["_id"]), by: str(r["by"]), at: str(r["_createdAt"]), off: r["off"] == true, offAt: str(r["offAt"])}
		raw, _ := json.Marshal(r["edits"])
		if json.Unmarshal(raw, &c.edits) != nil {
			continue
		}
		for i := range c.edits { // what a later one names it by
			c.edits[i].ID = c.id
			if i > 0 {
				c.edits[i].ID += "-" + strconv.Itoa(i)
			}
		}
		of[str(r["map"])] = append(of[str(r["map"])], c)
	}
	for i := range out {
		m := &out[i]
		if !slices.Contains(want, m.ID) {
			continue
		}
		m.Changes = of[m.ID]
		slices.SortFunc(m.Changes, func(a, b change) int {
			return cmp.Or(strings.Compare(a.at, b.at), len(a.id)-len(b.id), strings.Compare(a.id, b.id))
		})
		m.World = fold(m.edits())
	}
	return out, nil
}

// edits are those that stand, in order.
func (m Map) edits() []worldmap.Edit {
	var out []worldmap.Edit
	for _, c := range m.Changes {
		if !c.off {
			out = append(out, c.edits...)
		}
	}
	return out
}

// folded keeps the last maps drawn: a map is asked for again at each change
// to the story, and mostly it is as it was.
var folded = struct {
	sync.Mutex
	maps  map[[32]byte]*worldmap.World
	order [][32]byte
}{maps: map[[32]byte]*worldmap.World{}}

const mostFolded = 24

func fold(edits []worldmap.Edit) *worldmap.World {
	raw, _ := json.Marshal(edits)
	key := sha256.Sum256(raw)
	folded.Lock()
	defer folded.Unlock()
	if w := folded.maps[key]; w != nil {
		return w
	}
	w := worldmap.Fold(edits)
	folded.maps[key] = w
	if folded.order = append(folded.order, key); len(folded.order) > mostFolded {
		delete(folded.maps, folded.order[0])
		folded.order = folded.order[1:]
	}
	return w
}

// place is what the map needs to know of a place of the bible.
type place struct {
	id, title, kind, in, want, mark string
}

// wantWords are what the land about a place is like, by what it is called.
var wantWords = []struct {
	want  string
	words []string
}{
	{worldmap.WantIsland, []string{"island", "isle", "islet", "islands", "isles"}},
	{worldmap.WantCoast, []string{"harbour", "harbor", "port", "bay", "cove", "wharf", "dock", "docks", "quay", "beach", "cliffs", "headland", "lighthouse", "shore", "coast", "coastal", "seaport", "shipyard"}},
	{worldmap.WantSea, []string{"sea", "ocean", "strait", "reef"}},
	{worldmap.WantLake, []string{"lake", "lagoon", "tarn"}},
	{worldmap.WantHills, []string{"mountain", "mountains", "hill", "hills", "peak", "mine", "mines", "pass", "quarry", "volcano", "highland", "highlands", "crag"}},
	{worldmap.WantRiver, []string{"river", "ford", "bridge", "mill", "ferry", "riverside", "falls"}},
}

func wants(texts ...string) string {
	for _, t := range texts {
		has := lowerWords(t)
		for _, w := range wantWords {
			if slices.ContainsFunc(w.words, func(x string) bool { return has[x] }) {
				return w.want
			}
		}
	}
	return worldmap.WantLand
}

// places are the bible's, by entry.
func (s *Story) places() map[string]place {
	out := map[string]place{}
	for i, e := range s.View.Entries {
		if e.Proposed || e.Type != typePlace {
			continue
		}
		var fields map[string]any
		_ = json.Unmarshal([]byte(s.Bible.Entries[i].Fields), &fields)
		p := place{id: e.ID, title: e.Title, kind: str(fields["kind"]), mark: "dot"}
		p.want = wants(e.Title, strings.Join(e.Names, " "), e.Summary)
		if p.want == worldmap.WantSea && !strings.Contains(strings.ToLower(e.Title), "sea") && !strings.Contains(strings.ToLower(e.Title), "ocean") {
			p.want = worldmap.WantCoast // by the sea, not in it
		}
		switch p.kind {
		case "region", "wilderness":
			p.mark = "none"
		case "building":
			p.mark = "square"
		case "city":
			if lowerWords(e.Summary)["capital"] {
				p.mark = "ring"
			}
		}
		if p.want == worldmap.WantSea || p.want == worldmap.WantLake {
			p.mark = "none"
		}
		out[e.ID] = p
	}
	for _, r := range s.fieldRefs() {
		if p, is := out[r.from]; is && r.field == "Located in" && r.to != r.from {
			p.in = r.to
			out[r.from] = p
		}
	}
	return out
}

// on is the place itself when the map has it, or the nearest it lies in that
// the map has; empty when there is none.
func on(w *worldmap.World, places map[string]place, id string) string {
	for n := 0; id != "" && n < 20; n++ {
		if _, is := w.Places[id]; is {
			return id
		}
		id = places[id].in
	}
	return ""
}

// belong says which places a map is of: those that lie in its place, or for
// the whole world those that lie in no town or house of it.
func belong(places map[string]place, of string) func(id string) bool {
	return func(id string) bool {
		p := places[id]
		if of != "" {
			return p.in == of
		}
		if p.kind == "world" {
			return false
		}
		for n, in := 0, p.in; in != "" && n < 20; n, in = n+1, places[in].in {
			if k := places[in].kind; k != "region" && k != "world" && k != "wilderness" {
				return false
			}
		}
		return true
	}
}

// drawing is what a new drawing of a map is made for.
func (s *Story) drawing(m Map, shape string, seed uint32, keep []worldmap.Circle) worldmap.Drawing {
	places := s.places()
	d := worldmap.Drawing{Shape: shape, Seed: seed, Keep: keep, Before: m.edits()}
	was := fold(d.Before)
	d.Speeds = was.Speeds
	if len(d.Before) > 0 {
		d.Width = was.Width
	}
	of := belong(places, m.Place)
	for id, p := range places {
		at, had := was.Places[id]
		if !had && !of(id) {
			continue
		}
		site := worldmap.Site{ID: id, Want: p.want}
		if had && slices.ContainsFunc(keep, func(k worldmap.Circle) bool { return math.Hypot(at[0]-k.At[0], at[1]-k.At[1]) <= k.Radius }) {
			site.At = &at
		}
		d.Sites = append(d.Sites, site)
	}
	slices.SortFunc(d.Sites, func(a, b worldmap.Site) int { return strings.Compare(a.ID, b.ID) })
	if len(d.Sites) > mostSites { // those spoken of most
		scenes := s.scenesOf()
		slices.SortStableFunc(d.Sites, func(a, b worldmap.Site) int { return scenes[b.ID] - scenes[a.ID] })
		d.Sites = d.Sites[:mostSites]
	}
	d.Bearings = s.believed(was)
	return d
}

// mostSites is how many places a map is drawn with; the author adds others.
const mostSites = 60

func (s *Story) scenesOf() map[string]int {
	out := map[string]int{}
	for _, sc := range s.Scenes {
		for _, w := range sc.Who {
			out[w.Entry]++
		}
	}
	return out
}

// believed are the bearings a map is to keep to, what the author says first.
func (s *Story) believed(w *worldmap.World) []worldmap.Bearing {
	out := slices.Clone(w.Bearings)
	for _, b := range s.Bearings() {
		out = append(out, b.Bearing)
	}
	return slices.DeleteFunc(out, func(b worldmap.Bearing) bool { return w.Dropped[b.Key] })
}

// AtlasArgs is which map to show, and what on it.
type AtlasArgs struct {
	Map      string // the first when empty
	From, To string // places to travel between
	Who      string // whose path to show
	Reader   bool   // the map as its readers get it
	User     string // whose changes undo takes back
}

// AtlasView is a story's maps, with one drawn.
type AtlasView struct {
	Project  string        `json:"project"`
	Story    string        `json:"story"`
	Write    bool          `json:"write"`
	Maps     []MapRef      `json:"maps"`
	Map      *DrawnMap     `json:"map"` // null when there is none yet
	Off      []OffMap      `json:"off"` // places that are not on it
	Bearings []BearingView `json:"bearings"`
	Broken   int           `json:"broken"` // how many it does not keep to
	Places   []Ref         `json:"places"` // those on it, for choosing
	People   []Ref         `json:"people"` // whose path there is
	Trips    []TripView    `json:"trips"`
	Walk     *WalkView     `json:"walk"`
}

// MapRef names a map.
type MapRef struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Place string `json:"place"`
	In    string `json:"in"` // the map it is inside of
	Label string `json:"label"`
}

// DrawnMap is a map as a picture, with what is on it to take hold of.
type DrawnMap struct {
	MapRef
	Shape   string          `json:"shape"`
	Picture string          `json:"picture"`
	Width   float64         `json:"width"`
	Speeds  worldmap.Speeds `json:"speeds"`
	Style   string          `json:"style"`
	Tall    float64         `json:"tall"` // its height, for a width of 1
	SVG     string          `json:"svg"`  // without its places, but for the reader's
	Places  []OnMap         `json:"places"`
	Lines   []LineView      `json:"lines"`
	Regions []RegionView    `json:"regions"`
	Undo    string          `json:"undo"` // the change of the caller's undo takes back
	Redo    string          `json:"redo"`
	Changes int             `json:"changes"`
	// Ink is what its style writes with, for what is drawn over it
	Ink worldmap.Ink `json:"ink"`
}

// OnMap is a place on a map.
type OnMap struct {
	worldmap.Label
	Scenes int    `json:"scenes"`
	Reader bool   `json:"reader"` // the reader's map shows it
	Inside string `json:"inside"` // the map of it, when there is one
}

// LineView is a line on a map.
type LineView struct {
	worldmap.Line
	Reader bool   `json:"reader"`
	Label  string `json:"label"`
}

// RegionView is a region's name on a map.
type RegionView struct {
	worldmap.Region
	Reader bool `json:"reader"`
}

// OffMap is a place that is not on a map.
type OffMap struct {
	Ref
	Scenes int    `json:"scenes"`
	In     string `json:"in"`   // the place it lies in, by name
	Here   bool   `json:"here"` // it belongs on this map
}

// BearingView is where the books say a place is, beside what the map has.
type BearingView struct {
	worldmap.Bearing
	Text  string    `json:"text"`
	Quote string    `json:"quote"`
	Scene *SceneRef `json:"scene"`
	Count int       `json:"count"`
	// State is holds, broken (the map has it otherwise), clash (it cannot be
	// so beside others), dropped (the author wants it left out) or off (one
	// of its places is not on the map)
	State string `json:"state"`
	Why   string `json:"why"`
	With  []With `json:"with"` // of a clash
}

// With is a bearing that rules another out.
type With struct {
	Key   string    `json:"key"`
	Text  string    `json:"text"`
	Quote string    `json:"quote"`
	Scene *SceneRef `json:"scene"`
}

// TripView is a journey, one way of going.
type TripView struct {
	worldmap.Trip
	Label string `json:"label"`
	Text  string `json:"text"`
}

// WalkView is where somebody goes in the story, scene by scene.
type WalkView struct {
	Who   Ref              `json:"who"`
	Stops []Stop           `json:"stops"`
	Path  []worldmap.Point `json:"path"`
	Lost  int              `json:"lost"` // scenes whose place is not on the map
}

// Stop is a place somebody comes to, with the scenes they are in there.
type Stop struct {
	Key    string         `json:"key"`
	N      int            `json:"n"`
	Place  Ref            `json:"place"`
	At     worldmap.Point `json:"at"`
	Scenes []SceneRef     `json:"scenes"`
	Label  string         `json:"label"`
}

// daily is how a stretch of time is said.
func daily(days float64) string {
	some := func(n float64, one string) string {
		if n == 1 {
			return "1 " + one
		}
		return strconv.FormatFloat(n, 'f', -1, 64) + " " + one + "s"
	}
	switch hours := days * landHours; {
	case hours < 0.75:
		return "less than an hour"
	case days < 0.95:
		return "about " + some(math.Round(hours), "hour")
	case days < 4:
		return "about " + some(math.Round(days*2)/2, "day")
	case days < 21:
		return "about " + some(math.Round(days), "day")
	}
	return "about " + some(math.Round(days/7), "week")
}

var wayNames = map[string]string{"n": "north", "ne": "north-east", "e": "east", "se": "south-east", "s": "south", "sw": "south-west", "w": "west", "nw": "north-west"}

var byNames = map[string]string{worldmap.Foot: "on foot", worldmap.Horse: "on horseback", worldmap.Ship: "by ship"}

// said is a bearing in words.
func (s *Story) said(b worldmap.Bearing) string {
	var far []string
	switch {
	case b.Km > 0:
		far = append(far, worldmap.Length(b.Km))
	case b.Days > 0:
		far = append(far, strings.TrimPrefix(daily(b.Days), "about "))
		if b.By != "" {
			far = append(far, byNames[b.By])
		}
	}
	switch {
	case b.Way != "":
		far = append(far, wayNames[b.Way]+" of")
	case b.Near && len(far) == 0:
		far = append(far, "near")
	default:
		far = append(far, "from")
	}
	return s.ref(b.Of).Title + ": " + strings.Join(far, " ") + " " + s.ref(b.From).Title
}

// Atlas shows a story's maps, one of them drawn.
func (s *Story) Atlas(list []Map, a AtlasArgs) AtlasView {
	v := AtlasView{Project: s.Project, Story: s.Title, Write: s.View.Write, Maps: []MapRef{}, Off: []OffMap{}, Bearings: []BearingView{}, Places: []Ref{}, People: []Ref{}, Trips: []TripView{}}
	places := s.places()
	ref := func(m Map) MapRef {
		r := MapRef{ID: m.ID, Title: cmp.Or(m.Title, s.Title), Place: m.Place, In: m.Parent}
		r.Label = r.Title
		for p, n := m.Parent, 0; p != "" && n < 10; n++ {
			at := slices.IndexFunc(list, func(o Map) bool { return o.ID == p })
			if at < 0 {
				break
			}
			r.Label, p = cmp.Or(list[at].Title, s.Title)+" › "+r.Label, list[at].Parent
		}
		return r
	}
	chosen := pick(list, a.Map)
	for _, m := range list {
		v.Maps = append(v.Maps, ref(m))
	}
	said := s.Bearings()
	if chosen < 0 {
		v.Bearings, _ = s.bearings(worldmap.Fold(nil), said, places, false)
		return v
	}
	m := list[chosen]
	w := m.World
	scenes := s.scenesOf()
	named := []worldmap.Named{}
	for _, e := range s.View.Entries { // in the bible's order
		p, is := places[e.ID]
		if !is {
			continue
		}
		if _, has := w.Places[e.ID]; !has {
			in := s.ref(p.in).Title
			v.Off = append(v.Off, OffMap{Ref: s.ref(e.ID), Scenes: scenes[e.ID], In: in, Here: belong(places, m.Place)(e.ID) && e.ID != m.Place})
			continue
		}
		v.Places = append(v.Places, s.ref(e.ID))
		if !a.Reader || w.Reader[e.ID] {
			named = append(named, worldmap.Named{ID: e.ID, Title: strings.TrimSpace(e.Title), Mark: p.mark})
		}
	}
	slices.SortStableFunc(v.Off, func(a, b OffMap) int {
		if a.Here != b.Here {
			return btoi(b.Here) - btoi(a.Here)
		}
		return b.Scenes - a.Scenes
	})
	d := DrawnMap{MapRef: ref(m), Shape: w.Shape, Picture: m.Picture, Width: w.Width, Speeds: w.Speeds, Style: w.Style, Ink: worldmap.InkOf(w.Style), Tall: worldmap.Tall, Places: []OnMap{}, Lines: []LineView{}, Regions: []RegionView{}}
	if a.Reader {
		d.SVG = w.SVG(worldmap.Print{Title: d.Title, Picture: m.Picture, Places: named, Reader: true})
	} else {
		d.SVG = w.SVG(worldmap.Print{Picture: m.Picture})
	}
	for _, l := range w.Labels(named) {
		x := OnMap{Label: l, Scenes: scenes[l.ID], Reader: w.Reader[l.ID]}
		if at := slices.IndexFunc(list, func(o Map) bool { return o.Place == l.ID }); at >= 0 {
			x.Inside = list[at].ID
		}
		d.Places = append(d.Places, x)
	}
	for _, l := range w.Lines {
		if !a.Reader || w.Reader[l.ID] {
			d.Lines = append(d.Lines, LineView{Line: l, Reader: w.Reader[l.ID], Label: cmp.Or(l.Name, map[string]string{worldmap.LineRiver: "A river", worldmap.LineRoad: "A road", worldmap.LineBorder: "A border"}[l.Line])})
		}
	}
	for _, r := range w.Regions {
		if !a.Reader || w.Reader[r.ID] {
			d.Regions = append(d.Regions, RegionView{Region: r, Reader: w.Reader[r.ID]})
		}
	}
	d.Undo, d.Redo = m.back(a.User), m.again(a.User)
	d.Changes = len(m.Changes)
	v.Map = &d
	if m.Place != "" { // a map inside another has only what is said of its own places
		said = slices.DeleteFunc(slices.Clone(said), func(b Said) bool {
			_, of := w.Places[b.Of]
			_, from := w.Places[b.From]
			return !of || !from
		})
	}
	v.Bearings, v.Broken = s.bearings(w, said, places, true)
	if from, has := w.Places[a.From]; has && a.From != a.To {
		if to, has := w.Places[a.To]; has {
			for _, by := range []string{worldmap.Foot, worldmap.Horse, worldmap.Ship} {
				t := TripView{Trip: w.Travel(from, to, by), Label: byNames[by]}
				if t.Text = "no way there"; t.Can() {
					t.Text = daily(t.Days) + ", " + worldmap.Length(t.Km)
				}
				v.Trips = append(v.Trips, t)
			}
		}
	}
	for _, e := range s.View.Entries {
		if e.Type == "character" && !e.Proposed && scenes[e.ID] > 0 {
			v.People = append(v.People, s.ref(e.ID))
		}
	}
	if _, is := s.entry[a.Who]; is && a.Who != "" {
		v.Walk = s.walk(w, places, a.Who)
	}
	return v
}

func pick(list []Map, id string) int {
	at := slices.IndexFunc(list, func(m Map) bool { return m.ID == id })
	if at < 0 && len(list) > 0 {
		at = 0
	}
	return at
}

// back is the change that undo takes back: a person's last that stands.
func (m Map) back(user string) string {
	for i := len(m.Changes) - 1; i >= 0; i-- {
		if c := m.Changes[i]; c.by == user && !c.off && user != "" && !(i == 0 && len(c.edits) > 0) {
			return c.id
		}
	}
	return ""
}

// again is the change that redo brings back: the last one its person took
// back, until they make another.
func (m Map) again(user string) string {
	id, at := "", ""
	for _, c := range m.Changes {
		if c.by == user && c.off && c.offAt > at {
			id, at = c.id, c.offAt
		}
	}
	for _, c := range m.Changes {
		if c.by == user && !c.off && c.at > at {
			return ""
		}
	}
	return id
}

// bearings are where the books and the author say places are, with what the
// map has: what does not hold first.
func (s *Story) bearings(w *worldmap.World, said []Said, places map[string]place, drawn bool) ([]BearingView, int) {
	list := []BearingView{}
	for _, b := range w.Bearings {
		list = append(list, BearingView{Bearing: b, Text: s.said(b), Count: 1, With: []With{}})
	}
	for _, b := range said {
		list = append(list, BearingView{Bearing: b.Bearing, Text: s.said(b.Bearing), Quote: b.Quote, Scene: s.sceneRef(s.Scenes[b.Scene].ID), Count: b.Count, With: []With{}})
	}
	var kept []worldmap.Bearing
	for _, b := range list {
		if !w.Dropped[b.Key] {
			kept = append(kept, b.Bearing)
		}
	}
	clash := map[string][]string{}
	for _, c := range worldmap.Clashes(kept, w.Speeds) {
		clash[c.Key] = c.With
	}
	broken := 0
	for i := range list {
		b := &list[i]
		if w.Dropped[b.Key] {
			b.State = "dropped"
			continue
		}
		if with, is := clash[b.Key]; is {
			b.State, b.Why = "clash", "This cannot be so beside:"
			for _, k := range with {
				o := list[slices.IndexFunc(list, func(o BearingView) bool { return o.Key == k })]
				b.With = append(b.With, With{Key: b.Key + ":" + k, Text: o.Text, Quote: o.Quote, Scene: o.Scene})
			}
			broken++
			continue
		}
		m, on := w.Measure(b.Bearing)
		switch {
		case !on:
			if b.State = "off"; drawn {
				b.Why = "Not both of them are on this map."
			}
		case m.Holds:
			b.State = "holds"
		default:
			b.State, b.Why = "broken", "The map has it "+onMap(w, m)+"."
			broken++
		}
	}
	rank := map[string]int{"clash": 0, "broken": 1, "off": 3, "dropped": 4}
	slices.SortStableFunc(list, func(a, b BearingView) int {
		of := func(x BearingView) int {
			if r, is := rank[x.State]; is {
				return r
			}
			return 2
		}
		return of(a) - of(b)
	})
	return list, broken
}

// onMap is where a map has a place that a bearing says is elsewhere.
func onMap(w *worldmap.World, m worldmap.Measured) string {
	var out []string
	switch {
	case m.Days > 0 && !m.Trip.Can():
		out = append(out, "with no way there "+byNames[m.Trip.By])
	case m.Days > 0:
		out = append(out, daily(m.Trip.Days)+" "+byNames[m.Trip.By])
	default:
		out = append(out, worldmap.Length(m.Is)+" away")
	}
	if m.Off {
		out = append(out, wayNames[worldmap.Way(w.Places[m.From], w.Places[m.Of])]+" of it")
	}
	return strings.Join(out, ", ")
}

// walk is where somebody goes, as things happen.
func (s *Story) walk(w *worldmap.World, places map[string]place, who string) *WalkView {
	v := &WalkView{Who: s.ref(who), Stops: []Stop{}, Path: []worldmap.Point{}}
	for _, i := range s.happening() {
		sc := s.Scenes[i]
		if !s.isIn(i, who) {
			continue
		}
		id := s.placeOf(w, places, i)
		if id == "" {
			v.Lost++
			continue
		}
		scene := *s.sceneRef(sc.ID)
		if n := len(v.Stops); n > 0 && v.Stops[n-1].Place.ID == id {
			v.Stops[n-1].Scenes = append(v.Stops[n-1].Scenes, scene)
			continue
		}
		at := w.Places[id]
		n := len(v.Stops) + 1
		v.Stops = append(v.Stops, Stop{Key: fmt.Sprintf("%d-%s", n, id), N: n, Place: s.ref(id), At: at, Scenes: []SceneRef{scene}})
		v.Path = append(v.Path, at)
	}
	for i := range v.Stops {
		st := &v.Stops[i]
		if st.Label = st.Scenes[0].Label; len(st.Scenes) > 1 {
			st.Label += fmt.Sprintf(" and %d more", len(st.Scenes)-1)
		}
	}
	return v
}

// happening are the scenes as things happen.
func (s *Story) happening() []int {
	out := make([]int, len(s.Scenes))
	for i, sc := range s.Scenes {
		out[sc.When] = i
	}
	return out
}

// placeOf is where on a map a scene is: where the author says it happens,
// else the place it names most.
func (s *Story) placeOf(w *worldmap.World, places map[string]place, scene int) string {
	sc := s.Scenes[scene]
	if sc.Place != "" {
		return on(w, places, sc.Place)
	}
	best, most := "", 0
	for _, x := range sc.Who {
		if _, is := places[x.Entry]; is && x.Count > most {
			if id := on(w, places, x.Entry); id != "" {
				best, most = id, x.Count
			}
		}
	}
	return best
}
