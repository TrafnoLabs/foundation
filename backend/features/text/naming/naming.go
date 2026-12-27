// Package naming makes names that sound like given ones (forge 81b-4), with
// no model: it takes the names apart into syllables and puts their
// beginnings, middles and endings together anew. The same names and seed
// give the same answer.
package naming

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/SgtFlame/foundation/backend/features/text"
)

// Made is a name made from others, with which.
type Made struct {
	Name string `json:"name"`
	Why  string `json:"why"`
}

// Args are what names are made from.
type Args struct {
	Like  []string // the names they sound like, two or more
	Count int      // how many, 12 when 0
	Seed  uint64   // another seed gives others
	Avoid []string // names they are neither like nor the same as
}

// part is a syllable of a given name, and the name it is from.
type part struct{ text, of string }

// Make makes names out of the syllables of others: none of them one of the
// given names, too like one to avoid, or too like each other. Fewer when
// the names given do not allow as many, and none for a script it cannot
// take apart.
func Make(a Args) []Made {
	count := a.Count
	if count <= 0 {
		count = 12
	}
	var firsts, middles, lasts []part
	add := func(to *[]part, s, of string) {
		if !slices.ContainsFunc(*to, func(p part) bool { return p.text == s }) {
			*to = append(*to, part{s, of})
		}
	}
	taken := map[string]bool{}
	runs := map[string]bool{}
	most, middling := 0, 0
	for _, name := range a.Like {
		for _, w := range words(name) {
			taken[fold(w)] = true
			for _, r := range consonantRuns(w) {
				runs[r] = true
			}
			s := Syllables(w)
			if len(s) == 0 {
				continue
			}
			most = max(most, len(s))
			if len(s) > 2 {
				middling++
			}
			add(&firsts, s[0], w)
			for _, m := range s[1:max(1, len(s)-1)] {
				add(&middles, m, w)
			}
			if len(s) > 1 {
				add(&lasts, s[len(s)-1], w)
			}
		}
	}
	// Names of one syllable each are put together from its two halves
	short := len(lasts) == 0
	if short {
		whole := firsts
		firsts = nil
		for _, p := range whole {
			at := strings.IndexFunc(p.text, isVowel)
			if at < 0 {
				continue
			}
			add(&firsts, p.text[:at], p.of)
			add(&lasts, p.text[at:], p.of)
		}
	}

	var all []Made
	join := func(ps ...part) {
		var b strings.Builder
		for i, p := range ps {
			if i > 0 && !short && !joins(b.String(), p.text) {
				return
			}
			b.WriteString(p.text)
		}
		s := b.String()
		if taken[fold(s)] || len([]rune(s)) < 3 {
			return
		}
		for _, r := range consonantRuns(s) {
			if sounds(r) > 2 && !runs[r] {
				return
			}
		}
		first, last := ps[0].of, ps[len(ps)-1].of
		why := fmt.Sprintf("begins like %s, ends like %s", first, last)
		if first == last {
			why = "begins and ends like " + first
		}
		all = append(all, Made{Name: capitalised(s), Why: why})
	}
	for _, f := range firsts {
		for _, l := range lasts {
			join(f, l)
		}
	}
	rnd := rand.New(rand.NewPCG(a.Seed, 0x81b4))
	if most > 2 && len(middles) > 0 && len(lasts) > 0 {
		// As many long ones as the names given have
		want := len(all) * middling / max(1, len(taken)-middling)
		for range min(4000, max(want, 4*count)) {
			join(firsts[rnd.IntN(len(firsts))], middles[rnd.IntN(len(middles))], lasts[rnd.IntN(len(lasts))])
		}
	}
	rnd.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })

	out := make([]Made, 0, count)
	begun, ended := map[string]int{}, map[string]int{}
	fits := func(m Made) bool {
		for _, n := range a.Avoid {
			if fold(n) == fold(m.Name) || text.Alike(n, m.Name) != "" {
				return false
			}
		}
		return !slices.ContainsFunc(out, func(o Made) bool { return o.Name == m.Name || text.Alike(o.Name, m.Name) != "" })
	}
	// First no two that begin or end alike, then whatever is left
	for limit := 1; len(out) < count && limit <= 1+count; limit *= 2 {
		for _, m := range all {
			s := Syllables(m.Name)
			if len(out) == count {
				break
			}
			if len(s) == 0 || begun[fold(s[0])] >= limit || ended[fold(s[len(s)-1])] >= limit || !fits(m) {
				continue
			}
			begun[fold(s[0])]++
			ended[fold(s[len(s)-1])]++
			out = append(out, m)
		}
	}
	return out
}

// words are the names in a name, without the small words between them.
func words(name string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsMark(r) && r != '\'' && r != '’' }) {
		switch strings.ToLower(w) {
		case "the", "of", "and", "de", "la", "le", "von", "van", "der", "du", "el", "al", "upon", "on", "in", "st", "saint", "sir", "lady", "lord", "king", "queen", "captain", "mr", "mrs", "miss", "dr":
			continue
		}
		if len([]rune(w)) > 1 {
			out = append(out, norm.NFC.String(w))
		}
	}
	return out
}

func fold(s string) string { return strings.ToLower(norm.NFC.String(strings.TrimSpace(s))) }

func capitalised(s string) string {
	rs := []rune(strings.ToLower(s))
	rs[0] = unicode.ToUpper(rs[0])
	return string(rs)
}

