package ideasapp_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	ideasapp "github.com/SgtFlame/foundation/backend/features/ideas/app"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// Two members with no grant of their own; the tenant's Owner is owner.
const (
	ana = 3
	bo  = 4
)

type card struct {
	ID, Title, Excerpt, Kind, State, Owner string
	Tags                                   []string
	Mine                                   bool
}
type cards struct {
	Ideas []card
	Next  string
	More  bool
}
type shelf struct {
	ID, Name, Everyone, Owner string
	Readers, Adders           []string
	Mine, Adds, Shared        bool
}
type onShelf struct {
	Catalog shelf
	Ideas   []card
	More    bool
}
type whole struct {
	ID, Title, Body, State string
	Mine, Deleted          bool
	Links                  []struct{ URL, Title, Image, Excerpt string }
	Recordings             []struct{ ID string }
	Catalogs               []shelf
	Joined                 []struct{ Word, ID, Title string }
}

// ask reads one of the app's queries once as someone, into to.
func (s *stack) ask(as uint64, name string, params, to any) {
	s.t.Helper()
	raw, _ := json.Marshal(params)
	v, _, failed := s.subs.Once(person(as), "ideas."+name, raw)
	if failed != nil {
		s.t.Fatalf("%s as %d: %s", name, as, failed.Message)
	}
	b, _ := json.Marshal(v)
	var wrapped map[string]json.RawMessage
	if json.Unmarshal(b, &wrapped) == nil && len(wrapped) == 1 && wrapped["result"] != nil {
		b = wrapped["result"]
	}
	if err := json.Unmarshal(b, to); err != nil {
		s.t.Fatalf("%s gave %s", name, b)
	}
}

// as sends one of the app's commands as someone, and fails when refused.
func (s *stack) as(who uint64, typ, target string, args any) string {
	s.t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	res := s.tryAs(person(who), "ideas."+typ, target, args)
	if res.Common.Code >= 300 {
		s.t.Fatalf("%s %s as %d: %s %+v", typ, target, who, res.Common.Message, res.Problems)
	}
	return res.Target
}

// refused sends a command that must be refused, with a reason holding why.
func (s *stack) refused(who uint64, typ, target string, args any, why string) {
	s.t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	res := s.tryAs(person(who), "ideas."+typ, target, args)
	said := res.Common.Message + fmt.Sprintf(" %+v", res.Problems)
	if res.Common.Code < 300 || !strings.Contains(said, why) {
		s.t.Errorf("%s %s as %d gave %d %s, want refused with %q", typ, target, who, res.Common.Code, said, why)
	}
}

func (s *stack) idea(who uint64, args map[string]any) string {
	s.t.Helper()
	id := features.NewTSID()
	return s.as(who, "idea.set", fmt.Sprint(id), args)
}

func (s *stack) catalog(who uint64, name string) string {
	s.t.Helper()
	return s.as(who, "catalog.set", fmt.Sprint(features.NewTSID()), map[string]any{"name": name})
}

func (s *stack) open(who uint64, catalog string) *onShelf {
	s.t.Helper()
	var out *onShelf
	s.ask(who, "catalog", map[string]any{"id": catalog}, &out)
	return out
}

func (s *stack) read(who uint64, idea string) *whole {
	s.t.Helper()
	var out *whole
	s.ask(who, "idea", map[string]any{"id": idea}, &out)
	return out
}

func (s *stack) list(who uint64, params map[string]any) string {
	s.t.Helper()
	var out cards
	if params == nil {
		params = map[string]any{}
	}
	s.ask(who, "list", params, &out)
	return titles(out.Ideas)
}

func (s *stack) names(who uint64) string {
	s.t.Helper()
	var out struct{ Catalogs []shelf }
	s.ask(who, "catalogs", map[string]any{}, &out)
	var n []string
	for _, c := range out.Catalogs {
		n = append(n, c.Name)
	}
	return strings.Join(n, ", ")
}

