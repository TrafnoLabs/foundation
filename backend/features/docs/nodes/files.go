package docsnodes

import (
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice"
)

// Word and book files (forge 35d-1).
const (
	ReadWordID   = "docs.readWord"
	ExportPageID = "docs.exportPage"
)

func contributeFiles(reg *extensions.Registry, deps func() docs.Deps) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ReadWordID, Source: source, Order: 1300}, Title: "Read Word document", Category: "Docs",
		Description: "Reads a Word document (.docx) the run's principal uploaded into a page's document: headings, lists, checklists, quotes, code, tables with merged cells, links, footnotes, pictures, page setup, headers and footers, and tracked changes as suggestions; its comments come back beside it with what they quote. The file is read by the parse service in a limited child process, never in the server's own.",
		Example:     "Read Word document of an uploaded file, then Create page file with its document and add each comment with docs.comment.add",
		Tags:        []string{"docs", "word", "docx", "import", "file", "parse"},
		Kinds:       effectKinds, Effects: true, External: true,
		Sample: cognition.Values{"document": map[string]any{"format": 1, "doc": map[string]any{"type": "doc", "content": []any{}}}, "title": "Report", "comments": []any{}, "warnings": []any{}, "name": "report.docx", "ok": true, "error": ""},
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				{ID: "file", Name: "File", Type: "json", Description: "The uploaded file as a file field holds it, {id, name, size, contentType}, or its id"}},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("document", "Document", "json", "The document file {format: 1, doc}, for Create page file's document"),
				cognition.DataPin("title", "Title", "string", "The document's title from its properties; empty when it has none"),
				cognition.DataPin("comments", "Comments", "json", "Its comments, [{author, date, text, quote}], quote the text they were on"),
				cognition.DataPin("warnings", "Warnings", "json", "What the page could not keep, in plain words"),
				cognition.DataPin("name", "Name", "string", "The file's name"),
				cognition.DataPin("ok", "OK", "bool", "Whether the file was read"),
				cognition.DataPin("error", "Error", "string", "Why it was not read, in plain words; empty when OK")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			out := cognition.Values{"document": nil, "title": "", "comments": []any{}, "warnings": []any{}, "name": "", "ok": false, "error": ""}
			fail := func(msg string) (cognition.Values, string, error) {
				out["error"] = msg
				return out, cognition.Then, nil
			}
			d := deps()
			if d.Parse == nil {
				return fail("Word documents cannot be read here")
			}
			var id string
			switch f := in["file"].(type) {
			case string:
				id = f
			case map[string]any:
				id, _ = f["id"].(string)
			}
			if id == "" {
				return fail("no file was given")
			}
			res := d.Parse.ParseDocx(parseservice.ParseDocxArgs{ServiceArgs: x.ServiceArgs, File: id})
			if res.Common.Code >= 300 {
				msg := res.Common.Message
				if msg == "" {
					msg = "the Word document could not be read"
				}
				return fail(msg)
			}
			var doc any
			_ = json.Unmarshal(res.File, &doc)
			comments := make([]any, len(res.Comments))
			for i, c := range res.Comments {
				comments[i] = map[string]any{"author": c.Author, "date": c.Date, "text": c.Text, "quote": c.Quote}
			}
			warnings := make([]any, len(res.Warnings))
			for i, w := range res.Warnings {
				warnings[i] = w
			}
			out["document"], out["title"], out["comments"], out["warnings"], out["name"], out["ok"] = doc, res.Title, comments, warnings, res.Name, true
			return out, cognition.Then, nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ExportPageID, Source: source, Order: 1310}, Title: "Export page", Category: "Docs",
		Description: "Writes a page as a file, as the run's principal reads it: docx (a Word document with the page's open comments), markdown, epub (a book of the page and, with subpages, every subpage they may read, in the tree's order), or hugo (a Hugo page bundle: the folder YYYYMMDD-slug with index.md as a draft and its pictures, zipped, and as Changes for Commit files under Root, so a graph can commit it to a site's repository and open a pull request), or folder (docs as code: the page and its readable subpages as Markdown files in folders, <slug>/index.md for a page with subpages, zipped and as Changes under Root). Suggestions are left out, pictures from other sites too. Gives the file as a data URL for Download (PDF is the editor's print).",
		Example:     "Export page as docx for the page's id, then Download its url as its fileName",
		Tags:        []string{"docs", "export", "word", "docx", "markdown", "epub", "hugo", "folder", "docs as code", "download"},
		Kinds:       versionKinds, Effects: true, External: true,
		Config: json.RawMessage(`{"type":"object","properties":{"format":{"type":"string","enum":["docx","markdown","epub","hugo","folder"],"default":"docx","description":"The file's format when the format input is unconnected"}}}`),
		Sample: cognition.Values{"url": "data:text/markdown;base64,IyBQYWdl", "fileName": "Page.md", "contentType": "text/markdown; charset=utf-8", "size": 6, "warnings": []any{}, "changes": []any{}, "folder": "", "ok": true, "error": ""},
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("page", "Page", "string", "The page's id"),
				{ID: "format", Name: "Format", Type: "string", Optional: true, Description: "docx, markdown, epub, hugo or folder; the config's when empty"},
				{ID: "subpages", Name: "Subpages", Type: "bool", Optional: true, Description: "For epub: the readable subpages as chapters after the page"},
				{ID: "description", Name: "Description", Type: "string", Optional: true, Description: "For hugo: the front matter's description"},
				{ID: "root", Name: "Root", Type: "string", Optional: true, Description: "For hugo and folder: the folder the files go in, in Changes' paths, such as www/content/castles or docs"}},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("url", "URL", "string", "The file as a data URL, for Download"),
				cognition.DataPin("fileName", "File name", "string", "The file's name, from the page's title"),
				cognition.DataPin("contentType", "Content type", "string", "The file's media type"),
				cognition.DataPin("size", "Size", "number", "The file's size in bytes"),
				cognition.DataPin("warnings", "Warnings", "json", "What the file could not hold, in plain words"),
				cognition.DataPin("changes", "Changes", "json", "For hugo and folder: the files as Commit files' changes under Root; empty otherwise"),
				cognition.DataPin("folder", "Folder", "string", "For hugo and folder: the top folder, YYYYMMDD-slug or the page's slug"),
				cognition.DataPin("ok", "OK", "bool", "Whether the page was written"),
				cognition.DataPin("error", "Error", "string", "Why not, in plain words; empty when OK")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			out := cognition.Values{"url": "", "fileName": "", "contentType": "", "size": 0, "warnings": []any{}, "changes": []any{}, "folder": "", "ok": false, "error": ""}
			var c struct{ Format string }
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			page, _ := cognition.Get[string](in, "page")
			format, _ := cognition.Get[string](in, "format")
			if format == "" {
				format = c.Format
			}
			if format == "" {
				format = docs.FormatDocx
			}
			subpages, _ := cognition.Get[bool](in, "subpages")
			description, _ := cognition.Get[string](in, "description")
			root, _ := cognition.Get[string](in, "root")
			e, err := deps().ExportWith(x.ServiceArgs, page, format, subpages, docs.HugoOptions{Description: description})
			if err != nil {
				out["error"] = err.Error()
				return out, cognition.Then, nil
			}
			warnings := make([]any, len(e.Warnings))
			for i, w := range e.Warnings {
				warnings[i] = w
			}
			if e.Bundle != nil {
				changes := []any{}
				for _, c := range e.Bundle.Changes(root) {
					changes = append(changes, c)
				}
				out["changes"], out["folder"] = changes, e.Bundle.Dir
			}
			out["url"], out["fileName"], out["contentType"], out["size"], out["warnings"], out["ok"] = e.DataURL(), e.Name, e.ContentType, len(e.Bytes), warnings, true
			return out, cognition.Then, nil
		},
	})
}