func isVowel(r rune) bool {
	for _, b := range norm.NFD.String(string(unicode.ToLower(r))) {
		return strings.ContainsRune("aeiouyæœøı", b)
	}
	return false
}

// begins are the runs of consonants a syllable may begin with.
var begins = map[string]bool{}

// together are letters that make one sound.
var together = []string{"tch", "sch", "ghts", "ght", "ts", "sh", "ch", "th", "ck", "ph", "wh", "gh", "ng", "kh", "zh", "qu", "dg"}

func init() {
	for _, s := range strings.Fields("bl br ch cl cr dr dw fl fr gh gl gn gr gw hw kh kl kn kr kv ph pl pr ps qu rh sc sch schl schm schn schw scr sh shr sk sl sm sn sp spl spr squ st str sv sw th thr tr ts tw vl vr wh wr zh zl") {
		begins[s] = true
	}
}

// Syllables takes a word apart as it is said, near enough: Mar row mere,
// Wick ham, Ash by. None for a word with no vowel letters.
func Syllables(word string) []string {
	rs := []rune(strings.ToLower(norm.NFC.String(word)))
	vowel := make([]bool, len(rs))
	for i, r := range rs {
		vowel[i] = isVowel(r)
		// Yarrow, and beyond: a y before a vowel is a consonant
		if r == 'y' && i+1 < len(rs) && isVowel(rs[i+1]) && rs[i+1] != 'y' && (i == 0 || vowel[i-1]) {
			vowel[i] = false
		}
		// queen: the u belongs to the q
		if r == 'u' && i > 0 && rs[i-1] == 'q' {
			vowel[i] = false
		}
	}
	type span struct{ from, to int }
	var nuclei []span
	for i := 0; i < len(rs); i++ {
		if !vowel[i] {
			continue
		}
		j := i
		for j < len(rs) && vowel[j] {
			j++
		}
		// The e that ends mere, and the one inside Stonebridge, is not said
		silent := rs[i] == 'e' && j == i+1 && len(nuclei) > 0 && i > 0 && !vowel[i-1]
		if silent && j < len(rs) {
			next := j
			for next < len(rs) && !vowel[next] {
				next++
			}
			silent = next < len(rs) && next-j >= 2 && begins[string(rs[j:next])] && nuclei[len(nuclei)-1].to == i-1
		}
		if !silent {
			nuclei = append(nuclei, span{i, j})
		}
		i = j
	}
	if len(nuclei) == 0 {
		return nil
	}
	var out []string
	start := 0
	for k := 0; k+1 < len(nuclei); k++ {
		// What is between two vowels goes with the second as far as a word
		// may begin that way
		from, to := nuclei[k].to, nuclei[k+1].from
		cut := to - 1
		for c := from; c < to; c++ {
			if c > from && slices.Contains(together, string(rs[c-1:c+1])) {
				continue // Wick ham, never Wic kham
			}
			if run := string(rs[c:to]); begins[run] && (c > from || to-from <= 2) {
				cut = c
				break
			}
		}
		out = append(out, string(rs[start:cut]))
		start = cut
	}
	return append(out, string(rs[start:]))
}

// joins says whether a syllable can follow a beginning: no vowel upon a
// vowel, and no letter three times.
func joins(before, after string) bool {
	b, a := []rune(before), []rune(after)
	if len(b) == 0 || len(a) == 0 || isVowel(b[len(b)-1]) && isVowel(a[0]) {
		return false
	}
	last := b[len(b)-1]
	return !(len(b) > 1 && b[len(b)-2] == last && a[0] == last) && !(len(a) > 1 && a[0] == last && a[1] == last)
}

// consonantRuns are the runs of consonants in a word, in lower case.
func consonantRuns(word string) []string {
	return strings.FieldsFunc(strings.ToLower(word), func(r rune) bool { return isVowel(r) || !unicode.IsLetter(r) })
}

// sounds is about how many sounds a run of consonants is.
func sounds(run string) int {
	n := 0
	for run != "" {
		size := 0
		for _, t := range together {
			if strings.HasPrefix(run, t) {
				size = len(t)
				break
			}
		}
		if size == 0 {
			rs := []rune(run)
			size = len(string(rs[0]))
			for len(rs) > 1 && rs[1] == rs[0] { // ll is one l
				size += len(string(rs[1]))
				rs = rs[1:]
			}
		}
		run = run[size:]
		n++
	}
	return n
}

// Hard says what makes a name hard to say aloud, empty when nothing does or
// its script is not one this can tell of.
func Hard(name string) string {
	for _, w := range words(name) {
		if !latin(w) {
			continue
		}
		runs := consonantRuns(w)
		s := Syllables(w)
		if len(s) == 0 {
			return fmt.Sprintf("%s has no vowel", w)
		}
		for _, r := range runs {
			if sounds(r) > 3 {
				return fmt.Sprintf("%s has %d consonants in a row, %q", w, len([]rune(r)), r)
			}
		}
		if len(runs) > 0 && strings.HasPrefix(strings.ToLower(w), runs[0]) && sounds(runs[0]) > 1 && !begins[runs[0]] {
			return fmt.Sprintf("no English word begins with %q", runs[0])
		}
		if len(s) > 4 {
			return fmt.Sprintf("%s has %d syllables", w, len(s))
		}
	}
	return ""
}

func latin(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsLetter(r) && !unicode.Is(unicode.Latin, r) })
}
