package knowledge

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

// ReadArgs are knowledge.read's.
type ReadArgs struct {
	// What is a passage's Read or Link, an address of Axiom's that opens
	// it, or a file's path.
	What string `json:"what"`
	// From is the line to begin at, from 1; Pages the pages of a PDF in its
	// place, "14" or "14-16".
	From  int    `json:"from,omitempty"`
	Pages string `json:"pages,omitempty"`
}

// Text is what a reading gives.
type Text struct {
	Title string   `json:"title"`
	Where string   `json:"where,omitempty"`
	Text  string   `json:"text"`
	Link  string   `json:"link,omitempty"`
	More  string   `json:"more,omitempty"` // how to read on; empty at the end
	Notes []string `json:"notes,omitempty"`
}

// maxLines is the most lines one reading gives.
const maxLines = 400

// Read reads what a.What names, through the tool chat reads it with.
func Read(args features.ServiceArgs, d Deps, reg *extensions.Registry, a ReadArgs) (Text, error) {
	rules, err := policy(args, d)
	if err != nil {
		return Text{}, err
	}
	at, err := parse(a)
	if err != nil {
		return Text{}, err
	}
	ctx, held := dataclass.With(args.Context())
	args.Ctx = ctx
	var out Text
	var segments []retrieval.Scored
	switch at.kind {
	case "page":
		out, segments, err = readPage(args, reg, at)
	case "chronicle":
		out, segments, err = readChronicle(args, reg, at)
	default:
		out, segments, err = readFile(args, reg, at)
	}
	if err != nil {
		return Text{}, err
	}
	retrieval.Hold(ctx, segments)
	for _, class := range held.Set().Classes() {
		if rules.KeptFromPrograms(class) {
			if class == dataclass.Closed {
				return Text{}, dataclass.ErrClosed
			}
			return Text{}, fmt.Errorf("a rule of this tenant keeps %s data from AI outside the business, so this cannot be read here. The person can read it in Axiom", class)
		}
	}
	if note := retrieval.NoteOf(nil, segments); note != "" {
		out.Notes = append(out.Notes, note)
	}
	return out, nil
}

// place is what to read, and where to begin.
type place struct {
	kind  string // page, chronicle, file
	id    string // the page's, the entry's, or the file's path
	from  int
	pages string
}

func parse(a ReadArgs) (place, error) {
	what := strings.TrimSpace(a.What)
	if what == "" {
		return place{}, errors.New("say what to read: a passage's read or link, or a file's path")
	}
	if a.From < 0 {
		return place{}, errors.New("from is a line, from 1")
	}
	p := place{kind: "file", id: what, from: a.From, pages: strings.TrimSpace(a.Pages)}
	if u, err := url.Parse(what); err == nil && (u.Scheme == "https" || u.Scheme == "http") {
		if what = u.Query().Get("open"); what == "" {
			return place{}, errors.New("that address opens nothing of Axiom's that can be read here")
		}
	}
	link, isLink := strings.CutPrefix(what, "workbench:")
	if !isLink {
		for prefix, kind := range map[string]string{pagePrefix: "page", chroniclePrefix: "chronicle"} {
			if id, ok := strings.CutPrefix(what, prefix); ok {
				p.kind, p.id = kind, strings.TrimSpace(id)
			}
		}
		return p, nil
	}
	link, query, _ := strings.Cut(link, "?")
	typ, id, _ := strings.Cut(link, "/")
	id, err := url.PathUnescape(id)
	if err != nil || id == "" {
		return place{}, fmt.Errorf("%q is not a link of Axiom's", a.What)
	}
	q, _ := url.ParseQuery(query)
	p.id = id
	switch typ {
	case docsPage:
		p.kind = "page"
	case "chronicle":
		p.kind = "chronicle"
	case "file", "volumeFile":
		// A link opens a place in the file: reading begins there
		if n, err := strconv.Atoi(q.Get("line")); err == nil && n > 0 && p.from == 0 {
			p.from = n
		}
		if p.pages == "" && p.from == 0 {
			p.pages = q.Get("page")
		}
	default:
		return place{}, fmt.Errorf("a link to a %s cannot be read here, only files, Docs pages and Chronicles", typ)
	}
	return p, nil
}

// call runs one of the server's reading tools as args' principal.
func call(args features.ServiceArgs, reg *extensions.Registry, id string, in map[string]any) (tools.Result, error) {
	t, ok := tools.Named(reg, args, id)
	if !ok {
		return tools.Result{}, errors.New("that cannot be read here")
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return tools.Result{}, err
	}
	if err := tools.CheckArgs(t.Input, raw); err != nil {
		return tools.Result{}, err
	}
	return t.Run(tools.Call{ServiceArgs: args, ID: id, Name: id, Args: raw})
}

