package docsapp_test

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/text/docx"
	"github.com/SgtFlame/foundation/backend/features/text/epub"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice"
)

// uploads is a parse service over files held by id, reading Word
// documents in process (the service's own test reads them from uploads).
type uploads map[string][]byte

func (u uploads) ParseCSV(args parseservice.ParseCSVArgs) parseservice.ParseCSVResponse {
	return parseservice.ParseCSVResponse{Common: *args.Fail(http.StatusNotImplemented, os.ErrInvalid)}
}

func (u uploads) ParsePDF(args parseservice.ParsePDFArgs) parseservice.ParsePDFResponse {
	return parseservice.ParsePDFResponse{Common: *args.Fail(http.StatusNotImplemented, os.ErrInvalid)}
}

func (u uploads) DrawPDF(args parseservice.DrawPDFArgs) parseservice.DrawPDFResponse {
	return parseservice.DrawPDFResponse{Common: *args.Fail(http.StatusNotImplemented, os.ErrInvalid)}
}

func (u uploads) ParseText(args parseservice.ParseTextArgs) parseservice.ParseTextResponse {
	return parseservice.ParseTextResponse{Common: *args.Fail(http.StatusNotImplemented, os.ErrInvalid)}
}

func (u uploads) ParseArchive(args parseservice.ParseArchiveArgs) parseservice.ParseArchiveResponse {
	return parseservice.ParseArchiveResponse{Common: *args.Fail(http.StatusNotImplemented, os.ErrInvalid)}
}

func (u uploads) ParseDocx(args parseservice.ParseDocxArgs) parseservice.ParseDocxResponse {
	raw, ok := u[args.File]
	if !ok {
		return parseservice.ParseDocxResponse{Common: *args.Fail(http.StatusNotFound, os.ErrNotExist)}
	}
	res, err := docx.InProcess(context.Background(), raw)
	if err != nil {
		return parseservice.ParseDocxResponse{Common: *args.Fail(http.StatusBadRequest, err)}
	}
	var comments []parseservice.DocxComment
	for _, c := range res.Comments {
		comments = append(comments, parseservice.DocxComment{Author: c.Author, Date: c.Date, Text: c.Text, Quote: c.Quote})
	}
	return parseservice.ParseDocxResponse{Common: features.OK(), File: res.File, Title: res.Title, Comments: comments, Warnings: res.Warnings, Name: args.File}
}

// A Word document imports as a page, its tracked changes as suggestions
// and its comments as the page's naming their Word author; the page
// exports as Word (with its open comments), Markdown and an EPUB book of
// it and its subpages (forge 35d-1).
func TestWordImportAndExport(t *testing.T) {
	s := newStack(t)
	raw, err := os.ReadFile("../../text/docx/testdata/docx/tracked.docx")
	if err != nil {
		t.Fatal(err)
	}
	s.parse = uploads{"tracked.docx": raw, "junk.docx": []byte("not a zip")}

	out := s.call("fn-docs-importFile", cognition.Values{"volume": volumeID, "file": map[string]any{"id": "tracked.docx", "name": "tracked.docx"}})
	page, _ := out["id"].(string)
	if page == "" {
		t.Fatalf("import: %v", out)
	}
	file, err := os.ReadFile(filepath.Join(s.volume, docs.PagesFolder, page+".doc.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(file, []byte(`"insertion"`)) || !bytes.Contains(file, []byte(`"deletion"`)) {
		t.Fatalf("tracked changes are not suggestions: %.500s", file)
	}
	if title := s.page(page)["title"]; title == "" || title == nil {
		t.Errorf("the page has no title: %v", s.page(page))
	}
	_, comments := s.comments(owner, page)
	if len(comments) == 0 || !strings.Contains(strings.Join(bodies(comments), "\n"), "(in Word)") {
		t.Fatalf("comments: %v", bodies(comments))
	}
	if out := s.call("fn-docs-importFile", cognition.Values{"volume": volumeID, "file": "junk.docx"}); out["error"] == "" || out["error"] == nil || out["id"] != nil {
		t.Fatalf("junk imported: %v", out)
	}

	d := s.deps()
	w, err := d.Export(s.args(), page, docs.FormatDocx, false)
	if err != nil {
		t.Fatal(err)
	}
	back, err := docx.Read(w.Bytes)
	if err != nil {
		t.Fatalf("the export does not read back: %v", err)
	}
	if len(back.Comments) != len(comments) || !strings.HasSuffix(w.Name, ".docx") {
		t.Errorf("exported %s with %d comments, want %d", w.Name, len(back.Comments), len(comments))
	}
	md, err := d.Export(s.args(), page, docs.FormatMarkdown, false)
	if err != nil || len(md.Bytes) == 0 || !strings.HasPrefix(md.DataURL(), "data:text/markdown") {
		t.Fatalf("markdown: %v %q", err, md.Bytes)
	}
	sub := s.create(page, "Appendix")
	_ = sub
	book, err := d.Export(s.args(), page, docs.FormatEPUB, true)
	if err != nil {
		t.Fatal(err)
	}
	if p := epub.Check(book.Bytes); len(p) > 0 {
		t.Fatalf("book problems: %v", p)
	}
	if !bytes.Contains(book.Bytes, []byte("chapter2.xhtml")) {
		t.Errorf("the book does not hold the subpage")
	}
	// A Hugo page bundle (35f-1): a draft index.md in YYYYMMDD-slug
	h, err := d.ExportWith(s.args(), page, docs.FormatHugo, false, docs.HugoOptions{Description: "Notes"})
	if err != nil || h.Bundle == nil || !strings.HasSuffix(h.Name, ".zip") || h.ContentType != "application/zip" {
		t.Fatalf("hugo: %v %+v", err, h.Name)
	}
	index := string(h.Bundle.Files[0].Data)
	if !strings.HasSuffix(h.Bundle.Files[0].Path, "/index.md") || !strings.Contains(index, "draft: true") || !strings.Contains(index, `description: "Notes"`) {
		t.Fatalf("index.md %s:\n%s", h.Bundle.Files[0].Path, index)
	}
	if _, err := d.Export(person(99), page, docs.FormatMarkdown, false); err == nil {
		t.Errorf("someone without access exported the page")
	}
}