func titles(l []card) string {
	var out []string
	for _, c := range l {
		out = append(out, c.Title)
	}
	return strings.Join(out, ", ")
}

func want(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s: got %q, want %q", what, got, want)
	}
}

// The manifest names only parts the app holds, and every part is used.
func TestDocument(t *testing.T) {
	d, err := ideasapp.Document()
	if err != nil {
		t.Fatal(err)
	}
	var graphs, need []string
	for _, g := range d.Parts.Graphs {
		graphs = append(graphs, g.ID)
		if g.Graph.Owner != "app:"+ideasapp.AppID {
			t.Errorf("graph %s is owned by %q", g.ID, g.Graph.Owner)
		}
		for _, n := range g.Graph.Nodes {
			if n.Type == "jobs.enqueue" || n.Type == "flow.callGraph" {
				var c struct{ Graph string }
				_ = json.Unmarshal(n.Config, &c)
				need = append(need, c.Graph)
			}
		}
	}
	m := d.Manifest
	for _, c := range m.Commands {
		need = append(need, c.Graph)
	}
	for _, c := range m.Queries {
		need = append(need, c.Graph)
	}
	for _, c := range m.Tools {
		need = append(need, c.Graph)
	}
	for _, c := range m.Triggers {
		need = append(need, c.Graph)
	}
	slices.Sort(graphs)
	slices.Sort(need)
	need = slices.Compact(need)
	if !slices.Equal(graphs, need) {
		t.Errorf("the graphs are %v, the manifest names %v", graphs, need)
	}
	var types []string
	for _, e := range d.Parts.Entities {
		types = append(types, e.ID)
		if e.Entity.Access.Read == "" || len(e.Entity.Access.Commands) == 0 {
			t.Errorf("%s has no read rule, or any command writes it", e.ID)
		}
	}
	slices.Sort(types)
	owned := slices.Sorted(slices.Values(m.Entities))
	if !slices.Equal(types, owned) {
		t.Errorf("the types are %v, the manifest names %v", types, owned)
	}
}

// Anything at all is an idea, and only what is given changes.
func TestCatch(t *testing.T) {
	s := newStack(t)
	words := s.idea(ana, map[string]any{"body": "# A **night** library\nopen from dusk, tea included"})
	link := s.idea(ana, map[string]any{"links": []any{map[string]any{"url": "https://example.com/lamp", "title": "The lamp maker"}}})
	bare := s.idea(ana, map[string]any{"links": []any{map[string]any{"url": "https://example.com/x"}}})
	said := s.idea(ana, map[string]any{"title": "Ferry café", "kind": "business", "tags": []string{"lisbon"}})
	want(t, "from words", s.read(ana, words).Title, "A night library")
	want(t, "from a link", s.read(ana, link).Title, "The lamp maker")
	want(t, "from an address", s.read(ana, bare).Title, "https://example.com/x")
	s.refused(ana, "idea.set", "9001", map[string]any{"title": "  "}, "a few words are enough")
	s.refused(ana, "idea.set", "9001", map[string]any{"links": []any{map[string]any{"url": "javascript:alert(1)"}}}, "http://")
	s.refused(bo, "idea.set", said, map[string]any{"title": "Mine now"}, "no idea")
	s.refused(owner, "idea.set", said, map[string]any{"title": "Mine now"}, "no idea")

	want(t, "last alive first", s.list(ana, nil), "Ferry café, https://example.com/x, The lamp maker, A night library")
	s.as(ana, "idea.set", words, map[string]any{"state": "resting"})
	want(t, "by state", s.list(ana, map[string]any{"state": "resting"}), "A night library")
	want(t, "by kind", s.list(ana, map[string]any{"kind": "business"}), "Ferry café")
	want(t, "by tag", s.list(ana, map[string]any{"tag": "lisbon"}), "Ferry café")
	s.as(ana, "idea.set", words, map[string]any{"state": "growing"})
	if w := s.read(ana, words); w.Title != "A night library" || !strings.Contains(w.Body, "tea included") {
		t.Errorf("waking an idea changed it: %+v", w)
	}
	want(t, "woken", s.list(ana, map[string]any{"limit": 1}), "A night library")
	var page cards
	s.ask(ana, "list", map[string]any{"limit": 3}, &page)
	var rest cards
	s.ask(ana, "list", map[string]any{"limit": 3, "cursor": page.Next}, &rest)
	want(t, "the next page", titles(rest.Ideas), "The lamp maker")

	// Her kinds are hers
	var her struct{ Kinds []string }
	s.as(ana, "person.set", fmt.Sprint(ana), map[string]any{"kinds": []string{"song", " walk ", "song", ""}})
	s.ask(ana, "catalogs", map[string]any{}, &her)
	want(t, "kinds", strings.Join(her.Kinds, ","), "song,walk")
	s.ask(bo, "catalogs", map[string]any{}, &her)
	want(t, "the starting kinds", strings.Join(her.Kinds, ","), "business,product,story,skill,place,question")
	s.refused(bo, "person.set", fmt.Sprint(ana), map[string]any{"kinds": []string{}}, "")
}

