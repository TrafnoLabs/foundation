package layout

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/manuscript"
)

// How the files of an import make books.

var (
	leadNumber = regexp.MustCompile(`^(\d+(?:\.\d+)*)(?:\s*[-–—._)]+\s*|\s+|$)`)
	notesName  = regexp.MustCompile(`(?i)(^|[^a-z])(notes?|outline|character(s| sheets?)?|cast|synopsis|research|timeline|world ?building|bible|ideas?|to ?do|query letter|blurb|maps?|glossary of names|old|backup|copy of|archive|deleted|cut scenes|unused)([^a-z]|$)`)
	sceneName  = regexp.MustCompile(`(?i)(^|[^a-z])(scene|sc)[ ._-]*(\d+|[a-z]+)`)
	digits     = regexp.MustCompile(`\d+`)
)

// Guess lays files out by rules: each folder's files are one book in the
// order of their names, unless a file is a whole book by itself, and files
// whose names say they are notes are left out. A file with all of a book
// that is there in parts too gives way to them (forge 81a-6).
func Guess(files []File) Layout {
	l := Layout{Books: []Book{}, Out: []Span{}, Rules: []Found{}}
	files = slices.Clone(files)
	slices.SortStableFunc(files, func(a, b File) int {
		if c := compareNames(a.Folder, b.Folder); c != 0 {
			return c
		}
		return compareNames(baseName(a.Name), baseName(b.Name))
	})
	leave := func(f File, why string) {
		l.Out = append(l.Out, Span{File: f.ID, To: len(f.Blocks), Words: Words(f.Blocks), Why: why})
	}

	var all []read
	seen := map[string]bool{}
	for _, f := range files {
		if Words(f.Blocks) == 0 && !more(f.Blocks) {
			leave(f, WhyEmpty)
			continue
		}
		if len(files) > 1 && (notesName.MatchString(baseName(f.Name)) || notesName.MatchString(f.Folder)) {
			leave(f, WhyNotes)
			continue
		}
		key := bodyOf(f)
		if seen[key] {
			leave(f, WhySame)
			continue
		}
		seen[key] = true
		secs, found := cut(f)
		l.Rules = append(l.Rules, found)
		all = append(all, read{f: f, sections: secs})
	}
	all, partOf, out := takeWholes(all)
	l.Out = append(l.Out, out...)
	// a group is a folder's files, or the parts of one of its several wholes
	type group struct{ home, whole string }
	wholesOf := map[string]map[string]bool{}
	for _, r := range all {
		if w, ok := partOf[r.f.ID]; ok {
			home, _ := bookFolder(r.f.Folder)
			if wholesOf[home] == nil {
				wholesOf[home] = map[string]bool{}
			}
			wholesOf[home][w.id] = true
		}
	}
	groups := map[group][]read{}
	titles := map[group]string{}
	var order []group
	for _, r := range all {
		var g group
		g.home, _ = bookFolder(r.f.Folder)
		w := partOf[r.f.ID]
		if r.kept {
			w = r.of
		}
		if len(wholesOf[g.home]) > 1 {
			g.whole = w.id
		}
		if _, ok := groups[g]; !ok {
			order = append(order, g)
		}
		groups[g] = append(groups[g], r)
		if titles[g] == "" {
			titles[g] = w.title
		}
	}

	for _, g := range order {
		var loose []read
		for _, r := range groups[g] {
			_, under := bookFolder(r.f.Folder)
			if !r.kept && partOf[r.f.ID].id == "" && isBook(r.f, r.sections) && under == "" {
				l.Books = append(l.Books, Book{Title: bookTitle(r.f, r.sections), Sections: r.sections})
			} else {
				loose = append(loose, r)
			}
		}
		if len(loose) == 0 {
			continue
		}
		b := Book{Title: untitled}
		if g.home != "" && g.whole == "" {
			b.Title = cleanName(path.Base(g.home))
		} else if t := titles[g]; t != "" {
			b.Title = t
		} else if len(loose) == 1 {
			b.Title = titleOf(loose[0].f)
		}
		last := ""
		for _, r := range loose {
			_, under := bookFolder(r.f.Folder)
			inChapter := false
			for _, dir := range splitFolder(under) {
				if k, _ := lineKind(cleanDashes(dir)); k == manuscript.KindChapter {
					inChapter = true
				}
			}
			if under != last {
				for i, dir := range splitFolder(under) {
					if strings.HasPrefix(last+"/", strings.Join(splitFolder(under)[:i+1], "/")+"/") {
						continue
					}
					kind, _ := lineKind(cleanDashes(dir))
					// a part or chapter that is a folder has no text of its own:
					// it takes no paragraph of the file that comes first in it
					b.Sections = append(b.Sections, Section{Kind: kind, Title: cleanDashes(dir), File: r.f.ID})
				}
				last = under
			}
			if r.kept {
				b.Sections = append(b.Sections, r.sections...)
				continue
			}
			secs := asPart(r.f, r.sections, inChapter)
			if r.part != "" && under == "" && !slices.ContainsFunc(secs, func(s Section) bool { return s.Kind == manuscript.KindPart }) {
				secs = append([]Section{{Kind: manuscript.KindPart, Title: r.part, File: r.f.ID}}, secs...)
			}
			b.Sections = append(b.Sections, secs...)
		}
		l.Books = append(l.Books, b)
	}
	l.Unsure = unsure(files, l)
	return l
}

