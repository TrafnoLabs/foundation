package supporthelp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features/records/data"
	"golang.org/x/text/unicode/norm"
)

// token is a word of a text, folded (small letters, no accents), and where
// it stands.
type token struct {
	word     string
	from, to int
}

// tokens are the words of a text.
func tokens(s string) []token {
	var out []token
	start := -1
	for i, r := range s {
		in := unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r)
		if in && start < 0 {
			start = i
		} else if !in && start >= 0 {
			out = append(out, token{fold(s[start:i]), start, i})
			start = -1
		}
	}
	if start >= 0 {
		out = append(out, token{fold(s[start:]), start, len(s)})
	}
	return out
}

func fold(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFKD.String(s))
}

// small are words that say nothing about what somebody looks for.
var small = map[string]bool{}

func init() {
	for _, w := range strings.Fields("a about an and any are as at be been but by can could did do does doesn for from get getting had has have how i if in into is isn it its just me my need no not of on or our please so some that the their them there these they this to up us want was we were what when where which who why will with won would you your") {
		small[w] = true
	}
}

// asked are the words of a search, without the small ones unless there are
// no others, each once, at most 12 (wanted: at most so many).
func asked(q string) []string { return wanted(q, 12) }

func wanted(q string, most int) []string {
	var all, out []string
	for _, t := range tokens(q) {
		if slices.Contains(all, t.word) {
			continue
		}
		all = append(all, t.word)
		if !small[t.word] && utf8.RuneCountInString(t.word) > 1 {
			out = append(out, t.word)
		}
	}
	if len(out) == 0 {
		out = all
	}
	return out[:min(len(out), most)]
}

// fits tells how well a text's word answers a searched one: itself, one it
// begins, or itself without an ending such as a plural's.
func fits(q, word string) float64 {
	switch {
	case q == word:
		return 1
	case len(q) >= 3 && strings.HasPrefix(word, q):
		return 0.7
	case strings.HasPrefix(q, word) && (len(word) >= 4 && len(q)-len(word) <= 2 || len(word) == 3 && len(q) == 4):
		return 0.6
	}
	return 0
}

// indexed is an article's published words, counted.
type indexed struct {
	at    string // when it was published
	text  string
	count map[string]int
}

// index keeps the words of public articles in this process: what each says
// comes from its record, read again when it was published since.
type index struct {
	mu      sync.Mutex
	tenants map[uint64]map[string]indexed
	used    []uint64 // the tenant looked in last is last
}

// tenantsKept is how many tenants' words a process holds.
const tenantsKept = 30

var words = &index{tenants: map[uint64]map[string]indexed{}}

func (x *index) of(ctx context.Context, d Deps, tenant uint64, articles []article) (map[string]indexed, error) {
	x.mu.Lock()
	had := x.tenants[tenant]
	x.mu.Unlock()
	now := make(map[string]indexed, len(articles))
	for _, a := range articles {
		if w, ok := had[a.ID]; ok && w.at == a.PublishedAt {
			now[a.ID] = w
			continue
		}
		r, _, err := data.Get(as(ctx, tenant), d.Records, entityArticle, a.ID)
		if err != nil {
			return nil, err
		}
		var one struct {
			Text        string `json:"text"`
			Status      string `json:"status"`
			PublishedAt string `json:"publishedAt"`
		}
		if r == nil || !into(r, &one) || one.Status != "published" {
			continue // taken down meanwhile
		}
		w := indexed{at: one.PublishedAt, text: one.Text, count: map[string]int{}}
		for _, t := range tokens(one.Text) {
			w.count[t.word]++
		}
		now[a.ID] = w
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	x.tenants[tenant] = now
	x.used = append(slices.DeleteFunc(x.used, func(t uint64) bool { return t == tenant }), tenant)
	for len(x.used) > tenantsKept {
		delete(x.tenants, x.used[0])
		x.used = x.used[1:]
	}
	return now, nil
}

// found is an article that answers a search.
type found struct {
	Article article
	Around  []piece // a few of its words around the first that fits
	score   float64
}

// piece is a run of an answer's words; Hit ones were searched for.
type piece struct {
	Text string
	Hit  bool
}

// search gives the public articles that hold what q asks for, best first. Of
// one or two words an article has all, of more at least half.
func search(ctx context.Context, d Deps, tenant uint64, q string, most int) ([]found, error) {
	want := asked(q)
	if len(want) == 0 {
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
	need := len(want)
	if need > 2 {
		need = (need + 1) / 2
	}
	var out []found
	for _, a := range articles {
		w, ok := held[a.ID]
		if !ok {
			continue
		}
		title, summary := tokens(a.title()), tokens(a.Summary)
		has, score := 0, 0.0
		for _, q := range want {
			s := 6*best(q, title) + 3*best(q, summary)
			in, times := 0.0, 0
			for word, n := range w.count {
				if f := fits(q, word); f > 0 {
					in, times = math.Max(in, f), times+n
				}
			}
			if s += in * (1 + 0.2*float64(min(times, 5))); s > 0 {
				has++
				score += s
			}
		}
		if has >= need {
			out = append(out, found{Article: a, score: score * float64(has)})
		}
	}
	slices.SortStableFunc(out, func(a, b found) int {
		switch {
		case a.score > b.score:
			return -1
		case a.score < b.score:
			return 1
		}
		return 0
	})
	out = out[:min(len(out), most)]
	for i := range out {
		out[i].Around = around(held[out[i].Article.ID].text, want)
	}
	return out, nil
}

func best(q string, in []token) float64 {
	b := 0.0
	for _, t := range in {
		b = math.Max(b, fits(q, t.word))
	}
	return b
}

// around cuts a few words out of a text, about the first that fits, or its
// beginning when none does.
func around(text string, want []string) []piece {
	ts := tokens(text)
	hit := func(t token) bool {
		return slices.ContainsFunc(want, func(q string) bool { return fits(q, t.word) > 0 })
	}
	first := max(slices.IndexFunc(ts, hit), 0)
	from, to := max(first-6, 0), min(first+24, len(ts))
	if len(ts) == 0 {
		return nil
	}
	var out []piece
	add := func(s string, h bool) {
		s = strings.NewReplacer("\r", "", "\n", " ", "\t", " ").Replace(s)
		if s != "" {
			out = append(out, piece{s, h})
		}
	}
	at := ts[from].from
	if from > 0 {
		add("… ", false)
	}
	for _, t := range ts[from:to] {
		if hit(t) {
			add(text[at:t.from], false)
			add(text[t.from:t.to], true)
			at = t.to
		}
	}
	add(text[at:ts[to-1].to], false)
	if to < len(ts) {
		add(" …", false)
	}
	return out
}

var private = regexp.MustCompile(`@|\d[\d \-]{5,}`)

// missed is what a search in vain is kept as, and its id: nothing when it is
// too short or long to help anybody, or may name a person or a number of
// theirs.
func missed(q string) (words, id string) {
	q = strings.Join(strings.Fields(q), " ")
	if n := utf8.RuneCountInString(q); n < 3 || n > 80 || private.MatchString(q) {
		return "", ""
	}
	sum := sha256.Sum256([]byte(strings.Join(asked(q), " ")))
	return q, "miss-" + hex.EncodeToString(sum[:12])
}
