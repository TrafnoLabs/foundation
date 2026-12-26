package manuscriptapp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	"github.com/SgtFlame/foundation/backend/features/manuscript/story"
)

// entry keeps one entry in a project's bible, as the local user.
func (s *stack) entry(project, typ, title, fields string) string {
	s.t.Helper()
	resp := s.entries.Create(chronicleservice.CreateArgs{ServiceArgs: s.args(), EntryInput: chronicleservice.EntryInput{
		Type: typ, Title: title, Scope: chronicle.ScopeProject + project, Fields: json.RawMessage(fields)}})
	if resp.Common.Code != http.StatusOK {
		s.t.Fatalf("%s %s: %+v", typ, title, resp.Common)
	}
	return strconv.FormatUint(resp.Entry.ID, 10)
}

func (s *stack) tie(from, kind, to string, d chronicleservice.LinkDetails) {
	s.t.Helper()
	a, _ := strconv.ParseUint(from, 10, 64)
	b, _ := strconv.ParseUint(to, 10, 64)
	if c := s.entries.Link(chronicleservice.LinkArgs{ServiceArgs: s.args(), FromID: a, ToID: b, Kind: kind, Details: &d}).Common; c.Code != http.StatusOK {
		s.t.Fatalf("%s: %+v", kind, c)
	}
}

// readStory reads one of the story queries as someone; nil when it gives none.
func readStory[T any](s *stack, as features.ServiceArgs, query string, params map[string]any) *T {
	s.t.Helper()
	var v *T
	if failed := s.ask(as, query, params, &v); failed != "" {
		s.t.Fatalf("%s: %s", query, failed)
	}
	return v
}

func (s *stack) whoIn(as features.ServiceArgs, page string) string {
	s.t.Helper()
	v := readStory[story.SceneView](s, as, story.SceneQuery, map[string]any{"page": page})
	if v == nil {
		return "nothing"
	}
	var out []string
	for _, w := range v.Who {
		one := fmt.Sprintf("%s %d %s", w.Title, w.Count, w.How)
		if w.First {
			one += " first"
		}
		out = append(out, one)
	}
	for _, u := range v.Unsure {
		out = append(out, "which "+u.Name+"?")
	}
	return strings.Join(out, ", ")
}

// Who is in a scene follows its text, the bible and what the author says
// (forge 81b-1); someone given the book reads it, and nobody else.
func TestWhoIsInAScene(t *testing.T) {
	s := newStack(t)
	book := s.made("createBook", cognition.Values{"title": "The Salt Road", "volume": volumeID, "genre": "historical mystery"})
	one := s.made("createSection", cognition.Values{"parent": book, "title": "One", "markdown": "Ada lit the lamp. She will not say why."})
	two := s.made("createSection", cognition.Values{"parent": book, "title": "Two", "markdown": "“Dr. Okafor?” said Will at the Salt Stair. The Keeper said nothing."})

	// A book is given its genre's story bible, with societies in it
	cast := readStory[story.CastView](s, s.args(), story.CastQuery, map[string]any{"project": book})
	var types []string
	for _, ty := range cast.Types {
		types = append(types, ty.ID)
	}
	for _, want := range []string{"character", "place", "society", "clue", chronicle.TypeWorldRule} {
		if !slices.Contains(types, want) {
			t.Errorf("the bible has no %s: %v", want, types)
		}
	}
	ada := s.entry(book, "character", "Ada Okafor", `{"also_called":"the Keeper"}`)
	will := s.entry(book, "character", "Will", `{"also_called":"the Keeper"}`)
	stair := s.entry(book, "place", "The Salt Stair", `{}`)
	s.entry(book, chronicle.TypeWorldRule, "Lamp", `{"the_dead":"stay_dead"}`)

	if got := s.whoIn(s.args(), one); got != "Ada Okafor 1 found first" {
		t.Errorf("in one: %s", got)
	}
	// Two are called the Keeper and both are there: nothing to ask, nobody credited
	if got := s.whoIn(s.args(), two); got != "Ada Okafor 1 found, Will 1 found first, The Salt Stair 1 found first" {
		t.Errorf("in two: %s", got)
	}
	s.save(two, paragraphs("The Keeper said nothing."))
	if got := s.whoIn(s.args(), two); got != "which the Keeper?" {
		t.Errorf("only the Keeper: %s", got)
	}
	s.do("manuscript.section.cast", two, map[string]any{"entry": will, "here": "yes"})
	if got := s.whoIn(s.args(), two); got != "Will 1 added first" {
		t.Errorf("once told: %s", got)
	}
	s.do("manuscript.section.cast", two, map[string]any{"entry": will, "here": "no"})
	if got := s.whoIn(s.args(), two); got != "Ada Okafor 1 found" {
		t.Errorf("not Will, so Ada: %s", got)
	}
	s.do("manuscript.section.cast", two, map[string]any{"entry": will, "here": "found"})
	// The point of view and place are there without being named
	s.do("manuscript.section.set", one, map[string]any{"pov": will, "place": stair})
	if got := s.whoIn(s.args(), one); got != "Will 0 pov first, The Salt Stair 0 place first, Ada Okafor 1 found first" {
		t.Errorf("one, seen through Will: %s", got)
	}
	// First seen follows the scenes as they are moved
	s.do("docs.page.move", two, map[string]any{"parent": book, "before": one})
	s.save(two, paragraphs("Ada came first."))
	if e := readStory[story.EntryView](s, s.args(), story.EntryQuery, map[string]any{"project": book, "entry": ada}); e == nil || len(e.Scenes) != 2 || e.First == nil || e.First.ID != two || len(e.Shared) != 1 {
		t.Errorf("Ada: %+v", e)
	}

	// Whom the book is given to
	if got := s.whoIn(person(member), one); got != "nothing" {
		t.Errorf("a stranger reads %s", got)
	}
	s.share(member, docs.RoleMember, book)
	if got := s.whoIn(person(member), one); !strings.Contains(got, "Ada Okafor") {
		t.Errorf("a co-author reads %s", got)
	}
	s.share(guest, docs.RoleGuest, book)
	if v := readStory[story.SceneView](s, person(guest), story.SceneQuery, map[string]any{"page": one}); v == nil || v.Write {
		t.Errorf("a reader: %+v", v)
	}
	if res := s.tryAs(person(guest), "manuscript.section.cast", one, map[string]any{"entry": ada, "here": "no"}); res.Common.Code < 300 {
		t.Error("a reader said who is in a scene")
	}
}

