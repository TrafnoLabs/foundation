package knowledge

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
)

type RecallArgs struct {
	Message  string    `json:"message"` // what the person wrote, whole
	Settings *Settings `json:"settings,omitempty"`
}

const (
	recallMost    = 5     // passages
	recallMessage = 4_000 // bytes of the message that are searched for
)

// Recall finds what bears on a message its person wrote to a program,
// without being asked to: so it gives nothing rather than something that
// may not fit, and leaves the guides out unless Axiom is named.
func Recall(args features.ServiceArgs, d Deps, reg *extensions.Registry, a RecallArgs) (Found, error) {
	none := Found{Passages: []Passage{}}
	message := strings.TrimSpace(a.Message)
	if len(message) > recallMessage {
		message = strings.ToValidUTF8(message[:recallMessage], "")
	}
	said := telling(message)
	if len(said) == 0 || strings.HasPrefix(message, "/") { // thanks, go on, or a command to the program
		return none, nil
	}
	out, err := search(args, d, reg, SearchArgs{Query: message, Settings: a.Settings}, narrowing{
		noGuides: !strings.Contains(strings.ToLower(message), "axiom"), most: recallMost,
		keep: func(s retrieval.Scored) bool {
			shared := sharedWords(said, telling(s.Title+" "+s.Text))
			return shared > 0 && s.VectorRank > 0 && s.KeywordRank > 0 || shared >= max(2, (len(said)+1)/2) || shared == len(said)
		}})
	if err != nil {
		return none, err
	}
	out.Notes = nil // nobody asked for a search, so none is reported on
	return out, nil
}

// telling are the words of a text that say what it is about, each once,
// without the little words of English and those people steer a program with.
func telling(text string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }) {
		if utf8.RuneCountInString(w) < 3 || little[w] {
			continue
		}
		if !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

// sharedWords is how many of a are in b, in some form.
func sharedWords(a, b []string) int {
	n := 0
	for _, w := range a {
		if slices.ContainsFunc(b, func(o string) bool { return sameWord(w, o) }) {
			n++
		}
	}
	return n
}

// sameWord takes price and pricing, decide and decided, for the same word.
func sameWord(a, b string) bool {
	if a == b {
		return true
	}
	x, y := []rune(a), []rune(b)
	n := 0
	for n < len(x) && n < len(y) && x[n] == y[n] {
		n++
	}
	return n >= max(4, min(len(x), len(y))-2) && max(len(x), len(y))-n <= 3
}

var little = func() map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(`
		the and for are was were been being but not nor you your yours our ours her hers his him she they them their theirs its
		this that these those there here then than with without from into onto over under about above below after before between during
		again further once only own same too very can could will would shall should may might must did does doing done don doesn didn isn wasn
		has have had having what when where which while who whom whose why how all any both each few more most other some such per via
		out off down let lets just also now yes yeah yep nope okay thanks thank please sorry hello hey good great nice perfect fine sure right
		wrong well really actually maybe one two three first last next new old get got give make made want need like look see say said tell
		know think try use used using work works working run running keep going continue proceed ahead stop wait start again back change fix
		add remove put take show find check test tests build commit push pull merge file files code line lines thing things something anything
		everything nothing way much many lot bit because since until if else instead still yet even always never`) {
		out[w] = true
	}
	return out
}()
