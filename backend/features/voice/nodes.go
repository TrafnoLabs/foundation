package voice

import (
	"strings"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// NumberNode is the Phone number node (forge 63c-2).
const NumberNode = "voice.number"

func contributeNodes(reg *extensions.Registry) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: NumberNode, Source: source, Order: 476}, Title: "Phone number", Category: "Text",
		Description: "Reads a phone number as people write it, such as (512) 555-0123 ext. 4 or +44 (0)20 7946 0000, and gives the one form every carrier takes, +15125550123, with the extension apart. Ten digits are a North American number; any other needs its + and country. Two numbers are the same when their Number is. Gives a Problem and no Number for what cannot be called: one that is not whole, or that bills the caller extra.",
		Example:     "Before a contact is called, and to look a number up on a list whoever wrote it",
		Tags:        []string{"phone", "number", "call", "E.164", "format"},
		Sample:      cognition.Values{"number": "+15125550123", "extension": "4", "shown": "(512) 555-0123", "problem": ""},
		Pins: cognition.Pins{
			In: []cognition.Pin{{ID: "text", Name: "Text", Type: "string", Optional: true, Description: "The number as it was written"}},
			Out: []cognition.Pin{
				cognition.DataPin("number", "Number", "string", "The number as carriers take it, E.164; empty when there is a problem"),
				cognition.DataPin("extension", "Extension", "string", "The extension, dialed once the call is answered; empty when there is none"),
				cognition.DataPin("shown", "Shown", "string", "The number as people read it"),
				cognition.DataPin("problem", "Problem", "string", "Why it cannot be called; empty when it can"),
			},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			s, _ := cognition.Get[string](in, "text")
			out := cognition.Values{"number": "", "extension": "", "shown": "", "problem": ""}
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
			return out, "", nil
		},
	})
}

// Shown is an E.164 number as people read it: a North American one as
// (512) 555-0123, any other as it is.
func Shown(e164 string) string {
	if len(e164) == 12 && strings.HasPrefix(e164, "+1") {
		return "(" + e164[2:5] + ") " + e164[5:8] + "-" + e164[8:]
	}
	return e164
}
