// Package listing holds what a model writes about a product against what its
// seller said (forge 74e-2): a material, a size, an origin, a care or safety
// claim or a price nobody gave is found and named, and so is text taken word
// for word from a long text somebody pasted. It knows words, not things: it
// cannot say a claim is true, only that the seller never made it.
package listing

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

const (
	// LongText is from how many words a message counts as a text brought
	// from somewhere rather than somebody telling about their product.
	LongText = 120
	// SharedRun is how many words in a row may not be the same as in one.
	SharedRun = 10
)

// Listing is what is to be kept about a product.
type Listing struct {
	// Texts are all its words: title, description, tags, alt texts, options
	Texts []string
	// Numbers are its prices and how many there are
	Numbers []string
	// Grams are what it, or each of its variants, weighs
	Grams []float64
}

// Told is what the seller gave.
type Told struct {
	// Said are their messages, oldest first
	Said []string
	// Known are the product's own words, prices and sizes as they are kept
	Known []string
	// Own says that a long text among Said is the seller's own
	Own bool
}

// Finding is one thing the listing says that its seller did not.
type Finding struct {
	// Kind is care, safety, origin, material, promise, size, number, weight
	// or copied
	Kind string `json:"kind"`
	// What is the words of the listing
	What string `json:"what"`
	// Pasted says that it is in a long text the seller sent, which may be
	// somebody else's
	Pasted bool `json:"pasted,omitempty"`
}

// Check gives what l says that nobody told, each thing once.
func Check(l Listing, t Told) []Finding {
	var near, far []string // what they told, and the long texts they sent
	near = append(near, t.Known...)
	for _, m := range t.Said {
		if !t.Own && len(words(m)) >= LongText {
			far = append(far, m)
			continue
		}
		near = append(near, asserted(m))
	}
	told, pasted := read(near), read(far)
	var out []Finding
	add := func(kind, what string, in func(source) bool) {
		what = strings.TrimSpace(what)
		if in(told) || slices.ContainsFunc(out, func(f Finding) bool { return f.Kind == kind && strings.EqualFold(f.What, what) }) {
			return
		}
		out = append(out, Finding{Kind: kind, What: what, Pasted: in(pasted)})
	}
	for _, text := range l.Texts {
		text = plain(text)
		for _, c := range claims {
			for _, at := range c.is.FindAllStringIndex(text, -1) {
				no := c.denies && denied(text, at[0])
				add(c.kind, text[at[0]:at[1]], func(s source) bool { return s.claims(c, no) })
			}
		}
		for _, at := range place.FindAllStringSubmatchIndex(text, -1) {
			where := strings.ToLower(text[at[2]:at[3]])
			add("origin", text[at[0]:at[1]], func(s source) bool { return strings.Contains(s.lower, where) })
		}
		for _, m := range measures(text) {
			add("size", m.text, func(s source) bool { return s.measures(m) })
		}
	}
	for _, p := range l.Numbers {
		if n, ok := number(p); ok {
			add("number", p, func(s source) bool { return slices.Contains(s.numbers, n) })
		}
	}
	for _, g := range l.Grams {
		add("weight", fmt.Sprintf("%g g", g), func(s source) bool {
			return s.measures(measure{sizes: []size{{"weight", g}}})
		})
	}
	if !t.Own {
		for _, m := range far {
			if run := shared(l.Texts, m); run != "" {
				out = append(out, Finding{Kind: "copied", What: run, Pasted: true})
			}
		}
	}
	return out
}

// Problem says what was found to whoever wrote the listing, or nothing.
func Problem(found []Finding) string {
	var untold, pasted, copied []string
	for _, f := range found {
		q := "“" + f.What + "”"
		switch {
		case f.Kind == "copied":
			copied = append(copied, q)
		case f.Pasted:
			pasted = append(pasted, q)
		default:
			untold = append(untold, q)
		}
	}
	var out []string
	if len(untold) > 0 {
		out = append(out, "they never said "+strings.Join(untold, ", ")+": ask them, or leave it out")
	}
	if len(pasted) > 0 {
		out = append(out, strings.Join(pasted, ", ")+" is only in a long text they sent, which may be about somebody else's product: ask them, or leave it out")
	}
	if len(copied) > 0 {
		out = append(out, "it repeats a long text they sent word for word ("+strings.Join(copied, ", ")+"): write it afresh. If they told you that text is their own, give own: true")
	}
	return strings.Join(out, "; ")
}

