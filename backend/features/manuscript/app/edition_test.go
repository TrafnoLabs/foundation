package manuscriptapp_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/manuscript/share"
	"github.com/SgtFlame/foundation/backend/features/manuscript/story"
	"github.com/SgtFlame/foundation/backend/features/reader"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/SgtFlame/foundation/backend/features/text/epub"
)

func picture(w, h int, c color.RGBA, as string) []byte {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range m.Pix {
		m.Pix[i] = []uint8{c.R, c.G, c.B, 255}[i%4]
	}
	var b bytes.Buffer
	if as == "png" {
		_ = png.Encode(&b, m)
	} else {
		_ = jpeg.Encode(&b, m, nil)
	}
	return b.Bytes()
}

func (s *stack) edition(as features.ServiceArgs, book, id string) *story.EditionView {
	s.t.Helper()
	return readStory[story.EditionView](s, as, story.EditionQuery, map[string]any{"book": book, "edition": id})
}

// kept is the bytes of an edition's newest file.
func (s *stack) kept(v *story.EditionView) []byte {
	s.t.Helper()
	if len(v.Files) == 0 {
		s.t.Fatal("no file was kept")
	}
	f, _, ok, err := s.files.Open(s.t.Context(), s.args().Principal.TenantID, v.Files[0].File["id"].(string))
	if err != nil || !ok {
		s.t.Fatal(ok, err)
	}
	defer f.Close()
	raw, _ := io.ReadAll(f)
	return raw
}

// unzipped is everything in a file as one text, with the names of its parts.
func unzipped(t *testing.T, raw []byte) (string, []string) {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	var names []string
	for _, f := range z.File {
		r, _ := f.Open()
		b, _ := io.ReadAll(r)
		r.Close()
		all.Write(b)
		names = append(names, f.Name)
	}
	return all.String(), names
}

func has(list []story.Advice, kind string) bool {
	return slices.ContainsFunc(list, func(a story.Advice) bool { return a.Kind == kind })
}

