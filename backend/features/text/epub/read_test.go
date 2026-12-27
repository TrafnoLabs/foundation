package epub

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

func TestMain(m *testing.M) {
	if ChildRequested() {
		ServeChild()
	}
	os.Exit(m.Run())
}

const tinyPNG = "\x89PNG\r\n\x1a\n0000"

// zipped makes a file of names and what they hold.
func zipped(files ...string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := 0; i < len(files); i += 2 {
		w, _ := z.Create(files[i])
		_, _ = w.Write([]byte(files[i+1]))
	}
	_ = z.Close()
	return b.Bytes()
}

const package2 = `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="2.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
<dc:title>The  Tally</dc:title><dc:creator>Ruth Vale</dc:creator><dc:language>en-GB</dc:language><meta name="cover" content="pic"/>%s</metadata><manifest>
<item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/><item id="css" href="s/a.css" media-type="text/css"/><item id="pic" href="cover%%20one.png" media-type="image/png"/>
<item id="a" href="text/one.xhtml" media-type="application/xhtml+xml"/><item id="b" href="text/two.xhtml" media-type="application/xhtml+xml"/></manifest>
<spine toc="ncx"><itemref idref="a"/><itemref idref="b"/></spine></package>`

const holding = `<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`

func older(one, two, css, meta string, more ...string) []byte {
	return zipped(append([]string{"mimetype", "application/epub+zip", "META-INF/container.xml", holding, "OPS/content.opf", fmt.Sprintf(package2, meta),
		"OPS/toc.ncx", `<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/"><navMap><navPoint><navLabel><text>One: The Quay</text></navLabel><content src="text/one.xhtml"/>
<navPoint><navLabel><text>Later</text></navLabel><content src="text/one.xhtml#later"/></navPoint></navPoint><navPoint><navLabel><text>Two</text></navLabel><content src="text/two.xhtml"/></navPoint></navMap></ncx>`,
		"OPS/s/a.css", css, "OPS/cover one.png", tinyPNG, "OPS/text/one.xhtml", one, "OPS/text/two.xhtml", two}, more...)...)
}