// source is some text as it was read, once.
type source struct {
	text, lower string
	numbers     []string
	sized       []measure
}

func read(texts []string) source {
	s := source{text: plain(strings.Join(texts, "\n"))}
	s.lower = strings.ToLower(s.text)
	for _, m := range anyNumber.FindAllString(s.lower, -1) {
		if n, ok := number(m); ok {
			s.numbers = append(s.numbers, n)
		}
	}
	s.sized = measures(s.text)
	return s
}

// claims says whether the text makes the claim, or denies it as no asks; a
// claim that follows from another, as wood does from oak, counts.
func (s source) claims(c claim, no bool) bool {
	for _, re := range append([]*regexp.Regexp{c.is}, c.from...) {
		for _, at := range re.FindAllStringIndex(s.text, -1) {
			if !c.denies || denied(s.text, at[0]) == no {
				return true
			}
		}
	}
	return false
}

func (s source) measures(m measure) bool {
	return slices.ContainsFunc(s.sized, m.same)
}

// asserted leaves out what a message asks or does not know: is it
// dishwasher safe? says nothing about the mug.
func asserted(m string) string {
	var kept []string
	for _, s := range sentence.FindAllString(m, -1) {
		if asks.MatchString(s) && strings.HasSuffix(strings.TrimSpace(s), "?") || unsure.MatchString(s) {
			continue
		}
		kept = append(kept, s)
	}
	return strings.Join(kept, " ")
}

// denied says whether the words just before at turn what follows into its
// opposite.
func denied(text string, at int) bool {
	before := strings.ToLower(text[:at])
	if i := strings.LastIndexAny(before, ".;!?\n"); i >= 0 {
		before = before[i+1:]
	}
	ws := strings.Fields(before)
	for _, w := range ws[max(0, len(ws)-6):] {
		if w = strings.Trim(w, ",:()*_"); w == "not" || w == "no" || w == "never" || w == "isn't" || w == "aren't" || w == "don't" || w == "avoid" || w == "without" || w == "nor" || w == "or" && strings.Contains(before, "not ") {
			return true
		}
	}
	return false
}

// shared is the first run of SharedRun words the texts have in common with
// from, or nothing.
func shared(texts []string, from string) string {
	theirs := words(from)
	runs := map[string]bool{}
	for i := 0; i+SharedRun <= len(theirs); i++ {
		runs[strings.Join(theirs[i:i+SharedRun], " ")] = true
	}
	for _, t := range texts {
		ws := words(t)
		for i := 0; i+SharedRun <= len(ws); i++ {
			if run := strings.Join(ws[i:i+SharedRun], " "); runs[run] {
				return run
			}
		}
	}
	return ""
}

func words(s string) []string { return word.FindAllString(strings.ToLower(plain(s)), -1) }

func plain(s string) string { return quotes.Replace(s) }

var (
	quotes = strings.NewReplacer("’", "'", "‘", "'", "“", `"`, "”", `"`, "″", `"`, "–", "-", "‑", "-", "\u00a0", " ")
	word   = regexp.MustCompile(`[\p{L}\p{N}]+(?:'[\p{L}]+)?`)
	// a point ends a sentence only with a space after it, so 4.5 is whole
	sentence = regexp.MustCompile(`(?s).+?(?:[.!?]+(?:\s+|$)|\n+|$)`)
	asks     = regexp.MustCompile(`(?i)^\W*(?:and |but |so |or )?(?:is|are|was|were|does|do|did|has|have|should|would|will|am|how|what|which|whether)\b`)
	unsure   = regexp.MustCompile(`(?i)\b(?:not sure|don't know|do not know|no idea|don't remember|can't remember|have to check|need to check|haven't (?:tried|tested|checked))\b`)
	place    = regexp.MustCompile(`(?:[Mm]ade|[Cc]rafted|[Pp]rinted|[Dd]esigned|[Ss]ewn|[Ww]oven|[Ff]ired|[Hh]andmade|[Bb]uilt|[Gg]rown|[Ss]ourced) (?:by hand )?(?:in|from) (?:the |my |our )?(?:[a-z]+ (?:in|of) )?(\p{Lu}[\p{L}]+)`)
)
