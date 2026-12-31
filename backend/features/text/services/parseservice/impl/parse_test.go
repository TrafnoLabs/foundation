package impl

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/records/services/filesservice"
	filesimpl "github.com/SgtFlame/foundation/backend/features/records/services/filesservice/impl"
	"github.com/SgtFlame/foundation/backend/features/services"
	"github.com/SgtFlame/foundation/backend/features/text/archive"
	"github.com/SgtFlame/foundation/backend/features/text/docx"
	"github.com/SgtFlame/foundation/backend/features/text/pdfdoc"
	"github.com/SgtFlame/foundation/backend/features/text/pdfread"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice/proxy"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice/server"
	"github.com/SgtFlame/foundation/backend/features/text/xlsx"
)

// PDFs are read in a child of the test, as a server reads them in one of its
// own.
func TestMain(m *testing.M) {
	if pdfread.ChildRequested() {
		pdfread.ServeChild()
	}
	os.Exit(m.Run())
}

const contacts = "Name;Email;Deals\nAda;ada@example.com;3\nBob;bob@example.com;1\nCyd;cyd@example.com;0\n"

func as(user uint64) features.ServiceArgs {
	p := features.LocalPrincipal()
	p.UserID = user
	return features.ServiceArgs{Ctx: context.Background(), Principal: p}
}

// The CSV a user uploaded parses in process and over NATS alike; another
// user's file is not there for them (forge 40c).
func TestParseCSV(t *testing.T) {
	ns := natsd.StartTest(t)
	store := files.New(ns.JS())
	fs := filesimpl.New(filesimpl.WithStore(store))
	tenant := features.LocalPrincipal().TenantID
	ref, err := store.Put(context.Background(), tenant, 1, "contacts.csv", "text/csv", strings.NewReader(contacts), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	real := New(WithFiles(func() filesservice.Service { return fs }))
	srv, err := server.Serve(ns.Conn(), real, services.TrustHeaders())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Stop)
	remote := proxy.New(&services.Client{NC: ns.Conn(), Caller: "test"})

	for name, svc := range map[string]parseservice.Service{"in process": real, "over NATS": remote} {
		t.Run(name, func(t *testing.T) {
			res := svc.ParseCSV(parseservice.ParseCSVArgs{ServiceArgs: as(1), File: ref.ID, Sample: 2})
			if res.Common.Code != 200 {
				t.Fatalf("parse: %+v", res.Common)
			}
			if res.Name != "contacts.csv" || res.Delimiter != ";" || !res.Header || res.Total != 3 || len(res.Rows) != 2 {
				t.Fatalf("parse: %+v", res)
			}
			if res.Columns[1].Type != "email" || res.Columns[2].Type != "number" || res.Rows[0]["Name"] != "Ada" {
				t.Fatalf("columns %+v rows %+v", res.Columns, res.Rows)
			}
			if d, ok := res.Rows[0]["Deals"].(float64); ok && d != 3 || !ok && res.Rows[0]["Deals"] != int64(3) {
				t.Fatalf("deals %#v", res.Rows[0]["Deals"])
			}
			if res := svc.ParseCSV(parseservice.ParseCSVArgs{ServiceArgs: as(2), File: ref.ID}); res.Common.Code != 404 || res.Common.ErrorCode != "file_not_found" {
				t.Fatalf("another user's file: %+v", res.Common)
			}
			if res := svc.ParseCSV(parseservice.ParseCSVArgs{ServiceArgs: as(1), Text: "n\n1\n2\n3\n", MaxRows: 2}); res.Common.Code != 413 || res.Common.ErrorCode != "too_many_rows" {
				t.Fatalf("too many rows: %+v", res.Common)
			}
			if res := svc.ParseCSV(parseservice.ParseCSVArgs{ServiceArgs: as(1), Text: "a,b\n1,2\n"}); res.Common.Code != 200 || res.Rows[0]["b"] == nil {
				t.Fatalf("inline: %+v", res)
			}
		})
	}
}