// An idea with a page's address is kept at once; what the page is called
// comes after, read as its owner, and nobody else learns of it.
func TestPages(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	s.setPage("https://example.com/lamp", page{Title: "The lamp maker", About: "Lamps from **driftwood**, made to order.", Picture: "https://example.com/lamp.jpg"})
	s.setPage("https://example.com/slow", page{Fails: true, Later: true})
	s.setPage("https://example.com/odd_(thing)", page{Title: "Odd", Picture: "http://192.168.1.1/x.png"})
	pasted := s.idea(ana, map[string]any{"title": "https://example.com/lamp"})
	inWords := s.idea(ana, map[string]any{"title": "Sell these", "body": "like (https://example.com/lamp), and https://example.com/odd_(thing).\nNot ftp://example.com or http:// alone"})
	private := s.idea(ana, map[string]any{"title": "Secret harbour", "links": []any{map[string]any{"url": "http://169.254.169.254/latest"}}})
	slow := s.idea(ana, map[string]any{"title": "https://example.com/slow"})
	named := s.idea(ana, map[string]any{"links": []any{map[string]any{"url": "https://example.com/lamp", "title": "My lamp"}}})
	if w := s.read(ana, pasted); len(w.Links) != 1 || w.Links[0].URL != "https://example.com/lamp" {
		t.Fatalf("a pasted address is no link: %+v", w)
	}
	until(t, "the page's title", func() bool { return s.read(ana, pasted).Title == "The lamp maker" })
	if l := s.read(ana, pasted).Links[0]; l.Title != "The lamp maker" || l.Excerpt != "Lamps from driftwood, made to order." || l.Image != "https://example.com/lamp.jpg" {
		t.Errorf("read %+v", l)
	}
	until(t, "both pages", func() bool {
		w := s.read(ana, inWords)
		return len(w.Links) == 2 && w.Links[0].Title == "The lamp maker" && w.Links[1].Title == "Odd"
	})
	if w := s.read(ana, inWords); w.Title != "Sell these" || w.Links[1].Image != "" {
		t.Errorf("read %+v", w)
	}
	want(t, "her own word stays", s.read(ana, named).Links[0].Title, "My lamp")
	want(t, "an idea whose page is refused", s.read(ana, private).Title, "Secret harbour")
	s.refused(bo, "idea.addPages", private, map[string]any{"pages": []any{}}, "no idea")

	// What no page says is asked again later, and no more once it is named
	until(t, "the slow page is tried", func() bool {
		return slices.ContainsFunc(s.allJobs(), func(j jobs.Job) bool { return j.Status == jobs.StatusRetrying })
	})
	want(t, "while it waits", s.read(ana, slow).Title, "https://example.com/slow")
	s.pagesMu.Lock()
	for _, by := range s.readBy {
		if by != ana {
			t.Errorf("a page was read as %d", by)
		}
	}
	tries := len(s.readBy)
	s.pagesMu.Unlock()
	s.as(ana, "idea.set", pasted, map[string]any{"body": "And one for the porch"})
	if jobsNow := s.allJobs(); len(jobsNow) != 4 {
		t.Errorf("%d jobs read pages, want one for each idea with a page nobody named", len(jobsNow))
	}
	if tries != 5 {
		t.Errorf("%d pages were asked for", tries)
	}

	// An administrator reads which steps ran, and none of what they handled
	all, _ := json.Marshal(s.allJobs())
	for _, kept := range append(s.traces(), string(all)) {
		for _, word := range []string{"lamp", "harbour", "example.com", "169.254", "driftwood", "Sell"} {
			if strings.Contains(kept, word) {
				t.Errorf("a job keeps %q: %s", word, kept)
			}
		}
	}
}

