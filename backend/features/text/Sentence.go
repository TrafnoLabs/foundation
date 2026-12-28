package text

import "strings"

// Rewording is one sentence of a Markdown text said another way (forge
// 97c-2): changed (Before and After), added (After alone) or removed (Before
// alone). What it gives back as its undo is another one.
type Rewording struct {
	HeadingPath []string `json:"headingPath"`
	Before      string   `json:"before"`
	After       string   `json:"after"`
	// Line, Prev and Gap put a removed sentence back as it stood: what went
	// with its line, the line it followed, and how many characters after it.
	Line string `json:"line,omitempty"`
	Prev string `json:"prev,omitempty"`
	Gap  int    `json:"gap,omitempty"`
}

// Reworded is what a Rewording comes to in a text: the characters Start to
// End (exclusive) replaced by Replace, the text after it, and the Rewording
// that takes it back.
type Reworded struct {
	Found   bool      `json:"found"`
	Start   int       `json:"start"`
	End     int       `json:"end"`
	Find    string    `json:"find"`
	Replace string    `json:"replace"`
	Text    string    `json:"text"`
	Undo    Rewording `json:"undo"`
}

// Reword says one sentence of a text another way. The sentence is found only
// as it is written, under its headings first: one that somebody changed
// meanwhile is not found. A sentence alone on its line goes with its line,
// and a new one becomes a list item where its section ends in a list.
func Reword(s string, w Rewording) Reworded {
	rs := []rune(s)
	before, after := strings.TrimSpace(w.Before), strings.TrimSpace(w.After)
	done := func(start, end int, replace string, undo Rewording) Reworded {
		return Reworded{Found: true, Start: start, End: end, Find: string(rs[start:end]), Replace: replace,
			Text: string(rs[:start]) + replace + string(rs[end:]), Undo: undo}
	}
	if before == "" {
		if after == "" {
			return Reworded{Text: s}
		}
		return insert(s, rs, w, after, done)
	}
	a := Resolve(s, before, w.HeadingPath, w.Prev)
	if !a.Found || !a.Exact {
		return Reworded{Text: s}
	}
	if after != "" {
		return done(a.Start, a.End, after, Rewording{HeadingPath: w.HeadingPath, Before: after, After: before})
	}
	from, to := wholeLine(rs, a.Start)
	undo := Rewording{HeadingPath: w.HeadingPath, After: before}
	if bare(string(rs[from:to])) != before {
		// Among other sentences: it alone goes, with one space
		start, end := a.Start, a.End
		if start > from && rs[start-1] == ' ' {
			start--
		} else if end < to && rs[end] == ' ' {
			end++
		}
		undo.Before, undo.After = strings.TrimSpace(string(rs[from:start])+string(rs[end:to])), strings.TrimSpace(string(rs[from:to]))
		return done(start, end, "", undo)
	}
	prev, at := lineBefore(rs, from)
	switch {
	case to < len(rs):
		to++
	case from > 0:
		from--
	}
	// A paragraph of its own takes one of the blank lines around it along
	if blankAt(rs, to) && from > 1 && rs[from-1] == '\n' && rs[from-2] == '\n' {
		from--
	}
	undo.Line, undo.Prev, undo.Gap = string(rs[from:to]), prev, max(0, from-at)
	return done(from, to, "", undo)
}

func insert(s string, rs []rune, w Rewording, after string, done func(int, int, string, Rewording) Reworded) Reworded {
	undo := Rewording{HeadingPath: w.HeadingPath, Before: after}
	if w.Line != "" && w.Prev != "" {
		if a := Resolve(s, w.Prev, w.HeadingPath, ""); a.Found && a.Exact {
			_, to := wholeLine(rs, a.Start)
			to = min(to+w.Gap, len(rs))
			return done(to, to, w.Line, undo)
		}
	}
	within := Range{Start: 0, End: len(rs)}
	if len(w.HeadingPath) > 0 {
		sec, ok := SectionOf(s, w.HeadingPath)
		if !ok {
			return Reworded{Text: s}
		}
		within = sec.Range
	}
	end := within.End
	for end > within.Start && strings.ContainsRune(" \t\r\n", rs[end-1]) {
		end--
	}
	if end == within.Start {
		return done(end, end, after+"\n", undo)
	}
	from, to := wholeLine(rs, end-1)
	last := string(rs[from:to])
	if m := marker(last); m != "" {
		return done(end, end, "\n"+m+after, undo)
	}
	return done(end, end, "\n\n"+after, undo)
}

// wholeLine is the line holding the character at, without its line break.
func wholeLine(rs []rune, at int) (from, to int) {
	from, to = at, at
	for from > 0 && rs[from-1] != '\n' {
		from--
	}
	for to < len(rs) && rs[to] != '\n' {
		to++
	}
	return from, to
}

// lineBefore is the nearest line above one that says something, and where it
// ends.
func lineBefore(rs []rune, from int) (string, int) {
	for from > 0 {
		f, t := wholeLine(rs, from-1)
		if l := strings.TrimSpace(string(rs[f:t])); l != "" {
			return l, t
		}
		from = f
	}
	return "", 0
}

// blankAt is whether the line starting at a place is empty, or there is none.
func blankAt(rs []rune, at int) bool { return at >= len(rs) || rs[at] == '\n' }

// marker is what a bulleted line starts with, its indent included; empty for
// another line. A numbered item gives none, since its number would be wrong.
func marker(line string) string {
	t := strings.TrimLeft(line, " \t")
	if len(t) > 1 && strings.ContainsRune("-*+", rune(t[0])) && t[1] == ' ' {
		return line[:len(line)-len(t)] + t[:2]
	}
	return ""
}

// bare is a line's words without the mark of its list item.
func bare(line string) string {
	if m := marker(line); m != "" {
		return strings.TrimSpace(line[len(m):])
	}
	t := strings.TrimSpace(line)
	if i := strings.Index(t, ". "); i > 0 && strings.Trim(t[:i], "0123456789") == "" {
		return strings.TrimSpace(t[i+2:])
	}
	return t
}