// sceneSink keeps what story.scene last told someone who has it open.
type sceneSink struct {
	t    *testing.T
	mu   sync.Mutex
	last story.SceneView
}

func (k *sceneSink) set(v any) {
	raw, _ := json.Marshal(v)
	var got story.SceneView
	_ = json.Unmarshal(raw, &got)
	k.mu.Lock()
	k.last = got
	k.mu.Unlock()
}
func (k *sceneSink) Snapshot(v any, _ live.Position)      { k.set(v) }
func (k *sceneSink) Change(d live.Delta, _ live.Position) { k.set(d.Value) }
func (k *sceneSink) Failed(resp features.ServiceResponse) {
	k.t.Errorf("story.scene: %s", resp.Message)
}
func (k *sceneSink) names() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	var out []string
	for _, w := range k.last.Who {
		out = append(out, w.Title)
	}
	return strings.Join(out, ", ")
}

// The panel beside a scene follows what anyone writes, in it and in the
// bible.
func TestSceneIsLive(t *testing.T) {
	s := newStack(t)
	book := s.made("createBook", cognition.Values{"title": "B", "volume": volumeID})
	page := s.made("createSection", cognition.Values{"parent": book, "title": "One", "markdown": "Nobody yet."})
	ada := s.entry(book, "character", "Ada", `{}`)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	args := s.args()
	args.Ctx = ctx
	k := &sceneSink{t: t}
	raw, _ := json.Marshal(map[string]any{"page": page})
	if fail := s.subs.Open(subscribe.OpenArgs{ServiceArgs: args, Query: story.SceneQuery, Params: raw, Sink: k}); fail != nil {
		t.Fatal(fail.Message)
	}
	s.save(page, paragraphs("Then Ada and Bram came."))
	until(t, "Ada is in it", func() bool { return k.names() == "Ada" })
	s.entry(book, "character", "Bram", `{}`)
	until(t, "so is Bram, once there is one", func() bool { return k.names() == "Ada, Bram" })
	id, _ := strconv.ParseUint(ada, 10, 64)
	renamed := "Adaeze"
	s.entries.Change(chronicleservice.ChangeArgs{ServiceArgs: s.args(), ID: id, Title: &renamed})
	until(t, "Ada is somebody else now", func() bool { return k.names() == "Bram" })
}