// The chat keeps what a person said, as it is.
func TestCapture(t *testing.T) {
	s := newStack(t)
	r := s.callAs(person(ana), "fn-ideas-capture", cognition.Values{"text": " Candles that smell like libraries "})
	id, _ := r["idea"].(string)
	if s.read(ana, id) == nil {
		t.Fatalf("nothing is kept: %v", r)
	}
	want(t, "kept", s.read(ana, id).Title, "Candles that smell like libraries")
	want(t, "its link", fmt.Sprint(r["link"]), "workbench:idea/"+id)
	r = s.callAs(person(ana), "fn-ideas-capture", cognition.Values{"title": "Night library", "text": "Open from dusk.\nTea included."})
	id, _ = r["idea"].(string)
	if w := s.read(ana, id); w.Title != "Night library" || w.Body != "Open from dusk.\nTea included." {
		t.Errorf("kept %+v", w)
	}
	r = s.callAs(person(ana), "fn-ideas-capture", cognition.Values{"text": "  "})
	if r["idea"] != nil || !strings.Contains(fmt.Sprint(r["summary"]), "a few words") {
		t.Errorf("nothing said gave %v", r)
	}
}

// Shelves keep their order, and an idea may be on many or none.
func TestShelves(t *testing.T) {
	s := newStack(t)
	lisbon, trades, songs := s.catalog(ana, "Lisbon"), s.catalog(ana, "Trades"), s.catalog(ana, "Songs")
	want(t, "in the order made", s.names(ana), "Lisbon, Trades, Songs")
	s.as(ana, "catalog.move", songs, map[string]any{"before": lisbon})
	s.as(ana, "catalog.move", lisbon, map[string]any{"after": trades})
	want(t, "moved", s.names(ana), "Songs, Trades, Lisbon")
	s.refused(ana, "catalog.set", "9001", map[string]any{"emoji": "x"}, "needs a name")

	a, b, c := s.idea(ana, map[string]any{"title": "A"}), s.idea(ana, map[string]any{"title": "B"}), s.idea(ana, map[string]any{"title": "C"})
	want(t, "loose", s.list(ana, map[string]any{"loose": true}), "C, B, A")
	for _, i := range []string{a, b, c} {
		s.as(ana, "catalog.put", lisbon, map[string]any{"idea": i})
	}
	want(t, "none loose", s.list(ana, map[string]any{"loose": true}), "")
	s.as(ana, "catalog.put", lisbon, map[string]any{"idea": c, "before": a})
	want(t, "C first", titles(s.open(ana, lisbon).Ideas), "C, A, B")
	s.as(ana, "catalog.put", lisbon, map[string]any{"idea": c, "after": a})
	want(t, "C between", titles(s.open(ana, lisbon).Ideas), "A, C, B")
	s.as(ana, "catalog.put", trades, map[string]any{"idea": c})
	s.as(ana, "catalog.put", trades, map[string]any{"idea": b, "before": c, "from": lisbon})
	want(t, "B left", titles(s.open(ana, lisbon).Ideas), "A, C")
	want(t, "B before C", titles(s.open(ana, trades).Ideas), "B, C")
	if w := s.read(ana, c); len(w.Catalogs) != 2 {
		t.Errorf("C is on %+v", w.Catalogs)
	}
	var cover onShelf
	s.ask(ana, "catalog", map[string]any{"id": trades, "limit": 1}, &cover)
	if titles(cover.Ideas) != "B" || !cover.More {
		t.Errorf("the cover is %+v", cover)
	}
	s.refused(ana, "catalog.put", trades, map[string]any{"idea": a, "after": a}, "is not on this catalog")
	s.refused(ana, "catalog.takeOff", trades, map[string]any{"idea": a}, "not on this catalog")

	s.runTriggers()
	s.as(ana, "catalog.takeOff", lisbon, map[string]any{"idea": a})
	until(t, "A is loose", func() bool { return s.list(ana, map[string]any{"loose": true}) == "A" })
	// Deleting a shelf keeps its ideas; bringing it back puts them back
	s.as(ana, "catalog.delete", trades, nil)
	want(t, "gone", s.names(ana), "Songs, Lisbon")
	until(t, "B is loose", func() bool { return s.list(ana, map[string]any{"loose": true}) == "B, A" })
	s.as(ana, "catalog.restore", trades, nil)
	until(t, "B is on it again", func() bool { return s.list(ana, map[string]any{"loose": true}) == "A" })
	want(t, "as it was", titles(s.open(ana, trades).Ideas), "B, C")

	// Links are found from both ends, and hold one word
	s.as(ana, "link.set", b, map[string]any{"to": a, "word": "feeds"})
	s.as(ana, "link.set", a, map[string]any{"to": b, "word": "same mood"})
	for _, at := range []string{a, b} {
		if w := s.read(ana, at); len(w.Joined) != 1 || w.Joined[0].Word != "same mood" || w.Joined[0].ID == at {
			t.Errorf("%s is joined to %+v", at, w.Joined)
		}
	}
	s.refused(ana, "link.set", a, map[string]any{"to": a}, "itself")
	s.as(ana, "link.remove", a, map[string]any{"to": b})
	if w := s.read(ana, b); len(w.Joined) != 0 {
		t.Errorf("still joined: %+v", w.Joined)
	}
}

