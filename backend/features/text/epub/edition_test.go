package epub

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/text/bookcover"
)

// published is a book with everything an edition may have.
func published(t *testing.T, design string) Book {
	cover, err := bookcover.Draw("The Salt Road", "A novel", "Anna Writer", "")
	if err != nil {
		t.Fatal(err)
	}
	url := pngURL(t)
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(url, "data:image/png;base64,"))
	line := func(s string) string { return `{"type":"paragraph","content":[{"type":"text","text":"` + s + `"}]}` }
	page := func(blocks ...string) string { return `{"type":"doc","content":[` + strings.Join(blocks, ",") + `]}` }
	img := func(place, caption string) string {
		return `{"type":"image","attrs":{"src":"` + url + `","alt":"The ferry","caption":"` + caption + `","place":"` + place + `"}}`
	}
	return Book{
		Title: "The Salt Road", Author: "Anna Writer", ID: "b1", Novel: true, Cover: cover, Modified: time.Date(2026, 12, 27, 6, 0, 0, 0, time.UTC),
		Chapters: []Chapter{
			{Title: "Ice", Doc: doc(t, page())},
			{Title: "Low water", Above: "Chapter 1", Level: 1, Picture: &Picture{Data: raw, Alt: "A compass"},
				Scenes: []SceneTitle{{"", "The ferry"}, {"s2", "The wall"}},
				Doc:    doc(t, page(line("“The ferry came in late. "), img("left", "A < caption"), img("", ""), `{"type":"horizontalRule","attrs":{"anchor":"s2"}}`, line("The wall was moved."), img("page", "The coast")))},
			{Title: "High water: a long title", Short: "High water", Level: 1, Doc: doc(t, page(line("Nobody left."), `{"type":"horizontalRule"}`, line("Then somebody did.")))},
			{Title: "An aside", Hidden: true, Level: 1, Doc: doc(t, page(line("Not in the contents.")))},
			{Title: "After", Doc: doc(t, page(line("It was over.")))},
		},
		Edition: &Edition{
			Subtitle: "A novel", Series: "Winter & Coast", Number: "2", Others: []Person{{"Bo Drawer", "ill"}, {"Cy Other", ""}}, Publisher: "Low Tide", ISBN: "978-0-306-40615-7",
			Description: "What the tide left.", Subjects: []string{"Fiction / Sea Stories", "Ferries"}, Rights: "© 2026 Anna Writer",
			Design: design, Ornament: "dots", Depth: DepthScenes, PrintContents: true, Described: true,
			Front: []Matter{
				{Kind: "title", Title: "The Salt Road", HTML: `<h1>The Salt Road</h1><p class="by">Anna Writer</p>`},
				{Kind: "dedication", Title: "Dedication", Doc: doc(t, page(line("For the ferrymen.")))},
				{Kind: "map", Title: "The coast", Listed: true, Picture: &Picture{Data: raw, Alt: "A map of the coast", Caption: "The coast in winter"}},
			},
			Back: []Matter{{Kind: "about", Title: "About the author", Headed: true, Listed: true, Doc: doc(t, page(line("Anna lives by the sea.")))}},
		},
	}
}

func entry(t *testing.T, raw []byte, name string) string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	f, err := z.Open("OEBPS/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var b bytes.Buffer
	_, _ = b.ReadFrom(f)
	return b.String()
}

func TestEdition(t *testing.T) {
	for _, design := range Designs {
		w, err := Write(published(t, design))
		if err != nil {
			t.Fatal(err)
		}
		if p := Check(w.Bytes); len(p) > 0 || len(w.Warnings) > 0 {
			t.Errorf("%s: %q %q", design, p, w.Warnings)
		}
		officialCheck(t, design, w.Bytes)
		opened, err := Open(w.Bytes)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range opened.Contents {
			got = append(got, strings.Repeat(">", e.Level)+e.Title)
		}
		want := []string{"The coast", "Ice", ">Chapter 1: Low water", ">>The ferry", ">>The wall", ">High water", "After", "About the author"}
		if !slices.Equal(got, want) {
			t.Errorf("%s: contents %q", design, got)
		}
		chapter := entry(t, w.Bytes, "chapter2.xhtml")
		for _, s := range []string{`<figure class="head">`, `<figcaption>A &lt; caption</figcaption>`, `<figure class="left">`, `<p class="break" id="s2">• • •</p>`, `<p class="image">`} {
			if !strings.Contains(chapter, s) {
				t.Errorf("%s: the chapter lacks %q:\n%s", design, s, chapter)
			}
		}
		if has := strings.Contains(chapter, `<span class="first">“T</span>he ferry`); has != (design == DesignLiterary) {
			t.Errorf("%s: a large first letter is %v:\n%s", design, has, chapter)
		}
		opf := entry(t, w.Bytes, "content.opf")
		if strings.Count(opf, `media-type="image/png"`) != 1 {
			t.Error("a picture used again is in the book twice")
		}
		// the printed contents stand before the first page they list
		if i, j, k := strings.Index(opf, `idref="front2"`), strings.Index(opf, `idref="nav"`), strings.Index(opf, `idref="front3"`); i > j || j > k || j < 0 {
			t.Errorf("the order of the first pages: %d %d %d", i, j, k)
		}
		for _, s := range []string{`urn:isbn:9780306406157`, `>Winter &amp; Coast</meta>`, `property="group-position">2<`, `>ill</meta>`, "<dc:subject>Ferries</dc:subject>", "alternativeText"} {
			if !strings.Contains(opf, s) {
				t.Errorf("the details lack %q", s)
			}
		}
	}
}

// Contents no deeper than asked, and a book of one unlisted page.
func TestContentsDepth(t *testing.T) {
	b := published(t, DesignClassic)
	b.Edition.Depth, b.Edition.PrintContents = DepthParts, false
	w, _ := Write(b)
	if nav := entry(t, w.Bytes, "nav.xhtml"); strings.Contains(nav, "Low water") || !strings.Contains(nav, "Ice") {
		t.Errorf("only the parts: %s", nav)
	}
	if strings.Contains(entry(t, w.Bytes, "content.opf"), `idref="nav"`) {
		t.Error("contents nobody wanted printed are a page")
	}
	b = Book{Title: "Short", Novel: true, Edition: &Edition{}, Chapters: []Chapter{{Title: "One", Hidden: true, Doc: b.Chapters[2].Doc}}}
	w, _ = Write(b)
	if p := Check(w.Bytes); len(p) > 0 {
		t.Error(p)
	}
	officialCheck(t, "unlisted", w.Bytes)
}

func TestISBN(t *testing.T) {
	for s, ok := range map[string]bool{"978-0-306-40615-7": true, "ISBN 9780306406157": true, "9780306406158": false, "0-306-40615-2": true, "080442957X": true, "0-306-40615-3": false, "9990306406157": false, "x": false, "": false} {
		if _, got := ISBN(s); got != ok {
			t.Errorf("%q: %v", s, got)
		}
	}
}

// officialCheck runs the W3C's EPUBCheck when EPUBCHECK_JAR names it.
func officialCheck(t *testing.T, name string, raw []byte) {
	t.Helper()
	jar := os.Getenv("EPUBCHECK_JAR")
	if jar == "" {
		return
	}
	file := filepath.Join(t.TempDir(), name+".epub")
	if to := os.Getenv("EPUBS_TO"); to != "" {
		file = filepath.Join(to, name+".epub")
	}
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("java", "-jar", jar, "--failonwarnings", file).CombinedOutput(); err != nil {
		t.Errorf("EPUBCheck on %s: %v\n%s", name, err, out)
	}
}
