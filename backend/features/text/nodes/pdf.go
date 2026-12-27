package textnodes

import (
	"context"
	"encoding/base64"
	"regexp"
	str "strings"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/text/pdfdoc"
)

// PDFRenderID is Render PDF (forge 55e).
const PDFRenderID = "pdf.render"

// ContributePDF registers Render PDF; render gives the renderer (a server's
// pdfdoc.Child; pdfdoc.InProcess when nil or when it gives nil, as in tests).
func ContributePDF(reg *extensions.Registry, render func() pdfdoc.Renderer) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: PDFRenderID, Source: source, Order: 491}, Title: "Render PDF", Category: "Text",
		Description: "Draws a document layout as a PDF without a browser, for an invoice, a quote or a statement to keep, mail or download. The layout is {size: letter|a4|label (4 by 6 inches, for an address label), title, author, accent: #rrggbb, footer, blocks}; block types: heading {text, level 1-3, align}, text {text with line breaks, align, size, bold, muted}, link {text, url: https://, http:// or mailto:}, columns {columns: [[blocks]], 1 to 4, of headings, text, links, rules and space}, table {head, rows, widths, aligns: left|right|center; the head repeats on each page}, totals {items: [{label, value, bold}]}, rule, space {height}, page (what follows starts on a new page). Pages are numbered in the footer. Core fonts only: characters outside Western European ones print as ?. The PDF is drawn in a child process.",
		Example:     "Render PDF of a layout an Expression builds from an invoice and its lines, then Upload file with encoding base64 and contentType application/pdf",
		Tags:        []string{"pdf", "document", "invoice", "quote", "render", "print"},
		Sample:      cognition.Values{"pdf": "JVBERi0=", "name": "invoice-inv-0001.pdf", "problem": ""},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "layout", Name: "Layout", Type: "json", Description: "The document: {size, title, author, accent, footer, blocks: [{type, …}]}"},
				{ID: "name", Name: "Name", Type: "string", Optional: true, Description: "The file name; made from the title when empty, e.g. invoice-inv-0001.pdf"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("pdf", "PDF", "string", "The PDF, base64; empty when it could not be drawn"),
				cognition.DataPin("name", "Name", "string", "The file name, ending in .pdf"),
				cognition.DataPin("problem", "Problem", "string", "Why it could not be drawn, or empty"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			out := cognition.Values{"pdf": "", "name": "", "problem": ""}
			d, err := pdfdoc.FromJSON(in["layout"])
			name, _ := in["name"].(string)
			out["name"] = pdfName(name, d.Title)
			if err == nil {
				err = pdfdoc.Check(d)
			}
			if err != nil {
				out["problem"] = err.Error()
				return out, "", nil
			}
			r := pdfdoc.Renderer(pdfdoc.InProcess)
			if render != nil {
				if got := render(); got != nil {
					r = got
				}
			}
			ctx := x.ServiceArgs.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			b, err := r(ctx, d)
			if err != nil {
				out["problem"] = err.Error()
				return out, "", nil
			}
			out["pdf"] = base64.StdEncoding.EncodeToString(b)
			return out, "", nil
		},
	})
}

var unsafePDFName = regexp.MustCompile(`[^a-z0-9]+`)

func pdfName(name, title string) string {
	if name == "" {
		name = title
	}
	name = str.TrimSuffix(str.ToLower(name), ".pdf")
	n := str.Trim(unsafePDFName.ReplaceAllString(name, "-"), "-")
	if len(n) > 80 {
		n = str.Trim(n[:80], "-")
	}
	if n == "" {
		n = "document"
	}
	return n + ".pdf"
}