// Nobody but its owner reads an idea until its shelf is shared: not the
// tenant's Owner, by a query, a search, a tool or the jobs' traces.
func TestPrivate(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	secret := s.idea(ana, map[string]any{"title": "Lighthouse hotel", "body": "beside the harbour"})
	shown := s.idea(ana, map[string]any{"title": "Lighthouse stamps"})
	private, shared := s.catalog(ana, "Private"), s.catalog(ana, "Shared")
	for _, i := range []string{secret, shown} {
		s.as(ana, "catalog.put", private, map[string]any{"idea": i})
	}
	s.as(ana, "catalog.put", shared, map[string]any{"idea": shown})
	search := func(who uint64) string {
		var out cards
		s.ask(who, "search", map[string]any{"text": "lighthouse"}, &out)
		var l []string
		for _, c := range out.Ideas { // the tests' embeddings find more, the order is the search's
			if strings.HasPrefix(c.Title, "Lighthouse") {
				l = append(l, c.Title)
			}
		}
		slices.Sort(l)
		return strings.Join(l, ", ")
	}
	until(t, "the search is open", func() bool { // the first one opens the index, and a busy machine may cut it short
		_, _, failed := s.subs.Once(person(ana), "ideas.search", json.RawMessage(`{"text":"lighthouse"}`))
		return failed == nil
	})
	until(t, "ana finds both", func() bool { return search(ana) == "Lighthouse hotel, Lighthouse stamps" })
	sees := func(who uint64, what string) {
		t.Helper()
		want(t, "searched", search(who), what)
		if r := s.callAs(person(who), "fn-ideas-search", cognition.Values{"text": "lighthouse"}); strings.Contains(fmt.Sprint(r), "hotel") || what == "" && strings.Contains(fmt.Sprint(r), "stamps") {
			t.Errorf("the tool gave %d %v", who, r)
		}
		if r := s.callAs(person(who), "fn-ideas-get", cognition.Values{"id": secret}); strings.Contains(fmt.Sprint(r), "harbour") {
			t.Errorf("the tool gave %d %v", who, r)
		}
		if s.read(who, secret) != nil || s.open(who, private) != nil {
			t.Errorf("%d reads what is private", who)
		}
		for _, e := range []string{"idea", "ideaCatalog", "ideaPlace", "ideaLink", "ideaReach", "ideaPerson", "ideaImport", "ideaApart", "ideaThreads", "ideaSorting"} {
			found, err := data.Find(person(who), s.data, data.Query{Entity: e})
			raw, _ := json.Marshal(found)
			if err == nil && (strings.Contains(string(raw), secret) || strings.Contains(string(raw), private) || strings.Contains(string(raw), "hotel")) {
				t.Errorf("%d reads the %s records %s", who, e, raw)
			}
		}
	}
	sees(owner, "")
	sees(bo, "")
	s.refused(bo, "catalog.put", private, map[string]any{"idea": secret}, "no catalog")
	s.refused(owner, "catalog.share", private, map[string]any{"everyone": "read"}, "no catalog")
	s.refused(owner, "link.set", secret, map[string]any{"to": shown}, "no idea")

	s.as(ana, "catalog.share", shared, map[string]any{"people": map[string]any{fmt.Sprint(bo): "read"}})
	until(t, "bo reads the stamps", func() bool { return s.read(bo, shown) != nil })
	until(t, "bo finds the shelf", func() bool { return titles(s.open(bo, shared).Ideas) == "Lighthouse stamps" })
	sees(bo, "Lighthouse stamps")
	sees(owner, "")
	want(t, "bo's shelves", s.names(bo), "Shared")
	if w := s.read(bo, shown); len(w.Catalogs) != 1 || w.Catalogs[0].Name != "Shared" || w.Mine {
		t.Errorf("bo learns of %+v", w.Catalogs)
	}
	if c := s.open(bo, shared).Catalog; len(c.Readers) != 0 || c.Adds {
		t.Errorf("bo learns who else reads it: %+v", c)
	}
	s.refused(bo, "idea.set", shown, map[string]any{"title": "x"}, "no idea")

	// To add to: bo's idea is read by ana, and stays bo's
	mine := s.idea(bo, map[string]any{"title": "Tin whistles"})
	s.refused(bo, "catalog.put", shared, map[string]any{"idea": mine}, "to read")
	s.as(ana, "catalog.share", shared, map[string]any{"people": map[string]any{fmt.Sprint(bo): "add"}})
	s.as(bo, "catalog.put", shared, map[string]any{"idea": mine, "before": shown})
	want(t, "ana's shelf", titles(s.open(ana, shared).Ideas), "Tin whistles, Lighthouse stamps")
	s.refused(ana, "idea.set", mine, map[string]any{"title": "x"}, "no idea")
	s.refused(bo, "catalog.takeOff", shared, map[string]any{"idea": shown}, "owner")
	s.refused(bo, "catalog.put", shared, map[string]any{"idea": secret}, "no idea")

	// Everyone, then nobody
	s.as(ana, "catalog.share", shared, map[string]any{"everyone": "read"})
	until(t, "the Owner reads it as a member", func() bool { return s.read(owner, shown) != nil && s.read(owner, mine) != nil })
	s.as(ana, "catalog.takeOff", shared, map[string]any{"idea": shown})
	until(t, "the stamps are private again", func() bool { return s.read(owner, shown) == nil && s.read(bo, shown) == nil })
	s.as(ana, "catalog.share", shared, map[string]any{"everyone": "none", "people": map[string]any{fmt.Sprint(bo): "none"}})
	until(t, "ana and bo part", func() bool { return s.read(owner, mine) == nil && s.open(bo, shared) == nil })
	sees(bo, "")
	sees(owner, "")
	until(t, "nothing is left to work out", func() bool {
		n := 0
		for _, j := range s.allJobs() {
			if j.Status != "done" {
				n++
			}
		}
		return n == 0
	})
	// What the jobs kept for an administrator names no idea or shelf
	for _, j := range s.allJobs() {
		raw, _ := json.Marshal(j)
		if strings.Contains(string(raw), "Lighthouse") || strings.Contains(string(raw), "Private") {
			t.Errorf("a job tells %s", raw)
		}
	}
	for _, run := range s.traces() {
		if strings.Contains(run, "Lighthouse") || strings.Contains(run, "Tin whistles") || strings.Contains(run, "Private") || strings.Contains(run, "harbour") {
			t.Errorf("a job's trace tells %s", run)
		}
	}
}

