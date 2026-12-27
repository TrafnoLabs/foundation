package layout

import (
	"fmt"
	"hash/fnv"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/manuscript"
)

// What someone laying files out is told of them, and what the rules could
// not settle (forge 81a-5).

// Alike are two files that say much the same: Share is how much of the
// shorter one is in the longer, 0 to 1.
type Alike struct {
	A, B  string
	Share float64
}

const (
	alikeFrom  = 0.4  // less in common than this is chance, or a repeated phrase
	run        = 6    // words in a row that are compared
	sample     = 4    // one run in this many is kept
	fewRuns    = 12   // a text with fewer says too little to compare
	longFile   = 8000 // words: more than a chapter has, so its chapters were not found
	maxLook    = 60000
	maxUnsure  = 6
	maxNamed   = 4 // files named in one thing unsure
	maxAlikeIn = 4 // files told to be like one
)

// FindAlike compares the texts of files, for drafts of one another.
func FindAlike(files []File) []Alike {
	runs := make([]map[uint64]struct{}, len(files))
	for i, f := range files {
		runs[i] = runsOf(f, sample)
	}
	var out []Alike
	for i := range files {
		for j := i + 1; j < len(files); j++ {
			a, b := runs[i], runs[j]
			if len(a) > len(b) {
				a, b = b, a
			}
			if len(a) < fewRuns {
				continue
			}
			if share := float64(common(a, b)) / float64(len(a)); share >= alikeFrom {
				out = append(out, Alike{files[i].ID, files[j].ID, share})
			}
		}
	}
	return out
}

func runsOf(f File, oneIn uint64) map[uint64]struct{} { return runsIn(bodyOf(f), oneIn) }

// runsIn are a text's runs of words, one in so many of them.
func runsIn(t string, oneIn uint64) map[uint64]struct{} {
	words := strings.Fields(t)
	out := map[uint64]struct{}{}
	for i := 0; i+run <= len(words); i++ {
		h := fnv.New64a()
		for _, w := range words[i : i+run] {
			_, _ = h.Write([]byte(w))
			_, _ = h.Write([]byte{' '})
		}
		if v := h.Sum64(); v%oneIn == 0 {
			out[v] = struct{}{}
		}
	}
	return out
}

// unsure is what the rules could not settle in the layout they made.
func unsure(files []File, l Layout) []string {
	byID := map[string]File{}
	for _, f := range files {
		byID[f.ID] = f
	}
	inBook := map[string]int{}
	sections := map[string]int{}
	for bi, b := range l.Books {
		for _, s := range b.Sections {
			inBook[s.File] = bi
			if s.To > s.From {
				sections[s.File]++
			}
		}
	}
	name := func(id string) string { return "“" + byID[id].Name + "”" }
	list := func(ids []string) string {
		var names []string
		for _, id := range ids[:min(len(ids), maxNamed)] {
			names = append(names, name(id))
		}
		if n := len(ids) - maxNamed; n > 0 {
			names = append(names, fmt.Sprintf("%d more", n))
		}
		if n := len(names); n > 1 {
			return strings.Join(names[:n-1], ", ") + " and " + names[n-1]
		}
		return strings.Join(names, "")
	}
	var out []string
	whole := map[string]bool{} // what its parts say again is no draft
	for _, o := range l.Out {
		whole[o.File] = whole[o.File] || o.Why == WhyWhole
	}
	for _, a := range FindAlike(files) {
		_, one := inBook[a.A]
		_, two := inBook[a.B]
		if one && two && !whole[a.A] && !whole[a.B] && len(out) < maxUnsure/2 {
			out = append(out, fmt.Sprintf("%s and %s say much the same: one may be an older draft", name(a.A), name(a.B)))
		}
	}
	var long []string
	for _, f := range files {
		if _, in := inBook[f.ID]; in && sections[f.ID] == 1 && Words(f.Blocks) > longFile {
			long = append(long, f.ID)
		}
	}
	if len(long) > 0 {
		out = append(out, list(long)+" may hold more than one chapter, but nothing marks where they begin")
	}
	for _, b := range l.Books {
		var loose []string
		seen := map[string]bool{}
		for _, s := range b.Sections {
			f := byID[s.File]
			if seen[s.File] || s.To == s.From {
				continue
			}
			seen[s.File] = true
			if !ordered(f) {
				loose = append(loose, s.File)
			}
		}
		if len(loose) > 1 {
			out = append(out, "Nothing says where in “"+b.Title+"” these come: "+list(loose))
		}
	}
	if len(l.Books) > 1 {
		numbered := 0
		for _, b := range l.Books {
			if digits.MatchString(b.Title) || strings.Contains(strings.ToLower(b.Title), "book ") {
				numbered++
			}
		}
		if numbered < len(l.Books)-1 {
			out = append(out, "Nothing says which of the books comes first")
		}
	}
	return out[:min(len(out), maxUnsure)]
}

