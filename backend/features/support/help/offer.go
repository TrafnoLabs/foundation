package supporthelp

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"

	calendarbook "github.com/SgtFlame/foundation/backend/features/calendar/book"
	"github.com/gin-gonic/gin"
)

// Offers (forge 60k-3): while somebody writes in the website chat or on a
// support form, the page asks for the articles that may answer them. What
// they typed is looked up and forgotten; it is written down nowhere.

const (
	offerPath = "offer"
	// offers is how many articles are offered at once, offerText how much of
	// what is typed is read and offerWords how many of its words count.
	offers, offerText, offerWords = 3, 2000, 40
)

func (h centre) offers() bool { return h.Offer == nil || *h.Offer }

// OfferPath is where a public page asks for the articles that fit what is
// being typed: nothing while the tenant's help pages are off, or offer none.
func OfferPath(ctx context.Context, d Deps, tenant uint64) string {
	if h, ok := find(ctx, d, tenant); ok && h.offers() {
		return h.path() + "/" + offerPath
	}
	return ""
}

type offered struct {
	Title   string `json:"title"`
	Summary string `json:"summary,omitempty"`
	Link    string `json:"link"`
}

func (s *Server) offer(c *gin.Context) {
	d := s.Deps()
	ctx := c.Request.Context()
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	if c.Param("article") != offerPath {
		c.Status(http.StatusNotFound)
		return
	}
	h, ok := s.open(c, d)
	if !ok {
		return
	}
	if o, err := url.Parse(c.GetHeader("Origin")); err != nil || !strings.EqualFold(o.Host, c.Request.Host) {
		c.Status(http.StatusForbidden)
		return
	}
	out := []offered{}
	var in struct {
		Text string `json:"text"`
	}
	raw := http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
	if err := json.NewDecoder(raw).Decode(&in); err != nil {
		c.Status(http.StatusBadRequest)
		return
	}
	if r := []rune(in.Text); len(r) > offerText {
		in.Text = string(r[:offerText])
	}
	if h.offers() && s.turn(c, d, h.tenant, "offer."+calendarbook.ClientKey(c), 40.0/60, 40) {
		articles, err := fitting(ctx, d, h.tenant, in.Text)
		if err != nil {
			log.Error(ctx, err, "the public articles could not be offered")
		}
		for _, a := range articles {
			out = append(out, offered{a.title(), strings.TrimSpace(a.Summary), (&url.URL{Path: h.at(a)}).String()})
		}
	}
	c.JSON(http.StatusOK, gin.H{"articles": out})
}

// fitting are the articles worth offering to somebody who writes this: two of
// the words that count are in them and one of those in the title or the line
// under it; when a single word counts, it is in the title.
func fitting(ctx context.Context, d Deps, tenant uint64, text string) ([]article, error) {
	want := wanted(text, offerWords)
	if len(want) == 0 || small[want[0]] {
		return nil, nil
	}
	articles, err := public(ctx, d, tenant)
	if err != nil {
		return nil, err
	}
	held, err := words.of(ctx, d, tenant, articles)
	if err != nil {
		return nil, err
	}
	type fit struct {
		article article
		score   float64
	}
	var out []fit
	for _, a := range articles {
		if score := fitness(want, a.title(), a.Summary, held[a.ID].count); score > 0 {
			out = append(out, fit{a, score})
		}
	}
	slices.SortStableFunc(out, func(a, b fit) int { return cmp.Compare(b.score, a.score) })
	var best []article
	for _, f := range out[:min(len(out), offers)] {
		best = append(best, f.article)
	}
	return best, nil
}

// fitness tells how well an article fits, 0 when it is not worth offering.
func fitness(want []string, title, summary string, count map[string]int) float64 {
	inTitle, inSummary := tokens(title), tokens(summary)
	has, named, score := 0, 0, 0.0
	for _, q := range want {
		t, s, b := best(q, inTitle), best(q, inSummary), 0.0
		for word := range count {
			b = max(b, fits(q, word))
		}
		if t+s+b == 0 {
			continue
		}
		has++
		if t > 0 || s > 0 && len(want) > 1 {
			named++
		}
		score += 6*t + 3*s + b
	}
	if named == 0 || has < min(2, len(want)) {
		return 0
	}
	return score * float64(has)
}