// A deleted idea is kept 30 days, then goes with its places and links.
func TestDeleted(t *testing.T) {
	s := newStack(t)
	a, b := s.idea(ana, map[string]any{"title": "Kept"}), s.idea(ana, map[string]any{"title": "Old"})
	c := s.catalog(ana, "Shelf")
	s.as(ana, "catalog.put", c, map[string]any{"idea": a})
	s.as(ana, "catalog.put", c, map[string]any{"idea": b})
	s.as(ana, "link.set", a, map[string]any{"to": b})
	s.refused(bo, "idea.delete", a, nil, "no idea")
	s.as(ana, "idea.delete", a, nil)
	want(t, "on the shelf", titles(s.open(ana, c).Ideas), "Old")
	want(t, "in the list", s.list(ana, nil), "Old")
	var gone struct {
		Ideas    []card
		Catalogs []shelf
	}
	s.ask(ana, "deleted", map[string]any{}, &gone)
	want(t, "deleted", titles(gone.Ideas), "Kept")
	s.ask(bo, "deleted", map[string]any{}, &gone)
	want(t, "bo's deleted", titles(gone.Ideas), "")
	s.refused(ana, "idea.set", a, map[string]any{"title": "x"}, "bring it back")
	s.as(ana, "idea.restore", a, nil)
	want(t, "back", titles(s.open(ana, c).Ideas), "Kept, Old")

	s.as(ana, "idea.delete", b, nil)
	s.as(ana, "idea.delete", a, nil)
	s.night(time.Now().Add(29 * 24 * time.Hour))
	s.ask(ana, "deleted", map[string]any{}, &gone)
	if len(gone.Ideas) != 2 {
		t.Errorf("removed too soon: %+v", gone.Ideas)
	}
	s.as(ana, "idea.restore", a, nil)
	s.night(time.Now().Add(31 * 24 * time.Hour))
	s.ask(ana, "deleted", map[string]any{}, &gone)
	want(t, "after 30 days", titles(gone.Ideas), "")
	want(t, "what is left", titles(s.open(ana, c).Ideas), "Kept")
	for e, n := range map[string]int{"idea": 1, "ideaPlace": 1, "ideaLink": 0} {
		if found, err := data.Find(person(ana), s.data, data.Query{Entity: e}); err != nil || len(found.Records) != n {
			t.Errorf("%d %s records are left, want %d (%v)", len(found.Records), e, n, err)
		}
	}
}

