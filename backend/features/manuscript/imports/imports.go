// Package imports reads the files an author brings in and turns a layout of
// them into the steps that make their books (forge 81a-3). It changes no
// page itself: graphs do, step by step, so a run that stops halfway goes on
// where it was.
package imports

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/manuscript/layout"
	"github.com/SgtFlame/foundation/backend/features/records"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice"
)

// Limits of one import: what a person can still look through, and what one
// record can hold.
const (
	MaxFiles       = 300
	MaxLayoutBytes = 400 << 10
	maxDocBytes    = 64 << 20
)

// Deps are what reading needs.
type Deps struct {
	Parse parseservice.Service
	Files recordsfiles.Files
	Docs  docs.Deps // for pages brought in
}

// Given is one thing an import was started with: an uploaded file, with the
// folder it was in, or a page of Docs.
type Given struct {
	ID     string `json:"id,omitempty"`
	Name   string `json:"name,omitempty"`
	Folder string `json:"folder,omitempty"`
	Page   string `json:"page,omitempty"`
	// Modified is when it last changed, when whoever gave it knows
	Modified string `json:"modified,omitempty"`
}

// Item is one read file, as the import's record keeps it. What it says is
// in Doc, a file of its own, since a record is small and a book is not.
type Item struct {
	ID       string          `json:"id"` // names it in the layout
	Name     string          `json:"name"`
	Folder   string          `json:"folder"`
	Title    string          `json:"title"`
	Doc      records.FileRef `json:"doc"`
	Words    int             `json:"words"`
	Comments int             `json:"comments"`
	Warnings []string        `json:"warnings"`
	Modified string          `json:"modified,omitempty"` // when it last changed, RFC 3339
}

// Left is a file that was not read, and why, in plain words.
type Left struct {
	Name string `json:"name"`
	Why  string `json:"why"`
}

// Comment is a Word comment and the text it was made on.
type Comment struct {
	Author string `json:"author,omitempty"`
	Text   string `json:"text"`
	Quote  string `json:"quote,omitempty"`
}

// kept is a read file as Item.Doc holds it.
type kept struct {
	Format   int              `json:"format"`
	Doc      prosemirror.Node `json:"doc"`
	Comments []Comment        `json:"comments,omitempty"`
}

// readable are the kinds of file a book can be in.
var readable = []string{".docx", ".md", ".markdown", ".txt", ".text"}

// whyLeft says why the zip reader left a file.
var whyLeft = map[string]string{
	"kind": "not a Word, Markdown or text file", "large": "too large", "broken": "damaged in the zip",
	"locked": "locked with a password", "tooMany": "one file more than an import takes",
}

