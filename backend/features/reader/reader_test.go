package reader

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/text/epub"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

func written(t *testing.T, title string, chapters ...[]string) []byte {
	t.Helper()
	b := epub.Book{Title: title, Author: "Ruth Vale", Cover: []byte("\x89PNG\r\n\x1a\n0000")}
	for i, ps := range chapters {
		doc := prosemirror.Node{Type: "doc"}
		for _, p := range ps {
			doc.Content = append(doc.Content, prosemirror.Node{Type: "paragraph", Content: []prosemirror.Node{{Type: "text", Text: p}}})
		}
		b.Chapters = append(b.Chapters, epub.Chapter{Title: fmt.Sprintf("Chapter %d", i+1), Doc: doc})
	}
	w, err := epub.Write(b)
	if err != nil {
		t.Fatal(err)
	}
	return w.Bytes
}

// library serves books to readers named by a header: only those a reader
// may read, as a feature that has books does.
type library struct {
	t      *testing.T
	books  map[string][]byte
	may    map[string]string // a reader's books
	opened int
	js     jetstream.JetStream
}

func (l *library) serve() http.Handler {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterAssets(r)
	s := New(func() Deps {
		return Deps{Read: epub.InProcess, JetStreamFor: func(context.Context, uint64) (jetstream.JetStream, error) { return l.js, nil }}
	})
	s.Mount(r.Group("/api/v1/x/:book"), func(c *gin.Context) (Visit, error) {
		who, book := c.GetHeader("X-User"), c.Param("book")
		if who == "" {
			return Visit{}, Refusal{Status: 401, Message: "Sign in to read this book.", Refresh: "/api/v1/renew"}
		}
		raw, ok := l.books[book]
		if !ok || !strings.Contains(l.may[who], book) {
			return Visit{}, Refusal{Status: 404, Message: "This book is not here any more."}
		}
		return Visit{Base: "/api/v1/x/" + book, Reader: who, Tenant: 7, File: book, Refresh: "/api/v1/renew", Open: func(context.Context) (io.ReadCloser, error) {
			l.opened++
			return io.NopCloser(bytes.NewReader(raw)), nil
		}}, nil
	})
	return r
}