// asPart is a file that is only some of a book: one chapter or scene named
// by the file when nothing in it is, or the chapters it holds.
func asPart(f File, secs []Section, inChapter bool) []Section {
	chapters := 0
	for _, s := range secs {
		if s.Kind == manuscript.KindChapter {
			chapters++
		}
	}
	name := baseName(f.Name)
	kind, _ := lineKind(cleanDashes(name))
	switch {
	case chapters > 1:
		if kind == manuscript.KindPart && secs[0].Kind != manuscript.KindPart {
			return append([]Section{{Kind: kind, Title: cleanDashes(name), File: f.ID}}, secs...)
		}
		return secs
	case len(secs) == 1 && kind == manuscript.KindPart && secs[0].Kind == manuscript.KindChapter && secs[0].Head > 0 && !inChapter:
		// a part of one chapter, which has a name of its own
		return []Section{{Kind: kind, Title: cleanDashes(name), File: f.ID}, secs[0]}
	case len(secs) == 1:
		s := secs[0]
		if s.Head == 0 {
			s.Title = cleanName(name)
		}
		switch {
		case inChapter || sceneName.MatchString(name):
			s.Kind = manuscript.KindScene
		case kind != "" && kind != manuscript.KindPart:
			s.Kind = kind
		}
		return []Section{s}
	case chapters == 0 && len(secs) > 0 && !inChapter:
		// scenes only: the file is their chapter
		return append([]Section{{Kind: manuscript.KindChapter, Title: cleanName(name), File: f.ID}}, secs...)
	}
	return secs
}

// isBook tells whether a file is a whole book: it holds several chapters
// and its name does not say it is one part of something.
func isBook(f File, secs []Section) bool {
	n := 0
	for _, s := range secs {
		if s.Kind == manuscript.KindChapter {
			n++
		}
	}
	k, _ := lineKind(cleanDashes(baseName(f.Name)))
	if k == manuscript.KindPart && strings.HasPrefix(strings.ToLower(baseName(f.Name)), "book") {
		k = "" // "Book One.docx" is a book
	}
	return n > 1 && k == ""
}

// bookFolder parts a folder's path into the book it is and what is under
// it: "Series/Salt Road/Part One" is part One of "Series/Salt Road".
func bookFolder(folder string) (home, under string) {
	parts := splitFolder(folder)
	for i, p := range parts {
		k, _ := lineKind(cleanDashes(p))
		if k == manuscript.KindPart && i == 0 && strings.HasPrefix(strings.ToLower(cleanDashes(p)), "book") {
			continue // "Book One" at the top is a book of a series
		}
		if k == manuscript.KindPart || k == manuscript.KindChapter {
			return strings.Join(parts[:i], "/"), strings.Join(parts[i:], "/")
		}
	}
	return folder, ""
}