// A thousand ideas and more list and search without a pause.
func TestMany(t *testing.T) {
	s := newStack(t)
	c := s.catalog(ana, "Everything")
	const many = 2000
	start := time.Now()
	for i := range many {
		id := s.idea(ana, map[string]any{"title": fmt.Sprintf("Idea %d", i), "body": strings.Repeat("some words about it ", 20), "tags": []string{fmt.Sprintf("t%d", i%10)}})
		if i%10 == 0 {
			s.as(ana, "catalog.put", c, map[string]any{"idea": id})
		}
	}
	t.Logf("%d ideas caught in %s", many, time.Since(start))
	quick := func(what string, read func()) {
		t.Helper()
		read() // the first read loads the index
		start := time.Now()
		read()
		took := time.Since(start)
		t.Logf("%s took %s", what, took)
		if took > time.Second {
			t.Errorf("%s took %s", what, took)
		}
	}
	var out cards
	quick("the first page", func() { s.ask(ana, "list", map[string]any{}, &out) })
	if len(out.Ideas) != 50 || out.Next == "" {
		t.Errorf("a page has %d ideas", len(out.Ideas))
	}
	quick("a tag", func() { s.ask(ana, "list", map[string]any{"tag": "t3"}, &out) })
	quick("loose", func() { s.ask(ana, "list", map[string]any{"loose": true}, &out) })
	quick("a shelf of 200", func() {
		if n := len(s.open(ana, c).Ideas); n != 200 {
			t.Errorf("the shelf has %d", n)
		}
	})
	until(t, "the search is open", func() bool {
		_, _, failed := s.subs.Once(person(ana), "ideas.search", json.RawMessage(`{"text":"words"}`))
		return failed == nil
	})
	// They are made searchable one after another, some behind the catching
	until(t, "the first ones are searched", func() bool {
		s.ask(ana, "search", map[string]any{"text": "3"}, &out)
		return strings.Contains(titles(out.Ideas), "Idea 3,")
	})
	quick("a search", func() { s.ask(ana, "search", map[string]any{"text": "words"}, &out) })
}