// An Excel file is read as CSV is, its first sheet as the table (forge 30p-4).
func TestParseExcel(t *testing.T) {
	ns := natsd.StartTest(t)
	store := files.New(ns.JS())
	raw, err := os.ReadFile("../../../xlsx/testdata/budget.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	up := func(b []byte) string {
		ref, err := store.Put(context.Background(), features.LocalPrincipal().TenantID, 1, "budget.xlsx", "", bytes.NewReader(b), 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		return ref.ID
	}
	fs := filesimpl.New(filesimpl.WithStore(store))
	svc := New(WithFiles(func() filesservice.Service { return fs }), WithXlsx(xlsx.InProcess{}))
	res := svc.ParseCSV(parseservice.ParseCSVArgs{ServiceArgs: as(1), File: up(raw)})
	if res.Common.Code != 200 || !res.Header || res.Columns[0].Name != "Line" || res.Rows[0]["Line"] != "Rent" || fmt.Sprint(res.Rows[0]["Jan"]) != "1300" {
		t.Fatalf("the workbook: %+v", res)
	}
	if res := svc.ParseCSV(parseservice.ParseCSVArgs{ServiceArgs: as(1), File: up([]byte("PK\x03\x04 not really"))}); res.Common.Code != 400 {
		t.Fatalf("a broken file: %+v", res.Common)
	}
}

// A Word document a user uploaded reads into a document file with its
// comments, in process and over NATS; a file that is not one is refused
// (forge 35d-1).
func TestParseDocx(t *testing.T) {
	ns := natsd.StartTest(t)
	store := files.New(ns.JS())
	fs := filesimpl.New(filesimpl.WithStore(store))
	tenant := features.LocalPrincipal().TenantID
	raw, err := os.ReadFile("../../../docx/testdata/docx/tracked.docx")
	if err != nil {
		t.Fatal(err)
	}
	ref, err := store.Put(context.Background(), tenant, 1, "tracked.docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", bytes.NewReader(raw), 1<<24)
	if err != nil {
		t.Fatal(err)
	}
	bad, err := store.Put(context.Background(), tenant, 1, "bad.docx", "application/octet-stream", strings.NewReader("not a zip"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	real := New(WithFiles(func() filesservice.Service { return fs }), WithDocx(docx.InProcess), WithMaxBytes(docx.MaxBytes))
	srv, err := server.Serve(ns.Conn(), real, services.TrustHeaders())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Stop)
	remote := proxy.New(&services.Client{NC: ns.Conn(), Caller: "test"})
	for name, svc := range map[string]parseservice.Service{"in process": real, "over NATS": remote} {
		t.Run(name, func(t *testing.T) {
			res := svc.ParseDocx(parseservice.ParseDocxArgs{ServiceArgs: as(1), File: ref.ID})
			if res.Common.Code != 200 {
				t.Fatalf("parse: %+v", res.Common)
			}
			if res.Name != "tracked.docx" || len(res.Comments) == 0 || !bytes.Contains(res.File, []byte(`"format":1`)) {
				t.Fatalf("parse: name %q comments %v file %.200s", res.Name, res.Comments, res.File)
			}
			if !bytes.Contains(res.File, []byte(`"insertion"`)) && !bytes.Contains(res.File, []byte(`"deletion"`)) {
				t.Fatalf("tracked changes were not kept as suggestions: %.400s", res.File)
			}
			if res := svc.ParseDocx(parseservice.ParseDocxArgs{ServiceArgs: as(2), File: ref.ID}); res.Common.Code != 404 {
				t.Fatalf("another user's file: %+v", res.Common)
			}
			if res := svc.ParseDocx(parseservice.ParseDocxArgs{ServiceArgs: as(1), File: bad.ID}); res.Common.Code != 400 || res.Common.ErrorCode != "docx_unreadable" {
				t.Fatalf("not a Word document: %+v", res.Common)
			}
		})
	}
}

// Text and Markdown files become documents, and a zip's files the
// caller's own uploads, in process and over NATS alike (forge 81a-3).
func TestParseTextAndArchive(t *testing.T) {
	ns := natsd.StartTest(t)
	store := files.New(ns.JS())
	fs := filesimpl.New(filesimpl.WithStore(store))
	tenant := features.LocalPrincipal().TenantID
	put := func(name string, b []byte) string {
		t.Helper()
		ref, err := store.Put(context.Background(), tenant, 1, name, "application/octet-stream", bytes.NewReader(b), 1<<26)
		if err != nil {
			t.Fatal(err)
		}
		return ref.ID
	}
	var zipped bytes.Buffer
	z := zip.NewWriter(&zipped)
	long := strings.Repeat("A line of the book. ", 40000) // more than one part, and more than one NATS message
	for _, f := range [][2]string{{"Salt Road/1.txt", long}, {"Salt Road/map.png", "png"}} {
		w, err := z.Create(f[0])
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(f[1]))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	plain, md, bin, archived := put("a.txt", []byte("Chapter One\n\nShe said \x93no\x94.")), put("b.md", []byte("# One\n\nHe *ran*.")), put("c.txt", []byte("a\x00b")), put("Salt Road.zip", zipped.Bytes())
	real := New(WithFiles(func() filesservice.Service { return fs }), WithZip(archive.InProcess))
	srv, err := server.Serve(ns.Conn(), real, services.TrustHeaders())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Stop)
	remote := proxy.New(&services.Client{NC: ns.Conn(), Caller: "test"})
	for name, svc := range map[string]parseservice.Service{"in process": real, "over NATS": remote} {
		t.Run(name, func(t *testing.T) {
			res := svc.ParseText(parseservice.ParseTextArgs{ServiceArgs: as(1), File: plain})
			if res.Common.Code != 200 || res.Name != "a.txt" || !strings.Contains(string(res.File), "She said “no”.") {
				t.Fatalf("text: %+v %s", res.Common, res.File)
			}
			if res := svc.ParseText(parseservice.ParseTextArgs{ServiceArgs: as(1), File: md}); !strings.Contains(string(res.File), `"heading"`) || !strings.Contains(string(res.File), `"italic"`) {
				t.Fatalf("markdown: %+v %s", res.Common, res.File)
			}
			if res := svc.ParseText(parseservice.ParseTextArgs{ServiceArgs: as(1), File: bin}); res.Common.Code != 400 {
				t.Fatalf("not text: %+v", res.Common)
			}
			if res := svc.ParseText(parseservice.ParseTextArgs{ServiceArgs: as(2), File: plain}); res.Common.Code != 404 {
				t.Fatalf("another user's file: %+v", res.Common)
			}
			a := svc.ParseArchive(parseservice.ParseArchiveArgs{ServiceArgs: as(1), File: archived, Extensions: []string{".txt"}})
			if a.Common.Code != 200 || a.Name != "Salt Road.zip" || len(a.Files) != 2 || a.Files[1].Why != "kind" || a.Files[0].File == nil || a.Files[0].File.Size != int64(len(long)) {
				t.Fatalf("zip: %+v", a)
			}
			one := svc.ParseText(parseservice.ParseTextArgs{ServiceArgs: as(1), File: a.Files[0].File.ID})
			if one.Common.Code != 200 || one.Name != "1.txt" || strings.Count(string(one.File), "A line of the book.") != 40000 {
				t.Fatalf("a file of the zip: %+v, %d bytes", one.Common, len(one.File))
			}
			if a := svc.ParseArchive(parseservice.ParseArchiveArgs{ServiceArgs: as(2), File: archived}); a.Common.Code != 404 {
				t.Fatalf("another user's zip: %+v", a.Common)
			}
			if a := svc.ParseArchive(parseservice.ParseArchiveArgs{ServiceArgs: as(1), File: plain}); a.Common.Code != 400 || a.Common.ErrorCode != "zip_unreadable" {
				t.Fatalf("not a zip: %+v", a.Common)
			}
		})
	}
}

// A PDF somebody uploaded is read and drawn in process and over NATS alike,
// in a child of the test (forge 84b-1).
func TestParsePDF(t *testing.T) {
	ns := natsd.StartTest(t)
	store := files.New(ns.JS())
	fs := filesimpl.New(filesimpl.WithStore(store))
	raw, err := pdfdoc.PDF(pdfdoc.Doc{Title: "Lease", Blocks: []pdfdoc.Block{{Type: "text", Text: "The rent is due on the first."}}})
	if err != nil {
		t.Fatal(err)
	}
	ref, err := store.Put(context.Background(), features.LocalPrincipal().TenantID, 1, "lease.pdf", "application/pdf", bytes.NewReader(raw), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	real := New(WithFiles(func() filesservice.Service { return fs }))
	srv, err := server.Serve(ns.Conn(), real, services.TrustHeaders())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Stop)
	for name, svc := range map[string]parseservice.Service{"in process": real, "over NATS": proxy.New(&services.Client{NC: ns.Conn(), Caller: "test"})} {
		t.Run(name, func(t *testing.T) {
			res := svc.ParsePDF(parseservice.ParsePDFArgs{ServiceArgs: as(1), File: ref.ID})
			if res.Common.Code != 200 || res.Name != "lease.pdf" {
				t.Fatalf("parse: %+v %q", res.Common, res.Name)
			}
			if d, err := res.Doc(); err != nil || d.Count != 1 || !strings.Contains(d.Text(), "The rent is due on the first.") || len(d.Pages[0].Lines[0].Words) == 0 {
				t.Errorf("%+v %v", d, err)
			}
			if res := svc.DrawPDF(parseservice.DrawPDFArgs{ServiceArgs: as(1), File: ref.ID, Drawing: pdfread.Drawing{Width: 400}}); res.Common.Code != 200 || !bytes.HasPrefix(res.Picture, []byte("\x89PNG")) {
				t.Errorf("draw: %+v, %d bytes", res.Common, len(res.Picture))
			}
			if res := svc.ParsePDF(parseservice.ParsePDFArgs{ServiceArgs: as(2), File: ref.ID}); res.Common.Code != 404 {
				t.Errorf("another user's file: %+v", res.Common)
			}
			if res := svc.ParsePDF(parseservice.ParsePDFArgs{ServiceArgs: as(1), Content: []byte("no")}); res.Common.Code != 400 || res.Common.ErrorCode != "not_a_pdf" {
				t.Errorf("no PDF: %+v", res.Common)
			}
		})
	}
}
