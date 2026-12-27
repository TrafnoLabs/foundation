package reader

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/SgtFlame/foundation/backend/features/text/epub"
)

// maxQuoted is how many letters of a book are quoted at once.
const maxQuoted = 2000

// passageAt finds words of a page as a reader selected them: the block they
// begin in and the words as the page has them, a paragraph apart where they
// go over several.
func (b *opened) passageAt(page int, words string) (block int, text string, ok bool) {
	want := strings.Map(plain, strings.Join(strings.Fields(words), " "))
	if want == "" || page < 0 || page >= len(b.Pages) {
		return 0, "", false
	}
	var all strings.Builder
	var starts []int
	for _, t := range b.Pages[page].Blocks {
		if all.Len() > 0 {
			all.WriteByte('\n')
		}
		starts = append(starts, utf8.RuneCountInString(all.String()))
		all.WriteString(strings.Join(strings.Fields(t), " "))
	}
	// a letter for a letter, so a place in one is a place in the other
	low := strings.Map(func(r rune) rune {
		if r == '\n' {
			return ' '
		}
		return plain(r)
	}, all.String())
	i := strings.Index(low, want)
	if i < 0 {
		return 0, "", false
	}
	from := utf8.RuneCountInString(low[:i])
	to := from + utf8.RuneCountInString(want)
	for k, at := range starts {
		if at <= from {
			block = k
		}
	}
	return block, strings.ReplaceAll(string([]rune(all.String())[from:to]), "\n", "\n\n"), true
}

// passage opens the book at words somebody quoted, wherever they are in its
// text now, or else at the page they were on; or, given a part, where that
// file of it begins.
func (s *Server) passage(c *gin.Context, v Visit, b *opened) {
	page, _ := strconv.Atoi(c.Query("page"))
	at, _ := strconv.Atoi(c.Query("at"))
	page = min(max(page, 0), len(b.Pages)-1)
	words := c.Query("q")
	c.Header("Cache-Control", "no-store")
	if part, err := strconv.Atoi(c.Query("part")); err == nil {
		i := slices.IndexFunc(b.Pages, func(p epub.Page) bool { return p.Part >= part })
		c.Redirect(http.StatusSeeOther, fmt.Sprintf("%s/p/%d", v.Base, max(i, 0)))
		return
	}
	for i := range b.Pages {
		n := (page + i) % len(b.Pages)
		if k, _, ok := b.passageAt(n, words); ok {
			c.Redirect(http.StatusSeeOther, fmt.Sprintf("%s/p/%d?at=%d&found=1#b%d", v.Base, n, k, k))
			return
		}
	}
	at = min(max(at, 0), max(len(b.Pages[page].Blocks)-1, 0))
	c.Redirect(http.StatusSeeOther, fmt.Sprintf("%s/p/%d?at=%d#b%d", v.Base, page, at, at))
}

type quotePage struct {
	frame
	Page        int
	Text, Words string
	Problem     string
	Done        bool
	Back        string
}

func (s *Server) quote(c *gin.Context, v Visit, b *opened) {
	if v.Quote == nil {
		s.refuse(c, notPage)
		return
	}
	d := quotePage{frame: s.frame(c, v, b)}
	draw := func(status int) {
		d.Back = fmt.Sprintf("%s/p/%d", v.Base, d.Page)
		if k, _, ok := b.passageAt(d.Page, d.Text); ok {
			d.Back += fmt.Sprintf("?at=%d#b%d", k, k)
		}
		s.draw(c, status, "quote.html", d)
	}
	if c.Request.Method == http.MethodGet {
		d.Page, _ = strconv.Atoi(c.Query("page"))
		d.Text = c.Query("text")
		if d.Page < 0 || d.Page >= len(b.Pages) {
			s.refuse(c, notPage)
			return
		}
		draw(http.StatusOK)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
	if !ours(c) || c.Request.ParseForm() != nil {
		c.Status(http.StatusBadRequest)
		return
	}
	f := c.Request.PostForm
	d.Page, _ = strconv.Atoi(f.Get("page"))
	d.Text, d.Words = f.Get("text"), strings.TrimSpace(strings.ReplaceAll(f.Get("words"), "\r\n", "\n"))
	block, text, ok := b.passageAt(d.Page, d.Text)
	switch {
	case !ok:
		d.Problem = "Those words are not on this page. Copy them from it as they stand."
	case utf8.RuneCountInString(text) > maxQuoted:
		d.Problem = "That is too long to quote: choose at most 2,000 letters."
	case utf8.RuneCountInString(d.Words) > 10_000:
		d.Problem = "That is too long for one message."
	}
	if d.Problem == "" {
		if err := v.Quote(c.Request.Context(), Quoted{Part: b.Pages[d.Page].Part, Page: d.Page, Block: block, Text: text, Words: d.Words}); err != nil {
			r, known := err.(Refusal)
			if !known {
				s.refuse(c, err)
				return
			}
			d.Problem = r.Message
		}
	}
	if d.Problem != "" {
		d.Page = min(max(d.Page, 0), len(b.Pages)-1)
		draw(http.StatusUnprocessableEntity)
		return
	}
	d.Done = true
	draw(http.StatusOK)
}
