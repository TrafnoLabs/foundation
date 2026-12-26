package imports

import (
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/text"
	"github.com/SgtFlame/foundation/backend/features/text/delimited"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice"
)

// Limits of one import: what a person can still look through. Whatever is
// more comes with the next, since an import adds only what is new.
const (
	MaxNew  = 1000
	MaxLeft = 50
	maxText = 8 << 20
	// a command makes a batch of ideas, as many as it decides on quickly
	batchIdeas = 8
	batchBytes = 512 << 10
)

// Deps are what reading a file needs.
type Deps struct {
	Parse parseservice.Service
	Files recordsfiles.Files
}

// Source is what an import was given: a file its person uploaded, or text.
type Source struct {
	File string
	Name string
	Text string
}

// Left is a file that was not read, and why, in plain words.
type Left struct {
	Name string `json:"name"`
	Why  string `json:"why"`
}

// refusal is why a source could not be read, for its person.
type refusal struct{ error }

func refuse(format string, a ...any) error { return refusal{fmt.Errorf(format, a...)} }

// Refused says why a source could not be read, when that is its own fault.
func Refused(err error) (string, bool) {
	var r refusal
	if errors.As(err, &r) {
		return r.Error(), true
	}
	return "", false
}

var texts = []string{".md", ".markdown", ".txt", ".text"}

var whyLeft = map[string]string{
	"kind": "not a Markdown or text file", "large": "too large", "broken": "damaged in the zip",
	"locked": "locked with a password", "tooMany": "one file more than an import takes",
}

// Read reads a source as args' principal, who must have uploaded its file.
func (d Deps) Read(args features.ServiceArgs, s Source) ([]Idea, []Left, error) {
	if s.File == "" {
		return List(s.Text), nil, nil
	}
	if d.Parse == nil || d.Files == nil {
		return nil, nil, errors.New("files cannot be read here")
	}
	switch ext := strings.ToLower(path.Ext(s.Name)); {
	case slices.Contains(texts, ext):
		t, err := d.text(args, s.File, s.Name)
		if err != nil {
			return nil, nil, err
		}
		return List(t), nil, nil
	case ext == ".csv" || ext == ".tsv":
		r := d.Parse.ParseCSV(parseservice.ParseCSVArgs{ServiceArgs: args, File: s.File})
		if err := failed(r.Common); err != nil {
			return nil, nil, err
		}
		return Sheet(r.Columns, r.Rows, r.Header), nil, nil
	case ext == ".zip":
		z := d.Parse.ParseArchive(parseservice.ParseArchiveArgs{ServiceArgs: args, File: s.File, Extensions: texts})
		if err := failed(z.Common); err != nil {
			return nil, nil, err
		}
		ideas, left := []Idea{}, []Left{}
		var stop error
		for _, f := range z.Files {
			if f.File == nil {
				why, ok := whyLeft[f.Why]
				if !ok {
					why = "it could not be read"
				}
				if strings.EqualFold(path.Ext(f.Path), ".csv") {
					why = "a sheet: bring it in on its own"
				}
				left = append(left, Left{f.Path, why})
				continue
			}
			if stop == nil {
				t, err := d.text(args, f.File.ID, f.Path)
				if why, ok := Refused(err); ok {
					left = append(left, Left{f.Path, why})
				} else if err != nil {
					stop = err
				} else {
					ideas = append(ideas, File(f.Path, t))
				}
			}
			// the zip itself is kept, so its files need not be kept twice
			_ = d.Files.Delete(args.Context(), args.Principal.TenantID, f.File.ID)
		}
		return ideas, left, stop
	}
	return nil, nil, refuse("only a CSV, a Markdown or text file, or a zip of them can be brought in")
}

func failed(c features.ServiceResponse) error {
	switch {
	case c.Code >= 500:
		return errors.New(c.Message)
	case c.Code >= 300:
		return refuse("%s", c.Message)
	}
	return nil
}

// text is what a text file the principal uploaded says.
func (d Deps) text(args features.ServiceArgs, id, name string) (string, error) {
	tenant := args.Principal.TenantID
	by, ok, err := d.Files.Uploader(args.Context(), tenant, id)
	if err != nil {
		return "", err
	}
	if !ok || by != args.Principal.UserID {
		return "", refuse("%s is not there any more: choose it again", path.Base(name))
	}
	r, _, ok, err := d.Files.Open(args.Context(), tenant, id)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", refuse("%s is not there any more: choose it again", path.Base(name))
	}
	defer r.Close()
	raw, err := io.ReadAll(io.LimitReader(r, maxText+1))
	if err != nil {
		return "", err
	}
	if len(raw) > maxText {
		return "", refuse("%s is too large", path.Base(name))
	}
	t, err := delimited.Decode(raw)
	if err != nil {
		return "", refuse("%s is not a text", path.Base(name))
	}
	return t, nil
}

// Row is an idea as its person looks it over before it is made.
type Row struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Excerpt string   `json:"excerpt"`
	Tags    []string `json:"tags"`
}

// Plan is what an import would make.
type Plan struct {
	New   []Idea   // to make, at most MaxNew
	There []string // titles the person has already
	More  int      // new ones past MaxNew
	Left  []Left
}

// Look sorts what was read into what is new and what the person has: by
// title, however they came by it. out are the ids they left out.
func Look(salt string, read []Idea, left []Left, have, out []string) Plan {
	p := Plan{New: []Idea{}, There: []string{}, Left: left}
	had := map[string]bool{}
	for _, t := range have {
		had[Key(t)] = true
	}
	for _, i := range Gather(salt, read) {
		switch {
		case len(i.Body) > maxBody:
			p.Left = append(p.Left, Left{i.Title, "more words than one idea holds"})
		case had[Key(i.Title)]:
			p.There = append(p.There, i.Title)
		case len(p.New) == MaxNew:
			p.More++
		default:
			p.New = append(p.New, i)
		}
	}
	p.New = slices.DeleteFunc(p.New, func(i Idea) bool { return slices.Contains(out, i.ID) })
	return p
}

// Rows are the new ideas in few words.
func (p Plan) Rows() []Row {
	rows := make([]Row, len(p.New))
	for n, i := range p.New {
		rows[n] = Row{ID: i.ID, Title: i.Title, Tags: i.Tags}
		if e := text.Plain(i.Body, 140); e != i.Title {
			rows[n].Excerpt = e
		}
	}
	return rows
}

// Batches are the new ideas as commands make them.
func (p Plan) Batches() [][]Idea {
	out := [][]Idea{}
	size := 0
	for _, i := range p.New {
		if n := len(out); n == 0 || len(out[n-1]) == batchIdeas || size+len(i.Body) > batchBytes {
			out, size = append(out, nil), 0
		}
		out[len(out)-1] = append(out[len(out)-1], i)
		size += len(i.Body)
	}
	return out
}