func get(t *testing.T, h http.Handler, who, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("GET", path, nil)
	if who != "" {
		req.Header.Set("X-User", who)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func post(t *testing.T, h http.Handler, who, path, origin string, f url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("POST", path, strings.NewReader(f.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-User", who)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestReading(t *testing.T) {
	srv := natsd.StartTest(t)
	l := &library{t: t, js: srv.JS(), may: map[string]string{"u1": "tally salt", "u2": "tally", "u3": ""},
		books: map[string][]byte{"salt": []byte("not a book"),
			"tally": written(t, "The Tally", []string{"The tide was out.", "“Nobody,” she said."}, []string{"Meltwater ran.", "He didn’t look.", "The end of it."}, []string{"Snow."})}}
	h, other := l.serve(), l.serve() // two processes
	const base = "/api/v1/x/tally"

	// the first time it opens at its beginning
	if w := get(t, h, "u1", base); w.Code != 303 || w.Header().Get("Location") != base+"/p/0" {
		t.Fatalf("%d %s", w.Code, w.Header().Get("Location"))
	}
	w := get(t, h, "u1", base+"/p/0")
	page := w.Body.String()
	for _, want := range []string{`<html lang="en"`, "The tide was out.", `href="` + base + `/p/1">Next`, "Chapter 1", "--font:Literata", `<a id="prev" class="tool none">`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q:\n%s", want, page)
		}
	}
	if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'; script-src 'self';") || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("headers %v", w.Header())
	}
	if n := strings.Count(page, "<script"); n != 1 {
		t.Errorf("%d scripts", n)
	}

	// Its place is kept for its reader alone, on every device
	if w := post(t, h, "u1", base+"/place", "http://example.com", url.Values{"page": {"1"}, "block": {"2"}}); w.Code != 204 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if w := get(t, other, "u1", base); w.Header().Get("Location") != base+"/p/1?at=2#b2" {
		t.Errorf("on another device: %s", w.Header().Get("Location"))
	}
	if w := get(t, h, "u2", base); w.Header().Get("Location") != base+"/p/0" {
		t.Errorf("somebody else: %s", w.Header().Get("Location"))
	}
	var a About
	_ = json.Unmarshal(get(t, h, "u1", base+"/about").Body.Bytes(), &a)
	if a.Title != "The Tally" || !a.Cover || !a.Started || a.Percent < 40 || a.Percent > 80 {
		t.Errorf("%+v", a)
	}
	// with no script, a page asked for is the place
	get(t, h, "u2", base+"/p/2")
	if w := get(t, h, "u2", base+"/contents"); !strings.Contains(w.Body.String(), `/p/2" aria-current="true">Chapter 3`) || !strings.Contains(w.Body.String(), "Go on reading") {
		t.Errorf("contents\n%s", w.Body)
	}

	// How it looks is kept too, for every book
	look := url.Values{"font": {"opendyslexic"}, "size": {"6"}, "bold": {"1"}, "line": {"4"}, "margin": {"0"}, "align": {"justify"}, "colors": {"own"}, "back": {"#112233"}, "text": {"#223344"}, "turn": {"scroll"}, "here": {base + "/p/1"}}
	if w := post(t, h, "u1", base+"/look", "", look); w.Code != 303 || w.Header().Get("Location") != base+"/p/1" {
		t.Errorf("%d %s", w.Code, w.Header().Get("Location"))
	}
	page = get(t, other, "u1", base+"/p/1").Body.String()
	for _, want := range []string{"--font:OpenDyslexic", "--size:30px", "--weight:700", "--line:2.2", "--side:4%", "--align:justify", "--back:#112233;--text:#223344", `class="reading scroll even"`, `<p id="faint" role="status">`} {
		if !strings.Contains(page, want) {
			t.Errorf("the look lacks %q:\n%.600s", want, page)
		}
	}
	for name, f := range map[string]url.Values{
		"a style of their own": {"font": {"x;} body{"}, "size": {"99"}, "line": {"-1"}, "margin": {"x"}, "colors": {"own"}, "back": {"red;}"}, "text": {"#000000"}, "here": {"https://x.test/"}},
		"an address elsewhere": {"here": {base + "/../../../x"}},
	} {
		if w := post(t, h, "u2", base+"/look", "", f); w.Code != 303 || w.Header().Get("Location") != base {
			t.Errorf("%s: %d %s", name, w.Code, w.Header().Get("Location"))
		}
		if p := get(t, h, "u2", base+"/p/0").Body.String(); !strings.Contains(p, string(firstLook().Style())) || strings.Contains(p, "body{") || strings.Contains(p, "red;") {
			t.Errorf("%s is taken:\n%.400s", name, p)
		}
	}
	if w := post(t, h, "u1", base+"/place", "https://x.test", url.Values{"page": {"0"}, "block": {"0"}}); w.Code != 400 {
		t.Errorf("another site moves the place: %d", w.Code)
	}

	// Search finds words however they are written, and leads to them
	if p := get(t, h, "u1", base+"/search?q=DIDN%27T++look").Body.String(); !strings.Contains(p, "<mark>didn’t look</mark>") || !strings.Contains(p, base+"/p/1?at=2&amp;found=1#b2") || !strings.Contains(p, "1 place for") {
		t.Errorf("search\n%s", p)
	}
	if p := get(t, h, "u1", base+"/search?q=%3Cscript%3E").Body.String(); !strings.Contains(p, "Nothing found for “&lt;script&gt;”") {
		t.Errorf("search\n%s", p)
	}

	// Pictures, and nothing for whoever may not read
	if w := get(t, h, "u1", base+"/cover"); w.Code != 200 || w.Header().Get("Content-Type") != "image/png" {
		t.Errorf("cover %d", w.Code)
	}
	for _, path := range []string{"", "/p/0", "/i/i1", "/cover", "/about", "/book.css", "/contents", "/search?q=tide"} {
		for who, code := range map[string]int{"": 401, "u3": 404} {
			if w := get(t, h, who, base+path); w.Code != code || strings.Contains(w.Body.String(), "tide") || strings.Contains(w.Body.String(), "Tally") {
				t.Errorf("%q asks for %s: %d %s", who, path, w.Code, w.Body)
			}
		}
	}
	l.may["u2"] = "" // the message was deleted
	if w := get(t, h, "u2", base+"/p/0"); w.Code != 404 {
		t.Errorf("after it is taken back: %d", w.Code)
	}
	if w := get(t, h, "u1", "/api/v1/x/salt"); w.Code != 422 || !strings.Contains(w.Body.String(), "not an EPUB book") {
		t.Errorf("a damaged book: %d %s", w.Code, w.Body)
	}
	for _, path := range []string{"/p/3", "/p/-1", "/p/x"} {
		if w := get(t, h, "u1", base+path); w.Code != 404 {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	if l.opened != 3 { // once in each process, and the damaged one
		t.Errorf("the file was opened %d times", l.opened)
	}
}

// Nothing the page needs is newer than Safari 12, which an iPhone 8 may
// still have (it came with 11 and goes to 16).
func TestOldPhones(t *testing.T) {
	js, _ := assetFiles.ReadFile("assets/reader.js")
	css, _ := assetFiles.ReadFile("assets/reader.css")
	strip := func(b []byte) string {
		return regexp.MustCompile(`(?s)/\*.*?\*/|(?m:^\s*//[^\n]*)`).ReplaceAllString(string(b), "")
	}
	for name, x := range map[string]struct{ in, newer string }{
		"the script": {strip(js), "=>|\\b(let|const|class|async|await|import|export)\\s|`|\\?\\.|\\?\\?|\\.\\.\\.|\\bfetch\\(|Observer\\(|\\.replaceAll\\(|\\.at\\(|\\.closest\\(|\\.flat\\(|structuredClone|\\.append\\(|toggleAttribute|PointerEvent|pointerdown"},
		"the styles": {strip(css), `(^|[\s;{])(gap|row-gap|inset|aspect-ratio|scroll-snap-type|overscroll-behavior|accent-color|color-scheme)\s*:|\d(dvh|svh|lvh)\b|clamp\(|:is\(|:where\(|:has\(|:focus-visible|:focus-within|@layer|@container|color-mix|margin-inline|padding-inline|overflow:\s*clip`},
	} {
		if m := regexp.MustCompile(x.newer).FindString(x.in); m != "" {
			t.Errorf("%s uses %q", name, m)
		}
		if len(x.in) < 1000 {
			t.Errorf("%s was not read", name)
		}
	}
	// every font the styles name is there with its licence, and a chapter
	// with a font is under 300 KB
	for _, m := range regexp.MustCompile(`url\(([^)]+)\)`).FindAllStringSubmatch(string(css), -1) {
		raw, err := assetFiles.ReadFile("fonts/" + m[1])
		if err != nil || len(raw) > 40<<10 {
			t.Errorf("%s: %v, %d bytes", m[1], err, len(raw))
		}
		if _, err := assetFiles.ReadFile("fonts/" + strings.SplitN(m[1], "-", 2)[0] + "-OFL.txt"); err != nil {
			t.Error(err)
		}
	}
	r := gin.New()
	RegisterAssets(r)
	for path, code := range map[string]int{"/reader.js": 200, "/opendyslexic-latin-400-normal.woff2": 200, "/opendyslexic-OFL.txt": 200, "/reader.go": 404, "/..%2freader.go": 404} {
		if w := get(t, r, "", assets+path); w.Code != code {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
}

func TestContrast(t *testing.T) {
	for _, p := range pairs {
		if c := contrast(p.Value, p.Extra); c < 7 {
			t.Errorf("%s is %.1f to 1", p.Title, c)
		}
	}
	if c := contrast("#ffffff", "#000000"); c < 20.9 || c > 21.1 {
		t.Errorf("black on white is %.2f", c)
	}
	if !(Look{Colors: "own", Back: "#888888", Text: "#999999"}).Faint() {
		t.Error("grey on grey is not faint")
	}
}

// A place in a text that was replaced: the same paragraph, the nearest of
// those that begin alike, else as far in as it was.
func TestPlaceInANewText(t *testing.T) {
	open := func(chapters ...[]string) *opened {
		o, err := epub.Open(written(t, "The Tally", chapters...))
		if err != nil {
			t.Fatal(err)
		}
		return newOpened(o, "new")
	}
	old := open([]string{"a b c d", "e f g h", "* * *"}, []string{"i j k l", "* * *", "m n o p"})
	last := len(old.Pages) - 1
	at := func(b *opened, page, block int) Place {
		return Place{Of: "old", Page: page, Block: block, Text: b.text(page, block), Percent: b.percent(page, b.at(page, block))}
	}
	find := func(b *opened, text string) (out []int) {
		for n, p := range b.Pages {
			for k := range p.Blocks {
				if b.text(n, k) == text {
					out = append(out, n, k)
				}
			}
		}
		return
	}
	next := open([]string{"new", "a b c d", "e f g h", "* * *"}, []string{"i j k l", "new", "* * *", "m n o p"})
	for _, text := range []string{"e f g h", "m n o p"} {
		from, want := find(old, text), find(next, text)
		if got := next.moved(at(old, from[0], from[1])); got.Page != want[0] || got.Block != want[1] {
			t.Errorf("%q is at %d %d, want %v", text, got.Page, got.Block, want)
		}
	}
	stars, want := find(old, "* * *"), find(next, "* * *")
	if got := next.moved(at(old, last, stars[3])); got.Page != want[2] || got.Block != want[3] {
		t.Errorf("the second of two alike is at %d %d, want %v", got.Page, got.Block, want)
	}
	// the paragraph is gone
	if got := next.moved(Place{Of: "old", Page: last, Block: 9, Text: "cut", Percent: 99}); got.Page != last {
		t.Errorf("near the end is at %+v", got)
	}
	if got := next.moved(Place{Of: "old", Page: 40, Text: "cut"}); got.Page != 0 || got.Block != 0 {
		t.Errorf("the beginning is at %+v", got)
	}
}

// A passage is quoted as its page has it, with no script (forge 81n-2).
func TestQuoteAPassage(t *testing.T) {
	b := &opened{Opened: epub.Opened{Pages: []epub.Page{
		{Blocks: []string{"Low water"}},
		{Part: 1, Blocks: []string{"High water", "“The ferry’s late,” she  said.", "Nobody answered her."}},
	}}}
	k, text, ok := b.passageAt(1, "\"The ferry's late,\" she said.\n\nNobody answered")
	if !ok || k != 1 || text != "“The ferry’s late,” she said.\n\nNobody answered" {
		t.Errorf("%v %d %q", ok, k, text)
	}
	for _, no := range []string{"", "  ", "Low water", "The ferry was early"} {
		if _, _, ok := b.passageAt(1, no); ok {
			t.Errorf("%q is on the page", no)
		}
	}
}