// How people stand to each other changes from scene to scene, in the order
// things happen, across a series with a prequel; people live more than
// once; societies are real and invented.
func TestHowTheyStand(t *testing.T) {
	s := newStack(t)
	series := s.made("createSeries", cognition.Values{"title": "Two Harbours", "volume": volumeID, "genre": "fantasy"})
	first := s.made("createBook", cognition.Values{"title": "The Salt Road", "series": series})
	prequel := s.made("createBook", cognition.Values{"title": "Before the Flood", "series": series})
	s.do("manuscript.book.set", first, map[string]any{"storyNumber": 2, "settled": true})
	s.do("manuscript.book.set", prequel, map[string]any{"storyNumber": 1})
	scene := map[string]string{}
	for _, n := range []string{"a", "b", "c"} {
		scene["r"+n] = s.made("createSection", cognition.Values{"parent": first, "title": "r" + n, "markdown": "Mira and Bram."})
	}
	scene["p"] = s.made("createSection", cognition.Values{"parent": prequel, "title": "p", "markdown": "Ysolde and Bram."})

	mira, ysolde := s.entry(series, "character", "Mira", `{}`), s.entry(series, "character", "Ysolde", `{}`)
	hansa := s.entry(series, "society", "The Hansa", `{"real_or_not":"real"}`)
	tide := s.entry(series, "society", "Tidewrights", `{"real_or_not":"fictional","part_of":"`+hansa+`"}`)
	regent := s.entry(series, "society", "The Regency", `{"real_or_not":"based_on_a_real_one","modelled_on":"Regency England"}`)
	bram := s.entry(series, "character", "Bram", `{}`)
	s.tie(ysolde, chronicle.LinkReborn, mira, chronicleservice.LinkDetails{Ends: scene["p"], Begins: scene["ra"], Secret: true, Revealed: scene["rc"]})
	s.tie(bram, "born into", hansa, chronicleservice.LinkDetails{Ends: scene["p"]})
	s.tie(bram, "lives among", tide, chronicleservice.LinkDetails{Begins: scene["ra"]})
	s.tie(bram, "ally of", mira, chronicleservice.LinkDetails{Begins: scene["ra"], Ends: scene["ra"]})
	s.tie(bram, "enemy of", mira, chronicleservice.LinkDetails{Begins: scene["rb"], Secret: true, Revealed: scene["rc"]})

	drawn := func(at string, reader bool) string {
		m := readStory[story.MapView](s, s.args(), story.MapQuery, map[string]any{"project": series, "at": at, "reader": reader})
		names := map[string]string{}
		for _, n := range m.Nodes {
			names[n.ID] = n.Title
		}
		var out []string
		for _, e := range m.Edges {
			if e.Label != chronicle.LinkReborn || reader {
				out = append(out, names[e.Source]+" "+e.Label+" "+names[e.Target])
			}
		}
		slices.Sort(out)
		return strings.Join(out, ", ")
	}
	for _, c := range []struct {
		at     string
		reader bool
		want   string
	}{
		{scene["p"], false, "Bram born into The Hansa"},
		{scene["ra"], false, "Bram ally of Mira, Bram lives among Tidewrights"},
		{scene["rb"], false, "Bram enemy of Mira, Bram lives among Tidewrights"},
		{scene["rb"], true, "Bram lives among Tidewrights"},
		{scene["rc"], true, "Bram enemy of Mira, Bram lives among Tidewrights, Ysolde reborn as Mira"},
	} {
		if got := drawn(c.at, c.reader); got != c.want {
			t.Errorf("at %s (reader %v): %s, want %s", c.at, c.reader, got, c.want)
		}
	}
	// The scenes happen in another order: the enmity has begun by ra
	s.do("manuscript.section.place", scene["rb"], map[string]any{"before": scene["ra"]})
	if got := drawn(scene["ra"], false); !strings.Contains(got, "enemy of") || !strings.Contains(got, "ally of") {
		t.Errorf("after rb moved before ra: %s", got)
	}

	// One life leads to the next, and each is found by its own name
	e := readStory[story.EntryView](s, s.args(), story.EntryQuery, map[string]any{"project": series, "entry": mira})
	if len(e.Lives) != 2 || e.Lives[0].ID != ysolde || !e.Lives[1].This || e.Lives[0].Ends.ID != scene["p"] || e.Lives[1].Begins.ID != scene["ra"] || len(e.Scenes) != 3 {
		t.Errorf("Mira's lives: %+v, scenes %+v", e.Lives, e.Scenes)
	}
	// The class names the society it is part of
	if h := readStory[story.EntryView](s, s.args(), story.EntryQuery, map[string]any{"project": series, "entry": hansa}); len(h.Named) != 1 || h.Named[0].ID != tide {
		t.Errorf("the Hansa: %+v", h)
	}
	if cast := readStory[story.CastView](s, s.args(), story.CastQuery, map[string]any{"project": series}); len(cast.Books) != 2 || cast.Scenes[0].ID != scene["p"] || !slices.ContainsFunc(cast.Entries, func(e story.CastEntry) bool { return e.ID == regent }) {
		t.Errorf("the cast: %+v", cast)
	}
}
