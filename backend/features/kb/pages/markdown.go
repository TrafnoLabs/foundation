// Package pages is a PDF of a Volume by its pages: the text kept of it, a
// line for each of the file's (forge 84b-3), and what shows the pages and
// marks a passage on them (forge 84c-1).
package pages

import (
	"strings"

	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/text/pdfread"
)

// MaxText is the most text kept of a file; what comes after it counts as
// pages not read.
const MaxText = 20 << 20

// TextOf is a PDF's text as Markdown, a line for each of its lines: what is
// a heading is one here, an empty line stands between paragraphs, and between
// two pages unless a sentence goes on from one to the other. It also gives
// how reading it stands. scans is what an AI model read on pages that are
// pictures, by page from 1 (forge 84c-2).
func TextOf(d pdfread.Doc, scans map[int]string) (volumeservice.KeptText, volumeservice.KeptState) {
	kept, state, _ := textOf(d, scans)
	return kept, state
}

// ForModel are the pages of a file, from 1, that only a model that sees
// pictures can read.
func ForModel(d pdfread.Doc) (out []int) {
	for n, p := range d.Pages {
		if forModel(p) {
			out = append(out, n+1)
		}
	}
	return out
}

func forModel(p pdfread.Page) bool {
	return p.Kind == pdfread.Scan || p.Kind == pdfread.Unreadable
}

// origin is which lines of the file, from and to, both counted from 0 on
// their page, a line of its text was made of; the zero one is an empty line's,
// or one a model read, whose place on the page nobody knows.
type origin struct {
	page     int // from 1
	from, to int
}

// textOf also gives where each line of the text comes from.
func textOf(d pdfread.Doc, scans map[int]string) (volumeservice.KeptText, volumeservice.KeptState, []origin) {
	state := volumeservice.KeptState{Pages: d.Count}
	kept := volumeservice.KeptText{Pages: make([]int, 0, len(d.Pages))}
	var b strings.Builder
	line := 1 // the one written next
	var origins []origin
	write := func(s string, from origin) {
		b.WriteString(s)
		b.WriteByte('\n')
		origins = append(origins, from)
		line++
	}
	// The pages up to n start at the line written next: one without text
	// starts where the text after it does, so that no line is its own
	starts := func(n int) {
		for len(kept.Pages) < n {
			kept.Pages = append(kept.Pages, line)
		}
	}
	gap := false // an empty line is due before the next text
	var pictures, broken int
	for n, p := range d.Pages {
		full := b.Len() >= MaxText
		scan, scanned := scans[n+1]
		if scanned = scanned && forModel(p); scanned {
			state.Scans = append(state.Scans, n+1)
		}
		switch {
		case full && (len(p.Lines) > 0 || scan != ""):
			state.Unread = append(state.Unread, n+1)
		case scanned:
			if scan == "" {
				continue // a blank page
			}
			if b.Len() > 0 {
				write("", origin{})
			}
			starts(n + 1)
			for _, l := range scanLines(scan) {
				write(l, origin{})
			}
			kept.Scans = append(kept.Scans, n+1)
			gap = true
			continue
		case p.Kind == pdfread.Scan:
			pictures++
			state.Unread = append(state.Unread, n+1)
		case p.Kind == pdfread.Unreadable, p.Kind == pdfread.Failed:
			broken++
			state.Unread = append(state.Unread, n+1)
		}
		started := false
		for i := 0; i < len(p.Lines) && !full; i++ {
			l, first := p.Lines[i], i
			text := l.Text
			// Words broken over two lines are whole again, and a heading of
			// several lines is one
			for i+1 < len(p.Lines) && (p.Lines[i].Joins || (l.Heading > 0 && !p.Apart(i))) {
				if !p.Lines[i].Joins {
					text += " "
				}
				i++
				text += p.Lines[i].Text
			}
			if text = strings.TrimSpace(text); text == "" {
				continue
			}
			if l.Heading > 0 && b.Len() > 0 {
				gap = true
			}
			if gap {
				write("", origin{})
				gap = false
			}
			if !started {
				starts(n + 1)
				started = true
			}
			if l.Heading > 0 {
				write(strings.Repeat("#", min(l.Heading, 6))+" "+text, origin{n + 1, first, i})
			} else {
				write(plain(text), origin{n + 1, first, i})
			}
			switch {
			case i+1 < len(p.Lines):
				gap = p.Apart(i)
			case l.Heading > 0:
				gap = true
			default:
				gap = ends(text)
			}
		}
	}
	starts(len(d.Pages))
	if len(d.Pages) < d.Count {
		for n := len(d.Pages); n < d.Count; n++ {
			state.Unread = append(state.Unread, n+1)
		}
	}
	kept.Text = b.String()
	switch {
	case kept.Text != "" && len(state.Unread) == 0:
		state.State = volumeservice.Ready
	case kept.Text != "" && pictures+broken < len(d.Pages):
		state.State = volumeservice.Partly
	case pictures > 0:
		state.State = volumeservice.Scan
	case broken > 0:
		state.State, state.Message = volumeservice.Failed, "its letters cannot be told apart"
	default:
		state.State = volumeservice.Empty
	}
	return kept, state, origins
}

// scanLines are the lines of a page's Markdown as a model wrote it, so that
// nothing in it reaches the pages after it or fetches a picture.
func scanLines(text string) []string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	fence := ""
	for i, l := range lines {
		lines[i] = strings.ReplaceAll(strings.TrimRight(l, " \t\r"), "![", `!\[`)
		for _, f := range []string{"```", "~~~"} {
			switch bare := strings.TrimSpace(l); {
			case fence == "" && strings.HasPrefix(bare, f):
				fence = f
			case fence == f && strings.HasPrefix(bare, f):
				fence = ""
			default:
				continue
			}
			break
		}
	}
	if fence != "" {
		lines = append(lines, fence)
	}
	return lines
}

// ends tells whether a page's last line ends a sentence, rather than going on
// at the top of the next page.
func ends(text string) bool {
	text = strings.TrimRight(text, `"')]”’»*`)
	return text == "" || strings.ContainsRune(".!?:;…。！？", []rune(text)[len([]rune(text))-1])
}

// plain keeps a line of a file from meaning something else as Markdown: a
// heading, a block of code, or a picture fetched from somewhere.
func plain(text string) string {
	if strings.HasPrefix(text, "#") || strings.HasPrefix(text, "```") || strings.HasPrefix(text, "~~~") {
		text = `\` + text
	}
	return strings.ReplaceAll(text, "![", `!\[`)
}