// ordered tells whether a file's name or first heading says where it goes.
func ordered(f File) bool {
	if numbered(f) {
		return true
	}
	for _, n := range f.Blocks {
		if t := Text(n); t != "" {
			k, no := lineKind(t)
			return no > 0 || lineNumber(t) > 0 || k == manuscript.KindMatter
		}
	}
	return false
}

// numbered tells whether a file's name says where it goes.
func numbered(f File) bool {
	rank, key := nameKey(baseName(f.Name))
	return rank != 0 || slices.ContainsFunc(key, func(k string) bool { return number(k) >= 0 })
}

// Look tells what an import's files are and how the rules laid them out, in
// as few words as it takes: names, folders, dates, sizes, headings and the
// first and last lines of each, never whole texts. The more files, the less
// of each.
func Look(files []File, l Layout) string {
	alike := map[string][]string{}
	for _, a := range FindAlike(files) {
		say := func(of, id string) {
			if len(alike[of]) < maxAlikeIn {
				alike[of] = append(alike[of], fmt.Sprintf("%s (%d%%)", id, int(a.Share*100)))
			}
		}
		say(a.A, a.B)
		say(a.B, a.A)
	}
	var out string
	for _, d := range []detail{{200, 80}, {90, 25}, {50, 8}, {0, 3}} {
		if out = lookAt(files, l, alike, d); len(out) <= maxLook {
			return out
		}
	}
	return out
}

// detail is how much Look tells of a file: characters of its first and last
// lines, and how many of its sections.
type detail struct{ line, sections int }

func lookAt(files []File, l Layout, alike map[string][]string, d detail) string {
	var b strings.Builder
	b.WriteString("Files, each: id | folder/name | words | paragraphs\n")
	for _, f := range files {
		fmt.Fprintf(&b, "\n%s | %s | %d words | %d paragraphs", f.ID, clip(pathOf(f), 300), Words(f.Blocks), len(f.Blocks))
		if f.Modified != "" {
			b.WriteString(" | changed " + f.Modified)
		}
		b.WriteByte('\n')
		if t := clip(f.Title, 120); t != "" && t != baseName(f.Name) {
			b.WriteString("  the document's own title: " + t + "\n")
		}
		if a := alike[f.ID]; len(a) > 0 {
			b.WriteString("  much the same text as " + strings.Join(a, ", ") + "\n")
		}
		secs, found := cut(f)
		if len(secs) > 1 {
			fmt.Fprintf(&b, "  read as %d sections (chapters by %s, scenes by %s):\n", len(secs), found.Chapters, found.Scenes)
			for i, s := range secs {
				if i == d.sections {
					fmt.Fprintf(&b, "    and %d more\n", len(secs)-i)
					break
				}
				fmt.Fprintf(&b, "    at %d %s “%s”, %d words\n", s.From, s.Kind, clip(s.Title, 80), s.Words)
			}
		}
		if d.line > 0 {
			first, last := ends(f, d.line)
			if first != "" {
				b.WriteString("  begins: " + first + "\n")
			}
			if last != "" {
				b.WriteString("  ends: " + last + "\n")
			}
		}
	}
	b.WriteString("\nLaid out now as:\n")
	for _, k := range l.Books {
		var ids []string
		for _, s := range k.Sections {
			if len(ids) == 0 || ids[len(ids)-1] != s.File {
				ids = append(ids, s.File)
			}
		}
		fmt.Fprintf(&b, "  book “%s”: %s\n", clip(k.Title, 120), strings.Join(ids, ", "))
	}
	for _, o := range l.Out {
		say := ""
		if o.Say != "" {
			say = ": " + clip(o.Say, 400)
		}
		fmt.Fprintf(&b, "  left out: %s from paragraph %d to %d (%s%s)\n", o.File, o.From, o.To, o.Why, say)
	}
	for _, u := range l.Unsure {
		b.WriteString("  the rules could not settle: " + clip(u, 400) + "\n")
	}
	return b.String()
}

// ends are a file's first and last lines, at most n characters each.
func ends(f File, n int) (first, last string) {
	var texts []string
	for _, b := range f.Blocks {
		if t := Text(b); t != "" {
			texts = append(texts, t)
		}
	}
	if len(texts) == 0 {
		return "", ""
	}
	first = clip(strings.Join(texts[:min(3, len(texts))], " / "), n)
	if len(texts) > 3 {
		last = clip(texts[len(texts)-1], n)
	}
	return first, last
}

// maxShown is how many sections Shown gives.
const maxShown = 150

// Shown is a layout to look over: a line a book and a line a section.
func Shown(l Layout) string {
	var b strings.Builder
	n := 0
	for _, k := range l.Books {
		fmt.Fprintf(&b, "book “%s”\n", clip(k.Title, 120))
		for _, s := range k.Sections {
			if n++; n > maxShown {
				continue
			}
			fmt.Fprintf(&b, "  %s “%s” from %s at %d, %d words\n", s.Kind, clip(s.Title, 80), s.File, s.From, s.Words)
		}
	}
	if n > maxShown {
		fmt.Fprintf(&b, "  and %d more sections\n", n-maxShown)
	}
	return b.String()
}
