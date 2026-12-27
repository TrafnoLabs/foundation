// Package manuscript is the writing app for books (forge 81a-1): novels,
// story collections and series. A book is a Docs page and its parts,
// chapters and scenes are the page's subpages, in their order; the app
// keeps only what Docs does not know about them (their kind, synopsis,
// status, place in the story's time) in records with the pages' own ids.
// The app itself is manuscriptapp, in features/manuscript/app.
package manuscript

import (
	"fmt"
	"slices"
	"strings"
)

// AppID is the library app's id.
const AppID = "manuscript"

// The app's entity types.
const (
	EntitySeries  = "msSeries"
	EntityBook    = "msBook"
	EntitySection = "msSection"
	EntityDay     = "msDay"
	EntityNaming  = "msNaming" // names asked for (forge 81b-4)
	// EntityMap is a map of the story's world, and EntityMapChange one
	// change somebody made to it (forge 81b-5)
	EntityMap       = "msMap"
	EntityMapChange = "msMapChange"
	// EntityAuthor is how to reach an author, which only they read (81d-1)
	EntityAuthor = "msAuthor"
	// EntityLink is a copy of a book one person reads by a link (81n-4)
	EntityLink = "msLink"
	// EntityEdition is how a book is published, EntityMatter a page before
	// or after its text, and EntityEditionFile an EPUB made of it (81d-2)
	EntityEdition     = "msEdition"
	EntityMatter      = "msMatter"
	EntityEditionFile = "msEditionFile"
	// EntityShare is what of a book its author shares in a channel (81n-2)
	EntityShare = "msShare"
)

// What a section is.
const (
	KindPart    = "part"
	KindChapter = "chapter"
	KindScene   = "scene"
	KindMatter  = "matter" // front and back matter, such as a dedication
)

// Outline is one book's pages in reading order, with their counts.
type Outline struct {
	Book string `json:"book"`
	// Words is everything in the printed book, the book page's own text
	// included; Outside is what is written but left out of it.
	Words    int            `json:"words"`
	Outside  int            `json:"outside"`
	Counts   map[string]int `json:"counts"` // how many of each kind are in the book
	Sections []Section      `json:"sections"`
}

// Section is one page of a book in its outline.
type Section struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Parent   string `json:"parent"`
	Depth    int    `json:"depth"` // 0 directly under the book
	Kind     string `json:"kind"`
	Status   string `json:"status"`
	Export   bool   `json:"export"` // its own mark
	InBook   bool   `json:"inBook"` // printed: neither it nor what holds it is left out
	Words    int    `json:"words"`  // its own text
	Total    int    `json:"total"`  // with what is under it and not left out
	Target   int    `json:"target"` // 0 for none
	Number   int    `json:"number"` // which chapter or part of the book it is, from 1; 0 for others
	Subpages int    `json:"subpages"`

	Synopsis  string `json:"synopsis"`
	Notes     string `json:"notes"` // the author's own; never printed
	POV       string `json:"pov"`
	Place     string `json:"place"`
	StoryTime string `json:"storyTime"`
	StoryRank string `json:"storyRank"`
	Rank      string `json:"rank"`
	SavedAt   string `json:"savedAt"`
}

// Outlines are the outlines of books (page ids), from their pages (the
// books' own and every page under them, outside the trash) and the section
// records of those pages. A page with no record yet, just added in Docs,
// is what its place says it is.
func Outlines(books []string, pages, sections []map[string]any) []Outline {
	byID := map[string]map[string]any{}
	under := map[string][]map[string]any{}
	for _, p := range pages {
		id := text(p["_id"])
		if id == "" || byID[id] != nil {
			continue
		}
		byID[id] = p
		under[text(p["parent"])] = append(under[text(p["parent"])], p)
	}
	for _, list := range under {
		slices.SortFunc(list, func(a, b map[string]any) int {
			if c := strings.Compare(text(a["rank"]), text(b["rank"])); c != 0 {
				return c
			}
			return strings.Compare(text(a["_id"]), text(b["_id"]))
		})
	}
	records := map[string]map[string]any{}
	for _, s := range sections {
		records[text(s["_id"])] = s
	}
	out := make([]Outline, 0, len(books))
	for _, book := range books {
		o := Outline{Book: book, Words: number(byID[book]["words"]), Counts: map[string]int{}, Sections: []Section{}}
		seen := map[string]bool{book: true}
		var walk func(parent, parentKind string, depth int, inBook bool) int
		walk = func(parent, parentKind string, depth int, inBook bool) int {
			sum := 0
			for _, p := range under[parent] {
				id := text(p["_id"])
				if seen[id] {
					continue
				}
				seen[id] = true
				r := records[id]
				s := Section{ID: id, Title: text(p["title"]), Parent: parent, Depth: depth, Kind: text(r["kind"]), Status: text(r["status"]),
					Export: r["export"] != false, Words: number(p["words"]), Target: number(r["target"]), Subpages: len(under[id]),
					Synopsis: text(r["synopsis"]), Notes: text(r["notes"]), POV: text(r["pov"]), Place: text(r["place"]), StoryTime: text(r["storyTime"]),
					StoryRank: text(r["storyRank"]), Rank: text(p["rank"]), SavedAt: text(p["lastSavedAt"])}
				if s.Kind == "" {
					s.Kind = KindUnder(parentKind)
				}
				if s.Status == "" { // until its author says (forge 81d-1)
					s.Status = "idea"
					if s.Words > 0 {
						s.Status = "drafted"
					}
				}
				s.InBook = inBook && s.Export
				if s.InBook {
					o.Counts[s.Kind]++
					if s.Kind == KindChapter || s.Kind == KindPart {
						s.Number = o.Counts[s.Kind]
					}
					o.Words += s.Words
				} else {
					o.Outside += s.Words
				}
				i := len(o.Sections)
				o.Sections = append(o.Sections, s)
				total := s.Words + walk(id, s.Kind, depth+1, s.InBook)
				o.Sections[i].Total = total
				if s.Export {
					sum += total
				}
			}
			return sum
		}
		walk(book, "", 0, true)
		out = append(out, o)
	}
	return out
}

// KindUnder is what a page is when nobody said, by what holds it (""
// for the book itself): a part's pages are chapters and a chapter's scenes.
func KindUnder(parent string) string {
	switch parent {
	case "", KindPart:
		return KindChapter
	case KindMatter:
		return KindMatter
	}
	return KindScene
}

func text(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func number(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	}
	return 0
}
