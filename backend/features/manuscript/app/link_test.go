package manuscriptapp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/manuscript/share"
	"github.com/SgtFlame/foundation/backend/features/manuscript/story"
	"github.com/SgtFlame/foundation/backend/features/reader"
	"github.com/SgtFlame/foundation/backend/features/text/epub"
)

// A book for one reader: its parts, chapters and scenes as an EPUB, with
// nothing that is only its author's.
func TestTheBookAsEpub(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	book := s.made("createBook", cognition.Values{"title": "The Salt Road", "volume": volumeID})
	s.do("manuscript.book.set", book, map[string]any{"author": "A. Writer"})
	section := func(parent, title, kind string, texts ...string) string {
		id := s.made("createSection", cognition.Values{"parent": parent, "title": title, "kind": kind, "synopsis": "SYNOPSIS"})
		if len(texts) > 0 {
			s.save(id, paragraphs(texts...), owner)
		}
		return id
	}
	section(book, "For Mary", "matter", "With thanks.")
	part := section(book, "Ice", "part")
	one := section(part, "Low water", "chapter")
	s.save(one, `{"type":"doc","content":[{"type":"paragraph"}]}`, owner) // as a page begins
	ferry := section(one, "FERRYTITLE", "scene", "The ferry came in late.")
	section(one, "WALLTITLE", "scene", "The wall was moved again.")
	cut := section(one, "Cut", "scene", "NEVER PRINTED.")
	s.do("manuscript.section.set", cut, map[string]any{"export": false})
	two := section(part, "High water", "chapter")
	s.save(two, document(suggest("Nobody left on the ferry. ", "round-9.0", "SUGGESTED text.")), owner)
	s.do("docs.comment.add", "c1", map[string]any{"page": ferry, "body": "COMMENT", "quote": "came in", "anchor": "x"})
	until(t, "every word is counted", func() bool { return s.outline(s.args(), book).Words == 2+5+5+5 })

	open := func(o story.BookOptions) epub.Opened {
		t.Helper()
		f, _, err := story.WriteEpub(s.args(), s.storyDeps(), book, o)
		if err != nil {
			t.Fatal(err)
		}
		if p := epub.Check(f.Bytes); len(p) > 0 {
			t.Errorf("not a good book: %q", p)
		}
		b, err := epub.Open(f.Bytes)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	contents := func(b epub.Opened) (out []string) {
		for _, e := range b.Contents {
			out = append(out, fmt.Sprintf("%d %s", e.Level, e.Title))
		}
		return
	}
	whole := open(story.BookOptions{})
	if got, want := contents(whole), []string{"0 For Mary", "0 Ice", "1 Low water", "1 High water"}; !slices.Equal(got, want) || whole.Title != "The Salt Road" || whole.Author != "A. Writer" {
		t.Errorf("contents %q of %q by %q", got, whole.Title, whole.Author)
	}
	all, _ := json.Marshal(whole)
	for _, no := range []string{"NEVER", "SYNOPSIS", "COMMENT", "SUGGESTED", "FERRYTITLE", "WALLTITLE"} {
		if strings.Contains(string(all), no) {
			t.Errorf("the book holds %q", no)
		}
	}
	if i := slices.IndexFunc(whole.Pages, func(p epub.Page) bool { return strings.Contains(p.HTML, "The ferry came") }); i < 0 || strings.Count(whole.Pages[i].HTML, "<hr") != 1 || !strings.Contains(whole.Pages[i].HTML, "The wall was") {
		t.Error("the scenes of a chapter are not one page with a break between them")
	}
	some := open(story.BookOptions{Only: []string{two}})
	if got := contents(some); !slices.Equal(got, []string{"0 High water"}) {
		t.Errorf("one chapter: %q", got)
	}
	if _, _, err := story.WriteEpub(person(guest), s.storyDeps(), book, story.BookOptions{}); err == nil {
		t.Error("somebody who may not read the book got it")
	}
}

// reading is a browser at a link, with no account.
type reading struct {
	t *testing.T
	h http.Handler
}

func (r reading) do(method, path string, f url.Values) *httptest.ResponseRecorder {
	r.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(f.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.h.ServeHTTP(w, req)
	return w
}

func (s *stack) atLink() reading {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	books := reader.New(func() reader.Deps {
		return reader.Deps{Read: epub.InProcess, JetStreamFor: func(context.Context, uint64) (jetstream.JetStream, error) { return s.js, nil }}
	})
	share.Register(router, func() share.Deps { return share.Deps{Records: s.data, Files: s.files} }, books)
	return reading{s.t, router}
}

func TestReadingLink(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	book := s.made("createBook", cognition.Values{"title": "The Salt Road", "volume": volumeID})
	chapter := func(title string, texts ...string) string {
		id := s.made("createSection", cognition.Values{"parent": book, "title": title, "kind": "chapter"})
		s.save(id, paragraphs(texts...), owner)
		return id
	}
	one := chapter("Low water", "The ferry came in late.", "Nobody was on it.", "She waited.")
	two := chapter("High water", "The wall was moved.", "SECRET of the second chapter.")
	until(t, "every word is counted", func() bool { return s.outline(s.args(), book).Words == 5+4+2+4+5 })

	s.do("manuscript.book.set", book, map[string]any{"cover": s.upload(owner, "cover.png", picture(60, 96, color.RGBA{9, 90, 9, 255}, "png"))})
	token := fmt.Sprintf("b%d_%s", s.args().Principal.TenantID, strings.Repeat("Ab3_", 10)+"xyz")
	copyOf := func(chapters ...string) story.Copy {
		t.Helper()
		c, err := story.ReadingCopy(s.args(), s.storyDeps(), book, "", story.BookOptions{Only: chapters})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	args := func(c story.Copy, more map[string]any) map[string]any {
		out := map[string]any{"file": c.File, "title": c.Title, "words": c.Words, "volume": c.Volume, "book": book}
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	made := args(copyOf(one), map[string]any{"token": token, "to": "Mary", "from": "Anna", "chapters": []string{one}})
	for why, bad := range map[string]map[string]any{"a short token": {"token": "b1_abc"}, "another tenant's": {"token": "b9" + token[2:]}, "a long name": {"to": strings.Repeat("x", 101)}} {
		wrong := maps.Clone(made)
		maps.Copy(wrong, bad)
		if res := s.try("manuscript.link.make", "l1", wrong); res.Common.Code < 300 {
			t.Errorf("made with %s", why)
		}
	}
	s.do("manuscript.link.make", "l1", made)

	mine := func() story.LinkView {
		t.Helper()
		v := readStory[story.LinksView](s, s.args(), story.LinksQuery, map[string]any{"book": book})
		if v == nil || len(v.Links) != 1 {
			t.Fatalf("links %+v", v)
		}
		return v.Links[0]
	}
	if l := mine(); l.URL != "https://axiom.example.com/b/"+token || l.OpenedAt != "" || l.Newer || l.To != "Mary" || l.Words != 11 {
		t.Errorf("%+v", l)
	}
	// nobody else sees it, those who read the book too
	s.share(member, "pageMember", book)
	if v := readStory[story.LinksView](s, person(member), story.LinksQuery, map[string]any{}); v == nil || len(v.Links) != 0 {
		t.Errorf("another person sees %+v", v)
	}
	if res := s.tryAs(person(member), "manuscript.link.set", "l1", map[string]any{"ended": true}); res.Common.Code < 300 {
		t.Error("another person took it back")
	}
	s.share(guest, "pageGuest", book)
	if _, err := story.ReadingCopy(person(guest), s.storyDeps(), book, "", story.BookOptions{}); err == nil {
		t.Error("somebody who may only read the book sends it by a link")
	}

	// two steps: the link, then the button
	r := s.atLink()
	w := r.do("GET", "/b/"+token, nil)
	for _, want := range []string{"The Salt Road", "For Mary, from Anna", `href="/b/` + token + `/read/p/0">Start reading`, "Anna can see how far"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("%d: the first page lacks %q:\n%s", w.Code, want, w.Body)
		}
	}
	if w.Header().Get("X-Robots-Tag") != "noindex" {
		t.Errorf("headers %v", w.Header())
	}
	if l := mine(); l.OpenedAt != "" {
		t.Error("looking at the first page, as a message app does, counts as reading")
	}
	if w := r.do("GET", "/b/"+token+"/read/p/0", nil); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if w := r.do("GET", "/b/"+token+"/read/cover", nil); w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "image/") {
		t.Errorf("the book's own cover is not sent with it: %d", w.Code)
	}
	at := -1 // the page of the chapter
	for n := range 5 {
		if w := r.do("GET", fmt.Sprintf("/b/%s/read/p/%d", token, n), nil); strings.Contains(w.Body.String(), "She waited.") {
			at = n
		} else if strings.Contains(w.Body.String(), "SECRET") {
			t.Error("a chapter that was not sent is read")
		}
	}
	if w := r.do("POST", "/b/"+token+"/read/place", url.Values{"page": {fmt.Sprint(at)}, "block": {"3"}, "percent": {"70"}}); w.Code != 204 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	until(t, "the author sees how far", func() bool { l := mine(); return l.Percent == 70 && l.OpenedAt != "" })
	// from then on, on another phone too, the link opens there
	back := func() string { return s.atLink().do("GET", "/b/"+token, nil).Header().Get("Location") }
	if got, want := back(), fmt.Sprintf("/b/%s/read/p/%d?at=3#b3", token, at); got != want {
		t.Errorf("opens at %q, want %q", got, want)
	}

	// a new text (when a page was saved is kept to the second), with a paragraph more before the place and a chapter more
	time.Sleep(time.Second)
	s.save(one, paragraphs("The ferry came in late.", "It rained.", "Nobody was on it.", "She waited."), owner)
	until(t, "the author is told of a newer text", func() bool { return mine().Newer })
	next := copyOf(one, two)
	s.do("manuscript.link.text", "l1", map[string]any{"file": next.File, "title": next.Title, "words": next.Words, "chapters": []string{one, two}})
	if l := mine(); l.Newer || len(l.Chapters) != 2 {
		t.Errorf("after the new text: %+v", l)
	}
	if got, want := back(), fmt.Sprintf("/b/%s/read/p/%d?at=4#b4", token, at); got != want {
		t.Errorf("with a new text it opens at %q, want %q", got, want)
	}

	// the file only when its author lets it
	if w := r.do("GET", "/b/"+token+"/file", nil); w.Code != 404 {
		t.Errorf("a download not turned on: %d", w.Code)
	}
	s.do("manuscript.link.set", "l1", map[string]any{"download": true})
	if w := r.do("GET", "/b/"+token+"/file", nil); w.Code != 200 || len(epub.Check(w.Body.Bytes())) > 0 || !strings.Contains(w.Header().Get("Content-Disposition"), "The Salt Road.epub") {
		t.Errorf("the file: %d %v", w.Code, w.Header())
	}

	// a chat sends nothing to anybody, and only the pages say how far
	raw, _ := json.Marshal(map[string]any{"percent": 5, "at": "2026-12-27T00:00:00Z"})
	if res := s.bus.Execute(bus.Request{ServiceArgs: s.args(), ID: "x1", Type: "manuscript.link.read", Target: "l1", Args: raw}); res.Common.Code < 300 {
		t.Error("a person says how far the reader is")
	}
	chat := s.args()
	chat.Meta.RoundID = 9
	if res := s.tryAs(chat, "manuscript.link.set", "l1", map[string]any{"ended": true}); res.Common.Code < 300 {
		t.Error("a chat changed a link")
	}

	// taken back, or wrong, it says nothing of the book
	s.do("manuscript.link.set", "l1", map[string]any{"ended": true})
	for _, path := range []string{"/b/" + token, "/b/" + token + "/read/p/1", "/b/" + token + "/read/cover", "/b/" + token + "/file", "/b/" + token[:len(token)-1] + "q", "/b/x", "/b/b77" + token[2:]} {
		if w := r.do("GET", path, nil); w.Code != 404 || strings.Contains(w.Body.String(), "Salt") || strings.Contains(w.Body.String(), "Anna") {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	s.do("manuscript.link.set", "l1", map[string]any{"ended": false})
	if back() == "" {
		t.Error("opened again, the place is lost")
	}
}

// An EPUB from elsewhere goes by a link too, once it is seen to be one.
func TestReadingLinkOfAFile(t *testing.T) {
	s := newStack(t)
	w, err := epub.Write(epub.Book{Title: "Elsewhere", Author: "R. Vale", Chapters: []epub.Chapter{{Title: "One"}}})
	if err != nil {
		t.Fatal(err)
	}
	give := func(by uint64, name string, raw []byte) string { return s.upload(by, name, raw)["id"].(string) }
	c, err := story.ReadingCopy(s.args(), s.storyDeps(), "", give(owner, "e.epub", w.Bytes), story.BookOptions{})
	if err != nil || c.Title != "Elsewhere" || c.Author != "R. Vale" || c.File.ID == "" {
		t.Errorf("%+v %v", c, err)
	}
	if _, err := story.ReadingCopy(s.args(), s.storyDeps(), "", give(member, "e.epub", w.Bytes), story.BookOptions{}); err == nil {
		t.Error("another person's file was taken")
	}
	if _, err := story.ReadingCopy(s.args(), s.storyDeps(), "", give(owner, "e.epub", bytes.Repeat([]byte("no book "), 9)), story.BookOptions{}); err == nil {
		t.Error("a file that is no book was taken")
	}
}

// A link for anybody (forge 81n-5): each browser keeps its own place, and
// the chapters added to it later are at the same address.
func TestReadingLinkForAnybody(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	book := s.made("createBook", cognition.Values{"title": "The Salt Road", "volume": volumeID})
	chapter := func(title string, texts ...string) string {
		id := s.made("createSection", cognition.Values{"parent": book, "title": title, "kind": "chapter"})
		if len(texts) > 0 {
			s.save(id, paragraphs(texts...), owner)
		}
		return id
	}
	one := chapter("Low water", "The ferry came in late.", "Nobody was on it.", "She waited.")
	two := chapter("High water", "The wall was moved.", "SECRET of the second chapter.")
	chapter("Empty")
	until(t, "every word is counted", func() bool { return s.outline(s.args(), book).Words == 5+4+2+4+5 })

	token := fmt.Sprintf("b%d_%s", s.args().Principal.TenantID, strings.Repeat("Ab3_", 10)+"xyz")
	text := func(chapters ...string) map[string]any {
		t.Helper()
		c, err := story.ReadingCopy(s.args(), s.storyDeps(), book, "", story.BookOptions{Only: chapters})
		if err != nil {
			t.Fatal(err)
		}
		return map[string]any{"file": c.File, "title": c.Title, "words": c.Words, "chapters": chapters}
	}
	made := text(one)
	maps.Copy(made, map[string]any{"token": token, "book": book, "from": "Anna", "many": true})
	s.do("manuscript.link.make", "l1", made)
	mine := func() story.LinkView {
		t.Helper()
		v := readStory[story.LinksView](s, s.args(), story.LinksQuery, map[string]any{"book": book})
		if v == nil || len(v.Links) != 1 {
			t.Fatalf("links %+v", v)
		}
		return v.Links[0]
	}
	if l := mine(); !l.Many || len(l.Contents) != 3 || !l.Contents[0].Sent || l.Contents[1].Sent || l.Next == nil || l.Next.ID != two {
		t.Errorf("%+v", l)
	}

	// two browsers, each with its own cookies
	h := s.atLink().h
	browser := func() func(method, path string, f url.Values) *httptest.ResponseRecorder {
		kept := map[string]string{}
		return func(method, path string, f url.Values) *httptest.ResponseRecorder {
			req := httptest.NewRequest(method, path, strings.NewReader(f.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("X-Forwarded-Proto", "https")
			for k, v := range kept {
				req.AddCookie(&http.Cookie{Name: k, Value: v})
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			for _, c := range w.Result().Cookies() {
				if !c.HttpOnly || !c.Secure || !strings.HasPrefix("/b/"+token, c.Path) {
					t.Errorf("cookie %+v", c)
				}
				kept[c.Name] = c.Value
			}
			return w
		}
	}
	link := "/b/" + token
	ruth, omar := browser(), browser()
	first := ruth("GET", link, nil).Body.String()
	if !strings.Contains(first, "From Anna") || strings.Contains(first, "For you") || strings.Contains(first, "can see how far") || !strings.Contains(first, "in a cookie") {
		t.Errorf("the first page:\n%s", first)
	}
	at := -1
	for n := range 5 {
		if w := ruth("GET", fmt.Sprintf("%s/read/p/%d", link, n), nil); strings.Contains(w.Body.String(), "She waited.") {
			at = n
			if !strings.Contains(w.Body.String(), "as far as it goes for now") {
				t.Error("the last page does not say that more may come")
			}
		} else if strings.Contains(w.Body.String(), "SECRET") {
			t.Error("a chapter that was not sent is read")
		}
	}
	if w := ruth("POST", link+"/read/place", url.Values{"page": {fmt.Sprint(at)}, "block": {"3"}, "percent": {"100"}}); w.Code != 204 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if w := ruth("POST", link+"/read/look", url.Values{"size": {"7"}, "font": {"opendyslexic"}, "script": {"1"}}); w.Code != 204 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if got, want := ruth("GET", link, nil).Header().Get("Location"), fmt.Sprintf("%s/read/p/%d?at=3#b3", link, at); got != want {
		t.Errorf("opens at %q, want %q", got, want)
	}
	if w := omar("GET", link, nil); w.Code != 200 || !strings.Contains(w.Body.String(), "Start reading") {
		t.Errorf("another browser begins at somebody else's place: %d %s", w.Code, w.Header().Get("Location"))
	}
	until(t, "its sender sees that it is read, and not how far", func() bool { l := mine(); return l.OpenedAt != "" && l.Percent == 0 })

	// a chapter more at the same address, and Ruth goes on from her place
	s.do("manuscript.link.text", "l1", text(one, two))
	if l := mine(); l.Next != nil || !l.Contents[1].Sent || !strings.HasSuffix(l.URL, token) {
		t.Errorf("after one more: %+v", l)
	}
	where := ruth("GET", link, nil).Header().Get("Location")
	if want := fmt.Sprintf("%s/read/p/%d?at=3#b3", link, at); where != want {
		t.Errorf("opens at %q, want %q", where, want)
	}
	if w := ruth("GET", fmt.Sprintf("%s/read/p/%d", link, at), nil); !strings.Contains(w.Body.String(), "Next ›") || strings.Contains(w.Body.String(), "as far as it goes") || !strings.Contains(w.Body.String(), "--font:OpenDyslexic") {
		t.Errorf("no way on to the new chapter, or not in her font:\n%s", w.Body)
	}
	if w := ruth("GET", fmt.Sprintf("%s/read/p/%d", link, at+1), nil); !strings.Contains(w.Body.String(), "SECRET") {
		t.Errorf("the new chapter is not there: %d", w.Code)
	}

	// a cookie is its sender's word: nonsense in it begins the book again
	for _, bad := range []string{"%%%", "e30", "eyJwYWdlIjo5OTl9", "eyJwYWdlIjotMSwiYmxvY2siOi05fQ"} {
		req := httptest.NewRequest("GET", link, nil)
		req.AddCookie(&http.Cookie{Name: "reader_place", Value: bad})
		req.AddCookie(&http.Cookie{Name: "reader_look", Value: bad})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 200 && w.Code != 303 {
			t.Errorf("a cookie %q: %d", bad, w.Code)
		}
	}

	// for one person again, and back
	s.do("manuscript.link.set", "l1", map[string]any{"many": false, "to": "Ruth"})
	if w := browser()("GET", link, nil); mine().Many || !strings.Contains(w.Body.String(), "For Ruth, from Anna") {
		t.Errorf("for one person: %s", w.Body)
	}
}