// The shelves side by side: a card per place an idea is on, the loose ones
// first, following a drag as the app's screens send it, for the one who
// shares the shelf too. A shelf only read has its cards but is not Adds.
func TestBoard(t *testing.T) {
	s := newStack(t)
	type boardCard struct {
		ID    string `json:"_id"`
		Idea  string
		Shelf string
		Title string
		Mine  bool
	}
	board := func(who uint64) (string, []shelf) {
		t.Helper()
		var out struct {
			Shelves []shelf
			Cards   []boardCard
			More    bool
		}
		s.ask(who, "board", map[string]any{}, &out)
		names := map[string]string{"loose": "loose"}
		for _, c := range out.Shelves {
			names[c.ID] = c.Name
		}
		var on []string
		for _, c := range out.Cards {
			if c.ID != c.Shelf+"_"+c.Idea {
				t.Errorf("the card of %s has the id %s", c.Title, c.ID)
			}
			on = append(on, names[c.Shelf]+": "+c.Title)
		}
		slices.Sort(on)
		return strings.Join(on, ", "), out.Shelves
	}
	if on, shelves := board(ana); on != "" || len(shelves) != 0 {
		t.Errorf("an empty board has %q and %d shelves", on, len(shelves))
	}
	makes, sells := s.catalog(ana, "Makes"), s.catalog(ana, "Sells")
	candle, soap := s.idea(ana, map[string]any{"title": "Candle"}), s.idea(ana, map[string]any{"title": "Soap"})
	s.as(ana, "catalog.put", makes, map[string]any{"idea": candle})
	on, _ := board(ana)
	want(t, "the board", on, "Makes: Candle, loose: Soap")

	s.as(ana, "catalog.share", sells, map[string]any{"people": map[string]any{fmt.Sprint(bo): "add"}})
	s.as(ana, "catalog.put", sells, map[string]any{"idea": candle, "from": makes})
	on, _ = board(ana)
	want(t, "after a drag", on, "Sells: Candle, loose: Soap")
	on, shelves := board(bo)
	want(t, "Bo's board", on, "Sells: Candle")
	if len(shelves) != 1 || !shelves[0].Adds || shelves[0].Mine {
		t.Errorf("Bo's shelves: %+v", shelves)
	}
	s.as(ana, "catalog.put", makes, map[string]any{"idea": candle})
	s.as(ana, "catalog.put", makes, map[string]any{"idea": soap, "before": candle})
	on, _ = board(ana)
	want(t, "on two shelves", on, "Makes: Candle, Makes: Soap, Sells: Candle")
	on, _ = board(owner)
	want(t, "the Owner's board", on, "")
}