// Read reads what an import was given, as args' principal, whose uploads
// the files must be: Word, Markdown and text files, zips of them, and pages.
// A file that cannot be read is left and named, never a reason to stop.
func (d Deps) Read(args features.ServiceArgs, given []Given) ([]Item, []layout.File, []Left, error) {
	items, files, left := []Item{}, []layout.File{}, []Left{}
	add := func(name, folder, title, modified string, raw []byte, comments []Comment, warnings []string) error {
		if len(items) >= MaxFiles {
			left = append(left, Left{path.Join(folder, name), whyLeft["tooMany"]})
			return nil
		}
		doc, err := prosemirror.Parse(raw)
		if err != nil {
			left = append(left, Left{path.Join(folder, name), "its text could not be read"})
			return nil
		}
		if warnings == nil {
			warnings = []string{}
		}
		it := Item{ID: "f" + strconv.Itoa(len(items)+1), Name: name, Folder: folder, Title: title, Words: layout.Words(doc.Content), Comments: len(comments), Warnings: warnings, Modified: modified}
		if it.Doc, err = d.keep(args, it.ID, kept{Format: prosemirror.Format, Doc: doc, Comments: comments}); err != nil {
			return err
		}
		items = append(items, it)
		files = append(files, layout.File{ID: it.ID, Name: name, Folder: folder, Title: title, Modified: modified, Blocks: doc.Content})
		return nil
	}
	one := func(id, name, folder, modified string) error {
		switch strings.ToLower(path.Ext(name)) {
		case ".docx":
			r := d.Parse.ParseDocx(parseservice.ParseDocxArgs{ServiceArgs: args, File: id})
			if r.Common.Code >= 500 {
				return errors.New(r.Common.Message)
			}
			if r.Common.Code >= 300 {
				left = append(left, Left{path.Join(folder, name), r.Common.Message})
				return nil
			}
			var comments []Comment
			for _, c := range r.Comments {
				comments = append(comments, Comment{Author: c.Author, Text: c.Text, Quote: c.Quote})
			}
			return add(name, folder, r.Title, modified, r.File, comments, r.Warnings)
		case ".md", ".markdown", ".txt", ".text":
			r := d.Parse.ParseText(parseservice.ParseTextArgs{ServiceArgs: args, File: id})
			if r.Common.Code >= 500 {
				return errors.New(r.Common.Message)
			}
			if r.Common.Code >= 300 {
				left = append(left, Left{path.Join(folder, name), r.Common.Message})
				return nil
			}
			return add(name, folder, "", modified, r.File, nil, nil)
		}
		left = append(left, Left{path.Join(folder, name), whyLeft["kind"]})
		return nil
	}
	for _, g := range given {
		folder := cleanFolder(g.Folder)
		if g.Page != "" {
			raw, _, page, err := d.Docs.Document(args, g.Page, "read")
			if err != nil {
				left = append(left, Left{"page " + g.Page, err.Error()})
				continue
			}
			title, _ := page["title"].(string)
			if err := add(title, folder, title, "", raw, nil, nil); err != nil {
				return nil, nil, nil, err
			}
			continue
		}
		if d.Parse == nil || d.Files == nil {
			return nil, nil, nil, errors.New("files cannot be read here")
		}
		if strings.ToLower(path.Ext(g.Name)) != ".zip" {
			if err := one(g.ID, g.Name, folder, g.Modified); err != nil {
				return nil, nil, nil, err
			}
			continue
		}
		z := d.Parse.ParseArchive(parseservice.ParseArchiveArgs{ServiceArgs: args, File: g.ID, Extensions: readable})
		if z.Common.Code >= 500 {
			return nil, nil, nil, errors.New(z.Common.Message)
		}
		if z.Common.Code >= 300 {
			left = append(left, Left{g.Name, z.Common.Message})
			continue
		}
		for _, f := range z.Files {
			if f.File == nil {
				why, ok := whyLeft[f.Why]
				if !ok {
					why = "it could not be read"
				}
				left = append(left, Left{f.Path, why})
				continue
			}
			dir, name := path.Split(f.Path)
			if err := one(f.File.ID, name, cleanFolder(path.Join(folder, dir)), f.Modified); err != nil {
				return nil, nil, nil, err
			}
			// the zip itself is kept, so its files need not be kept twice
			_ = d.Files.Delete(args.Context(), args.Principal.TenantID, f.File.ID)
		}
	}
	return items, files, left, nil
}