func open(t *testing.T, raw []byte) Opened {
	t.Helper()
	o, err := Open(raw)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func page(body string) string {
	return `<?xml version="1.0" encoding="utf-8"?><!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.1//EN" "http://www.w3.org/TR/xhtml11/DTD/xhtml11.dtd"><html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><head><title/><script src="x.js"/></head><body>` + body + `</body></html>`
}

// A book of another program opens with its text, contents, links and the
// shape of its text.
func TestOpenOlderBook(t *testing.T) {
	o := open(t, older(
		page(`<div class="chapter"><h1 id="top">The Quay</h1><p class="first">The <em>tide</em> was&nbsp;out&#8212;far <span class="sc">out</span>.<a epub:type="noteref" href="two.xhtml#n1">1</a></p>
<p/><p class="c">* * *</p><div>Loose words, <b>bold</b> ones.<p>Then a paragraph.</p></div><p id="later" style="text-align: center; color:red; background:url(http://x.test/a)">Later.</p><img src="../cover%20one.png" alt="A quay"/></div>`),
		page(`<p>See <a href="one.xhtml#later">before</a>, <a href="https://a.test/?a=1&amp;b=2">elsewhere</a> and <a href="gone.xhtml">nowhere</a>.</p><ol><li id="n1">A note.</li></ol>`),
		`@import url("http://x.test/b.css"); @font-face{font-family:X;src:url(x.ttf)} body{color:#000;background:#fff} .first{text-indent:0;color:red;text-align:justify} p.c, .c > b:hover{text-align:center;margin:12pt 0} .sc{font-variant:small-caps;font-family:"Evil"} h1{font-size:9em} @media print{p{margin:0}} .x{position:fixed;text-align:expression(1)}`, ""))
	if o.Title != "The Tally" || o.Author != "Ruth Vale" || o.Language != "en-GB" || len(o.Pages) != 2 || o.Cover != "i1" || len(o.Images) != 1 {
		t.Fatalf("%q %q %q, %d pages, cover %q", o.Title, o.Author, o.Language, len(o.Pages), o.Cover)
	}
	want := `<div class="c-chapter"><h1 id="b0" class="n-top">The Quay</h1><p id="b1" class="c-first">The <em>tide</em> was` + "\u00a0" + `out—far <span class="c-sc">out</span>.<a class="noteref" href="page:1#x2">1</a></p>` +
		`<br><p id="b2" class="c-c">* * *</p><div><p id="b3">Loose words, <b>bold</b> ones.</p><p id="b4">Then a paragraph.</p></div><p id="b5" class="n-later" style="text-align:center"><span id="x1"></span>Later.</p><figure id="b6"><img src="image:i1" alt="A quay"></figure></div>`
	if o.Pages[0].HTML != want {
		t.Errorf("got\n%s\nwant\n%s", o.Pages[0].HTML, want)
	}
	want = `<p id="b0">See <a href="page:0#x1">before</a>, <a href="https://a.test/?a=1&amp;b=2" target="_blank" rel="noopener noreferrer">elsewhere</a> and <a>nowhere</a>.</p><ol><li class="n-n1"><span id="x2"></span><p id="b1">A note.</p></li></ol>`
	if got := strings.ReplaceAll(o.Pages[1].HTML, "<a >", "<a>"); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if got := fmt.Sprint(o.Contents); got != "[{One: The Quay 0  0} {Later 0 x1 1} {Two 1  0}]" {
		t.Errorf("contents %s", got)
	}
	if o.Styles != "#book .c-first{text-indent:0}\n#book p.c-c{text-align:center;margin:1.000em 0}\n#book .c-sc{font-variant:small-caps}\n" {
		t.Errorf("styles\n%s", o.Styles)
	}
	if o.Pages[0].Title != "One: The Quay" || o.Pages[0].Words != 16 || o.Pages[0].Blocks[1] != "The tide was out—far out.1" {
		t.Errorf("%q, %d words, %q", o.Pages[0].Title, o.Pages[0].Words, o.Pages[0].Blocks)
	}
}

// What Axiom writes opens again with the same words.
func TestOpenOurOwn(t *testing.T) {
	p := func(s string) prosemirror.Node {
		return prosemirror.Node{Type: "paragraph", Content: []prosemirror.Node{{Type: "text", Text: s}}}
	}
	w, err := Write(Book{Title: "Salt", Author: "Ruth Vale", Cover: []byte(tinyPNG), Chapters: []Chapter{
		{Title: "The Quay", Doc: prosemirror.Node{Type: "doc", Content: []prosemirror.Node{p("The tide was out."), p("“Nobody,” she said & left.")}}},
		{Title: "The Wall", Doc: prosemirror.Node{Type: "doc", Content: []prosemirror.Node{p("Meltwater.")}}}}})
	if err != nil {
		t.Fatal(err)
	}
	o := open(t, w.Bytes)
	if len(o.Pages) != 2 || o.Cover == "" || len(o.Contents) != 2 || o.Pages[1].Title != "The Wall" || strings.Join(o.Pages[0].Blocks, "|") != "The Quay|The tide was out.|“Nobody,” she said & left." || len(o.Warnings) > 0 {
		t.Fatalf("%+v", o)
	}
}

// A book in one long file is cut into pages an old phone can draw, at a
// heading where there is one, inside the elements that held it.
func TestLongFileIsCut(t *testing.T) {
	var b strings.Builder
	words := 0
	for c := 1; c <= 12; c++ {
		fmt.Fprintf(&b, `<h2 id="c%d">Chapter %d</h2>`, c, c)
		words += 2
		for range 400 {
			b.WriteString("<p>The tide had gone out further than anyone in the harbour remembered, and still she waited by the wall.</p>")
			words += 19
		}
	}
	o := open(t, older(page(`<div class="all">`+b.String()+`</div>`), page(`<p><a href="one.xhtml#c12">The last</a></p>`), "", ""))
	got := 0
	for i, p := range o.Pages {
		got += p.Words
		if len(p.HTML) > pageBytes+(20<<10) {
			t.Errorf("page %d is %d bytes", i, len(p.HTML))
		}
		if i < len(o.Pages)-1 && (!strings.HasPrefix(p.HTML, `<div class="c-all"><h2 id="b0"`) || !strings.HasSuffix(p.HTML, "</div>")) {
			t.Errorf("page %d begins %.60s", i, p.HTML)
		}
	}
	if len(o.Pages) != 13 || got != words+2 || !strings.Contains(o.Pages[12].HTML, "page:11#") {
		t.Errorf("%d pages of %d words, want %d: %s", len(o.Pages), got, words+2, o.Pages[len(o.Pages)-1].HTML)
	}
}

// Nothing a book holds runs, or reaches out of it.
func TestHostileBook(t *testing.T) {
	o := open(t, older(
		page(`<p onclick="alert(1)" class="a&quot;onload=x reader" id="look">Text<script>alert(2)</script></p><iframe src="https://x.test"/><img src="https://x.test/a.png"/><img src="../../../../etc/passwd"/><img src="/etc/passwd"/>
<svg onload="alert(3)"><path/></svg><a href="javascript:alert(4)">one</a><a href="data:text/html,x">two</a><form action="https://x.test"><input/><p>In a form</p></form><style>@import url(https://x.test)</style><p style="background-image:url(https://x.test);width:99999px;text-indent:1em}body{x">Last</p><object data="x"/><link rel="stylesheet" href="https://x.test/c"/>&lt;script&gt;`),
		page(`<p>Broken <b>text<p>that <script>alert(5)</script>goes on & on<img src=x onerror=alert(6)>`),
		`p{background:url(https://x.test)} a{content:"</style><script>"} </style><script>alert(7)</script>{text-align:center}`, ""))
	all := o.Styles
	for _, p := range o.Pages {
		all += p.HTML
	}
	for _, bad := range []string{"alert(", "<script", "x.test", "onclick", "onload=", "onerror", "javascript", "passwd", "iframe", "<form", "<input", "url(", "</style", "data:", "99999", `"look"`} {
		if strings.Contains(all, bad) {
			t.Errorf("%s is in\n%s", bad, all)
		}
	}
	for _, good := range []string{"Text", "In a form", "Last", "&lt;script&gt;", "goes on &amp; on"} {
		if !strings.Contains(all, good) {
			t.Errorf("%s is not in\n%s", good, all)
		}
	}
}

func TestBooksThatDoNotOpen(t *testing.T) {
	one := page("<p>Words.</p>")
	lock := func(alg string) string {
		return `<encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><enc:EncryptedData xmlns:enc="http://www.w3.org/2001/04/xmlenc#"><enc:EncryptionMethod Algorithm="` + alg + `"/></enc:EncryptedData></encryption>`
	}
	for _, x := range []struct {
		name string
		raw  []byte
		want error
	}{
		{"words", []byte("not a book"), ErrNotBook},
		{"another zip", zipped("a.txt", "hello"), ErrNotBook},
		{"no text", older(page(""), page("<p> </p>"), "", ""), ErrNotBook},
		{"locked", older(one, one, "", "", "META-INF/encryption.xml", lock("http://www.w3.org/2001/04/xmlenc#aes128-cbc")), ErrLocked},
		{"only its fonts are masked", older(one, one, "", "", "META-INF/encryption.xml", lock("http://www.idpf.org/2008/embedding")), nil},
		{"fixed pages", older(one, one, "", `<meta property="rendition:layout">pre-paginated</meta>`), ErrFixed},
		{"a document that unpacks to a gigabyte", older(page("<p>"+strings.Repeat("a", maxDoc)+"</p>"), one, "", ""), ErrTooLarge},
		{"elements a hundred thousand deep", older(page(strings.Repeat("<div>", 100000)+strings.Repeat("</div>", 100000)), one, "", ""), nil},
		{"entities within entities", older(`<!DOCTYPE x [<!ENTITY a "aaaa"><!ENTITY b "&a;&a;&a;">]><html><body><p>&b;</p></body></html>`, one, "", ""), nil},
	} {
		for _, r := range map[string]Reader{"here": InProcess, "in a child": ChildReader(os.Args[0])} {
			start := time.Now()
			if _, err := r(context.Background(), x.raw); !errors.Is(err, x.want) {
				t.Errorf("%s: %v, want %v", x.name, err, x.want)
			}
			if d := time.Since(start); d > 10*time.Second {
				t.Errorf("%s took %s", x.name, d)
			}
		}
	}
}

// A novel of 200,000 words opens in the child well under a second.
func TestNovelOpensFast(t *testing.T) {
	var ch []Chapter
	for c := range 60 {
		doc := prosemirror.Node{Type: "doc"}
		for range 170 {
			doc.Content = append(doc.Content, prosemirror.Node{Type: "paragraph", Content: []prosemirror.Node{{Type: "text", Text: "The tide had gone out further than anyone in the harbour remembered, and still she waited by the wall."}}})
		}
		ch = append(ch, Chapter{Title: fmt.Sprintf("Chapter %d", c+1), Doc: doc})
	}
	w, err := Write(Book{Title: "Long", Chapters: ch})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	o, err := ChildReader(os.Args[0])(context.Background(), w.Bytes)
	if err != nil || len(o.Pages) != 60 {
		t.Fatalf("%v, %d pages", err, len(o.Pages))
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("it took %s", d)
	} else {
		t.Logf("%s", d)
	}
}

// A novel keeps its chapters in its parts, has a page for its title, and
// says nothing of a heading inside a chapter.
func TestNovel(t *testing.T) {
	doc := func(ps ...string) prosemirror.Node {
		d := prosemirror.Node{Type: "doc"}
		for _, p := range ps {
			switch p {
			case "*":
				d.Content = append(d.Content, prosemirror.Node{Type: "horizontalRule"})
			case "#":
				d.Content = append(d.Content, prosemirror.Node{Type: "heading", Attrs: map[string]any{"level": 2.0}, Content: []prosemirror.Node{{Type: "text", Text: "A sign"}}})
			default:
				d.Content = append(d.Content, prosemirror.Node{Type: "paragraph", Content: []prosemirror.Node{{Type: "text", Text: p}}})
			}
		}
		return d
	}
	w, err := Write(Book{Title: "The Tally", Author: "Ruth Vale", Novel: true, Chapters: []Chapter{
		{Title: "Before", Doc: doc("Once.")}, {Title: "Ice", Doc: doc()},
		{Title: "The Quay", Level: 1, Above: "Chapter 1", Doc: doc("First.", "*", "Second.", "#", "Third.")}, {Title: "Thaw", Level: 1, Doc: doc("Last.")}}})
	if err != nil {
		t.Fatal(err)
	}
	if p := Check(w.Bytes); len(p) > 0 {
		t.Fatal(p)
	}
	o, err := Open(w.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range o.Contents {
		got = append(got, fmt.Sprint(e.Level, " ", e.Title))
	}
	if want := []string{"0 Before", "0 Ice", "1 Chapter 1: The Quay", "1 Thaw"}; !slices.Equal(got, want) {
		t.Errorf("contents %q, want %q", got, want)
	}
	if len(o.Pages) != 5 || !strings.Contains(o.Pages[0].HTML, "Ruth Vale") || !strings.Contains(o.Pages[3].HTML, "<hr") {
		t.Errorf("%d pages: %+v", len(o.Pages), o.Pages)
	}
	if !strings.Contains(o.Styles, "text-indent: 1.4em") && !strings.Contains(o.Styles, "text-indent:1.4em") {
		t.Errorf("styles %s", o.Styles)
	}
}