// A planted book with a cover, a map, pictures in three chapters and pages
// around it, published, changed and published again.
func TestPublishABook(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	series := s.made("createSeries", cognition.Values{"title": "Tides", "volume": volumeID})
	book := s.made("createBook", cognition.Values{"title": "The Salt Road", "series": series})
	s.do("manuscript.book.set", book, map[string]any{"author": "A. Writer", "number": "2"})
	other := s.made("createBook", cognition.Values{"title": "The Glass Shore", "series": series})
	section := func(parent, title, kind, doc string) string {
		id := s.made("createSection", cognition.Values{"parent": parent, "title": title, "kind": kind, "synopsis": "SYNOPSIS"})
		if doc != "" {
			s.save(id, doc, owner)
		}
		return id
	}
	drawn := func(c color.RGBA, attrs string) string {
		return fmt.Sprintf(`{"type":"image","attrs":{"src":"data:image/png;base64,%s"%s}}`, base64.StdEncoding.EncodeToString(picture(40, 30, c, "png")), attrs)
	}
	with := func(text string, nodes ...string) string {
		return `{"type":"doc","content":[` + strings.Join(append([]string{`{"type":"paragraph","content":[{"type":"text","text":"` + text + `"}]}`}, nodes...), ",") + `]}`
	}
	red, green, blue, gone := color.RGBA{200, 1, 1, 255}, color.RGBA{1, 200, 1, 255}, color.RGBA{1, 1, 200, 255}, color.RGBA{9, 9, 9, 255}
	one := section(book, "Low water", "chapter", "")
	section(one, "The ferry", "scene", with("The ferry came in late.", drawn(red, `,"alt":"A ferry","caption":"The last ferry"`)))
	section(one, "New scene", "scene", with("The wall was moved again."))
	two := section(book, "High water", "chapter", with("Nobody was left.", drawn(green, `,"alt":"A wall","place":"right"`)))
	three := section(book, "Slack", "chapter", with("Then it was still.", drawn(blue, "")))
	cut := section(book, "CUTCHAPTER", "chapter", with("NEVER PRINTED.", drawn(gone, `,"alt":"GONEPICTURE"`)))
	s.do("manuscript.section.set", cut, map[string]any{"export": false})
	elsewhere := section(other, "The shore", "chapter", with("Glass, all the way down."))
	s.do("docs.comment.add", "c1", map[string]any{"page": two, "body": "COMMENTED", "quote": "Nobody", "anchor": "x"})
	until(t, "every word is counted", func() bool { return s.outline(s.args(), book).Words >= 17 })

	if v := s.edition(s.args(), book, ""); v == nil || v.ID != "" || len(v.Editions) != 0 {
		t.Fatalf("before any: %+v", v)
	}
	first := s.made("newEdition", cognition.Values{"book": book})
	v := s.edition(s.args(), book, "")
	if v.ID != first || v.Editions[0].Name != "First edition" || v.Else["series"] != "Tides" || v.Else["number"] != "2" || v.Else["author"] != "A. Writer" {
		t.Fatalf("%q %+v", first, v)
	}
	on := func(list []story.MatterView) (out []string) {
		for _, m := range list {
			if m.On {
				out = append(out, m.Kind)
			}
		}
		return
	}
	if got := on(v.Front); !slices.Equal(got, []string{"title", "copyright"}) || len(on(v.Back)) != 0 || len(v.Front) != 6 || !v.Front[1].Made || !strings.Contains(v.Front[1].Text, "© ") {
		t.Errorf("a first edition begins with %v, %+v", got, v.Front)
	}
	lines := func(v *story.EditionView) (out []string) {
		for _, l := range v.Contents {
			if l.Shown && !l.Hidden {
				out = append(out, fmt.Sprintf("%d %s%s", l.Level, l.Title, map[bool]string{true: "/" + l.Short}[l.Short != ""]))
			}
		}
		return
	}
	if got := lines(v); !slices.Equal(got, []string{"0 Low water", "0 High water", "0 Slack"}) {
		t.Errorf("contents %q", got)
	}
	if !has(v.Advice, "cover") || !has(v.Advice, "described") || !has(v.Advice, "description") || v.Stops != 0 || len(v.Pictures) != 1 || len(v.Pictures[0].Scenes) != 3 {
		t.Errorf("advice %+v, pictures %+v", v.Advice, v.Pictures)
	}

	// its cover, pages, contents and details
	small := s.upload(owner, "cover.jpg", picture(400, 640, red, "jpeg"))
	s.do("manuscript.edition.set", first, map[string]any{"cover": small, "subtitle": "A novel of the tides", "others": "Illustrator: Jo Drawer", "isbn": "9780306406158", "description": "Salt & water.", "subjects": "Fiction\nThe sea", "design": "literary", "printed": true, "depth": "scenes", "ornament": "dots"})
	v = s.edition(s.args(), book, first)
	if v.Stops != 1 || v.Advice[0].Kind != "isbn" || !strings.Contains(fmt.Sprint(v.Advice), "400 by 640") {
		t.Errorf("a mistyped ISBN and a small cover: %+v", v.Advice)
	}
	if out := s.call("fn-manuscript-makeEpub", cognition.Values{"edition": first}); !strings.Contains(fmt.Sprint(out["error"]), "ISBN") {
		t.Errorf("a file was made in spite of it: %v", out)
	}
	s.do("manuscript.edition.set", first, map[string]any{"isbn": "9780306406157", "cover": s.upload(owner, "cover.jpg", picture(1600, 2560, red, "jpeg")), "entry": map[string]any{"section": two, "title": "High"}})
	s.do("manuscript.edition.set", first, map[string]any{"entry": map[string]any{"section": three, "hide": true}})
	page := func(list []story.MatterView, kind string) string {
		return list[slices.IndexFunc(list, func(m story.MatterView) bool { return m.Kind == kind })].ID
	}
	body := func(text string) map[string]any {
		var doc map[string]any
		_ = json.Unmarshal([]byte(with(text)), &doc)
		return doc
	}
	s.do("manuscript.matter.set", page(v.Front, "dedication"), map[string]any{"on": true, "body": body("For Mary.")})
	s.do("manuscript.matter.set", page(v.Front, "map"), map[string]any{"on": true, "title": "The coast", "picture": s.upload(owner, "map.png", picture(300, 200, color.RGBA{77, 77, 77, 255}, "png")), "alt": "A map of the coast"})
	s.do("manuscript.matter.set", page(v.Back, "also"), map[string]any{"on": true})
	s.do("manuscript.matter.set", page(v.Back, "excerpt"), map[string]any{"on": true, "from": elsewhere})
	s.do("manuscript.matter.set", page(v.Back, "about"), map[string]any{"on": true}) // nothing on it yet
	s.do("manuscript.edition.picture", first, map[string]any{"section": two, "picture": s.upload(owner, "o.png", picture(60, 20, color.RGBA{5, 50, 5, 255}, "png")), "alt": "A wave"})
	s.do("manuscript.matter.add", "mine", map[string]any{"edition": first, "side": "back", "title": "A word on salt"})
	s.do("manuscript.matter.set", "mine", map[string]any{"body": body("It is not all the same.")})
	s.do("manuscript.matter.place", "mine", map[string]any{"side": "back"})
	s.do("manuscript.matter.place", page(v.Front, "dedication"), map[string]any{"side": "front", "after": page(v.Front, "title")})
	v = s.edition(s.args(), book, first)
	if got := on(v.Front); !slices.Equal(got, []string{"title", "dedication", "copyright", "map"}) {
		t.Errorf("in front: %v", got)
	}
	if got := on(v.Back); !slices.Equal(got, []string{"page", "about", "also", "excerpt"}) {
		t.Errorf("after: %v", got)
	}
	if got := lines(v); !slices.Equal(got, []string{"0 Low water", "1 The ferry", "0 High water/High"}) {
		t.Errorf("contents %q", got)
	}
	if len(v.Books) != 1 || v.Books[0].Title != "The Glass Shore" || len(v.Books[0].Chapters) != 1 || !has(v.Advice, "page") || v.Stops != 0 {
		t.Errorf("books %+v, advice %+v", v.Books, v.Advice)
	}

	file := s.made("makeEpub", cognition.Values{"edition": first})
	v = s.edition(s.args(), book, first)
	if len(v.Files) != 1 || v.Files[0].ID != file || !v.Files[0].Now || v.Files[0].File["name"] != "The Salt Road.epub" || v.Files[0].Words < 15 {
		t.Fatalf("files %+v", v.Files)
	}
	raw := s.kept(v)
	official(t, "planted", raw)
	b, err := epub.Open(raw)
	if err != nil {
		t.Fatal(err)
	}
	titles := func(b epub.Opened) (out []string) {
		for _, e := range b.Contents {
			out = append(out, fmt.Sprintf("%d %s", e.Level, e.Title))
		}
		return
	}
	if got, want := titles(b), []string{"0 The coast", "0 Low water", "1 The ferry", "0 High", "0 A word on salt", "0 Also by the author", "0 From The Glass Shore"}; !slices.Equal(got, want) {
		t.Errorf("contents %q, want %q", got, want)
	}
	all, names := unzipped(t, raw)
	for _, want := range []string{"For Mary.", "The last ferry", "Glass, all the way down.", "It is not all the same.", "Jo Drawer", "9780306406157", "Tides", "The Glass Shore", "Salt &amp; water."} {
		if !strings.Contains(all, want) {
			t.Errorf("the file lacks %q", want)
		}
	}
	for _, no := range []string{"NEVER PRINTED", "CUTCHAPTER", "GONEPICTURE", "SYNOPSIS", "COMMENTED", string(picture(40, 30, gone, "png")), "New scene"} {
		if strings.Contains(all, no) {
			t.Errorf("the file holds %.20q", no)
		}
	}
	if n := len(slices.DeleteFunc(slices.Clone(names), func(n string) bool { return !strings.HasSuffix(n, ".png") && !strings.HasSuffix(n, ".jpg") })); n != 6 {
		t.Errorf("%d pictures: %q", n, names)
	}

	// a chapter moved is moved in the contents, and the file is no longer the book as it is
	s.do("docs.page.move", two, map[string]any{"parent": book, "before": one})
	until(t, "the chapter is moved", func() bool {
		v = s.edition(s.args(), book, first)
		return len(v.Contents) > 0 && v.Contents[0].ID == two
	})
	if v.Files[0].Now {
		t.Error("the file is said to be the book as it is")
	}
	s.made("makeEpub", cognition.Values{"edition": first})
	v = s.edition(s.args(), book, first)
	b, _ = epub.Open(s.kept(v))
	if got := titles(b); len(v.Files) != 2 || !slices.Equal(got[:3], []string{"0 The coast", "0 High", "0 Low water"}) {
		t.Errorf("after the move: %q", got)
	}

	// a second edition begins as the first is
	second := s.made("newEdition", cognition.Values{"book": book, "name": "With pictures"})
	w := s.edition(s.args(), book, second)
	if len(w.Editions) != 2 || w.Set["name"] != "With pictures" || w.Set["isbn"] != nil || w.Set["design"] != "literary" || len(w.Files) != 0 || !slices.Equal(on(w.Back), on(v.Back)) || fmt.Sprint(lines(w)) != fmt.Sprint(lines(v)) {
		t.Errorf("%+v", w)
	}
	if a, b := w.Set["cover"].(map[string]any)["id"], v.Set["cover"].(map[string]any)["id"]; a == b || a == "" {
		t.Errorf("the two editions share one file: %v %v", a, b)
	}
	if i := slices.IndexFunc(w.Contents, func(l story.ContentsLine) bool { return l.ID == two }); w.Contents[i].Picture == nil || w.Contents[i].Record != second+"_c_"+two {
		t.Errorf("the chapter's picture is lost: %+v", w.Contents[i])
	}
	s.do("manuscript.matter.set", page(w.Front, "dedication"), map[string]any{"body": nil})
	if v = s.edition(s.args(), book, first); v.Front[1].Text != "For Mary." {
		t.Error("a change to one edition changed the other")
	}

	// who may read the book sees it; who may not sees nothing; only who writes it publishes it
	s.share(guest, "pageGuest", book)
	if v := s.edition(person(guest), book, first); v == nil || v.ID != first {
		t.Error("a reader of the book does not see its editions")
	}
	if v := s.edition(person(member), book, first); v != nil {
		t.Errorf("somebody else sees %+v", v)
	}
	for _, c := range []struct {
		typ, target string
		args        map[string]any
	}{{"manuscript.edition.set", first, map[string]any{"subtitle": "x"}}, {"manuscript.matter.set", "mine", map[string]any{"on": false}}, {"manuscript.edition.make", "x1", map[string]any{"book": book, "values": map[string]any{}}},
		{"manuscript.matter.add", "x2", map[string]any{"edition": first, "side": "front"}}, {"manuscript.edition.remove", first, map[string]any{}}, {"manuscript.editionFile.remove", file, map[string]any{}}} {
		if res := s.tryAs(person(guest), c.typ, c.target, c.args); res.Common.Code < 300 {
			t.Errorf("a reader of the book sent %s", c.typ)
		}
	}
	if _, err := story.MakeEdition(person(guest), s.storyDeps(), first); err == nil {
		t.Error("a reader of the book published it")
	}

	// the preview is the reader's own, of the book as it is now
	gin.SetMode(gin.TestMode)
	at := func(who features.ServiceArgs) reading {
		router := gin.New()
		router.Use(rest.Middleware(rest.WithAuthenticate(func(*http.Request) (features.Principal, error) { return who.Principal, nil })))
		share.RegisterPreview(router, s.storyDeps, reader.New(func() reader.Deps {
			return reader.Deps{Read: epub.InProcess, JetStreamFor: func(context.Context, uint64) (jetstream.JetStream, error) { return s.js, nil }}
		}))
		return reading{t, router}
	}
	read := func(r reading) (string, *httptest.ResponseRecorder) {
		var all strings.Builder
		var last *httptest.ResponseRecorder
		for n := range 20 {
			w := r.do("GET", fmt.Sprintf("%s%s/p/%d", story.PreviewPath, first, n), nil)
			if n == 0 {
				last = w
			}
			if w.Code != 200 {
				break
			}
			all.WriteString(w.Body.String())
		}
		return all.String(), last
	}
	if got, w := read(at(s.args())); !strings.Contains(got, "For Mary.") || !strings.Contains(got, "ferry came in late.") {
		t.Errorf("the preview: %d", w.Code)
	}
	s.do("manuscript.matter.set", page(v.Front, "dedication"), map[string]any{"body": body("For Tom.")})
	if got, _ := read(at(s.args())); strings.Contains(got, "For Mary.") || !strings.Contains(got, "For Tom.") {
		t.Error("the preview is of an earlier text")
	}
	if _, w := read(at(person(member))); w.Code != 404 {
		t.Errorf("somebody else previews it: %d", w.Code)
	}

	// put away with its book, and gone with it
	s.do("manuscript.matter.remove", "mine", map[string]any{})
	if res := s.try("manuscript.matter.remove", page(v.Front, "map"), map[string]any{}); res.Common.Code < 300 {
		t.Error("a page every edition has was removed")
	}
	s.do("manuscript.edition.remove", second, map[string]any{})
	if v := s.edition(s.args(), book, ""); len(v.Editions) != 1 || v.ID != first {
		t.Errorf("after the second was removed: %+v", v.Editions)
	}
	if r := s.record("msMatter", second+"_title"); r != nil {
		t.Error("an edition left its pages behind")
	}
}