func splitFolder(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == '/' })
}

func baseName(name string) string {
	if ext := path.Ext(name); len(ext) > 1 && len(ext) <= 9 && !strings.Contains(ext, " ") && digits.FindString(ext) == "" {
		name = strings.TrimSuffix(name, ext)
	}
	return cleanDashes(name)
}

func cleanDashes(s string) string {
	s = strings.ReplaceAll(s, "_", " ")
	if !strings.Contains(s, " ") {
		s = strings.ReplaceAll(s, "-", " ")
	}
	return strings.Join(strings.Fields(s), " ")
}

// cleanName is a file's or folder's name as a title: without the number it
// was sorted by, unless that is all it has.
func cleanName(s string) string {
	s = baseName(s)
	if rest := strings.TrimSpace(leadNumber.ReplaceAllString(s, "")); rest != "" {
		return rest
	}
	return s
}

func titleOf(f File) string {
	if t := strings.TrimSpace(f.Title); t != "" && !strings.EqualFold(t, untitled) {
		return t
	}
	if t := cleanName(f.Name); t != "" {
		return t
	}
	return untitled
}

func bookTitle(f File, secs []Section) string {
	if len(secs) > 0 && secs[0].Title == "Title page" {
		for _, n := range f.Blocks[secs[0].From:secs[0].To] {
			if t := Text(n); t != "" {
				return t
			}
		}
	}
	return titleOf(f)
}

func bodyOf(f File) string {
	var b strings.Builder
	for _, n := range f.Blocks {
		b.WriteString(plain(Text(n)))
		b.WriteByte('\n')
	}
	return strings.TrimSpace(b.String())
}

// compareNames orders names as a person means them: Prologue first,
// numbers by their value ("2" before "10", "Two" before "Ten"), Epilogue
// last.
func compareNames(a, b string) int {
	pa, pb := splitFolder(a), splitFolder(b)
	for i := range min(len(pa), len(pb)) {
		if c := compareName(pa[i], pb[i]); c != 0 {
			return c
		}
	}
	return len(pa) - len(pb)
}

func compareName(a, b string) int {
	ra, ka := nameKey(a)
	rb, kb := nameKey(b)
	if ra != rb {
		return ra - rb
	}
	for i := range min(len(ka), len(kb)) {
		x, y := ka[i], kb[i]
		nx, ny := number(x), number(y)
		if nx >= 0 && ny >= 0 {
			if nx != ny {
				return nx - ny
			}
			continue
		}
		if c := strings.Compare(x, y); c != 0 {
			return c
		}
	}
	return len(ka) - len(kb)
}

var pieces = regexp.MustCompile(`\d+|[^\d\s]+`)

func nameKey(s string) (rank int, key []string) {
	s = strings.ToLower(cleanDashes(s))
	bare := leadNumber.ReplaceAllString(s, "")
	numbered := bare != s
	switch {
	case numbered:
	case matterLine.MatchString(s) && !strings.HasPrefix(s, "ack") && !strings.HasPrefix(s, "about") && !strings.HasPrefix(s, "after") && !strings.HasPrefix(s, "gloss") && !strings.HasPrefix(s, "app"):
		rank = -2
	case strings.HasPrefix(s, "prologue"), strings.HasPrefix(s, "prelude"):
		rank = -1
	case strings.HasPrefix(s, "epilogue"), strings.HasPrefix(s, "coda"):
		rank = 1
	case matterLine.MatchString(s):
		rank = 2
	}
	// "chapter two" sorts by its number
	if k, n := lineKind(s); k != "" && n > 0 {
		m := pieces.FindAllString(s, 1)
		return rank, []string{m[0], itoa(n), s}
	}
	return rank, pieces.FindAllString(s, -1)
}