func cleanFolder(f string) string {
	f = strings.Trim(path.Clean("/"+strings.ReplaceAll(f, `\`, "/")), "/")
	return f
}

func (d Deps) keep(args features.ServiceArgs, id string, k kept) (records.FileRef, error) {
	raw, err := json.Marshal(k)
	if err != nil {
		return records.FileRef{}, err
	}
	if d.Files == nil {
		return records.FileRef{}, errors.New("files cannot be kept here")
	}
	return d.Files.Put(args.Context(), args.Principal.TenantID, args.Principal.UserID, id+".json", "application/json", bytes.NewReader(raw), maxDocBytes)
}

// Load reads the files of an import again, which only whoever brought them
// in may, and their comments by file.
func (d Deps) Load(args features.ServiceArgs, items []Item) ([]layout.File, map[string][]Comment, error) {
	files, comments := make([]layout.File, 0, len(items)), map[string][]Comment{}
	if d.Files == nil {
		return nil, nil, errors.New("files cannot be read here")
	}
	tenant := args.Principal.TenantID
	for _, it := range items {
		gone := fmt.Errorf("%q is not there any more: start the import again", it.Name)
		by, ok, err := d.Files.Uploader(args.Context(), tenant, it.Doc.ID)
		if err != nil {
			return nil, nil, err
		}
		if !ok || by != args.Principal.UserID {
			return nil, nil, gone
		}
		r, _, ok, err := d.Files.Open(args.Context(), tenant, it.Doc.ID)
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			return nil, nil, gone
		}
		raw, err := io.ReadAll(io.LimitReader(r, maxDocBytes+1))
		r.Close()
		if err != nil {
			return nil, nil, err
		}
		var k kept
		if err := json.Unmarshal(raw, &k); err != nil || k.Doc.Type != "doc" {
			return nil, nil, gone
		}
		files = append(files, layout.File{ID: it.ID, Name: it.Name, Folder: it.Folder, Title: it.Title, Modified: it.Modified, Blocks: k.Doc.Content})
		comments[it.ID] = k.Comments
	}
	return files, comments, nil
}

// Where is what an import's books go in.
type Where struct {
	Import      string // its id, which the pages' ids are made from
	Volume      string
	Series      string // a series there is
	SeriesTitle string // or a new one
}

// What a step makes, besides a section's kinds.
const (
	StepSeries  = "series"
	StepBook    = "book"
	StepComment = "comment"
)

// Step is one page or comment to make. Its id is always the same for the
// same place in the same import, so a step done twice makes one page.
type Step struct {
	What     string            `json:"what"`
	ID       string            `json:"id"`
	Parent   string            `json:"parent"` // the page it goes under; a comment's page
	Title    string            `json:"title"`
	Alone    bool              `json:"alone"` // a book in no series
	Story    int               `json:"story"` // when a book happens in its series' story, 0 for not said
	Document *prosemirror.File `json:"document,omitempty"`
	Body     string            `json:"body,omitempty"`
	Quote    string            `json:"quote,omitempty"`
}

// Made is a book an import makes.
type Made struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Steps are what makes a layout's books, in order: a page after the one
// that holds it, and a comment after its page. The layout must pass Check.
func Steps(w Where, l layout.Layout, files []layout.File, comments map[string][]Comment) ([]Step, []Made) {
	byID := map[string]layout.File{}
	for _, f := range files {
		byID[f.ID] = f
	}
	placed := map[string][]bool{}
	for id, c := range comments {
		placed[id] = make([]bool, len(c))
	}
	var steps []Step
	made := []Made{}
	series := w.Series
	if series == "" && w.SeriesTitle != "" {
		series = pageID(w.Import, StepSeries)
		steps = append(steps, Step{What: StepSeries, ID: series, Title: w.SeriesTitle})
	}
	// the last page made from each file, for a comment whose text is nowhere
	last := map[string]string{}
	comment := func(page, file string, i int) {
		c := comments[file][i]
		by := strings.TrimSpace(c.Author)
		if by == "" {
			by = "Someone"
		}
		placed[file][i] = true
		steps = append(steps, Step{What: StepComment, ID: pageID(w.Import, StepComment, file, strconv.Itoa(i)), Parent: page, Body: "**" + by + "** (in Word): " + c.Text, Quote: c.Quote})
	}
	for bi, b := range l.Books {
		book := pageID(w.Import, StepBook, strconv.Itoa(bi))
		steps = append(steps, Step{What: StepBook, ID: book, Parent: series, Title: b.Title, Alone: series == "", Story: b.Story})
		made = append(made, Made{ID: book, Title: b.Title})
		part, chapter := "", ""
		for si, s := range b.Sections {
			id := pageID(w.Import, StepBook, strconv.Itoa(bi), strconv.Itoa(si))
			parent := book
			switch s.Kind {
			case manuscript.KindPart:
				part, chapter = id, ""
			case manuscript.KindChapter:
				if part != "" {
					parent = part
				}
				chapter = id
			case manuscript.KindScene:
				if chapter != "" {
					parent = chapter
				} else if part != "" {
					parent = part
				}
			case manuscript.KindMatter:
				part, chapter = "", ""
			}
			f := byID[s.File]
			blocks := layout.Blocks(s, f)
			doc := prosemirror.Node{Type: "doc", Content: blocks}
			if len(blocks) == 0 {
				doc.Content = []prosemirror.Node{{Type: "paragraph"}}
			}
			steps = append(steps, Step{What: s.Kind, ID: id, Parent: parent, Title: s.Title, Document: &prosemirror.File{Format: prosemirror.Format, Doc: doc}})
			last[s.File] = id
			if len(comments[s.File]) > 0 {
				said := layout.Text(prosemirror.Node{Type: "doc", Content: f.Blocks[s.From:s.To]})
				for i, c := range comments[s.File] {
					if q := strings.Join(strings.Fields(c.Quote), " "); !placed[s.File][i] && q != "" && strings.Contains(said, q) {
						comment(id, s.File, i)
					}
				}
			}
		}
	}
	for _, f := range files {
		for i := range comments[f.ID] {
			if !placed[f.ID][i] && last[f.ID] != "" {
				comment(last[f.ID], f.ID, i)
			}
		}
	}
	return steps, made
}

// pageID is the id of what a place in an import becomes.
func pageID(parts ...string) string {
	sum := sha256.Sum256([]byte("manuscript-import/" + strings.Join(parts, "/")))
	return strconv.FormatUint(binary.BigEndian.Uint64(sum[:8])&(1<<62-1)|1<<61, 10)
}