// official holds a file to our own check, and to W3C's EPUBCheck where
// EPUBCHECK_JAR names it.
func official(t *testing.T, name string, raw []byte) {
	t.Helper()
	if p := epub.Check(raw); len(p) > 0 {
		t.Errorf("%s: %q", name, p)
	}
	file := filepath.Join(t.TempDir(), name+".epub")
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if to := os.Getenv("EPUBS_TO"); to != "" {
		_ = os.WriteFile(filepath.Join(to, name+".epub"), raw, 0o600)
	}
	if jar := os.Getenv("EPUBCHECK_JAR"); jar != "" {
		if out, err := exec.Command("java", "-jar", jar, "--failonwarnings", file).CombinedOutput(); err != nil {
			t.Errorf("%s: %s", name, out)
		}
	}
}

// A very long book with large pictures is made well within the 3 seconds a
// page's handler may take, and its preview keeps up with its author.
func TestPublishAVeryLongBook(t *testing.T) {
	s := newStack(t)
	book := s.made("createBook", cognition.Values{"title": "The Long Count", "volume": volumeID})
	const chapters, words = 100, 3000
	text := strings.Repeat(strings.TrimSpace(strings.Repeat("Nine boats went out and ten came home. ", 12))+"\n\n", words/96)
	noise := image.NewRGBA(image.Rect(0, 0, 1600, 900))
	n := uint32(1)
	for i := range noise.Pix {
		n = n*1664525 + 1013904223
		noise.Pix[i] = byte(n>>24) | byte(255*((i%4)/3))
	}
	for i := range chapters {
		id := s.made("createSection", cognition.Values{"parent": book, "title": fmt.Sprintf("Chapter %d", i+1), "kind": "chapter", "markdown": text})
		if i%10 == 0 { // each a picture of its own, near a megabyte
			var drawn bytes.Buffer
			noise.Set(0, 0, color.RGBA{byte(i), byte(i), byte(i), 255})
			_ = jpeg.Encode(&drawn, noise, &jpeg.Options{Quality: 74 + i/10})
			s.save(id, fmt.Sprintf(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"A chart."}]},{"type":"image","attrs":{"src":"data:image/jpeg;base64,%s","alt":"A chart"}}]}`, base64.StdEncoding.EncodeToString(drawn.Bytes())), owner)
		}
	}
	first := s.made("newEdition", cognition.Values{"book": book})
	at := time.Now()
	s.made("makeEpub", cognition.Values{"edition": first})
	took := time.Since(at)
	at = time.Now()
	v := s.edition(s.args(), book, first)
	looked := time.Since(at)
	raw := s.kept(v)
	t.Logf("%d chapters: %d KB made in %s, its page read in %s", chapters, len(raw)>>10, took, looked)
	if _, names := unzipped(t, raw); len(names) < chapters {
		t.Errorf("only %d parts", len(names))
	}
	if took > 3*time.Second {
		t.Errorf("made in %s", took)
	}
}