func readFile(args features.ServiceArgs, reg *extensions.Registry, at place) (Text, []retrieval.Scored, error) {
	in := map[string]any{"path": at.id}
	if at.pages != "" {
		in["pages"] = at.pages
	} else if at.from > 0 {
		in["startLine"] = at.from
	}
	res, err := call(args, reg, "kb.read", in)
	if err != nil {
		return Text{}, nil, err
	}
	if len(res.Segments) == 0 {
		return Text{}, nil, fmt.Errorf("%q has no text", at.id)
	}
	s := res.Segments[0]
	first, total := max(s.Location.StartLine, 1), number(res.Content["totalLines"])
	text, last, cut := part(s.Text, 1, maxLines)
	last = first + last - 1
	l := s.Location
	l.EndLine = max(last, first)
	title := strings.Replace(s.Title, " › "+fmt.Sprintf("lines %d–%d", first, s.Location.EndLine), "", 1) // Where says them
	out := Text{Title: title, Where: fmt.Sprintf("lines %d to %d of %d", first, l.EndLine, total), Text: text, Link: linkOf(l)}
	if l.Page > 0 {
		out.Where = l.PageSpan() + ", " + out.Where
	}
	for _, k := range []string{"scan", "note"} {
		if n, _ := res.Content[k].(string); n != "" {
			out.Notes = append(out.Notes, n)
		}
	}
	return readOn(out, last, total, cut), res.Segments, nil
}

func readPage(args features.ServiceArgs, reg *extensions.Registry, at place) (Text, []retrieval.Scored, error) {
	res, err := call(args, reg, "docs.read", map[string]any{"page": at.id})
	if err != nil {
		return Text{}, nil, err
	}
	title, _ := res.Content["title"].(string)
	if len(res.Segments) > 0 {
		title = res.Segments[0].Title // marked when it is fiction
	}
	body, _ := res.Content["markdown"].(string)
	out, err := lines(title, body, at.from)
	out.Link = "workbench:" + docsPage + "/" + url.PathEscape(at.id)
	return out, res.Segments, err
}

func readChronicle(args features.ServiceArgs, reg *extensions.Registry, at place) (Text, []retrieval.Scored, error) {
	res, err := call(args, reg, "chronicle.getEntry", map[string]any{"id": at.id})
	if err != nil {
		return Text{}, nil, err
	}
	if len(res.Segments) == 0 {
		return Text{}, nil, errors.New("that Chronicle cannot be read")
	}
	s, c := res.Segments[0], res.Content
	var b strings.Builder
	fmt.Fprintf(&b, "Type: %v\n", c["type"])
	if c["status"] != "active" {
		fmt.Fprintf(&b, "Status: %v, which nobody has accepted yet\n", c["status"])
	}
	fmt.Fprintf(&b, "\n%s\n", strings.TrimSpace(s.Text))
	if full, _ := c["fullContext"].(string); strings.TrimSpace(full) != "" {
		fmt.Fprintf(&b, "\nIn full:\n%s\n", strings.TrimSpace(full))
	}
	if raw, _ := c["fields"].(json.RawMessage); len(raw) > 2 && string(raw) != "null" {
		fmt.Fprintf(&b, "\nFields: %s\n", raw)
	}
	if id, _ := c["parentId"].(string); id != "" {
		fmt.Fprintf(&b, "\nUnder: %s%s\n", chroniclePrefix, id)
	}
	if ids, _ := c["related"].([]string); len(ids) > 0 {
		fmt.Fprintf(&b, "\nRelated: %s%s\n", chroniclePrefix, strings.Join(ids, ", "+chroniclePrefix))
	}
	out, err := lines(s.Title, b.String(), at.from)
	out.Link = linkOf(s.Location)
	return out, res.Segments, err
}

// lines is a part of a body that came whole.
func lines(title, body string, from int) (Text, error) {
	total := strings.Count(strings.TrimRight(body, "\n"), "\n") + 1
	from = max(from, 1)
	if from > total {
		return Text{}, fmt.Errorf("it has only %d lines", total)
	}
	text, last, cut := part(body, from, maxLines)
	return readOn(Text{Title: title, Where: fmt.Sprintf("lines %d to %d of %d", from, last, total), Text: text}, last, total, cut), nil
}

func readOn(out Text, last, total int, cut bool) Text {
	if cut {
		out.Notes = append(out.Notes, "Its line is too long to give whole: the rest of it is only in Axiom.")
	}
	if last < total {
		out.More = fmt.Sprintf("It goes on to line %d: read again from line %d.", total, last+1)
	}
	return out
}

// part is body from a line on, at most so many lines and MaxText bytes in
// whole lines, and its last line. A single line longer than that is cut.
func part(body string, from, most int) (text string, last int, cut bool) {
	all := strings.SplitAfter(strings.TrimRight(body, "\n"), "\n")
	size := 0
	last = from - 1
	for i := from - 1; i < len(all) && last-from+1 < most; i++ {
		if size += len(all[i]); size > MaxText {
			if i == from-1 {
				return strings.ToValidUTF8(all[i][:MaxText], ""), from, true
			}
			break
		}
		last = i + 1
	}
	return strings.Join(all[from-1:last], ""), last, false
}

func number(v any) int {
	n, _ := v.(int)
	return n
}
