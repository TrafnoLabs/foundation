package pages_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-pdf/fpdf"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/kb/pages"
	"github.com/SgtFlame/foundation/backend/features/kb/reading"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	volumeimpl "github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice/impl"
	"github.com/SgtFlame/foundation/backend/features/text/docx"
	"github.com/SgtFlame/foundation/backend/features/text/pdfread"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice"
	parseimpl "github.com/SgtFlame/foundation/backend/features/text/services/parseservice/impl"
)

func TestMain(m *testing.M) {
	if pdfread.ChildRequested() {
		pdfread.ServeChild()
	}
	if docx.ChildRequested() {
		docx.ServeChild()
	}
	os.Exit(m.Run())
}

// page is a page's lines, each at a height in points.
type page struct {
	heading string
	lines   []string
	scan    bool
}

func pdf(t *testing.T, all ...page) []byte {
	t.Helper()
	doc := fpdf.New("P", "pt", "Letter", "")
	doc.SetCompression(false)
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewGray(image.Rect(0, 0, 300, 400)), nil); err != nil {
		t.Fatal(err)
	}
	doc.RegisterImageOptionsReader("scan", fpdf.ImageOptions{ImageType: "JPG"}, &jpg)
	for _, p := range all {
		doc.AddPage()
		if p.scan {
			doc.ImageOptions("scan", 0, 0, 612, 792, false, fpdf.ImageOptions{ImageType: "JPG"}, 0, "")
			continue
		}
		doc.SetFont("Helvetica", "B", 18)
		doc.Text(72, 90, p.heading)
		doc.SetFont("Helvetica", "", 11)
		for i, l := range p.lines {
			doc.Text(72, 130+float64(i)*14, l)
		}
	}
	var b bytes.Buffer
	if err := doc.Output(&b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

var contract = []page{
	{heading: "Scope", lines: []string{
		"The harbor lends the berth to the carrier for ten months. The",
		"carrier keeps the berth clean and pays for what it breaks.",
		"It may bring four ships at a time."}},
	{heading: "Termination", lines: []string{
		"This part says how the contract ends. Either party may end this",
		"agreement with ninety days' written notice. The berth is then",
		"handed back swept and empty. What is still owed is paid within thirty",
		"days, and the deposit goes back to the carrier when the harbor has",
		"looked at the berth and at what the"}},
	{heading: "", lines: []string{
		"carrier left in the sheds of the northern quay. Nothing else is owed after that."}},
	{scan: true},
}

// pictures are kept in memory.
type pictures struct {
	mu   sync.Mutex
	kept map[string][]byte
}

func (p *pictures) Get(_ context.Context, tenant uint64, key string) ([]byte, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	b, ok := p.kept[fmt.Sprint(tenant, key)]
	return b, ok
}

func (p *pictures) Put(_ context.Context, tenant uint64, key string, b []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.kept[fmt.Sprint(tenant, key)] = b
}

// counted counts what the parser is asked.
type counted struct {
	parseservice.Service
	parsed, drawn int
}

func (c *counted) ParsePDF(a parseservice.ParsePDFArgs) parseservice.ParsePDFResponse {
	c.parsed++
	return c.Service.ParsePDF(a)
}

func (c *counted) DrawPDF(a parseservice.DrawPDFArgs) parseservice.DrawPDFResponse {
	c.drawn++
	return c.Service.DrawPDF(a)
}

type desk struct {
	t     *testing.T
	base  string
	dir   string
	s     volumeservice.Service
	parse *counted
	args  features.ServiceArgs
}

func newDesk(t *testing.T) *desk {
	base := t.TempDir()
	d := &desk{t: t, base: base, dir: filepath.Join(kbservice.TenantRoot(base, 1), "legal"), parse: &counted{Service: parseimpl.New()},
		args: features.ServiceArgs{Ctx: context.Background(), Principal: features.LocalPrincipal()}}
	if err := os.MkdirAll(d.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	marker, _ := json.Marshal(volumeservice.Marker{ID: 7})
	_ = os.WriteFile(filepath.Join(d.dir, volumeservice.MarkerFile), marker, 0o644)
	store := &pictures{kept: map[string][]byte{}}
	d.s = volumeimpl.New(volumeimpl.WithRoot(base), volumeimpl.WithViewer(&pages.Viewer{
		Parse: func() parseservice.Service { return d.parse }, Pictures: func() pages.Pictures { return store }}))
	return d
}

// put is the file in the Volume, which nobody has read yet.
func (d *desk) put(content []byte) string {
	file := filepath.Join(d.dir, "Lease.pdf")
	if err := os.WriteFile(file, content, 0o644); err != nil {
		d.t.Fatal(err)
	}
	return file
}

// lines are what the reader kept of the file.
func (d *desk) lines(file string) []string {
	d.t.Helper()
	raw, err := volumeservice.ReadSource(file)
	if err != nil {
		d.t.Fatal(err)
	}
	text, err := volumeservice.TextOf("pdf", raw)
	if err != nil {
		d.t.Fatal(err)
	}
	return strings.Split(text, "\n")
}

func at() kbservice.VolumePath { return *kbservice.NewVolumePath().Folder("legal", "Lease") }

// said are the words of the pages that stand in the marks.
func (d *desk) said(marks []volumeservice.Mark) string {
	d.t.Helper()
	var out []string
	for _, m := range marks {
		r := d.s.ReadPage(volumeservice.ReadPageArgs{ServiceArgs: d.args, Path: at(), Page: m.Page})
		if r.Common.Code != 200 {
			d.t.Fatalf("page %d: %+v", m.Page, r.Common)
		}
		for _, l := range r.Lines {
			for _, w := range l.Words {
				if w[1] >= m.Box[0] && w[2] >= m.Box[1] && w[3] <= m.Box[2] && w[4] <= m.Box[3] {
					out = append(out, strings.Fields(string([]rune(l.Text)[w[0]:]))[0])
				}
			}
		}
	}
	return strings.Join(out, " ")
}

// read puts a file there and waits until a server that starts then has read it.
func read(t *testing.T, content []byte) (*desk, string) {
	t.Helper()
	d := newDesk(t)
	file := d.put(content)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	reading.New(d.base, volumeservice.NewFileEvents(), func() parseservice.Service { return parseimpl.New() }).Start(ctx)
	for end := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
		info, _ := os.Stat(file)
		if s := volumeservice.StateOf(file, info).State; s != volumeservice.Waiting && s != volumeservice.Reading {
			return d, file
		}
		if time.Now().After(end) {
			t.Fatal("the file is not read")
		}
	}
}

func (d *desk) mark(from, to int, starts, claim string) volumeservice.MarkPassageResponse {
	d.t.Helper()
	r := d.s.MarkPassage(volumeservice.MarkPassageArgs{ServiceArgs: d.args, Path: at(), Type: "pdf", StartLine: from, EndLine: to, Starts: starts, Claim: claim})
	if r.Common.Code != 200 {
		d.t.Fatalf("mark: %+v", r.Common)
	}
	return r
}

// TestMarkAPassage: a citation opens at the sentence that says what was
// claimed, or at the whole passage, and never marks something else.
func TestMarkAPassage(t *testing.T) {
	d, file := read(t, pdf(t, contract...))
	lines := d.lines(file)
	from, to := 0, 0
	for i, l := range lines {
		switch {
		case strings.HasSuffix(l, "Termination"):
			from = i + 1
		case strings.HasPrefix(l, "carrier left"):
			to = i + 1
		}
	}
	if from == 0 || to == 0 {
		t.Fatalf("text %q", lines)
	}
	starts := "# Termination This part says how"

	r := d.mark(from, to, starts, "It can be ended by either party with ninety days of written notice")
	if got := d.said(r.Sentence); r.Page != 2 || got != "Either party may end this agreement with ninety days' written notice." {
		t.Errorf("page %d, sentence %q", r.Page, got)
	}
	if got := d.said(r.Passage); !strings.HasPrefix(got, "Termination This part") || !strings.HasSuffix(got, "owed after that.") {
		t.Errorf("passage %q", got)
	}
	// Over the end of a page
	r = d.mark(from, to, starts, "The harbor gives the deposit back after it looked at the sheds of the quay [1]")
	if got := d.said(r.Sentence); r.Page != 2 || !strings.HasPrefix(got, "What is still owed") || !strings.HasSuffix(got, "northern quay.") || r.Sentence[len(r.Sentence)-1].Page != 3 {
		t.Errorf("page %d, sentence %q", r.Page, got)
	}
	// A short answer, sent with its question (forge 84d-1)
	r = d.mark(from, to, starts, "What notice does either party give to end the agreement? Ninety days, in writing")
	if got := d.said(r.Sentence); got != "Either party may end this agreement with ninety days' written notice." {
		t.Errorf("a short answer: %q", got)
	}
	// What no sentence says, and nothing said: the passage alone
	for _, claim := range []string{"Bananas are yellow", "", "the harbor and its berth"} {
		if r = d.mark(from, to, starts, claim); len(r.Sentence) != 0 || r.Page != 2 || len(r.Passage) == 0 {
			t.Errorf("claim %q: page %d, %q", claim, r.Page, d.said(r.Sentence))
		}
	}
	// Lines that hold something else now: found where it went, or nowhere
	r = d.mark(1, 3, "The berth is then handed back swept and empty. What is still owed is paid within…", "")
	if got := d.said(r.Passage); r.Page != 2 || !strings.HasPrefix(got, "The berth is then") || !strings.HasSuffix(got, "paid within") {
		t.Errorf("moved: page %d, %q", r.Page, got)
	}
	for _, gone := range []string{"Someone else's contract, which says that the moon is made of cheese", "Termination"} {
		if r = d.mark(1, 3, gone, "ninety days"); r.Page != 0 || len(r.Passage)+len(r.Sentence) != 0 {
			t.Errorf("%q is marked: %+v", gone, r)
		}
	}
	if r = d.mark(9000, 9001, starts, ""); r.Page != 0 {
		t.Errorf("lines past the end: %+v", r)
	}
}

// TestShowPages: what a viewer asks for, of an upright page and a turned one.
func TestShowPages(t *testing.T) {
	raw := pdf(t, contract...)
	raw = bytes.Replace(raw, []byte("/Type /Page\n"), []byte("/Type /Page /Rotate 90\n"), 1)
	d, _ := read(t, raw)
	o := d.s.OpenPages(volumeservice.OpenPagesArgs{ServiceArgs: d.args, Path: at()})
	if o.Common.Code != 200 || fmt.Sprint(o.Sizes) != "[[792 612] [612 792] [612 792] [612 792]]" || len(o.Version) != 64 || fmt.Sprint(o.Unread) != "[4]" {
		t.Fatalf("opened %+v", o)
	}
	for _, c := range []struct {
		query string
		page  int
	}{{"FOUR ships", 1}, {"end this agreement", 2}} { // the second over the end of a line
		f := d.s.FindInPages(volumeservice.FindInPagesArgs{ServiceArgs: d.args, Path: at(), Query: c.query})
		if len(f.Found) != 1 || f.Found[0][0].Page != c.page || !strings.EqualFold(d.said(f.Found[0]), c.query) {
			t.Fatalf("found %q: %+v", c.query, f)
		}
		// The page's ink is where the words are said to be
		p := d.s.DrawPage(volumeservice.DrawPageArgs{ServiceArgs: d.args, Path: at(), Page: c.page, Width: 700})
		img, kind, err := image.Decode(bytes.NewReader(p.Picture))
		if err != nil || kind != "png" || p.ContentType != "image/png" || img.Bounds().Dx() != 800 {
			t.Fatalf("picture %s %v %v", kind, p.ContentType, err)
		}
		m, dark, all := f.Found[0][0].Box, 0, 0
		for x := m[0] * 800 / 10000; x < m[2]*800/10000; x++ {
			for y := m[1] * img.Bounds().Dy() / 10000; y < m[3]*img.Bounds().Dy()/10000; y++ {
				all++
				if r, _, _, _ := img.At(x, y).RGBA(); r < 0x8000 {
					dark++
				}
			}
		}
		if dark*20 < all {
			t.Errorf("%q: %d of %d dark in %v", c.query, dark, all, m)
		}
	}
	if d.parse.parsed != 0 {
		t.Errorf("read again %d times, though it was kept", d.parse.parsed)
	}
	drawn := d.parse.drawn
	if p := d.s.DrawPage(volumeservice.DrawPageArgs{ServiceArgs: d.args, Path: at(), Page: 1, Width: 800}); p.Common.Code != 200 || d.parse.drawn != drawn {
		t.Errorf("a kept picture was drawn again: %+v", p.Common)
	}
	if p := d.s.DrawPage(volumeservice.DrawPageArgs{ServiceArgs: d.args, Path: at(), Page: 4}); p.ContentType != "image/jpeg" {
		t.Errorf("a scan is a %s", p.ContentType)
	}
	for _, n := range []int{0, 5, -1} {
		if p := d.s.DrawPage(volumeservice.DrawPageArgs{ServiceArgs: d.args, Path: at(), Page: n}); p.Common.Code != 404 {
			t.Errorf("page %d: %+v", n, p.Common)
		}
	}
	// Who may not read the Volume sees none of it, kept or not
	nobody := d.args
	nobody.Principal = features.AnonymousPrincipal()
	for what, code := range map[string]uint16{
		"open":    d.s.OpenPages(volumeservice.OpenPagesArgs{ServiceArgs: nobody, Path: at()}).Common.Code,
		"words":   d.s.ReadPage(volumeservice.ReadPageArgs{ServiceArgs: nobody, Path: at(), Page: 1}).Common.Code,
		"picture": d.s.DrawPage(volumeservice.DrawPageArgs{ServiceArgs: nobody, Path: at(), Page: 1, Width: 800}).Common.Code,
		"find":    d.s.FindInPages(volumeservice.FindInPagesArgs{ServiceArgs: nobody, Path: at(), Query: "berth"}).Common.Code,
		"passage": d.s.MarkPassage(volumeservice.MarkPassageArgs{ServiceArgs: nobody, Path: at(), StartLine: 1, EndLine: 2}).Common.Code,
	} {
		if code != authz.Status {
			t.Errorf("%s: %d for nobody", what, code)
		}
	}
	// Replaced: the new file's pages, at once
	d.put(pdf(t, page{heading: "Quite another", lines: []string{"One page is all there is of it now."}}))
	if o = d.s.OpenPages(volumeservice.OpenPagesArgs{ServiceArgs: d.args, Path: at()}); len(o.Sizes) != 1 || d.parse.parsed != 1 {
		t.Errorf("replaced: %+v, read %d times", o, d.parse.parsed)
	}
}

// TestAScanIsShown: a file without any text is opened from what was kept.
func TestAScanIsShown(t *testing.T) {
	d, _ := read(t, pdf(t, page{scan: true}, page{scan: true}))
	o := d.s.OpenPages(volumeservice.OpenPagesArgs{ServiceArgs: d.args, Path: at()})
	if o.Common.Code != 200 || len(o.Sizes) != 2 || d.parse.parsed != 0 {
		t.Errorf("%+v, read %d times", o, d.parse.parsed)
	}
	if r := d.mark(1, 1, "", "a"); r.Page != 0 {
		t.Errorf("marked %+v", r)
	}
}
