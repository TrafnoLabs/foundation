package voice

import (
	"strings"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// NumberNode is the Phone number node (forge 63c-2).
const NumberNode = "voice.number"

// NumbersNode is the Phone numbers node (forge 63d-1).
const NumbersNode = "voice.numbers"

// maxNumbers is how many numbers the Phone numbers node reads at a time.
const maxNumbers = 500

func contributeNodes(reg *extensions.Registry) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: NumberNode, Source: source, Order: 476}, Title: "Phone number", Category: "Text",
		Description: "Reads a phone number as people write it, such as (512) 555-0123 ext. 4 or +44 (0)20 7946 0000, and gives the one form every carrier takes, +15125550123, with the extension apart. Ten digits are a North American number; any other needs its + and country. Two numbers are the same when their Number is. Gives a Problem and no Number for what cannot be called: one that is not whole, or that bills the caller extra.",
		Example:     "Before a contact is called, and to look a number up on a list whoever wrote it",
		Tags:        []string{"phone", "number", "call", "E.164", "format"},
		Sample:      cognition.Values{"number": "+15125550123", "extension": "4", "shown": "(512) 555-0123", "problem": "", "zones": []any{"America/Chicago"}},
		Pins: cognition.Pins{
			In: []cognition.Pin{{ID: "text", Name: "Text", Type: "string", Optional: true, Description: "The number as it was written"}},
			Out: []cognition.Pin{
				cognition.DataPin("number", "Number", "string", "The number as carriers take it, E.164; empty when there is a problem"),
				cognition.DataPin("extension", "Extension", "string", "The extension, dialed once the call is answered; empty when there is none"),
				cognition.DataPin("shown", "Shown", "string", "The number as people read it"),
				cognition.DataPin("problem", "Problem", "string", "Why it cannot be called; empty when it can"),
				cognition.DataPin("zones", "Time zones", "json", "The time zones its area is in, such as [\"America/Chicago\"]; empty when the number does not say, as a toll-free one. A mobile number may have moved"),
			},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			s, _ := cognition.Get[string](in, "text")
			out := cognition.Values{"number": "", "extension": "", "shown": "", "problem": "", "zones": []any{}}
			if strings.TrimSpace(s) == "" {
				out["problem"] = "there is no phone number"
				return out, "", nil
			}
			n, ext, err := Number(s)
			if err != nil {
				out["problem"] = connectors.AsError(err).Message
				return out, "", nil
			}
			out["number"], out["extension"], out["shown"] = n, ext, Shown(n)
			all := []any{}
			for _, z := range Zones(n) {
				all = append(all, z)
			}
			out["zones"] = all
			return out, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: NumbersNode, Source: source, Order: 477}, Title: "Phone numbers", Category: "Text",
		Description: "Reads many phone numbers from text, one a line or with commas or semicolons between them, up to 500, each as Phone number reads one. Each number comes once, in the order written. Gives how many pieces of the text are no phone number, without saying which.",
		Example:     "A list of numbers somebody pastes, such as those not to be called",
		Tags:        []string{"phone", "number", "list", "E.164"},
		Sample:      cognition.Values{"numbers": []any{map[string]any{"number": "+15125550123", "shown": "(512) 555-0123"}}, "unread": 0, "more": false},
		Pins: cognition.Pins{
			In: []cognition.Pin{{ID: "text", Name: "Text", Type: "string", Optional: true, Description: "The numbers as they were written"}},
			Out: []cognition.Pin{
				cognition.DataPin("numbers", "Numbers", "json", "The numbers, [{number, shown}]: as carriers take it, E.164, and as people read it"),
				cognition.DataPin("unread", "Not read", "number", "How many pieces of the text are no phone number"),
				cognition.DataPin("more", "More", "bool", "Whether the text held more than 500 numbers; those after are left out"),
			},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			s, _ := cognition.Get[string](in, "text")
			list, unread, more := Numbers(s)
			out := []any{}
			for _, n := range list {
				out = append(out, map[string]any{"number": n, "shown": Shown(n)})
			}
			return cognition.Values{"numbers": out, "unread": unread, "more": more}, "", nil
		},
	})
}

// Numbers reads up to 500 numbers from text, one a line or with commas or
// semicolons between them, each once.
func Numbers(s string) (list []string, unread int, more bool) {
	seen := map[string]bool{}
	for piece := range strings.FieldsFuncSeq(s, func(r rune) bool { return r == '\n' || r == '\r' || r == ',' || r == ';' || r == '\t' }) {
		if strings.TrimSpace(piece) == "" {
			continue
		}
		n, _, err := Number(piece)
		switch {
		case err != nil:
			unread++
		case seen[n]:
		case len(list) == maxNumbers:
			return list, unread, true
		default:
			seen[n] = true
			list = append(list, n)
		}
	}
	return list, unread, false
}

// Shown is an E.164 number as people read it: a North American one as
// (512) 555-0123, any other as it is.
func Shown(e164 string) string {
	if len(e164) == 12 && strings.HasPrefix(e164, "+1") {
		return "(" + e164[2:5] + ") " + e164[5:8] + "-" + e164[8:]
	}
	return e164
}
